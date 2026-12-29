package main

import (
	"errors"
	"fmt"

	"sa/server/internal/world"
)

// PetRankConfig 是 rules.petRank（寵物排行榜，world/petrank.go）。
// 三個陣列都係 [第1, 第2, 第3] 名：totalResist 出戰五抗點、rideResist 騎乘主人五抗點
// （構想嘅 % 當抗性點數）、statPct 單項（攻/防/敏）百分比。
type PetRankConfig struct {
	Enabled     bool  `yaml:"enabled"`     // 總開關（關咗唔入榜、冇加成）
	TotalResist []int `yaml:"totalResist"` // 總戰力頭三名出戰五抗（毒/眠/石/醉/亂）
	RideResist  []int `yaml:"rideResist"`  // 騎住總戰力頭三名時主人五抗
	StatPct     []int `yaml:"statPct"`     // 單項頭三名該項百分比
}

func petRankConfig(c world.PetRankConfig) PetRankConfig {
	return PetRankConfig{Enabled: c.Enabled,
		TotalResist: append([]int(nil), c.TotalResist[:]...),
		RideResist:  append([]int(nil), c.RideResist[:]...),
		StatPct:     append([]int(nil), c.StatPct[:]...)}
}

func (c PetRankConfig) world() (world.PetRankConfig, error) {
	conv := func(name string, v []int, max int) ([3]int, error) {
		var out [3]int
		if len(v) != 3 {
			return out, fmt.Errorf("rules.petRank.%s 要寫 3 個數 [第1, 第2, 第3]", name)
		}
		for i, n := range v {
			if n < 0 || n > max {
				return out, errors.New("rules.petRank." + name + " 要在 0.." + fmt.Sprint(max))
			}
			out[i] = n
		}
		return out, nil
	}
	total, err := conv("totalResist", c.TotalResist, 100)
	if err != nil {
		return world.PetRankConfig{}, err
	}
	ride, err := conv("rideResist", c.RideResist, 100)
	if err != nil {
		return world.PetRankConfig{}, err
	}
	pct, err := conv("statPct", c.StatPct, 100)
	if err != nil {
		return world.PetRankConfig{}, err
	}
	return world.PetRankConfig{Enabled: c.Enabled, TotalResist: total, RideResist: ride, StatPct: pct}, nil
}
