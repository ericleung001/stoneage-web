package store

// 数据库备份（H4 修正）：用 SQLite 的 VACUUM INTO 做线上一致性快照（WAL 安全，
// 不可以直接 cp 正在写的库档）。备份档权限 0600、目录 0700；keep 是保留份数。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const backupPrefix = "saserver-"
const backupSuffix = ".db"

// Backup 把数据库快照到 dir（不存在就建），删掉超过 keep 份的旧备份，回传新备份的路径。
// keep <= 0 表示不清理。
func (s *sqliteStore) Backup(ctx context.Context, dir string, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	name := backupPrefix + time.Now().Format("20060102-150405") + backupSuffix
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil { // 同一秒备份两次：加尾缀免得撞名失败
		path = filepath.Join(dir, strings.TrimSuffix(name, backupSuffix)+"-"+fmt.Sprint(time.Now().UnixNano()%100000)+backupSuffix)
	}
	if err := s.vacuumInto(ctx, path); err != nil {
		return "", err
	}
	if keep > 0 {
		if err := pruneBackups(dir, keep); err != nil {
			return path, fmt.Errorf("备份完成但清理旧备份失败：%w", err)
		}
	}
	return path, nil
}

// vacuumInto 是 VACUUM INTO 的封装（迁移前快照也用它）。
func (s *sqliteStore) vacuumInto(ctx context.Context, path string) error {
	// VACUUM INTO 的目标不能已存在；路径用参数绑定，不拼字串
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		return fmt.Errorf("VACUUM INTO %s：%w", path, err)
	}
	return os.Chmod(path, 0o600)
}

func pruneBackups(dir string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasPrefix(e.Name(), backupPrefix) && strings.HasSuffix(e.Name(), backupSuffix) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names) // 档名含时间，字典序即时间序
	for len(names) > keep {
		if err := os.Remove(filepath.Join(dir, names[0])); err != nil {
			return err
		}
		names = names[1:]
	}
	return nil
}
