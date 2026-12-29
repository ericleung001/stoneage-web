package store

// 新手包領取台賬（額外新功能）：每個角色一生只領一次（新創角色同已開角色補送都經呢度），
// char_id 主鍵 + INSERT OR IGNORE 原子防重複：重登、重部署、多線同時上線都只有一筆寫得入。
// 表用 CREATE TABLE IF NOT EXISTS 懶建（純新增，舊庫直接可用），不佔 migration 版本號。

import (
	"context"
	"time"
)

func (s *sqliteStore) ensureStarterTable(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS starter_pack_claims (
		char_id INTEGER PRIMARY KEY REFERENCES characters(id),
		account_id INTEGER NOT NULL DEFAULT 0,
		claimed_at INTEGER NOT NULL)`)
	return err
}

// StarterPackClaimed 查角色領過新手包未（派獎前預檢背包空間用，唔消耗資格）。
func (s *sqliteStore) StarterPackClaimed(ctx context.Context, charID int64) (bool, error) {
	if err := s.ensureStarterTable(ctx); err != nil {
		return false, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM starter_pack_claims WHERE char_id = ?`, charID).Scan(&n)
	return n > 0, err
}

// ClaimStarterPack 原子登記領取：回傳 true 先可以派獎；false = 已領過，唔好再派。
func (s *sqliteStore) ClaimStarterPack(ctx context.Context, accountID, charID int64) (bool, error) {
	if err := s.ensureStarterTable(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx,
		`INSERT OR IGNORE INTO starter_pack_claims(char_id, account_id, claimed_at) VALUES(?,?,?)`,
		charID, accountID, time.Now().Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}
