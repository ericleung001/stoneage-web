package main

// 每日登入獎勵設定（config.yaml rules.rewards，world/rewards.go）：
// 獎勵表是 config 驅動，改表要重啟；已領取的歷史存當下內容，不受改表影響。

import "sa/server/internal/world"

// RewardsConfig 是 rules.rewards。
type RewardsConfig struct {
	Enabled  bool            `yaml:"enabled"`  // 每日登入獎勵開關（禮包碼不受影響）
	Timezone string          `yaml:"timezone"` // 每日重置時區，預設 Asia/Hong_Kong
	Daily    []RewardDayYAML `yaml:"daily"`    // 獎勵表：第 n 日（連續登入）領第 (n-1)%len+1 項
}

// RewardDayYAML 是獎勵表的一日：石幣 + 道具（道具編號 x 個數）。
type RewardDayYAML struct {
	Gold  int              `yaml:"gold"`
	Items []RewardItemYAML `yaml:"items"`
}

type RewardItemYAML struct {
	ID    int `yaml:"id"`
	Count int `yaml:"count"`
}

func rewardsConfig(c world.RewardConfig) RewardsConfig {
	out := RewardsConfig{Enabled: c.Enabled, Timezone: c.Timezone}
	for _, g := range c.Daily {
		day := RewardDayYAML{Gold: g.Gold}
		for _, it := range g.Items {
			day.Items = append(day.Items, RewardItemYAML{ID: it.ID, Count: it.Count})
		}
		out.Daily = append(out.Daily, day)
	}
	return out
}

func (c RewardsConfig) world() (world.RewardConfig, error) {
	out := world.RewardConfig{Enabled: c.Enabled, Timezone: c.Timezone}
	if out.Timezone == "" {
		out.Timezone = "Asia/Hong_Kong"
	}
	for _, d := range c.Daily {
		g := world.RewardGrant{Gold: d.Gold}
		for _, it := range d.Items {
			g.Items = append(g.Items, world.RewardItem{ID: it.ID, Count: it.Count})
		}
		out.Daily = append(out.Daily, g)
	}
	if err := world.ValidateRewardConfig(out); err != nil {
		return world.RewardConfig{}, err
	}
	return out, nil
}
