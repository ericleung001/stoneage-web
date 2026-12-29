package world

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// rewardWorld 建一個時間可控的世界：now 由測試推進（香港時間）。
func rewardWorld(t *testing.T) (*World, store.Store, *time.Time) {
	t.Helper()
	w, db, _ := setup(t)
	loc, _ := time.LoadLocation("Asia/Hong_Kong")
	now := time.Date(2026, 12, 28, 10, 0, 0, 0, loc)
	w.Do(func() { w.now = func() time.Time { return now } })
	return w, db, &now
}

func enterReward(t *testing.T, w *World, db store.Store, name string) (int, *gmClient) {
	t.Helper()
	c := newChar(t, db, name, 1000, 47, 82)
	cl := &gmClient{account: name}
	w.Enter(c, cl)
	w.Do(func() {})
	cl.take()
	return int(c.ID), cl
}

func goldOf(w *World, id int) int {
	gold := -1
	w.Do(func() { gold = w.players[id].char.Gold })
	return gold
}

func lastRewardStatus(t *testing.T, cl *gmClient) *proto.RewardStatus {
	t.Helper()
	var st *proto.RewardStatus
	for _, m := range cl.take() {
		if v, ok := m.(*proto.RewardStatus); ok {
			st = v
		}
	}
	if st == nil {
		t.Fatal("應收到 RewardStatus")
	}
	return st
}

func TestDailyRewardClaimStreakAndDuplicate(t *testing.T) {
	w, db, now := rewardWorld(t)
	id, cl := enterReward(t, w, db, "dailyhero")

	w.RewardReq(id)
	st := lastRewardStatus(t, cl)
	if !st.Enabled || st.Claimed || st.Day != 1 || st.Cycle != 7 || st.Today != "2026-12-28" {
		t.Fatalf("初始狀態不對：%+v", st)
	}
	*now = now.Add(2 * time.Second)
	w.RewardClaim(id)
	st = lastRewardStatus(t, cl)
	if !st.Claimed || st.Streak != 1 || goldOf(w, id) != 1000 {
		t.Fatalf("第一日應領 1000：%+v gold=%d", st, goldOf(w, id))
	}
	// 同日再領：不重複派
	*now = now.Add(2 * time.Second)
	w.RewardClaim(id)
	st = lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "已經領過") || goldOf(w, id) != 1000 {
		t.Fatalf("同日重領不應再派：%+v gold=%d", st, goldOf(w, id))
	}
	// 次日（香港日期）：連續第 2 日領 1500
	*now = now.Add(24 * time.Hour)
	w.RewardClaim(id)
	st = lastRewardStatus(t, cl)
	if st.Streak != 2 || st.Day != 2 || goldOf(w, id) != 2500 {
		t.Fatalf("第二日應領 1500：%+v gold=%d", st, goldOf(w, id))
	}
	// 斷一日：連續天數重置回第 1 日
	*now = now.Add(48 * time.Hour)
	w.RewardClaim(id)
	st = lastRewardStatus(t, cl)
	if st.Streak != 1 || st.Day != 1 || goldOf(w, id) != 3500 {
		t.Fatalf("斷一日應重置：%+v gold=%d", st, goldOf(w, id))
	}
}

func TestDailyRewardHongKongDateBoundary(t *testing.T) {
	w, db, now := rewardWorld(t)
	loc, _ := time.LoadLocation("Asia/Hong_Kong")
	// 香港 2026-12-28 23:59 領，2 分鐘後香港已是 12-29（UTC 仍是 12-28 下午），應可再領
	*now = time.Date(2026, 12, 28, 23, 59, 0, 0, loc)
	id, cl := enterReward(t, w, db, "hkhero")
	w.RewardClaim(id)
	if st := lastRewardStatus(t, cl); !st.Claimed || st.Today != "2026-12-28" {
		t.Fatalf("香港 12-28 應領到：%+v", st)
	}
	*now = now.Add(2 * time.Minute)
	w.RewardClaim(id)
	if st := lastRewardStatus(t, cl); st.Today != "2026-12-29" || st.Streak != 2 {
		t.Fatalf("香港跨日應可再領第二日：%+v", st)
	}
}

func TestDailyRewardInventoryFullAndGoldCap(t *testing.T) {
	w, db, now := rewardWorld(t)
	w.Do(func() {
		w.Rules.Rewards.Daily = []RewardGrant{{Gold: 100, Items: []RewardItem{{ID: 1, Count: 1}}}}
	})
	id, cl := enterReward(t, w, db, "fullhero")
	// 塞滿道具欄：領不到、資格不消耗
	w.Do(func() {
		e := w.players[id]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = &Item{ID: 1, Pile: 1}
		}
	})
	w.RewardClaim(id)
	st := lastRewardStatus(t, cl)
	if st.Claimed || !strings.Contains(st.Message, "道具欄已滿") || goldOf(w, id) != 0 {
		t.Fatalf("背包滿不應派獎或消耗資格：%+v gold=%d", st, goldOf(w, id))
	}
	// 清空一格後可領
	*now = now.Add(2 * time.Second)
	w.Do(func() { w.players[id].inv[data.EquipSlots] = nil })
	w.RewardClaim(id)
	st = lastRewardStatus(t, cl)
	if !st.Claimed || goldOf(w, id) != 100 {
		t.Fatalf("清格後應領到：%+v gold=%d", st, goldOf(w, id))
	}
	// 石幣達上限：次日領不到、資格保留
	*now = now.Add(24 * time.Hour)
	w.Do(func() {
		e := w.players[id]
		e.char.Gold = maxGold(e.char.Trans)
	})
	w.RewardClaim(id)
	st = lastRewardStatus(t, cl)
	if st.Claimed || !strings.Contains(st.Message, "超過上限") {
		t.Fatalf("石幣滿不應消耗資格：%+v", st)
	}
}

func TestGiftCodeGMCreateAndRedeem(t *testing.T) {
	w, db, now := rewardWorld(t)
	w.GMs = map[string]bool{"boss": true}
	gmID, gmCl := enterReward(t, w, db, "boss")
	// enterReward 用帳號名當角色名；boss 要先是 GM 才有選單，但指令只看 e.gm（Enter 時定）
	// 上面 GMs 在 Enter 前已設好，所以 boss 是 GM
	id, cl := enterReward(t, w, db, "gifthero")

	w.GmCommand(gmID, "/gift create launch 2 30 5000 1x2")
	var codes []string
	for _, m := range gmCl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok && strings.HasPrefix(cm.Text, "【禮包碼】SA-") {
			codes = append(codes, strings.TrimPrefix(cm.Text, "【禮包碼】"))
		}
	}
	if len(codes) != 2 {
		t.Fatalf("應生成 2 個碼，得到 %v", codes)
	}
	// 審計不應含明文碼
	rows, err := db.ListAudit(context.Background(), 10)
	if err != nil || len(rows) == 0 {
		t.Fatalf("應有審計記錄：%v %v", rows, err)
	}
	for _, r := range rows {
		for _, code := range codes {
			if strings.Contains(r.Command+r.Result, code) {
				t.Fatalf("審計不應含禮包碼明文：%+v", r)
			}
		}
	}
	// 玩家兌換（小寫 + 無連字號也接受）
	w.GiftRedeem(id, strings.ToLower(strings.ReplaceAll(codes[0], "-", "")))
	st := lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "兌換成功") || goldOf(w, id) != 5000 {
		t.Fatalf("兌換應成功派 5000：%+v gold=%d", st, goldOf(w, id))
	}
	items := 0
	w.Do(func() {
		for _, it := range w.players[id].inv {
			if it != nil && it.ID == 1 {
				items += it.count()
			}
		}
	})
	if items != 2 {
		t.Fatalf("應派道具 1 ×2，得到 %d", items)
	}
	// 同碼再兌換：失敗、不重複派
	w.GiftRedeem(id, codes[0])
	st = lastRewardStatus(t, cl)
	if strings.Contains(st.Message, "兌換成功") || goldOf(w, id) != 5000 {
		t.Fatalf("同碼重兌不應再派：%+v gold=%d", st, goldOf(w, id))
	}
	// 無效碼
	w.GiftRedeem(id, "SA-00000-00000-00000-00000")
	st = lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "不存在") {
		t.Fatalf("無效碼應提示不存在：%+v", st)
	}
	// 格式錯誤
	w.GiftRedeem(id, "hello")
	st = lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "格式不對") {
		t.Fatalf("格式錯誤應提示：%+v", st)
	}
	// 過期：推進 31 日後第二個碼已過期
	*now = now.Add(31 * 24 * time.Hour)
	w.GiftRedeem(id, codes[1])
	st = lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "過期") || goldOf(w, id) != 5000 {
		t.Fatalf("過期碼不應派獎：%+v gold=%d", st, goldOf(w, id))
	}
	// 非 GM 用 /gift 不執行
	w.GmCommand(id, "/gift create hack 1 30 99999")
	batches, err := w.rewards().ListGiftBatches(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range batches {
		if b.Batch == "hack" {
			t.Fatal("非 GM 不應生成禮包碼")
		}
	}
}

func TestGiftRedeemFailureRateLimit(t *testing.T) {
	w, db, _ := rewardWorld(t)
	id, cl := enterReward(t, w, db, "brutehero")
	for i := 0; i < giftFailLimit; i++ {
		w.GiftRedeem(id, "SA-11111-11111-11111-11111")
		lastRewardStatus(t, cl)
	}
	// 第 6 次：限速擋下（訊息不同）
	w.GiftRedeem(id, "SA-11111-11111-11111-11111")
	st := lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "失敗次數太多") {
		t.Fatalf("應被限速：%+v", st)
	}
}

func TestGiftCodeNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"SA-ABCDE-FGHJK-MNPQR-STVWX": "ABCDEFGHJKMNPQRSTVWX",
		"abcde fghjk mnpqr stvwx":    "ABCDEFGHJKMNPQRSTVWX",
		"ABCDEFGHJKMNPQRSTVWX":       "ABCDEFGHJKMNPQRSTVWX",
		"SA-ABCDE":                   "",
		"SA-ABCDE-FGHJK-MNPQR-STVWI": "", // I 不在字母表
		"":                           "",
	} {
		if got := normalizeGiftCode(in); got != want {
			t.Errorf("normalizeGiftCode(%q) = %q，想要 %q", in, got, want)
		}
	}
	if got := formatGiftCode("ABCDEFGHJKMNPQRSTVWX"); got != "SA-ABCDE-FGHJK-MNPQR-STVWX" {
		t.Errorf("formatGiftCode = %q", got)
	}
	// 生成的碼格式正確且不重複
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		code, err := newGiftCode()
		if err != nil || normalizeGiftCode(formatGiftCode(code)) != code {
			t.Fatalf("生成的碼不合法：%q %v", code, err)
		}
		if seen[code] {
			t.Fatal("生成的碼重複")
		}
		seen[code] = true
	}
}

func TestGmGiftPageListCreateAndAuth(t *testing.T) {
	w, db, _ := rewardWorld(t)
	w.GMs = map[string]bool{"boss": true}
	gmID, gmCl := enterReward(t, w, db, "boss")
	id, cl := enterReward(t, w, db, "pagehero")
	lastGift := func(c *gmClient) *proto.GmGiftList {
		var out *proto.GmGiftList
		for _, m := range c.take() {
			if v, ok := m.(*proto.GmGiftList); ok {
				out = v
			}
		}
		return out
	}
	// 非 GM：不回列表（明文永不外洩）
	w.GmGift(id, &proto.GmGiftReq{Cmd: "list", Filter: "all"})
	if lastGift(cl) != nil {
		t.Fatal("非 GM 不應收到禮包碼列表")
	}
	// GM 用頁面表單建立（道具下拉選 id=1）
	w.GmGift(gmID, &proto.GmGiftReq{Cmd: "create", Batch: "page1", Count: 3, Days: 30, Gold: 100, Item: 1, ItemCount: 2, MaxUses: 1})
	out := lastGift(gmCl)
	if out == nil || out.Total != 3 || len(out.Entries) != 3 {
		t.Fatalf("建立後應列 3 碼：%+v", out)
	}
	for _, e := range out.Entries {
		if !strings.HasPrefix(e.Code, "SA-") || e.Batch != "page1" || e.Status != "可用" {
			t.Fatalf("列表項不對：%+v", e)
		}
	}
	// 篩選批次搜尋 + 狀態篩選
	w.GmGift(gmID, &proto.GmGiftReq{Cmd: "list", Filter: "page"})
	if out = lastGift(gmCl); out == nil || out.Total != 3 {
		t.Fatalf("批次搜尋應 3：%+v", out)
	}
	w.GmGift(gmID, &proto.GmGiftReq{Cmd: "list", Filter: "disabled"})
	if out = lastGift(gmCl); out == nil || out.Total != 0 {
		t.Fatalf("停用篩選應 0：%+v", out)
	}
	// 審計有查看記錄且不含明文
	rows, _ := db.ListAudit(context.Background(), 20)
	found := false
	for _, r := range rows {
		if strings.Contains(r.Command, "gift-page list") {
			found = true
		}
		if strings.Contains(r.Command+r.Result, "SA-") {
			t.Fatalf("審計不應含明文：%+v", r)
		}
	}
	if !found {
		t.Fatal("查看列表應入審計")
	}
}
