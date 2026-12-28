package store

// 封号 / 禁言 / GM 审计（H3 修正）：全部持久化在数据库，重登、重启都不消失。
// until 用 Unix 秒，0 表示永久；过期记录在查询时当作不存在（不主动删，留作历史，
// 同一账号再被封时覆盖）。

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// BanInfo 是一次封禁的状态（CheckBan 回传）。
type BanInfo struct {
	Banned bool
	Until  time.Time // 零值 = 永久
	Reason string
	ByIP   bool // 是 IP 封禁而不是账号封禁
}

// AuditEntry 是 GM 操作审计的一行。
type AuditEntry struct {
	ID        int64
	At        time.Time
	GMAccount string
	GMChar    string
	Command   string // 已遮掉密码类参数
	Target    string
	Result    string
}

func untilUnix(until time.Time) int64 {
	if until.IsZero() {
		return 0
	}
	return until.Unix()
}

func (s *sqliteStore) accountID(ctx context.Context, name string) (int64, error) {
	var id int64
	err := s.db.QueryRowContext(ctx, `SELECT id FROM accounts WHERE name = ?`, name).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, ErrNotFound
	}
	return id, err
}

// BanAccount 封账号（until 零值 = 永久）。账号不存在回 ErrNotFound。
func (s *sqliteStore) BanAccount(ctx context.Context, name string, until time.Time, reason, by string) error {
	id, err := s.accountID(ctx, name)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO account_bans(account_id, until, reason, by_gm, created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(account_id) DO UPDATE SET until=excluded.until, reason=excluded.reason, by_gm=excluded.by_gm, created_at=excluded.created_at`,
		id, untilUnix(until), reason, by, time.Now().Unix())
	if err != nil {
		return err
	}
	return s.revokeAccountTokens(ctx, id) // 被封后记住的登录也作废
}

func (s *sqliteStore) UnbanAccount(ctx context.Context, name string) error {
	id, err := s.accountID(ctx, name)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM account_bans WHERE account_id = ?`, id)
	return err
}

func (s *sqliteStore) BanIP(ctx context.Context, ip string, until time.Time, reason, by string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO ip_bans(ip, until, reason, by_gm, created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(ip) DO UPDATE SET until=excluded.until, reason=excluded.reason, by_gm=excluded.by_gm, created_at=excluded.created_at`,
		strings.TrimSpace(ip), untilUnix(until), reason, by, time.Now().Unix())
	return err
}

func (s *sqliteStore) UnbanIP(ctx context.Context, ip string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM ip_bans WHERE ip = ?`, strings.TrimSpace(ip))
	return err
}

// CheckBan 查账号或来源 IP 是否被封（任一命中即封）。name 可以是空（只查 IP，注册前用）。
func (s *sqliteStore) CheckBan(ctx context.Context, name, ip string) (BanInfo, error) {
	now := time.Now().Unix()
	if ip != "" {
		var until int64
		var reason string
		err := s.db.QueryRowContext(ctx, `SELECT until, reason FROM ip_bans WHERE ip = ?`, ip).Scan(&until, &reason)
		if err == nil && (until == 0 || until > now) {
			return BanInfo{Banned: true, Until: unixOrZero(until), Reason: reason, ByIP: true}, nil
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return BanInfo{}, err
		}
	}
	if name != "" {
		var until int64
		var reason string
		err := s.db.QueryRowContext(ctx, `SELECT b.until, b.reason FROM account_bans b
			JOIN accounts a ON a.id = b.account_id WHERE a.name = ?`, name).Scan(&until, &reason)
		if err == nil && (until == 0 || until > now) {
			return BanInfo{Banned: true, Until: unixOrZero(until), Reason: reason}, nil
		} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return BanInfo{}, err
		}
	}
	return BanInfo{}, nil
}

func unixOrZero(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// MuteAccount 持久禁言（until 零值 = 永久）。账号不存在回 ErrNotFound。
func (s *sqliteStore) MuteAccount(ctx context.Context, name string, until time.Time, reason, by string) error {
	id, err := s.accountID(ctx, name)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO account_mutes(account_id, until, reason, by_gm, created_at) VALUES(?,?,?,?,?)
		ON CONFLICT(account_id) DO UPDATE SET until=excluded.until, reason=excluded.reason, by_gm=excluded.by_gm, created_at=excluded.created_at`,
		id, untilUnix(until), reason, by, time.Now().Unix())
	return err
}

func (s *sqliteStore) UnmuteAccount(ctx context.Context, name string) error {
	id, err := s.accountID(ctx, name)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM account_mutes WHERE account_id = ?`, id)
	return err
}

// MuteUntil 回传账号禁言到什么时候（零值 = 没禁言；永久禁言回传很远的将来）。
func (s *sqliteStore) MuteUntil(ctx context.Context, name string) (time.Time, error) {
	var until int64
	err := s.db.QueryRowContext(ctx, `SELECT m.until FROM account_mutes m
		JOIN accounts a ON a.id = m.account_id WHERE a.name = ?`, name).Scan(&until)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	if until == 0 {
		return time.Now().AddDate(100, 0, 0), nil // 永久
	}
	if t := time.Unix(until, 0); t.After(time.Now()) {
		return t, nil
	}
	return time.Time{}, nil
}

// AddAudit 记一行 GM 操作审计。
func (s *sqliteStore) AddAudit(ctx context.Context, e AuditEntry) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO gm_audit(at, gm_account, gm_char, command, target, result) VALUES(?,?,?,?,?,?)`,
		time.Now().Unix(), e.GMAccount, e.GMChar, e.Command, e.Target, e.Result)
	return err
}

// ListAudit 回传最近 limit 行审计（新的在前）。
func (s *sqliteStore) ListAudit(ctx context.Context, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, at, gm_account, gm_char, command, target, result
		FROM gm_audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var at int64
		if err := rows.Scan(&e.ID, &at, &e.GMAccount, &e.GMChar, &e.Command, &e.Target, &e.Result); err != nil {
			return nil, err
		}
		e.At = time.Unix(at, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}
