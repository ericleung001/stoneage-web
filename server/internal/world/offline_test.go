package world

import (
	"context"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// offlineSpot 找一个真的有敌人、又有可走格子的遇敌区域位置。
func offlineSpot(t *testing.T, w *World, g *data.Game) (floor, x, y int) {
	t.Helper()
	for i := range g.Battle.Areas {
		a := &g.Battle.Areas[i]
		if a.ZOrder <= 0 || len(w.offlineEnemies(a)) == 0 {
			continue
		}
		f := g.Floors[a.Floor]
		if f == nil {
			continue
		}
		for yy := a.Y1; yy <= a.Y2; yy++ {
			for xx := a.X1; xx <= a.X2; xx++ {
				if g.Tiles.Walkable(f, xx, yy) && g.Battle.AreaAt(a.Floor, xx, yy) == a {
					return a.Floor, xx, yy
				}
			}
		}
	}
	t.Fatal("找不到遇敌区域")
	return 0, 0, 0
}

// 累积计算：上限封顶、效率倍率、最短时间、道具上限与可重现。
func TestOfflineCalcCapAndRate(t *testing.T) {
	w, _, g := setup(t)
	floor, x, y := offlineSpot(t, w, g)
	base := int64(1_700_000_000)
	rec := store.OfflineGrind{ID: 42, Floor: floor, X: x, Y: y, CharLevel: 10,
		PetSlot: 0, PetLevel: 8, RideSlot: -1, StartedAt: base}

	oneHour := w.offlineCalc(rec, base+3600)
	if oneHour.Exp <= 0 || oneHour.Gold <= 0 || oneHour.PetExp <= 0 || oneHour.Battles != offlineBattlesPerHour {
		t.Fatalf("1 小时应有经验/石币/宠物经验：%+v", oneHour)
	}
	// 效率减半（预设 0.5 对 1.0）：经验约一半
	// 換 Rules 要經 w.Do 喺世界協程入面做，唔好同 Run 讀 Rules 撞（-race）
	var oneHourFull offlineGain
	w.Do(func() {
		saved := w.Rules
		full := saved
		full.OfflineRate = 1
		w.Rules = full
		oneHourFull = w.offlineCalc(rec, base+3600)
		w.Rules = saved
	})
	if oneHourFull.Exp < oneHour.Exp*2-1 || oneHourFull.Exp > oneHour.Exp*2+1 {
		t.Fatalf("效率 1.0 应约为 0.5 的两倍：0.5=%d 1.0=%d", oneHour.Exp, oneHourFull.Exp)
	}
	// 超过 8 小时上限：100 小时与 8 小时收益相同，且标 capped
	atCap := w.offlineCalc(rec, base+8*3600)
	overCap := w.offlineCalc(rec, base+100*3600)
	if !overCap.Capped || overCap.Exp != atCap.Exp || overCap.Gold != atCap.Gold || overCap.Battles != atCap.Battles {
		t.Fatalf("超过上限应封顶：8h=%+v 100h=%+v", atCap, overCap)
	}
	if len(overCap.ItemIDs) > w.Rules.OfflineMaxItems {
		t.Fatalf("道具超过上限 %d：%d 件", w.Rules.OfflineMaxItems, len(overCap.ItemIDs))
	}
	// 不到最短分钟数：零收益
	short := w.offlineCalc(rec, base+int64(w.Rules.OfflineMinMinutes-1)*60)
	if short.Exp != 0 || short.Gold != 0 || len(short.ItemIDs) != 0 {
		t.Fatalf("不到最短时间不应给收益：%+v", short)
	}
	// 同一笔记录重算结果一致（道具种子固定，可审计重现）
	again := w.offlineCalc(rec, base+8*3600)
	if again.Exp != atCap.Exp || len(again.ItemIDs) != len(atCap.ItemIDs) {
		t.Fatalf("重算应一致：%+v vs %+v", again, atCap)
	}
	for i := range again.ItemIDs {
		if again.ItemIDs[i] != atCap.ItemIDs[i] {
			t.Fatalf("道具重算应一致：%v vs %v", again.ItemIDs, atCap.ItemIDs)
		}
	}
	// 不在遇敌区域：零收益
	home := data.Hometowns[0]
	outside := rec
	outside.Floor, outside.X, outside.Y = home.Floor, home.X, home.Y
	if g.Battle.AreaAt(home.Floor, home.X, home.Y) == nil {
		if got := w.offlineCalc(outside, base+8*3600); got.Exp != 0 {
			t.Fatalf("非遇敌区域不应给收益：%+v", got)
		}
	}
}

// 完整流程：遇敌区域开启 → 下线 → 两小时后上线领取摘要 → 再上线不重复给。
// 同账号另一个角色在未领取期间不能开启（一账号一笔）。
func TestOfflineArmLeaveClaimOnce(t *testing.T) {
	w, db, g := setup(t)
	floor, x, y := offlineSpot(t, w, g)
	clock := time.Unix(1_700_000_000, 0)
	w.Do(func() { w.now = func() time.Time { return clock } })

	c := newChar(t, db, "grinder", floor, x, y)
	c.Level = 10
	// 出战宠一只（领取时应拿到宠物经验）
	bag := &petBag{Battle: 0, Ride: -1}
	bag.Pets[0] = &Pet{TempNo: 1, Name: "测试宠", Level: 8, HP: 100, Vital: 1000, Str: 1000, Tgh: 1000, Dex: 1000, Alloc: [4]int{20, 20, 20, 20}}
	c.Pets = bag.String()
	cl := &fakeClient{}
	w.Enter(c, cl)
	cl.take()

	// 聊天指令开启
	w.Chat(int(c.ID), "near", "/offline on", 0, 3)
	st, ok := find[*proto.OfflineState](cl.take())
	if !ok || !st.Armed {
		t.Fatalf("/offline on 应开启：%+v", st)
	}
	w.Leave(int(c.ID), cl)

	// 同账号第二个角色：未领取期间不能开启
	c2, err := db.CreateCharacter(context.Background(), store.Character{
		AccountID: c.AccountID, Name: "grinder2", Sprite: 100000, Level: 10, Floor: floor, X: x, Y: y})
	if err != nil {
		t.Fatal(err)
	}
	cl2 := &fakeClient{}
	w.Enter(c2, cl2)
	cl2.take()
	w.OfflineSet(int(c2.ID), true)
	st2, ok := find[*proto.OfflineState](cl2.take())
	if !ok || st2.Armed {
		t.Fatalf("同账号已有未领取记录时不应能开启：%+v", st2)
	}
	w.Leave(int(c2.ID), cl2)

	// 两小时后上线：领取摘要，经验/石币/宠物经验都进角色
	clock = clock.Add(2 * time.Hour)
	if !w.Flush(5 * time.Second) {
		t.Fatal("存档队列没写完")
	}
	back, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(back, cl)
	sum, ok := find[*proto.OfflineSummary](cl.take())
	if !ok || sum.Minutes != 120 || sum.Exp <= 0 || sum.Gold <= 0 || sum.PetExp <= 0 {
		t.Fatalf("上线应收到离线结算摘要：%+v", sum)
	}
	w.Leave(int(c.ID), cl)
	if !w.Flush(5 * time.Second) {
		t.Fatal("存档队列没写完")
	}
	after, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Gold != sum.Gold || after.Level < 10 {
		t.Fatalf("领取应存档：gold=%d（摘要 %d）level=%d", after.Gold, sum.Gold, after.Level)
	}

	// 再上线：不重复领取（没有摘要，石币不变）
	clock = clock.Add(2 * time.Hour)
	w.Enter(after, cl)
	if _, ok := find[*proto.OfflineSummary](cl.take()); ok {
		t.Fatal("同一笔离线挂机不应重复领取")
	}
	w.Leave(int(c.ID), cl)
	if !w.Flush(5 * time.Second) {
		t.Fatal("存档队列没写完")
	}
	final, err := db.GetCharacter(context.Background(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Gold != after.Gold {
		t.Fatalf("重复上线不应再给石币：%d → %d", after.Gold, final.Gold)
	}
}

// 在非遇敌区域（出生村）开启应被拒绝。
func TestOfflineArmOutsideAreaRefused(t *testing.T) {
	w, db, g := setup(t)
	// 找一个可走、但不在任何遇敌区域的格子（村里室内之类）
	floor, x, y := 0, 0, 0
	for id, f := range g.Floors {
		for yy := 0; yy < f.H && floor == 0; yy++ {
			for xx := 0; xx < f.W; xx++ {
				if g.Tiles.Walkable(f, xx, yy) && g.Battle.AreaAt(id, xx, yy) == nil {
					floor, x, y = id, xx, yy
					break
				}
			}
		}
		if floor != 0 {
			break
		}
	}
	if floor == 0 {
		t.Skip("找不到非遇敌区域")
	}
	c := newChar(t, db, "townie", floor, x, y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	cl.take()
	w.OfflineSet(int(c.ID), true)
	st, ok := find[*proto.OfflineState](cl.take())
	if !ok || st.Armed {
		t.Fatalf("非遇敌区域不应能开启：%+v", st)
	}
	w.Leave(int(c.ID), cl)
}

// 越级封顶：1 级挂 100 级怪只按 11 级算；同级/低级怪收益不变；
// 人物、出战宠、骑宠各自按自己等级 +10 封顶。
func TestOfflineLevelCap(t *testing.T) {
	oe := offlineEnemy{enemy: &data.Enemy{Exp: 3300}, weight: 1, level: 100}
	if got := offlineCappedLevel(1, 100); got != 11 {
		t.Fatalf("1 级封顶应为 11，得到 %d", got)
	}
	if got := offlineExpFor(oe, 1, 100); got != 363 {
		t.Fatalf("1 级挂 100 级怪经验应按 11 级缩放为 363，得到 %d", got)
	}
	if got := offlineExpFor(oe, 100, 100); got != 3300 {
		t.Fatalf("同级经验应不变 3300，得到 %d", got)
	}
	// 正常同级区：10 级人物/8 级宠打 10 级怪，封顶不生效
	normal := offlineEnemy{enemy: &data.Enemy{Exp: 200}, weight: 1, level: 10}
	if got := offlineExpFor(normal, 10, 10); got != 200 {
		t.Fatalf("同级区经验应不变 200，得到 %d", got)
	}
	if got := offlineExpFor(normal, 8, 10); got != 200 {
		t.Fatalf("宠 8 级打 10 级怪在 +10 内应不变 200，得到 %d", got)
	}
	// 宠物各自封顶：50 级宠挂 100 级怪按 60 级算，1 级骑宠按 11 级算
	if got := offlineExpFor(oe, 50, 100); got != 1980 {
		t.Fatalf("50 级宠封顶经验应为 1980，得到 %d", got)
	}
	if got := offlineCappedLevel(50, 100); got != 60 {
		t.Fatalf("50 级封顶应为 60，得到 %d", got)
	}
}
