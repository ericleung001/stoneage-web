package world

import "time"

// Rules 是 config.yaml 的 rules 里可以调的游戏规则（cmd/saserver 在开机时设定，之后只读）。
// 预设值（DefaultRules）除了 ShareExp 都照原版。
type Rules struct {
	ExpRate       float64       // 战斗经验的倍率
	ShareExp      bool          // 户内共享：每户每个敌人只计一次；false 时尾刀或合击参与者各自结算
	DropRate      float64       // 战利品机率的倍率（原版是敌人资料里的千分比）
	EncounterRate float64       // 遇敌机率的倍率（0 不会遇敌）
	TurnTime      time.Duration // 每回合选指令的时间（原版 30 秒）
	LevelUpPoints int           // 人物每升一级的加点（原版 3）
	GroundItem    time.Duration // 丢在地上的道具多久消失（原版 20 秒）
	GroundPet     time.Duration // 丢在地上的宠物（原版 30 秒）
	GroundGold    time.Duration // 丢在地上的石币（原版 30 分钟）
	FamilyFee     int           // 成立家族的手续费
	// NoEscapeFloors 是 setup.cf 的 NOTESCAPE（_NOT_ESCAPE）：在这些楼层按逃跑会被"定身法"改成防御
	NoEscapeFloors []int
	// 世界频道（_THE_WORLD_SEND，setup.cf THEWORLDTRANS / THEWORLDLEVEL / THEWORLDSNED）：要几转、几级，
	// 每句扣多少声望（原版内部值，100 = 显示的 1 点）；两句之间至少隔 5 秒
	WorldTrans, WorldLevel, WorldFame int
	// 星球频道（_ALL_SERV_SEND，setup.cf ALLSERVTRANS / ALLSERVLEVEL / ALLSERVSEND）：跨线路广播，门槛写法同世界频道
	AllServTrans, AllServLevel, AllServFame int
	// BusStep 是长毛象巴士 / 加美航空每走一步的间隔（原版 NPC_BUS_LOOPTIME 200 ms）；客户端按这个节奏连续播走路动画，乘客跟着走
	BusStep time.Duration
	// VendorTax 是摆摊卖出时抽的税（百分比；setup.cf STREETVENDORPOINT 的第一项是石币摊位的税率，原版 0）
	VendorTax int
	// WalkSpeed 是玩家走路速度的倍数（1 = 原版、預設 1.5：服务端两步最少隔 MinStepGap、客户端一格 260 ms）；服务端的步频限制与客户端的步长都按它缩放；GM 可逐線調節（speed.go，0.5..3，存 kv）
	WalkSpeed float64
	// BattleSpeed 是额外新功能：战斗画面演出的速度倍数（1 = 原版、預設 1.5）。只影响客户端的演出（走过去、走回来、动作动画），GM 可逐線調節（speed.go）
	// 经 BattleStart.speed（百分比）送给客户端；回合时限与服务端的结算不受影响
	BattleSpeed float64
	// PetDeathLoss 是额外新功能：出战宠物在对敌人的战斗里倒下时扣掉的成长，单位是"升几级的成长"（每项基本状态扣 成长率 × 档次倍率中间值 × 这个数，
	// 再加上升级时平均分到的 2.5 点随机成长；不低于 1）；0 不扣（原版只扣忠诚度）。决斗（PvP）不算。
	PetDeathLoss float64
	// EnemyGuardRate 是敌人选"防御"的机会的倍率（额外新功能）：行动方针 gu 的权重乘上它，1 = 原版，0 = 敌人不防御；预设 0.5
	EnemyGuardRate float64
	// 离线挂机（offline.go，额外新功能）：玩家在遇敌区域明确开启、下线后才累积，上线一次领取。
	// OfflineEnabled 关掉后不能再开启（已开始计时的照样领取，不没收）；OfflineCapHours 是累积上限（小时），
	// 超过不算；OfflineRate 是效率倍率（0..1，预设 0.5 = 在线刷怪的一半）；OfflineMinMinutes 是最短
	// 累积分钟数，不到不给（防反复上下线）；OfflineMaxItems 是一次领取最多给几件道具。
	// 离线收益只乘 OfflineRate，不叠加 expRate / dropRate / 智慧之果等任何活动倍率（防倍率叠加刷爆经济）。
	OfflineEnabled    bool
	OfflineCapHours   int
	OfflineRate       float64
	OfflineMinMinutes int
	OfflineMaxItems   int
	// Rewards 是每日登入獎勵設定（rewards.go）：開關、重置時區（預設香港）、獎勵表
	Rewards RewardConfig
	// Starter 是新手包 + 陪練公仔設定（starter.go）：開關、內容、陪練上限/等級上限/強度
	Starter StarterConfig
	// Teleport 是傳送列表設定（teleport.go）：開關、費用、冷卻
	Teleport TeleportConfig
	// PetRank 是寵物排行榜設定（petrank.go）：開關、總戰力/騎乘五抗、單項百分比
	PetRank PetRankConfig
	// 捉寵調校（battle.CaptureConfig，額外新功能）：CaptureCharmFloor 計捉寵時魅力下限、
	// CaptureRateMultiplier 整體機率倍率（預設 1 = 原版）、CaptureHPFloor HP 項下限
	// （預設 -1e9 即唔設下限 = 原版；VPS 用 40 / 1.5 / -15）
	CaptureCharmFloor     int
	CaptureRateMultiplier float64
	CaptureHPFloor        float64
}

// StarterConfig 是新手包與陪練公仔（starter.go，額外新功能）。
// 每個角色一生領一次：新創角色首次上線派，已開角色補送同樣經台賬防重複。
type StarterConfig struct {
	Enabled      bool         // 關掉就不再派新手包（已領的不收回，公仔照樣可用）
	Gold         int          // 新手包石幣
	Items        []RewardItem // 新手包道具（陪練公仔另外必派，不用寫在這裡）
	RideBooks    []RewardItem // 常用騎乘書：新手包內派；已領新手包的舊角色另用台賬補派一次
	DollMax      int          // 同時最多幾名陪練（1..4，預設 4，隊伍上限5人填滿）
	DollLevelCap int          // 陪練等級上限（跟主人等級，預設 100；主人超過都停喺上限）
	DollTransCap int          // 陪練轉生上限（跟主人轉生，預設 0；即最多 0轉100級）
	DollScale    float64      // 陪練強度倍率（基本狀態點數倍率，預設 1）
}

// DefaultStarterConfig 是預設新手包：石幣 10000、小棍棒、粗雜的兜、粗雜的鎧、
// 耐久力回復藥×10、氣力回復藥×5、帶骨的肉×10、記憶的羽毛×1，外加陪練公仔。
func DefaultStarterConfig() StarterConfig {
	return StarterConfig{Enabled: true, Gold: 10000, DollMax: 4, DollLevelCap: 100, DollTransCap: 0, DollScale: 1,
		Items: []RewardItem{
			{ID: 100, Count: 1},   // 小棍棒
			{ID: 800, Count: 1},   // 粗雜的兜
			{ID: 1000, Count: 1},  // 粗雜的鎧
			{ID: 1501, Count: 10}, // 耐久力回復藥（體 200）
			{ID: 1510, Count: 5},  // 氣力回復藥（氣 20）
			{ID: 1236, Count: 10}, // 帶骨的肉（體 65）
			{ID: 1345, Count: 1},  // 記憶的羽毛（傳送回薩姆吉爾村）
		},
		// 前期常見、非莊園威望坐騎（item*.txt 的 RIDE_PET 參數已核對）。
		RideBooks: []RewardItem{
			{ID: 26004, Count: 1}, // 拉奇魯哥騎乘書 RIDE_PET3
			{ID: 26008, Count: 1}, // 朵拉比斯騎乘書 RIDE_PET2
			{ID: 26003, Count: 1}, // 瑪恩摩洛斯騎乘書 RIDE_PET1
			{ID: 26005, Count: 1}, // 卡達魯卡斯騎乘書 RIDE_PET5
			{ID: 26006, Count: 1}, // 藍人龍騎乘書 RIDE_PET4
			{ID: 26007, Count: 1}, // 卡卡金寶騎乘書 RIDE_PET6
			{ID: 26010, Count: 1}, // 姆伊騎乘書 RIDE_PET20
			{ID: 26013, Count: 1}, // 奇寶騎乘書 RIDE_PET24
		}}
}

// PetRankConfig 是寵物排行榜（petrank.go，額外新功能）嘅加成設定。
// TotalResist/RideResist/StatPct 都係 [第1, 第2, 第3] 名嘅值：
// 總戰力頭三名出戰時五抗（毒/眠/石/醉/亂，唔包麻痹）各加 TotalResist 點；
// 騎住總戰力頭三名時主人五抗各加 RideResist 點（原構想嘅 % 一律當抗性點數，唔係百分比）；
// 單項（攻/防/敏）頭三名該項加 StatPct%，同總戰力加成疊加。
type PetRankConfig struct {
	Enabled     bool
	TotalResist [3]int
	RideResist  [3]int
	StatPct     [3]int
}

func DefaultPetRankConfig() PetRankConfig {
	return PetRankConfig{Enabled: true, TotalResist: [3]int{15, 10, 5}, RideResist: [3]int{15, 10, 5}, StatPct: [3]int{5, 3, 2}}
}

// DefaultRules 是原版的规则，另外经验共享预设开着。
func DefaultRules() Rules {
	return Rules{ExpRate: 1, ShareExp: true, DropRate: 1, EncounterRate: 1, TurnTime: TurnTime, LevelUpPoints: LevelUpPoints,
		GroundItem: itemDeleteTime, GroundPet: petDeleteTime, GroundGold: goldDeleteTime, FamilyFee: fmFee,
		NoEscapeFloors: []int{12345, 142, 40001, 40002, 40003, 40004, 40005, 40006, 40007, 40008, 40009, 40010, 8252, 8253, 8254, 8256},
		WorldTrans:     5, WorldLevel: MaxLevel, WorldFame: 1, AllServTrans: 5, AllServLevel: MaxLevel, AllServFame: 1, BusStep: busLoopTime, WalkSpeed: DefaultSpeed, BattleSpeed: DefaultSpeed, EnemyGuardRate: 0.5,
		OfflineEnabled: true, OfflineCapHours: 8, OfflineRate: 0.5, OfflineMinMinutes: 10, OfflineMaxItems: 12, Rewards: DefaultRewardConfig(), Starter: DefaultStarterConfig(), Teleport: DefaultTeleportConfig(), PetRank: DefaultPetRankConfig(), CaptureRateMultiplier: 1, CaptureHPFloor: -1e9}
}

// scaleExp 乘上经验倍率（至少 1，打倒了就有经验）。战斗结算走 World.scaleExp（activity.go），
// 它把活动倍率乘进 ExpRate 再用这里的算法；这里的 ExpRate 是合成后的总倍率。
func (r Rules) scaleExp(exp int) int {
	if exp <= 0 || r.ExpRate == 1 {
		return exp
	}
	return max(1, int(float64(exp)*r.ExpRate))
}
