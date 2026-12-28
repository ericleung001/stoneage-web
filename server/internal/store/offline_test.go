package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

// 离线挂机记录：一账号一笔、开始计时后不能再开、领取只有一次成功、别的角色不能代领。
func TestOfflineStoreClaimOnce(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "o.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	a, err := db.CreateAccount(ctx, "acc", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	c1, err := db.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "c1", Sprite: 100000, Level: 5, Floor: 100, X: 1, Y: 1})
	if err != nil {
		t.Fatal(err)
	}
	c2, err := db.CreateCharacter(ctx, Character{AccountID: a.ID, Name: "c2", Sprite: 100000, Level: 5, Floor: 100, X: 1, Y: 1})
	if err != nil {
		t.Fatal(err)
	}
	rec := OfflineGrind{AccountID: a.ID, CharID: c1.ID, Floor: 100, X: 1, Y: 1, CharLevel: 5,
		PetSlot: -1, RideSlot: -1, ArmedAt: 1000}
	if err := db.ArmOffline(ctx, rec); err != nil {
		t.Fatal(err)
	}
	// 还没开始计时：同账号换另一个角色开启会换掉旧的
	rec2 := rec
	rec2.CharID = c2.ID
	if err := db.ArmOffline(ctx, rec2); err != nil {
		t.Fatalf("未计时时换角色开启应成功：%v", err)
	}
	if _, ok, err := db.ArmedOffline(ctx, a.ID, c1.ID); err != nil || ok {
		t.Fatalf("旧角色的开启记录应被换掉：ok=%v err=%v", ok, err)
	}
	// 换回 c1 并开始计时
	if err := db.ArmOffline(ctx, rec); err != nil {
		t.Fatal(err)
	}
	rec.StartedAt = 2000
	if ok, err := db.StartOffline(ctx, rec); err != nil || !ok {
		t.Fatalf("开始计时应成功：ok=%v err=%v", ok, err)
	}
	// 已开始计时：同账号不能再开启（防多角色同时挂）
	if err := db.ArmOffline(ctx, rec2); !errors.Is(err, ErrOfflinePending) {
		t.Fatalf("已计时未领取时再开启应回 ErrOfflinePending：%v", err)
	}
	// 别的角色不能代领
	if _, ok, err := db.ClaimOffline(ctx, a.ID, c2.ID, 3000); err != nil || ok {
		t.Fatalf("别的角色不应能代领：ok=%v err=%v", ok, err)
	}
	// 本人领取一次成功，第二次失败
	got, ok, err := db.ClaimOffline(ctx, a.ID, c1.ID, 3000)
	if err != nil || !ok || got.StartedAt != 2000 || got.ClaimedAt != 3000 {
		t.Fatalf("第一次领取应成功：%+v ok=%v err=%v", got, ok, err)
	}
	if _, ok, err := db.ClaimOffline(ctx, a.ID, c1.ID, 4000); err != nil || ok {
		t.Fatalf("第二次领取应失败：ok=%v err=%v", ok, err)
	}
	// 领取后可以再开启新的一笔
	if err := db.ArmOffline(ctx, rec); err != nil {
		t.Fatalf("领取后应能再开启：%v", err)
	}
}
