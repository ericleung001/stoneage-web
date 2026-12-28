package store

import (
	"context"
	"path/filepath"
	"testing"
)

// 世界 Boss 台賬：同一場同一帳號只領一次（跨「重啟」即重開 DB 都一樣），
// 同一 IP 超過上限嘅帳號領唔到，唔同場次互不影響。
func TestClaimWorldBossRewardDedupeAndIPCap(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "boss.db")
	db, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	mk := func(name string) int64 {
		a, err := db.CreateAccount(ctx, name, "pw123456", "")
		if err != nil {
			t.Fatal(err)
		}
		return a.ID
	}
	a1, a2, a3 := mk("boss_a1"), mk("boss_a2"), mk("boss_a3")
	claim := func(event string, acct int64, ip string, cap int) bool {
		ok, err := db.ClaimWorldBossReward(ctx, WorldBossClaim{
			EventKey: event, AccountID: acct, CharID: acct, IP: ip, Gold: 100, Exp: 200}, cap)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !claim("boss-1", a1, "1.2.3.4", 2) {
		t.Fatal("第一次領獎應該成功")
	}
	if claim("boss-1", a1, "1.2.3.4", 2) {
		t.Fatal("同一帳號同一場唔應該領第二次")
	}
	if claim("boss-1", a1, "9.9.9.9", 2) {
		t.Fatal("換 IP 都唔應該領第二次（以帳號防重）")
	}
	if !claim("boss-1", a2, "1.2.3.4", 2) {
		t.Fatal("同一 IP 第二個帳號應該仲領到（上限 2）")
	}
	if claim("boss-1", a3, "1.2.3.4", 2) {
		t.Fatal("同一 IP 第三個帳號應該俾上限擋住（防多開）")
	}
	if !claim("boss-1", a3, "5.6.7.8", 2) {
		t.Fatal("唔同 IP 應該領到")
	}
	if !claim("boss-2", a1, "1.2.3.4", 2) {
		t.Fatal("唔同場次應該可以再領")
	}
	if !claim("boss-3", a2, "", 1) || !claim("boss-3", a3, "", 1) {
		t.Fatal("IP 為空時唔應該計 IP 上限")
	}
	if !claim("boss-4", a1, "1.2.3.4", 0) || !claim("boss-4", a2, "1.2.3.4", 0) || !claim("boss-4", a3, "1.2.3.4", 0) {
		t.Fatal("maxPerIP=0 應該係不限")
	}
	// 重開 DB（模擬伺服器重啟）之後台賬仲喺度，唔會重派
	db.Close()
	db2, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	ok, err := db2.ClaimWorldBossReward(ctx, WorldBossClaim{EventKey: "boss-1", AccountID: a1, IP: "1.2.3.4"}, 2)
	if err != nil || ok {
		t.Fatalf("重啟後同一帳號同一場唔應該再領到：ok=%v err=%v", ok, err)
	}
}
