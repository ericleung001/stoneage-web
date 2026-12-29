package world

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// PvP 擂台（新功能）：每晚香港時間定時開放，1v1 / 5v5 按日輪換，玩家在系統選單排隊配對，
// 重用決鬥的 PvP 戰鬥（duel.go startDuel 的房間設定）。勝負和都派參與分（勝多、負少、棄權最少），
// 積分存資料庫台賬（store/arena.go），可在擂台頁兌換石幣/道具。
// 防刷：同日對同一組對手重複交手打折、每日上限、同 IP 限制（預設一場最多一個同 IP 帳號，
// 對手之間永遠不准同 IP）、棄權/斷線當負方且分最少、派分台賬防重複。

type ArenaReward struct {
	ID    string
	Name  string
	Cost  int
	Gold  int
	Item  int // 道具編號，0 = 只給石幣
	Count int
}

type ArenaConfig struct {
	Enabled     bool
	Start       string   // 香港時間 HH:MM
	DurationMin int      // 開放分鐘
	Rotation    []string // 按香港日期輪換的模式，例如 [1v1, 5v5]
	WinPoints   int
	LosePoints  int
	DrawPoints  int
	ForfeitPts  int
	DailyCap    int
	MinLevel    int
	// SameIPPerMatch 是一場比賽容許幾個同 IP 帳號（0 = 不限，但對手之間仍不准同 IP）
	SameIPPerMatch int
	MatchMaxMin    int // 一場最長分鐘，逾時和局
	Rewards        []ArenaReward
}

func DefaultArenaConfig() ArenaConfig {
	return ArenaConfig{
		Enabled: true, Start: "21:00", DurationMin: 60,
		Rotation:  []string{"1v1", "5v5"},
		WinPoints: 30, LosePoints: 10, DrawPoints: 15, ForfeitPts: 5,
		DailyCap: 200, MinLevel: 1, SameIPPerMatch: 1, MatchMaxMin: 20,
		Rewards: []ArenaReward{
			{ID: "gold10k", Name: "石幣 10000", Cost: 100, Gold: 10000},
			{ID: "gold60k", Name: "石幣 60000", Cost: 500, Gold: 60000},
		},
	}
}

var arenaHKLoc = func() *time.Location {
	if loc, err := time.LoadLocation("Asia/Hong_Kong"); err == nil {
		return loc
	}
	return time.FixedZone("HKT", 8*3600)
}()

type arenaPart struct {
	charID, accountID int64
	ip, name          string
	side              int
	outcome           string // "" 未定 / win / lose / draw / forfeit
	e                 *entity
}

type arenaMatch struct {
	id      string
	mode    string
	day     string
	started time.Time
	parts   []*arenaPart
	room    *battleRoom
	settled bool
}

// arenaState 是 World 裡的擂台狀態（只在世界協程讀寫）。
type arenaState struct {
	queue     []*entity
	gmOpen    bool // GM 手動開啟（/arena start），模式用 gmMode
	gmMode    string
	announced string // 已公告的場次鍵（日期+模式），避免重複公告
	matches   map[string]*arenaMatch
	seq       int
}

// arenaWindow 回傳現在是否在排程開放時間、模式、開始/結束與下一場開始（香港時間）。
func (w *World) arenaWindow(now time.Time) (open bool, mode string, start, end, next time.Time) {
	cfg := w.Arena
	hk := now.In(arenaHKLoc)
	hh, mm := 21, 0
	if p := strings.Split(cfg.Start, ":"); len(p) == 2 {
		hh, _ = strconv.Atoi(p[0])
		mm, _ = strconv.Atoi(p[1])
	}
	dur := time.Duration(max(1, cfg.DurationMin)) * time.Minute
	dayStart := time.Date(hk.Year(), hk.Month(), hk.Day(), hh, mm, 0, 0, arenaHKLoc)
	modeFor := func(t time.Time) string {
		rot := cfg.Rotation
		if len(rot) == 0 {
			rot = []string{"1v1"}
		}
		// 以日期序號輪換：同一晚模式固定，隔晚換下一個
		ord := t.Year()*372 + int(t.Month())*31 + t.Day()
		return rot[((ord%len(rot))+len(rot))%len(rot)]
	}
	if !hk.Before(dayStart) && hk.Before(dayStart.Add(dur)) {
		return true, modeFor(dayStart), dayStart, dayStart.Add(dur), dayStart.AddDate(0, 0, 1)
	}
	if hk.Before(dayStart) {
		return false, modeFor(dayStart), dayStart, dayStart.Add(dur), dayStart
	}
	nextDay := dayStart.AddDate(0, 0, 1)
	return false, modeFor(nextDay), nextDay, nextDay.Add(dur), nextDay
}

// arenaOpenNow 是排程或 GM 手動開啟時的模式與結束時間（GM 開啟沒有固定結束，endsAt 0）。
func (w *World) arenaOpenNow() (open bool, mode string, endsAt, nextStart time.Time) {
	if !w.Arena.Enabled {
		return false, "", time.Time{}, time.Time{}
	}
	schedOpen, schedMode, _, end, next := w.arenaWindow(w.now())
	if w.arena.gmOpen {
		return true, w.arena.gmMode, time.Time{}, next
	}
	return schedOpen, schedMode, end, next
}

func (w *World) arenaDay() string { return w.now().In(arenaHKLoc).Format("2006-01-02") }

func (w *World) arenaRewardsProto() []proto.ArenaReward {
	out := make([]proto.ArenaReward, 0, len(w.Arena.Rewards))
	for _, r := range w.Arena.Rewards {
		out = append(out, proto.ArenaReward{ID: r.ID, Name: r.Name, Cost: r.Cost, Gold: r.Gold, Item: r.Item, Count: max(1, r.Count)})
	}
	return out
}

// sendArenaState 把擂台狀態送給一個玩家（開頁、排隊變化、結算、兌換後）。
func (w *World) sendArenaState(e *entity, msg string) {
	open, mode, endsAt, next := w.arenaOpenNow()
	bal, daily := 0, 0
	if w.db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		bal, daily, _ = w.db.ArenaBalance(ctx, e.char.ID, w.arenaDay())
	}
	st := &proto.ArenaState{Open: open, Mode: mode, QueueSize: len(w.arena.queue),
		Queued: slices.Contains(w.arena.queue, e), Points: bal, DailyEarned: daily,
		DailyCap: w.Arena.DailyCap, Message: msg, Rewards: w.arenaRewardsProto()}
	if !endsAt.IsZero() {
		st.EndsAt = int(endsAt.Unix())
	}
	if !next.IsZero() {
		st.NextStart = int(next.Unix())
	}
	e.client.Send(st)
}

// ArenaJoin 是排隊配對（系統選單「PvP 擂台」）。mode 空字串用今晚模式。
func (w *World) ArenaJoin(charID int, mode string) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		if mode == "status" { // 只查詢狀態，不排隊
			w.sendArenaState(e, "")
			return
		}
		open, curMode, _, next := w.arenaOpenNow()
		if !open {
			msg := "擂台未開放。"
			if !next.IsZero() {
				msg = fmt.Sprintf("擂台未開放，下一場 %s（香港時間）。", next.In(arenaHKLoc).Format("01-02 15:04"))
			}
			w.sendArenaState(e, msg)
			return
		}
		if mode != "" && mode != curMode {
			w.sendArenaState(e, fmt.Sprintf("今晚是 %s 擂台。", curMode))
			return
		}
		switch {
		case e.fight != nil || e.watch != nil:
			w.sendArenaState(e, "戰鬥中不能排隊。")
			return
		case e.trade != nil || e.stall != nil || e.buying != nil:
			w.sendArenaState(e, "交易/擺攤中不能排隊。")
			return
		case arenaInParty(e):
			w.sendArenaState(e, "擂台以個人排隊，請先離開隊伍。")
			return
		case e.char.Level < w.Arena.MinLevel:
			w.sendArenaState(e, fmt.Sprintf("要 %d 級以上才可以參加擂台。", w.Arena.MinLevel))
			return
		case slices.Contains(w.arena.queue, e):
			w.sendArenaState(e, "已經在排隊中。")
			return
		}
		w.arena.queue = append(w.arena.queue, e)
		w.sendArenaState(e, fmt.Sprintf("已加入 %s 擂台排隊，配對成功會自動開打。", curMode))
		w.arenaTryMatch()
	})
}

// ArenaLeave 是取消排隊。
func (w *World) ArenaLeave(charID int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		w.arenaDequeue(e)
		w.sendArenaState(e, "已取消排隊。")
	})
}

func (w *World) arenaDequeue(e *entity) {
	if i := slices.Index(w.arena.queue, e); i >= 0 {
		w.arena.queue = append(w.arena.queue[:i], w.arena.queue[i+1:]...)
	}
}

// arenaInParty 是 e 是否在多人隊伍裡（擂台個人排隊，逃跑離隊邏輯才不會牽連隊友）。
func arenaInParty(e *entity) bool {
	if e.party == nil {
		return false
	}
	n := 0
	for _, m := range e.party.slots {
		if m != nil && m.companionOf == nil { // 陪練唔算隊友、唔阻排隊（開打前收走）
			n++
		}
	}
	return n > 1
}

// arenaEligible 是開打前再驗一次（排隊期間可能進了戰鬥/交易/組隊）。
func (w *World) arenaEligible(e *entity) bool {
	return e != nil && w.players[e.id] == e && e.fight == nil && e.watch == nil &&
		e.trade == nil && e.stall == nil && e.buying == nil &&
		!arenaInParty(e) && e.char.Level >= w.Arena.MinLevel
}

// arenaIPOK 檢查一組參賽者的同 IP 限制：對手之間不准同 IP；同 IP 總數不超過設定（0 不限總數）。
func (w *World) arenaIPOK(teamA, teamB []*entity) bool {
	count := map[string]int{}
	for _, team := range [][]*entity{teamA, teamB} {
		seen := map[string]bool{}
		for _, e := range team {
			if e.ip == "" {
				continue
			}
			if seen[e.ip] {
				return false // 同隊也不准同 IP（防多開組隊）
			}
			seen[e.ip] = true
			count[e.ip]++
		}
	}
	for ip, n := range count {
		_ = ip
		if n > 1 {
			return false // 出現在兩邊 = 對手同 IP
		}
		if w.Arena.SameIPPerMatch > 0 && n > w.Arena.SameIPPerMatch {
			return false
		}
	}
	return true
}

// arenaTryMatch 從隊列頭開始湊夠人數就開打；IP 衝突的人跳過等下一場。
func (w *World) arenaTryMatch() {
	open, mode, _, _ := w.arenaOpenNow()
	if !open {
		return
	}
	need := 2
	if mode == "5v5" {
		need = 10
	}
	// 清走失效的排隊者
	w.arena.queue = slices.DeleteFunc(w.arena.queue, func(e *entity) bool { return !w.arenaEligible(e) })
	for len(w.arena.queue) >= need {
		picked := w.arenaPick(need)
		if picked == nil {
			return
		}
		half := need / 2
		teamA, teamB := picked[:half], picked[half:]
		for _, e := range picked {
			w.arenaDequeue(e)
		}
		w.arenaStart(mode, teamA, teamB)
	}
}

// arenaPick 依序挑 need 個互不衝突（同 IP 規則）的人；湊不夠回 nil。
func (w *World) arenaPick(need int) []*entity {
	var picked []*entity
	half := need / 2
	for _, e := range w.arena.queue {
		if len(picked) >= need {
			break
		}
		// 先放 A 隊（前半），再放 B 隊；試放後檢查 IP 規則
		trial := append(append([]*entity{}, picked...), e)
		aEnd := min(half, len(trial))
		if w.arenaIPOK(trial[:aEnd], trial[aEnd:]) {
			picked = trial
		}
	}
	if len(picked) < need {
		return nil
	}
	return picked
}

// arenaStart 開一場擂台戰：重用決鬥 PvP 房間設定，兩隊各站一邊。
func (w *World) arenaStart(mode string, teamA, teamB []*entity) {
	for _, team := range [][]*entity{teamA, teamB} {
		for _, e := range team {
			w.despawnCompanionsOf(e) // 陪練唔打排位（starter.go）
		}
	}
	w.arena.seq++
	m := &arenaMatch{
		id:      fmt.Sprintf("arena-%s-%s-%d", w.arenaDay(), w.Name, w.arena.seq),
		mode:    mode,
		day:     w.arenaDay(),
		started: w.now(),
	}
	b := battle.New(w.rnd)
	b.PvP = true
	w.battleSeq++
	room := &battleRoom{b: b, started: w.now(), no: w.battleSeq, pvp: true, arena: m}
	m.room = room
	for side, team := range [][]*entity{teamA, teamB} {
		for i, e := range team {
			m.parts = append(m.parts, &arenaPart{charID: e.char.ID, accountID: e.char.AccountID,
				ip: e.ip, name: e.name, side: side, e: e})
			w.joinRoom(room, e, side*battle.SideOffset+i)
		}
	}
	b.CanCapture = func(a, d *battle.Fighter) bool { return false }
	b.OnHit = func(a, d *battle.Fighter, dmg int) {
		for _, mem := range room.members {
			if mem.fight != nil {
				w.battleCrush(mem, mem.fight, a, d, dmg)
			}
		}
	}
	b.AttMagics, b.Magics = w.game.Battle.AttMagics, w.game.Battle.Magics
	b.Notice = func(slot int, text string) {
		if mem := room.member(slot); mem != nil && slot == mem.fight.slot {
			w.sysMsg(mem, text, colorRed)
		}
	}
	room.field = w.battleField(teamA[0])
	if w.arena.matches == nil {
		w.arena.matches = map[string]*arenaMatch{}
	}
	w.arena.matches[m.id] = m
	for _, mem := range room.members {
		w.sysMsg(mem, fmt.Sprintf("【PvP 擂台】%s 配對成功，開打！勝 +%d 分、負 +%d 分。", mode, w.Arena.WinPoints, w.Arena.LosePoints), colorYellow)
		w.sendBattleStart(mem, room.field, 0)
		w.broadcastMark(mem)
	}
	w.armTurnTimer(room, 0)
}

// arenaRecord 記一個參賽者的結果（endMember / abandonBattle 呼叫）；全部有結果就結算派分。
func (w *World) arenaRecord(room *battleRoom, e *entity, outcome string) {
	m := room.arena
	if m == nil || m.settled {
		return
	}
	for _, p := range m.parts {
		if p.charID == e.char.ID && p.outcome == "" {
			p.outcome = outcome
		}
	}
	for _, p := range m.parts {
		if p.outcome == "" {
			return
		}
	}
	w.arenaSettle(m)
}

// arenaSettle 派分：每人按結果基本分，store 做同日重複對手打折與每日上限，台賬防重。
func (w *World) arenaSettle(m *arenaMatch) {
	if m.settled {
		return
	}
	m.settled = true
	delete(w.arena.matches, m.id)
	base := map[string]int{"win": w.Arena.WinPoints, "lose": w.Arena.LosePoints,
		"draw": w.Arena.DrawPoints, "forfeit": w.Arena.ForfeitPts}
	for _, p := range m.parts {
		var opps []string
		for _, o := range m.parts {
			if o.side != p.side {
				opps = append(opps, strconv.FormatInt(o.accountID, 10))
			}
		}
		slices.Sort(opps)
		res, err := w.db.ArenaAward(context.Background(), store.ArenaAwardRequest{
			MatchID: m.id, CharID: p.charID, AccountID: p.accountID, Day: m.day,
			Base: base[p.outcome], Result: p.outcome, OpponentKey: strings.Join(opps, ","),
			DailyCap: w.Arena.DailyCap,
		})
		if err != nil {
			w.log.Error("擂台派分失敗", "match", m.id, "char", p.name, "err", err)
			continue
		}
		if p.e != nil && w.players[p.e.id] == p.e {
			w.sysMsg(p.e, fmt.Sprintf("【PvP 擂台】本場 %s，參與分 +%d（餘額 %d，今日 %d/%d）。",
				map[string]string{"win": "勝利", "lose": "落敗", "draw": "和局", "forfeit": "棄權"}[p.outcome],
				res.Awarded, res.Balance, res.DailyEarned, w.Arena.DailyCap), colorYellow)
			w.sendArenaState(p.e, "")
		}
	}
}

// ArenaRedeem 是用參與分兌換獎勵（server 驗證餘額、背包與石幣上限，nonce 防重送）。
func (w *World) ArenaRedeem(charID int, rewardID, nonce string) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		var reward *ArenaReward
		for i := range w.Arena.Rewards {
			if w.Arena.Rewards[i].ID == rewardID {
				reward = &w.Arena.Rewards[i]
			}
		}
		if reward == nil || reward.Cost <= 0 {
			w.sendArenaState(e, "沒有這個獎勵。")
			return
		}
		if e.fight != nil {
			w.sendArenaState(e, "戰鬥中不能兌換。")
			return
		}
		if reward.Gold > 0 && e.char.Gold+reward.Gold > maxGold(e.char.Trans) {
			w.sendArenaState(e, "石幣會超過上限，先花掉一些再兌換。")
			return
		}
		var def = w.game.Items[reward.Item]
		if reward.Item > 0 && def == nil {
			w.sendArenaState(e, "獎勵道具設定有誤，請通知 GM。")
			return
		}
		// 先試放道具確認背包有位（放不下不扣分）：用副本 inventory 試
		if def != nil {
			probe := *e.inv
			for i := 0; i < max(1, reward.Count); i++ {
				if w.addItem(&probe, w.newItem(def)) < 0 {
					w.sendArenaState(e, "道具欄滿了，整理後再兌換。")
					return
				}
			}
		}
		bal, err := w.db.ArenaRedeem(context.Background(), e.char.ID, reward.ID, reward.Cost, nonce)
		switch err {
		case nil:
		case store.ErrArenaInsufficient:
			w.sendArenaState(e, "參與分不足。")
			return
		case store.ErrArenaDuplicate:
			w.sendArenaState(e, "這個兌換已處理過。")
			return
		default:
			w.log.Error("擂台兌換失敗", "char", e.name, "err", err)
			w.sendArenaState(e, "兌換失敗，請稍後再試。")
			return
		}
		if reward.Gold > 0 {
			e.char.Gold += reward.Gold
		}
		if def != nil {
			for i := 0; i < max(1, reward.Count); i++ {
				w.addItem(e.inv, w.newItem(def))
			}
			e.char.Items = e.inv.String()
			w.sendInventory(e)
		}
		w.saveProgress(e)
		w.sendStatus(e)
		w.sendArenaState(e, fmt.Sprintf("兌換成功：%s（餘額 %d 分）。", reward.Name, bal))
	})
}

// tickArena 由世界時鐘（5 秒）呼叫：開放/結束公告、清失效排隊、配對、比賽逾時和局。
func (w *World) tickArena() {
	if !w.Arena.Enabled {
		return
	}
	open, mode, endsAt, _ := w.arenaOpenNow()
	key := w.arenaDay() + "|" + mode
	if open && w.arena.announced != key {
		w.arena.announced = key
		msg := fmt.Sprintf("【PvP 擂台】今晚 %s 擂台開放排隊！系統選單「PvP 擂台」參加，勝 +%d 分、負 +%d 分，可兌換獎勵。",
			mode, w.Arena.WinPoints, w.Arena.LosePoints)
		if !endsAt.IsZero() {
			msg += fmt.Sprintf("（至 %s 香港時間）", endsAt.In(arenaHKLoc).Format("15:04"))
		}
		cm := &proto.ChatMsg{Channel: "world", Text: msg, Color: 4}
		for _, p := range w.players {
			p.client.Send(cm)
		}
	}
	if !open && w.arena.announced != "" && len(w.arena.queue) > 0 {
		for _, e := range w.arena.queue {
			w.sendArenaState(e, "擂台已結束，排隊取消。")
		}
		w.arena.queue = nil
	}
	if open {
		w.arenaTryMatch()
	}
	// 比賽逾時：和局結算，強制結束戰鬥
	if w.Arena.MatchMaxMin > 0 {
		for _, m := range w.arena.matches {
			if w.now().Sub(m.started) > time.Duration(w.Arena.MatchMaxMin)*time.Minute && len(m.room.members) > 0 {
				m.room.arenaDraw = true
				w.endBattle(m.room, -1)
			}
		}
	}
}

// gmArena 是 GM /arena start [1v1|5v5]|stop|status（審計由 gmCommand 包裝）。
func (w *World) gmArena(e *entity, args []string) string {
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	switch action {
	case "start":
		mode := "1v1"
		if len(args) > 1 {
			mode = args[1]
		}
		if mode != "1v1" && mode != "5v5" {
			return "用法：/arena start [1v1|5v5]、/arena stop、/arena status"
		}
		w.arena.gmOpen, w.arena.gmMode = true, mode
		w.arena.announced = "" // 讓 tick 公告
		w.tickArena()
		return fmt.Sprintf("擂台已手動開啟（%s），排隊 %d 人。", mode, len(w.arena.queue))
	case "stop":
		w.arena.gmOpen = false
		for _, q := range w.arena.queue {
			w.sendArenaState(q, "擂台已由 GM 關閉，排隊取消。")
		}
		w.arena.queue = nil
		return "擂台手動開啟已關閉（排程時間內仍會照常開放，進行中比賽不受影響）。"
	case "status":
		open, mode, endsAt, next := w.arenaOpenNow()
		return fmt.Sprintf("擂台 open=%v mode=%s 排隊=%d 進行中=%d 結束=%s 下一場=%s 每日上限=%d",
			open, mode, len(w.arena.queue), len(w.arena.matches),
			endsAt.In(arenaHKLoc).Format("15:04"), next.In(arenaHKLoc).Format("01-02 15:04"), w.Arena.DailyCap)
	default:
		return "用法：/arena start [1v1|5v5]、/arena stop、/arena status"
	}
}
