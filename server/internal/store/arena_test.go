package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestArenaAwardAndRedeem(t *testing.T) {
	db, err := OpenSQLite(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ctx := context.Background()
	acc, err := db.CreateAccount(ctx, "arena1", "password123", "")
	if err != nil {
		t.Fatal(err)
	}
	ch, err := db.CreateCharacter(ctx, Character{AccountID: acc.ID, Name: "arena1", Sprite: 100000, Level: 10, Floor: 100, X: 10, Y: 10})
	if err != nil {
		t.Fatal(err)
	}
	award := func(match string, base int) ArenaAwardResult {
		r, err := db.ArenaAward(ctx, ArenaAwardRequest{MatchID: match, CharID: ch.ID, AccountID: acc.ID,
			Day: "2026-12-28", Base: base, Result: "win", OpponentKey: "99", DailyCap: 50})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := award("m1", 30); r.Awarded != 30 || r.Balance != 30 {
		t.Errorf("第一場全額：%+v", r)
	}
	if r := award("m1", 30); !r.Duplicate || r.Balance != 30 {
		t.Errorf("同一場重送不應重複派：%+v", r)
	}
	if r := award("m2", 30); r.Awarded != 15 {
		t.Errorf("同日同一對手第二場五折：%+v", r)
	}
	if r := award("m3", 30); r.Awarded != 5 { // 四分一=7，每日上限 50 截到 5
		t.Errorf("第三場打折+每日上限：%+v", r)
	}
	if r := award("m4", 30); r.Awarded != 0 || r.DailyEarned != 50 {
		t.Errorf("到上限後派 0：%+v", r)
	}
	if bal, daily, err := db.ArenaBalance(ctx, ch.ID, "2026-12-28"); err != nil || bal != 50 || daily != 50 {
		t.Errorf("餘額/今日：%d %d %v", bal, daily, err)
	}
	if _, err := db.ArenaRedeem(ctx, ch.ID, "gold", 60, "n1"); !errors.Is(err, ErrArenaInsufficient) {
		t.Errorf("積分不足應拒絕：%v", err)
	}
	if bal, err := db.ArenaRedeem(ctx, ch.ID, "gold", 40, "n2"); err != nil || bal != 10 {
		t.Errorf("兌換扣分：%d %v", bal, err)
	}
	if _, err := db.ArenaRedeem(ctx, ch.ID, "gold", 40, "n2"); !errors.Is(err, ErrArenaDuplicate) {
		t.Errorf("同一 nonce 重送應拒絕：%v", err)
	}
}
