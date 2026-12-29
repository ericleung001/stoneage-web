package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func rewardStoreForTest(t *testing.T) *sqliteStore {
	t.Helper()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "r.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	rs, ok := s.(*sqliteStore)
	if !ok {
		t.Fatal("OpenSQLite 應回 sqliteStore")
	}
	return rs
}

func TestDailyRewardClaimOnce(t *testing.T) {
	ctx := context.Background()
	rs := rewardStoreForTest(t)
	a, err := rs.CreateAccount(ctx, "daily1", "password1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, found, err := rs.LastDailyClaim(ctx, a.ID); err != nil || found {
		t.Fatalf("未領過應 found=false：found=%v err=%v", found, err)
	}
	grant := RewardGrant{Gold: 1000, Items: []RewardItem{{ID: 1, Count: 2}}}
	if err := rs.ClaimDailyReward(ctx, a.ID, "2026-12-28", 1, grant); err != nil {
		t.Fatal(err)
	}
	// 同帳號同日再領：主鍵擋下
	if err := rs.ClaimDailyReward(ctx, a.ID, "2026-12-28", 1, grant); !errors.Is(err, ErrRewardClaimed) {
		t.Fatalf("同日重領應 ErrRewardClaimed，得到 %v", err)
	}
	// 次日可以領，LastDailyClaim 回最新
	if err := rs.ClaimDailyReward(ctx, a.ID, "2026-12-29", 2, grant); err != nil {
		t.Fatal(err)
	}
	date, streak, found, err := rs.LastDailyClaim(ctx, a.ID)
	if err != nil || !found || date != "2026-12-29" || streak != 2 {
		t.Fatalf("LastDailyClaim 不對：%s %d %v %v", date, streak, found, err)
	}
	// GM reset 刪今日記錄後可再領
	done, err := rs.DeleteDailyClaim(ctx, a.ID, "2026-12-29")
	if err != nil || !done {
		t.Fatalf("DeleteDailyClaim：%v %v", done, err)
	}
	if err := rs.ClaimDailyReward(ctx, a.ID, "2026-12-29", 2, grant); err != nil {
		t.Fatal(err)
	}
}

func TestGiftCodeRedeemRules(t *testing.T) {
	ctx := context.Background()
	rs := rewardStoreForTest(t)
	a, _ := rs.CreateAccount(ctx, "gift1", "password1", "")
	b, _ := rs.CreateAccount(ctx, "gift2", "password1", "")
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	grant := RewardGrant{Gold: 5000}

	// 批量建立：只存雜湊
	if err := rs.CreateGiftCodes(ctx, []string{"hash-a", "hash-b"}, "launch", grant, 1, now.Add(24*time.Hour), "admin"); err != nil {
		t.Fatal(err)
	}
	peek, err := rs.PeekGiftCode(ctx, "hash-a")
	if err != nil || peek.Batch != "launch" || peek.Grant.Gold != 5000 || peek.Uses != 0 {
		t.Fatalf("PeekGiftCode 不對：%+v %v", peek, err)
	}
	if _, err := rs.PeekGiftCode(ctx, "hash-nope"); !errors.Is(err, ErrGiftInvalid) {
		t.Fatalf("不存在的碼應 ErrGiftInvalid，得到 %v", err)
	}
	// 兌換成功一次；同帳號再兌換、另一帳號兌換同一個一次性碼都失敗
	got, err := rs.RedeemGiftCode(ctx, a.ID, "hash-a", now)
	if err != nil || got.Uses != 1 {
		t.Fatalf("兌換失敗：%+v %v", got, err)
	}
	if used, _ := rs.GiftRedeemedBy(ctx, got.ID, a.ID); !used {
		t.Fatal("GiftRedeemedBy 應為 true")
	}
	if _, err := rs.RedeemGiftCode(ctx, a.ID, "hash-a", now); !errors.Is(err, ErrGiftUsed) {
		t.Fatalf("同帳號重兌應 ErrGiftUsed，得到 %v", err)
	}
	if _, err := rs.RedeemGiftCode(ctx, b.ID, "hash-a", now); !errors.Is(err, ErrGiftUsed) {
		t.Fatalf("一次性碼被別人兌換應 ErrGiftUsed，得到 %v", err)
	}
	// 過期
	if err := rs.CreateGiftCodes(ctx, []string{"hash-old"}, "old", grant, 1, now.Add(-time.Hour), "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.RedeemGiftCode(ctx, a.ID, "hash-old", now); !errors.Is(err, ErrGiftExpired) {
		t.Fatalf("過期碼應 ErrGiftExpired，得到 %v", err)
	}
	// 停用整批
	if n, err := rs.DisableGiftBatch(ctx, "launch"); err != nil || n != 2 {
		t.Fatalf("DisableGiftBatch：%d %v", n, err)
	}
	if _, err := rs.RedeemGiftCode(ctx, b.ID, "hash-b", now); !errors.Is(err, ErrGiftDisabled) {
		t.Fatalf("停用碼應 ErrGiftDisabled，得到 %v", err)
	}
	// 批次摘要
	batches, err := rs.ListGiftBatches(ctx, 10)
	if err != nil || len(batches) != 2 {
		t.Fatalf("ListGiftBatches：%+v %v", batches, err)
	}
	// 不限次數碼：兩帳號都可兌換，同帳號第二次不行
	if err := rs.CreateGiftCodes(ctx, []string{"hash-open"}, "open", grant, 0, time.Time{}, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.RedeemGiftCode(ctx, a.ID, "hash-open", now); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.RedeemGiftCode(ctx, b.ID, "hash-open", now); err != nil {
		t.Fatal(err)
	}
	if _, err := rs.RedeemGiftCode(ctx, a.ID, "hash-open", now); !errors.Is(err, ErrGiftUsed) {
		t.Fatalf("不限次碼同帳號重兌應 ErrGiftUsed，得到 %v", err)
	}
}

func TestGiftFailureRateLimitRecords(t *testing.T) {
	ctx := context.Background()
	rs := rewardStoreForTest(t)
	a, _ := rs.CreateAccount(ctx, "gift3", "password1", "")
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 5; i++ {
		if err := rs.RecordGiftFailure(ctx, a.ID, now); err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := rs.GiftFailures(ctx, a.ID, now.Add(-10*time.Minute)); n != 5 {
		t.Fatalf("10 分鐘內失敗應 5 次，得到 %d", n)
	}
	if n, _ := rs.GiftFailures(ctx, a.ID, now.Add(time.Minute)); n != 0 {
		t.Fatalf("窗口外應 0 次，得到 %d", n)
	}
	if err := rs.ClearGiftFailures(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	if n, _ := rs.GiftFailures(ctx, a.ID, now.Add(-10*time.Minute)); n != 0 {
		t.Fatalf("清零後應 0 次，得到 %d", n)
	}
}

func TestListGiftCodesPlainOldAndFilter(t *testing.T) {
	ctx := context.Background()
	rs := rewardStoreForTest(t)
	now := time.Now()
	grant := RewardGrant{Gold: 100}
	// 舊碼（無明文）+ 新碼（有明文）
	if err := rs.CreateGiftCodes(ctx, []string{"h-old"}, "old", grant, 1, now.Add(time.Hour), "gm"); err != nil {
		t.Fatal(err)
	}
	if err := rs.CreateGiftCodesPlain(ctx, []string{"h-new"}, []string{"SA-AAAAA-BBBBB-CCCCC-DDDDD"}, "new", grant, 1, now.Add(time.Hour), "gm"); err != nil {
		t.Fatal(err)
	}
	codes, total, err := rs.ListGiftCodes(ctx, "all", 0, 1, now)
	if err != nil || total != 2 || len(codes) != 1 || codes[0].Code == "" {
		t.Fatalf("分頁第一頁應新碼含明文：%+v total=%d err=%v", codes, total, err)
	}
	codes, total, err = rs.ListGiftCodes(ctx, "old", 0, 10, now)
	if err != nil || total != 1 || codes[0].Code != "" {
		t.Fatalf("舊碼明文應空：%+v total=%d err=%v", codes, total, err)
	}
	if _, total, _ = rs.ListGiftCodes(ctx, "active", 0, 10, now); total != 2 {
		t.Fatalf("active 應 2，得到 %d", total)
	}
}
