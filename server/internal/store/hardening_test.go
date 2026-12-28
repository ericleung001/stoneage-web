package store

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func md5hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// 新账号的密码 / 安全码以 Argon2id PHC 储存，库里没有明文、也没有 MD5 原值。
func TestCredentialArgon2idStorage(t *testing.T) {
	ctx := context.Background()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CreateAccount(ctx, "alice", "password123", "secret1234"); err != nil {
		t.Fatal(err)
	}
	var pass, secret string
	db := s.(*sqliteStore).db
	if err := db.QueryRow(`SELECT pass_hash, secret FROM accounts WHERE name='alice'`).Scan(&pass, &secret); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{pass, secret} {
		if !strings.HasPrefix(v, "$argon2id$v=19$m=19456,t=2,p=1$") {
			t.Fatalf("应是 Argon2id PHC，得到 %q", v)
		}
		if strings.Contains(v, "password123") || v == md5hex("password123") {
			t.Fatalf("库里不应有明文 / MD5 原值：%q", v)
		}
	}
	if _, err := s.Authenticate(ctx, "alice", md5hex("password123")); err == nil {
		t.Fatal("拿 MD5 当密码不应登录成功（pass-the-hash）")
	}
	if _, err := s.Authenticate(ctx, "alice", "password123"); err != nil {
		t.Fatalf("明文密码应能登录：%v", err)
	}
}

// 旧库（MD5 原值）重开时：先有升级前快照，凭据被包上 Argon2id，
// 明文登录成功后升级成直哈希，安全码找回也照常。
func TestLegacyMD5Migration(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "legacy.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	// 模拟改版前的账号：pass_hash / secret 是 MD5 原值，并把版本退回 0 触发迁移
	db := s.(*sqliteStore).db
	if _, err := db.Exec(`INSERT INTO accounts(name, pass_hash, pass_salt, secret, created_at) VALUES(?,?,X'',?,?)`,
		"oldtimer", md5hex("oldpassword1"), md5hex("oldsecret1"), time.Now().Unix()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations`); err != nil {
		t.Fatal(err)
	}
	s.Close()

	s, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	// 升级前快照应在库档旁边
	snaps, _ := filepath.Glob(path + ".pre-v*.bak")
	if len(snaps) != 1 {
		t.Fatalf("应有一份升级前快照，得到 %v", snaps)
	}
	db = s.(*sqliteStore).db
	var pass, secret string
	if err := db.QueryRow(`SELECT pass_hash, secret FROM accounts WHERE name='oldtimer'`).Scan(&pass, &secret); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pass, "$argon2id-md5$") || !strings.HasPrefix(secret, "$argon2id-md5$") {
		t.Fatalf("旧凭据应被包上 Argon2id：pass=%q secret=%q", pass, secret)
	}
	if _, err := s.Authenticate(ctx, "oldtimer", md5hex("oldpassword1")); err == nil {
		t.Fatal("迁移后拿 MD5 当密码不应登录成功")
	}
	if _, err := s.Authenticate(ctx, "oldtimer", "oldpassword1"); err != nil {
		t.Fatalf("旧账号明文密码应能登录：%v", err)
	}
	if err := db.QueryRow(`SELECT pass_hash FROM accounts WHERE name='oldtimer'`).Scan(&pass); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(pass, "$argon2id$v=") {
		t.Fatalf("登录成功后应升级成直哈希：%q", pass)
	}
	// 安全码找回（旧安全码）照常，之后安全码也升级
	if err := s.ResetPassword(ctx, "oldtimer", "oldsecret1", "newpassword1"); err != nil {
		t.Fatalf("旧安全码应能找回密码：%v", err)
	}
	if err := db.QueryRow(`SELECT secret FROM accounts WHERE name='oldtimer'`).Scan(&secret); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(secret, "$argon2id$v=") {
		t.Fatalf("找回后安全码应升级成直哈希：%q", secret)
	}
}

// 封号（账号 + IP，含到期）、持久禁言、GM 审计。
func TestModerationAndAudit(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "t.db")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateAccount(ctx, "badguy", "password123", "secret1234"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.CheckBan(ctx, "badguy", "1.2.3.4"); b.Banned {
		t.Fatal("未封不应回 Banned")
	}
	if err := s.BanAccount(ctx, "badguy", time.Now().Add(time.Hour), "刷屏", "boss"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.CheckBan(ctx, "BADGUY", ""); !b.Banned || b.Reason != "刷屏" || b.Until.IsZero() {
		t.Fatalf("账号封禁查不到：%+v", b)
	}
	if err := s.BanIP(ctx, "1.2.3.4", time.Time{}, "外挂", "boss"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.CheckBan(ctx, "someoneelse", "1.2.3.4"); !b.Banned || !b.ByIP || !b.Until.IsZero() {
		t.Fatalf("IP 永久封禁查不到：%+v", b)
	}
	// 已到期的封禁当作没封
	if err := s.BanAccount(ctx, "badguy", time.Now().Add(-time.Minute), "", "boss"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.CheckBan(ctx, "badguy", ""); b.Banned {
		t.Fatal("到期封禁不应生效")
	}
	if err := s.UnbanIP(ctx, "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if b, _ := s.CheckBan(ctx, "", "1.2.3.4"); b.Banned {
		t.Fatal("解封后不应回 Banned")
	}
	if err := s.BanAccount(ctx, "nosuch", time.Time{}, "", "boss"); err == nil {
		t.Fatal("封不存在的账号应报错")
	}
	// 禁言持久化：关库重开还在
	if err := s.MuteAccount(ctx, "badguy", time.Now().Add(10*time.Minute), "", "boss"); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAudit(ctx, AuditEntry{GMAccount: "boss", GMChar: "Boss", Command: "/mute badguy 10", Target: "badguy", Result: "已禁言"}); err != nil {
		t.Fatal(err)
	}
	s.Close()
	s, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if until, _ := s.MuteUntil(ctx, "badguy"); until.Before(time.Now()) {
		t.Fatalf("重开后禁言应还在，until=%v", until)
	}
	if err := s.UnmuteAccount(ctx, "badguy"); err != nil {
		t.Fatal(err)
	}
	if until, _ := s.MuteUntil(ctx, "badguy"); !until.IsZero() {
		t.Fatal("解除禁言后应回零值")
	}
	rows, err := s.ListAudit(ctx, 10)
	if err != nil || len(rows) != 1 || rows[0].Command != "/mute badguy 10" || rows[0].GMAccount != "boss" {
		t.Fatalf("审计记录不对：%v %+v", err, rows)
	}
}

// 备份 + 保留份数 + 还原 round-trip（备份档可直接当库打开）。
func TestBackupRestoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	s, err := OpenSQLite(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := s.CreateAccount(ctx, "alice", "password123", "secret1234"); err != nil {
		t.Fatal(err)
	}
	backupDir := filepath.Join(dir, "backups")
	var last string
	for i := 0; i < 3; i++ {
		last, err = s.Backup(ctx, backupDir, 2)
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(1100 * time.Millisecond) // 档名以秒计
	}
	entries, _ := os.ReadDir(backupDir)
	if len(entries) != 2 {
		t.Fatalf("保留 2 份应剩 2 个档，得到 %d", len(entries))
	}
	if st, err := os.Stat(last); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("备份档权限应 0600：%v %v", st, err)
	}
	restored, err := OpenSQLite(last)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if _, err := restored.Authenticate(ctx, "alice", "password123"); err != nil {
		t.Fatalf("还原的备份应能登录：%v", err)
	}
}
