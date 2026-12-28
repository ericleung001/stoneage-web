package world

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func hkLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation("Asia/Hong_Kong")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

// at 是香港时间 2030 年 12 月 day 日 hh:mm（2030-12-30 是星期一）。
// 用远期日期：持久化覆写的到期判断看真实时钟，测试日期要在真实时钟之后。
func at(loc *time.Location, day, hh, mm int) time.Time {
	return time.Date(2030, 12, day, hh, mm, 0, 0, loc)
}

func testMgr(t *testing.T, defs []EventDef, db store.Store) *EventManager {
	t.Helper()
	if err := ValidateEventDefs(defs); err != nil {
		t.Fatal(err)
	}
	return NewEventManager(defs, hkLoc(t), db, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestEventScheduleWindows(t *testing.T) {
	loc := hkLoc(t)
	daily := EventDef{ID: "daily", Name: "每日", StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2}
	weekend := EventDef{ID: "wknd", Name: "周末", Days: []time.Weekday{time.Saturday, time.Sunday},
		StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2}
	overnight := EventDef{ID: "night", Name: "跨夜", Days: []time.Weekday{time.Saturday},
		StartMin: 23 * 60, EndMin: 60, ExpMult: 2} // 星期六 23:00 – 星期日 01:00
	allDay := EventDef{ID: "allday", Name: "全天", StartMin: 0, EndMin: 1440, ExpMult: 2}

	for _, c := range []struct {
		def  EventDef
		when time.Time
		want bool
	}{
		{daily, at(loc, 30, 19, 59), false},
		{daily, at(loc, 30, 20, 0), true}, // 开始时刻算进行中
		{daily, at(loc, 30, 21, 59), true},
		{daily, at(loc, 30, 22, 0), false}, // 结束时刻已结束
		{daily, at(loc, 31, 20, 30), true},
		// 时区换算：UTC 12:30 = 香港 20:30
		{daily, time.Date(2030, 12, 30, 12, 30, 0, 0, time.UTC), true},
		{daily, time.Date(2030, 12, 30, 11, 30, 0, 0, time.UTC), false},
		// 每周：2030-12-30 星期一不开，01-04 星期六、01-05 星期日开
		{weekend, at(loc, 30, 20, 30), false},
		{weekend, time.Date(2031, 1, 4, 20, 30, 0, 0, loc), true},
		{weekend, time.Date(2031, 1, 5, 20, 30, 0, 0, loc), true},
		{weekend, time.Date(2031, 1, 6, 20, 30, 0, 0, loc), false},
		// 跨夜以开始那天（星期六）为准
		{overnight, time.Date(2031, 1, 4, 22, 59, 0, 0, loc), false},
		{overnight, time.Date(2031, 1, 4, 23, 30, 0, 0, loc), true},
		{overnight, time.Date(2031, 1, 5, 0, 30, 0, 0, loc), true}, // 星期日凌晨仍是星期六那场
		{overnight, time.Date(2031, 1, 5, 1, 0, 0, 0, loc), false},
		{overnight, time.Date(2031, 1, 5, 23, 30, 0, 0, loc), false}, // 星期日晚上不开
		{overnight, time.Date(2031, 1, 6, 0, 30, 0, 0, loc), false},
		{allDay, at(loc, 30, 0, 0), true},
		{allDay, at(loc, 30, 23, 59), true},
	} {
		_, _, got := c.def.scheduledAt(c.when, loc)
		if got != c.want {
			t.Errorf("%s 在 %s：active=%v，想要 %v", c.def.ID, c.when.Format("01-02 Mon 15:04"), got, c.want)
		}
	}

	// nextWindow：星期一问周末活动，下一个是星期六 20:00
	start, end := weekend.nextWindow(at(loc, 30, 12, 0), loc)
	if !start.Equal(time.Date(2031, 1, 4, 20, 0, 0, 0, loc)) || !end.Equal(time.Date(2031, 1, 4, 22, 0, 0, 0, loc)) {
		t.Errorf("nextWindow = %s..%s，想要 01-04 20:00..22:00", start, end)
	}
	// 进行中问 nextWindow 回传本时段
	start, _ = daily.nextWindow(at(loc, 30, 21, 0), loc)
	if !start.Equal(at(loc, 30, 20, 0)) {
		t.Errorf("进行中的 nextWindow 开始 = %s，想要当天 20:00", start)
	}
}

func TestEventMultiplierStackAndExpire(t *testing.T) {
	loc := hkLoc(t)
	mgr := testMgr(t, []EventDef{
		{ID: "a", Name: "A", StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2, DropMult: 1.5},
		{ID: "b", Name: "B", StartMin: 21 * 60, EndMin: 23 * 60, ExpMult: 3}, // 只加经验
	}, nil)
	now := at(loc, 30, 19, 0)
	w := &World{Rules: Rules{ExpRate: 3, DropRate: 2}, events: mgr, now: func() time.Time { return now }}

	check := func(hh, mm, wantExp int, wantDrop float64) {
		now = at(loc, 30, hh, mm)
		if got := w.scaleExp(100); got != wantExp {
			t.Errorf("%02d:%02d scaleExp(100) = %d，想要 %d（基础 3 倍 × 活动）", hh, mm, got, wantExp)
		}
		if got := w.effectiveDropRate(); got != wantDrop {
			t.Errorf("%02d:%02d effectiveDropRate = %v，想要 %v（基础 2 倍 × 活动）", hh, mm, got, wantDrop)
		}
	}
	check(19, 0, 300, 2)   // 没活动：只有基础倍率
	check(20, 30, 600, 3)  // A：经验 3×2，掉落 2×1.5
	check(21, 30, 1800, 3) // A+B：经验 3×2×3 相乘，掉落不变
	check(22, 30, 900, 2)  // A 结束、B 还在
	check(23, 0, 300, 2)   // 全部结束，回到基础倍率
	if got := w.scaleExp(0); got != 0 {
		t.Errorf("scaleExp(0) = %d，想要 0", got)
	}
	// 没有活动管理器（旧路径）倍率全是 1
	bare := &World{Rules: Rules{ExpRate: 3, DropRate: 2}, now: func() time.Time { return now }}
	if bare.scaleExp(100) != 300 || bare.effectiveDropRate() != 2 {
		t.Error("没有活动时应只有基础倍率")
	}
}

func TestEventTickTransitions(t *testing.T) {
	loc := hkLoc(t)
	mgr := testMgr(t, []EventDef{
		{ID: "a", Name: "晚间加倍", StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2},
	}, nil)
	// 开机基准：进行中也不广播（上线提示负责告知）
	if trs := mgr.tick(at(loc, 30, 20, 30)); len(trs) != 0 {
		t.Fatalf("第一次 tick 不应广播：%+v", trs)
	}
	if trs := mgr.tick(at(loc, 30, 21, 0)); len(trs) != 0 {
		t.Fatalf("状态没变不应广播：%+v", trs)
	}
	trs := mgr.tick(at(loc, 30, 22, 0))
	if len(trs) != 1 || trs[0].started {
		t.Fatalf("结束应广播一次：%+v", trs)
	}
	if !strings.Contains(trs[0].announceText(), "结束") {
		t.Errorf("结束文案：%s", trs[0].announceText())
	}
	if trs := mgr.tick(at(loc, 30, 22, 5)); len(trs) != 0 {
		t.Fatalf("结束不应重复广播：%+v", trs)
	}
	trs = mgr.tick(at(loc, 31, 20, 0))
	if len(trs) != 1 || !trs[0].started || !strings.Contains(trs[0].announceText(), "经验×2") {
		t.Fatalf("次日开始应广播并带倍率：%+v", trs)
	}
}

func TestEventGMStartStopSemantics(t *testing.T) {
	loc := hkLoc(t)
	mgr := testMgr(t, []EventDef{
		{ID: "a", Name: "晚间加倍", StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2},
	}, nil)
	exp := func(hh, mm int) float64 { e, _ := mgr.multipliers(at(loc, 30, hh, mm)); return e }

	// 未开始时手动开 30 分钟
	msg, tr := mgr.gmStart("a", 30, "admin", at(loc, 30, 19, 0))
	if tr == nil || !tr.started || exp(19, 15) != 2 {
		t.Fatalf("手动开启：msg=%s tr=%+v exp19:15=%v", msg, tr, exp(19, 15))
	}
	// 手动进行中再 stop：解除覆写回到排程（未开始）
	if _, tr := mgr.gmStop("a", "admin", at(loc, 30, 19, 10)); tr == nil || tr.started || exp(19, 15) != 1 {
		t.Fatalf("手动结束：tr=%+v exp=%v", tr, exp(19, 15))
	}
	// 手动开启到期自动关（19:20 开 10 分钟，19:30 起不再生效）
	mgr.gmStart("a", 10, "admin", at(loc, 30, 19, 20))
	if exp(19, 29) != 2 || exp(19, 30) != 1 {
		t.Fatalf("手动开启到期：exp19:29=%v exp19:30=%v", exp(19, 29), exp(19, 30))
	}
	// 没开时 stop：不广播
	if _, tr := mgr.gmStop("a", "admin", at(loc, 30, 19, 20)); tr != nil {
		t.Fatal("未开始 stop 不应广播")
	}
	// 排程进行中 start：不加覆写，照排程 22:00 结束
	if _, tr := mgr.gmStart("a", 600, "admin", at(loc, 30, 21, 0)); tr != nil || exp(22, 30) != 1 {
		t.Fatalf("排程中 start 不应延长：tr=%+v exp22:30=%v", tr, exp(22, 30))
	}
	// 排程进行中 stop：本时段停用，次日照常
	if _, tr := mgr.gmStop("a", "admin", at(loc, 30, 21, 0)); tr == nil || tr.started || exp(21, 30) != 1 {
		t.Fatalf("排程中 stop：tr=%+v exp=%v", tr, exp(21, 30))
	}
	if e, _ := mgr.multipliers(at(loc, 31, 21, 0)); e != 2 {
		t.Fatalf("次日排程应照常，exp=%v", e)
	}
	// 被停用时 start：恢复排程
	mgr.gmStop("a", "admin", at(loc, 30, 21, 0)) // 上面已停用，这次是重复 stop
	if _, tr := mgr.gmStart("a", 60, "admin", at(loc, 30, 21, 30)); tr == nil || !tr.started || exp(21, 45) != 2 || exp(22, 30) != 1 {
		t.Fatalf("恢复排程：tr=%+v exp21:45=%v exp22:30=%v", tr, exp(21, 45), exp(22, 30))
	}
	// 不存在的编号
	if msg, tr := mgr.gmStart("nope", 60, "admin", at(loc, 30, 19, 0)); tr != nil || !strings.Contains(msg, "没有编号") {
		t.Fatalf("未知编号：%s", msg)
	}
}

func TestEventOverridesSurviveRestart(t *testing.T) {
	loc := hkLoc(t)
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "ev.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	defs := []EventDef{{ID: "a", Name: "晚间加倍", StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2}}

	// GM 手动开启后「重启」（新管理器读同一 db）：覆写仍生效
	mgr := testMgr(t, defs, db)
	mgr.gmStart("a", 120, "admin", at(loc, 30, 18, 0))
	mgr2 := testMgr(t, defs, db)
	if e, _ := mgr2.multipliers(at(loc, 30, 19, 0)); e != 2 {
		t.Fatalf("重启后手动开启应仍生效，exp=%v", e)
	}
	// 排程状态重启后按时钟重算（20:30 在时段内；手动覆写 20:00 到期后排程接手）
	if e, _ := mgr2.multipliers(at(loc, 30, 20, 30)); e != 2 {
		t.Fatalf("排程时段内 exp=%v，想要 2", e)
	}
	// GM 停用排程时段后重启：仍停用
	mgr2.gmStop("a", "admin", at(loc, 30, 20, 30))
	mgr3 := testMgr(t, defs, db)
	if e, _ := mgr3.multipliers(at(loc, 30, 21, 0)); e != 1 {
		t.Fatalf("重启后手动停用应仍生效，exp=%v", e)
	}
	// 到期的覆写不读回：手动开 10 分钟，之后新建管理器已过期
	mgr3.gmStart("a", 10, "admin", at(loc, 30, 21, 0)) // 恢复排程（清掉 off 覆写）
	mgr3.gmStart("a", 10, "admin", at(loc, 30, 23, 0)) // 手动开到 23:10
	mgr4 := testMgr(t, defs, db)
	if e, _ := mgr4.multipliers(at(loc, 30, 23, 30)); e != 1 {
		t.Fatalf("到期覆写不应生效，exp=%v", e)
	}
}

func TestValidateEventDefs(t *testing.T) {
	base := EventDef{ID: "ok-1", Name: "好", StartMin: 60, EndMin: 120, ExpMult: 2}
	if err := ValidateEventDefs([]EventDef{base}); err != nil {
		t.Fatal(err)
	}
	for _, d := range []EventDef{
		{ID: "Bad ID", Name: "x", StartMin: 60, EndMin: 120},
		{ID: "", Name: "x", StartMin: 60, EndMin: 120},
		{ID: "a", Name: "", StartMin: 60, EndMin: 120},
		{ID: "a", Name: "x", StartMin: 120, EndMin: 120},
		{ID: "a", Name: "x", StartMin: -1, EndMin: 120},
		{ID: "a", Name: "x", StartMin: 60, EndMin: 1441},
		{ID: "a", Name: "x", StartMin: 60, EndMin: 120, ExpMult: -1},
		{ID: "a", Name: "x", StartMin: 60, EndMin: 120, DropMult: 101},
	} {
		if err := ValidateEventDefs([]EventDef{d}); err == nil {
			t.Errorf("定义 %+v 应报错", d)
		}
	}
	if err := ValidateEventDefs([]EventDef{base, base}); err == nil {
		t.Error("重复 id 应报错")
	}
	if _, err := ParseClock("24:00", false); err == nil {
		t.Error("start 写 24:00 应报错")
	}
	if v, err := ParseClock("24:00", true); err != nil || v != 1440 {
		t.Errorf("end 24:00 = %d, %v", v, err)
	}
	if _, err := ParseClock("8pm", true); err == nil {
		t.Error("8pm 应报错")
	}
	if wd, err := ParseWeekday("SAT"); err != nil || wd != time.Saturday {
		t.Errorf("ParseWeekday(SAT) = %v, %v", wd, err)
	}
	if _, err := ParseWeekday("funday"); err == nil {
		t.Error("funday 应报错")
	}
}

// GM 用 /event start|stop 广播全线路、记审计；一般玩家用不了；
// /event 编号 任务旗标行为不变。
func TestGMEventCommand(t *testing.T) {
	w, db, _ := setup(t)
	loc := hkLoc(t)
	now := at(loc, 30, 19, 0) // 活动 20:00 才排程开始
	w.Do(func() { w.now = func() time.Time { return now } })
	w.ShareEvents(testMgr(t, []EventDef{
		{ID: "night", Name: "晚间加倍", StartMin: 20 * 60, EndMin: 22 * 60, ExpMult: 2, DropMult: 1.5},
	}, db))
	w.GMs = map[string]bool{"boss": true}
	enter := func(name string) (store.Character, *gmClient) {
		c := newChar(t, db, name, 1000, 47, 82)
		cl := &gmClient{account: name}
		w.Enter(c, cl)
		return c, cl
	}
	gm, gcl := enter("boss")
	pl, pcl := enter("player1")
	gcl.take()
	pcl.take()

	// 一般玩家送 /event start 不执行、不广播
	w.GmCommand(int(pl.ID), "/event start night 30")
	w.Do(func() {
		if e, _ := w.eventMults(); e != 1 {
			t.Errorf("一般玩家不应开启活动，exp=%v", e)
		}
	})
	pcl.take()

	// GM 手动开启：玩家收到公告，倍率生效
	w.GmCommand(int(gm.ID), "/event start night 30")
	found := false
	for _, m := range pcl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok && strings.Contains(cm.Text, "【活动】") && strings.Contains(cm.Text, "晚间加倍") {
			found = true
		}
	}
	if !found {
		t.Fatal("玩家应收到活动开始公告")
	}
	w.Do(func() {
		if w.scaleExp(100) != 200 || w.effectiveDropRate() != 1.5 {
			t.Errorf("活动倍率未生效：exp=%d drop=%v", w.scaleExp(100), w.effectiveDropRate())
		}
	})
	// status / list 回给 GM
	w.GmCommand(int(gm.ID), "/event status")
	w.GmCommand(int(gm.ID), "/event list")
	statusOK, listOK := false, false
	for _, m := range gcl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok {
			statusOK = statusOK || strings.Contains(cm.Text, "经验 基础×1 × 活动×2 = ×2")
			listOK = listOK || strings.Contains(cm.Text, "night「晚间加倍」进行中（GM 手动")
		}
	}
	if !statusOK || !listOK {
		t.Errorf("status/list 回应不对：status=%v list=%v", statusOK, listOK)
	}
	// GM 停用：玩家收到结束公告，倍率回到基础
	w.GmCommand(int(gm.ID), "/event stop night")
	found = false
	for _, m := range pcl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok && strings.Contains(cm.Text, "【活动】") && strings.Contains(cm.Text, "结束") {
			found = true
		}
	}
	if !found {
		t.Fatal("玩家应收到活动结束公告")
	}
	w.Do(func() {
		if w.scaleExp(100) != 100 || w.effectiveDropRate() != 1 {
			t.Errorf("停用后倍率应回到基础：exp=%d drop=%v", w.scaleExp(100), w.effectiveDropRate())
		}
	})
	// 审计有记 /event start 与 stop
	rows, err := db.ListAudit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	var audited []string
	for _, r := range rows {
		audited = append(audited, r.Command)
	}
	joined := strings.Join(audited, " | ")
	if !strings.Contains(joined, "/event start night 30") || !strings.Contains(joined, "/event stop night") {
		t.Errorf("审计缺活动指令：%s", joined)
	}
	// 任务旗标旧行为不变
	w.GmCommand(int(gm.ID), "/event 777 done")
	flagOK := false
	for _, m := range gcl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok && strings.Contains(cm.Text, "任务旗标 777") {
			flagOK = true
		}
	}
	if !flagOK {
		t.Error("/event 编号 done 应维持任务旗标行为")
	}
	// 排程开始经 tick 广播（推进时钟到 20:00，先在 19:30 建基准）
	w.Do(func() {
		now = at(loc, 30, 19, 30)
		w.tickEvents() // 基准：未开始
		now = at(loc, 30, 20, 0)
		w.tickEvents() // 转换：开始
	})
	found = false
	for _, m := range pcl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok && strings.Contains(cm.Text, "【活动】") && strings.Contains(cm.Text, "开始") {
			found = true
		}
	}
	if !found {
		t.Fatal("排程开始应经 tick 广播")
	}
}
