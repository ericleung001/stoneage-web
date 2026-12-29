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

func lineWorlds(m *LineManager, n int) []*World {
	ws := make([]*World, n)
	for i := range ws {
		ws[i] = bareWorld()
		ws[i].saves = make(chan func(), 16) // shutdownLine 存檔 enqueue 用（唔執行）
		m.Register(i+1, "線", ws[i])
	}
	m.Finalize()
	return ws
}

func TestLineManagerDefaultAllOnAndInitial(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewLineManager(nil, log, nil)
	lineWorlds(m, 3)
	for id := 1; id <= 3; id++ {
		if !m.Enabled(id) {
			t.Fatalf("預設全部開啟，%d線唔應該關", id)
		}
	}
	// config enabledLines [1]：只開一線
	m2 := NewLineManager(nil, log, []int{1})
	ws := lineWorlds(m2, 3)
	if !ws[0].LineEnabled() || ws[1].LineEnabled() || ws[2].LineEnabled() {
		t.Fatalf("enabledLines [1] 應只開一線：%s", m2.StatusText())
	}
	if s := m2.StatusText(); !strings.Contains(s, "1線") || !strings.Contains(s, "關閉") {
		t.Fatalf("status 應列開關：%s", s)
	}
}

func TestLineManagerLastLineGuardAndToggle(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewLineManager(nil, log, []int{1})
	m.grace = 0
	ws := lineWorlds(m, 3)
	// 最後一條開啟中嘅線唔准關
	if _, err := m.Set(1, false); err == nil {
		t.Fatal("關最後一線應拒絕")
	}
	if !m.Enabled(1) {
		t.Fatal("拒絕後狀態唔應變")
	}
	// 開返二線之後就可以關一線
	if changed, err := m.Set(2, true); err != nil || !changed {
		t.Fatalf("開二線：changed=%v err=%v", changed, err)
	}
	if changed, err := m.Set(2, true); err != nil || changed {
		t.Fatalf("重複開應 changed=false：%v %v", changed, err)
	}
	if _, err := m.Set(1, false); err != nil {
		t.Fatal(err)
	}
	ws[0].drain()
	if m.Enabled(1) || !m.Enabled(2) {
		t.Fatalf("關一線後狀態唔啱：%s", m.StatusText())
	}
	if _, err := m.Set(9, true); err == nil {
		t.Fatal("冇第九線應拒絕")
	}
}

func TestLineManagerPersistenceOverridesInitial(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "line.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewLineManager(db, log, nil)
	m.grace = 0
	lineWorlds(m, 3)
	if _, err := m.Set(2, false); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Set(3, false); err != nil {
		t.Fatal(err)
	}
	// 模擬重啟：config 話全部開，kv 設定（只開一線）應該贏
	m2 := NewLineManager(db, log, nil)
	ws := lineWorlds(m2, 3)
	if !ws[0].LineEnabled() || ws[1].LineEnabled() || ws[2].LineEnabled() {
		t.Fatalf("重啟後應保留只開一線：%s", m2.StatusText())
	}
	// GM 開返二線，重啟後仍然開
	if _, err := m2.Set(2, true); err != nil {
		t.Fatal(err)
	}
	m3 := NewLineManager(db, log, []int{1})
	lineWorlds(m3, 3)
	if !m3.Enabled(2) {
		t.Fatal("kv 開返二線應覆寫 config enabledLines [1]")
	}
}

func TestLineManagerFinalizeForcesOneOpen(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewLineManager(nil, log, []int{99}) // config 寫錯線號（config 驗證會擋，呢度測最後防線）
	lineWorlds(m, 3)
	if !m.Enabled(1) {
		t.Fatalf("全部關閉時應強制開一線：%s", m.StatusText())
	}
}

type kickClient struct {
	fakeClient
	kicked string
}

func (c *kickClient) Kick(reason string) { c.kicked = reason }

func TestLineCloseGraceAnnounceSaveKickAndReopenCancels(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewLineManager(nil, log, nil)
	m.grace = 30 * time.Millisecond
	ws := lineWorlds(m, 3)
	kc := &kickClient{}
	ws[1].players[7] = &entity{id: 7, name: "bob", client: kc}

	if _, err := m.Set(2, false); err != nil {
		t.Fatal(err)
	}
	ws[1].drain() // 公告
	if cm, ok := find[*proto.ChatMsg](kc.take()); !ok || !strings.Contains(cm.Text, "關閉") {
		t.Fatalf("關線應先公告在線玩家：%+v", cm)
	}
	if kc.kicked != "" {
		t.Fatal("寬限期未到唔應該踢")
	}
	// 寬限期內重新開啟：取消踢人
	if _, err := m.Set(2, true); err != nil {
		t.Fatal(err)
	}
	ws[1].drain()
	kc.take() // 清走重新開啟公告
	time.Sleep(60 * time.Millisecond)
	ws[1].drain()
	if kc.kicked != "" {
		t.Fatalf("重新開啟後唔應該踢：%q", kc.kicked)
	}
	// 再關，寬限後踢走
	if _, err := m.Set(2, false); err != nil {
		t.Fatal(err)
	}
	ws[1].drain()
	kc.take() // 清走關閉公告，剩低踢走前通知
	time.Sleep(60 * time.Millisecond)
	ws[1].drain()
	if kc.kicked == "" {
		t.Fatal("寬限後應踢走在線玩家")
	}
	if cm, ok := find[*proto.ChatMsg](kc.take()); !ok || !strings.Contains(cm.Text, "存檔") {
		t.Fatalf("踢走前應通知已存檔：%+v", cm)
	}
}

func TestGmLineParsing(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewLineManager(nil, log, nil)
	m.grace = 0
	ws := lineWorlds(m, 3)
	if s := ws[0].gmLine([]string{"status"}); !strings.Contains(s, "開啟") {
		t.Fatalf("status：%s", s)
	}
	if s := ws[0].gmLine([]string{"2", "off"}); !strings.Contains(s, "已關閉 2線") {
		t.Fatalf("關二線：%s", s)
	}
	ws[1].drain()
	if s := ws[0].gmLine([]string{"3", "關閉"}); !strings.Contains(s, "已關閉 3線") {
		t.Fatalf("關三線（中文）：%s", s)
	}
	ws[2].drain()
	if s := ws[0].gmLine([]string{"1", "off"}); !strings.Contains(s, "最後一條") {
		t.Fatalf("關最後一線應拒絕：%s", s)
	}
	if s := ws[0].gmLine([]string{"2", "on"}); !strings.Contains(s, "已開啟 2線") {
		t.Fatalf("開返二線：%s", s)
	}
	ws[1].drain()
	if s := ws[0].gmLine([]string{"x", "off"}); !strings.Contains(s, "數字") {
		t.Fatalf("亂輸入應回提示：%s", s)
	}
	if s := ws[0].gmLine([]string{"2", "maybe"}); !strings.Contains(s, "用法") {
		t.Fatalf("動作唔啱應回用法：%s", s)
	}
}
