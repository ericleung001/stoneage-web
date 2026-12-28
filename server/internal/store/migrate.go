package store

// 版本化 migration（H4 修正）：schema_migrations 记已套用的版本，逐版在 transaction 里套用；
// 有待套用的版本而且是既有数据库时，先 VACUUM INTO 一份升级前快照（放在库档旁边，
// 档名 <db>.pre-v<最新版>-<时间>.bak），升级出事可以整档换回去。
// 更旧的无版本增量加列（store.go 的 migrations）照旧先跑，全部是幂等的。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"sync"
	"time"
)

type versionedMigration struct {
	version int
	name    string
	apply   func(ctx context.Context, tx *sql.Tx) error
}

var versionedMigrations = []versionedMigration{
	{1, "封号/禁言/GM审计表", func(ctx context.Context, tx *sql.Tx) error {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS account_bans (
				account_id INTEGER PRIMARY KEY REFERENCES accounts(id),
				until INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '',
				by_gm TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS ip_bans (
				ip TEXT PRIMARY KEY, until INTEGER NOT NULL DEFAULT 0,
				reason TEXT NOT NULL DEFAULT '', by_gm TEXT NOT NULL DEFAULT '',
				created_at INTEGER NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS account_mutes (
				account_id INTEGER PRIMARY KEY REFERENCES accounts(id),
				until INTEGER NOT NULL DEFAULT 0, reason TEXT NOT NULL DEFAULT '',
				by_gm TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS gm_audit (
				id INTEGER PRIMARY KEY, at INTEGER NOT NULL,
				gm_account TEXT NOT NULL, gm_char TEXT NOT NULL,
				command TEXT NOT NULL, target TEXT NOT NULL DEFAULT '',
				result TEXT NOT NULL DEFAULT '')`,
			`CREATE INDEX IF NOT EXISTS gm_audit_at ON gm_audit(at)`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}},
	{2, "旧MD5凭据包Argon2id", wrapLegacyCredentials},
	{3, "离线挂机表", func(ctx context.Context, tx *sql.Tx) error {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS offline_grind (
				id INTEGER PRIMARY KEY,
				account_id INTEGER NOT NULL REFERENCES accounts(id),
				char_id INTEGER NOT NULL REFERENCES characters(id),
				floor INTEGER NOT NULL, x INTEGER NOT NULL, y INTEGER NOT NULL,
				char_level INTEGER NOT NULL,
				pet_slot INTEGER NOT NULL DEFAULT -1, pet_temp INTEGER NOT NULL DEFAULT 0,
				pet_level INTEGER NOT NULL DEFAULT 0,
				ride_slot INTEGER NOT NULL DEFAULT -1, ride_temp INTEGER NOT NULL DEFAULT 0,
				ride_level INTEGER NOT NULL DEFAULT 0,
				armed_at INTEGER NOT NULL, started_at INTEGER NOT NULL DEFAULT 0,
				claimed_at INTEGER NOT NULL DEFAULT 0)`,
			// 一个账号同时最多一笔未领取：同账号多角色不能同时挂机（已领取的留作审计，不占位）
			`CREATE UNIQUE INDEX IF NOT EXISTS offline_grind_account_open
				ON offline_grind(account_id) WHERE claimed_at = 0`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}},
	{4, "世界Boss獎勵台賬", func(ctx context.Context, tx *sql.Tx) error {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS world_boss_rewards (
				event_key TEXT NOT NULL, account_id INTEGER NOT NULL REFERENCES accounts(id),
				char_id INTEGER NOT NULL DEFAULT 0, ip TEXT NOT NULL DEFAULT '',
				gold INTEGER NOT NULL DEFAULT 0, exp INTEGER NOT NULL DEFAULT 0,
				item_id INTEGER NOT NULL DEFAULT 0, kill_bonus INTEGER NOT NULL DEFAULT 0,
				claimed_at INTEGER NOT NULL,
				PRIMARY KEY(event_key, account_id))`,
			`CREATE INDEX IF NOT EXISTS world_boss_rewards_ip ON world_boss_rewards(event_key, ip)`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}},
	{5, "PvP擂台積分台賬", func(ctx context.Context, tx *sql.Tx) error {
		for _, stmt := range []string{
			`CREATE TABLE IF NOT EXISTS arena_points (
				char_id INTEGER PRIMARY KEY REFERENCES characters(id),
				balance INTEGER NOT NULL DEFAULT 0, updated_at INTEGER NOT NULL)`,
			`CREATE TABLE IF NOT EXISTS arena_ledger (
				id INTEGER PRIMARY KEY, match_id TEXT NOT NULL, char_id INTEGER NOT NULL REFERENCES characters(id),
				account_id INTEGER NOT NULL DEFAULT 0, day TEXT NOT NULL, points INTEGER NOT NULL,
				result TEXT NOT NULL DEFAULT '', opponent_key TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL,
				UNIQUE(match_id, char_id))`,
			`CREATE INDEX IF NOT EXISTS arena_ledger_char_day ON arena_ledger(char_id, day)`,
			`CREATE TABLE IF NOT EXISTS arena_redemptions (
				id INTEGER PRIMARY KEY, char_id INTEGER NOT NULL REFERENCES characters(id),
				reward_id TEXT NOT NULL, cost INTEGER NOT NULL, nonce TEXT NOT NULL, created_at INTEGER NOT NULL,
				UNIQUE(char_id, nonce))`,
		} {
			if _, err := tx.ExecContext(ctx, stmt); err != nil {
				return err
			}
		}
		return nil
	}},
}

// wrapLegacyCredentials 把旧版原值存的 MD5 密码/安全码再包一层 Argon2id（credential.go），
// 数据库洩露也不能直接拿来登录；玩家成功登录后自动换成明文直哈希。
func wrapLegacyCredentials(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT id, pass_hash, secret FROM accounts`)
	if err != nil {
		return err
	}
	type row struct {
		id           int64
		pass, secret []byte
	}
	var todo []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.pass, &r.secret); err != nil {
			rows.Close()
			return err
		}
		if isLegacyMD5(r.pass) || isLegacyMD5(r.secret) {
			todo = append(todo, r)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	// Argon2id 一条几十毫秒，账号多时平行算（上限 4 条，内存约 4×19MiB）
	type wrapped struct {
		id           int64
		pass, secret []byte
	}
	out := make([]wrapped, len(todo))
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	for i, r := range todo {
		wg.Add(1)
		go func(i int, r row) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			w := wrapped{id: r.id, pass: r.pass, secret: r.secret}
			var err error
			if isLegacyMD5(r.pass) {
				if w.pass, err = wrapLegacyMD5(string(r.pass)); err != nil {
					errMu.Lock()
					firstErr = err
					errMu.Unlock()
					return
				}
			}
			if isLegacyMD5(r.secret) {
				if w.secret, err = wrapLegacyMD5(string(r.secret)); err != nil {
					errMu.Lock()
					firstErr = err
					errMu.Unlock()
					return
				}
			}
			out[i] = w
		}(i, r)
	}
	wg.Wait()
	if firstErr != nil {
		return firstErr
	}
	for _, w := range out {
		if _, err := tx.ExecContext(ctx, `UPDATE accounts SET pass_hash = ?, pass_salt = X'', secret = ? WHERE id = ?`,
			w.pass, w.secret, w.id); err != nil {
			return err
		}
	}
	return nil
}

func latestSchemaVersion() int {
	return versionedMigrations[len(versionedMigrations)-1].version
}

// runVersionedMigrations 套用还没套用的版本。existed 表示库档在打开前已存在（要先快照）。
func (s *sqliteStore) runVersionedMigrations(ctx context.Context, dbPath string, existed bool) error {
	if _, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version INTEGER PRIMARY KEY, name TEXT NOT NULL, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	var current int
	if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&current); err != nil {
		return err
	}
	latest := latestSchemaVersion()
	if current > latest {
		return fmt.Errorf("数据库版本 v%d 比程序认识的 v%d 新，请用较新的程序打开", current, latest)
	}
	if current == latest {
		return nil
	}
	if existed {
		snap := fmt.Sprintf("%s.pre-v%d-%s.bak", dbPath, latest, time.Now().Format("20060102-150405"))
		if err := s.vacuumInto(ctx, snap); err != nil {
			return fmt.Errorf("升级前快照失败，中止升级：%w", err)
		}
	}
	for _, m := range versionedMigrations {
		if m.version <= current {
			continue
		}
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if err := m.apply(ctx, tx); err != nil {
			tx.Rollback()
			return fmt.Errorf("migration v%d（%s）：%w", m.version, m.name, err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO schema_migrations(version, name, applied_at) VALUES(?,?,?)`,
			m.version, m.name, time.Now().Unix()); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return fmt.Errorf("migration v%d 提交：%w", m.version, err)
		}
	}
	return nil
}

// dbFileExisted 判断打开前库档是否已存在且非空（决定要不要升级前快照）。
func dbFileExisted(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Size() > 0
}
