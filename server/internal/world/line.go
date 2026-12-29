package world

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 線路開關（Admin 逐線開關 Server）：GM 可以暫時關閉指定線（例如只開一線），
// 關閉嘅線唔會出現喺登入選線清單，server 亦會拒絕 SelectLine / 入角色；
// 角色資料保留，重新開啟後照常入。設定存 kv，跨重啟保留；
// config enabledLines 只係第一次（kv 未有記錄）嘅初始狀態，之後以 GM 設定為準。
// 最後一條開啟中嘅線唔准關，避免 Admin 鎖自己出門口。

const lineEnabledKV = "line_enabled"

// LineCloseGrace 是關線後俾在線玩家存檔離開嘅寬限時間。
const LineCloseGrace = 10 * time.Second

// LineManager 管理全部線嘅開關狀態（鎖保護，跨線共用，同 SpeedManager 模式）。
type LineManager struct {
	mu      sync.Mutex
	db      store.Store // 可為 nil（測試）：只存記憶體
	log     *slog.Logger
	initial map[int]bool // config enabledLines；nil = 全部開啟
	saved   map[int]bool // kv 讀回嘅狀態（有記錄就覆寫 initial）
	enabled map[int]bool
	worlds  map[int]*World
	names   map[int]string
	timers  map[int]*time.Timer
	gen     map[int]int // 每次開關 +1，令舊嘅關線計時器失效
	grace   time.Duration
}

// NewLineManager 建立管理器並讀回 kv 入面 GM 之前設定嘅開關。
// initial 空（nil）= 全部線開啟；非空 = 只開列出嘅線（config enabledLines）。
func NewLineManager(db store.Store, log *slog.Logger, initial []int) *LineManager {
	m := &LineManager{db: db, log: log, enabled: map[int]bool{}, worlds: map[int]*World{},
		names: map[int]string{}, timers: map[int]*time.Timer{}, gen: map[int]int{}, grace: LineCloseGrace}
	if initial != nil {
		m.initial = map[int]bool{}
		for _, id := range initial {
			m.initial[id] = true
		}
	}
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s, err := db.GetKV(ctx, lineEnabledKV); err != nil {
			log.Error("讀取線路開關設定失敗（用 config 初始狀態）", "err", err)
		} else if s != "" {
			var raw map[string]bool
			if err := json.Unmarshal([]byte(s), &raw); err != nil {
				log.Error("線路開關設定資料有誤，忽略", "err", err)
			} else {
				m.saved = map[int]bool{}
				for k, v := range raw {
					if id, err := strconv.Atoi(k); err == nil && id > 0 {
						m.saved[id] = v
					}
				}
			}
		}
	}
	return m
}

// Register 把一條線登記入管理器（cmd/saserver 喺 Run 之前叫）。
func (m *LineManager) Register(id int, name string, w *World) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.worlds[id] = w
	m.names[id] = name
	w.LineID = id
	w.lines = m
	on := true
	if m.initial != nil {
		on = m.initial[id]
	}
	if m.saved != nil {
		if v, ok := m.saved[id]; ok {
			on = v
		}
	}
	m.enabled[id] = on
}

// Finalize 喺全部線登記完之後叫：萬一 config/kv 令全部線都關咗（例如線數改少咗），
// 強制開返編號最細嗰條，唔好成個服冇線入。
func (m *LineManager) Finalize() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.worlds) == 0 {
		return
	}
	for _, on := range m.enabled {
		if on {
			return
		}
	}
	ids := m.idsLocked()
	m.enabled[ids[0]] = true
	m.log.Warn("全部線路都關閉，強制開啟第一條", "line", ids[0])
	m.saveLocked()
}

// Enabled 回傳某線現時開唔開（未登記當關閉）。
func (m *LineManager) Enabled(id int) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.enabled[id]
}

// LineEnabled 是呢條線現時開唔開（冇管理器 = 開，單線測試用）。
func (w *World) LineEnabled() bool {
	if w.lines == nil || w.LineID == 0 {
		return true
	}
	return w.lines.Enabled(w.LineID)
}

func (m *LineManager) idsLocked() []int {
	ids := make([]int, 0, len(m.worlds))
	for id := range m.worlds {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// StatusText 列出全部線嘅開關狀態（GM /line status 用）。
func (m *LineManager) StatusText() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := m.idsLocked()
	if len(ids) == 0 {
		return "未有線路登記"
	}
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		state := "關閉"
		if m.enabled[id] {
			state = "開啟"
		}
		parts = append(parts, fmt.Sprintf("%d線%s %s", id, m.names[id], state))
	}
	return "線路：" + strings.Join(parts, "；")
}

// Set 開／關某條線。最後一條開啟中嘅線唔准關；線唔存在回 error。
// 關線：即刻公告該線在線玩家，寬限期後存檔並踢走（期間重新開啟就取消）。
// 回傳係咪真係改變咗狀態。
func (m *LineManager) Set(id int, on bool) (bool, error) {
	m.mu.Lock()
	w, ok := m.worlds[id]
	if !ok {
		m.mu.Unlock()
		return false, fmt.Errorf("沒有第 %d 線", id)
	}
	if m.enabled[id] == on {
		m.mu.Unlock()
		return false, nil
	}
	if !on {
		open := 0
		for _, v := range m.enabled {
			if v {
				open++
			}
		}
		if open <= 1 {
			m.mu.Unlock()
			return false, fmt.Errorf("最後一條開啟中的線路不能關閉（先開啟其他線）")
		}
	}
	m.enabled[id] = on
	m.gen[id]++
	gen := m.gen[id]
	if t := m.timers[id]; t != nil {
		t.Stop()
		delete(m.timers, id)
	}
	m.saveLocked()
	grace := m.grace
	m.mu.Unlock()

	if on {
		w.post(func() { w.announceLine("【公告】本線已重新開啟。") })
		return true, nil
	}
	w.post(func() {
		w.announceLine(fmt.Sprintf("【公告】本線將於 %d 秒後關閉，請先離開；角色資料會保留，可改到其他線繼續。", int(grace.Seconds())))
	})
	if grace <= 0 {
		w.post(func() { m.shutdownLine(id, gen) })
	} else {
		m.mu.Lock()
		// 計時器建立前可能已被重新開啟（gen 變咗）：唔好再排
		if m.gen[id] == gen && !m.enabled[id] {
			m.timers[id] = time.AfterFunc(grace, func() {
				w.post(func() { m.shutdownLine(id, gen) })
			})
		}
		m.mu.Unlock()
	}
	return true, nil
}

// shutdownLine 喺該線 world 協程執行：存檔後踢走全部在線玩家。
// gen 對唔上或線已重新開啟就唔做（寬限期內改主意）。
func (m *LineManager) shutdownLine(id, gen int) {
	m.mu.Lock()
	stale := m.gen[id] != gen || m.enabled[id]
	w := m.worlds[id]
	delete(m.timers, id)
	m.mu.Unlock()
	if stale || w == nil {
		return
	}
	n := 0
	for _, e := range w.players {
		if e.client == nil {
			continue
		}
		e.client.Send(&proto.ChatMsg{Channel: "world", Text: "【公告】本線已關閉，角色已存檔，請重新登入選擇其他線。", Color: 4})
		w.save(e)
		w.saveProgress(e)
		e.client.Kick("本线已关闭，请重新登录选择其他线路")
		n++
	}
	w.log.Info("線路已關閉，在線玩家已存檔踢走", "line", id, "players", n)
}

// announceLine 向本線全部在線玩家發公告（world 協程內叫）。
func (w *World) announceLine(text string) {
	msg := &proto.ChatMsg{Channel: "world", Text: text, Color: 4}
	for _, e := range w.players {
		if e.client != nil {
			e.client.Send(msg)
		}
	}
}

// saveLocked 把開關狀態寫入 kv（呼叫者持有 m.mu）。失敗只記 log。
func (m *LineManager) saveLocked() {
	if m.db == nil {
		return
	}
	raw := map[string]bool{}
	for id, on := range m.enabled {
		raw[strconv.Itoa(id)] = on
	}
	b, _ := json.Marshal(raw)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m.db.PutKV(ctx, lineEnabledKV, string(b)); err != nil {
		m.log.Error("保存線路開關設定失敗", "err", err)
	}
}

// gmLine 處理 /line 指令（gm.go 呼叫，審計由 gmCommand 包一層）：
//
//	/line              列出全部線開關
//	/line status       同上
//	/line <線> on|off  開／關指定線
func (w *World) gmLine(args []string) string {
	if w.lines == nil {
		return "線路開關管理器未啟用"
	}
	if len(args) == 0 || args[0] == "status" {
		return w.lines.StatusText()
	}
	if len(args) != 2 {
		return "用法：/line [status] 或 /line <線> on|off"
	}
	id, err := strconv.Atoi(args[0])
	if err != nil || id <= 0 {
		return "線要是數字，例如 /line 2 off"
	}
	var on bool
	switch strings.ToLower(args[1]) {
	case "on", "開", "开", "開啟", "开启":
		on = true
	case "off", "關", "关", "關閉", "关闭":
		on = false
	default:
		return "用法：/line <線> on|off"
	}
	changed, err := w.lines.Set(id, on)
	if err != nil {
		return err.Error()
	}
	state := "關閉"
	if on {
		state = "開啟"
	}
	if !changed {
		return fmt.Sprintf("%d線已經係%s狀態", id, state)
	}
	if on {
		return fmt.Sprintf("已開啟 %d線，玩家重新登入即可選擇", id)
	}
	return fmt.Sprintf("已關閉 %d線：登入清單唔再顯示，在線玩家 %d 秒後存檔踢走", id, int(LineCloseGrace.Seconds()))
}
