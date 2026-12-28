package world

import (
	"context"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func TestArenaScheduleRotation(t *testing.T) {
	w, _, _ := setup(t)
	// 香港時間 21:30 應開放；模式按日輪換，隔日不同
	d1 := time.Date(2026, 12, 28, 21, 30, 0, 0, arenaHKLoc)
	open, mode1, _, _, _ := w.arenaWindow(d1)
	if !open || (mode1 != "1v1" && mode1 != "5v5") {
		t.Fatalf("21:30 應開放：%v %s", open, mode1)
	}
	open2, mode2, _, _, next := w.arenaWindow(d1.AddDate(0, 0, 1))
	if !open2 || mode2 == mode1 {
		t.Errorf("隔日應輪換模式：%s -> %s", mode1, mode2)
	}
	if open3, _, _, _, _ := w.arenaWindow(time.Date(2026, 12, 28, 20, 0, 0, 0, arenaHKLoc)); open3 {
		t.Error("20:00 不應開放")
	}
	if next.IsZero() {
		t.Error("應有下一場時間")
	}
}

func TestArenaMatchAndSettle(t *testing.T) {
	w, db, _ := setup(t)
	ca, cla := petOwner(t, w, db, "arenaA", 10, 60)
	cb, clb := petOwner(t, w, db, "arenaB", 10, 60)
	a, b := int(ca.ID), int(cb.ID)
	w.Do(func() {
		w.arena.gmOpen, w.arena.gmMode = true, "1v1"
		w.players[a].ip, w.players[b].ip = "1.1.1.1", "2.2.2.2"
		w.players[a].pets.Battle, w.players[b].pets.Battle = -1, -1
	})
	w.ArenaJoin(a, "1v1")
	w.Do(func() {
		if w.players[a].fight != nil {
			t.Error("一人排隊不應開打")
		}
	})
	w.ArenaJoin(b, "1v1")
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if ea.fight == nil || eb.fight == nil || ea.fight.room.arena == nil || eb.fight.slot != battle.SideOffset {
			t.Fatalf("配對後應開打擂台：%+v %+v", ea.fight, eb.fight)
		}
		room := ea.fight.room
		room.b.F[eb.fight.slot].HP = 0
		room.b.F[eb.fight.slot].KilledBy = ea.fight.slot
		w.duelDeaths(room)
		w.endBattle(room, 0)
	})
	balA, _, err := db.ArenaBalance(context.Background(), ca.ID, w.arenaDay())
	if err != nil || balA != w.Arena.WinPoints {
		t.Errorf("勝方應得 %d 分：%d %v", w.Arena.WinPoints, balA, err)
	}
	balB, _, _ := db.ArenaBalance(context.Background(), cb.ID, w.arenaDay())
	if balB != w.Arena.LosePoints {
		t.Errorf("負方應得 %d 分：%d", w.Arena.LosePoints, balB)
	}
	if _, ok := find[*proto.ArenaState](cla.take()); !ok {
		t.Error("結算後應推送 ArenaState")
	}
	_ = clb
}

func TestArenaSameIPBlockedAndForfeit(t *testing.T) {
	w, db, _ := setup(t)
	ca, _ := petOwner(t, w, db, "arenaC", 10, 60)
	cb, _ := petOwner(t, w, db, "arenaD", 10, 60)
	a, b := int(ca.ID), int(cb.ID)
	w.Do(func() {
		w.arena.gmOpen, w.arena.gmMode = true, "1v1"
		w.players[a].ip, w.players[b].ip = "9.9.9.9", "9.9.9.9" // 同 IP 不准對戰
	})
	w.ArenaJoin(a, "1v1")
	w.ArenaJoin(b, "1v1")
	w.Do(func() {
		if w.players[a].fight != nil || w.players[b].fight != nil {
			t.Fatal("同 IP 不應配對開打")
		}
		// 改 IP 後重新配對，再測試斷線棄權
		w.players[b].ip = "8.8.8.8"
		w.arenaTryMatch()
		if w.players[a].fight == nil {
			t.Fatal("改 IP 後應開打")
		}
		w.leave(w.players[b]) // 斷線 = 棄權
		room := w.players[a].fight.room
		w.endBattle(room, 0)
	})
	balB, _, _ := db.ArenaBalance(context.Background(), cb.ID, w.arenaDay())
	if balB != w.Arena.ForfeitPts {
		t.Errorf("棄權應得 %d 分：%d", w.Arena.ForfeitPts, balB)
	}
	balA, _, _ := db.ArenaBalance(context.Background(), ca.ID, w.arenaDay())
	if balA != w.Arena.WinPoints {
		t.Errorf("對手棄權勝方應得 %d 分：%d", w.Arena.WinPoints, balA)
	}
}

func TestArenaRedeemGold(t *testing.T) {
	w, db, _ := setup(t)
	ca, _ := petOwner(t, w, db, "arenaE", 10, 60)
	a := int(ca.ID)
	// 直接派 100 分再兌換 gold10k
	if _, err := db.ArenaAward(context.Background(), arenaAwardForTest(ca)); err != nil {
		t.Fatal(err)
	}
	goldBefore := 0
	w.Do(func() { goldBefore = w.players[a].char.Gold })
	w.ArenaRedeem(a, "gold10k", "test-nonce-1")
	w.Do(func() {
		if got := w.players[a].char.Gold; got != goldBefore+10000 {
			t.Errorf("兌換應加 10000 石幣：%d -> %d", goldBefore, got)
		}
	})
	w.ArenaRedeem(a, "gold10k", "test-nonce-1") // 重送不應再派
	w.Do(func() {
		if got := w.players[a].char.Gold; got != goldBefore+10000 {
			t.Errorf("重送不應重複兌換：%d", got)
		}
	})
}

func arenaAwardForTest(ca store.Character) store.ArenaAwardRequest {
	return store.ArenaAwardRequest{MatchID: "test-seed", CharID: ca.ID, AccountID: ca.AccountID,
		Day: time.Now().In(arenaHKLoc).Format("2006-01-02"), Base: 100, Result: "win", OpponentKey: "x", DailyCap: 0}
}
