package world

import (
	"io"
	"log/slog"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func bareWorld() *World {
	return &World{log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		players: map[int]*entity{}, wake: make(chan struct{}, 1), Rules: DefaultRules()}
}

func TestDefaultSpeed15(t *testing.T) {
	r := DefaultRules()
	if r.WalkSpeed != 1.5 || r.BattleSpeed != 1.5 {
		t.Fatalf("預設速度應 1.5/1.5：%v/%v", r.WalkSpeed, r.BattleSpeed)
	}
	w := bareWorld()
	if w.clientStepMs() != 173 { // 260/1.5
		t.Fatalf("1.5x 步長應 173ms：%d", w.clientStepMs())
	}
	if w.battleSpeedPct() != 150 {
		t.Fatalf("1.5x 戰鬥應 150%%：%d", w.battleSpeedPct())
	}
}

func TestClampSpeed(t *testing.T) {
	for _, v := range []float64{0.5, 1, 1.5, 3} {
		if _, ok := clampSpeed(v); !ok {
			t.Fatalf("%v 應合法", v)
		}
	}
	for _, v := range []float64{0, 0.49, 3.01, -1, math.NaN(), math.Inf(1)} {
		if _, ok := clampSpeed(v); ok {
			t.Fatalf("%v 應拒絕", v)
		}
	}
}

// 戰鬥速度上限 10（256 加速器，Leung 2026-12-30），移動維持上限 3。
func TestBattleSpeedUpTo10WalkMax3(t *testing.T) {
	for _, v := range []float64{0.5, 3, 5, 10} {
		if _, ok := clampBattleSpeed(v); !ok {
			t.Fatalf("battle %v 應合法", v)
		}
	}
	for _, v := range []float64{0.49, 10.01, math.NaN()} {
		if _, ok := clampBattleSpeed(v); ok {
			t.Fatalf("battle %v 應拒絕", v)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewSpeedManager(nil, log, 1.5, 1.5)
	w := bareWorld()
	m.Register(1, "線", w)
	fc := &fakeClient{}
	w.players[1] = &entity{id: 1, client: fc}
	if _, err := m.Set(1, "battle", 10); err != nil {
		t.Fatalf("battle 10 應接受：%v", err)
	}
	w.drain()
	if w.Rules.BattleSpeed != 10 || w.battleSpeedPct() != 1000 {
		t.Fatalf("battle 應 10x/1000%%：%v/%d", w.Rules.BattleSpeed, w.battleSpeedPct())
	}
	if su, ok := find[*proto.SpeedUpdate](fc.take()); !ok || su.BattleSpeed != 1000 {
		t.Fatalf("應廣播 SpeedUpdate battle1000：%+v", su)
	}
	if _, err := m.Set(1, "battle", 10.01); err == nil {
		t.Fatal("battle >10 應拒絕")
	}
	if _, err := m.Set(1, "walk", 3.01); err == nil {
		t.Fatal("walk >3 應拒絕")
	}
	if _, err := m.Set(1, "both", 5); err == nil {
		t.Fatal("both >3 應拒絕（受移動上限約束）")
	}
	if w.Rules.WalkSpeed != 1.5 || w.Rules.BattleSpeed != 10 {
		t.Fatalf("拒絕後唔應改狀態：walk %v battle %v", w.Rules.WalkSpeed, w.Rules.BattleSpeed)
	}
}

func TestSpeedManagerPerLineIsolationAndBroadcast(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewSpeedManager(nil, log, 1.5, 1.5)
	ws := []*World{bareWorld(), bareWorld(), bareWorld()}
	for i, w := range ws {
		m.Register(i+1, "線", w)
		if w.Rules.WalkSpeed != 1.5 || w.LineID != i+1 {
			t.Fatalf("register 預設唔啱：line %d walk %v", i+1, w.Rules.WalkSpeed)
		}
	}
	// 線2 在線玩家應收到 SpeedUpdate
	fc := &fakeClient{}
	ws[1].players[1] = &entity{id: 1, client: fc}

	if _, err := m.Set(2, "walk", 2); err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		w.drain()
	}
	if ws[1].Rules.WalkSpeed != 2 || ws[1].Rules.BattleSpeed != 1.5 {
		t.Fatalf("線2 應 walk2 battle1.5：%v/%v", ws[1].Rules.WalkSpeed, ws[1].Rules.BattleSpeed)
	}
	if ws[0].Rules.WalkSpeed != 1.5 || ws[2].Rules.WalkSpeed != 1.5 {
		t.Fatal("其他線唔應受影響")
	}
	if su, ok := find[*proto.SpeedUpdate](fc.take()); !ok || su.Step != 130 || su.BattleSpeed != 150 {
		t.Fatalf("應廣播 SpeedUpdate step130 battle150：%+v", su)
	}
	// all both
	if _, err := m.Set(0, "both", 1); err != nil {
		t.Fatal(err)
	}
	for _, w := range ws {
		w.drain()
		if w.Rules.WalkSpeed != 1 || w.Rules.BattleSpeed != 1 {
			t.Fatalf("all both 1 失敗：%v/%v", w.Rules.WalkSpeed, w.Rules.BattleSpeed)
		}
	}
	// 唔合法拒絕、唔改狀態
	if _, err := m.Set(1, "walk", 5); err == nil {
		t.Fatal("5x 應拒絕")
	}
	if _, err := m.Set(9, "walk", 2); err == nil {
		t.Fatal("冇第9線應拒絕")
	}
	if _, err := m.Set(1, "fly", 2); err == nil {
		t.Fatal("kind 唔啱應拒絕")
	}
	if s := m.StatusText(); !strings.Contains(s, "1線") || !strings.Contains(s, "3線") {
		t.Fatalf("status 應列全部線：%s", s)
	}
}

func TestSpeedManagerPersistence(t *testing.T) {
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "sp.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewSpeedManager(db, log, 1.5, 1.5)
	w1, w2 := bareWorld(), bareWorld()
	m.Register(1, "一線", w1)
	m.Register(2, "二線", w2)
	if _, err := m.Set(2, "battle", 2.5); err != nil {
		t.Fatal(err)
	}
	// 模擬重啟：新 manager + 新 world，讀回 kv
	m2 := NewSpeedManager(db, log, 1.5, 1.5)
	nw1, nw2 := bareWorld(), bareWorld()
	m2.Register(1, "一線", nw1)
	m2.Register(2, "二線", nw2)
	if nw2.Rules.BattleSpeed != 2.5 || nw2.Rules.WalkSpeed != 1.5 {
		t.Fatalf("重啟後線2 應 battle2.5 walk1.5：%v/%v", nw2.Rules.BattleSpeed, nw2.Rules.WalkSpeed)
	}
	if nw1.Rules.WalkSpeed != 1.5 || nw1.Rules.BattleSpeed != 1.5 {
		t.Fatal("線1 應保持預設")
	}
}

func TestGmSpeedParsing(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := NewSpeedManager(nil, log, 1.5, 1.5)
	ws := []*World{bareWorld(), bareWorld(), bareWorld()}
	for i, w := range ws {
		m.Register(i+1, "線", w)
	}
	if s := ws[0].gmSpeed([]string{"status"}); !strings.Contains(s, "移動1.5x") {
		t.Fatalf("status：%s", s)
	}
	if s := ws[0].gmSpeed([]string{"3", "battle", "2"}); !strings.Contains(s, "已設定") {
		t.Fatalf("set 線3 battle：%s", s)
	}
	ws[2].drain()
	if ws[2].Rules.BattleSpeed != 2 || ws[0].Rules.BattleSpeed != 1.5 {
		t.Fatal("GM 喺線1 改線3 失敗或誤傷本線")
	}
	if s := ws[1].gmSpeed([]string{"2.5"}); !strings.Contains(s, "已設定") {
		t.Fatalf("本線 both 簡寫：%s", s)
	}
	ws[1].drain()
	if ws[1].Rules.WalkSpeed != 2.5 || ws[1].Rules.BattleSpeed != 2.5 {
		t.Fatal("簡寫應 both")
	}
	if s := ws[0].gmSpeed([]string{"all", "walk", "9"}); strings.Contains(s, "已設定") {
		t.Fatalf("超範圍應拒絕：%s", s)
	}
	if s := ws[0].gmSpeed([]string{"x"}); !strings.Contains(s, "用法") {
		t.Fatalf("亂輸入應回用法：%s", s)
	}
}
