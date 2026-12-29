package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/store"
	"sa/server/internal/world"
)

func nextMsg(t *testing.T, s *session) (typ, code, message string) {
	t.Helper()
	select {
	case b := <-s.out:
		var m struct {
			T       string `json:"t"`
			Code    string `json:"code"`
			Message string `json:"message"`
		}
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("回传不是 JSON：%v", err)
		}
		return m.T, m.Code, m.Message
	default:
		t.Fatal("没有收到讯息")
		return "", "", ""
	}
}

// 關閉嘅線：SelectLine 被拒（line_closed），選好之後先關亦唔准入角色。
func TestSelectClosedLineRejected(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	mgr := world.NewLineManager(nil, log, []int{1}) // 只開一線
	var lines []*Line
	for i, name := range []string{"一线", "二线", "三线"} {
		w := &world.World{}
		mgr.Register(i+1, name, w)
		lines = append(lines, &Line{ID: i + 1, Group: "石器时代", Name: name, World: w})
	}
	mgr.Finalize()
	srv := &Server{Lines: lines, Log: log}
	s := &session{srv: srv, out: make(chan []byte, 16), log: log, ip: "203.0.113.9",
		account: store.Account{ID: 1, Name: "alice"}}
	ctx := context.Background()

	// 關閉嘅二線：拒絕，唔好 set s.line
	s.handleLobby(ctx, &proto.SelectLine{ID: 2})
	if typ, code, _ := nextMsg(t, s); typ != "Error" || code != "line_closed" {
		t.Fatalf("選關閉線應回 line_closed，得到 %s/%s", typ, code)
	}
	if s.line != nil {
		t.Fatal("選關閉線唔應該 set s.line")
	}

	// 開啟嘅一線：照常選到
	s.handleLobby(ctx, &proto.SelectLine{ID: 1})
	if typ, _, _ := nextMsg(t, s); typ != "LineSelected" {
		t.Fatalf("選開啟線應回 LineSelected，得到 %s", typ)
	}

	// 選好之後 Admin 開二線、關一線：入角色要被拒並清走 s.line
	if _, err := mgr.Set(2, true); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Set(1, false); err != nil {
		t.Fatal(err)
	}
	s.handleLobby(ctx, &proto.CharEnter{ID: 1})
	if typ, code, _ := nextMsg(t, s); typ != "Error" || code != "line_closed" {
		t.Fatalf("線關閉後入角色應回 line_closed，得到 %s/%s", typ, code)
	}
	if s.line != nil {
		t.Fatal("線關閉後應清走 s.line，俾玩家重新選線")
	}
}
