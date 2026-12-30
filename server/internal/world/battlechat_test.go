package world

import (
	"strings"
	"time"
	"testing"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

// 戰鬥頻道（2026-12-30 玩家要求）：只限同一場戰鬥嘅真人參戰者；
// 觀戰者、場外人收唔到，場外人用戰鬥頻道被拒。
func TestBattleChannelParticipantsOnly(t *testing.T) {
	w, db, g := setup(t)
	w.Rules.Starter.Enabled = true
	ca, cla := petOwner(t, w, db, "bc-leader", 30, 60)
	cb, clb := petOwner(t, w, db, "bc-member", 30, 60)
	co, clo := petOwner(t, w, db, "bc-outsider", 30, 60)
	cw, clw := petOwner(t, w, db, "bc-watcher", 30, 60)
	a, b, o, wt := int(ca.ID), int(cb.ID), int(co.ID), int(cw.ID)
	w.Do(func() {
		ea := w.players[a]
		w.useDoll(ea) // 陪練同場，唔可以收到戰鬥頻道（無 client，靠 companionOf 過濾）
		w.joinPartyMain(w.players[b], ea)
		en := enemyFighter(w, petEnemy(t, g, 1), 30, battle.EnemySlot(0))
		en.HP, en.MaxHP = 100000, 100000
		w.startBattleWith(ea, []*battle.Fighter{en}, nil, nil)
		// 觀戰者掛入同一場嘅 watchers
		room := ea.fight.room
		room.watchers = append(room.watchers, w.players[wt])
		w.players[wt].watch = room
	})
	cla.take()
	clb.take()
	clo.take()
	clw.take()
	heard := func(cl *fakeClient, text string) bool {
		w.Do(func() {})
		for _, m := range cl.take() {
			if c, ok := m.(*proto.ChatMsg); ok && c.Channel == "battle" && c.Text == text {
				return true
			}
		}
		return false
	}
	// 參戰者講：自己同隊友都收到
	w.Chat(a, "battle", "集火嗰隻", 0, 3)
	if !heard(cla, "集火嗰隻") || !heard(clb, "集火嗰隻") {
		t.Fatal("參戰者（自己+隊友）應收到戰鬥頻道")
	}
	if heard(clo, "集火嗰隻") {
		t.Fatal("場外人唔可以收到戰鬥頻道")
	}
	if heard(clw, "集火嗰隻") {
		t.Fatal("觀戰者唔可以收到戰鬥頻道")
	}
	// 隊友回覆：隊長收到
	w.Chat(b, "battle", "收到", 0, 3)
	if !heard(cla, "收到") {
		t.Fatal("隊友嘅戰鬥頻道訊息隊長應收到")
	}
	clb.take()
	// 場外人用戰鬥頻道：被拒，參戰者收唔到
	w.Chat(o, "battle", "偷聽", 0, 3)
	if heard(cla, "偷聽") || heard(clb, "偷聽") {
		t.Fatal("場外人唔可以喺戰鬥頻道發言")
	}
	if !strings.Contains(fmtMsgs(clo.take()), "不在战斗中") {
		t.Fatal("場外人用戰鬥頻道應收到拒絕提示")
	}
	// 觀戰者用戰鬥頻道：同樣被拒
	w.Chat(wt, "battle", "觀戰講嘢", 0, 3)
	if heard(cla, "觀戰講嘢") {
		t.Fatal("觀戰者唔可以喺戰鬥頻道發言")
	}
	if !strings.Contains(fmtMsgs(clw.take()), "不在战斗中") {
		t.Fatal("觀戰者用戰鬥頻道應收到拒絕提示")
	}
	// 禁言一致：被禁言嘅參戰者講唔出
	w.Do(func() { w.players[a].muteUntil = w.now().Add(time.Minute) })
	w.Chat(a, "battle", "禁言中", 0, 3)
	if heard(clb, "禁言中") {
		t.Fatal("禁言中唔可以喺戰鬥頻道發言")
	}
}
