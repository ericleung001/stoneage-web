package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PvP 擂台參與分（arena.go）：餘額、每場台賬、兌換紀錄都在資料庫，
// 派分與扣分都在 transaction 裡完成，同一場同一角色只派一次（UNIQUE(match_id, char_id)），
// 同一兌換請求（nonce）只扣一次（UNIQUE(char_id, nonce)）。

var ErrArenaInsufficient = errors.New("擂台積分不足")
var ErrArenaDuplicate = errors.New("已處理過")

// ArenaAwardRequest 是一場擂台結算時給一個角色的派分請求。
// Base 是未打折的基本分（勝/負/和/棄權由 world 決定）；OpponentKey 是對手帳號集合的
// 穩定鍵（排序後逗號連接），同日對同一組對手重複交手會打折；DailyCap 是每日上限（0 不限）。
type ArenaAwardRequest struct {
	MatchID     string
	CharID      int64
	AccountID   int64
	Day         string // 香港日期 YYYY-MM-DD
	Base        int
	Result      string // win / lose / draw / forfeit
	OpponentKey string
	DailyCap    int
}

// ArenaAwardResult 是實際派出的分與結算後餘額/今日已得。
type ArenaAwardResult struct {
	Awarded     int
	Balance     int
	DailyEarned int
	Duplicate   bool
}

// ArenaBalance 回傳角色的擂台積分餘額與指定日期已得（沒有紀錄就是 0）。
func (s *sqliteStore) ArenaBalance(ctx context.Context, charID int64, day string) (balance, daily int, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT balance FROM arena_points WHERE char_id=?),0),
		COALESCE((SELECT SUM(points) FROM arena_ledger WHERE char_id=? AND day=?),0)`, charID, charID, day).Scan(&balance, &daily)
	return balance, daily, err
}

// arenaFactor 是同日重複交手的打折：第 1 場全額、第 2 場五折、第 3 場起四分一。
func arenaFactor(prior int) (num, den int) {
	switch {
	case prior <= 0:
		return 1, 1
	case prior == 1:
		return 1, 2
	default:
		return 1, 4
	}
}

// ArenaAward 派一場的分：打折、每日上限、台賬與餘額在同一個 transaction。
// 同一場重送（match_id+char_id 已存在）不重複派，回 Duplicate=true 與現有數字。
func (s *sqliteStore) ArenaAward(ctx context.Context, r ArenaAwardRequest) (ArenaAwardResult, error) {
	if r.MatchID == "" || r.CharID <= 0 || r.Day == "" {
		return ArenaAwardResult{}, fmt.Errorf("arena award: 缺少 match/char/day")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return ArenaAwardResult{}, err
	}
	defer tx.Rollback()
	var existing int
	err = tx.QueryRowContext(ctx, `SELECT points FROM arena_ledger WHERE match_id=? AND char_id=?`, r.MatchID, r.CharID).Scan(&existing)
	if err == nil {
		var bal, daily int
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE((SELECT balance FROM arena_points WHERE char_id=?),0),
			COALESCE((SELECT SUM(points) FROM arena_ledger WHERE char_id=? AND day=?),0)`, r.CharID, r.CharID, r.Day).Scan(&bal, &daily); err != nil {
			return ArenaAwardResult{}, err
		}
		return ArenaAwardResult{Awarded: existing, Balance: bal, DailyEarned: daily, Duplicate: true}, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return ArenaAwardResult{}, err
	}
	var prior, daily int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM arena_ledger WHERE char_id=? AND day=? AND opponent_key=?`,
		r.CharID, r.Day, r.OpponentKey).Scan(&prior); err != nil {
		return ArenaAwardResult{}, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(points),0) FROM arena_ledger WHERE char_id=? AND day=?`,
		r.CharID, r.Day).Scan(&daily); err != nil {
		return ArenaAwardResult{}, err
	}
	num, den := arenaFactor(prior)
	awarded := max(0, r.Base) * num / den
	if r.Base > 0 && awarded == 0 {
		awarded = 1 // 打折後至少 1 分（每日上限仍可截到 0）
	}
	if r.DailyCap > 0 {
		awarded = min(awarded, max(0, r.DailyCap-daily))
	}
	now := time.Now().Unix()
	if _, err := tx.ExecContext(ctx, `INSERT INTO arena_ledger(match_id,char_id,account_id,day,points,result,opponent_key,created_at)
		VALUES(?,?,?,?,?,?,?,?)`, r.MatchID, r.CharID, r.AccountID, r.Day, awarded, r.Result, r.OpponentKey, now); err != nil {
		return ArenaAwardResult{}, err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO arena_points(char_id,balance,updated_at) VALUES(?,?,?)
		ON CONFLICT(char_id) DO UPDATE SET balance=balance+excluded.balance, updated_at=excluded.updated_at`,
		r.CharID, awarded, now); err != nil {
		return ArenaAwardResult{}, err
	}
	var bal int
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM arena_points WHERE char_id=?`, r.CharID).Scan(&bal); err != nil {
		return ArenaAwardResult{}, err
	}
	if err := tx.Commit(); err != nil {
		return ArenaAwardResult{}, err
	}
	return ArenaAwardResult{Awarded: awarded, Balance: bal, DailyEarned: daily + awarded}, nil
}

// ArenaRedeem 扣分兌換：餘額足夠才扣，nonce 防同一個請求重送重複扣。
// 回傳扣分後餘額；積分不足回 ErrArenaInsufficient，重送回 ErrArenaDuplicate。
func (s *sqliteStore) ArenaRedeem(ctx context.Context, charID int64, rewardID string, cost int, nonce string) (int, error) {
	if charID <= 0 || rewardID == "" || cost <= 0 || strings.TrimSpace(nonce) == "" || len(nonce) > 64 {
		return 0, fmt.Errorf("arena redeem: 參數不正確")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var n int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM arena_redemptions WHERE char_id=? AND nonce=?`, charID, nonce).Scan(&n); err != nil {
		return 0, err
	}
	if n > 0 {
		return 0, ErrArenaDuplicate
	}
	res, err := tx.ExecContext(ctx, `UPDATE arena_points SET balance=balance-?, updated_at=? WHERE char_id=? AND balance>=?`,
		cost, time.Now().Unix(), charID, cost)
	if err != nil {
		return 0, err
	}
	if rows, _ := res.RowsAffected(); rows == 0 {
		return 0, ErrArenaInsufficient
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO arena_redemptions(char_id,reward_id,cost,nonce,created_at) VALUES(?,?,?,?,?)`,
		charID, rewardID, cost, nonce, time.Now().Unix()); err != nil {
		return 0, err
	}
	var bal int
	if err := tx.QueryRowContext(ctx, `SELECT balance FROM arena_points WHERE char_id=?`, charID).Scan(&bal); err != nil {
		return 0, err
	}
	return bal, tx.Commit()
}
