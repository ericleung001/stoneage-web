package world

// 每日登入獎勵與禮包碼（額外新功能，server-authoritative）：
//   - 每日獎勵按香港日期（config rules.rewards.timezone，預設 Asia/Hong_Kong）計算，
//     每帳號每日領一次，連續登入天數（streak）決定獎勵表第幾日，超過表長就循環。
//     防重複靠 store 的 (account_id, claim_date) 主鍵，多線 / 多角色同時領只有一筆成功。
//   - 禮包碼由 GM 用 /gift create 批量生成，明文只回給 GM 一次，資料庫只存 SHA-256 雜湊；
//     可設到期日與每碼可用次數，每帳號對同一碼只可兌換一次。
//   - 派獎前先預檢背包空間與石幣上限：放不下就不消耗領取 / 兌換資格，整理好再領。
//     預檢通過後先落帳（寫領取 / 兌換記錄）再派獎，避免競態下重複派獎。
//   - 限速：狀態查詢 / 領取每角色最少隔 1 秒；禮包碼兌換失敗每帳號 10 分鐘最多 5 次
//     （記錄在資料庫，跨線 / 跨角色共用），成功後清零。碼本身 100 bit 隨機，猜不到。

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// RewardGrant / RewardItem 與 store 共用同一形狀（獎勵內容存 JSON 進領取 / 兌換記錄）。
type RewardGrant = store.RewardGrant
type RewardItem = store.RewardItem

// RewardConfig 是 config.yaml rules.rewards（cmd/saserver 開機時設定，之後只讀）。
type RewardConfig struct {
	Enabled  bool          // 每日登入獎勵開關（禮包碼不受影響，GM 不生成就沒有）
	Timezone string        // 每日重置的時區，預設 Asia/Hong_Kong
	Daily    []RewardGrant // 獎勵表：第 n 日（連續登入）領 Daily[(n-1)%len]
}

// DefaultRewardConfig 是預設獎勵表：7 日循環、純石幣、金額保守（公平懷舊，不破壞經濟）。
// 要派道具就在 config 的 daily 某日加 items: [{id: 道具編號, count: 個數}]。
func DefaultRewardConfig() RewardConfig {
	gold := []int{1000, 1500, 2000, 2500, 3000, 4000, 5000}
	daily := make([]RewardGrant, len(gold))
	for i, g := range gold {
		daily[i] = RewardGrant{Gold: g}
	}
	return RewardConfig{Enabled: true, Timezone: "Asia/Hong_Kong", Daily: daily}
}

// ValidateRewardConfig 檢查獎勵表數值（cmd/saserver 開機時 fail-fast）。
func ValidateRewardConfig(c RewardConfig) error {
	if _, err := time.LoadLocation(c.Timezone); err != nil {
		return fmt.Errorf("rules.rewards.timezone %q 不是有效時區", c.Timezone)
	}
	if c.Enabled && len(c.Daily) == 0 {
		return errors.New("rules.rewards.daily 不能是空的（或把 enabled 設 false）")
	}
	if len(c.Daily) > 31 {
		return errors.New("rules.rewards.daily 最多 31 日")
	}
	for i, g := range c.Daily {
		if err := validateGrant(g); err != nil {
			return fmt.Errorf("rules.rewards.daily 第 %d 日：%w", i+1, err)
		}
	}
	return nil
}

func validateGrant(g RewardGrant) error {
	if g.Gold < 0 || g.Gold > 100_000_000 {
		return errors.New("gold 要在 0..100000000")
	}
	if len(g.Items) > 10 {
		return errors.New("items 最多 10 種")
	}
	total := 0
	for _, it := range g.Items {
		if it.ID <= 0 || it.Count < 1 || it.Count > 99 {
			return fmt.Errorf("道具 %d 的個數要在 1..99", it.ID)
		}
		total += it.Count
	}
	if total > 45 {
		return errors.New("道具總數不能超過道具欄格數 45")
	}
	if g.Gold == 0 && len(g.Items) == 0 {
		return errors.New("獎勵不能是空的（gold 與 items 至少一樣）")
	}
	return nil
}

// rewardStore 是 store 的獎勵方法（不進 Store 介面，免得所有測試替身都要補方法）。
type rewardStore interface {
	RewardAccountID(ctx context.Context, name string) (int64, error)
	LastDailyClaim(ctx context.Context, accountID int64) (string, int, bool, error)
	ClaimDailyReward(ctx context.Context, accountID int64, date string, streak int, grant RewardGrant) error
	DeleteDailyClaim(ctx context.Context, accountID int64, date string) (bool, error)
	CreateGiftCodes(ctx context.Context, hashes []string, batch string, grant RewardGrant, maxUses int, expiresAt time.Time, createdBy string) error
	CreateGiftCodesPlain(ctx context.Context, hashes, plains []string, batch string, grant RewardGrant, maxUses int, expiresAt time.Time, createdBy string) error
	ListGiftCodes(ctx context.Context, filter string, offset, limit int, now time.Time) ([]store.GiftCode, int, error)
	PeekGiftCode(ctx context.Context, hash string) (store.GiftCode, error)
	GiftRedeemedBy(ctx context.Context, codeID, accountID int64) (bool, error)
	RedeemGiftCode(ctx context.Context, accountID int64, hash string, now time.Time) (store.GiftCode, error)
	ListGiftBatches(ctx context.Context, limit int) ([]store.GiftBatch, error)
	DisableGiftBatch(ctx context.Context, batch string) (int64, error)
	GiftFailures(ctx context.Context, accountID int64, since time.Time) (int, error)
	RecordGiftFailure(ctx context.Context, accountID int64, now time.Time) error
	ClearGiftFailures(ctx context.Context, accountID int64) error
}

func (w *World) rewards() rewardStore {
	if rs, ok := w.db.(rewardStore); ok {
		return rs
	}
	return nil
}

func (w *World) rewardLoc() *time.Location {
	if loc, err := time.LoadLocation(w.Rules.Rewards.Timezone); err == nil {
		return loc
	}
	loc, _ := time.LoadLocation("Asia/Hong_Kong")
	return loc
}

// rewardToday 是現在在獎勵時區的日期（YYYY-MM-DD）；yesterday 同理。
func (w *World) rewardDates() (today, yesterday string) {
	now := w.now().In(w.rewardLoc())
	return now.Format("2006-01-02"), now.AddDate(0, 0, -1).Format("2006-01-02")
}

// nextStreak 由上次領取日期推算今天領的話是連續第幾日；今天已領回傳當時的 streak。
func nextStreak(lastDate string, lastStreak int, today, yesterday string) (streak int, claimed bool) {
	switch lastDate {
	case today:
		return max(1, lastStreak), true
	case yesterday:
		return max(1, lastStreak) + 1, false
	default:
		return 1, false
	}
}

// grantText 把獎勵內容寫成人話（道具名查定義，查不到就寫編號）。
func (w *World) grantText(g RewardGrant) string {
	var parts []string
	if g.Gold > 0 {
		parts = append(parts, fmt.Sprintf("石幣 %d", g.Gold))
	}
	for _, it := range g.Items {
		name := fmt.Sprintf("道具 %d", it.ID)
		if def := w.game.Items[it.ID]; def != nil {
			name = def.Name
		}
		parts = append(parts, fmt.Sprintf("%s × %d", name, it.Count))
	}
	if len(parts) == 0 {
		return "（無）"
	}
	return strings.Join(parts, "、")
}

// grantFits 預檢獎勵放不放得下：石幣不超上限、道具在背包副本上試放全部成功。
// 回傳放不下的原因（空字串 = 放得下）。道具編號不存在是設定錯誤，也在這裡擋下不消耗資格。
func (w *World) grantFits(e *entity, g RewardGrant) string {
	if g.Gold > 0 && e.char.Gold+g.Gold > maxGold(e.char.Trans) {
		return fmt.Sprintf("石幣會超過上限（身上 %d + 獎勵 %d > 上限 %d），先花掉或存起來再領", e.char.Gold, g.Gold, maxGold(e.char.Trans))
	}
	clone := cloneInventory(e.inv)
	for _, it := range g.Items {
		def := w.game.Items[it.ID]
		if def == nil {
			w.log.Error("獎勵道具編號不存在", "item", it.ID)
			return "獎勵設定有誤（道具不存在），請通知 GM"
		}
		for n := 0; n < it.Count; n++ {
			if w.addItem(clone, w.newItem(def)) < 0 {
				return "道具欄已滿，整理好再領（獎勵不會消失）"
			}
		}
	}
	return ""
}

// applyGrant 真的派獎（落帳之後才叫）：加石幣、放道具、同步存檔並通知客戶端。
func (w *World) applyGrant(e *entity, g RewardGrant) {
	e.char.Gold += g.Gold
	for _, it := range g.Items {
		def := w.game.Items[it.ID]
		if def == nil {
			continue // grantFits 已擋過，這裡只是防禦
		}
		for n := 0; n < it.Count; n++ {
			if w.addItem(e.inv, w.newItem(def)) < 0 {
				w.log.Error("派獎時道具欄滿了（預檢後狀態變了）", "char", e.name, "item", it.ID)
				break
			}
		}
	}
	e.char.Items = e.inv.String()
	// 同步存檔：獎勵已落帳消耗資格，存檔不能只靠非同步佇列（崩潰會遺失已領的獎勵）
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := w.db.SaveProgress(ctx, e.char); err != nil {
		w.log.Error("派獎存檔失敗（下線 / 定期存檔會再存）", "char", e.name, "err", err)
	}
	w.sendInventory(e)
	w.sendStatus(e)
}

// rewardStatus 組 RewardStatus 訊息（message 是這次操作結果，空 = 純查詢）。
func (w *World) rewardStatus(e *entity, message string) *proto.RewardStatus {
	cfg := w.Rules.Rewards
	today, yesterday := w.rewardDates()
	st := &proto.RewardStatus{Enabled: cfg.Enabled && len(cfg.Daily) > 0, Today: today, Message: message, Rewards: []string{}}
	for _, g := range cfg.Daily {
		st.Rewards = append(st.Rewards, w.grantText(g))
	}
	st.Cycle = len(cfg.Daily)
	rs := w.rewards()
	if rs == nil || st.Cycle == 0 {
		return st
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	last, lastStreak, found, err := rs.LastDailyClaim(ctx, e.char.AccountID)
	if err != nil {
		w.log.Error("讀每日獎勵狀態失敗", "char", e.name, "err", err)
		return st
	}
	if !found {
		st.Streak, st.Day = 0, 1
		return st
	}
	streak, claimed := nextStreak(last, lastStreak, today, yesterday)
	st.Claimed = claimed
	if claimed {
		st.Streak = streak
	} else {
		st.Streak = streak - 1 // 還沒領：顯示目前累積的連續天數
	}
	st.Day = (streak-1)%st.Cycle + 1
	return st
}

const rewardReqGap = time.Second

// rewardRateOK 查詢 / 領取的每角色限速（兌換另有失敗次數限制）。
func (w *World) rewardRateOK(e *entity) bool {
	now := w.now()
	if now.Sub(e.rewardAt) < rewardReqGap {
		return false
	}
	e.rewardAt = now
	return true
}

// RewardReq 是打開獎勵窗口時要狀態。
func (w *World) RewardReq(charID int) {
	w.Do(func() {
		if e := w.players[charID]; e != nil && w.rewardRateOK(e) {
			e.client.Send(w.rewardStatus(e, ""))
		}
	})
}

// RewardClaim 領今日的每日登入獎勵。
func (w *World) RewardClaim(charID int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil || !w.rewardRateOK(e) {
			return
		}
		cfg := w.Rules.Rewards
		fail := func(msg string) {
			e.client.Send(w.rewardStatus(e, msg))
			w.sysMsg(e, msg, colorRed)
		}
		if !cfg.Enabled || len(cfg.Daily) == 0 {
			fail("每日登入獎勵未開放。")
			return
		}
		rs := w.rewards()
		if rs == nil {
			fail("獎勵系統暫時不能用。")
			return
		}
		today, yesterday := w.rewardDates()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		last, lastStreak, found, err := rs.LastDailyClaim(ctx, e.char.AccountID)
		if err != nil {
			w.log.Error("讀每日獎勵狀態失敗", "char", e.name, "err", err)
			fail("獎勵系統暫時不能用。")
			return
		}
		streak := 1
		if found {
			var claimed bool
			streak, claimed = nextStreak(last, lastStreak, today, yesterday)
			if claimed {
				fail("今日已經領過了，明天再來。")
				return
			}
		}
		grant := cfg.Daily[(streak-1)%len(cfg.Daily)]
		if why := w.grantFits(e, grant); why != "" {
			fail(why + "。")
			return
		}
		if err := rs.ClaimDailyReward(ctx, e.char.AccountID, today, streak, grant); err != nil {
			if errors.Is(err, store.ErrRewardClaimed) {
				fail("今日已經領過了，明天再來。")
			} else {
				w.log.Error("寫每日獎勵領取失敗", "char", e.name, "err", err)
				fail("獎勵系統暫時不能用。")
			}
			return
		}
		w.applyGrant(e, grant)
		msg := fmt.Sprintf("每日登入獎勵（連續第 %d 日）：%s", streak, w.grantText(grant))
		e.client.Send(w.rewardStatus(e, msg))
		w.sysMsg(e, msg, colorYellow)
		w.log.Info("領每日獎勵", "char", e.name, "account", e.account, "streak", streak, "grant", w.grantText(grant))
	})
}

// ---- 禮包碼 ----

// 碼格式 SA-XXXXX-XXXXX-XXXXX-XXXXX：20 個 Crockford base32 字元（不用 I/L/O/U 免混淆），100 bit 隨機。
const giftAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

var giftCodeRe = regexp.MustCompile(`^[0-9A-HJKMNP-TV-Z]{20}$`)

// normalizeGiftCode 把玩家輸入正規化：去空白 / 連字號、轉大寫、拿掉 SA 前綴。格式不對回空字串。
func normalizeGiftCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.NewReplacer("-", "", " ", "", "\t", "").Replace(s)
	s = strings.TrimPrefix(s, "SA")
	if !giftCodeRe.MatchString(s) {
		return ""
	}
	return s
}

// formatGiftCode 把 20 字元碼寫成 SA-XXXXX-… 形式給 GM 發放。
func formatGiftCode(code string) string {
	var b strings.Builder
	b.WriteString("SA")
	for i := 0; i < len(code); i += 5 {
		b.WriteString("-" + code[i:i+5])
	}
	return b.String()
}

// giftCodeHash 是存進資料庫的雜湊（明文不落庫）。
func giftCodeHash(normalized string) string {
	sum := sha256.Sum256([]byte("stoneage-gift-v1:" + normalized))
	return hex.EncodeToString(sum[:])
}

func newGiftCode() (string, error) {
	var raw [20]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	var b strings.Builder
	for _, v := range raw {
		b.WriteByte(giftAlphabet[int(v)%32]) // 256 可被 32 整除，無偏差
	}
	return b.String(), nil
}

const (
	giftFailLimit  = 5
	giftFailWindow = 10 * time.Minute
)

// GiftRedeem 兌換禮包碼（玩家在獎勵窗口輸入）。
func (w *World) GiftRedeem(charID int, code string) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		rs := w.rewards()
		fail := func(msg string, countFailure bool) {
			if countFailure && rs != nil {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := rs.RecordGiftFailure(ctx, e.char.AccountID, w.now()); err != nil {
					w.log.Error("記禮包碼失敗次數失敗", "char", e.name, "err", err)
				}
			}
			e.client.Send(w.rewardStatus(e, msg))
			w.sysMsg(e, msg, colorRed)
		}
		if rs == nil {
			fail("禮包碼系統暫時不能用。", false)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if n, err := rs.GiftFailures(ctx, e.char.AccountID, w.now().Add(-giftFailWindow)); err == nil && n >= giftFailLimit {
			fail("兌換失敗次數太多，請 10 分鐘後再試。", false)
			return
		}
		normalized := normalizeGiftCode(code)
		if normalized == "" {
			fail("禮包碼格式不對（SA-XXXXX-XXXXX-XXXXX-XXXXX）。", true)
			return
		}
		hash := giftCodeHash(normalized)
		peek, err := rs.PeekGiftCode(ctx, hash)
		if err != nil {
			if errors.Is(err, store.ErrGiftInvalid) {
				fail("禮包碼不存在，請檢查輸入。", true)
			} else {
				w.log.Error("查禮包碼失敗", "char", e.name, "err", err)
				fail("禮包碼系統暫時不能用。", false)
			}
			return
		}
		// 預檢階段先擋明顯不能兌換的情況（背包滿不算失敗、不消耗資格）
		switch {
		case peek.Disabled:
			fail("這個禮包碼已停用。", true)
			return
		case !peek.ExpiresAt.IsZero() && !w.now().Before(peek.ExpiresAt):
			fail("這個禮包碼已過期。", true)
			return
		case peek.MaxUses > 0 && peek.Uses >= peek.MaxUses:
			fail("這個禮包碼已被兌換完。", true)
			return
		}
		if used, err := rs.GiftRedeemedBy(ctx, peek.ID, e.char.AccountID); err == nil && used {
			fail("你已經兌換過這個禮包碼了。", true)
			return
		}
		if why := w.grantFits(e, peek.Grant); why != "" {
			fail(why+"。", false)
			return
		}
		got, err := rs.RedeemGiftCode(ctx, e.char.AccountID, hash, w.now())
		if err != nil {
			switch {
			case errors.Is(err, store.ErrGiftUsed):
				fail("這個禮包碼已被兌換（或你已兌換過）。", true)
			case errors.Is(err, store.ErrGiftExpired):
				fail("這個禮包碼已過期。", true)
			case errors.Is(err, store.ErrGiftDisabled):
				fail("這個禮包碼已停用。", true)
			default:
				w.log.Error("兌換禮包碼失敗", "char", e.name, "err", err)
				fail("禮包碼系統暫時不能用。", false)
			}
			return
		}
		_ = rs.ClearGiftFailures(ctx, e.char.AccountID)
		w.applyGrant(e, got.Grant)
		msg := fmt.Sprintf("禮包碼兌換成功（批次 %s）：%s", got.Batch, w.grantText(got.Grant))
		e.client.Send(w.rewardStatus(e, msg))
		w.sysMsg(e, msg, colorYellow)
		w.log.Info("兌換禮包碼", "char", e.name, "account", e.account, "batch", got.Batch, "grant", w.grantText(got.Grant))
	})
}

// ---- GM 指令（/gift、/daily；經 gmCommand 審計，碼明文不進審計）----

var giftBatchRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

// parseGrantArg 解析 GM 指令的道具參數："-" = 沒有，"1234x5,2345" = 道具編號 x 個數（個數可省略）。
func parseGrantArg(s string) ([]RewardItem, error) {
	if s == "-" || s == "" {
		return nil, nil
	}
	var items []RewardItem
	for _, part := range strings.Split(s, ",") {
		idStr, countStr, hasCount := strings.Cut(part, "x")
		id, err := strconv.Atoi(idStr)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("道具參數 %q 不對", part)
		}
		count := 1
		if hasCount {
			if count, err = strconv.Atoi(countStr); err != nil {
				return nil, fmt.Errorf("道具參數 %q 不對", part)
			}
		}
		items = append(items, RewardItem{ID: id, Count: count})
	}
	return items, nil
}

// gmGift 處理 /gift 子指令。reply 寫審計摘要；生成的碼用 gmReply 逐行送（不進審計 result）。
func (w *World) gmGift(e *entity, f []string, reply func(string, ...any)) {
	rs := w.rewards()
	if rs == nil {
		reply("禮包碼系統暫時不能用")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	sub := ""
	if len(f) > 1 {
		sub = f[1]
	}
	switch sub {
	case "create":
		// /gift create 批次 數量 天數 石幣 [道具] [每碼可用次數]
		if len(f) < 6 {
			reply("用法：/gift create 批次 數量 天數 石幣 [道具編號x個數,...] [每碼可用次數，0=不限]")
			return
		}
		batch := f[2]
		count, err1 := strconv.Atoi(f[3])
		days, err2 := strconv.Atoi(f[4])
		gold, err3 := strconv.Atoi(f[5])
		if !giftBatchRe.MatchString(batch) || err1 != nil || err2 != nil || err3 != nil ||
			count < 1 || count > 200 || days < 1 || days > 3650 {
			reply("參數不對：批次 1..32 字元（英數 - _）、數量 1..200、天數 1..3650")
			return
		}
		var items []RewardItem
		if len(f) > 6 {
			var err error
			if items, err = parseGrantArg(f[6]); err != nil {
				reply("%v（格式：道具編號x個數，逗號分隔，沒有寫 -）", err)
				return
			}
		}
		maxUses := 1
		if len(f) > 7 {
			var err error
			if maxUses, err = strconv.Atoi(f[7]); err != nil || maxUses < 0 || maxUses > 100000 {
				reply("每碼可用次數要在 0..100000（0 = 不限，每帳號仍只可兌換一次）")
				return
			}
		}
		grant := RewardGrant{Gold: gold, Items: items}
		if err := validateGrant(grant); err != nil {
			reply("獎勵內容不對：%v", err)
			return
		}
		for _, it := range items {
			if w.game.Items[it.ID] == nil {
				reply("沒有編號 %d 的道具", it.ID)
				return
			}
		}
		codes := make([]string, 0, count)
		hashes := make([]string, 0, count)
		plains := make([]string, 0, count)
		seen := map[string]bool{}
		for len(codes) < count {
			code, err := newGiftCode()
			if err != nil {
				reply("生成禮包碼失敗：%v", err)
				return
			}
			if seen[code] {
				continue
			}
			seen[code] = true
			codes = append(codes, code)
			hashes = append(hashes, giftCodeHash(code))
			plains = append(plains, formatGiftCode(code))
		}
		expires := w.now().Add(time.Duration(days) * 24 * time.Hour)
		if err := rs.CreateGiftCodesPlain(ctx, hashes, plains, batch, grant, maxUses, expires, e.account); err != nil {
			reply("建立禮包碼失敗：%v", err)
			return
		}
		// 明文只在這裡出現一次；審計只記批次 / 數量 / 內容
		gmReply(e, fmt.Sprintf("【禮包碼】批次 %s 共 %d 個，每個：%s；每碼可用 %s；%s 到期。明文亦可在 GM 禮包碼頁面查看/複製：",
			batch, count, w.grantText(grant), map[bool]string{true: "不限次", false: fmt.Sprintf("%d 次", maxUses)}[maxUses == 0],
			expires.In(w.rewardLoc()).Format("2006-01-02 15:04")))
		for _, code := range codes {
			gmReply(e, "【禮包碼】"+formatGiftCode(code))
		}
		reply("已生成禮包碼批次 %s × %d（%s）", batch, count, w.grantText(grant))
	case "list":
		limit := 10
		if len(f) > 2 {
			if n, err := strconv.Atoi(f[2]); err == nil && n > 0 {
				limit = n
			}
		}
		batches, err := rs.ListGiftBatches(ctx, limit)
		if err != nil {
			reply("查禮包碼批次失敗：%v", err)
			return
		}
		if len(batches) == 0 {
			reply("還沒有任何禮包碼批次")
			return
		}
		for _, b := range batches {
			exp := "不過期"
			if !b.ExpiresAt.IsZero() {
				exp = b.ExpiresAt.In(w.rewardLoc()).Format("2006-01-02") + " 到期"
			}
			gmReply(e, fmt.Sprintf("批次 %s：%d 碼、已兌換 %d 次、已停用 %d 碼、每碼 %s、%s、內容 %s（%s 建立）",
				b.Batch, b.Codes, b.Uses, b.Disabled,
				map[bool]string{true: "不限次", false: fmt.Sprintf("%d 次", b.MaxUses)}[b.MaxUses == 0],
				exp, w.grantText(b.Grant), b.CreatedBy))
		}
		reply("列出 %d 個禮包碼批次", len(batches))
	case "disable":
		if len(f) < 3 {
			reply("用法：/gift disable 批次")
			return
		}
		n, err := rs.DisableGiftBatch(ctx, f[2])
		if err != nil {
			reply("停用批次失敗：%v", err)
			return
		}
		reply("批次 %s 已停用 %d 碼（已兌換的不受影響）", f[2], n)
	default:
		reply("用法：/gift create 批次 數量 天數 石幣 [道具] [每碼次數]、/gift list [筆數]、/gift disable 批次")
	}
}


// ---- GM 禮包碼頁面（GmGiftReq：列表/建立/停用/複製審計；只回 GM）----

const giftPageSize = 12

func (w *World) giftListMsg(e *entity, filter string, page int, message string) *proto.GmGiftList {
	out := &proto.GmGiftList{Entries: []proto.GiftCodeEntry{}, Filter: filter, Message: message}
	rs := w.rewards()
	if rs == nil {
		out.Message = "禮包碼系統暫時不能用"
		return out
	}
	if page < 0 {
		page = 0
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	codes, total, err := rs.ListGiftCodes(ctx, filter, page*giftPageSize, giftPageSize, w.now())
	if err != nil {
		w.log.Error("列禮包碼失敗", "char", e.name, "err", err)
		out.Message = "查禮包碼失敗"
		return out
	}
	out.Total = total
	out.Pages = max(1, (total+giftPageSize-1)/giftPageSize)
	out.Page = min(page, out.Pages-1)
	if out.Page != page { // 超出頁數就重查最後一頁
		codes, _, _ = rs.ListGiftCodes(ctx, filter, out.Page*giftPageSize, giftPageSize, w.now())
	}
	for _, c := range codes {
		status := "可用"
		switch {
		case c.Disabled:
			status = "已停用"
		case !c.ExpiresAt.IsZero() && !w.now().Before(c.ExpiresAt):
			status = "已過期"
		case c.MaxUses > 0 && c.Uses >= c.MaxUses:
			status = "已兌換完"
		case c.Uses > 0:
			status = "已部分兌換"
		}
		exp := "不過期"
		if !c.ExpiresAt.IsZero() {
			exp = c.ExpiresAt.In(w.rewardLoc()).Format("2006-01-02")
		}
		code := c.Code
		if code == "" {
			code = "（舊碼無法顯示明文）"
		}
		out.Entries = append(out.Entries, proto.GiftCodeEntry{
			ID: int(c.ID), Batch: c.Batch, Code: code, Reward: w.grantText(c.Grant),
			Uses: c.Uses, MaxUses: c.MaxUses, Expires: exp,
			Created: c.CreatedAt.In(w.rewardLoc()).Format("2006-01-02"), Status: status,
		})
	}
	return out
}

// GmGift 是 GM 禮包碼頁面的請求。非 GM 一律拒絕並入審計，永不回傳明文。
func (w *World) GmGift(charID int, m *proto.GmGiftReq) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		if !e.gm {
			w.log.Warn("不是 GM 的角色送來 GmGiftReq", "char", e.name, "cmd", m.Cmd)
			w.auditGM(e, "/gift-page "+m.Cmd, "拒絕：不是 GM")
			return
		}
		rs := w.rewards()
		if rs == nil {
			e.client.Send(&proto.GmGiftList{Entries: []proto.GiftCodeEntry{}, Message: "禮包碼系統暫時不能用"})
			return
		}
		filter := m.Filter
		if filter == "" {
			filter = "all"
		}
		switch m.Cmd {
		case "list":
			w.auditGM(e, "/gift-page list "+filter, fmt.Sprintf("查看禮包碼列表第 %d 頁", m.Page+1))
			e.client.Send(w.giftListMsg(e, filter, m.Page, ""))
		case "copy":
			// 客戶端複製後回報入審計（不記碼本身，只記批次/範圍）
			w.auditGM(e, "/gift-page copy "+m.Batch, "複製禮包碼")
		case "disable":
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			n, err := rs.DisableGiftBatch(ctx, m.Batch)
			msg := fmt.Sprintf("批次 %s 已停用 %d 碼", m.Batch, n)
			if err != nil {
				msg = "停用失敗"
			}
			w.auditGM(e, "/gift disable "+m.Batch, msg)
			e.client.Send(w.giftListMsg(e, filter, m.Page, msg))
		case "create":
			msg := w.gmGiftCreate(e, m)
			e.client.Send(w.giftListMsg(e, "all", 0, msg))
		default:
			e.client.Send(w.giftListMsg(e, filter, m.Page, "未知操作"))
		}
	})
}

// gmGiftCreate 由 GM 頁面表單建立禮包碼（道具下拉選一隻 + 數量；石幣可同時有）。
func (w *World) gmGiftCreate(e *entity, m *proto.GmGiftReq) string {
	rs := w.rewards()
	if !giftBatchRe.MatchString(m.Batch) || m.Count < 1 || m.Count > 200 || m.Days < 1 || m.Days > 3650 ||
		m.MaxUses < 0 || m.MaxUses > 100000 {
		w.auditGM(e, "/gift create "+m.Batch, "參數不對")
		return "參數不對：批次 1..32 英數-_、數量 1..200、天數 1..3650、每碼次數 0..100000"
	}
	var items []RewardItem
	if m.Item > 0 {
		if w.game.Items[m.Item] == nil {
			return fmt.Sprintf("沒有編號 %d 的道具", m.Item)
		}
		if m.ItemCount < 1 || m.ItemCount > 99 {
			return "道具數量要在 1..99"
		}
		items = []RewardItem{{ID: m.Item, Count: m.ItemCount}}
	}
	grant := RewardGrant{Gold: m.Gold, Items: items}
	if err := validateGrant(grant); err != nil {
		return "獎勵內容不對：" + err.Error()
	}
	codes, hashes, plains := []string{}, []string{}, []string{}
	seen := map[string]bool{}
	for len(codes) < m.Count {
		code, err := newGiftCode()
		if err != nil {
			return "生成禮包碼失敗"
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		codes = append(codes, code)
		hashes = append(hashes, giftCodeHash(code))
		plains = append(plains, formatGiftCode(code))
	}
	expires := w.now().Add(time.Duration(m.Days) * 24 * time.Hour)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := rs.CreateGiftCodesPlain(ctx, hashes, plains, m.Batch, grant, m.MaxUses, expires, e.account); err != nil {
		w.log.Error("建立禮包碼失敗", "char", e.name, "err", err)
		return "建立禮包碼失敗"
	}
	msg := fmt.Sprintf("已生成批次 %s × %d（%s）", m.Batch, m.Count, w.grantText(grant))
	w.auditGM(e, "/gift create "+m.Batch, msg)
	return msg
}

// gmDaily 處理 /daily 子指令（查 / 重置某帳號今日領取，補償用）。
func (w *World) gmDaily(e *entity, f []string, reply func(string, ...any)) {
	rs := w.rewards()
	if rs == nil {
		reply("獎勵系統暫時不能用")
		return
	}
	if len(f) < 3 || (f[1] != "info" && f[1] != "reset") {
		reply("用法：/daily info 帳號、/daily reset 帳號（刪今日領取記錄，讓他可再領）")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	accountID, err := rs.RewardAccountID(ctx, f[2])
	if err != nil {
		reply("沒有帳號 %s", f[2])
		return
	}
	today, _ := w.rewardDates()
	if f[1] == "reset" {
		done, err := rs.DeleteDailyClaim(ctx, accountID, today)
		if err != nil {
			reply("重置失敗：%v", err)
			return
		}
		if done {
			reply("帳號 %s 今日（%s）領取記錄已刪，可以再領", f[2], today)
		} else {
			reply("帳號 %s 今日（%s）還沒領，不用重置", f[2], today)
		}
		return
	}
	last, streak, found, err := rs.LastDailyClaim(ctx, accountID)
	if err != nil {
		reply("查詢失敗：%v", err)
		return
	}
	if !found {
		reply("帳號 %s 從未領過每日獎勵", f[2])
		return
	}
	reply("帳號 %s 上次領取 %s（連續第 %d 日），今日 %s", f[2], last, streak, map[bool]string{true: "已領", false: "未領"}[last == today])
}
