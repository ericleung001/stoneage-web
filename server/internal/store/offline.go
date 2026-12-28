package store

// 离线挂机（offline grinding）：玩家上线时明确开启（arm），下线时才开始计时（start），
// 下次上线时一次性领取（claim）。一个账号同时最多一笔未领取记录（partial unique index
// 保证），所以同一账号的多个角色不能同时挂机。领取在 transaction 里先把 claimed_at
// 标上再回传记录：重复领取（重连、顶号、多线路同时上线）只有一笔能成功，宁可极端
// 情况下（标完记、存档队列还没写就断电）少给，也不会重复给。已领取的记录保留作审计，
// 30 天后顺手清掉。

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// ErrOfflinePending 表示账号已有一笔开始计时、还没领取的离线挂机（可能在另一个角色上）。
var ErrOfflinePending = errors.New("已有未领取的离线挂机")

// OfflineGrind 是一笔离线挂机记录。StartedAt 为 0 表示已开启但人还在线（还没开始计时）；
// ClaimedAt 非 0 表示已领取（只留作审计）。PetSlot / RideSlot 为开启/下线时出战宠与骑宠
// 的栏位（-1 没有），PetTemp / RideTemp 用来核对领取时栏位里还是同一只宠物。
type OfflineGrind struct {
	ID        int64
	AccountID int64
	CharID    int64
	Floor     int
	X, Y      int
	CharLevel int
	PetSlot   int
	PetTemp   int
	PetLevel  int
	RideSlot  int
	RideTemp  int
	RideLevel int
	ArmedAt   int64 // Unix 秒
	StartedAt int64 // Unix 秒，0 = 还没下线
	ClaimedAt int64 // Unix 秒，0 = 未领取
}

const offlineCols = `id, account_id, char_id, floor, x, y, char_level,
	pet_slot, pet_temp, pet_level, ride_slot, ride_temp, ride_level, armed_at, started_at, claimed_at`

func scanOffline(row interface{ Scan(...any) error }) (OfflineGrind, error) {
	var o OfflineGrind
	err := row.Scan(&o.ID, &o.AccountID, &o.CharID, &o.Floor, &o.X, &o.Y, &o.CharLevel,
		&o.PetSlot, &o.PetTemp, &o.PetLevel, &o.RideSlot, &o.RideTemp, &o.RideLevel,
		&o.ArmedAt, &o.StartedAt, &o.ClaimedAt)
	return o, err
}

// ArmOffline 开启离线挂机。账号若已有一笔开始计时未领取的记录，回 ErrOfflinePending
// （先上线那个角色领取）；只有已开启未计时的旧记录时直接换掉（人还在线，不算挂机中）。
func (s *sqliteStore) ArmOffline(ctx context.Context, o OfflineGrind) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM offline_grind WHERE claimed_at > 0 AND claimed_at < ?`, time.Now().AddDate(0, 0, -30).Unix()); err != nil {
		return err
	}
	var started int64
	err = tx.QueryRowContext(ctx,
		`SELECT started_at FROM offline_grind WHERE account_id = ? AND claimed_at = 0`, o.AccountID).Scan(&started)
	switch {
	case err == nil && started > 0:
		return ErrOfflinePending
	case err == nil:
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM offline_grind WHERE account_id = ? AND claimed_at = 0`, o.AccountID); err != nil {
			return err
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO offline_grind
		(account_id, char_id, floor, x, y, char_level, pet_slot, pet_temp, pet_level,
		 ride_slot, ride_temp, ride_level, armed_at, started_at, claimed_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
		o.AccountID, o.CharID, o.Floor, o.X, o.Y, o.CharLevel, o.PetSlot, o.PetTemp, o.PetLevel,
		o.RideSlot, o.RideTemp, o.RideLevel, o.ArmedAt, 0); err != nil {
		return err
	}
	return tx.Commit()
}

// DisarmOffline 取消已开启但还没开始计时的挂机；已经开始计时的不能取消（上线领取时结算）。
// 回传有没有真的删掉一笔。
func (s *sqliteStore) DisarmOffline(ctx context.Context, accountID, charID int64) (bool, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM offline_grind WHERE account_id = ? AND char_id = ? AND claimed_at = 0 AND started_at = 0`,
		accountID, charID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// StartOffline 下线时开始计时，并把快照更新成下线当刻的位置/等级/宠物。
// 没有已开启的记录（没开挂机就下线）回 false，不建新记录——不开启就不累积。
func (s *sqliteStore) StartOffline(ctx context.Context, o OfflineGrind) (bool, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE offline_grind SET
		floor = ?, x = ?, y = ?, char_level = ?, pet_slot = ?, pet_temp = ?, pet_level = ?,
		ride_slot = ?, ride_temp = ?, ride_level = ?, started_at = ?
		WHERE account_id = ? AND char_id = ? AND claimed_at = 0 AND started_at = 0`,
		o.Floor, o.X, o.Y, o.CharLevel, o.PetSlot, o.PetTemp, o.PetLevel,
		o.RideSlot, o.RideTemp, o.RideLevel, o.StartedAt, o.AccountID, o.CharID)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// ClaimOffline 原子领取：把这笔记录标为已领取并回传。同一笔只有第一次成功，
// 之后（重连/顶号/另一条线路）都回 false。只领自己角色的那笔，别的角色上线不会代领。
func (s *sqliteStore) ClaimOffline(ctx context.Context, accountID, charID, now int64) (OfflineGrind, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return OfflineGrind{}, false, err
	}
	defer tx.Rollback()
	o, err := scanOffline(tx.QueryRowContext(ctx,
		`SELECT `+offlineCols+` FROM offline_grind
		 WHERE account_id = ? AND char_id = ? AND claimed_at = 0 AND started_at > 0`, accountID, charID))
	if errors.Is(err, sql.ErrNoRows) {
		return OfflineGrind{}, false, nil
	}
	if err != nil {
		return OfflineGrind{}, false, err
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE offline_grind SET claimed_at = ? WHERE id = ? AND claimed_at = 0`, now, o.ID)
	if err != nil {
		return OfflineGrind{}, false, err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return OfflineGrind{}, false, err
	}
	if err := tx.Commit(); err != nil {
		return OfflineGrind{}, false, err
	}
	o.ClaimedAt = now
	return o, true, nil
}

// ArmedOffline 查这个角色已开启但还没开始计时的记录（服务器重启/崩溃后上线恢复开启状态用）。
func (s *sqliteStore) ArmedOffline(ctx context.Context, accountID, charID int64) (OfflineGrind, bool, error) {
	o, err := scanOffline(s.db.QueryRowContext(ctx,
		`SELECT `+offlineCols+` FROM offline_grind
		 WHERE account_id = ? AND char_id = ? AND claimed_at = 0 AND started_at = 0`, accountID, charID))
	if errors.Is(err, sql.ErrNoRows) {
		return OfflineGrind{}, false, nil
	}
	return o, err == nil, err
}

// ClearOffline 是 GM 用的：删掉账号未领取的挂机记录（不给奖励），回传删了几笔。
func (s *sqliteStore) ClearOffline(ctx context.Context, accountID int64) (int64, error) {
	res, err := s.db.ExecContext(ctx,
		`DELETE FROM offline_grind WHERE account_id = ? AND claimed_at = 0`, accountID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
