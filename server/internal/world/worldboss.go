package world

// 世界 Boss（額外新功能）：定時喺指定地圖出現一隻全服共用血量嘅 Boss。
//
// 設計要點：
//   - 所有線路共用一個 WorldBoss 管理器（同 Families 一樣，cmd/saserver 用 ShareWorldBoss 共用）：
//     Boss 喺每條線嘅同一地圖各企一隻，但血量、參與者、擊殺狀態全服得一份。
//   - 同一時間全服只准一隊挑戰（busy 鎖）：打唔死 / 逃走 / 團滅之後，扣咗嘅血保留，
//     下一隊繼續打；咁先至係「世界」Boss，而唔係每隊一隻獨立怪。戰鬥本身完全重用
//     startBattleWith（NPC 戰鬥嗰條路），Boss 唔可以捕捉、冇戰利品、冇戰鬥經驗，
//     獎勵只經下面嘅台賬派，唔會因為重複開打而刷到。
//   - 參與追蹤：入過 Boss 戰嘅角色（以帳號為單位）記低累計傷害（成隊傷害計俾每個入場成員，
//     因為戰鬥系統冇逐人傷害歸屬）；擊殺嗰場嘅入場成員另外有擊殺獎。
//   - 派獎防重：store.ClaimWorldBossReward 原子登記（UNIQUE(event_key, account_id)），
//     登記成功先派金幣 / 經驗 / 道具；同一 IP 同一場最多 MaxRewardPerIP 個帳號領獎
//     （防多開；共用 IP 玩家多嘅服可以調大，-1 不限）。擊殺時唔在線嘅參與者唔派、
//     亦唔消耗台賬（公告會講明要留喺線上領獎）。
//   - 排程以 config 嘅時區（預設 Asia/Hong_Kong）計：到鐘自動出現、逾時（DurationMinutes）
//     自動消失；GM 可以 /boss start|stop|status 手動開 / 停 / 查（審計照 gmCommand 嗰層記）。

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	_ "time/tzdata" // Windows / 精簡容器冇系統 tzdata 時都載入到 Asia/Hong_Kong

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// BossConfig 是 config.yaml 的 worldBoss（cmd/saserver 在開機時設定到每條線，之後唯讀）。
type BossConfig struct {
	Enabled  bool     // 定時出現開關（GM 手動 /boss start 唔受呢個影響）
	Name     string   // 公告與地圖上顯示嘅名；空 = 用敵人模板名
	EnemyID  int      // enemy1.txt 嘅敵人編號（外形、技能、行動方針跟佢）
	Level    int      // Boss 等級
	Floor    int      // 出現樓層
	X, Y     int      // 出現座標（唔可走時自動喺附近搵可走格，公告用實際座標）
	HP       int      // 血量上限；0 = 敵人天然血量 × HPMultiplier
	HPMult   float64  // 血量倍率（HP > 0 時忽略）
	AtkMult  float64  // 攻擊倍率
	DefMult  float64  // 防禦倍率
	Times    []string // 每日出現時間 "20:00"（Timezone 時區）
	Weekdays []int    // 邊幾日出現（0 = 星期日 .. 6 = 星期六）；空 = 每日
	Timezone string   // 排程時區，預設 Asia/Hong_Kong
	Duration int      // 出現後幾多分鐘未打死就消失
	// 獎勵：參與獎俾所有達 MinDamage 嘅參與帳號，擊殺獎再加俾擊殺嗰場入場成員；Item 0 = 無道具
	PartGold, PartExp, PartItem int
	KillGold, KillExp, KillItem int
	MinDamage                   int // 參與獎門檻（累計傷害）；0 = 入過場就算
	MaxRewardPerIP              int // 同一 IP 同一場最多幾多個帳號領獎；0 = 預設 2，-1 = 不限（防多開）
}

// DefaultBossConfig 是預設世界 Boss：排程預設關閉（config.yaml 開 enabled 先定時出現），
// GM 隨時可以 /boss start 手動開一場嚟試。
func DefaultBossConfig() BossConfig {
	return BossConfig{
		Enabled: false, Name: "世界Boss・青龍", EnemyID: 1031, Level: 60,
		Floor: 1006, X: 18, Y: 22, HP: 30000, HPMult: 1, AtkMult: 1, DefMult: 1,
		Times: []string{"20:00", "21:30"}, Timezone: "Asia/Hong_Kong", Duration: 30,
		PartGold: 5000, PartExp: 20000, KillGold: 20000, KillExp: 50000,
		MinDamage: 1, MaxRewardPerIP: 2,
	}
}

// Validate 檢查設定（cmd/saserver 開機時用，寫錯拒絕啟動好過到鐘先發現冇 Boss）。
func (c BossConfig) Validate() error {
	switch {
	case c.EnemyID <= 0:
		return fmt.Errorf("worldBoss.enemyId 要大過 0")
	case c.Level < 1 || c.Level > MaxLevel:
		return fmt.Errorf("worldBoss.level 要在 1..%d", MaxLevel)
	case c.Floor <= 0:
		return fmt.Errorf("worldBoss.floor 要大過 0")
	case c.HP < 0 || c.HPMult <= 0 || c.HPMult > 1000 || c.AtkMult <= 0 || c.AtkMult > 100 || c.DefMult <= 0 || c.DefMult > 100:
		return fmt.Errorf("worldBoss.hp 不能是負數，hpMultiplier / atkMultiplier / defMultiplier 要大過 0")
	case c.Duration < 1 || c.Duration > 1440:
		return fmt.Errorf("worldBoss.durationMinutes 要在 1..1440")
	case c.PartGold < 0 || c.PartExp < 0 || c.PartItem < 0 || c.KillGold < 0 || c.KillExp < 0 || c.KillItem < 0 || c.MinDamage < 0:
		return fmt.Errorf("worldBoss 獎勵與 minDamage 不能是負數")
	case c.MaxRewardPerIP < -1:
		return fmt.Errorf("worldBoss.maxRewardPerIP 要是 -1（不限）或以上")
	}
	if _, err := c.location(); err != nil {
		return err
	}
	for _, t := range c.Times {
		if _, _, err := parseBossTime(t); err != nil {
			return err
		}
	}
	for _, d := range c.Weekdays {
		if d < 0 || d > 6 {
			return fmt.Errorf("worldBoss.weekdays 要在 0..6（0 = 星期日）")
		}
	}
	return nil
}

func (c BossConfig) location() (*time.Location, error) {
	tz := strings.TrimSpace(c.Timezone)
	if tz == "" {
		tz = "Asia/Hong_Kong"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, fmt.Errorf("worldBoss.timezone %q 載入不到：%w", tz, err)
	}
	return loc, nil
}

func parseBossTime(s string) (int, int, error) {
	t, err := time.Parse("15:04", strings.TrimSpace(s))
	if err != nil {
		return 0, 0, fmt.Errorf("worldBoss.times 的 %q 要是 \"20:00\" 格式", s)
	}
	return t.Hour(), t.Minute(), nil
}

// slotAt 回傳 now 是否落在某個排程時段 [開始, 開始+Duration) 入面（跨午夜都計），
// 以及嗰場嘅 event_key（同一時段只開一場，靠 key 防重複觸發）。
func (c BossConfig) slotAt(now time.Time) (key string, start time.Time, ok bool) {
	loc, err := c.location()
	if err != nil || len(c.Times) == 0 {
		return "", time.Time{}, false
	}
	local := now.In(loc)
	for _, dayOffset := range []int{0, -1} {
		day := local.AddDate(0, 0, dayOffset)
		if len(c.Weekdays) > 0 && !slices.Contains(c.Weekdays, int(day.Weekday())) {
			continue
		}
		for _, ts := range c.Times {
			h, m, err := parseBossTime(ts)
			if err != nil {
				continue
			}
			s := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
			if !now.Before(s) && now.Before(s.Add(time.Duration(c.Duration)*time.Minute)) {
				return "boss-" + s.Format("2006-01-02T15:04"), s, true
			}
		}
	}
	return "", time.Time{}, false
}

func (c BossConfig) maxPerIP() int {
	if c.MaxRewardPerIP == 0 {
		return 2
	}
	if c.MaxRewardPerIP < 0 {
		return 0 // store 約定：0 = 不限
	}
	return c.MaxRewardPerIP
}

// bossParticipant 係一個參與帳號嘅記錄（以帳號為單位，同一帳號換角色入場都係同一份）。
type bossParticipant struct {
	accountID int64
	charID    int
	name, ip  string
	damage    int
	kill      bool // 擊殺嗰場嘅入場成員
	world     *World
}

type bossEvent struct {
	key, name, floorName string
	cfg                  BossConfig
	floor, x, y          int
	sprite               int
	hp, maxHP            int
	started, ends        time.Time
	participants         map[int64]*bossParticipant
	busy                 bool // 有一隊打緊（全服同時只准一隊）
	done, killed         bool
	seq                  int
}

// WorldBoss 係全服共用嘅 Boss 管理器（鎖保護；各線世界協程經 post 收到出現 / 消失 / 派獎）。
type WorldBoss struct {
	mu       sync.Mutex
	worlds   []*World
	ev       *bossEvent
	lastSlot string // 上一個排程時段 key（同一時段唔重開，GM 停咗都唔會即刻再彈出嚟）
	seq      int
}

// WorldBossManager 回傳呢條線用嘅管理器；ShareWorldBoss 讓幾條線共用同一份（cmd/saserver 喺 Run 之前設定）。
func (w *World) WorldBossManager() *WorldBoss { return w.boss }
func (w *World) ShareWorldBoss(b *WorldBoss) {
	w.boss = b
	b.mu.Lock()
	if !slices.Contains(b.worlds, w) {
		b.worlds = append(b.worlds, w)
	}
	b.mu.Unlock()
}

func (b *WorldBoss) snapshotLocked(state string) *proto.WorldBoss {
	ev := b.ev
	if ev == nil {
		return &proto.WorldBoss{State: state}
	}
	return &proto.WorldBoss{State: state, Name: ev.name, Floor: ev.floor, FloorName: ev.floorName,
		X: ev.x, Y: ev.y, HP: max(0, ev.hp), MaxHp: ev.maxHP, EndsAt: int(ev.ends.Unix()),
		Participants: len(ev.participants)}
}

// activeSnapshot 俾啱啱上線嘅玩家：Boss 在場先有嘢送。
func (b *WorldBoss) activeSnapshot() *proto.WorldBoss {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.ev == nil || b.ev.done {
		return nil
	}
	return b.snapshotLocked("active")
}

// bossSpot 搵 Boss 企嘅格：設定座標可走就用佢，唔得就向外一圈圈搵最近可走格。
func (w *World) bossSpot(cfg BossConfig) (int, int, bool) {
	f := w.game.Floors[cfg.Floor]
	if f == nil {
		return 0, 0, false
	}
	for r := 0; r <= 8; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if max(abs(dx), abs(dy)) != r {
					continue
				}
				if x, y := cfg.X+dx, cfg.Y+dy; w.game.Tiles.Walkable(f, x, y) {
					if _, warp := w.game.WarpAt(cfg.Floor, x, y); !warp {
						return x, y, true
					}
				}
			}
		}
	}
	return 0, 0, false
}

// bossFighter 照設定造一隻 Boss 戰鬥單位（血量由管理器嘅剩餘血量覆寫）。
func (w *World) bossFighter(cfg BossConfig, hp, maxHP int) *battle.Fighter {
	en := w.game.Battle.Enemies[cfg.EnemyID]
	if en == nil || w.game.Battle.Temps[en.TempNo] == nil {
		return nil
	}
	s := battle.EnemySpec{Enemy: en, Temp: w.game.Battle.Temps[en.TempNo], Level: cfg.Level}
	f := battle.NewEnemy(s, battle.EnemySlot(0), w.game.Battle.Skills, w.rnd)
	if cfg.Name != "" {
		f.Name = cfg.Name
	}
	f.MaxHP, f.HP = maxHP, hp
	f.Atk = max(1, int(float64(f.Atk)*cfg.AtkMult))
	f.Def = int(float64(f.Def) * cfg.DefMult)
	f.Exp, f.Drops = 0, nil // 獎勵只經台賬派，唔好俾戰鬥結算另外派一份
	if f.Seed != nil {
		f.Seed.Capture = false // 世界 Boss 唔可以捉
	}
	return f
}

// startBoss 開一場 Boss（排程或 GM 手動）：成功回傳公告文字，失敗回傳原因。
// key 係 event_key（排程用時段、手動用時間戳），台賬靠佢防重派。
func (w *World) startBoss(key string, ends time.Time) (string, bool) {
	cfg := w.Boss
	if err := cfg.Validate(); err != nil {
		return err.Error(), false
	}
	if w.game.Battle == nil || w.game.Battle.Enemies[cfg.EnemyID] == nil {
		return fmt.Sprintf("沒有編號 %d 的敵人，世界 Boss 開不了", cfg.EnemyID), false
	}
	x, y, ok := w.bossSpot(cfg)
	if !ok {
		return fmt.Sprintf("樓層 %d (%d,%d) 附近沒有可站的位置，世界 Boss 開不了", cfg.Floor, cfg.X, cfg.Y), false
	}
	sample := w.bossFighter(cfg, 1, 1)
	maxHP := cfg.HP
	if maxHP <= 0 {
		en := w.game.Battle.Enemies[cfg.EnemyID]
		natural := battle.NewEnemy(battle.EnemySpec{Enemy: en, Temp: w.game.Battle.Temps[en.TempNo], Level: cfg.Level},
			battle.EnemySlot(0), w.game.Battle.Skills, w.rnd)
		maxHP = max(1, int(float64(natural.MaxHP)*cfg.HPMult))
	}
	b := w.boss
	b.mu.Lock()
	if b.ev != nil && !b.ev.done {
		b.mu.Unlock()
		return "世界 Boss 已經在場了", false
	}
	if key != "" && key == b.lastSlot {
		b.mu.Unlock()
		return "這個時段的世界 Boss 已經開過了", false
	}
	b.seq++
	ev := &bossEvent{key: key, name: sample.Name, floorName: w.game.Floors[cfg.Floor].Name,
		cfg: cfg, floor: cfg.Floor, x: x, y: y, sprite: sample.Sprite,
		hp: maxHP, maxHP: maxHP, started: w.now(), ends: ends,
		participants: map[int64]*bossParticipant{}, seq: b.seq}
	b.ev = ev
	if strings.HasPrefix(key, "boss-") {
		b.lastSlot = key
	}
	worlds := append([]*World(nil), b.worlds...)
	snap := b.snapshotLocked("spawn")
	b.mu.Unlock()
	text := fmt.Sprintf("【世界Boss】%s 出現在 %s（樓層 %d，座標 %d,%d）！血量 %d，%s 前未打倒就會消失。組隊去點佢就可以挑戰，參與同擊殺都有獎勵（擊殺時要留在線上領獎）。",
		ev.name, ev.floorName, ev.floor, ev.x, ev.y, ev.maxHP, ends.Format("15:04"))
	for _, o := range worlds {
		o.post(func() { o.spawnBossEntity(ev, snap, text) })
	}
	w.log.Info("世界 Boss 出現", "key", key, "name", ev.name, "floor", ev.floor, "x", x, "y", y, "hp", maxHP)
	return text, true
}

// spawnBossEntity 喺呢條線放低 Boss 實體並公告（世界協程入面行）。
func (w *World) spawnBossEntity(ev *bossEvent, snap *proto.WorldBoss, text string) {
	w.removeBossEntity()
	e := &entity{id: 2_000_000 + ev.seq, kind: "npc", name: ev.name, sprite: ev.sprite,
		floor: ev.floor, x: ev.x, y: ev.y, level: ev.cfg.Level, worldBoss: true}
	w.bossEnt = e
	w.addToFloor(e)
	w.announce(e)
	w.broadcastBoss(snap, text)
}

func (w *World) removeBossEntity() {
	if w.bossEnt != nil {
		w.removeFromFloor(w.bossEnt)
		w.bossEnt = nil
	}
}

// broadcastBoss 俾呢條線所有玩家送 Boss 狀態 + 公告文字（文字空就只送狀態）。
func (w *World) broadcastBoss(snap *proto.WorldBoss, text string) {
	for _, p := range w.players {
		p.client.Send(snap)
		if text != "" {
			p.client.Send(&proto.ChatMsg{Channel: "world", From: "世界Boss", Text: text, Color: colorRed})
		}
	}
}

// stopBoss 停掉在場 Boss（GM 手動或逾時）：唔派獎；打緊嗰場照打完但唔計獎。
func (w *World) stopBoss(reason string) bool {
	b := w.boss
	b.mu.Lock()
	ev := b.ev
	if ev == nil || ev.done {
		b.mu.Unlock()
		return false
	}
	ev.done = true
	worlds := append([]*World(nil), b.worlds...)
	snap := b.snapshotLocked("despawn")
	b.mu.Unlock()
	text := fmt.Sprintf("【世界Boss】%s %s，已經消失了。", ev.name, reason)
	for _, o := range worlds {
		o.post(func() { o.removeBossEntity(); o.broadcastBoss(snap, text) })
	}
	w.log.Info("世界 Boss 消失", "key", ev.key, "reason", reason)
	return true
}

// tickWorldBoss 每 5 秒檢查排程與逾時（World.Run 嘅 clock tick 叫；每條線都叫，管理器鎖保證只開一場）。
func (w *World) tickWorldBoss() {
	cfg := w.Boss
	now := w.now()
	b := w.boss
	b.mu.Lock()
	expired := b.ev != nil && !b.ev.done && !now.Before(b.ev.ends)
	b.mu.Unlock()
	if expired {
		w.stopBoss("逾時未被打倒")
		return
	}
	if !cfg.Enabled {
		return
	}
	if key, start, ok := cfg.slotAt(now); ok {
		w.startBoss(key, start.Add(time.Duration(cfg.Duration)*time.Minute))
	}
}

// bossStatus 俾 GM /boss status 嘅一行狀態。
func (w *World) bossStatus() string {
	b := w.boss
	b.mu.Lock()
	defer b.mu.Unlock()
	ev := b.ev
	if ev == nil || ev.done {
		next := ""
		if w.Boss.Enabled {
			next = fmt.Sprintf("（排程 %s %s）", strings.Join(w.Boss.Times, "/"), w.Boss.Timezone)
		}
		return "世界 Boss 不在場" + next
	}
	return fmt.Sprintf("世界 Boss %s 在 %s（樓層 %d，%d,%d），血量 %d/%d，參與帳號 %d 個，%s 消失%s",
		ev.name, ev.floorName, ev.floor, ev.x, ev.y, max(0, ev.hp), ev.maxHP,
		len(ev.participants), ev.ends.Format("15:04"), map[bool]string{true: "，有一隊挑戰中", false: ""}[ev.busy])
}

// bossBattle 係玩家點 Boss（或走到佢身上）開打：全服同時一隊，入場成員即刻登記參與。
func (w *World) bossBattle(p *entity) {
	if p.fight != nil || p.busy() {
		return
	}
	if p.isFollower() {
		w.sysMsg(p, "隊員不能開打，請隊長點世界 Boss。", colorYellow)
		return
	}
	b := w.boss
	members := w.battleMembers(p, false) // 陪練唔打世界 Boss
	b.mu.Lock()
	ev := b.ev
	switch {
	case ev == nil || ev.done:
		b.mu.Unlock()
		w.sysMsg(p, "世界 Boss 已經消失了。", colorYellow)
		return
	case ev.busy:
		b.mu.Unlock()
		w.sysMsg(p, "已經有一隊挑戰緊世界 Boss，等佢哋打完先。", colorYellow)
		return
	}
	ev.busy = true
	startHP := ev.hp
	for _, m := range members {
		part := ev.participants[m.char.AccountID]
		if part == nil {
			part = &bossParticipant{accountID: m.char.AccountID}
			ev.participants[m.char.AccountID] = part
		}
		part.charID, part.name, part.ip, part.world = int(m.char.ID), m.name, m.ip, w
	}
	key := ev.key
	b.mu.Unlock()

	fighter := w.bossFighter(ev.cfg, startHP, ev.maxHP)
	room := w.startBattleWithCompanions(p, []*battle.Fighter{fighter}, w.bossEnt, func(string, []*entity) {}, false) // 陪練唔打世界 Boss // onEnd 非 nil：唔判定偷襲
	if room == nil {
		b.mu.Lock()
		ev.busy = false
		b.mu.Unlock()
		return
	}
	room.onDone = func() { w.finishBossBattle(key, startHP, fighter, members) }
}

// finishBossBattle 一場 Boss 戰打完（贏 / 輸 / 逃 / 下線都經 battleRoom.onDone 嚟）：
// 扣血、記傷害；打死就全服公告、消失、派獎。
func (w *World) finishBossBattle(key string, startHP int, fighter *battle.Fighter, members []*entity) {
	b := w.boss
	damage := max(0, startHP-max(0, fighter.HP))
	b.mu.Lock()
	ev := b.ev
	if ev == nil || ev.key != key {
		b.mu.Unlock()
		return
	}
	ev.busy = false
	if ev.done { // 打緊嗰陣被 GM 停 / 逾時：唔計血唔派獎
		b.mu.Unlock()
		return
	}
	ev.hp = max(0, fighter.HP)
	for _, m := range members {
		if part := ev.participants[m.char.AccountID]; part != nil {
			part.damage += damage
		}
	}
	killed := ev.hp <= 0
	var parts []*bossParticipant
	if killed {
		ev.done, ev.killed = true, true
		for _, m := range members {
			if part := ev.participants[m.char.AccountID]; part != nil {
				part.kill = true
			}
		}
		for _, part := range ev.participants {
			if part.damage >= ev.cfg.MinDamage || part.kill {
				cp := *part
				parts = append(parts, &cp)
			}
		}
		// 傷害高嘅先領（IP 上限撞到時，貢獻大嘅優先）
		slices.SortFunc(parts, func(a, c *bossParticipant) int {
			if a.damage != c.damage {
				return c.damage - a.damage
			}
			return a.charID - c.charID
		})
	}
	worlds := append([]*World(nil), b.worlds...)
	state := "update"
	if killed {
		state = "kill"
	}
	snap := b.snapshotLocked(state)
	b.mu.Unlock()

	if !killed {
		text := fmt.Sprintf("【世界Boss】%s 仲有 %d/%d 血（%d%%），參與帳號 %d 個，繼續挑戰！",
			ev.name, ev.hp, ev.maxHP, ev.hp*100/max(1, ev.maxHP), snap.Participants)
		for _, o := range worlds {
			o.post(func() { o.broadcastBoss(snap, text) })
		}
		return
	}
	text := fmt.Sprintf("【世界Boss】%s 已被打倒！參與帳號 %d 個，獎勵派緊俾在線嘅參與者。", ev.name, len(parts))
	for _, o := range worlds {
		o.post(func() { o.removeBossEntity(); o.broadcastBoss(snap, text) })
	}
	w.log.Info("世界 Boss 被打倒", "key", key, "participants", len(parts))
	for _, part := range parts {
		part.world.post(func() { part.world.grantBossReward(ev, part) })
	}
}

// grantBossReward 派獎俾一個參與帳號（喺佢所在線嘅世界協程行）：先原子登記台賬，成功先派。
func (w *World) grantBossReward(ev *bossEvent, part *bossParticipant) {
	e := w.players[part.charID]
	if e == nil || e.char.AccountID != part.accountID {
		return // 唔在線（或換咗角色）唔派，亦唔消耗台賬
	}
	cfg := ev.cfg
	gold, exp, item := cfg.PartGold, cfg.PartExp, cfg.PartItem
	if part.kill {
		gold, exp = gold+cfg.KillGold, exp+cfg.KillExp
		if cfg.KillItem > 0 {
			item = cfg.KillItem
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ok, err := w.db.ClaimWorldBossReward(ctx, store.WorldBossClaim{
		EventKey: ev.key, AccountID: part.accountID, CharID: int64(part.charID), IP: part.ip,
		Gold: gold, Exp: exp, ItemID: item, Kill: part.kill}, cfg.maxPerIP())
	if err != nil {
		w.log.Error("世界 Boss 派獎登記失敗", "key", ev.key, "char", e.name, "err", err)
		w.sysMsg(e, "世界 Boss 獎勵登記失敗，請通知 GM。", colorRed)
		return
	}
	if !ok {
		w.sysMsg(e, "世界 Boss 獎勵：呢個帳號（或同一 IP）今場已經領過，唔會重派。", colorYellow)
		return
	}
	var got []string
	if gold > 0 {
		before := e.char.Gold
		e.char.Gold = min(maxGold(e.char.Trans), e.char.Gold+gold)
		got = append(got, fmt.Sprintf("石幣 %d", e.char.Gold-before))
	}
	if exp > 0 {
		ups := w.gainExp(e, exp)
		got = append(got, fmt.Sprintf("經驗 %d", exp))
		if ups > 0 {
			got = append(got, fmt.Sprintf("升咗 %d 級", ups))
		}
	}
	if item > 0 {
		if def := w.game.Items[item]; def != nil && w.addItem(e.inv, w.newItem(def)) >= 0 {
			e.char.Items = e.inv.String()
			w.sendInventory(e)
			got = append(got, def.Name)
		} else {
			got = append(got, "道具欄已滿，道具未發放")
		}
	}
	w.sendStatus(e)
	w.saveProgress(e)
	kind := "參與獎"
	if part.kill {
		kind = "參與 + 擊殺獎"
	}
	w.sysMsg(e, fmt.Sprintf("世界 Boss %s：%s（累計傷害 %d）。", kind, strings.Join(got, "、"), part.damage), colorYellow)
}
