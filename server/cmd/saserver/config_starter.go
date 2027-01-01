package main

// 新手包 + 陪練公仔設定（config.yaml rules.starter，world/starter.go）。

import (
	"errors"

	"sa/server/internal/world"
)

// StarterConfig 是 rules.starter。
type StarterConfig struct {
	Enabled      bool             `yaml:"enabled"`      // 新手包開關（已領不收回，公仔照用）
	Gold         int              `yaml:"gold"`         // 新手包石幣
	Items        []RewardItemYAML `yaml:"items"`        // 新手包道具（陪練公仔必派，不用寫）
	RideBooks    []RewardItemYAML `yaml:"rideBooks"`    // 常用騎乘書（舊角色補派一次）
	DollMax      int              `yaml:"dollMax"`      // 同時最多幾名陪練（1..4，隊伍上限5人填滿）
	DollLevelCap int              `yaml:"dollLevelCap"` // 陪練等級上限（跟主人，預設 100）
	DollTransCap int              `yaml:"dollTransCap"` // 陪練轉生上限（跟主人，預設 0 = 最多0轉100級）
	DollScale    float64          `yaml:"dollScale"`    // 陪練強度倍率（預設 1）
}

func starterConfig(c world.StarterConfig) StarterConfig {
	out := StarterConfig{Enabled: c.Enabled, Gold: c.Gold, DollMax: c.DollMax,
		DollLevelCap: c.DollLevelCap, DollTransCap: c.DollTransCap, DollScale: c.DollScale}
	for _, it := range c.Items {
		out.Items = append(out.Items, RewardItemYAML{ID: it.ID, Count: it.Count})
	}
	for _, it := range c.RideBooks {
		out.RideBooks = append(out.RideBooks, RewardItemYAML{ID: it.ID, Count: it.Count})
	}
	return out
}

func (c StarterConfig) world() (world.StarterConfig, error) {
	out := world.StarterConfig{Enabled: c.Enabled, Gold: c.Gold, DollMax: c.DollMax,
		DollLevelCap: c.DollLevelCap, DollTransCap: c.DollTransCap, DollScale: c.DollScale}
	for _, it := range c.Items {
		out.Items = append(out.Items, world.RewardItem{ID: it.ID, Count: it.Count})
	}
	for _, it := range c.RideBooks {
		out.RideBooks = append(out.RideBooks, world.RewardItem{ID: it.ID, Count: it.Count})
	}
	switch {
	case out.Gold < 0:
		return world.StarterConfig{}, errors.New("rules.starter.gold 不能是負數")
	case out.DollMax < 1 || out.DollMax > 4:
		return world.StarterConfig{}, errors.New("rules.starter.dollMax 要在 1..4")
	case out.DollLevelCap < 1 || out.DollLevelCap > world.MaxLevel:
		return world.StarterConfig{}, errors.New("rules.starter.dollLevelCap 要在 1..140")
	case out.DollTransCap < 0 || out.DollTransCap > 10:
		return world.StarterConfig{}, errors.New("rules.starter.dollTransCap 要在 0..10")
	case out.DollScale <= 0 || out.DollScale > 5:
		return world.StarterConfig{}, errors.New("rules.starter.dollScale 要在 0..5（不含 0）")
	}
	for _, it := range append(append([]world.RewardItem{}, out.Items...), out.RideBooks...) {
		if it.ID <= 0 || it.Count < 1 || it.Count > 99 {
			return world.StarterConfig{}, errors.New("rules.starter.items/rideBooks 道具編號要 > 0、個數 1..99")
		}
	}
	return out, nil
}
