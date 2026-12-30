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

func (s *sqliteStore) ensureStarterRideBooksTable(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS starter_ride_books_claims (
		char_id INTEGER PRIMARY KEY REFERENCES characters(id),
		account_id INTEGER NOT NULL DEFAULT 0,
		claimed_at INTEGER NOT NULL)`)
	return err
}

func (s *sqliteStore) StarterRideBooksClaimed(ctx context.Context, charID int64) (bool, error) {
	if err := s.ensureStarterRideBooksTable(ctx); err != nil {
		return false, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM starter_ride_books_claims WHERE char_id = ?`, charID).Scan(&n)
	return n > 0, err
}

func (s *sqliteStore) ClaimStarterRideBooks(ctx context.Context, accountID, charID int64) (bool, error) {
	if err := s.ensureStarterRideBooksTable(ctx); err != nil {
		return false, err
	}
	res, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO starter_ride_books_claims(char_id, account_id, claimed_at) VALUES(?,?,?)`, charID, accountID, time.Now().Unix())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

func (s *sqliteStore) ensureStarterPetTable(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS starter_pet_claims (
		char_id INTEGER PRIMARY KEY REFERENCES characters(id),
		account_id INTEGER NOT NULL DEFAULT 0,
		claimed_at INTEGER NOT NULL)`)
	return err
}

// StarterPetClaimed 查角色領過新手寵未。
func (s *sqliteStore) StarterPetClaimed(ctx context.Context, charID int64) (bool, error) {
	if err := s.ensureStarterPetTable(ctx); err != nil {
		return false, err
	}
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM starter_pet_claims WHERE char_id = ?`, charID).Scan(&n)
	return n > 0, err
}

// claimStarterTables 一次過原子登記多張新手台賬，任一已領過就全部唔登記。
func (s *sqliteStore) claimStarterTables(ctx context.Context, accountID, charID int64, tables []string) (bool, error) {
	for _, ensure := range []func(context.Context) error{s.ensureStarterTable, s.ensureStarterRideBooksTable, s.ensureStarterPetTable} {
		if err := ensure(ctx); err != nil {
			return false, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	now := time.Now().Unix()
	for _, table := range tables {
		res, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO `+table+`(char_id, account_id, claimed_at) VALUES(?,?,?)`, charID, accountID, now)
		if err != nil {
			return false, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return false, err
		}
		if n == 0 {
			return false, nil
		}
	}
	return true, tx.Commit()
}

// ClaimStarterPackWithRideBooks 新角色一次過原子登記新手包+騎乘書，防崩潰/多線重派。
func (s *sqliteStore) ClaimStarterPackWithRideBooks(ctx context.Context, accountID, charID int64) (bool, error) {
	return s.claimStarterTables(ctx, accountID, charID, []string{"starter_pack_claims", "starter_ride_books_claims"})
}

// ClaimStarterAll 新角色一次過原子登記新手包+騎乘書+新手寵。
func (s *sqliteStore) ClaimStarterAll(ctx context.Context, accountID, charID int64) (bool, error) {
	return s.claimStarterTables(ctx, accountID, charID, []string{"starter_pack_claims", "starter_ride_books_claims", "starter_pet_claims"})
}

// ClaimStarterBackfill 舊角色補送：原子登記未領嘅騎乘書/新手寵台賬。
func (s *sqliteStore) ClaimStarterBackfill(ctx context.Context, accountID, charID int64, books, pet bool) (bool, error) {
	var tables []string
	if books {
		tables = append(tables, "starter_ride_books_claims")
	}
	if pet {
		tables = append(tables, "starter_pet_claims")
	}
	if len(tables) == 0 {
		return false, nil
	}
	return s.claimStarterTables(ctx, accountID, charID, tables)
}
