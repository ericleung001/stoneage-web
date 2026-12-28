package store

// 世界 Boss 獎勵台賬（worldboss.go）：一場 Boss（event_key）每個帳號最多領一次，
// 由資料庫 UNIQUE(event_key, account_id) 原子保證，伺服器重啟 / 跨線 / 重複結算都唔會重派。
// 同一 IP 喺同一場最多 maxPerIP 個帳號領獎（防多開刷獎；0 或負數 = 不限，
// 共用 IP 嘅宿舍 / CGNAT 玩家多時可調大或關閉）。檢查與插入喺同一 transaction 入面做。

import (
	"context"
	"errors"
	"strings"
	"time"
)

// WorldBossClaim 係一次領獎記錄（參與獎 + 擊殺獎合併一筆）。
type WorldBossClaim struct {
	EventKey  string
	AccountID int64
	CharID    int64
	IP        string
	Gold      int
	Exp       int
	ItemID    int // 0 = 無道具
	Kill      bool
}

// ClaimWorldBossReward 原子登記領獎：成功回傳 true；同一帳號已領過、或同一 IP
// 已達 maxPerIP 上限，回傳 false（唔係錯誤，呼叫方唔好派獎）。IP 為空時唔計 IP 上限
// （攞唔到來源 IP 嘅連線唔應該因此冇獎，但帳號唯一性照樣生效）。
func (s *sqliteStore) ClaimWorldBossReward(ctx context.Context, c WorldBossClaim, maxPerIP int) (bool, error) {
	c.EventKey = strings.TrimSpace(c.EventKey)
	c.IP = strings.TrimSpace(c.IP)
	if c.EventKey == "" || c.AccountID <= 0 {
		return false, errors.New("world boss claim: event_key 與 account_id 必填")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	// 已領過（同一帳號）→ 直接拒絕，唔好俾 IP 上限嘅判斷掩蓋原因
	var n int
	if err := tx.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM world_boss_rewards WHERE event_key = ? AND account_id = ?`,
		c.EventKey, c.AccountID).Scan(&n); err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	if maxPerIP > 0 && c.IP != "" {
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM world_boss_rewards WHERE event_key = ? AND ip = ?`,
			c.EventKey, c.IP).Scan(&n); err != nil {
			return false, err
		}
		if n >= maxPerIP {
			return false, nil
		}
	}
	kill := 0
	if c.Kill {
		kill = 1
	}
	res, err := tx.ExecContext(ctx,
		`INSERT OR IGNORE INTO world_boss_rewards(event_key, account_id, char_id, ip, gold, exp, item_id, kill_bonus, claimed_at)
		 VALUES(?,?,?,?,?,?,?,?,?)`,
		c.EventKey, c.AccountID, c.CharID, c.IP, c.Gold, c.Exp, c.ItemID, kill, time.Now().Unix())
	if err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	return err == nil && affected == 1, err
}
