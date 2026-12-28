package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"path/filepath"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// authSession 建一个未登录的会话（不连 WebSocket，直接喂 handleAuth，看回的 AuthResult）。
func authSession(t *testing.T, srv *Server) *session {
	t.Helper()
	return &session{srv: srv, out: make(chan []byte, 16), log: slog.Default(), ip: "203.0.113.9"}
}

func nextAuthResult(t *testing.T, s *session) (ok bool, message string) {
	t.Helper()
	for {
		select {
		case b := <-s.out:
			var m struct {
				T       string `json:"t"`
				OK      bool   `json:"ok"`
				Message string `json:"message"`
			}
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatalf("回传不是 JSON：%v", err)
			}
			if m.T == "AuthResult" {
				return m.OK, m.Message
			}
		default:
			t.Fatal("没有收到 AuthResult")
			return false, ""
		}
	}
}

func TestRegistrationSwitch(t *testing.T) {
	ctx := context.Background()
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}

	// 开放时（DisableRegistration 零值）：可以注册
	open := &Server{Store: st, Log: slog.Default()}
	s := authSession(t, open)
	s.handleAuth(ctx, &proto.Register{Account: "alice", Password: "password123", Secret: "secret1234"})
	if ok, msg := nextAuthResult(t, s); !ok {
		t.Fatalf("注册开放时应该成功，得到 %q", msg)
	}

	// 关闭时：新账号一律拒绝（连格式不对的也回同一句，不泄漏账号是否存在）
	closed := &Server{Store: st, Log: slog.Default(), DisableRegistration: true}
	for _, acc := range []string{"bob", "alice", "!!"} {
		s := authSession(t, closed)
		s.handleAuth(ctx, &proto.Register{Account: acc, Password: "password123", Secret: "secret1234"})
		if ok, msg := nextAuthResult(t, s); ok || msg != "目前未开放注册" {
			t.Errorf("注册关闭时 %q 应该被拒，得到 ok=%v %q", acc, ok, msg)
		}
	}
	if exists, err := st.AccountExists(ctx, "bob"); err != nil || exists {
		t.Errorf("注册关闭时不该建出账号：exists=%v err=%v", exists, err)
	}

	// 关闭时已有账号照常登录
	s = authSession(t, closed)
	s.handleAuth(ctx, &proto.Login{Account: "alice", Password: "password123"})
	if ok, msg := nextAuthResult(t, s); !ok {
		t.Errorf("注册关闭时已有账号应该能登录，得到 %q", msg)
	}
}
