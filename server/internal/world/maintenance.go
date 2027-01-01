package world

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// 維護模式（GM menu /maintenance）：全服共用一份狀態，存 kv 跨重啟保留。
// 開啟後：
//   - 登入頁公告第一頁長顯示維護公告（cmd/saserver announceHandler 即時注入），直到重新開放。
//   - 遊戲內頂部長顯示維護橫額（MaintenanceState），直到重新開放。
//   - 非 GM 新登入／入角色被擋並收到維護文字；GM/admin 照常入內測試。
//   - 已在線非 GM 先倒數，之後存檔踢走；倒數期間重新開放就取消踢人。
// 開關／改字即時生效，唔使重啟。

const maintenanceKV = "maintenance_mode"

// MaintenanceGrace 是開啟維護後俾在線非 GM 存檔離開嘅倒數。
const MaintenanceGrace = 30 * time.Second

const DefaultMaintenanceText = "伺服器維護中，請稍後再登入。"

// MaintenanceState 是維護模式現時狀態（登入封鎖、公告注入、遊戲橫額共用）。
type MaintenanceState struct {
	Enabled bool   `json:"enabled"`
	Text    string `json:"text"`
}

// MaintenanceManager 管理維護模式（鎖保護，跨線共用，同 LineManager 模式）。
type MaintenanceManager struct {
	mu     sync.Mutex
	db     store.Store // 可為 nil（測試）：只存記憶體
	log    *slog.Logger
	state  MaintenanceState
	worlds []*World
	timer  *time.Timer
	warn   *time.Timer
	gen    int // 每次開關 +1，令舊倒數計時器失效
	grace  time.Duration
}

// NewMaintenanceManager 建立管理器並讀回 kv 入面之前嘅維護狀態／公告文字。
func NewMaintenanceManager(db store.Store, log *slog.Logger) *MaintenanceManager {
	m := &MaintenanceManager{db: db, log: log, grace: MaintenanceGrace,
		state: MaintenanceState{Text: DefaultMaintenanceText}}
	if db != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s, err := db.GetKV(ctx, maintenanceKV); err != nil {
			log.Error("讀取維護模式設定失敗（用預設關閉）", "err", err)
		} else if s != "" {
			var st MaintenanceState
			if err := json.Unmarshal([]byte(s), &st); err != nil {
				log.Error("維護模式設定資料有誤，忽略", "err", err)
			} else {
				m.state = st
				if cleanMaintenanceText(m.state.Text) == "" {
					m.state.Text = DefaultMaintenanceText
				} else {
					m.state.Text = cleanMaintenanceText(m.state.Text)
				}
			}
		}
	}
	return m
}

// Register 把一條線登記入管理器（cmd/saserver 喺 Run 之前叫）。
func (m *MaintenanceManager) Register(w *World) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.worlds = append(m.worlds, w)
	w.maintenance = m
}

// State 回傳現時維護狀態。
func (m *MaintenanceManager) State() MaintenanceState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state
}

// MaintenanceState 是呢條線現時維護狀態（冇管理器 = 關閉，單線測試用）。
func (w *World) MaintenanceState() MaintenanceState {
	if w.maintenance == nil {
		return MaintenanceState{Text: DefaultMaintenanceText}
	}
	return w.maintenance.State()
}

func cleanMaintenanceText(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200])
	}
	return strings.TrimSpace(s)
}

// SetText 設定維護公告文字（GM menu 可改；開住維護改即時更新登入頁同遊戲橫額，
// 關住改就存低俾下次維護用）。空字串回復預設文字。
func (m *MaintenanceManager) SetText(text string) (bool, error) {
	text = cleanMaintenanceText(text)
	if text == "" {
		text = DefaultMaintenanceText
	}
	m.mu.Lock()
	if m.state.Text == text {
		m.mu.Unlock()
		return false, nil
	}
	m.state.Text = text
	m.saveLocked()
	st := m.state
	worlds := append([]*World(nil), m.worlds...)
	m.mu.Unlock()
	if st.Enabled {
		for _, w := range worlds {
			w.post(func() { w.broadcastMaintenance(st, "【維護公告】"+st.Text) })
		}
	}
	return true, nil
}

// Set 開／關維護模式。回傳係咪真係改變咗狀態。
func (m *MaintenanceManager) Set(on bool) (bool, error) {
	m.mu.Lock()
	if m.state.Enabled == on {
		m.mu.Unlock()
		return false, nil
	}
	m.state.Enabled = on
	m.gen++
	gen := m.gen
	if m.timer != nil {
		m.timer.Stop()
		m.timer = nil
	}
	if m.warn != nil {
		m.warn.Stop()
		m.warn = nil
	}
	m.saveLocked()
	st := m.state
	grace := m.grace
	worlds := append([]*World(nil), m.worlds...)
	m.mu.Unlock()

	if !on {
		for _, w := range worlds {
			w.post(func() { w.broadcastMaintenance(st, "【公告】維護完成，伺服器已重新開放。") })
		}
		return true, nil
	}
	secs := int(grace.Seconds())
	for _, w := range worlds {
		w.post(func() {
			w.broadcastMaintenance(st, fmt.Sprintf("【維護公告】%s 非管理員將於 %d 秒後存檔離線。", st.Text, secs))
		})
	}
	if grace <= 0 {
		for _, w := range worlds {
			w.post(func() { m.kickNonGM(w, gen) })
		}
		return true, nil
	}
	m.mu.Lock()
	if m.gen == gen && m.state.Enabled {
		if grace > 10*time.Second {
			m.warn = time.AfterFunc(grace-10*time.Second, func() {
				for _, w := range worlds {
					w.post(func() { m.warnNonGM(w, gen) })
				}
			})
		}
		m.timer = time.AfterFunc(grace, func() {
			for _, w := range worlds {
				w.post(func() { m.kickNonGM(w, gen) })
			}
		})
	}
	m.mu.Unlock()
	return true, nil
}

func (m *MaintenanceManager) current(gen int) (MaintenanceState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state, m.gen == gen && m.state.Enabled
}

func (m *MaintenanceManager) warnNonGM(w *World, gen int) {
	st, ok := m.current(gen)
	if !ok {
		return
	}
	w.broadcastMaintenance(st, "【維護公告】"+st.Text+" 非管理員將於 10 秒後存檔離線。")
}

// kickNonGM 喺 world 協程執行：存檔後踢走非 GM，GM 留低測試。
func (m *MaintenanceManager) kickNonGM(w *World, gen int) {
	st, ok := m.current(gen)
	if !ok {
		return
	}
	n := 0
	for _, e := range w.players {
		if e.client == nil || e.gm || e.companionOf != nil {
			continue
		}
		e.client.Send(&proto.ChatMsg{Channel: "world", Text: "【維護公告】" + st.Text + " 角色已存檔，請稍後再登入。", Color: 4})
		w.save(e)
		w.saveProgress(e)
		e.client.Kick("維護中：" + st.Text)
		n++
	}
	if n > 0 {
		w.log.Info("維護模式已存檔踢走非 GM 玩家", "players", n)
	}
}

// broadcastMaintenance 向本線全部在線玩家送維護狀態（遊戲內長橫額）同公告訊息。
func (w *World) broadcastMaintenance(st MaintenanceState, text string) {
	msg := &proto.MaintenanceState{Enabled: st.Enabled, Text: st.Text}
	cm := &proto.ChatMsg{Channel: "world", Text: text, Color: 4}
	for _, e := range w.players {
		if e.client == nil || e.companionOf != nil {
			continue
		}
		e.client.Send(msg)
		if text != "" {
			e.client.Send(cm)
		}
	}
}

func (m *MaintenanceManager) saveLocked() {
	if m.db == nil {
		return
	}
	b, _ := json.Marshal(m.state)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m.db.PutKV(ctx, maintenanceKV, string(b)); err != nil {
		m.log.Error("保存維護模式設定失敗", "err", err)
	}
}

// StatusText 列出維護狀態同公告文字（GM /maintenance status 用）。
func (m *MaintenanceManager) StatusText() string {
	st := m.State()
	state := "關閉（已開放）"
	if st.Enabled {
		state = "開啟（維護中，非 GM 唔入得）"
	}
	return fmt.Sprintf("維護模式：%s；公告：「%s」", state, st.Text)
}

// gmMaintenance 處理 /maintenance 指令（gm.go 呼叫，審計由 gmCommand 包一層）：
//
//	/maintenance              睇狀態
//	/maintenance status       同上
//	/maintenance on|off       開／關維護（即時生效，唔使重啟）
//	/maintenance text <內容>  設定維護公告文字（登入頁＋遊戲內長顯示，直到重新開放）
func (w *World) gmMaintenance(args []string, raw string) string {
	if w.maintenance == nil {
		return "維護模式管理器未啟用"
	}
	if len(args) == 0 || args[0] == "status" {
		return w.maintenance.StatusText()
	}
	switch strings.ToLower(args[0]) {
	case "on", "開", "开", "開啟", "开启":
		changed, err := w.maintenance.Set(true)
		if err != nil {
			return err.Error()
		}
		if !changed {
			return "維護模式已經開住：" + w.maintenance.State().Text
		}
		return fmt.Sprintf("已開啟維護模式：登入頁同遊戲內長顯示公告，非 GM 新登入被擋、在線非 GM %d 秒後存檔踢走，GM 可入內測試；公告：「%s」",
			int(MaintenanceGrace.Seconds()), w.maintenance.State().Text)
	case "off", "關", "关", "關閉", "关闭", "reopen":
		changed, err := w.maintenance.Set(false)
		if err != nil {
			return err.Error()
		}
		if !changed {
			return "維護模式已經關閉（伺服器開放中）"
		}
		return "已關閉維護模式，伺服器重新開放，登入頁同遊戲內維護公告已移除"
	case "text", "公告":
		// raw 是成句指令，公告內容可以有空格：拎走 /maintenance 同 text 之後嘅部分
		rest := strings.TrimSpace(raw)
		rest = strings.TrimSpace(strings.TrimPrefix(rest, "/maintenance"))
		rest = strings.TrimSpace(strings.TrimPrefix(rest, args[0]))
		if utf8.RuneCountInString(rest) > 200 {
			return "維護公告最多 200 字"
		}
		changed, err := w.maintenance.SetText(rest)
		if err != nil {
			return err.Error()
		}
		st := w.maintenance.State()
		if !changed {
			return "維護公告冇變：「" + st.Text + "」"
		}
		if st.Enabled {
			return "維護公告已更新，登入頁同遊戲內即時顯示：「" + st.Text + "」"
		}
		return "維護公告已設定，下次開維護時登入頁同遊戲內長顯示：「" + st.Text + "」"
	default:
		return "用法：/maintenance [status|on|off] 或 /maintenance text <公告內容>"
	}
}
