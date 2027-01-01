package world

import (
	"strings"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 新手包：新創/已開角色首次上線派一次（石幣+道具+陪練公仔），重登唔重派；背包滿延遲唔消耗資格。
func TestStarterPackOnceAndRetroactive(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "oldchar", h.Floor, h.X, h.Y) // 已開角色（功能上線前已存在）
	cl := &fakeClient{}
	w.Enter(c, cl)
	var gold1, dolls1, items1 int
	w.Do(func() {
		e := w.players[int(c.ID)]
		gold1 = e.char.Gold
		for _, it := range e.inv {
			if it != nil {
				items1++
				if it.ID == DollItemID {
					dolls1++
				}
			}
		}
	})
	if gold1 != 10000 || dolls1 != 1 || items1 < 10 {
		t.Fatalf("首次上線應派新手包：gold=%d dolls=%d items=%d", gold1, dolls1, items1)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "新手包") {
		t.Error("應提示收到新手包")
	}
	// 重登唔重派
	w.Leave(int(c.ID), cl)
	c2, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl2 := &fakeClient{}
	w.Enter(c2, cl2)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.char.Gold != gold1 {
			t.Errorf("重登唔應再派石幣：%d != %d", e.char.Gold, gold1)
		}
		n := 0
		for _, it := range e.inv {
			if it != nil && it.ID == DollItemID {
				n++
			}
		}
		if n != 1 {
			t.Errorf("重登唔應再派公仔：%d", n)
		}
	})
}

// 背包滿：唔派、唔消耗資格；整理後下次上線派返。
func TestStarterPackBagFullDefers(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "fullbag", h.Floor, h.X, h.Y)
	// 塞滿背包（45 格）先上線
	inv := &inventory{}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		inv[i] = &Item{ID: 2386, Pile: 1} // 技能罐頭唔疊加，塞滿先係真滿
	}
	c.Items = inv.String()
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.char.Gold != 0 {
			t.Errorf("背包滿唔應派石幣：%d", e.char.Gold)
		}
		// 清空背包模擬整理
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = nil
		}
		e.char.Items = e.inv.String()
		_ = w.db.SaveProgress(t.Context(), e.char)
	})
	if !strings.Contains(fmtMsgs(cl.take()), "新手包未領取") {
		t.Error("背包滿應提示新手包未領取")
	}
	w.Leave(int(c.ID), cl)
	c2, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl2 := &fakeClient{}
	w.Enter(c2, cl2)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.char.Gold != 10000 {
			t.Errorf("整理後上線應補派新手包：gold=%d", e.char.Gold)
		}
	})
}

// 陪練：點擊召喚最多 4 名填滿5人隊、踢走再召喚、等級跟主人但最多 0轉100級、唔入 PvP/世界Boss 名單。
func TestCompanionSummonCapKick(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "dollowner", h.Floor, h.X, h.Y)
	c.Level, c.Trans = 140, 3 // 主人爆級又轉生，陪練停喺 0轉100級
	cl := &fakeClient{}
	w.Enter(c, cl)
	cl.take()
	// 搵公仔格位點擊五次（第五次超上限/隊伍已滿）
	dollSlot := -1
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level, e.char.Trans = 140, 3
		for i, it := range e.inv {
			if it != nil && it.ID == DollItemID {
				dollSlot = i
			}
		}
	})
	if dollSlot < 0 {
		t.Fatal("新手包應有陪練公仔")
	}
	for i := 0; i < 5; i++ {
		w.ItemUse(int(c.ID), dollSlot, 0)
	}
	w.Do(func() {
		e := w.players[int(c.ID)]
		comps := w.companionsOf(e)
		if len(comps) != 4 {
			t.Errorf("陪練最多 4 名填滿隊伍：%d", len(comps))
		}
		for _, comp := range comps {
			if comp.char.Level != 100 || comp.char.Trans != 0 {
				t.Errorf("陪練應停喺 0轉100級：%d轉%d級", comp.char.Trans, comp.char.Level)
			}
		}
		if e.inv[dollSlot] == nil || e.inv[dollSlot].ID != DollItemID {
			t.Error("召喚唔應消耗公仔")
		}
		// PvP/世界Boss 名單唔包陪練，普通 PvE 包
		if n := len(w.battleMembers(e, false)); n != 1 {
			t.Errorf("PvP 名單應只有主人：%d", n)
		}
		if n := len(w.battleMembers(e, true)); n != 5 {
			t.Errorf("PvE 名單應主人+4陪練：%d", n)
		}
	})
	// 踢走一名再召喚
	w.PartyKick(int(c.ID), 1)
	w.Do(func() {
		if n := len(w.companionsOf(w.players[int(c.ID)])); n != 3 {
			t.Errorf("踢走後應剩 3 名：%d", n)
		}
	})
	w.ItemUse(int(c.ID), dollSlot, 0)
	w.Do(func() {
		if n := len(w.companionsOf(w.players[int(c.ID)])); n != 4 {
			t.Errorf("踢走後可再召喚回 4 名：%d", n)
		}
	})
	// 主人下線陪練消失
	w.Leave(int(c.ID), cl)
	w.Do(func() {
		for _, m := range w.floors[h.Floor] {
			if m.companionOf != nil {
				t.Error("主人下線後陪練應消失")
			}
		}
	})
}

// 陪練等級跟主人（未到上限）：主人 30 級陪練 30 級；主人升級後同步。
func TestCompanionMirrorsOwnerLevel(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "mirror", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 30
		w.useDoll(e)
		comps := w.companionsOf(e)
		if len(comps) != 1 || comps[0].char.Level != 30 {
			t.Errorf("陪練應跟主人 30 級：%+v", comps)
		}
		e.char.Level = 45
		w.syncCompanion(comps[0])
		if comps[0].char.Level != 45 {
			t.Errorf("主人升級陪練應同步 45 級：%d", comps[0].char.Level)
		}
	})
}

// 陪練 AI：攻擊最低血敵人；隊友殘血先治療。陪練打倒敵人經驗計返主人。
func TestCompanionAIAndExpCredit(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "aiboss", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 20
		w.useDoll(e)
		comp := w.companionsOf(e)[0]
		// 假戰鬥：主人 slot0、陪練 slot1、敵人 slot10/11
		b := battle.New(w.rnd)
		room := &battleRoom{b: b, members: []*entity{e, comp}}
		e.fight = &fight{room: room, b: b, slot: 0, pet: -1}
		comp.fight = &fight{room: room, b: b, slot: 1, pet: -1}
		b.Add(&battle.Fighter{Slot: 0, Name: e.name, Level: 20, HP: 200, MaxHP: 200, Player: true})
		b.Add(&battle.Fighter{Slot: 1, Name: comp.name, Level: 20, HP: 200, MaxHP: 200, MP: 100, Player: true})
		b.Add(&battle.Fighter{Slot: 10, Name: "敵A", Level: 10, HP: 80, MaxHP: 80})
		b.Add(&battle.Fighter{Slot: 11, Name: "敵B", Level: 10, HP: 30, MaxHP: 80})
		cmd := w.companionCommand(comp)
		if cmd.Kind != battle.Attack || cmd.Target != 11 {
			t.Errorf("陪練應攻擊最低血敵人 slot11：%+v", cmd)
		}
		// 主人殘血 → 治療主人
		b.F[0].HP = 40
		cmd = w.companionCommand(comp)
		if cmd.Kind != battle.UseItem || cmd.Target != 0 {
			t.Errorf("主人殘血陪練應治療主人：%+v", cmd)
		}
		// 經驗歸屬：陪練打倒的計主人
		if !w.companionKillCredit(e, comp.fight, 1) {
			t.Error("陪練尾刀經驗應計返主人")
		}
		if w.companionKillCredit(comp, comp.fight, 0) {
			t.Error("主人尾刀唔應計俾陪練")
		}
		e.fight, comp.fight = nil, nil
	})
}

// 公仔唔可以丟棄。
func TestDollCannotDrop(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "nodrop", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	slot := -1
	w.Do(func() {
		for i, it := range w.players[int(c.ID)].inv {
			if it != nil && it.ID == DollItemID {
				slot = i
			}
		}
	})
	w.ItemDrop(int(c.ID), slot)
	w.Do(func() {
		if w.players[int(c.ID)].inv[slot] == nil {
			t.Error("陪練公仔唔應該丟得走")
		}
	})
}

// 練級地點全部核實：樓層存在、座標可走、非傳送格、該格在遇敵區、敵人等級合適，
// 而且唔可以係孤立可走格（2026-12-30 斯洛克洞窟 6,2：本身可走但八邊全封，玩家卡喺岩石入面）。
// 所以要埋鄰格可走數同八方向可達範圍，單格 Walkable 唔夠。
func TestLevelSpotsVerified(t *testing.T) {
	_, _, g := setup(t)
	for _, s := range LevelSpots {
		f := g.Floors[s.Floor]
		if f == nil {
			t.Fatalf("%s 樓層 %d 不存在", s.Name, s.Floor)
		}
		if f.Name != s.Name {
			t.Errorf("地點名與地圖不符：%q vs %q", s.Name, f.Name)
		}
		if !g.Tiles.Walkable(f, s.X, s.Y) {
			t.Errorf("%s 座標 %d,%d 不可走", s.Name, s.X, s.Y)
		}
		if _, isWarp := g.WarpAt(s.Floor, s.X, s.Y); isWarp {
			t.Errorf("%s 座標 %d,%d 係傳送格，落點會即刻傳走", s.Name, s.X, s.Y)
		}
		if g.Battle.AreaAt(s.Floor, s.X, s.Y) == nil {
			t.Errorf("%s 座標不在遇敵區", s.Name)
		}
		neighbours := 0
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				if (dx != 0 || dy != 0) && g.Tiles.Walkable(f, s.X+dx, s.Y+dy) {
					neighbours++
				}
			}
		}
		if neighbours < 3 {
			t.Errorf("%s 座標 %d,%d 鄰格只有 %d 格可走，疑似孤立格/牆入面", s.Name, s.X, s.Y, neighbours)
		}
		seen := map[[2]int]bool{{s.X, s.Y}: true}
		queue := [][2]int{{s.X, s.Y}}
		for len(queue) > 0 {
			cur := queue[0]
			queue = queue[1:]
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					next := [2]int{cur[0] + dx, cur[1] + dy}
					if !seen[next] && g.Tiles.Walkable(f, next[0], next[1]) {
						seen[next] = true
						queue = append(queue, next)
					}
				}
			}
		}
		if len(seen) < 100 {
			t.Errorf("%s 座標 %d,%d 可達範圍只有 %d 格，疑似封死區域", s.Name, s.X, s.Y, len(seen))
		}
	}
	if RecommendedSpot(1, 0) != 0 || RecommendedSpot(12, 0) != 1 || RecommendedSpot(58, 0) != 6 || RecommendedSpot(120, 0) != 9 || RecommendedSpot(140, 1) != 9 {
		t.Error("推薦地點按等級不對")
	}
}

// 練級傳送：推薦傳送、冷卻、戰鬥中拒絕、陪練跟隨。
func TestLevelSpotTeleport(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "spotter", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 58
		w.useDoll(e)
	})
	w.Chat(int(c.ID), "near", "/levelspot", 0, 3)
	w.Do(func() {
		e := w.players[int(c.ID)]
		spot := LevelSpots[RecommendedSpot(58, 0)]
		if e.floor != spot.Floor || e.x != spot.X || e.y != spot.Y {
			t.Errorf("58級應傳送去五兄弟山寨：floor=%d %d,%d", e.floor, e.x, e.y)
		}
		for _, comp := range w.companionsOf(e) {
			if comp.floor != spot.Floor {
				t.Error("陪練應跟隨傳送")
			}
		}
	})
	// 冷卻中再傳送唔郁
	w.Chat(int(c.ID), "near", "/levelspot 1", 0, 3)
	w.Do(func() {
		if w.players[int(c.ID)].floor != LevelSpots[RecommendedSpot(58, 0)].Floor {
			t.Error("冷卻中唔應傳送")
		}
		w.players[int(c.ID)].levelSpotAt = w.now() // 過冷卻
		w.players[int(c.ID)].fight = &fight{}      // 戰鬥中
	})
	w.Chat(int(c.ID), "near", "/levelspot 1", 0, 3)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.floor != LevelSpots[RecommendedSpot(58, 0)].Floor {
			t.Error("戰鬥中唔應傳送")
		}
		e.fight = nil
	})
	w.Chat(int(c.ID), "near", "/levelspot 1", 0, 3)
	w.Do(func() {
		if w.players[int(c.ID)].floor != LevelSpots[0].Floor {
			t.Error("指定編號應傳送去該地點")
		}
	})
}

// 回歸：陪練治療係合成 UseItem（ItemSlot=-1，冇背包格），回合結算扣道具唔可以拎 inv[-1] panic。
// 生產 log：fight.go afterMemberTurn index out of range [-1]（主人殘血、陪練治療嗰回合）。
func TestCompanionHealTurnNoPanic(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "healpanic", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	panics0 := w.Panics()
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 20
		w.useDoll(e)
		comp := w.companionsOf(e)[0]
		b := battle.New(w.rnd)
		room := &battleRoom{b: b, members: []*entity{e, comp}}
		e.fight = &fight{room: room, b: b, slot: 0, pet: -1}
		comp.fight = &fight{room: room, b: b, slot: 1, pet: -1}
		b.Add(&battle.Fighter{Slot: 0, Name: e.name, Level: 20, HP: 40, MaxHP: 200, Player: true})
		b.Add(&battle.Fighter{Slot: 1, Name: comp.name, Level: 20, HP: 200, MaxHP: 200, MP: 100, Player: true})
		b.Add(&battle.Fighter{Slot: 10, Name: "敵", Level: 10, HP: 80, MaxHP: 80})
		cmd := w.companionCommand(comp)
		if cmd.Kind != battle.UseItem || cmd.ItemSlot != -1 {
			t.Fatalf("主人殘血陪練應合成治療：%+v", cmd)
		}
		comp.fight.cmd = &cmd
		// 模擬 battle 結算事件：治療用掉（Consume），世界層唔應扣任何背包格、唔應 panic
		ev := []battle.Event{{Actor: 1, Kind: battle.UseItem, Target: 0, Consume: true}}
		w.afterMemberTurn(comp, ev)
		if comp.fight.cmd != nil {
			t.Error("結算後指令應清走")
		}
		// 真人用真道具仍然照扣一格（唔好修到唔扣）
		slot := -1
		for i, it := range e.inv {
			if it != nil && i >= data.EquipSlots {
				slot = i
				break
			}
		}
		if slot < 0 {
			t.Fatal("主人背包應有道具")
		}
		before := e.inv[slot].count()
		uc := battle.Command{Kind: battle.UseItem, Target: 0, ItemSlot: slot}
		e.fight.cmd = &uc
		w.afterMemberTurn(e, []battle.Event{{Actor: 0, Kind: battle.UseItem, Target: 0, Consume: true}})
		if before > 1 && (e.inv[slot] == nil || e.inv[slot].count() != before-1) {
			t.Errorf("真道具應扣一個：before=%d after=%v", before, e.inv[slot])
		}
		if before == 1 && e.inv[slot] != nil {
			t.Error("真道具用完應清空格")
		}
		e.fight, comp.fight = nil, nil
	})
	if w.Panics() != panics0 {
		t.Errorf("陪練治療結算唔應 panic：panics %d -> %d", panics0, w.Panics())
	}
}

// 回歸（2026-12-30 玩家大波連 + Leung 要求）：主人倒下、兩名陪練在場時即時退出戰鬥，
// 唔好等陪練打晒敵人先出嚟；判負，未打完嘅敵人唔派經驗/戰利品，陪練留隊。
func TestOwnerDeadCompanionsExitImmediately(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "deadowner", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Level = 36
		w.useDoll(e)
		w.useDoll(e)
		comps := w.companionsOf(e)
		if len(comps) != 2 {
			t.Fatalf("應有兩名陪練：%d", len(comps))
		}
		b := battle.New(w.rnd)
		room := &battleRoom{b: b, members: []*entity{e, comps[0], comps[1]}}
		e.fight = &fight{room: room, b: b, slot: 0, pet: -1}
		comps[0].fight = &fight{room: room, b: b, slot: 1, pet: -1}
		comps[1].fight = &fight{room: room, b: b, slot: 2, pet: -1}
		b.Add(&battle.Fighter{Slot: 0, Name: e.name, Level: 36, HP: 0, MaxHP: 200, Player: true}) // 主人已倒下
		b.Add(&battle.Fighter{Slot: 1, Name: comps[0].name, Level: 36, HP: 200, MaxHP: 200, MP: 100, Atk: 10, Quick: 200, Player: true})
		b.Add(&battle.Fighter{Slot: 2, Name: comps[1].name, Level: 36, HP: 200, MaxHP: 200, MP: 100, Atk: 10, Quick: 190, Player: true})
		b.Add(&battle.Fighter{Slot: 10, Name: "敵", Level: 10, HP: 1000, MaxHP: 1000, Atk: 1, Quick: 1, Exp: 999})
		if !w.onlyCompanionsLeft(room) {
			t.Error("主人倒下只剩陪練，應觸發即時退出")
		}
		cl.take()
		w.resolveTurn(room)
		if e.fight != nil || comps[0].fight != nil || comps[1].fight != nil {
			t.Error("主人倒下應即時結束戰鬥，唔等陪練打晒")
		}
		if b.F[10].HP <= 0 {
			t.Error("測試敵人應未被打死，證明係即時退出而唔係打贏完場")
		}
		if e.char.HP != 1 {
			t.Errorf("主人倒下完場 HP 應回復 1：%d", e.char.HP)
		}
		if len(w.companionsOf(e)) != 2 {
			t.Error("完場後陪練應仍在隊，可繼續跟隨/再召喚")
		}
		end, ok := find[*proto.BattleEnd](cl.take())
		if !ok || end.Result != "lose" || end.Exp != 0 || len(end.Items) != 0 {
			t.Errorf("即時退出應判負、冇經驗/戰利品：ok=%v end=%+v", ok, end)
		}
	})
}

// 真人隊友仲生存時，主人倒下唔觸發即時退出，戰鬥照常打落去。
func TestOwnerDeadRealTeammateAliveContinues(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "deadowner2", h.Floor, h.X, h.Y)
	c2 := newChar(t, db, "teammate", h.Floor, h.X, h.Y)
	w.Enter(c, &fakeClient{})
	w.Enter(c2, &fakeClient{})
	w.Do(func() {
		e := w.players[int(c.ID)]
		mate := w.players[int(c2.ID)]
		e.char.Level = 36
		w.useDoll(e)
		w.useDoll(e)
		comps := w.companionsOf(e)
		b := battle.New(w.rnd)
		room := &battleRoom{b: b, members: []*entity{e, comps[0], comps[1], mate}}
		e.fight = &fight{room: room, b: b, slot: 0, pet: -1}
		comps[0].fight = &fight{room: room, b: b, slot: 1, pet: -1}
		comps[1].fight = &fight{room: room, b: b, slot: 2, pet: -1}
		guard := battle.Command{Kind: battle.Guard}
		mate.fight = &fight{room: room, b: b, slot: 3, pet: -1, cmd: &guard}
		b.Add(&battle.Fighter{Slot: 0, Name: e.name, Level: 36, HP: 0, MaxHP: 200, Player: true})
		b.Add(&battle.Fighter{Slot: 1, Name: comps[0].name, Level: 36, HP: 200, MaxHP: 200, MP: 100, Atk: 10, Quick: 200, Player: true})
		b.Add(&battle.Fighter{Slot: 2, Name: comps[1].name, Level: 36, HP: 200, MaxHP: 200, MP: 100, Atk: 10, Quick: 190, Player: true})
		b.Add(&battle.Fighter{Slot: 3, Name: mate.name, Level: 36, HP: 200, MaxHP: 200, Quick: 180, Player: true})
		b.Add(&battle.Fighter{Slot: 10, Name: "敵", Level: 10, HP: 1000, MaxHP: 1000, Atk: 1, Quick: 1})
		if w.onlyCompanionsLeft(room) {
			t.Error("真人隊友仲生存，唔應觸發即時退出")
		}
		w.resolveTurn(room)
		if e.fight == nil || mate.fight == nil {
			t.Error("真人隊友生存時戰鬥應繼續")
		}
		if room.timer != nil {
			room.timer.Stop()
		}
	})
}

// 陪練騎寵/出戰寵只係外觀：跟主人騎乘形象、ghostSprite 跟主人出戰寵，唔加騎寵數值。
func TestCompanionVisualRideAndGhost(t *testing.T) {
	w, db, g := setup(t)
	w.Rules.Starter.Enabled = true
	tiger := petByTemp(t, g, 193)
	c, _ := petOwner(t, w, db, "visualowner", 20, 100)
	id := int(c.ID)
	rideSlot := givePet(t, w, id, tiger, 1)
	battleSlot := givePet(t, w, id, tiger, 1)
	w.Do(func() {
		e := w.players[id]
		e.pets.Pets[rideSlot].VariableAI = 100 * 100
		e.pets.Battle = battleSlot
	})
	w.PetRide(id, rideSlot)
	w.Do(func() {
		e := w.players[id]
		// PetRide 會清 Battle 如果同格；呢度唔同格，確保出戰寵仲喺度
		e.pets.Battle = battleSlot
		w.useDoll(e)
		comps := w.companionsOf(e)
		if len(comps) != 1 {
			t.Fatalf("應召喚1名陪練，得到 %d", len(comps))
		}
		comp := comps[0]
		if comp.sprite != w.rideSprite(e) || comp.sprite == 100010 {
			t.Errorf("陪練應跟主人騎乘外觀 %d，得到 %d", w.rideSprite(e), comp.sprite)
		}
		if comp.pets.Ride >= 0 {
			t.Error("陪練唔應真係 set pets.Ride（會加數值）")
		}
		room := &battleRoom{members: []*entity{e, comp}}
		comp.fight = &fight{room: room, slot: 1}
		f := &battle.Fighter{Slot: 1, Name: comp.name, Sprite: comp.sprite}
		bf := w.fighterInfo(room, f)
		if bf.GhostSprite != e.pets.Pets[battleSlot].Sprite {
			t.Errorf("ghostSprite 應跟主人出戰寵 %d，得到 %d", e.pets.Pets[battleSlot].Sprite, bf.GhostSprite)
		}
		if bf.RideMaxHp != 0 {
			t.Error("陪練唔應有騎寵血條/數值")
		}
	})
}
