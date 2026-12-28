package main

import (
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

// config.local.yaml 只写 rules 的一两项时，其余的项目要保留原来的值。
func TestRulesPartialOverride(t *testing.T) {
	cfg := defaultConfig()
	if err := yaml.Unmarshal([]byte("rules:\n  expRate: 2.5\n  shareExp: false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if r.ExpRate != 2.5 || r.ShareExp || r.TurnTime != 30*time.Second || r.GroundGold != 1800*time.Second || r.FamilyFee != 10000 {
		t.Errorf("盖掉两项后的规则不对：%+v", r)
	}
	cfg.Rules.TurnTime = 1
	if _, err := cfg.Rules.world(); err == nil {
		t.Error("turnTime 1 秒应该不行")
	}
}

// 对外监听没 TLS 要拒绝启动，除非明确写 allowInsecure；本机监听不受影响。
func TestCheckNetwork(t *testing.T) {
	for _, c := range []struct {
		addr  string
		tls   bool
		allow bool
		ok    bool
	}{
		{"127.0.0.1:8800", false, false, true},
		{"[::1]:8800", false, false, true},
		{"localhost:8800", false, false, true},
		{"0.0.0.0:8800", false, false, false},
		{":8800", false, false, false},
		{"192.168.1.10:8800", false, false, false},
		{"0.0.0.0:8800", true, false, true},
		{"0.0.0.0:8800", false, true, true},
	} {
		cfg := defaultConfig()
		cfg.Addr, cfg.AllowInsecure = c.addr, c.allow
		if c.tls {
			cfg.TLSCert, cfg.TLSKey = "cert.pem", "key.pem"
		}
		if err := cfg.checkNetwork(); (err == nil) != c.ok {
			t.Errorf("addr=%s tls=%v allowInsecure=%v：err=%v，想要 ok=%v", c.addr, c.tls, c.allow, err, c.ok)
		}
	}
	cfg := defaultConfig()
	cfg.MaxConns = -1
	if cfg.checkNetwork() == nil {
		t.Error("maxConns 负数应该报错")
	}
	cfg = defaultConfig()
	cfg.TrustedProxies = []string{"127.0.0.1", "172.17.0.0/16", "不是IP"}
	if cfg.checkNetwork() == nil {
		t.Error("trustedProxies 写错应该报错")
	}
	cfg.TrustedProxies = []string{"127.0.0.1", "172.17.0.0/16", "::1"}
	if err := cfg.checkNetwork(); err != nil {
		t.Errorf("trustedProxies 写对不应报错：%v", err)
	}
}

// allowRegistration 预设开放；config.local.yaml 写 false 要盖得掉预设的 true。
func TestAllowRegistrationDefault(t *testing.T) {
	cfg := defaultConfig()
	if !cfg.AllowRegistration {
		t.Fatal("allowRegistration 预设应该开放")
	}
	if err := yaml.Unmarshal([]byte("allowRegistration: false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg.AllowRegistration {
		t.Error("allowRegistration: false 应该盖掉预设")
	}
}

// 离线挂机设定：预设开启/8 小时/0.5，config.local 可关；效率超过 1（比在线还高）拒绝启动。
func TestOfflineRulesConfig(t *testing.T) {
	cfg := defaultConfig()
	r, err := cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if !r.OfflineEnabled || r.OfflineCapHours != 8 || r.OfflineRate != 0.5 || r.OfflineMinMinutes != 10 || r.OfflineMaxItems != 12 {
		t.Errorf("离线挂机预设不对：%+v", r)
	}
	if err := yaml.Unmarshal([]byte("rules:\n  offlineEnabled: false\n  offlineCapHours: 4\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err = cfg.Rules.world()
	if err != nil || r.OfflineEnabled || r.OfflineCapHours != 4 || r.OfflineRate != 0.5 {
		t.Errorf("离线挂机覆盖不对：%+v err=%v", r, err)
	}
	cfg.Rules.OfflineRate = 1.5
	if _, err := cfg.Rules.world(); err == nil {
		t.Error("offlineRate 1.5 应该不行")
	}
}

// worldBoss 預設排程關閉、香港時間；config.local.yaml 只寫幾項時其餘保留預設，寫錯拒絕。
func TestWorldBossConfig(t *testing.T) {
	cfg := defaultConfig()
	b, err := cfg.WorldBoss.world()
	if err != nil {
		t.Fatal(err)
	}
	if b.Enabled || b.Timezone != "Asia/Hong_Kong" || len(b.Times) != 2 || b.MaxRewardPerIP != 2 {
		t.Errorf("worldBoss 預設唔啱：%+v", b)
	}
	if err := yaml.Unmarshal([]byte("worldBoss:\n  enabled: true\n  times: [\"19:00\"]\n  maxRewardPerIP: -1\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	b, err = cfg.WorldBoss.world()
	if err != nil {
		t.Fatal(err)
	}
	if !b.Enabled || len(b.Times) != 1 || b.Times[0] != "19:00" || b.EnemyID != 1031 || b.HP != 30000 {
		t.Errorf("worldBoss 部分覆寫唔啱：%+v", b)
	}
	cfg.WorldBoss.Times = []string{"25:00"}
	if _, err := cfg.WorldBoss.world(); err == nil {
		t.Error("times 25:00 應該唔得")
	}
}
