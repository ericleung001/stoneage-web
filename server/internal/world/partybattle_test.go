package world

import (
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// 組隊戰鬥（Leung 2026-12-30 回報「得我出招」）：兩名真人 + 陪練同隊，
// 隊長先落指令唔可以結算，要等隊友落埋；結算回合兩名真人都要出招。
func TestPartyBattleBothHumansAct(t *testing.T) {
	w, db, g := setup(t)
	w.Rules.Starter.Enabled = true
	ca, cla := petOwner(t, w, db, "pleader", 30, 60)
	cb, clb := petOwner(t, w, db, "pmember", 30, 60)
	a, b := int(ca.ID), int(cb.ID)
	// 隊長召喚兩名陪練，隊友再入隊（slots：隊長、陪練、陪練、隊友）
	w.Do(func() {
		ea := w.players[a]
		w.useDoll(ea)
		w.useDoll(ea)
		w.joinPartyMain(w.players[b], ea)
		if len(w.companionsOf(ea)) != 2 || w.players[b].party != ea.party {
			t.Fatalf("陪練/隊友入隊失敗：companions=%d", len(w.companionsOf(ea)))
		}
	})
	cla.take()
	clb.take()
	var enemySlot int
	w.Do(func() {
		ea := w.players[a]
		en := enemyFighter(w, petEnemy(t, g, 1), 30, battle.EnemySlot(0))
		en.HP, en.MaxHP = 100000, 100000 // 唔好一回合打死
		enemySlot = en.Slot
		w.startBattleWith(ea, []*battle.Fighter{en}, nil, nil)
		if len(ea.fight.room.members) != 4 {
			t.Fatalf("戰鬥應有 4 人（2 真人+2 陪練）：%d", len(ea.fight.room.members))
		}
	})
	// 兩人都收到 BattleStart，MySlot 各自正確
	sa, okA := find[*proto.BattleStart](cla.take())
	sb, okB := find[*proto.BattleStart](clb.take())
	if !okA || !okB {
		t.Fatalf("兩人都要收到 BattleStart：leader=%v member=%v", okA, okB)
	}
	if sa.MySlot == sb.MySlot {
		t.Fatalf("兩人 MySlot 唔可以相同：%d", sa.MySlot)
	}
	// 隊長先落指令：唔結算（隊友未落）
	w.BattleCommand(a, "attack", enemySlot, -1)
	w.BattlePetCommand(a, -1, enemySlot) // 新手寵出戰，寵物指令都要落
	if _, ok := find[*proto.BattleTurn](cla.take()); ok {
		t.Fatal("隊友未落指令就結算咗，隊友出唔到招")
	}
	clb.take()
	// 隊友落指令：結算，兩名真人都要有攻擊事件
	w.BattleCommand(b, "attack", enemySlot, -1)
	w.BattlePetCommand(b, -1, enemySlot)
	turn, ok := find[*proto.BattleTurn](clb.take())
	if !ok {
		t.Fatal("兩人都落指令後應結算")
	}
	acted := map[int]bool{}
	for _, ev := range turn.Events {
		acted[ev.Actor] = true
	}
	if !acted[sa.MySlot] || !acted[sb.MySlot] {
		t.Fatalf("兩名真人都要出招：leader slot %d acted=%v, member slot %d acted=%v, events=%+v",
			sa.MySlot, acted[sa.MySlot], sb.MySlot, acted[sb.MySlot], turn.Events)
	}
	// 第二回合隊友先落、隊長後落，同樣要等齊
	cla.take()
	w.BattleCommand(b, "guard", -1, -1)
	w.BattlePetCommand(b, -1, enemySlot)
	if _, ok := find[*proto.BattleTurn](clb.take()); ok {
		t.Fatal("第二回合隊長未落指令就結算咗")
	}
	w.BattleCommand(a, "guard", -1, -1)
	w.BattlePetCommand(a, -1, enemySlot)
	if _, ok := find[*proto.BattleTurn](cla.take()); !ok {
		t.Fatal("第二回合兩人落齊應結算")
	}
	// 超時結算：只有隊長落指令，計時器 resolveTurn 時隊友當無行動、隊長照出招，唔卡死
	cla.take()
	clb.take()
	w.BattleCommand(a, "attack", enemySlot, -1)
	w.BattlePetCommand(a, -1, enemySlot) // 新手寵出戰，寵物指令都要落
	w.Do(func() { w.resolveTurn(w.players[a].fight.room) })
	turn, ok = find[*proto.BattleTurn](cla.take())
	if !ok {
		t.Fatal("超時應結算")
	}
	acted = map[int]bool{}
	for _, ev := range turn.Events {
		acted[ev.Actor] = true
	}
	if !acted[sa.MySlot] {
		t.Fatal("超時結算隊長應照出招")
	}
	w.Do(func() { w.endBattle(w.players[a].fight.room, 0) })
}
