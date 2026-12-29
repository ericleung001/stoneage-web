package main

import (
	"errors"

	"sa/server/internal/world"
)

// TeleportConfig 是 rules.teleport（傳送列表，world/teleport.go）。
type TeleportConfig struct {
	Enabled     bool `yaml:"enabled"`     // 總開關（GM 可 /tp on|off 即時切換）
	Cost        int  `yaml:"cost"`        // 每次傳送石幣費用（0 免費）
	CooldownSec int  `yaml:"cooldownSec"` // 冷卻秒數（與練級傳送共用）
}

func teleportConfig(c world.TeleportConfig) TeleportConfig {
	return TeleportConfig{Enabled: c.Enabled, Cost: c.Cost, CooldownSec: c.CooldownSec}
}

func (c TeleportConfig) world() (world.TeleportConfig, error) {
	if c.Cost < 0 {
		return world.TeleportConfig{}, errors.New("rules.teleport.cost 不能是負數")
	}
	if c.CooldownSec < 0 || c.CooldownSec > 3600 {
		return world.TeleportConfig{}, errors.New("rules.teleport.cooldownSec 要在 0..3600")
	}
	return world.TeleportConfig{Enabled: c.Enabled, Cost: c.Cost, CooldownSec: c.CooldownSec}, nil
}
