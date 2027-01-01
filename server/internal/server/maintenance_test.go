package server

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

// 維護中：非 GM 入角色被擋（maintenance），GM 放行到下一步（角色唔存在先回 not_found，證明冇俾維護擋）。
func TestMaintenanceBlocksCharEnterNonGM(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := world.NewMaintenanceManager(nil, log)
	if _, err := mgr.SetText("今晚維護"); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Set(true); err != nil {
		t.Fatal(err)
	}
	w := &world.World{}
	mgr.Register(w)
	srv := &Server{Lines: []*Line{{ID: 1, Group: "石器时代", Name: "一线", World: w}},
		Log: log, GMs: map[string]bool{"admin": true}, Maintenance: mgr}
	ctx := context.Background()

	pl := &session{srv: srv, out: make(chan []byte, 16), log: log, ip: "203.0.113.9",
		account: store.Account{ID: 1, Name: "alice"}, line: srv.Lines[0]}
	pl.handleLobby(ctx, &proto.CharEnter{ID: 1})
	if typ, code, msg := nextMsg(t, pl); typ != "Error" || code != "maintenance" || !strings.Contains(msg, "今晚維護") {
		t.Fatalf("非 GM 入角色應俾維護擋：%s/%s %q", typ, code, msg)
	}
	pl.handleLobby(ctx, &proto.CharCreate{Name: "新人"})
	if typ, code, _ := nextMsg(t, pl); typ != "Error" || code != "maintenance" {
		t.Fatalf("非 GM 創角應俾維護擋：%s/%s", typ, code)
	}

	// GM 唔俾維護擋：會行到查角色嗰步（冇 Store 會 panic，所以只驗 maintenanceBlock 本身）
	if _, blocked := srv.maintenanceBlock("admin"); blocked {
		t.Fatal("GM/admin 唔應該俾維護擋")
	}
	if _, blocked := srv.maintenanceBlock("ADMIN"); blocked {
		t.Fatal("GM 帳號名唔分大小寫")
	}
	if msg, blocked := srv.maintenanceBlock("alice"); !blocked || !strings.Contains(msg, "今晚維護") {
		t.Fatalf("非 GM 應被擋並帶公告文字：%q %v", msg, blocked)
	}
	// 重新開放即刻唔再擋（唔使重啟）
	if _, err := mgr.Set(false); err != nil {
		t.Fatal(err)
	}
	if _, blocked := srv.maintenanceBlock("alice"); blocked {
		t.Fatal("重新開放後唔應該再擋")
	}
}
