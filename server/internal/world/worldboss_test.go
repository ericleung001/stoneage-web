package world

import (
	"context"
	"strings"
	"testing"
	"time"

	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 排程以香港時間計：UTC 12:15 = 香港 20:15，落在 20:00 + 30 分鐘時段入面。
func TestBossScheduleHongKong(t *testing.T) {
	cfg := DefaultBossConfig()
	cfg.Times = []string{"20:00"}
	cfg.Duration = 30
	key, start, ok := cfg.slotAt(time.Date(2026, 12, 28, 12, 15, 0, 0, time.UTC))
	if !ok || key != "boss-2026-12-28T20:00" || start.Hour() != 20 {
		t.Fatalf("香港 20:15 應該在時段內：key=%q start=%v ok=%v", key, start, ok)
	}
	if _, _, ok := cfg.slotAt(time.Date(2026, 12, 28, 12, 31, 0, 0, time.UTC)); ok {
		t.Fatal("香港 20:31 應該已經過咗時段")
	}
	// 2026-12-28 是星期一：只限星期日就唔開
	cfg.Weekdays = []int{0}
	if _, _, ok := cfg.slotAt(time.Date(2026, 12, 28, 12, 15, 0, 0, time.UTC)); ok {
		t.Fatal("weekdays 只限星期日時，星期一唔應該開")
	}
	cfg.Weekdays = []int{1}
	if _, _, ok := cfg.slotAt(time.Date(2026, 12, 28, 12, 15, 0, 0, time.UTC)); !ok {
		t.Fatal("weekdays 含星期一時應該開")
	}
	// 跨午夜：23:50 開 30 分鐘，00:10 仲在時段內，key 用開始嗰日
	cfg.Weekdays, cfg.Times = nil, []string{"23:50"}
	key, _, ok = cfg.slotAt(time.Date(2026, 12, 28, 16, 10, 0, 0, time.UTC)) // 香港 12-29 00:10
	if !ok || key != "boss-2026-12-28T23:50" {
		t.Fatalf("跨午夜時段唔啱：key=%q ok=%v", key, ok)
	}
	bad := DefaultBossConfig()
	bad.Times = []string{"8pm"}
	if bad.Validate() == nil {
		t.Fatal("times 格式寫錯應該驗證失敗")
	}
	bad = DefaultBossConfig()
	bad.Timezone = "Mars/Olympus"
	if bad.Validate() == nil {
		t.Fatal("timezone 寫錯應該驗證失敗")
	}
}

func bossTestConfig() BossConfig {
	cfg := DefaultBossConfig()
	h := data.Hometowns[0]
	cfg.Floor, cfg.X, cfg.Y = h.Floor, h.X, h.Y
	cfg.HP, cfg.AtkMult, cfg.DefMult = 100000, 0.01, 0.01
	cfg.PartGold, cfg.PartExp = 5000, 100
	cfg.KillGold, cfg.KillExp = 20000, 200
	cfg.MinDamage, cfg.MaxRewardPerIP = 0, 1 // 同 IP 只准一個帳號領獎（測上限）
	return cfg
}

func strongChar(t *testing.T, w *World, db store.Store, name, ip string) (store.Character, *gmClient) {
	t.Helper()
	h := data.Hometowns[0]
	acc, err := db.CreateAccount(context.Background(), name, "pw123456", "")
	if err != nil {
		t.Fatal(err)
	}
	c, err := db.CreateCharacter(context.Background(), store.Character{
		AccountID: acc.ID, Name: name, Sprite: 100000, Level: 60, Floor: h.Floor, X: h.X, Y: h.Y,
		Vital: 1000, Str: 100000, Tgh: 1000, Dex: 1000, Charm: 60, HP: -1})
	if err != nil {
		t.Fatal(err)
	}
	cl := &gmClient{account: name, ip: ip}
	w.Enter(c, cl)
	cl.take()
	return c, cl
}

func bossChatTexts(msgs []proto.Message) string {
	var sb strings.Builder
	for _, m := range msgs {
		if cm, ok := m.(*proto.ChatMsg); ok {
			sb.WriteString(cm.Text + "\n")
		}
	}
	return sb.String()
}

// 全流程：出現公告 → 一隊打（第二隊俾 busy 擋）→ 逃走後血量保留 → 另一隊打死 →
// 派獎（同 IP 上限擋第二個帳號）→ 重複派獎俾台賬擋。
func TestWorldBossFlowRewardsAndIPCap(t *testing.T) {
	w, db, _ := setup(t)
	w.Do(func() { w.Boss = bossTestConfig() })
	p1, c1 := strongChar(t, w, db, "bossp1", "1.2.3.4")
	p2, c2 := strongChar(t, w, db, "bossp2", "1.2.3.4") // 同 IP（多開情境）

	var msg string
	var ok bool
	w.Do(func() { msg, ok = w.startBoss("boss-test-1", w.now().Add(30*time.Minute)) })
	if !ok {
		t.Fatalf("開 Boss 失敗：%s", msg)
	}
	w.Do(func() {}) // drain post：實體 + 公告
	msgs := c1.take()
	if snap, found := find[*proto.WorldBoss](msgs); !found || snap.State != "spawn" || snap.HP != 100000 {
		t.Fatalf("應該收到 spawn 狀態：%+v", msgs)
	}
	if !strings.Contains(bossChatTexts(msgs), "世界Boss") || !strings.Contains(bossChatTexts(msgs), "座標") {
		t.Fatalf("公告應該有位置：%s", bossChatTexts(msgs))
	}
	var bossID int
	w.Do(func() {
		if w.bossEnt == nil {
			t.Fatal("Boss 實體應該在場")
		}
		bossID = w.bossEnt.id
		for _, id := range []int{int(p1.ID), int(p2.ID)} {
			e := w.players[id]
			w.placeOnFloor(e, w.bossEnt.floor, w.bossEnt.x, w.bossEnt.y, e.dir)
		}
	})
	c1.take()
	c2.take()
	w.Do(func() { w.players[int(p2.ID)].char.Str = 200 }) // p2 傷害低過 p1，IP 上限排序時 p1 優先

	// p2 先打一回合再逃走：傷害要保留落全服血量
	w.Talk(int(p2.ID), bossID)
	if _, found := find[*proto.BattleStart](c2.take()); !found {
		t.Fatal("點 Boss 應該開打")
	}
	// 打緊嗰陣 p1 點 Boss 要俾 busy 擋，唔可以同時開第二場
	w.Talk(int(p1.ID), bossID)
	msgs = c1.take()
	if _, found := find[*proto.BattleStart](msgs); found {
		t.Fatal("有人打緊時唔應該開到第二場")
	}
	if !strings.Contains(bossChatTexts(msgs), "挑戰緊") {
		t.Fatalf("應該話俾 p1 知有人打緊：%s", bossChatTexts(msgs))
	}
	w.BattleCommand(int(p2.ID), "attack", 15, -1)
	c2.take()
	w.BattleCommand(int(p2.ID), "escape", -1, -1)
	c2.take()
	w.Do(func() {}) // drain 血量更新公告
	var hpAfter int
	w.boss.mu.Lock()
	hpAfter = w.boss.ev.hp
	w.boss.mu.Unlock()
	if hpAfter >= 100000 || hpAfter <= 0 {
		t.Fatalf("逃走後 Boss 血量應該保留扣減：%d", hpAfter)
	}
	if snap, found := find[*proto.WorldBoss](c1.take()); !found || snap.State != "update" || snap.HP != hpAfter {
		t.Fatalf("應該收到血量更新：%+v", snap)
	}

	// p1 打死 Boss
	w.Talk(int(p1.ID), bossID)
	c1.take()
	var end *proto.BattleEnd
	var killMsgs []proto.Message
	for turn := 0; turn < 30 && end == nil; turn++ {
		w.BattleCommand(int(p1.ID), "attack", 15, -1)
		killMsgs = append(killMsgs, c1.take()...)
		if e, found := find[*proto.BattleEnd](killMsgs); found {
			end = e
		}
	}
	if end == nil || end.Result != "win" {
		t.Fatalf("p1 應該打死 Boss：%+v", end)
	}
	w.Do(func() {}) // drain 消失公告 + 派獎
	msgs1, msgs2 := append(killMsgs, c1.take()...), c2.take()
	if snap, found := find[*proto.WorldBoss](msgs1); !found || snap.State != "kill" {
		t.Fatalf("應該收到 kill 狀態：%+v", msgs1)
	}
	if !strings.Contains(bossChatTexts(msgs1), "參與 + 擊殺獎") {
		t.Fatalf("p1 應該收到擊殺獎訊息：%s", bossChatTexts(msgs1))
	}
	if !strings.Contains(bossChatTexts(msgs2), "已經領過") {
		t.Fatalf("p2 同 IP 超上限，應該俾台賬擋：%s", bossChatTexts(msgs2))
	}
	w.Do(func() {
		if g := w.players[int(p1.ID)].char.Gold; g != 25000 {
			t.Errorf("p1 金幣應該係參與 5000 + 擊殺 20000 = 25000，實際 %d", g)
		}
		if g := w.players[int(p2.ID)].char.Gold; g != 0 {
			t.Errorf("p2 超 IP 上限唔應該有獎，實際金幣 %d", g)
		}
		if w.bossEnt != nil {
			t.Error("打死後 Boss 實體應該消失")
		}
	})

	// 重複結算同一場：台賬擋住，唔會重派
	w.boss.mu.Lock()
	ev := w.boss.ev
	part := *ev.participants[p1.AccountID]
	w.boss.mu.Unlock()
	w.Do(func() { w.grantBossReward(ev, &part) })
	w.Do(func() {
		if g := w.players[int(p1.ID)].char.Gold; g != 25000 {
			t.Errorf("重複派獎唔應該再加金幣，實際 %d", g)
		}
	})
}

// GM 手動開 / 查 / 停 + 審計；逾時自動消失。
func TestWorldBossGMAndTimeout(t *testing.T) {
	w, db, _ := setup(t)
	w.GMs = map[string]bool{"bossgm": true}
	w.Do(func() { w.Boss = bossTestConfig() })
	gm, gcl := strongChar(t, w, db, "bossgm", "9.9.9.9")

	w.GmCommand(int(gm.ID), "/boss status")
	if !strings.Contains(bossChatTexts(gcl.take()), "不在場") {
		t.Fatal("/boss status 應該話不在場")
	}
	w.GmCommand(int(gm.ID), "/boss start")
	w.Do(func() {})
	if !strings.Contains(bossChatTexts(gcl.take()), "已手動開啟") {
		t.Fatal("/boss start 應該開到")
	}
	w.GmCommand(int(gm.ID), "/boss status")
	if txt := bossChatTexts(gcl.take()); !strings.Contains(txt, "血量 100000/100000") {
		t.Fatalf("/boss status 應該有血量：%s", txt)
	}
	// 一般玩家用 /boss 唔執行
	pl, _ := strongChar(t, w, db, "bosspl", "8.8.8.8")
	w.GmCommand(int(pl.ID), "/boss stop")
	w.Do(func() {
		if w.bossEnt == nil {
			t.Fatal("一般玩家唔應該停到 Boss")
		}
	})
	w.GmCommand(int(gm.ID), "/boss stop")
	w.Do(func() {})
	if txt := bossChatTexts(gcl.take()); !strings.Contains(txt, "已停掉") {
		t.Fatalf("/boss stop 應該停到：%s", txt)
	}
	w.Do(func() {
		if w.bossEnt != nil {
			t.Fatal("停掉後實體應該消失")
		}
	})
	// 審計有 /boss 記錄
	audit, err := db.ListAudit(context.Background(), 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, a := range audit {
		if strings.HasPrefix(a.Command, "/boss") && a.GMAccount == "bossgm" {
			found = true
		}
	}
	if !found {
		t.Fatalf("GM /boss 操作應該入審計：%+v", audit)
	}

	// 逾時：開一場，撥快 ends，tick 應該自動消失兼公告
	w.Do(func() {
		if _, ok := w.startBoss("boss-test-timeout", w.now().Add(time.Minute)); !ok {
			t.Fatal("開 Boss 失敗")
		}
	})
	w.Do(func() {})
	gcl.take()
	w.boss.mu.Lock()
	w.boss.ev.ends = w.now().Add(-time.Second)
	w.boss.mu.Unlock()
	w.Do(func() { w.tickWorldBoss() })
	w.Do(func() {})
	if txt := bossChatTexts(gcl.take()); !strings.Contains(txt, "逾時") {
		t.Fatalf("逾時應該公告消失：%s", txt)
	}
	w.Do(func() {
		if w.bossEnt != nil {
			t.Fatal("逾時後實體應該消失")
		}
	})
}
