package main

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"sa/server/internal/world"
)

// Config 是 h5/config.yaml。同目录的 config.local.yaml（不进 git）里写的项目会盖掉 config.yaml 的，开发时用它写 GM 账号。

// 文件里的相对路径都以 config.yaml 所在的目录为准。
type Config struct {
	Warnings []string    `yaml:"-"`       // 读设定时发现的问题（写错层级、不认得的项目），开机时记进日志
	Addr     string      `yaml:"addr"`    // 监听地址
	Data     string      `yaml:"data"`    // 原版 gmsv 数据（含 map/ 与 npc/）
	DB       string      `yaml:"db"`      // SQLite 数据库文件
	Assets   string      `yaml:"assets"`  // 导出的网页资源（tools/asset-export 生成）
	Client   string      `yaml:"client"`  // 客户端页面（含 index.html 与 dist/）
	// AnnounceFile 是登入公告外置檔（/announce.json）：每次請求即時讀，改檔唔使重啟/rebuild。
	// 預設 announce.json（config 目錄，即 repo 根目錄，唔喺 client/dist 入面，部署覆寫 dist 唔會冚走）
	AnnounceFile string `yaml:"announceFile"`
	Origins  []string    `yaml:"origins"` // 额外允许的页面来源（默认只允许同源）
	GMs      []string    `yaml:"gms"`     // GM 的账号名（可以多个）：有 GM 指令选单、能用 GM 指令
	Groups   []LineGroup `yaml:"groups"`  // 大区与线路
	// EnabledLines 是線路開關嘅初始狀態（線編號 1 起）：唔寫 = 全部開啟；
	// 例如 [1] = 只開一線。GM 之後用 /line 開關會存資料庫覆寫呢度，跨重啟保留
	EnabledLines []int  `yaml:"enabledLines"`
	TLSCert      string `yaml:"tlsCert"` // 给了就用 HTTPS / WSS（PEM 证书与私钥；对外时账号密码才不是明文）
	TLSKey       string `yaml:"tlsKey"`
	// AllowInsecure 允许对外监听又没有 TLS 时照样启动（账号密码明文）。只该在前面有做 TLS 的反向代理、
	// 或只在内网/VPN 里跑时才开；预设关，对外没 TLS 直接拒绝启动，免得忘了配证书就裸奔
	AllowInsecure bool `yaml:"allowInsecure"`
	// AllowRegistration 是否开放新账号注册（预设 true）。封测 / 维护时在 config.local.yaml 写 false 关闭：
	// 已有账号登录、令牌登录、找回密码不受影响；关闭前记得先注册好 GM 账号
	AllowRegistration bool `yaml:"allowRegistration"`
	// TrustedProxies 是受信任的反向代理 IP/CIDR：只有对端在里面才看 X-Forwarded-For 取玩家真 IP（限速用）
	TrustedProxies []string `yaml:"trustedProxies"`
	MaxConns       int      `yaml:"maxConns"`      // 同时连线数上限（还没登录的也算），0 用预设 2000
	MaxConnsPerIP  int      `yaml:"maxConnsPerIP"` // 每个 IP 的同时连线数上限，0 用预设 50
	// 数据库自动备份（VACUUM INTO 快照）：BackupDir 空 = db 档旁边的 backups/ 目录；
	// BackupIntervalHours 0 用预设 24，负数停用；BackupKeep 0 用预设 7 份
	BackupDir           string       `yaml:"backupDir"`
	BackupIntervalHours int          `yaml:"backupIntervalHours"`
	BackupKeep          int          `yaml:"backupKeep"`
	Log                 string       `yaml:"log"`       // 日志等级：debug / info / warn / error
	MaxChars            int          `yaml:"maxChars"`  // 每个账号的角色位（原版 2）
	Rules               RulesConfig  `yaml:"rules"`     // 游戏规则（world.Rules）
	Events              EventsConfig `yaml:"events"`    // 限时活动（world.EventDef，activity.go）
	WorldBoss           BossConfig   `yaml:"worldBoss"` // 世界 Boss（world.BossConfig）
	PvpArena            ArenaConfig  `yaml:"pvpArena"`  // PvP 擂台（world.ArenaConfig）
}

// EventsConfig 是 config.yaml 的 events：排程时段内经验 / 掉落倍率叠在 rules 的
// 基础倍率（expRate / dropRate）之上相乘，开始 / 结束广播所有线路。
// list 空 = 没有活动；基础倍率不受影响（repo 预设维持原版 1 倍）。
type EventsConfig struct {
	Timezone string        `yaml:"timezone"` // 排程用的时区（IANA 名），空用预设 Asia/Hong_Kong
	List     []EventConfig `yaml:"list"`     // 活动清单
}

// EventConfig 是 events.list 的一项。days 空 = 每天；end <= start 表示跨夜到次日
// （例如 start 23:00、end 01:00）；expMult / dropMult 没写或 0 = 1 倍（不加倍）。
type EventConfig struct {
	ID            string   `yaml:"id"`            // 唯一编号（小写英数、-、_），GM /event 用它指名
	Name          string   `yaml:"name"`          // 显示名（公告与状态列表用）
	Days          []string `yaml:"days"`          // mon/tue/wed/thu/fri/sat/sun，空 = 每天；跨夜以开始那天为准
	Start         string   `yaml:"start"`         // 开始时间 HH:MM（events.timezone 的当地时间）
	End           string   `yaml:"end"`           // 结束时间 HH:MM（可写 24:00）
	ExpMult       float64  `yaml:"expMult"`       // 经验活动倍率，叠在 rules.expRate 之上
	DropMult      float64  `yaml:"dropMult"`      // 掉落活动倍率，叠在 rules.dropRate 之上
	AnnounceStart string   `yaml:"announceStart"` // 自定义开始公告（空用预设文案）
	AnnounceEnd   string   `yaml:"announceEnd"`   // 自定义结束公告（空用预设文案）
}

// world 解析时区与活动定义；写错回传错误，loadConfig 拒绝启动（跟 rules 一样 fail-fast，
// 免得活动时段默默不对）。
func (c EventsConfig) world() ([]world.EventDef, *time.Location, error) {
	tz := strings.TrimSpace(c.Timezone)
	if tz == "" {
		tz = "Asia/Hong_Kong"
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return nil, nil, fmt.Errorf("events.timezone %q 不是认得的时区（IANA 名，例如 Asia/Hong_Kong）", tz)
	}
	defs := make([]world.EventDef, 0, len(c.List))
	for _, e := range c.List {
		start, err := world.ParseClock(e.Start, false)
		if err != nil {
			return nil, nil, fmt.Errorf("events %s 的 start：%w", e.ID, err)
		}
		end, err := world.ParseClock(e.End, true)
		if err != nil {
			return nil, nil, fmt.Errorf("events %s 的 end：%w", e.ID, err)
		}
		d := world.EventDef{ID: e.ID, Name: e.Name, StartMin: start, EndMin: end,
			ExpMult: e.ExpMult, DropMult: e.DropMult,
			AnnounceStart: e.AnnounceStart, AnnounceEnd: e.AnnounceEnd}
		for _, s := range e.Days {
			wd, err := world.ParseWeekday(s)
			if err != nil {
				return nil, nil, fmt.Errorf("events %s：%w", e.ID, err)
			}
			d.Days = append(d.Days, wd)
		}
		defs = append(defs, d)
	}
	if err := world.ValidateEventDefs(defs); err != nil {
		return nil, nil, err
	}
	return defs, loc, nil
}

// RulesConfig 是 config.yaml 的 rules，对应 world.Rules（时间都以秒为单位）。没写的项目用原版的值。
type RulesConfig struct {
	ExpRate       float64 `yaml:"expRate"`        // 战斗经验倍率
	ShareExp      bool    `yaml:"shareExp"`       // 人物与宠物按户共享经验（false：尾刀或合击参与者各自结算）
	DropRate      float64 `yaml:"dropRate"`       // 战利品机率倍率
	EncounterRate float64 `yaml:"encounterRate"`  // 遇敌机率倍率（0 不会遇敌）
	TurnTime      int     `yaml:"turnTime"`       // 每回合选指令的秒数
	LevelUpPoints int     `yaml:"levelUpPoints"`  // 每升一级的加点
	GroundItem    int     `yaml:"groundItem"`     // 地上的道具几秒后消失
	GroundPet     int     `yaml:"groundPet"`      // 地上的宠物几秒后消失
	GroundGold    int     `yaml:"groundGold"`     // 地上的石币几秒后消失
	FamilyFee     int     `yaml:"familyFee"`      // 成立家族的手续费
	NoEscape      []int   `yaml:"noEscapeFloors"` // 逃不掉的楼层（按逃跑改成防御）
	WorldTrans    int     `yaml:"worldTrans"`     // 世界频道要几转
	WorldLevel    int     `yaml:"worldLevel"`     // 世界频道要几级
	WorldFame     int     `yaml:"worldFame"`      // 世界频道每句扣的声望（内部值，100 = 1 点）
	AllServTrans  int     `yaml:"allServTrans"`   // 星球频道（跨线路）要几转
	AllServLevel  int     `yaml:"allServLevel"`   // 星球频道要几级
	AllServFame   int     `yaml:"allServFame"`    // 星球频道每句扣的声望
	BusStep       int     `yaml:"busStep"`        // 长毛象巴士 / 加美航空每走一步的毫秒数（越小越快，100..2000）
	VendorTax     int     `yaml:"vendorTax"`      // 摆摊卖出时抽的税（百分比，0..100；原版 0）
	WalkSpeed     float64 `yaml:"walkSpeed"`      // 走路速度倍数預設（0.5..3，1 是原版、預設 1.5；GM /speed 逐線覆寫）
	BattleSpeed   float64 `yaml:"battleSpeed"`    // 战斗演出的速度倍数預設（0.5..10，1 是原版、預設 1.5；GM /speed 逐線覆寫）
	PetDeathLoss  float64 `yaml:"petDeathLoss"`   // 宠物倒下扣掉几级的成长（0..10；0 不扣，照原版）
	EnemyGuard    float64 `yaml:"enemyGuardRate"` // 敌人选防御的机会倍率（0..1；1 原版，0 不防御）
	// 离线挂机（world/offline.go）：开启开关、累积上限（小时）、效率倍率（0..1）、最短累积分钟数、一次最多几件道具
	OfflineEnabled    bool           `yaml:"offlineEnabled"`
	OfflineCapHours   int            `yaml:"offlineCapHours"`
	OfflineRate       float64        `yaml:"offlineRate"`
	OfflineMinMinutes int            `yaml:"offlineMinMinutes"`
	OfflineMaxItems   int            `yaml:"offlineMaxItems"`
	Rewards           RewardsConfig  `yaml:"rewards"`  // 每日登入獎勵（config_rewards.go）
	Starter           StarterConfig  `yaml:"starter"`  // 新手包+陪練公仔（config_starter.go）
	Teleport          TeleportConfig `yaml:"teleport"` // 傳送列表（config_teleport.go）
	PetRank           PetRankConfig  `yaml:"petRank"`  // 寵物排行榜（config_petrank.go）
	// 捉寵調校：魅力下限 / 機率倍率 / HP 項下限（預設 0 / 1 / -1e9 = 原版公式）
	CaptureCharmFloor     int     `yaml:"captureCharmFloor"`
	CaptureRateMultiplier float64 `yaml:"captureRateMultiplier"`
	CaptureHPFloor        float64 `yaml:"captureHPFloor"`
}

// BossConfig 是 config.yaml 的 worldBoss，對應 world.BossConfig。沒寫的項目用 DefaultBossConfig 的值
// （排程預設關閉，GM 可以 /boss start 手動開）。
type BossConfig struct {
	Enabled         bool     `yaml:"enabled"`
	Name            string   `yaml:"name"`
	EnemyID         int      `yaml:"enemyId"`
	Level           int      `yaml:"level"`
	Floor           int      `yaml:"floor"`
	X               int      `yaml:"x"`
	Y               int      `yaml:"y"`
	HP              int      `yaml:"hp"`
	HPMultiplier    float64  `yaml:"hpMultiplier"`
	AtkMultiplier   float64  `yaml:"atkMultiplier"`
	DefMultiplier   float64  `yaml:"defMultiplier"`
	Times           []string `yaml:"times"`
	Weekdays        []int    `yaml:"weekdays"`
	Timezone        string   `yaml:"timezone"`
	DurationMinutes int      `yaml:"durationMinutes"`
	PartGold        int      `yaml:"participationGold"`
	PartExp         int      `yaml:"participationExp"`
	PartItem        int      `yaml:"participationItem"`
	KillGold        int      `yaml:"killGold"`
	KillExp         int      `yaml:"killExp"`
	KillItem        int      `yaml:"killItem"`
	MinDamage       int      `yaml:"minDamage"`
	MaxRewardPerIP  int      `yaml:"maxRewardPerIP"`
}

func bossConfig(c world.BossConfig) BossConfig {
	return BossConfig{Enabled: c.Enabled, Name: c.Name, EnemyID: c.EnemyID, Level: c.Level,
		Floor: c.Floor, X: c.X, Y: c.Y, HP: c.HP, HPMultiplier: c.HPMult, AtkMultiplier: c.AtkMult,
		DefMultiplier: c.DefMult, Times: c.Times, Weekdays: c.Weekdays, Timezone: c.Timezone,
		DurationMinutes: c.Duration, PartGold: c.PartGold, PartExp: c.PartExp, PartItem: c.PartItem,
		KillGold: c.KillGold, KillExp: c.KillExp, KillItem: c.KillItem, MinDamage: c.MinDamage,
		MaxRewardPerIP: c.MaxRewardPerIP}
}

func (c BossConfig) world() (world.BossConfig, error) {
	w := world.BossConfig{Enabled: c.Enabled, Name: c.Name, EnemyID: c.EnemyID, Level: c.Level,
		Floor: c.Floor, X: c.X, Y: c.Y, HP: c.HP, HPMult: c.HPMultiplier, AtkMult: c.AtkMultiplier,
		DefMult: c.DefMultiplier, Times: c.Times, Weekdays: c.Weekdays, Timezone: c.Timezone,
		Duration: c.DurationMinutes, PartGold: c.PartGold, PartExp: c.PartExp, PartItem: c.PartItem,
		KillGold: c.KillGold, KillExp: c.KillExp, KillItem: c.KillItem, MinDamage: c.MinDamage,
		MaxRewardPerIP: c.MaxRewardPerIP}
	return w, w.Validate()
}

func rulesConfig(r world.Rules) RulesConfig {
	return RulesConfig{ExpRate: r.ExpRate, ShareExp: r.ShareExp, DropRate: r.DropRate, EncounterRate: r.EncounterRate,
		TurnTime: int(r.TurnTime / time.Second), LevelUpPoints: r.LevelUpPoints, GroundItem: int(r.GroundItem / time.Second),
		GroundPet: int(r.GroundPet / time.Second), GroundGold: int(r.GroundGold / time.Second), FamilyFee: r.FamilyFee,
		NoEscape: r.NoEscapeFloors, WorldTrans: r.WorldTrans, WorldLevel: r.WorldLevel, WorldFame: r.WorldFame, AllServTrans: r.AllServTrans, AllServLevel: r.AllServLevel, AllServFame: r.AllServFame, BusStep: int(r.BusStep / time.Millisecond), VendorTax: r.VendorTax, WalkSpeed: r.WalkSpeed, BattleSpeed: r.BattleSpeed, PetDeathLoss: r.PetDeathLoss, EnemyGuard: r.EnemyGuardRate,
		OfflineEnabled: r.OfflineEnabled, OfflineCapHours: r.OfflineCapHours, OfflineRate: r.OfflineRate, OfflineMinMinutes: r.OfflineMinMinutes, OfflineMaxItems: r.OfflineMaxItems, Rewards: rewardsConfig(r.Rewards), Starter: starterConfig(r.Starter), Teleport: teleportConfig(r.Teleport), PetRank: petRankConfig(r.PetRank), CaptureCharmFloor: r.CaptureCharmFloor, CaptureRateMultiplier: r.CaptureRateMultiplier, CaptureHPFloor: r.CaptureHPFloor}
}

// world 检查数值的范围，换成 world.Rules。
func (c RulesConfig) world() (world.Rules, error) {
	sec := func(n int) time.Duration { return time.Duration(n) * time.Second }
	switch {
	case c.ExpRate < 0 || c.DropRate < 0 || c.EncounterRate < 0:
		return world.Rules{}, errors.New("rules：倍率不能是负数")
	case c.TurnTime < 5 || c.TurnTime > 300:
		return world.Rules{}, errors.New("rules.turnTime 要在 5..300 秒")
	case c.BusStep < 100 || c.BusStep > 2000:
		return world.Rules{}, errors.New("rules.busStep 要在 100..2000 毫秒")
	case c.VendorTax < 0 || c.VendorTax > 100:
		return world.Rules{}, errors.New("rules.vendorTax 要在 0..100")
	case c.WalkSpeed < world.SpeedMin || c.WalkSpeed > world.SpeedMax:
		return world.Rules{}, errors.New("rules.walkSpeed 要在 0.5..3")
	case c.BattleSpeed < world.SpeedMin || c.BattleSpeed > world.BattleSpeedMax:
		return world.Rules{}, errors.New("rules.battleSpeed 要在 0.5..10")
	case c.EnemyGuard < 0 || c.EnemyGuard > 1:
		return world.Rules{}, errors.New("rules.enemyGuardRate 要在 0..1")
	case c.CaptureCharmFloor < 0 || c.CaptureCharmFloor > 100:
		return world.Rules{}, errors.New("rules.captureCharmFloor 要在 0..100")
	case c.CaptureRateMultiplier < 0 || c.CaptureRateMultiplier > 10:
		return world.Rules{}, errors.New("rules.captureRateMultiplier 要在 0..10（0 當 1 = 原版）")
	case c.CaptureHPFloor < -1e9 || c.CaptureHPFloor > 10:
		return world.Rules{}, errors.New("rules.captureHPFloor 要在 -1e9..10（-1e9 = 唔設下限，原版）")
	case c.PetDeathLoss < 0 || c.PetDeathLoss > 10:
		return world.Rules{}, errors.New("rules.petDeathLoss 要在 0..10")
	case c.OfflineCapHours < 0 || c.OfflineCapHours > 72:
		return world.Rules{}, errors.New("rules.offlineCapHours 要在 0..72")
	case c.OfflineRate < 0 || c.OfflineRate > 1:
		return world.Rules{}, errors.New("rules.offlineRate 要在 0..1（离线效率不能比在线高）")
	case c.OfflineMinMinutes < 0 || c.OfflineMinMinutes > 24*60:
		return world.Rules{}, errors.New("rules.offlineMinMinutes 要在 0..1440")
	case c.OfflineMaxItems < 0 || c.OfflineMaxItems > 45:
		return world.Rules{}, errors.New("rules.offlineMaxItems 要在 0..45")
	case c.LevelUpPoints < 0 || c.FamilyFee < 0:
		return world.Rules{}, errors.New("rules.levelUpPoints、familyFee 不能是负数")
	case c.GroundItem < 1 || c.GroundPet < 1 || c.GroundGold < 1:
		return world.Rules{}, errors.New("rules.groundItem / groundPet / groundGold 至少 1 秒")
	case c.WorldTrans < 0 || c.WorldLevel < 0 || c.WorldFame < 0 || c.AllServTrans < 0 || c.AllServLevel < 0 || c.AllServFame < 0:
		return world.Rules{}, errors.New("rules.worldTrans / worldLevel / worldFame / allServ* 不能是负数")
	}
	rewards, err := c.Rewards.world()
	if err != nil {
		return world.Rules{}, err
	}
	starter, err := c.Starter.world()
	if err != nil {
		return world.Rules{}, err
	}
	teleport, err := c.Teleport.world()
	if err != nil {
		return world.Rules{}, err
	}
	petRank, err := c.PetRank.world()
	if err != nil {
		return world.Rules{}, err
	}
	return world.Rules{ExpRate: c.ExpRate, ShareExp: c.ShareExp, DropRate: c.DropRate, EncounterRate: c.EncounterRate,
		TurnTime: sec(c.TurnTime), LevelUpPoints: c.LevelUpPoints, GroundItem: sec(c.GroundItem), GroundPet: sec(c.GroundPet),
		GroundGold: sec(c.GroundGold), FamilyFee: c.FamilyFee,
		NoEscapeFloors: c.NoEscape, WorldTrans: c.WorldTrans, WorldLevel: c.WorldLevel, WorldFame: c.WorldFame, AllServTrans: c.AllServTrans, AllServLevel: c.AllServLevel, AllServFame: c.AllServFame, BusStep: time.Duration(c.BusStep) * time.Millisecond, VendorTax: c.VendorTax, WalkSpeed: c.WalkSpeed, BattleSpeed: c.BattleSpeed, PetDeathLoss: c.PetDeathLoss, EnemyGuardRate: c.EnemyGuard,
		OfflineEnabled: c.OfflineEnabled, OfflineCapHours: c.OfflineCapHours, OfflineRate: c.OfflineRate, OfflineMinMinutes: c.OfflineMinMinutes, OfflineMaxItems: c.OfflineMaxItems, Rewards: rewards, Starter: starter, Teleport: teleport, PetRank: petRank, CaptureCharmFloor: c.CaptureCharmFloor, CaptureRateMultiplier: c.CaptureRateMultiplier, CaptureHPFloor: c.CaptureHPFloor}, nil

}

type LineGroup struct {
	Name  string   `yaml:"name"`
	Lines []string `yaml:"lines"`
}

// ArenaConfig 是 config.yaml 的 pvpArena（PvP 擂台，world/arena.go）。
type ArenaConfig struct {
	Enabled        bool                `yaml:"enabled"`
	Start          string              `yaml:"start"`       // 香港時間 HH:MM
	DurationMin    int                 `yaml:"durationMin"` // 開放分鐘
	Rotation       []string            `yaml:"rotation"`    // 按日輪換模式 [1v1, 5v5]
	WinPoints      int                 `yaml:"winPoints"`
	LosePoints     int                 `yaml:"losePoints"`
	DrawPoints     int                 `yaml:"drawPoints"`
	ForfeitPoints  int                 `yaml:"forfeitPoints"`
	DailyCap       int                 `yaml:"dailyCap"` // 每日參與分上限，0 不限
	MinLevel       int                 `yaml:"minLevel"`
	SameIPPerMatch int                 `yaml:"sameIPPerMatch"` // 一場容許幾個同 IP 帳號，0 不限（對手永遠不准同 IP）
	MatchMaxMin    int                 `yaml:"matchMaxMin"`    // 一場最長分鐘，逾時和局
	Rewards        []ArenaRewardConfig `yaml:"rewards"`
}

type ArenaRewardConfig struct {
	ID    string `yaml:"id"`
	Name  string `yaml:"name"`
	Cost  int    `yaml:"cost"`
	Gold  int    `yaml:"gold"`
	Item  int    `yaml:"item"` // 道具編號，0 只給石幣
	Count int    `yaml:"count"`
}

func arenaConfig(c world.ArenaConfig) ArenaConfig {
	out := ArenaConfig{Enabled: c.Enabled, Start: c.Start, DurationMin: c.DurationMin, Rotation: c.Rotation,
		WinPoints: c.WinPoints, LosePoints: c.LosePoints, DrawPoints: c.DrawPoints, ForfeitPoints: c.ForfeitPts,
		DailyCap: c.DailyCap, MinLevel: c.MinLevel, SameIPPerMatch: c.SameIPPerMatch, MatchMaxMin: c.MatchMaxMin}
	for _, r := range c.Rewards {
		out.Rewards = append(out.Rewards, ArenaRewardConfig(r))
	}
	return out
}

func (c ArenaConfig) world() (world.ArenaConfig, error) {
	if c.DurationMin < 1 || c.DurationMin > 24*60 || c.MatchMaxMin < 1 || c.MatchMaxMin > 24*60 {
		return world.ArenaConfig{}, errors.New("pvpArena.durationMin / matchMaxMin 要在 1..1440")
	}
	if c.WinPoints < 0 || c.LosePoints < 0 || c.DrawPoints < 0 || c.ForfeitPoints < 0 || c.DailyCap < 0 || c.MinLevel < 0 || c.SameIPPerMatch < 0 {
		return world.ArenaConfig{}, errors.New("pvpArena 分數/上限/等級不能是負數")
	}
	parts := strings.Split(c.Start, ":")
	if len(parts) != 2 {
		return world.ArenaConfig{}, errors.New("pvpArena.start 要是 HH:MM（香港時間）")
	}
	for _, m := range c.Rotation {
		if m != "1v1" && m != "5v5" {
			return world.ArenaConfig{}, fmt.Errorf("pvpArena.rotation 只支援 1v1 / 5v5：%q", m)
		}
	}
	seen := map[string]bool{}
	out := world.ArenaConfig{Enabled: c.Enabled, Start: c.Start, DurationMin: c.DurationMin, Rotation: c.Rotation,
		WinPoints: c.WinPoints, LosePoints: c.LosePoints, DrawPoints: c.DrawPoints, ForfeitPts: c.ForfeitPoints,
		DailyCap: c.DailyCap, MinLevel: c.MinLevel, SameIPPerMatch: c.SameIPPerMatch, MatchMaxMin: c.MatchMaxMin}
	for _, r := range c.Rewards {
		if r.ID == "" || r.Cost <= 0 || r.Gold < 0 || r.Item < 0 || r.Count < 0 || seen[r.ID] {
			return world.ArenaConfig{}, fmt.Errorf("pvpArena.rewards 有誤（id 不可重複、cost 要正數）：%+v", r)
		}
		seen[r.ID] = true
		out.Rewards = append(out.Rewards, world.ArenaReward(r))
	}
	return out, nil
}

func defaultConfig() Config {
	return Config{Addr: "127.0.0.1:8800", Data: "gamedata", DB: "bin/saserver.db", Assets: "assets", Client: "client", AnnounceFile: "announce.json",
		Groups: []LineGroup{{Name: "石器时代", Lines: []string{"一线", "二线", "三线"}}},
		Log:    "info", MaxChars: 2, AllowRegistration: true, Rules: rulesConfig(world.DefaultRules()),
		Events: EventsConfig{Timezone: "Asia/Hong_Kong"}, WorldBoss: bossConfig(world.DefaultBossConfig()), PvpArena: arenaConfig(world.DefaultArenaConfig())}
}

// findConfig 先找当前目录的 config.yaml，再找执行档上一层（bin/ 的上一层就是 h5/）。
func findConfig() (string, error) {
	cands := []string{"config.yaml"}
	if exe, err := os.Executable(); err == nil {
		cands = append(cands, filepath.Join(filepath.Dir(exe), "..", "config.yaml"))
	}
	for _, c := range cands {
		if _, err := os.Stat(c); err == nil {
			return filepath.Abs(c)
		}
	}
	return "", fmt.Errorf("找不到 config.yaml（找过 %v）", cands)
}

// yamlKeys 是结构体的 yaml 名字（不含 "-"）。
func yamlKeys(t reflect.Type) map[string]bool {
	m := map[string]bool{}
	for i := 0; i < t.NumField(); i++ {
		if k, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); k != "" && k != "-" {
			m[k] = true
		}
	}
	return m
}

// checkKeys 找出设定档里不认得的项目：rules 底下的项目写到了最上层（例如 walkSpeed: 3 没缩进到 rules: 底下）时照样套进 rules、
// 记一条警告；其余不认得的只记警告（拼错的项目原本会被悄悄略过，看起来像设定没生效）。
func checkKeys(b []byte, file string, cfg *Config) error {
	var raw map[string]any
	if err := yaml.Unmarshal(b, &raw); err != nil || raw == nil {
		return nil
	}
	top, rules := yamlKeys(reflect.TypeOf(Config{})), yamlKeys(reflect.TypeOf(RulesConfig{}))
	for k, v := range raw {
		switch {
		case top[k]:
		case rules[k]:
			one, _ := yaml.Marshal(map[string]any{k: v})
			if err := yaml.Unmarshal(one, &cfg.Rules); err != nil {
				return fmt.Errorf("%s 的 %s：%w", file, k, err)
			}
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：%s 是游戏规则，应该写在 rules: 底下（这次照样套用了）", filepath.Base(file), k))
		default:
			cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：不认得的设定 %s，没有作用", filepath.Base(file), k))
		}
	}
	if r, ok := raw["worldBoss"].(map[string]any); ok {
		boss := yamlKeys(reflect.TypeOf(BossConfig{}))
		for k := range r {
			if !boss[k] {
				cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：worldBoss 底下不认得的设定 %s，没有作用", filepath.Base(file), k))
			}
		}
	}
	if r, ok := raw["rules"].(map[string]any); ok {
		for k := range r {
			if !rules[k] {
				cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：rules 底下不认得的设定 %s，没有作用", filepath.Base(file), k))
			}
		}
	}
	if ev, ok := raw["events"].(map[string]any); ok {
		evKeys, itemKeys := yamlKeys(reflect.TypeOf(EventsConfig{})), yamlKeys(reflect.TypeOf(EventConfig{}))
		for k := range ev {
			if !evKeys[k] {
				cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：events 底下不认得的设定 %s，没有作用", filepath.Base(file), k))
			}
		}
		if list, ok := ev["list"].([]any); ok {
			for _, item := range list {
				if m, ok := item.(map[string]any); ok {
					for k := range m {
						if !itemKeys[k] {
							cfg.Warnings = append(cfg.Warnings, fmt.Sprintf("%s：events.list 底下不认得的设定 %s，没有作用", filepath.Base(file), k))
						}
					}
				}
			}
		}
	}
	return nil
}

// isLoopbackAddr 判断监听地址是不是只在本机（127.0.0.1 / ::1 / localhost）。
// 空主机名（:8800、0.0.0.0）是所有网卡，不算本机；认不出的主机名保守当对外。
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// checkNetwork 检查对外监听的 TLS、连线上限与受信任代理设定，写错就拒绝启动。
func (c Config) checkNetwork() error {
	if !isLoopbackAddr(c.Addr) && c.TLSCert == "" && !c.AllowInsecure {
		return fmt.Errorf("addr %s 是对外监听但没有 TLS：账号密码会明文传输。请配 tlsCert/tlsKey，"+
			"或只监听 127.0.0.1 再用反向代理对外；真的确定要明文对外（例如代理在另一台机器做 TLS）才写 allowInsecure: true", c.Addr)
	}
	if c.MaxConns < 0 || c.MaxConnsPerIP < 0 {
		return errors.New("maxConns / maxConnsPerIP 不能是负数（0 用预设值）")
	}
	if c.BackupIntervalHours > 24*30 || c.BackupKeep < 0 || c.BackupKeep > 365 {
		return errors.New("backupIntervalHours 要在 -1..720（0 用预设 24，负数停用），backupKeep 要在 0..365（0 用预设 7）")
	}
	for _, s := range c.TrustedProxies {
		if _, err := netip.ParsePrefix(strings.TrimSpace(s)); err != nil {
			if _, err := netip.ParseAddr(strings.TrimSpace(s)); err != nil {
				return fmt.Errorf("trustedProxies 的 %q 不是 IP 或 CIDR", s)
			}
		}
	}
	return nil
}

func loadConfig() (Config, string, error) {
	cfg := defaultConfig()
	path, err := findConfig()
	if err != nil {
		return cfg, "", err
	}
	for _, p := range []string{path, filepath.Join(filepath.Dir(path), "config.local.yaml")} {
		b, err := os.ReadFile(p)
		if errors.Is(err, os.ErrNotExist) && p != path {
			continue
		}
		if err != nil {
			return cfg, path, err
		}
		if err := yaml.Unmarshal(b, &cfg); err != nil {
			return cfg, path, fmt.Errorf("%s：%w", p, err)
		}
		if err := checkKeys(b, p, &cfg); err != nil {
			return cfg, path, err
		}
	}
	base := filepath.Dir(path)
	for _, p := range []*string{&cfg.Data, &cfg.DB, &cfg.Assets, &cfg.Client, &cfg.AnnounceFile, &cfg.TLSCert, &cfg.TLSKey, &cfg.BackupDir} {
		if *p != "" && !filepath.IsAbs(*p) {
			*p = filepath.Join(base, *p)
		}
	}
	if (cfg.TLSCert == "") != (cfg.TLSKey == "") {
		return cfg, path, errors.New("tlsCert 与 tlsKey 要一起给")
	}
	if err := cfg.checkNetwork(); err != nil {
		return cfg, path, err
	}

	if len(cfg.Groups) == 0 {
		return cfg, path, errors.New("groups 至少要有一个大区")
	}
	totalLines := 0
	for _, g := range cfg.Groups {
		if g.Name == "" || len(g.Lines) == 0 {
			return cfg, path, fmt.Errorf("大区 %q 要有名字和至少一条线路", g.Name)
		}
		totalLines += len(g.Lines)
	}
	if cfg.EnabledLines != nil {
		if len(cfg.EnabledLines) == 0 {
			return cfg, path, errors.New("enabledLines 不能是空清單（至少開一條線；全部開就不要寫 enabledLines）")
		}
		seen := map[int]bool{}
		for _, id := range cfg.EnabledLines {
			if id < 1 || id > totalLines || seen[id] {
				return cfg, path, fmt.Errorf("enabledLines 的 %d 不對（線編號 1..%d，不可重複）", id, totalLines)
			}
			seen[id] = true
		}
	}
	if cfg.MaxChars < 1 || cfg.MaxChars > 8 {
		return cfg, path, errors.New("maxChars 要在 1..8")
	}
	if _, err := cfg.Rules.world(); err != nil {
		return cfg, path, err
	}
	if _, _, err := cfg.Events.world(); err != nil {
		return cfg, path, err
	}
	if _, err := cfg.WorldBoss.world(); err != nil {
		return cfg, path, err
	}
	if _, err := cfg.PvpArena.world(); err != nil {
		return cfg, path, err
	}
	return cfg, path, nil
}

// backupSettings 回传实际用的备份目录 / 间隔 / 保留份数（0 用预设，间隔负数 = 停用）。
func (c Config) backupSettings() (dir string, every time.Duration, keep int) {
	dir = c.BackupDir
	if dir == "" {
		dir = filepath.Join(filepath.Dir(c.DB), "backups")
	}
	hours := c.BackupIntervalHours
	if hours == 0 {
		hours = 24
	}
	if hours > 0 {
		every = time.Duration(hours) * time.Hour
	}
	keep = c.BackupKeep
	if keep == 0 {
		keep = 7
	}
	return dir, every, keep
}
