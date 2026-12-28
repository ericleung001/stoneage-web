package world

import (
	"strings"
	"sync"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 招募板測試：用可控時鐘（w.now）驗過期與限速，唔使真等。
type pfClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *pfClock) now() time.Time { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *pfClock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

func pfSetup(t *testing.T) (*World, store.Store, *pfClock) {
	t.Helper()
	w, db, _ := setup(t)
	clock := &pfClock{t: time.Now()}
	w.Do(func() { w.now = clock.now })
	return w, db, clock
}

func pfCmd(w *World, charID int, cmd string, id int, purpose string, min, max, target int, accept bool) {
	w.PartyFinder(charID, &proto.PartyFinder{Cmd: cmd, ID: id, Purpose: purpose, MinLevel: min, MaxLevel: max, Target: target, Accept: accept})
}

// pfBoard 取 client 收到嘅最後一份看板（冇就 nil），順便清走訊息。
func pfBoard(cl *fakeClient) *proto.PartyFinderBoard {
	var board *proto.PartyFinderBoard
	for _, m := range cl.take() {
		if b, ok := m.(*proto.PartyFinderBoard); ok {
			board = b
		}
	}
	return board
}

func pfCreate(t *testing.T, w *World, clock *pfClock, charID int, cl *fakeClient, purpose string, min, max int) int {
	t.Helper()
	clock.add(11 * time.Second) // 避開發布冷卻
	pfCmd(w, charID, "create", 0, purpose, min, max, 0, false)
	board := pfBoard(cl)
	if board == nil || len(board.Listings) == 0 || !board.Listings[0].Mine {
		t.Fatalf("發布後看板應有自己嘅招募：%+v", board)
	}
	return board.Listings[0].ID
}

// 發布 → 瀏覽 → 申請 → 隊長邀請入隊（走既有 joinPartyMain）。
func TestPartyFinderFlow(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfmember", 45, 60)
	a, b := int(ca.ID), int(cb.ID)

	id := pfCreate(t, w, clock, a, cla, "刷经验，缺打手", 40, 60)

	pfCmd(w, b, "list", 0, "", 0, 0, 0, false)
	board := pfBoard(clb)
	if board == nil || len(board.Listings) != 1 {
		t.Fatalf("B 應睇到 1 條招募：%+v", board)
	}
	l := board.Listings[0]
	if l.LeaderName != "pfleader" || l.Purpose != "刷经验，缺打手" || l.MinLevel != 40 || l.MaxLevel != 60 || l.Members != 1 || l.Mine || l.Applied || l.ExpiresIn <= 0 {
		t.Errorf("招募內容唔啱：%+v", l)
	}
	if len(board.Applicants) != 0 {
		t.Errorf("唔係自己嘅招募唔應睇到申請人名單")
	}

	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	board = pfBoard(clb)
	if board == nil || len(board.Listings) != 1 || !board.Listings[0].Applied {
		t.Fatalf("申請後應標示已申請：%+v", board)
	}
	msgs := cla.take()
	if !strings.Contains(fmtMsgs(msgs), "申请加入你的队伍") {
		t.Errorf("隊長應收到申請通知")
	}
	leaderBoard, ok := find[*proto.PartyFinderBoard](msgs)
	if !ok || len(leaderBoard.Applicants) != 1 || leaderBoard.Applicants[0].CharID != b || !leaderBoard.Applicants[0].SameFloor {
		t.Fatalf("隊長看板應有申請人 B：%+v", leaderBoard)
	}

	clock.add(2 * time.Second)
	pfCmd(w, a, "decide", 0, "", 0, 0, b, true)
	w.Do(func() {
		ea, eb := w.players[a], w.players[b]
		if !ea.isLeader() || eb.party != ea.party || ea.party.slots[1] != eb {
			t.Errorf("邀請後 B 應入隊做隊員")
		}
	})
	if _, ok := find[*proto.PartyMember](clb.take()); !ok {
		t.Errorf("B 應收到 PartyMember（既有入隊流程）")
	}
	board = pfBoard(cla)
	if board == nil || len(board.Applicants) != 0 || len(board.Listings) != 1 || board.Listings[0].Members != 2 {
		t.Errorf("入隊後申請人名單應清空、招募人數變 2：%+v", board)
	}
}

// 發布驗證：目的、等級範圍、組隊開關、禁言、隊員唔可以發布。
func TestPartyFinderCreateValidation(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfvleader", 50, 60)
	cb, _ := petOwner(t, w, db, "pfvmember", 50, 60)
	a, b := int(ca.ID), int(cb.ID)

	bad := []struct {
		purpose  string
		min, max int
	}{
		{"", 1, 200}, {"   ", 1, 200}, {strings.Repeat("字", 41), 1, 200},
		{"有\n換行", 1, 200}, {"正常", 0, 200}, {"正常", 1, 201}, {"正常", 60, 40},
	}
	for _, tc := range bad {
		clock.add(11 * time.Second)
		pfCmd(w, a, "create", 0, tc.purpose, tc.min, tc.max, 0, false)
		if board := pfBoard(cla); board == nil || len(board.Listings) != 0 {
			t.Errorf("唔合法發布（%q %d-%d）唔應有招募：%+v", tc.purpose, tc.min, tc.max, board)
		}
	}

	// 組隊開關關咗唔可以發布
	w.Do(func() { w.players[a].fs &^= fsParty })
	clock.add(11 * time.Second)
	pfCmd(w, a, "create", 0, "正常招募", 1, 200, 0, false)
	if board := pfBoard(cla); board == nil || len(board.Listings) != 0 {
		t.Errorf("組隊開關關咗唔應發布到")
	}
	w.Do(func() { w.players[a].fs |= fsParty })

	// 禁言中唔可以發布（目的係公開文字）
	w.Do(func() { w.players[a].muteUntil = clock.now().Add(time.Hour) })
	clock.add(11 * time.Second)
	pfCmd(w, a, "create", 0, "正常招募", 1, 200, 0, false)
	if board := pfBoard(cla); board == nil || len(board.Listings) != 0 {
		t.Errorf("禁言中唔應發布到")
	}
	w.Do(func() { w.players[a].muteUntil = time.Time{} })

	// A 發布、B 入隊做隊員之後，B 唔可以發布
	pfCreate(t, w, clock, a, cla, "正常招募", 1, 200)
	w.Do(func() { w.joinPartyMain(w.players[b], w.players[a]) })
	clock.add(11 * time.Second)
	pfCmd(w, b, "create", 0, "隊員招募", 1, 200, 0, false)
	msgs := fmtMsgs(cla.take())
	_ = msgs
	w.Do(func() {
		if _, own := w.pf.byLeader[b]; own {
			t.Errorf("隊員唔應有自己嘅招募")
		}
	})
}

// 申請驗證：等級唔啱、自己嘅招募、重複申請、同時申請上限、已有隊伍。
func TestPartyFinderApplyValidation(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfaleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfalow", 10, 60)
	cc, clc := petOwner(t, w, db, "pfaok", 50, 60)
	a, b, c := int(ca.ID), int(cb.ID), int(cc.ID)
	id := pfCreate(t, w, clock, a, cla, "只要高等级", 40, 60)

	// 等級太低
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	if !strings.Contains(fmtMsgs(clb.take()), "不在招募范围") {
		t.Errorf("等級唔啱應被拒")
	}
	// 自己嘅招募
	clock.add(6 * time.Second)
	pfCmd(w, a, "apply", id, "", 0, 0, 0, false)
	if !strings.Contains(fmtMsgs(cla.take()), "自己的招募") {
		t.Errorf("申請自己嘅招募應被拒")
	}
	// 正常申請 + 重複申請
	pfCmd(w, c, "apply", id, "", 0, 0, 0, false)
	clc.take()
	clock.add(6 * time.Second)
	pfCmd(w, c, "apply", id, "", 0, 0, 0, false)
	if !strings.Contains(fmtMsgs(clc.take()), "已经申请过") {
		t.Errorf("重複申請應被拒")
	}
	// 取消後可以再申請
	clock.add(6 * time.Second)
	pfCmd(w, c, "cancel", id, "", 0, 0, 0, false)
	clc.take()
	clock.add(6 * time.Second)
	pfCmd(w, c, "apply", id, "", 0, 0, 0, false)
	if board := pfBoard(clc); board == nil || !board.Listings[0].Applied {
		t.Errorf("取消後應可以再申請")
	}
	// 已有隊伍唔可以申請（C 入咗 A 隊之後申請另一條）
	cd, cld := petOwner(t, w, db, "pfaleader2", 50, 60)
	d := int(cd.ID)
	id2 := pfCreate(t, w, clock, d, cld, "第二条", 1, 200)
	clock.add(2 * time.Second)
	pfCmd(w, a, "decide", 0, "", 0, 0, c, true)
	cla.take()
	clc.take()
	clock.add(6 * time.Second)
	pfCmd(w, c, "apply", id2, "", 0, 0, 0, false)
	if !strings.Contains(fmtMsgs(clc.take()), "已经有队伍") {
		t.Errorf("已有隊伍申請應被拒")
	}
}

// 同時申請上限 3 條。
func TestPartyFinderApplyCap(t *testing.T) {
	w, db, clock := pfSetup(t)
	cc, clc := petOwner(t, w, db, "pfcap", 50, 60)
	c := int(cc.ID)
	var ids []int
	for i := 0; i < 4; i++ {
		lc, cl := petOwner(t, w, db, "pfcapleader"+string(rune('a'+i)), 50, 60)
		ids = append(ids, pfCreate(t, w, clock, int(lc.ID), cl, "招募", 1, 200))
	}
	for i, id := range ids {
		clock.add(6 * time.Second)
		pfCmd(w, c, "apply", id, "", 0, 0, 0, false)
		msgs := fmtMsgs(clc.take())
		if i < pfMaxApplying && strings.Contains(msgs, "同时最多申请") {
			t.Errorf("第 %d 條申請唔應被上限擋", i+1)
		}
		if i == pfMaxApplying && !strings.Contains(msgs, "同时最多申请") {
			t.Errorf("第 4 條申請應被上限擋：%s", msgs)
		}
	}
}

// 拒絕申請、跨樓層邀請被拒、同樓層先邀請到。
func TestPartyFinderDecide(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfdleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfdmember", 50, 60)
	cc, clc := petOwner(t, w, db, "pfdother", 50, 60)
	a, b, c := int(ca.ID), int(cb.ID), int(cc.ID)
	id := pfCreate(t, w, clock, a, cla, "招募", 1, 200)

	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	clb.take()
	cla.take()
	clock.add(2 * time.Second)
	pfCmd(w, a, "decide", 0, "", 0, 0, b, false)
	if !strings.Contains(fmtMsgs(clb.take()), "没有接受你的申请") {
		t.Errorf("被拒申請人應收到通知")
	}
	if board := pfBoard(cla); board == nil || len(board.Applicants) != 0 {
		t.Errorf("拒絕後名單應清空")
	}

	// C 喺另一樓層申請，邀請應被拒；返嚟同樓層先得
	var otherFloor int
	w.Do(func() {
		for f := range w.game.Floors {
			if f != w.players[a].floor {
				otherFloor = f
				break
			}
		}
		w.players[c].floor = otherFloor
	})
	clock.add(6 * time.Second)
	pfCmd(w, c, "apply", id, "", 0, 0, 0, false)
	clc.take()
	cla.take()
	clock.add(2 * time.Second)
	pfCmd(w, a, "decide", 0, "", 0, 0, c, true)
	if !strings.Contains(fmtMsgs(cla.take()), "不在同一楼层") {
		t.Errorf("跨樓層邀請應被拒")
	}
	w.Do(func() {
		if w.players[c].party != nil {
			t.Errorf("跨樓層唔應入到隊")
		}
		w.players[c].floor = w.players[a].floor
	})
	clock.add(2 * time.Second)
	pfCmd(w, a, "decide", 0, "", 0, 0, c, true)
	w.Do(func() {
		if w.players[c].party != w.players[a].party {
			t.Errorf("同樓層邀請應入隊")
		}
	})
}

// 過期：招募 30 分鐘、申請 10 分鐘；重新發布續期兼保留申請人。
func TestPartyFinderExpiry(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfxleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfxmember", 50, 60)
	a, b := int(ca.ID), int(cb.ID)
	id := pfCreate(t, w, clock, a, cla, "招募", 1, 200)
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	clb.take()
	cla.take()

	// 11 分鐘後申請過期，招募仲喺度
	clock.add(11 * time.Minute)
	pfCmd(w, a, "list", 0, "", 0, 0, 0, false)
	board := pfBoard(cla)
	if board == nil || len(board.Listings) != 1 || len(board.Applicants) != 0 {
		t.Fatalf("申請應過期、招募仲喺度：%+v", board)
	}

	// B 再申請，A 重新發布續期：申請人保留、有效期重計
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	clb.take()
	cla.take()
	clock.add(25 * time.Minute)                  // 距原發布 36 分鐘，唔續期就已經過期；但申請又過咗 10 分鐘
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false) // 申請已過期被清，可以再申請（招募本身要先未過期先得）
	if board := pfBoard(clb); board != nil && len(board.Listings) != 0 {
		t.Fatalf("招募 30 分鐘後應過期消失：%+v", board)
	}

	// 重新發布一條，25 分鐘時續期，再過 25 分鐘仲喺度
	id = pfCreate(t, w, clock, a, cla, "第二条", 1, 200)
	clock.add(25 * time.Minute)
	clock.add(11 * time.Second)
	pfCmd(w, a, "create", 0, "第二条（续）", 1, 200, 0, false)
	board = pfBoard(cla)
	if board == nil || len(board.Listings) != 1 || board.Listings[0].ID != id || board.Listings[0].Purpose != "第二条（续）" {
		t.Fatalf("續期應更新同一條招募：%+v", board)
	}
	clock.add(25 * time.Minute)
	pfCmd(w, b, "list", 0, "", 0, 0, 0, false)
	if board := pfBoard(clb); board == nil || len(board.Listings) != 1 {
		t.Errorf("續期後招募應仲喺度")
	}
}

// 限速：發布/申請太密被擋，看板刷太密靜默。
func TestPartyFinderRateLimit(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfrleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfrmember", 50, 60)
	a, b := int(ca.ID), int(cb.ID)
	id := pfCreate(t, w, clock, a, cla, "招募", 1, 200)

	pfCmd(w, a, "create", 0, "改目的", 1, 200, 0, false)
	if !strings.Contains(fmtMsgs(cla.take()), "操作太频繁") {
		t.Errorf("發布太密應被限速")
	}
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	clb.take()
	cla.take()
	pfCmd(w, b, "cancel", id, "", 0, 0, 0, false)
	if !strings.Contains(fmtMsgs(clb.take()), "操作太频繁") {
		t.Errorf("申請後即刻取消應被限速")
	}
	pfCmd(w, b, "list", 0, "", 0, 0, 0, false)
	if pfBoard(clb) == nil {
		t.Errorf("第一次看板應有回覆")
	}
	pfCmd(w, b, "list", 0, "", 0, 0, 0, false)
	if pfBoard(clb) != nil {
		t.Errorf("看板刷太密應靜默（唔回覆）")
	}
	clock.add(3 * time.Second)
	pfCmd(w, b, "list", 0, "", 0, 0, 0, false)
	if pfBoard(clb) == nil {
		t.Errorf("過咗冷卻看板應有回覆")
	}
}

// 隊長關閉招募通知申請人；隊伍滿咗自動結束招募。
func TestPartyFinderCloseAndFull(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfcleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfcmember", 50, 60)
	a, b := int(ca.ID), int(cb.ID)
	id := pfCreate(t, w, clock, a, cla, "招募", 1, 200)
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	clb.take()
	cla.take()
	clock.add(6 * time.Second)
	pfCmd(w, a, "close", 0, "", 0, 0, 0, false)
	if !strings.Contains(fmtMsgs(clb.take()), "关闭了招募") {
		t.Errorf("隊長關閉應通知申請人")
	}
	if board := pfBoard(cla); board == nil || len(board.Listings) != 0 {
		t.Errorf("關閉後看板應冇招募")
	}

	// 隊伍差一人滿：邀請最後一個入隊後招募自動結束，剩低申請人收到通知
	id = pfCreate(t, w, clock, a, cla, "差一人", 1, 200)
	var fillers []int
	for i := 0; i < 3; i++ {
		cf, _ := petOwner(t, w, db, "pfcfill"+string(rune('a'+i)), 50, 60)
		fillers = append(fillers, int(cf.ID))
	}
	w.Do(func() {
		for _, f := range fillers {
			w.joinPartyMain(w.players[f], w.players[a])
		}
	})
	cc, clc := petOwner(t, w, db, "pfclast", 50, 60)
	cd, cld := petOwner(t, w, db, "pfcwait", 50, 60)
	c, d := int(cc.ID), int(cd.ID)
	pfCmd(w, c, "apply", id, "", 0, 0, 0, false)
	pfCmd(w, d, "apply", id, "", 0, 0, 0, false)
	clc.take()
	cld.take()
	cla.take()
	clock.add(2 * time.Second)
	pfCmd(w, a, "decide", 0, "", 0, 0, c, true)
	w.Do(func() {
		if pfMembers(w.players[a]) != partyMax {
			t.Errorf("隊伍應滿員")
		}
		if _, own := w.pf.byLeader[a]; own {
			t.Errorf("滿員後招募應自動結束")
		}
	})
	if !strings.Contains(fmtMsgs(cld.take()), "队伍已经满了") {
		t.Errorf("剩低申請人應收到滿員通知")
	}
}

// 入隊收尾：申請人經其他途徑入隊，申請自動取消；掛住招募嘅人做咗隊員，招募自動關閉。
func TestPartyFinderOnJoin(t *testing.T) {
	w, db, clock := pfSetup(t)
	ca, cla := petOwner(t, w, db, "pfjleader", 50, 60)
	cb, clb := petOwner(t, w, db, "pfjmember", 50, 60)
	cc, clc := petOwner(t, w, db, "pfjother", 50, 60)
	a, b, c := int(ca.ID), int(cb.ID), int(cc.ID)
	id := pfCreate(t, w, clock, a, cla, "招募", 1, 200)
	pfCmd(w, b, "apply", id, "", 0, 0, 0, false)
	clb.take()
	cla.take()

	// B 面對面入咗 C 隊：A 嘅申請人名單唔應再有 B
	w.Do(func() { w.joinPartyMain(w.players[b], w.players[c]) })
	if board := pfBoard(cla); board == nil || len(board.Applicants) != 0 {
		t.Errorf("申請人入咗別隊，申請應自動取消：%+v", board)
	}

	// A 自己掛住招募，又入咗 C 隊做隊員：招募自動關閉
	w.Do(func() { w.joinPartyMain(w.players[a], w.players[c]) })
	w.Do(func() {
		if _, own := w.pf.byLeader[a]; own {
			t.Errorf("做咗隊員後自己嘅招募應自動關閉")
		}
	})
	_ = clc
}
