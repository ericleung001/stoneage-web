package store

// 每日登入獎勵與禮包碼（額外新功能）：
//   - 每日獎勵以 (account_id, claim_date) 為主鍵，同一帳號同一日（香港日期）只能領一次，
//     多線 / 多角色同時領也只有一筆寫得入，防重複靠資料庫不靠記憶體。
//   - 禮包碼兌換驗證用 SHA-256 雜湊（code_hash）；新碼另存明文 code_plain 供 GM 頁面
//     顯示/複製（管理員要求）——取捨：資料庫洩露會洩露未兌換新碼，所以明文只經
//     GM 專用協議回傳、查看/複製入審計，備份檔要當機密保管。舊碼 code_plain 空，無法還原。
//     兌換以 (code_id, account_id) 主鍵保證每帳號一次，
//     uses / max_uses 在同一個 transaction 內檢查與遞增。
//   - 表用 CREATE TABLE IF NOT EXISTS 懶建（加表是純新增，不改既有表，舊庫直接可用），
//     不佔 versioned migration 版本號，免得與其他分支的 migration 撞號。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"
)

var (
	ErrRewardClaimed = errors.New("今日已領取")
	ErrGiftInvalid   = errors.New("禮包碼不存在")
	ErrGiftExpired   = errors.New("禮包碼已過期")
	ErrGiftUsed      = errors.New("禮包碼已兌換或次數已滿")
	ErrGiftDisabled  = errors.New("禮包碼已停用")
)

// RewardItem 是一份獎勵裡的一種道具（編號 + 個數）。
type RewardItem struct {
	ID    int `json:"id"`
	Count int `json:"count"`
}

// RewardGrant 是一份獎勵的內容：石幣 + 道具。領取 / 兌換時把當下的內容以 JSON 存進記錄，
// 之後改 config 不影響已領的歷史。
type RewardGrant struct {
	Gold  int          `json:"gold,omitempty"`
	Items []RewardItem `json:"items,omitempty"`
}

// GiftCode 是一個禮包碼的狀態（不含明文，只有雜湊查得到）。
type GiftCode struct {
	ID        int64
	Code      string // 明文（新碼才有；舊碼空，GM 頁面顯示無法還原）
	Batch     string
	Grant     RewardGrant
	MaxUses   int // 0 = 不限次數（但每帳號仍只可兌換一次）
	Uses      int
	ExpiresAt time.Time // 零值 = 不過期
	Disabled  bool
	CreatedBy string
	CreatedAt time.Time
}

// GiftBatch 是 /gift list 的一批摘要。
type GiftBatch struct {
	Batch     string
	Codes     int
	Uses      int
	Disabled  int
	Grant     RewardGrant
	MaxUses   int
	ExpiresAt time.Time
	CreatedBy string
	CreatedAt time.Time
}

const rewardSchema = `
CREATE TABLE IF NOT EXISTS daily_reward_claims (
	account_id INTEGER NOT NULL REFERENCES accounts(id),
	claim_date TEXT NOT NULL,
	streak INTEGER NOT NULL,
	grant_json TEXT NOT NULL DEFAULT '{}',
	claimed_at INTEGER NOT NULL,
	PRIMARY KEY (account_id, claim_date));
CREATE TABLE IF NOT EXISTS gift_codes (
	id INTEGER PRIMARY KEY,
	code_hash TEXT NOT NULL UNIQUE,
	batch TEXT NOT NULL,
	grant_json TEXT NOT NULL DEFAULT '{}',
	max_uses INTEGER NOT NULL DEFAULT 1,
	uses INTEGER NOT NULL DEFAULT 0,
	expires_at INTEGER NOT NULL DEFAULT 0,
	disabled INTEGER NOT NULL DEFAULT 0,
	created_by TEXT NOT NULL DEFAULT '',
	created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS gift_codes_batch ON gift_codes(batch);
CREATE TABLE IF NOT EXISTS gift_redemptions (
	code_id INTEGER NOT NULL REFERENCES gift_codes(id),
	account_id INTEGER NOT NULL REFERENCES accounts(id),
	redeemed_at INTEGER NOT NULL,
	PRIMARY KEY (code_id, account_id));
CREATE TABLE IF NOT EXISTS gift_attempts (
	account_id INTEGER NOT NULL,
	at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS gift_attempts_account ON gift_attempts(account_id, at);
`

func (s *sqliteStore) ensureRewardTables(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, rewardSchema); err != nil {
		return err
	}
	// code_plain 是後加欄（GM 頁面顯示新碼明文）：舊庫懶加欄，舊碼留空無法還原。
	rows, err := s.db.QueryContext(ctx, `PRAGMA table_info(gift_codes)`)
	if err != nil {
		return err
	}
	has := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			rows.Close()
			return err
		}
		if name == "code_plain" {
			has = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if !has {
		_, err = s.db.ExecContext(ctx, `ALTER TABLE gift_codes ADD COLUMN code_plain TEXT NOT NULL DEFAULT ''`)
	}
	return err
}

func grantJSON(g RewardGrant) string {
	b, _ := json.Marshal(g)
	return string(b)
}

func parseGrant(s string) RewardGrant {
	var g RewardGrant
	_ = json.Unmarshal([]byte(s), &g)
	return g
}

// RewardAccountID 按帳號名查 ID（GM /daily 用）；不存在回 ErrNotFound。
func (s *sqliteStore) RewardAccountID(ctx context.Context, name string) (int64, error) {
	return s.accountID(ctx, name)
}

// LastDailyClaim 回傳帳號最近一次領每日獎勵的日期（YYYY-MM-DD）與當時的連續天數；沒領過 found=false。
func (s *sqliteStore) LastDailyClaim(ctx context.Context, accountID int64) (date string, streak int, found bool, err error) {
	if err = s.ensureRewardTables(ctx); err != nil {
		return "", 0, false, err
	}
	err = s.db.QueryRowContext(ctx, `SELECT claim_date, streak FROM daily_reward_claims
		WHERE account_id = ? ORDER BY claim_date DESC LIMIT 1`, accountID).Scan(&date, &streak)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, false, nil
	}
	return date, streak, err == nil, err
}

// ClaimDailyReward 寫入今日領取記錄；同帳號同日已領過回 ErrRewardClaimed（主鍵衝突）。
// 呼叫端要先預檢背包 / 石幣上限，寫入成功後才真的派獎，派獎失敗也不會重領。
func (s *sqliteStore) ClaimDailyReward(ctx context.Context, accountID int64, date string, streak int, grant RewardGrant) error {
	if err := s.ensureRewardTables(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO daily_reward_claims(account_id, claim_date, streak, grant_json, claimed_at)
		VALUES(?,?,?,?,?)`, accountID, date, streak, grantJSON(grant), time.Now().Unix())
	if err != nil && isUnique(err) {
		return ErrRewardClaimed
	}
	return err
}

// DeleteDailyClaim 刪掉某帳號某日的領取記錄（GM /daily reset，補償 / 處理派獎異常用）。
func (s *sqliteStore) DeleteDailyClaim(ctx context.Context, accountID int64, date string) (bool, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM daily_reward_claims WHERE account_id = ? AND claim_date = ?`, accountID, date)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CreateGiftCodes 批量建立禮包碼（舊入口：不存明文）。
func (s *sqliteStore) CreateGiftCodes(ctx context.Context, hashes []string, batch string, grant RewardGrant, maxUses int, expiresAt time.Time, createdBy string) error {
	return s.createGiftCodes(ctx, hashes, nil, batch, grant, maxUses, expiresAt, createdBy)
}

// CreateGiftCodesPlain 同上，但同時存明文供 GM 頁面顯示/複製（plains 與 hashes 等長）。
func (s *sqliteStore) CreateGiftCodesPlain(ctx context.Context, hashes, plains []string, batch string, grant RewardGrant, maxUses int, expiresAt time.Time, createdBy string) error {
	return s.createGiftCodes(ctx, hashes, plains, batch, grant, maxUses, expiresAt, createdBy)
}

func (s *sqliteStore) createGiftCodes(ctx context.Context, hashes, plains []string, batch string, grant RewardGrant, maxUses int, expiresAt time.Time, createdBy string) error {
	if err := s.ensureRewardTables(ctx); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for i, h := range hashes {
		plain := ""
		if i < len(plains) {
			plain = plains[i]
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO gift_codes(code_hash, code_plain, batch, grant_json, max_uses, expires_at, created_by, created_at)
			VALUES(?,?,?,?,?,?,?,?)`, h, plain, batch, grantJSON(grant), maxUses, untilUnix(expiresAt), createdBy, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func scanGiftCode(row interface{ Scan(...any) error }) (GiftCode, error) {
	var c GiftCode
	var grant string
	var expires, created int64
	var disabled int
	err := row.Scan(&c.ID, &c.Batch, &grant, &c.MaxUses, &c.Uses, &expires, &disabled, &c.CreatedBy, &created)
	if err != nil {
		return c, err
	}
	c.Grant = parseGrant(grant)
	c.Disabled = disabled != 0
	c.CreatedAt = time.Unix(created, 0)
	if expires > 0 {
		c.ExpiresAt = time.Unix(expires, 0)
	}
	return c, nil
}

const giftCodeCols = `id, batch, grant_json, max_uses, uses, expires_at, disabled, created_by, created_at`

// PeekGiftCode 按雜湊查碼的狀態（兌換前預檢背包用，不消耗次數）；不存在回 ErrGiftInvalid。
func (s *sqliteStore) PeekGiftCode(ctx context.Context, hash string) (GiftCode, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return GiftCode{}, err
	}
	c, err := scanGiftCode(s.db.QueryRowContext(ctx, `SELECT `+giftCodeCols+` FROM gift_codes WHERE code_hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrGiftInvalid
	}
	return c, err
}

// GiftRedeemedBy 查帳號是否已兌換過這個碼（預檢用，正式兌換在 transaction 內再驗）。
func (s *sqliteStore) GiftRedeemedBy(ctx context.Context, codeID, accountID int64) (bool, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return false, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gift_redemptions WHERE code_id = ? AND account_id = ?`, codeID, accountID).Scan(&n)
	return n > 0, err
}

// RedeemGiftCode 在一個 transaction 內驗碼、記兌換、遞增次數；任何一步不成立就整筆不寫。
// 回傳獎勵內容，呼叫端之後才派獎（先落帳防重複，理由同 ClaimDailyReward）。
func (s *sqliteStore) RedeemGiftCode(ctx context.Context, accountID int64, hash string, now time.Time) (GiftCode, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return GiftCode{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return GiftCode{}, err
	}
	defer tx.Rollback()
	c, err := scanGiftCode(tx.QueryRowContext(ctx, `SELECT `+giftCodeCols+` FROM gift_codes WHERE code_hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrGiftInvalid
	}
	if err != nil {
		return c, err
	}
	switch {
	case c.Disabled:
		return c, ErrGiftDisabled
	case !c.ExpiresAt.IsZero() && !now.Before(c.ExpiresAt):
		return c, ErrGiftExpired
	case c.MaxUses > 0 && c.Uses >= c.MaxUses:
		return c, ErrGiftUsed
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO gift_redemptions(code_id, account_id, redeemed_at) VALUES(?,?,?)`,
		c.ID, accountID, now.Unix()); err != nil {
		if isUnique(err) {
			return c, ErrGiftUsed
		}
		return c, err
	}
	res, err := tx.ExecContext(ctx, `UPDATE gift_codes SET uses = uses + 1
		WHERE id = ? AND (max_uses = 0 OR uses < max_uses)`, c.ID)
	if err != nil {
		return c, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return c, ErrGiftUsed
	}
	if err := tx.Commit(); err != nil {
		return c, err
	}
	c.Uses++
	return c, nil
}

// ListGiftBatches 列最近建立的禮包碼批次摘要（不含任何碼的明文或雜湊）。
func (s *sqliteStore) ListGiftBatches(ctx context.Context, limit int) ([]GiftBatch, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `SELECT batch, COUNT(*), COALESCE(SUM(uses),0), COALESCE(SUM(disabled),0),
		MAX(grant_json), MAX(max_uses), MAX(expires_at), MAX(created_by), MAX(created_at)
		FROM gift_codes GROUP BY batch ORDER BY MAX(created_at) DESC, batch LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GiftBatch
	for rows.Next() {
		var b GiftBatch
		var grant string
		var expires, created int64
		if err := rows.Scan(&b.Batch, &b.Codes, &b.Uses, &b.Disabled, &grant, &b.MaxUses, &expires, &b.CreatedBy, &created); err != nil {
			return nil, err
		}
		b.Grant = parseGrant(grant)
		b.CreatedAt = time.Unix(created, 0)
		if expires > 0 {
			b.ExpiresAt = time.Unix(expires, 0)
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

// ListGiftCodes 分頁列禮包碼（GM 頁面專用，含明文；呼叫端必須先驗 GM）。
// filter: all|active|used|expired|disabled；回傳該頁與總數。
func (s *sqliteStore) ListGiftCodes(ctx context.Context, filter string, offset, limit int, now time.Time) ([]GiftCode, int, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	if offset < 0 {
		offset = 0
	}
	where := "1=1"
	if filter != "" && filter != "all" && filter != "active" && filter != "used" && filter != "expired" && filter != "disabled" {
		where = "batch LIKE ?"
	}
	switch filter {
	case "active":
		where = "disabled=0 AND (expires_at=0 OR expires_at>?) AND (max_uses=0 OR uses<max_uses)"
	case "used":
		where = "max_uses>0 AND uses>=max_uses"
	case "expired":
		where = "expires_at>0 AND expires_at<=?"
	case "disabled":
		where = "disabled=1"
	}
	args := []any{}
	if filter == "active" || filter == "expired" {
		args = append(args, now.Unix())
	} else if where == "batch LIKE ?" {
		args = append(args, "%"+filter+"%")
	}
	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gift_codes WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.QueryContext(ctx, `SELECT id, code_plain, batch, grant_json, max_uses, uses, expires_at, disabled, created_by, created_at
		FROM gift_codes WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`,
		append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []GiftCode
	for rows.Next() {
		var c GiftCode
		var grant string
		var expires, created int64
		var disabled int
		if err := rows.Scan(&c.ID, &c.Code, &c.Batch, &grant, &c.MaxUses, &c.Uses, &expires, &disabled, &c.CreatedBy, &created); err != nil {
			return nil, 0, err
		}
		c.Grant = parseGrant(grant)
		c.Disabled = disabled != 0
		c.CreatedAt = time.Unix(created, 0)
		if expires > 0 {
			c.ExpiresAt = time.Unix(expires, 0)
		}
		out = append(out, c)
	}
	return out, total, rows.Err()
}

// DisableGiftBatch 停用整批未兌換的碼（已兌換的不受影響）；回傳停用了幾碼。
func (s *sqliteStore) DisableGiftBatch(ctx context.Context, batch string) (int64, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return 0, err
	}
	res, err := s.db.ExecContext(ctx, `UPDATE gift_codes SET disabled = 1 WHERE batch = ? AND disabled = 0`, batch)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// GiftFailures 回傳帳號在 since 之後兌換失敗的次數（限速用，跨線 / 跨角色共用）。
func (s *sqliteStore) GiftFailures(ctx context.Context, accountID int64, since time.Time) (int, error) {
	if err := s.ensureRewardTables(ctx); err != nil {
		return 0, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM gift_attempts WHERE account_id = ? AND at > ?`, accountID, since.Unix()).Scan(&n)
	return n, err
}

// RecordGiftFailure 記一次兌換失敗，並順手清掉一天前的舊記錄。
func (s *sqliteStore) RecordGiftFailure(ctx context.Context, accountID int64, now time.Time) error {
	if err := s.ensureRewardTables(ctx); err != nil {
		return err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO gift_attempts(account_id, at) VALUES(?,?)`, accountID, now.Unix()); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM gift_attempts WHERE at <= ?`, now.Add(-24*time.Hour).Unix())
	return err
}

// ClearGiftFailures 兌換成功後清掉失敗記錄。
func (s *sqliteStore) ClearGiftFailures(ctx context.Context, accountID int64) error {
	if err := s.ensureRewardTables(ctx); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, `DELETE FROM gift_attempts WHERE account_id = ?`, accountID)
	return err
}
