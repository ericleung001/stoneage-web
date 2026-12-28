package main

import (
	"testing"

	"gopkg.in/yaml.v3"
)

// 預設獎勵表：開著、香港時區、7 日循環。
func TestRewardsDefault(t *testing.T) {
	cfg := defaultConfig()
	r, err := cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if !r.Rewards.Enabled || r.Rewards.Timezone != "Asia/Hong_Kong" || len(r.Rewards.Daily) != 7 {
		t.Fatalf("預設獎勵設定不對：%+v", r.Rewards)
	}
	if r.Rewards.Daily[0].Gold != 1000 || r.Rewards.Daily[6].Gold != 5000 {
		t.Fatalf("預設獎勵表不對：%+v", r.Rewards.Daily)
	}
}

// config.local.yaml 只寫 rewards 的一部分時，其餘保留預設；寫了 daily 就整表換掉。
func TestRewardsPartialOverride(t *testing.T) {
	cfg := defaultConfig()
	if err := yaml.Unmarshal([]byte("rules:\n  rewards:\n    enabled: false\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err := cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if r.Rewards.Enabled || len(r.Rewards.Daily) != 7 {
		t.Fatalf("只關 enabled 應保留獎勵表：%+v", r.Rewards)
	}

	cfg = defaultConfig()
	if err := yaml.Unmarshal([]byte("rules:\n  rewards:\n    daily:\n      - {gold: 100, items: [{id: 1, count: 2}]}\n      - {gold: 200}\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	r, err = cfg.Rules.world()
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rewards.Daily) != 2 || r.Rewards.Daily[0].Items[0].ID != 1 || r.Rewards.Daily[0].Items[0].Count != 2 {
		t.Fatalf("自訂獎勵表不對：%+v", r.Rewards.Daily)
	}
}

// 獎勵表寫錯要開機拒絕（fail-fast），不要領的時候才爆。
func TestRewardsInvalid(t *testing.T) {
	for name, y := range map[string]string{
		"時區寫錯":   "rules:\n  rewards:\n    timezone: Mars/Olympus\n",
		"空獎勵表":   "rules:\n  rewards:\n    daily: []\n",
		"負石幣":    "rules:\n  rewards:\n    daily: [{gold: -5}]\n",
		"空的一日":   "rules:\n  rewards:\n    daily: [{gold: 0}]\n",
		"道具個數過大": "rules:\n  rewards:\n    daily: [{items: [{id: 1, count: 100}]}]\n",
	} {
		cfg := defaultConfig()
		if err := yaml.Unmarshal([]byte(y), &cfg); err != nil {
			t.Fatalf("%s：yaml 解析失敗 %v", name, err)
		}
		if _, err := cfg.Rules.world(); err == nil {
			t.Errorf("%s 應該報錯", name)
		}
	}
}
