package server

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 保留名：新註冊封鎖 admin/gm/管理員變體；既有 GM admin 登入不受影響。
func TestReservedNamesRegistration(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	// 既有 GM 帳號 admin（直接建，模擬部署前已註冊）
	if _, err := st.CreateAccount(ctx, "admin", "password123", "secret1234"); err != nil {
		t.Fatal(err)
	}
	srv := &Server{Store: st, Log: slog.Default(), GMs: map[string]bool{"admin": true}}

	for _, acc := range []string{"admin01", "xadmin", "gm", "gm01", "gamemaster", "administrator"} {
		s := authSession(t, srv)
		s.handleAuth(ctx, &proto.Register{Account: acc, Password: "password123", Secret: "secret1234"})
		if ok, _ := nextAuthResult(t, s); ok {
			t.Errorf("註冊 %q 應該被保留名封鎖", acc)
		}
		if exists, _ := st.AccountExists(ctx, acc); exists {
			t.Errorf("被封鎖的 %q 不該建出帳號", acc)
		}
	}
	// 普通名字照常註冊
	s := authSession(t, srv)
	s.handleAuth(ctx, &proto.Register{Account: "alice01", Password: "password123", Secret: "secret1234"})
	if ok, msg := nextAuthResult(t, s); !ok {
		t.Errorf("普通名字應該註冊成功，得到 %q", msg)
	}
	// 既有 admin 照常登入
	s = authSession(t, srv)
	s.handleAuth(ctx, &proto.Login{Account: "admin", Password: "password123"})
	if ok, msg := nextAuthResult(t, s); !ok {
		t.Errorf("既有 GM admin 應該能登入，得到 %q", msg)
	}
}
