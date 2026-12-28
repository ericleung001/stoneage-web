package world

// 限时活动框架（config.yaml 的 events）：排程时段（每日 / 每周、指定时区）内，
// 战斗经验与战利品机率在 rules 的基础倍率（expRate / dropRate）之上再乘活动倍率；
// 多个活动同时进行时倍率相乘。开始 / 结束时向所有线路广播公告。
//
// 与 events.go 的任务旗标（原版 eventflag）无关：那是角色的任务进度，这是全服活动。
// GM 指令共用 /event：/event list|start|stop|status 是活动，/event 编号 [done|now|clear]
// 维持原任务旗标行为（gm.go 分派）。
//
// 状态的来源（服务端权威，客户端不参与计算）：
//   - 排程活动的状态只由服务端时钟与 config 推导，重启后自动重算，不需要存档；
//   - GM 手动 start / stop 的覆写（override）存进 kv 表（key "event_overrides"），
//     重启后读回，未到期的覆写继续生效，到期的自动清除。
//
// 经验倍率在战斗结算（击杀经验入账）时按当下状态计算；掉落倍率在敌人产生
// （开战）时决定其携带道具，所以活动在战斗中途开始 / 结束，掉落以下一场为准。

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	// 内嵌时区资料：events.timezone（预设 Asia/Hong_Kong）在没有系统 tzdata 的
	// 环境（精简容器、Windows）也要能载入
	_ "time/tzdata"

	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// EventDef 是一个限时活动的定义（config.yaml events.list 的一项，cmd/saserver 解析后传入）。
type EventDef struct {
	ID   string // 唯一编号（小写英数、-、_），GM 指令用它指名
	Name string // 显示名（公告与状态列表用）
	// Days 是星期几开（空 = 每天）。跨夜时段以开始那天的星期为准：
	// 例如 sat 23:00–01:00 是星期六晚上开始、星期日凌晨结束。
	Days     []time.Weekday
	StartMin int // 开始时间：当地午夜起算的分钟数（0..1439）
	EndMin   int // 结束时间：同上（1..1440，1440 = 24:00）；EndMin <= StartMin 表示跨夜到次日
	// ExpMult / DropMult 是活动倍率，叠在 rules.expRate / rules.dropRate 之上相乘；
	// 0 当作 1（没写就是不加倍），上限见 validateEventDefs。
	ExpMult  float64
	DropMult float64
	// AnnounceStart / AnnounceEnd 是自定义公告正文（空 = 用预设文案）；
	// 广播时一律加上「【活动】」前缀。
	AnnounceStart string
	AnnounceEnd   string
}

func (d *EventDef) expMult() float64 {
	if d.ExpMult == 0 {
		return 1
	}
	return d.ExpMult
}

func (d *EventDef) dropMult() float64 {
	if d.DropMult == 0 {
		return 1
	}
	return d.DropMult
}

var eventIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)

// maxEventMult 是单个活动倍率的上限（防 config 打错一个零把经济冲垮；
// 基础倍率 rules.expRate / dropRate 本身没有上限，营运方自己负责）。
const maxEventMult = 100

// ValidateEventDefs 检查活动定义是否合法（cmd/saserver 读 config 时调用，写错拒绝启动）。
func ValidateEventDefs(defs []EventDef) error {
	seen := map[string]bool{}
	for i := range defs {
		d := &defs[i]
		switch {
		case !eventIDRe.MatchString(d.ID):
			return fmt.Errorf("events.list[%d]：id %q 要是小写英数、- 或 _（例如 weekend-exp）", i, d.ID)
		case seen[d.ID]:
			return fmt.Errorf("events：id %q 重复", d.ID)
		case strings.TrimSpace(d.Name) == "":
			return fmt.Errorf("events：%s 要有 name", d.ID)
		case d.StartMin < 0 || d.StartMin > 1439:
			return fmt.Errorf("events：%s 的 start 不对（00:00..23:59）", d.ID)
		case d.EndMin < 1 || d.EndMin > 1440:
			return fmt.Errorf("events：%s 的 end 不对（00:01..24:00）", d.ID)
		case d.StartMin == d.EndMin:
			return fmt.Errorf("events：%s 的 start 与 end 相同；全天请写 00:00–24:00", d.ID)
		case d.ExpMult < 0 || d.ExpMult > maxEventMult || d.DropMult < 0 || d.DropMult > maxEventMult:
			return fmt.Errorf("events：%s 的 expMult / dropMult 要在 0..%d（0 或没写 = 1 倍）", d.ID, maxEventMult)
		}
		seen[d.ID] = true
		for _, wd := range d.Days {
			if wd < time.Sunday || wd > time.Saturday {
				return fmt.Errorf("events：%s 的 days 不对", d.ID)
			}
		}
	}
	return nil
}

// ParseClock 解析 config 的 "20:00" 式时间（end 可写 "24:00"），回传午夜起算的分钟数。
func ParseClock(s string, allow24 bool) (int, error) {
	h, m, ok := strings.Cut(strings.TrimSpace(s), ":")
	if !ok {
		return 0, fmt.Errorf("时间 %q 要写成 HH:MM（例如 20:00）", s)
	}
	hh, err1 := strconv.Atoi(h)
	mm, err2 := strconv.Atoi(m)
	if err1 != nil || err2 != nil || mm < 0 || mm > 59 || hh < 0 || hh > 24 ||
		(hh == 24 && (mm != 0 || !allow24)) {
		return 0, fmt.Errorf("时间 %q 不对（HH:MM%s）", s, map[bool]string{true: "，end 可写 24:00", false: ""}[allow24])
	}
	return hh*60 + mm, nil
}

var weekdayNames = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
	"sunday": time.Sunday, "monday": time.Monday, "tuesday": time.Tuesday, "wednesday": time.Wednesday,
	"thursday": time.Thursday, "friday": time.Friday, "saturday": time.Saturday,
}

// ParseWeekday 解析 config days 的一项（mon..sun，不分大小写）。
func ParseWeekday(s string) (time.Weekday, error) {
	if wd, ok := weekdayNames[strings.ToLower(strings.TrimSpace(s))]; ok {
		return wd, nil
	}
	return 0, fmt.Errorf("days 的 %q 不对（要 mon/tue/wed/thu/fri/sat/sun）", s)
}

func (d *EventDef) onDay(wd time.Weekday) bool {
	if len(d.Days) == 0 {
		return true
	}
	for _, x := range d.Days {
		if x == wd {
			return true
		}
	}
	return false
}

// windowOn 回传以 date（当地日期）为开始日的时段 [start, end)；那天不开回传零值。
// 用 time.Date 而不是加 Duration，夏令时切换日也不会漂移（香港没有夏令时）。
func (d *EventDef) windowOn(date time.Time, loc *time.Location) (start, end time.Time, ok bool) {
	y, mo, da := date.In(loc).Date()
	if !d.onDay(time.Date(y, mo, da, 0, 0, 0, 0, loc).Weekday()) {
		return time.Time{}, time.Time{}, false
	}
	start = time.Date(y, mo, da, d.StartMin/60, d.StartMin%60, 0, 0, loc)
	ey, emo, eda := y, mo, da
	if d.EndMin <= d.StartMin { // 跨夜：结束在次日
		ey, emo, eda = time.Date(y, mo, da+1, 0, 0, 0, 0, loc).Date()
	}
	end = time.Date(ey, emo, eda, d.EndMin/60, d.EndMin%60, 0, 0, loc)
	return start, end, true
}

// scheduledAt 回传 t 是否落在排程时段内，以及该时段的起讫（不在时段内起讫为零值）。
// 跨夜时段的后半在次日凌晨，所以要连前一天的时段一起看。
func (d *EventDef) scheduledAt(t time.Time, loc *time.Location) (start, end time.Time, active bool) {
	lt := t.In(loc)
	for _, back := range []int{0, 1} {
		s, e, ok := d.windowOn(lt.AddDate(0, 0, -back), loc)
		if ok && !t.Before(s) && t.Before(e) {
			return s, e, true
		}
	}
	return time.Time{}, time.Time{}, false
}

// nextWindow 回传 t 之后（或正在进行中）的下一个排程时段起讫。
func (d *EventDef) nextWindow(t time.Time, loc *time.Location) (start, end time.Time) {
	if s, e, active := d.scheduledAt(t, loc); active {
		return s, e
	}
	lt := t.In(loc)
	for i := 0; i <= 8; i++ { // 每周至少开一天，8 天内必有下一个
		if s, e, ok := d.windowOn(lt.AddDate(0, 0, i), loc); ok && e.After(t) {
			return s, e
		}
	}
	return time.Time{}, time.Time{}
}

// eventOverride 是 GM 手动 start / stop 的覆写：Until 之前强制开（on）或关（off），
// 到期自动回到排程。持久化在 kv 表，重启后继续生效。
type eventOverride struct {
	Mode  string `json:"mode"`  // "on" / "off"
	Until int64  `json:"until"` // Unix 秒
	By    string `json:"by"`    // GM 账号名
	At    int64  `json:"at"`    // 设定时间（Unix 秒）
}

const eventOverridesKV = "event_overrides"

// EventManager 是所有线路共用的活动状态（跟 Families 一样一份、锁保护）：
// 定义来自 config（开机后只读），覆写来自 GM 指令并持久化，
// 公告转换由任一线路的 tick 侦测、只广播一次。
type EventManager struct {
	mu        sync.Mutex
	defs      []EventDef
	byID      map[string]*EventDef
	loc       *time.Location
	db        store.Store // 可为 nil（测试）：覆写只存记忆体
	log       *slog.Logger
	overrides map[string]eventOverride
	// announced 是上次 tick 时各活动的生效状态，用来侦测开始 / 结束转换；
	// nil 表示还没建立基准（开机后第一次 tick 只记状态、不广播，
	// 免得重启时对刚上线的人重发「活动开始」；他们上线时会收到进行中提示）
	announced map[string]bool
}

// NewEventManager 建立活动管理器并读回未到期的 GM 覆写。defs 须先经 ValidateEventDefs。
func NewEventManager(defs []EventDef, loc *time.Location, db store.Store, log *slog.Logger) *EventManager {
	if loc == nil {
		loc = time.UTC
	}
	m := &EventManager{defs: defs, byID: map[string]*EventDef{}, loc: loc, db: db, log: log,
		overrides: map[string]eventOverride{}}
	for i := range m.defs {
		m.byID[m.defs[i].ID] = &m.defs[i]
	}
	if db != nil && len(defs) > 0 {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if s, err := db.GetKV(ctx, eventOverridesKV); err != nil {
			log.Error("读取活动覆写失败（GM 手动状态可能遗失）", "err", err)
		} else if s != "" {
			var saved map[string]eventOverride
			if err := json.Unmarshal([]byte(s), &saved); err != nil {
				log.Error("活动覆写资料有误，忽略", "err", err)
			} else {
				now := time.Now().Unix()
				for id, ov := range saved {
					if m.byID[id] != nil && ov.Until > now && (ov.Mode == "on" || ov.Mode == "off") {
						m.overrides[id] = ov
					}
				}
			}
		}
	}
	return m
}

// saveLocked 把覆写写进 kv（呼叫者须持有 m.mu）。写失败只记日志：
// 记忆体状态照常生效，只是这次覆写撑不过重启。
func (m *EventManager) saveLocked() {
	if m.db == nil {
		return
	}
	b, _ := json.Marshal(m.overrides)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := m.db.PutKV(ctx, eventOverridesKV, string(b)); err != nil {
		m.log.Error("保存活动覆写失败", "err", err)
	}
}

// eventState 是某活动在某时刻的完整状态（状态列表、公告、倍率计算共用）。
type eventState struct {
	def       *EventDef
	active    bool      // 生效中（排程或 GM 覆写）
	scheduled bool      // 排程时段内
	override  string    // "" / "on" / "off"（未到期的 GM 覆写）
	until     time.Time // 生效中（或被停用）到什么时候；未开始时为零值
	nextStart time.Time // 下一个排程时段的开始（未开始时用）
}

// stateLocked 计算 d 在 now 的状态；顺手清掉到期的覆写（回传是否有清除，
// 让呼叫者决定要不要存档）。
func (m *EventManager) stateLocked(d *EventDef, now time.Time) (st eventState, pruned bool) {
	st.def = d
	_, schedEnd, scheduled := d.scheduledAt(now, m.loc)
	st.scheduled = scheduled
	if ov, ok := m.overrides[d.ID]; ok {
		if ov.Until > now.Unix() {
			st.override = ov.Mode
			st.until = time.Unix(ov.Until, 0).In(m.loc)
			st.active = ov.Mode == "on"
			if !st.active {
				st.nextStart, _ = d.nextWindow(st.until, m.loc)
			}
			return st, false
		}
		delete(m.overrides, d.ID)
		pruned = true
	}
	st.active = scheduled
	if scheduled {
		st.until = schedEnd
	} else {
		st.nextStart, _ = d.nextWindow(now, m.loc)
	}
	return st, pruned
}

// states 回传全部活动在 now 的状态（config 顺序）。
func (m *EventManager) states(now time.Time) []eventState {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]eventState, 0, len(m.defs))
	pruned := false
	for i := range m.defs {
		st, p := m.stateLocked(&m.defs[i], now)
		pruned = pruned || p
		out = append(out, st)
	}
	if pruned {
		m.saveLocked()
	}
	return out
}

// multipliers 回传 now 生效中的活动倍率乘积（经验、掉落各一份；没有活动时 1, 1）。
func (m *EventManager) multipliers(now time.Time) (exp, drop float64) {
	exp, drop = 1, 1
	for _, st := range m.states(now) {
		if st.active {
			exp *= st.def.expMult()
			drop *= st.def.dropMult()
		}
	}
	return exp, drop
}

// transition 是一次开始 / 结束转换（tick 侦测到、待广播）。
type eventTransition struct {
	st      eventState
	started bool
}

// tick 比对 now 的生效状态与上次记录，回传要广播的转换。
// 第一次调用只建立基准、不回传转换（见 announced 注释）。
func (m *EventManager) tick(now time.Time) []eventTransition {
	states := m.states(now)
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.announced == nil {
		m.announced = map[string]bool{}
		for _, st := range states {
			m.announced[st.def.ID] = st.active
		}
		return nil
	}
	var out []eventTransition
	for _, st := range states {
		if m.announced[st.def.ID] != st.active {
			m.announced[st.def.ID] = st.active
			out = append(out, eventTransition{st: st, started: st.active})
		}
	}
	return out
}

// gmStart / gmStop 执行 GM 手动开关，回传给 GM 的一句话与要广播的转换（nil = 不广播）。
// 语义：
//   - start：排程进行中但被手动停用 → 解除停用、回到排程；排程进行中 → 已在进行，
//     不加覆写（照排程结束）；未开始 → 手动开启 minutes 分钟（覆写 on）。
//   - stop：未生效 → 本来就没开；排程进行中 → 手动停用到本时段结束（覆写 off）；
//     只有手动开启 → 解除覆写，回到排程（未开始）。
func (m *EventManager) gmStart(id string, minutes int, by string, now time.Time) (string, *eventTransition) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.byID[id]
	if d == nil {
		return fmt.Sprintf("没有编号 %q 的活动（/event list 看清单）", id), nil
	}
	st, pruned := m.stateLocked(d, now)
	if pruned {
		defer m.saveLocked()
	}
	switch {
	case st.active && st.override == "":
		return fmt.Sprintf("活动「%s」已在进行中（排程，至 %s），不用手动开", d.Name, fmtTime(st.until)), nil
	case st.active && st.override == "on":
		// 已手动开启：这次 start 视为延长
		until := now.Add(time.Duration(minutes) * time.Minute)
		m.overrides[id] = eventOverride{Mode: "on", Until: until.Unix(), By: by, At: now.Unix()}
		m.saveLocked()
		return fmt.Sprintf("活动「%s」手动进行中，延长至 %s", d.Name, fmtTime(until.In(m.loc))), nil
	case st.scheduled && st.override == "off":
		delete(m.overrides, id)
		m.saveLocked()
		m.markAnnounced(id, true)
		st2, _ := m.stateLocked(d, now)
		return fmt.Sprintf("活动「%s」恢复排程（至 %s）", d.Name, fmtTime(st2.until)),
			&eventTransition{st: st2, started: true}
	default:
		until := now.Add(time.Duration(minutes) * time.Minute)
		m.overrides[id] = eventOverride{Mode: "on", Until: until.Unix(), By: by, At: now.Unix()}
		m.saveLocked()
		m.markAnnounced(id, true)
		st2, _ := m.stateLocked(d, now)
		return fmt.Sprintf("活动「%s」已手动开启，至 %s", d.Name, fmtTime(until.In(m.loc))),
			&eventTransition{st: st2, started: true}
	}
}

func (m *EventManager) gmStop(id, by string, now time.Time) (string, *eventTransition) {
	m.mu.Lock()
	defer m.mu.Unlock()
	d := m.byID[id]
	if d == nil {
		return fmt.Sprintf("没有编号 %q 的活动（/event list 看清单）", id), nil
	}
	st, pruned := m.stateLocked(d, now)
	if pruned {
		defer m.saveLocked()
	}
	switch {
	case !st.active && st.override == "off":
		return fmt.Sprintf("活动「%s」已被手动停用（至 %s）", d.Name, fmtTime(st.until)), nil
	case !st.active:
		return fmt.Sprintf("活动「%s」本来就未开始（下次 %s）", d.Name, fmtTime(st.nextStart)), nil
	case st.scheduled:
		_, schedEnd, _ := d.scheduledAt(now, m.loc)
		m.overrides[id] = eventOverride{Mode: "off", Until: schedEnd.Unix(), By: by, At: now.Unix()}
		m.saveLocked()
		m.markAnnounced(id, false)
		st2, _ := m.stateLocked(d, now)
		return fmt.Sprintf("活动「%s」已手动停用，本时段（至 %s）不再开启", d.Name, fmtTime(schedEnd)),
			&eventTransition{st: st2, started: false}
	default: // 只有手动开启，排程未到
		delete(m.overrides, id)
		m.saveLocked()
		m.markAnnounced(id, false)
		st2, _ := m.stateLocked(d, now)
		return fmt.Sprintf("活动「%s」已手动结束（下次排程 %s）", d.Name, fmtTime(st2.nextStart)),
			&eventTransition{st: st2, started: false}
	}
}

// markAnnounced 同步 tick 的转换基准：GM 手动开关已即时广播，
// tick 不要再把同一次转换广播一遍。呼叫者须持有 m.mu。
func (m *EventManager) markAnnounced(id string, active bool) {
	if m.announced != nil {
		m.announced[id] = active
	}
}

// ---- 文案 ----

func fmtMult(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return t.Format("01-02 15:04")
}

func fmtClock(min int) string {
	return fmt.Sprintf("%02d:%02d", min/60, min%60)
}

var weekdayShort = []string{"sun", "mon", "tue", "wed", "thu", "fri", "sat"}

func (d *EventDef) scheduleText() string {
	days := "每天"
	if len(d.Days) > 0 {
		parts := make([]string, len(d.Days))
		for i, wd := range d.Days {
			parts[i] = weekdayShort[wd]
		}
		days = strings.Join(parts, ",")
	}
	return fmt.Sprintf("%s %s-%s", days, fmtClock(d.StartMin), fmtClock(d.EndMin))
}

func (d *EventDef) multText() string {
	var parts []string
	if d.expMult() != 1 {
		parts = append(parts, "经验×"+fmtMult(d.expMult()))
	}
	if d.dropMult() != 1 {
		parts = append(parts, "掉落×"+fmtMult(d.dropMult()))
	}
	if len(parts) == 0 {
		return "无倍率"
	}
	return strings.Join(parts, "、")
}

// announceText 是开始 / 结束广播的正文（不含「【活动】」前缀）。
func (tr eventTransition) announceText() string {
	d := tr.st.def
	if tr.started {
		if d.AnnounceStart != "" {
			return d.AnnounceStart
		}
		return fmt.Sprintf("「%s」开始！%s（至 %s）", d.Name, d.multText(), fmtTime(tr.st.until))
	}
	if d.AnnounceEnd != "" {
		return d.AnnounceEnd
	}
	return fmt.Sprintf("「%s」结束。", d.Name)
}

// statusLine 是 GM /event list 里每个活动的一行。
func (st eventState) statusLine() string {
	d := st.def
	var state string
	switch {
	case st.active && st.override == "on":
		state = fmt.Sprintf("进行中（GM 手动，至 %s）", fmtTime(st.until))
	case st.active:
		state = fmt.Sprintf("进行中（排程，至 %s）", fmtTime(st.until))
	case st.override == "off":
		state = fmt.Sprintf("已停用（GM 手动，至 %s；下次 %s）", fmtTime(st.until), fmtTime(st.nextStart))
	default:
		state = fmt.Sprintf("未开始（下次 %s）", fmtTime(st.nextStart))
	}
	return fmt.Sprintf("%s「%s」%s；%s；时段 %s", d.ID, d.Name, state, d.multText(), d.scheduleText())
}

// ---- World 整合 ----

// ShareEvents 让这条线路共用同一份活动状态（cmd/saserver 在 Run 之前设定，
// 跟 ShareFamilies 同一个模式）。没设定时 w.events 为 nil = 没有活动、倍率全是 1。
func (w *World) ShareEvents(m *EventManager) { w.events = m }

// eventMults 回传当下生效的活动倍率（经验、掉落）；没有活动管理器时 1, 1。
func (w *World) eventMults() (exp, drop float64) {
	if w.events == nil {
		return 1, 1
	}
	return w.events.multipliers(w.now())
}

// effectiveDropRate 是开战时给敌人的掉落倍率：基础 rules.dropRate × 活动倍率。
func (w *World) effectiveDropRate() float64 {
	_, drop := w.eventMults()
	return w.Rules.DropRate * drop
}

// scaleExp 是战斗结算的经验倍率：基础 rules.expRate × 活动倍率（至少 1）。
func (w *World) scaleExp(exp int) int {
	mult, _ := w.eventMults()
	return Rules{ExpRate: w.Rules.ExpRate * mult}.scaleExp(exp)
}

// tickEvents 由世界协程的时钟（5 秒）调用：侦测活动开始 / 结束并广播到所有线路。
// 多条线路共用管理器，转换只会被其中一条拿到、只广播一次。
func (w *World) tickEvents() {
	if w.events == nil {
		return
	}
	for _, tr := range w.events.tick(w.now()) {
		w.broadcastEvent(tr)
	}
}

// broadcastEvent 把活动公告发给所有线路的所有玩家（跟 /announce 同频道同颜色，
// 只是跨线路）。家族资料没共用（单线路测试）时发给本线路。
func (w *World) broadcastEvent(tr eventTransition) {
	msg := &proto.ChatMsg{Channel: "world", Text: "【活动】" + tr.announceText(), Color: 4}
	w.log.Info("活动公告", "event", tr.st.def.ID, "started", tr.started, "text", msg.Text)
	shared := false
	if w.fam != nil {
		w.fam.mu.Lock()
		shared = len(w.fam.worlds) > 0
		w.fam.mu.Unlock()
	}
	if !shared {
		for _, p := range w.players {
			p.client.Send(msg)
		}
		return
	}
	w.fam.each(func(o *World) {
		for _, p := range o.players {
			p.client.Send(msg)
		}
	})
}

// eventLoginNotice 上线时告诉玩家正在进行的活动（错过开始广播的人也知道有加倍）。
func (w *World) eventLoginNotice(e *entity) {
	if w.events == nil {
		return
	}
	for _, st := range w.events.states(w.now()) {
		if st.active {
			w.sysMsg(e, fmt.Sprintf("【活动】「%s」进行中：%s（至 %s）", st.def.Name, st.def.multText(), fmtTime(st.until)), 4)
		}
	}
}

// gmEventCmd 处理 /event list|start|stop|status（gm.go 分派；审计由 gmCommand 外层统一记）。
// reply 是 gmCommandInner 的回应函数（记进审计 result）；多行清单另用 gmReply 逐行发。
func (w *World) gmEventCmd(e *entity, f []string, reply func(string, ...any)) {
	usage := func() {
		reply("用法：/event list | /event status [编号] | /event start 编号 [分钟] | /event stop 编号")
	}
	if w.events == nil || len(w.events.defs) == 0 {
		reply("没有设定任何活动（config.yaml 的 events.list 是空的）")
		return
	}
	now := w.now()
	switch f[1] {
	case "list":
		states := w.events.states(now)
		for _, st := range states {
			gmReply(e, st.statusLine())
		}
		reply("共 %d 个活动（时区 %s）", len(states), w.events.loc)
	case "status":
		if len(f) > 2 {
			for _, st := range w.events.states(now) {
				if st.def.ID == f[2] {
					reply("%s", st.statusLine())
					return
				}
			}
			reply("没有编号 %q 的活动（/event list 看清单）", f[2])
			return
		}
		expMult, dropMult := w.eventMults()
		active := []string{}
		for _, st := range w.events.states(now) {
			if st.active {
				active = append(active, st.def.Name)
			}
		}
		nowText := "无活动进行中"
		if len(active) > 0 {
			nowText = "进行中：" + strings.Join(active, "、")
		}
		reply("%s；经验 基础×%s × 活动×%s = ×%s，掉落 基础×%s × 活动×%s = ×%s",
			nowText, fmtMult(w.Rules.ExpRate), fmtMult(expMult), fmtMult(w.Rules.ExpRate*expMult),
			fmtMult(w.Rules.DropRate), fmtMult(dropMult), fmtMult(w.Rules.DropRate*dropMult))
	case "start":
		if len(f) < 3 {
			usage()
			return
		}
		minutes := 60 // 手动开启的预设时长
		if len(f) > 3 {
			n, err := strconv.Atoi(f[3])
			if err != nil || n < 1 || n > 7*24*60 {
				reply("分钟要在 1..%d", 7*24*60)
				return
			}
			minutes = n
		}
		msg, tr := w.events.gmStart(f[2], minutes, e.account, now)
		if tr != nil {
			w.broadcastEvent(*tr)
		}
		reply("%s", msg)
	case "stop":
		if len(f) < 3 {
			usage()
			return
		}
		msg, tr := w.events.gmStop(f[2], e.account, now)
		if tr != nil {
			w.broadcastEvent(*tr)
		}
		reply("%s", msg)
	default:
		usage()
	}
}
