package world

// 组队招募板（新功能，原版没有）：队长（或还没组队的人）发布招募（目的 + 等级范围），
// 其他玩家浏览、申请；队长在申请人名单里按「邀请入队」才真的入队，走既有的 joinPartyMain，
// 所以队伍的走路跟随、战斗站位、踢人、解散全部照旧，不另搞一套队伍状态。
//
// 全部状态只放在这一条线路的内存里（World.pf），不存档：招募本来就是短命的，
// 重启或队长下线就没了，玩家重新发布即可，也不用 migration。
// 过期与失效（队长下线 / 变成队员 / 队伍满了 / 申请人已入队）用懒清理：
// 每次有人操作招募板时先 prune 一遍，不另开定时器。
//
// 服务端把关（客户端送什么都不算数）：
//   - 发布：只能是队长或没组队的人、没在战斗/交易/摆摊、组队开关开着、队伍没满、
//     没被禁言（目的文字是公开广播）、目的 1–40 字且无控制字符、等级范围 1–200 且 min ≤ max；
//     每人最多一条自己的招募，再发布是更新并续期（申请人保留）。
//   - 申请：没组队、没在战斗/交易/摆摊、不在不能组队的楼层、等级在范围内、
//     队长在线且组队开关开着且队伍没满；同时最多申请 3 条，每条最多 20 个申请人。
//   - 邀请入队（队长接受申请）：全部条件再验一次，还要申请人在同一楼层
//     （队员跟随是逐格跟上来的，跨楼层跟不上；招募板会显示队长所在楼层，申请人先过去）。
//   - 限速：看板 2 秒、发布 10 秒、申请/取消/关闭 5 秒、处理申请 1 秒（每角色各自算）。

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"sa/server/internal/proto"
)

const (
	pfListingTTL    = 30 * time.Minute // 招募有效期，重新发布可续期
	pfApplicantTTL  = 10 * time.Minute // 申请有效期，过期自动消失（可再申请）
	pfMaxListings   = 100              // 一条线路同时最多几条招募
	pfBoardMax      = 50               // 一次看板最多送几条（自己的永远排第一）
	pfMaxApplicants = 20               // 一条招募最多几个申请人
	pfMaxApplying   = 3                // 一个人同时最多申请几条
	pfPurposeMax    = 40               // 目的文字最多几个字（rune）
	pfLevelMin      = 1
	pfLevelMax      = 200
)

// pfCooldownBucket：操作 → 冷卻組（apply/cancel/close 共用一組，免得交替刷繞過限速）
var pfCooldownBucket = map[string]string{
	"list": "list", "create": "create",
	"apply": "apply", "cancel": "apply", "close": "apply",
	"decide": "decide",
}

var pfCooldown = map[string]time.Duration{
	"list": 2 * time.Second, "create": 10 * time.Second,
	"apply": 5 * time.Second, "decide": time.Second,
}

type pfListing struct {
	id       int
	leaderID int
	purpose  string
	min, max int
	expires  time.Time
	// applicants：角色 ID → 申请过期时间；order 是申请先后（名单照这个顺序送）
	applicants map[int]time.Time
	order      []int
}

type partyFinder struct {
	seq      int
	listings map[int]*pfListing
	byLeader map[int]int // 队长角色 ID → 招募 ID
	cool     map[int]map[string]time.Time
}

func (w *World) pfState() *partyFinder {
	if w.pf == nil {
		w.pf = &partyFinder{listings: map[int]*pfListing{}, byLeader: map[int]int{}, cool: map[int]map[string]time.Time{}}
	}
	return w.pf
}

// PartyFinder 是招募板的入口（session 分派 PartyFinder 消息）：cmd = list/create/close/apply/cancel/decide。
func (w *World) PartyFinder(charID int, m *proto.PartyFinder) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		pf := w.pfState()
		now := w.now()
		pf.prune(w, now)
		if !pf.takeCooldown(e.id, m.Cmd, now) {
			if m.Cmd != "list" { // 看板刷太快就静默（画面上本来就有上一份）
				w.sysMsg(e, "操作太频繁，请稍后再试。", colorRed)
			}
			return
		}
		switch m.Cmd {
		case "list":
			w.pfSendBoard(e)
		case "create":
			w.pfCreate(e, m, now)
		case "close":
			w.pfClose(e)
		case "apply":
			w.pfApply(e, m.ID, now)
		case "cancel":
			w.pfCancel(e, m.ID)
		case "decide":
			w.pfDecide(e, m.Target, m.Accept, now)
		}
	})
}

// takeCooldown：这个角色这个操作过了冷却没有；过了就记下这次的时间。未知 cmd 不限速也不执行。
func (pf *partyFinder) takeCooldown(charID int, cmd string, now time.Time) bool {
	bucket, ok := pfCooldownBucket[cmd]
	if !ok {
		return true
	}
	m := pf.cool[charID]
	if m == nil {
		m = map[string]time.Time{}
		pf.cool[charID] = m
	}
	if last, seen := m[bucket]; seen && now.Sub(last) < pfCooldown[bucket] {
		return false
	}
	m[bucket] = now
	return true
}

// prune 清掉过期/失效的招募与申请。失效的招募静默消失（申请人下次看板就看不到），
// 只有队长主动关闭、队伍满了这两种会另外通知申请人（pfRemoveListing 的 notify）。
func (pf *partyFinder) prune(w *World, now time.Time) {
	for id, l := range pf.listings {
		leader := w.players[l.leaderID]
		if now.After(l.expires) || leader == nil || leader.isFollower() || pfPartyFull(leader) {
			delete(pf.listings, id)
			delete(pf.byLeader, l.leaderID)
			continue
		}
		kept := l.order[:0]
		for _, cid := range l.order {
			a := w.players[cid]
			if now.After(l.applicants[cid]) || a == nil || a.party != nil {
				delete(l.applicants, cid)
				continue
			}
			kept = append(kept, cid)
		}
		l.order = kept
	}
	if len(pf.cool) > 1000 { // 限速记录只留最近 10 分钟，免得越积越多
		for cid, m := range pf.cool {
			for cmd, at := range m {
				if now.Sub(at) > 10*time.Minute {
					delete(m, cmd)
				}
			}
			if len(m) == 0 {
				delete(pf.cool, cid)
			}
		}
	}
}

func pfPartyFull(e *entity) bool { return e.party != nil && e.party.free() < 0 }

func pfMembers(e *entity) int {
	if e.party == nil {
		return 1
	}
	n := 0
	for _, m := range e.party.slots {
		if m != nil {
			n++
		}
	}
	return n
}

// pfBusy：战斗/观战/交易/摆摊/看摊中不能发布、申请或被邀请（和 PartyRequest 同一套）。
func pfBusy(e *entity) bool {
	return e.fight != nil || e.watch != nil || e.trade != nil || e.stall != nil || e.buying != nil
}

func (w *World) pfFloorName(floor int) string {
	if f := w.game.Floors[floor]; f != nil && f.Name != "" {
		return f.Name
	}
	return fmt.Sprintf("楼层 %d", floor)
}

// pfCreate 发布或更新自己的招募。
func (w *World) pfCreate(e *entity, m *proto.PartyFinder, now time.Time) {
	pf := w.pfState()
	reject := func(msg string) { w.sysMsg(e, msg, colorRed); w.pfSendBoard(e) }
	switch {
	case e.isFollower():
		reject("只有队长可以发布招募。")
		return
	case pfBusy(e):
		reject("现在不能发布招募。")
		return
	case e.fs&fsParty == 0:
		reject("先在游戏设定里打开「组队」，才能发布招募。")
		return
	case pfPartyFull(e):
		reject("队伍已经满了。")
		return
	case now.Before(e.muteUntil):
		reject("禁言中不能发布招募。")
		return
	case noPartyFloor(e.floor):
		reject("这里不能组队，不能发布招募。")
		return
	}
	purpose := strings.TrimSpace(m.Purpose)
	if purpose == "" || utf8.RuneCountInString(purpose) > pfPurposeMax || strings.IndexFunc(purpose, unicode.IsControl) >= 0 {
		reject(fmt.Sprintf("招募目的要 1–%d 个字。", pfPurposeMax))
		return
	}
	if m.MinLevel < pfLevelMin || m.MaxLevel > pfLevelMax || m.MinLevel > m.MaxLevel {
		reject(fmt.Sprintf("等级范围要在 %d–%d 之间，而且下限不能大于上限。", pfLevelMin, pfLevelMax))
		return
	}
	if id, ok := pf.byLeader[e.id]; ok { // 更新并续期，申请人保留
		l := pf.listings[id]
		l.purpose, l.min, l.max, l.expires = purpose, m.MinLevel, m.MaxLevel, now.Add(pfListingTTL)
		w.sysMsg(e, "招募已更新，有效期重新计算。", colorYellow)
		w.pfSendBoard(e)
		return
	}
	if len(pf.listings) >= pfMaxListings {
		reject("招募板已经满了，请稍后再发布。")
		return
	}
	pf.seq++
	l := &pfListing{id: pf.seq, leaderID: e.id, purpose: purpose, min: m.MinLevel, max: m.MaxLevel,
		expires: now.Add(pfListingTTL), applicants: map[int]time.Time{}}
	pf.listings[l.id] = l
	pf.byLeader[e.id] = l.id
	w.sysMsg(e, fmt.Sprintf("招募已发布，%d 分钟内有效。有人申请时会在这里通知你。", int(pfListingTTL.Minutes())), colorYellow)
	w.pfSendBoard(e)
}

// pfRemoveListing 拿掉一条招募；notify 非空时通知还在等的人。
func (w *World) pfRemoveListing(l *pfListing, notify string) {
	pf := w.pfState()
	delete(pf.listings, l.id)
	delete(pf.byLeader, l.leaderID)
	if notify == "" {
		return
	}
	for _, cid := range l.order {
		if a := w.players[cid]; a != nil {
			w.sysMsg(a, notify, colorYellow)
			w.pfSendBoard(a)
		}
	}
}

// pfClose 队长主动关闭自己的招募。
func (w *World) pfClose(e *entity) {
	pf := w.pfState()
	id, ok := pf.byLeader[e.id]
	if !ok {
		w.pfSendBoard(e)
		return
	}
	w.pfRemoveListing(pf.listings[id], fmt.Sprintf("%s 关闭了招募。", e.name))
	w.sysMsg(e, "招募已关闭。", colorYellow)
	w.pfSendBoard(e)
}

// pfApplyReason：e 现在能不能申请 l（队长 leader）；回 "" 是可以，否则是给 e 看的原因。
func (w *World) pfApplyReason(e *entity, l *pfListing, leader *entity) string {
	switch {
	case leader == nil:
		return "这条招募已经不在了。"
	case e.id == leader.id:
		return "这是你自己的招募。"
	case e.party != nil:
		return "你已经有队伍了，先离开队伍才能申请。"
	case pfBusy(e):
		return "现在不能申请。"
	case noPartyFloor(e.floor):
		return "这里不能组队，不能申请。"
	case e.char.Level < l.min || e.char.Level > l.max:
		return fmt.Sprintf("你的等级不在招募范围（%d–%d）内。", l.min, l.max)
	case leader.fs&fsParty == 0:
		return "队长关了组队开关，暂时不能申请。"
	case pfPartyFull(leader):
		return "这支队伍已经满了。"
	}
	return ""
}

func (w *World) pfApply(e *entity, id int, now time.Time) {
	pf := w.pfState()
	l := pf.listings[id]
	if l == nil {
		w.sysMsg(e, "这条招募已经不在了。", colorRed)
		w.pfSendBoard(e)
		return
	}
	leader := w.players[l.leaderID]
	if reason := w.pfApplyReason(e, l, leader); reason != "" {
		w.sysMsg(e, reason, colorRed)
		w.pfSendBoard(e)
		return
	}
	if _, own := pf.byLeader[e.id]; own {
		w.sysMsg(e, "你自己也在招募，先关闭自己的招募才能申请别人的。", colorRed)
		w.pfSendBoard(e)
		return
	}
	if _, dup := l.applicants[e.id]; dup {
		w.sysMsg(e, "你已经申请过这条招募了。", colorYellow)
		w.pfSendBoard(e)
		return
	}
	applying := 0
	for _, other := range pf.listings {
		if _, ok := other.applicants[e.id]; ok {
			applying++
		}
	}
	if applying >= pfMaxApplying {
		w.sysMsg(e, fmt.Sprintf("同时最多申请 %d 条招募，先取消一条再申请。", pfMaxApplying), colorRed)
		w.pfSendBoard(e)
		return
	}
	if len(l.applicants) >= pfMaxApplicants {
		w.sysMsg(e, "申请的人太多了，请稍后再试。", colorRed)
		w.pfSendBoard(e)
		return
	}
	l.applicants[e.id] = now.Add(pfApplicantTTL)
	l.order = append(l.order, e.id)
	w.sysMsg(e, fmt.Sprintf("已申请加入 %s 的队伍，等队长邀请。队长在「%s」，邀请时你要和队长在同一楼层。", leader.name, w.pfFloorName(leader.floor)), colorYellow)
	w.sysMsg(leader, fmt.Sprintf("%s（Lv%d）申请加入你的队伍，打开组队招募可以邀请或拒绝。", e.name, e.char.Level), colorYellow)
	w.pfSendBoard(e)
	w.pfSendBoard(leader)
}

func (w *World) pfCancel(e *entity, id int) {
	pf := w.pfState()
	if l := pf.listings[id]; l != nil {
		if _, ok := l.applicants[e.id]; ok {
			delete(l.applicants, e.id)
			for i, cid := range l.order {
				if cid == e.id {
					l.order = append(l.order[:i], l.order[i+1:]...)
					break
				}
			}
			if leader := w.players[l.leaderID]; leader != nil {
				w.pfSendBoard(leader)
			}
		}
	}
	w.pfSendBoard(e)
}

// pfDecide 队长处理申请：accept 是邀请入队（走 joinPartyMain），否则拒绝。
func (w *World) pfDecide(e *entity, target int, accept bool, now time.Time) {
	pf := w.pfState()
	id, ok := pf.byLeader[e.id]
	if !ok {
		w.sysMsg(e, "你没有发布中的招募。", colorRed)
		w.pfSendBoard(e)
		return
	}
	l := pf.listings[id]
	if _, applied := l.applicants[target]; !applied {
		w.sysMsg(e, "这个申请已经不在了。", colorRed)
		w.pfSendBoard(e)
		return
	}
	a := w.players[target]
	remove := func() {
		delete(l.applicants, target)
		for i, cid := range l.order {
			if cid == target {
				l.order = append(l.order[:i], l.order[i+1:]...)
				break
			}
		}
	}
	if !accept {
		remove()
		if a != nil {
			w.sysMsg(a, fmt.Sprintf("%s 没有接受你的申请。", e.name), colorYellow)
			w.pfSendBoard(a)
		}
		w.pfSendBoard(e)
		return
	}
	// 邀请入队：申请当下的条件可能已经变了，全部再验一次
	reason := ""
	switch {
	case a == nil:
		reason = "申请人已经下线了。"
	case pfBusy(e) || e.isFollower():
		reason = "现在不能邀请入队。"
	case e.fs&fsParty == 0:
		reason = "先在游戏设定里打开「组队」，才能邀请入队。"
	default:
		reason = w.pfApplyReason(a, l, e)
		if reason == "" && a.floor != e.floor {
			reason = fmt.Sprintf("%s 不在同一楼层（在「%s」），请他先过来再邀请。", a.name, w.pfFloorName(a.floor))
		}
	}
	if reason != "" {
		w.sysMsg(e, reason, colorRed)
		w.pfSendBoard(e)
		return
	}
	remove()
	w.joinPartyMain(a, e) // 既有入队流程：PartyMember、加入讯息、队长记号都在里面
	if pfPartyFull(e) {
		w.pfRemoveListing(l, fmt.Sprintf("%s 的队伍已经满了，招募结束。", e.name))
	}
	w.pfSendBoard(e)
	if w.players[target] != nil {
		w.pfSendBoard(a)
	}
}

// pfOnJoin 是 joinPartyMain 的收尾：e 刚入了队（不管是面对面加入、招募邀请还是上巴士），
// 他申请中的招募全部取消；如果他变成队员而自己还挂着招募，一并关闭并通知申请人。
func (w *World) pfOnJoin(e *entity) {
	if w.pf == nil {
		return
	}
	pf := w.pf
	for _, l := range pf.listings {
		if _, ok := l.applicants[e.id]; ok {
			delete(l.applicants, e.id)
			for i, cid := range l.order {
				if cid == e.id {
					l.order = append(l.order[:i], l.order[i+1:]...)
					break
				}
			}
			if leader := w.players[l.leaderID]; leader != nil && leader != e {
				w.pfSendBoard(leader)
			}
		}
	}
	if e.isFollower() {
		if id, ok := pf.byLeader[e.id]; ok {
			w.pfRemoveListing(pf.listings[id], fmt.Sprintf("%s 已经加入别的队伍，招募结束。", e.name))
		}
	}
}

// pfSendBoard 把当前看板送给 e：自己的招募排第一，其余照发布时间新到旧，最多 pfBoardMax 条；
// applicants 只在 e 有自己的招募时才有（别人的申请人名单不公开）。
func (w *World) pfSendBoard(e *entity) {
	pf := w.pfState()
	now := w.now()
	ids := make([]int, 0, len(pf.listings))
	for id := range pf.listings {
		ids = append(ids, id)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(ids)))
	board := &proto.PartyFinderBoard{Listings: []proto.PartyListing{}, Applicants: []proto.PartyApplicant{}}
	mine := pf.byLeader[e.id]
	ordered := ids
	if mine != 0 { // 自己的排第一，免得被上限截掉
		ordered = append([]int{mine}, ids...)
	}
	seen := map[int]bool{}
	for _, id := range ordered {
		if seen[id] || len(board.Listings) >= pfBoardMax {
			continue
		}
		seen[id] = true
		l := pf.listings[id]
		leader := w.players[l.leaderID]
		if leader == nil {
			continue
		}
		_, applied := l.applicants[e.id]
		board.Listings = append(board.Listings, proto.PartyListing{
			ID: l.id, LeaderID: leader.id, LeaderName: leader.name, LeaderLevel: leader.char.Level,
			Purpose: l.purpose, MinLevel: l.min, MaxLevel: l.max, Members: pfMembers(leader),
			FloorName: w.pfFloorName(leader.floor), ExpiresIn: max(0, int(l.expires.Sub(now).Seconds())),
			Mine: leader.id == e.id, Applied: applied,
		})
	}
	if mine != 0 {
		l := pf.listings[mine]
		for _, cid := range l.order {
			if a := w.players[cid]; a != nil {
				board.Applicants = append(board.Applicants, proto.PartyApplicant{
					CharID: a.id, Name: a.name, Level: a.char.Level,
					FloorName: w.pfFloorName(a.floor), SameFloor: a.floor == e.floor,
				})
			}
		}
	}
	e.client.Send(board)
}
