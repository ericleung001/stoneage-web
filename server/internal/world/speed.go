package world

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 移動／戰鬥速度控制（額外新功能）：每條線獨立一組倍率，GM 可即時調節，
// 唔使重登、唔使重啟；設定存 kv 表，跨重啟保留。
//
//   - 預設移動同戰鬥都係 1.5 倍（DefaultRules / config.yaml rules.walkSpeed、battleSpeed）
//   - GM 調節範圍：移動 0.5..3.0、戰鬥 0.5..10（256 加速器情懷，Leung 2026-12-30），超出即拒絕
//   - 移動：server 步頻令牌桶（takeStepToken）同 client 步長（EnterFloor.step /
//     SpeedUpdate.step）一齊按倍率縮放，server 權威，改唔到 client 都快唔過設定
//   - 戰鬥：演出速度經 BattleStart.speed 送 client；調節後下一場戰鬥生效，
//     進行中嗰場唔中途變速（回合時限同結算本來就唔受演出速度影響）
//   - SpeedManager 所有線共用一份（同 EventManager 模式）：GM 喺任何一條線
//     都可以睇／改全部線嘅速度

const (
	SpeedMin       = 0.5
	SpeedMax       = 3.0  // 移動速度上限
	BattleSpeedMax = 10.0 // 全服統一戰鬥演出速度上限
	AdminBattleSpeedMax = 256.0 // GM/admin 個人戰鬥演出速度上限（256 加速器，只限 GM 自己）
	// DefaultSpeed 是移動／戰鬥速度嘅預設倍率
	DefaultSpeed = 1.5
)

const lineSpeedsKV = "line_speeds"
const gmBattleSpeedsKV = "gm_battle_speeds" // GM 個人戰鬥速度（帳號小寫 -> 倍率）

// LineSpeed 係一條線嘅速度設定
type LineSpeed struct {
	Walk   float64 `json:"walk"`
	Battle float64 `json:"battle"`
}

// clampSpeed 移動倍率範圍；clampBattleSpeed 戰鬥倍率範圍（上限 10）。
// NaN／Inf 當唔合法回傳 ok=false
func clampSpeed(v float64) (float64, bool) { return clampSpeedMax(v, SpeedMax) }
func clampBattleSpeed(v float64) (float64, bool) {
	return clampSpeedMax(v, BattleSpeedMax)
}

// clampAdminBattleSpeed GM 個人戰鬥倍率範圍（0.5..256，只限 GM 自己）。
func clampAdminBattleSpeed(v float64) (float64, bool) {
	return clampSpeedMax(v, AdminBattleSpeedMax)
}
func clampSpeedMax(v, max float64) (float64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < SpeedMin || v > max {
		return 0, false
	}
	return v, true
}

// SpeedManager 管理全部線嘅速度設定（鎖保護，跨線共用）
type SpeedManager struct {
	mu      sync.Mutex
	db      store.Store // 可為 nil（測試）：只存記憶體
	log     *slog.Logger
	defWalk float64
	defBatt float64
	worlds  map[int]*World    // line ID → world
	names   map[int]string    // line ID → 線名
	speeds  map[int]LineSpeed // line ID → 已設定（冇 = 用預設）
	saved    map[int]LineSpeed  // kv 讀回、未 register 嘅線先留住
	personal map[string]float64 // GM 個人戰鬥速度（帳號小寫 -> 倍率，冇 = 跟全服）
}

// NewSpeedManager 建立管理器並讀回 kv 入面 GM 之前調過嘅速度。
// defWalk/defBatt 係 config 預設（rules.walkSpeed / battleSpeed），唔合法就用 DefaultSpeed。
func NewSpeedManager(db store.Store, log *slog.Logger, defWalk, defBatt float64) *SpeedManager {
	if _, ok := clampSpeed(defWalk); !ok {
		defWalk = DefaultSpeed
	}
	if _, ok := clampBattleSpeed(defBatt); !ok {
		defBatt = DefaultSpeed
	}
	m := &SpeedManager{db: db, log: log, defWalk: defWalk, defBatt: defBatt,
		worlds: map[int]*World{}, names: map[int]string{}, speeds: map[int]LineSpeed{}, saved: map[int]LineSpeed{}, personal: map[string]float64{}}
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s, err := db.GetKV(ctx, lineSpeedsKV); err != nil {
			log.Error("讀取線路速度設定失敗（用預設）", "err", err)
		} else if s != "" {
			var raw map[string]LineSpeed
			if err := json.Unmarshal([]byte(s), &raw); err != nil {
				log.Error("線路速度設定資料有誤，忽略", "err", err)
			} else {
				for k, v := range raw {
					id, err := strconv.Atoi(k)
					if err != nil || id <= 0 {
						continue
					}
					if _, ok := clampSpeed(v.Walk); !ok {
						v.Walk = defWalk
					}
					if _, ok := clampBattleSpeed(v.Battle); !ok {
						v.Battle = defBatt
					}
					m.saved[id] = v
				}
			}
		}
	}
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s, err := db.GetKV(ctx, gmBattleSpeedsKV); err == nil && s != "" {
			var raw map[string]float64
			if json.Unmarshal([]byte(s), &raw) == nil {
				for k, v := range raw {
					if _, ok := clampAdminBattleSpeed(v); ok {
						m.personal[strings.ToLower(k)] = v
					}
				}
			}
		}
	}
	return m
}

// PersonalBattleSpeed 回傳 GM 帳號嘅個人戰鬥速度（0 = 未設定，跟全服）。
func (m *SpeedManager) PersonalBattleSpeed(account string) float64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.personal[strings.ToLower(account)]
}

// SetPersonalBattleSpeed 設定 GM 個人戰鬥速度並持久化；v=0 清除（跟返全服）。
func (m *SpeedManager) SetPersonalBattleSpeed(account string, v float64) error {
	if v != 0 {
		if _, ok := clampAdminBattleSpeed(v); !ok {
			return fmt.Errorf("倍率要在 %g..%g（或 off 跟返全服）", SpeedMin, AdminBattleSpeedMax)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	key := strings.ToLower(account)
	if v == 0 {
		delete(m.personal, key)
	} else {
		m.personal[key] = v
	}
	if m.db != nil {
		b, _ := json.Marshal(m.personal)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := m.db.PutKV(ctx, gmBattleSpeedsKV, string(b)); err != nil {
			m.log.Error("儲存 GM 個人戰鬥速度失敗", "err", err)
		}
	}
	return nil
}

// Register 把一條線登記入管理器（cmd/saserver 喺 Run 之前叫）：
// 套用 kv 入面存過嘅速度，冇就用 config 預設。
func (m *SpeedManager) Register(id int, name string, w *World) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.worlds[id] = w
	m.names[id] = name
	w.LineID = id
	w.speeds = m
	sp := LineSpeed{Walk: m.defWalk, Battle: m.defBatt}
	if s, ok := m.saved[id]; ok {
		sp = s
		m.speeds[id] = s
	}
	// Run 未開始，直接寫 Rules 安全；之後所有改動經 world 協程（post）
	w.Rules.WalkSpeed = sp.Walk
	w.Rules.BattleSpeed = sp.Battle
}

// ShareSpeeds 讓呢條線共用速度管理器（單線測試用；正式由 Register 設定）
func (w *World) ShareSpeeds(m *SpeedManager) { w.speeds = m }

// speedOf 回傳某線現時速度（冇設定過就預設）
func (m *SpeedManager) speedOf(id int) LineSpeed {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.speeds[id]; ok {
		return s
	}
	return LineSpeed{Walk: m.defWalk, Battle: m.defBatt}
}

// lineIDs 回傳已登記嘅線 ID（排序）
func (m *SpeedManager) lineIDs() []int {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]int, 0, len(m.worlds))
	for id := range m.worlds {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// StatusText 列出全部線嘅速度（GM /speed status 用）
func (m *SpeedManager) StatusText() string {
	ids := m.lineIDs()
	if len(ids) == 0 {
		return "未有線路登記"
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		sp := m.speedOf(id)
		m.mu.Lock()
		name := m.names[id]
		m.mu.Unlock()
		parts = append(parts, fmt.Sprintf("%d線%s 移動%gx 戰鬥%gx", id, name, sp.Walk, sp.Battle))
	}
	return "速度：" + strings.Join(parts, "；")
}

// Set 設定某線（id>0）或全部線（id=0）嘅速度。kind: "walk"|"battle"|"both"。
// 回傳套用咗嘅線 ID 清單；倍率唔合法或線唔存在回傳 error。
// 套用經各線 world 協程（post，唔阻塞呼叫者），並廣播 SpeedUpdate 俾在線玩家。
func (m *SpeedManager) Set(id int, kind string, v float64) ([]int, error) {
	if kind != "walk" && kind != "battle" && kind != "both" {
		return nil, fmt.Errorf("種類要是 walk / battle / both")
	}
	// battle 可去到 10；walk/both 受移動上限 3 約束
	max := SpeedMax
	if kind == "battle" {
		max = BattleSpeedMax
	}
	if _, ok := clampSpeedMax(v, max); !ok {
		return nil, fmt.Errorf("倍率要在 %g..%g", SpeedMin, max)
	}
	m.mu.Lock()
	var ids []int
	if id == 0 {
		for i := range m.worlds {
			ids = append(ids, i)
		}
		slices.Sort(ids)
	} else if _, ok := m.worlds[id]; ok {
		ids = []int{id}
	}
	if len(ids) == 0 {
		m.mu.Unlock()
		return nil, fmt.Errorf("沒有第 %d 線", id)
	}
	type apply struct {
		w  *World
		sp LineSpeed
	}
	var applies []apply
	for _, i := range ids {
		sp := m.speeds[i]
		if _, ok := m.speeds[i]; !ok {
			sp = LineSpeed{Walk: m.defWalk, Battle: m.defBatt}
		}
		if kind == "walk" || kind == "both" {
			sp.Walk = v
		}
		if kind == "battle" || kind == "both" {
			sp.Battle = v
		}
		m.speeds[i] = sp
		applies = append(applies, apply{m.worlds[i], sp})
	}
	m.saveLocked()
	m.mu.Unlock()
	for _, a := range applies {
		sp := a.sp
		a.w.post(func() { a.w.applySpeed(sp) })
	}
	return ids, nil
}

// saveLocked 把全部已設定速度寫入 kv（呼叫者持有 m.mu）。失敗只記 log：
// 記憶體照常生效，只是撐不過重啟。
func (m *SpeedManager) saveLocked() {
	if m.db == nil {
		return
	}
	raw := map[string]LineSpeed{}
	for id, sp := range m.speeds {
		raw[strconv.Itoa(id)] = sp
	}
	b, _ := json.Marshal(raw)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m.db.PutKV(ctx, lineSpeedsKV, string(b)); err != nil {
		m.log.Error("保存線路速度設定失敗", "err", err)
	}
}

// applySpeed 喺 world 協程套用新速度並廣播俾本線在線玩家（唔使重登）。
// 移動即時生效（步頻令牌桶 + client 步長）；戰鬥下一場生效。
func (w *World) applySpeed(sp LineSpeed) {
	w.Rules.WalkSpeed = sp.Walk
	w.Rules.BattleSpeed = sp.Battle
	msg := &proto.SpeedUpdate{Step: w.clientStepMs(), BattleSpeed: w.battleSpeedPct()}
	for _, p := range w.players {
		if p.client != nil {
			p.client.Send(msg)
		}
	}
	w.log.Info("線路速度已更新", "line", w.LineID, "walk", sp.Walk, "battle", sp.Battle)
}

// gmSpeed 處理 /speed 指令（gm.go 呼叫，審計由 gmCommand 包一層）：
//
//	/speed                      列出全部線速度
//	/speed status               同上
//	/speed <線|all> <walk|battle|both> <倍率>
//	/speed <倍率>               本線移動+戰鬥一齊設
//
// 回傳回覆文字。
func (w *World) gmSpeed(args []string) string {
	if w.speeds == nil {
		// 冇管理器（單線測試）：直接改本線
		if len(args) == 0 || args[0] == "status" {
			return fmt.Sprintf("速度：本線 移動%gx 戰鬥%gx", w.walkSpeed(), float64(w.battleSpeedPct())/100)
		}
		return "速度管理器未啟用"
	}
	if len(args) == 0 || args[0] == "status" {
		return w.speeds.StatusText()
	}
	// /speed <倍率>：本線 both
	if len(args) == 1 {
		v, err := strconv.ParseFloat(args[0], 64)
		if err != nil {
			return "用法：/speed [status] 或 /speed <線|all> <walk|battle|both> <倍率：移動0.5..3 戰鬥0.5..10>"
		}
		ids, err := w.speeds.Set(w.LineID, "both", v)
		if err != nil {
			return err.Error()
		}
		return fmt.Sprintf("已設定 %v 線移動+戰鬥 %gx（移動即時、戰鬥下一場生效）", ids, v)
	}
	if len(args) != 3 {
		return "用法：/speed <線|all> <walk|battle|both> <倍率：移動0.5..3 戰鬥0.5..10>"
	}
	id := 0
	if args[0] != "all" {
		n, err := strconv.Atoi(args[0])
		if err != nil || n <= 0 {
			return "線要是數字或 all"
		}
		id = n
	}
	kind := strings.ToLower(args[1])
	switch kind {
	case "移動", "move":
		kind = "walk"
	case "戰鬥", "战斗":
		kind = "battle"
	case "全部", "both":
		kind = "both"
	}
	v, err := strconv.ParseFloat(args[2], 64)
	if err != nil {
		return "倍率要是數字（移動0.5..3、戰鬥0.5..10）"
	}
	ids, err := w.speeds.Set(id, kind, v)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("已設定 %v 線 %s %gx（移動即時、戰鬥下一場生效）", ids, kind, v)
}
