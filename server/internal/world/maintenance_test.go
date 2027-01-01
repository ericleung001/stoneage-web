package world

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func maintWorlds(m *MaintenanceManager, n int) []*World {
	ws := make([]*World, n)
	for i := range ws {
		ws[i] = bareWorld()
		ws[i].saves = make(chan func(), 16)
		m.Register(ws[i])
	}
	return ws
}

func TestMaintenancePersistenceAndText(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "maint.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewMaintenanceManager(db, log)
	m.grace = time.Hour // 唔好真係踢，呢度只測持久化
	maintWorlds(m, 2)
	if _, err := m.SetText("今晚 2 點維護，預計 30 分鐘"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	// 模擬重啟：狀態同公告文字都讀返
	m2 := NewMaintenanceManager(db, log)
	st := m2.State()
	if !st.Enabled || st.Text != "今晚 2 點維護，預計 30 分鐘" {
		t.Fatalf("重啟後應保留維護狀態同公告：%+v", st)
	}
	if _, err := m2.Set(false); err != nil {
		t.Fatal(err)
	}
	m3 := NewMaintenanceManager(db, log)
	if m3.State().Enabled || m3.State().Text != "今晚 2 點維護，預計 30 分鐘" {
		t.Fatalf("重新開放後應關閉但保留公告文字俾下次用：%+v", m3.State())
	}
	// 清空文字回復預設；超長截 200 字；控制字元清走
	if _, err := m3.SetText("  "); err != nil {
		t.Fatal(err)
	}
	if m3.State().Text != DefaultMaintenanceText {
		t.Fatalf("清空應回復預設：%q", m3.State().Text)
	}
	if _, err := m3.SetText(strings.Repeat("維", 250) + "\x00"); err != nil {
		t.Fatal(err)
	}
	if n := len([]rune(m3.State().Text)); n != 200 {
		t.Fatalf("公告應截到 200 字，得到 %d", n)
	}
}

func TestMaintenanceCountdownKickNonGMAndReopenCancels(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewMaintenanceManager(nil, log)
	m.grace = 30 * time.Millisecond
	ws := maintWorlds(m, 1)
	player := &kickClient{}
	gm := &kickClient{}
	ws[0].players[7] = &entity{id: 7, name: "bob", client: player}
	ws[0].players[8] = &entity{id: 8, name: "admin", client: gm, gm: true}

	if _, err := m.SetText("更新維護"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	ws[0].drain()
	msgs := player.take()
	if ms, ok := find[*proto.MaintenanceState](msgs); !ok || !ms.Enabled || ms.Text != "更新維護" {
		t.Fatalf("開維護應送長橫額狀態：%+v", ms)
	}
	if cm, ok := find[*proto.ChatMsg](msgs); !ok || !strings.Contains(cm.Text, "更新維護") {
		t.Fatalf("開維護應公告倒數：%+v", cm)
	}
	if player.kicked != "" {
		t.Fatal("倒數未到唔應該踢")
	}
	// 倒數期間重新開放：取消踢人，橫額消失
	if _, err := m.Set(false); err != nil {
		t.Fatal(err)
	}
	ws[0].drain()
	if ms, ok := find[*proto.MaintenanceState](player.take()); !ok || ms.Enabled {
		t.Fatalf("重新開放應送 enabled=false 令橫額消失：%+v", ms)
	}
	time.Sleep(60 * time.Millisecond)
	ws[0].drain()
	if player.kicked != "" {
		t.Fatalf("重新開放後唔應該踢：%q", player.kicked)
	}
	// 再開維護，倒數後只踢非 GM，GM 留低
	if _, err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	ws[0].drain()
	player.take()
	gm.take()
	time.Sleep(60 * time.Millisecond)
	ws[0].drain()
	if !strings.Contains(player.kicked, "更新維護") {
		t.Fatalf("倒數後應踢非 GM 並帶維護文字：%q", player.kicked)
	}
	if gm.kicked != "" {
		t.Fatalf("GM 唔應該俾維護踢走：%q", gm.kicked)
	}
	// 開住維護改字：即時廣播新橫額
	if _, err := m.SetText("維護延長一小時"); err != nil {
		t.Fatal(err)
	}
	ws[0].drain()
	if ms, ok := find[*proto.MaintenanceState](gm.take()); !ok || !ms.Enabled || ms.Text != "維護延長一小時" {
		t.Fatalf("改字應即時更新遊戲內橫額：%+v", ms)
	}
}

func TestGmMaintenanceParsingAndMenu(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewMaintenanceManager(nil, log)
	m.grace = time.Hour
	ws := maintWorlds(m, 1)
	w := ws[0]
	if s := w.gmMaintenance([]string{"status"}, "/maintenance status"); !strings.Contains(s, "關閉") {
		t.Fatalf("status：%s", s)
	}
	if s := w.gmMaintenance([]string{"text", "今晚", "2", "點", "維護"}, "/maintenance text 今晚 2 點 維護"); !strings.Contains(s, "今晚 2 點 維護") {
		t.Fatalf("text 應保留空格：%s", s)
	}
	if s := w.gmMaintenance([]string{"on"}, "/maintenance on"); !strings.Contains(s, "已開啟維護") {
		t.Fatalf("on：%s", s)
	}
	w.drain()
	if s := w.gmMaintenance([]string{"text", "改", "咗", "字"}, "/maintenance text 改 咗 字"); !strings.Contains(s, "即時顯示") {
		t.Fatalf("開住維護改字：%s", s)
	}
	w.drain()
	if s := w.gmMaintenance([]string{"off"}, "/maintenance off"); !strings.Contains(s, "重新開放") {
		t.Fatalf("off：%s", s)
	}
	w.drain()
	if s := w.gmMaintenance([]string{"maybe"}, "/maintenance maybe"); !strings.Contains(s, "用法") {
		t.Fatalf("亂輸入應回用法：%s", s)
	}
	// GM menu 有齊狀態／開關／改公告三項
	names := map[string]bool{}
	for _, it := range gmMenu {
		if it.Cmd == "/maintenance" {
			names[it.Name] = true
		}
	}
	for _, want := range []string{"維護狀態", "開關維護", "維護公告文字"} {
		if !names[want] {
			t.Fatalf("GM menu 缺 %q（有 %v）", want, names)
		}
	}
}

func TestMaintenanceEnterBlocksNonGMAllowsGM(t *testing.T) {
	w, db, _ := setup(t)
	w.GMs = map[string]bool{"admin": true}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewMaintenanceManager(nil, log)
	m.grace = time.Hour
	m.Register(w)
	if _, err := m.SetText("入唔到住"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Set(true); err != nil {
		t.Fatal(err)
	}
	pl := newChar(t, db, "maintpl", 1000, 47, 82)
	pcl := &gmClient{account: "maintpl"}
	w.Enter(pl, pcl)
	w.Do(func() {
		if w.players[int(pl.ID)] != nil {
			t.Error("維護中非 GM 唔應該入到世界")
		}
	})
	if ms, ok := find[*proto.MaintenanceState](pcl.take()); !ok || !ms.Enabled || ms.Text != "入唔到住" {
		t.Fatalf("被擋應收到維護狀態：%+v", ms)
	}
	gmc := newChar(t, db, "admin", 1000, 47, 82)
	gcl := &gmClient{account: "admin"}
	w.Enter(gmc, gcl)
	w.Do(func() {
		if w.players[int(gmc.ID)] == nil {
			t.Error("維護中 GM 應入到測試")
		}
	})
	msgs := gcl.take()
	if _, ok := find[*proto.GmMenu](msgs); !ok {
		t.Error("GM 入到應收到 GM menu")
	}
	if ms, ok := find[*proto.MaintenanceState](msgs); !ok || !ms.Enabled {
		t.Fatalf("GM 入到應見到維護長橫額：%+v", ms)
	}
}
