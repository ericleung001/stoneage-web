package world

// 离线挂机（capped offline grinding，额外新功能）：
//
//   - 玩家要在遇敌区域明确开启（系统窗口「离线挂机」或聊天 /offline on），下线后才开始
//     累积；没开启就下线、或开启后走出遇敌区域，都不累积。开启状态存 DB，服务器重启
//     后上线会恢复；但累积只从真正下线那一刻起算，在线时间一秒都不算。
//   - 累积上限 rules.offlineCapHours（预设 8 小时），效率 rules.offlineRate（预设 0.5），
//     下线不到 rules.offlineMinMinutes（预设 10 分钟）不给收益。全部服务器端计算，
//     客户端只送开关、收结算摘要，改不了数值。
//   - 收益按开启/下线时所在遇敌区域的敌人表算期望值：每小时等效 offlineBattlesPerHour
//     场战斗，敌人数取区域上限的平均，每只敌人的经验照原版 EnemyExp + 等级差折算
//     （battle.KillExp），石币按敌人平均等级每级 1 枚。道具按敌人掉落表机率 × 效率
//     用记录编号做种子的伪随机掷（可重现、可审计），一次最多 rules.offlineMaxItems 件。
//   - 不叠加任何倍率：expRate、dropRate、智慧之果、活动倍率都不算进离线收益，只乘
//     offlineRate，避免倍率叠加刷爆经济；要调离线收益就调 offlineRate / offlineCapHours。
//   - 不会死、不会掉道具/耐久/忠诚：HP/MP 原样，装备不磨损。出战宠与骑宠各拿一份
//     按自己等级折算的经验（领取时栏位里还是同一只才给）。
//   - 一个账号同时最多一笔（store 的 partial unique index）：同账号另一个角色有未领取
//     记录时不能开启；领取在 store 里原子标记，重复上线/顶号/多线路只有一笔成功。
//   - 每次领取写一笔 gm_audit（账号 system），GM 可用 /offgrind 开关本线路、清除某玩家
//     未领取的记录（操作本身也进审计）；全服开关与数值改 config.yaml 的 rules.offline*。

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// offlineBattlesPerHour 是离线等效的每小时战斗场数（在线走路遇敌 + 战斗演出的粗略节奏；
// 再乘 offlineRate 才是实际效率，预设 0.5 即每小时等效 15 场）。
const offlineBattlesPerHour = 30

// offlineLevelCapBonus：离线收益按「自身等级 +10」封顶敌人有效等级，防止低等级角色
// 站到高级怪区越级白拿全额经验/石币/掉落。人物、出战宠、骑宠各自按自己等级封顶；
// 已开始累积但未领取的记录在领取结算时同样套用（offlineCalc 是唯一结算入口）。
const offlineLevelCapBonus = 10

func offlineCappedLevel(recipientLevel, enemyLevel int) int {
	return min(enemyLevel, recipientLevel+offlineLevelCapBonus)
}

// offlineExpFor 算一只敌人的离线经验：有效等级封顶后才算基础经验（固定经验的敌人
// 按封顶比例缩放），再照原版等级差折算。
func offlineExpFor(oe offlineEnemy, recipientLevel, enemyLevel int) int {
	eff := offlineCappedLevel(recipientLevel, enemyLevel)
	base := 0
	if oe.temp != nil {
		base = data.EnemyExp(oe.enemy, oe.temp, eff)
	} else if oe.enemy.Exp > 0 {
		base = oe.enemy.Exp
	}
	if oe.enemy.Exp != -1 && enemyLevel > eff && enemyLevel > 0 {
		base = base * eff / enemyLevel
	}
	return battle.KillExp(base, recipientLevel, eff)
}

// offlineSnapshot 是开启/下线当刻的位置、等级与宠物栏位快照。
func (w *World) offlineSnapshot(e *entity, startedAt int64) store.OfflineGrind {
	o := store.OfflineGrind{AccountID: e.char.AccountID, CharID: e.char.ID,
		Floor: e.floor, X: e.x, Y: e.y, CharLevel: e.char.Level,
		PetSlot: -1, RideSlot: -1, ArmedAt: w.now().Unix(), StartedAt: startedAt}
	if e.pets != nil {
		if e.pets.Battle >= 0 && e.pets.Pets[e.pets.Battle] != nil {
			p := e.pets.Pets[e.pets.Battle]
			o.PetSlot, o.PetTemp, o.PetLevel = e.pets.Battle, p.TempNo, p.Level
		}
		if e.pets.Ride >= 0 && e.pets.Pets[e.pets.Ride] != nil {
			p := e.pets.Pets[e.pets.Ride]
			o.RideSlot, o.RideTemp, o.RideLevel = e.pets.Ride, p.TempNo, p.Level
		}
	}
	return o
}

func (w *World) sendOfflineState(e *entity, msg string) {
	r := w.Rules
	e.client.Send(&proto.OfflineState{Armed: e.offlineArmed, Enabled: r.OfflineEnabled,
		CapHours: r.OfflineCapHours, RatePct: int(r.OfflineRate*100 + 0.5),
		MinMinutes: r.OfflineMinMinutes, Msg: msg})
}

// OfflineSet 是系统窗口「离线挂机」开关送来的请求。
func (w *World) OfflineSet(charID int, on bool) {
	w.Do(func() {
		if e := w.players[charID]; e != nil {
			w.setOffline(e, on)
		}
	})
}

// offlineChat 处理聊天指令 /offline [on|off|status]（所有玩家可用，不是 GM 指令）。
// 回传 true 表示已当作指令处理，不再当聊天送出。
func (w *World) offlineChat(e *entity, text string) bool {
	f := strings.Fields(text)
	if len(f) == 0 || f[0] != "/offline" {
		return false
	}
	switch {
	case len(f) == 1 || f[1] == "status":
		r := w.Rules
		state := "未开启"
		if e.offlineArmed {
			state = "已开启，下线后开始累积"
		}
		w.sendOfflineState(e, fmt.Sprintf("离线挂机：%s。上限 %d 小时、效率 %d%%、最短 %d 分钟。/offline on 开启、/offline off 取消。",
			state, r.OfflineCapHours, int(r.OfflineRate*100+0.5), r.OfflineMinMinutes))
	case f[1] == "on":
		w.setOffline(e, true)
	case f[1] == "off":
		w.setOffline(e, false)
	default:
		w.sysMsg(e, "用法：/offline on|off|status", colorYellow)
	}
	return true
}

func (w *World) setOffline(e *entity, on bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if !on {
		if _, err := w.db.DisarmOffline(ctx, e.char.AccountID, e.char.ID); err != nil {
			w.log.Error("取消离线挂机失败", "char", e.name, "err", err)
		}
		e.offlineArmed = false
		w.sendOfflineState(e, "离线挂机已取消，下线不会累积。")
		return
	}
	switch {
	case !w.Rules.OfflineEnabled:
		w.sendOfflineState(e, "离线挂机目前未开放。")
		return
	case e.busy():
		w.sendOfflineState(e, "战斗/交易/摆摊中不能开启离线挂机。")
		return
	case w.game.Battle == nil || w.game.Battle.AreaAt(e.floor, e.x, e.y) == nil:
		w.sendOfflineState(e, "这里不是遇敌区域：先走到想挂机的刷怪区，再开启离线挂机。")
		return
	}
	err := w.db.ArmOffline(ctx, w.offlineSnapshot(e, 0))
	switch {
	case errors.Is(err, store.ErrOfflinePending):
		w.sendOfflineState(e, "这个账号已有未领取的离线挂机（可能在另一个角色上），先上线那个角色领取。")
	case err != nil:
		w.log.Error("开启离线挂机失败", "char", e.name, "err", err)
		w.sendOfflineState(e, "开启离线挂机失败，请稍后再试。")
	default:
		e.offlineArmed = true
		r := w.Rules
		w.sendOfflineState(e, fmt.Sprintf("离线挂机已开启：下线后开始累积，上限 %d 小时、效率 %d%%，上线自动领取。走出遇敌区域会自动取消。",
			r.OfflineCapHours, int(r.OfflineRate*100+0.5)))
	}
}

// checkOfflineArea：开启后走出遇敌区域（移动/传送）就自动取消，避免在安全区白拿收益。
func (w *World) checkOfflineArea(e *entity) {
	if !e.offlineArmed || e.client == nil {
		return
	}
	if w.game.Battle != nil && w.game.Battle.AreaAt(e.floor, e.x, e.y) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := w.db.DisarmOffline(ctx, e.char.AccountID, e.char.ID); err != nil {
		w.log.Error("取消离线挂机失败", "char", e.name, "err", err)
	}
	e.offlineArmed = false
	w.sendOfflineState(e, "已离开遇敌区域，离线挂机自动取消。")
}

// startOfflineOnLeave 下线时开始计时。没开启、或下线位置不在遇敌区域，就不累积。
// 开启后 GM/设定关掉功能也照样计时领取（已承诺的不没收；关掉只挡新的开启）。
func (w *World) startOfflineOnLeave(e *entity) {
	if !e.offlineArmed {
		return
	}
	e.offlineArmed = false
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if w.game.Battle == nil || w.game.Battle.AreaAt(e.floor, e.x, e.y) == nil {
		if _, err := w.db.DisarmOffline(ctx, e.char.AccountID, e.char.ID); err != nil {
			w.log.Error("取消离线挂机失败", "char", e.name, "err", err)
		}
		return
	}
	ok, err := w.db.StartOffline(ctx, w.offlineSnapshot(e, w.now().Unix()))
	if err != nil {
		w.log.Error("离线挂机开始计时失败", "char", e.name, "err", err)
	} else if ok {
		w.log.Info("离线挂机开始累积", "char", e.name, "floor", e.floor, "level", e.char.Level)
	}
}

// offlineGain 是一次领取算出的收益（还没发到角色身上）。
type offlineGain struct {
	Minutes int  // 实际离线分钟数（未封顶）
	Capped  bool // 超过上限、按上限算
	Battles int  // 等效战斗场数
	Exp     int
	Gold    int
	PetExp  int
	RideExp int
	ItemIDs []int
}

// offlineEnemy 是遇敌区域里一种敌人的权重与平均等级（算期望值用）。
type offlineEnemy struct {
	enemy  *data.Enemy
	temp   *data.EnemyTemp
	weight float64
	level  float64 // (LvMin+LvMax)/2
}

// offlineEnemies 列出区域里会出现的敌人与权重（照 PickEnemies 的组权重 × 组内权重；
// 要带特定道具才出现/不出现的组不算，离线不该吃任务道具的加成）。
func (w *World) offlineEnemies(a *data.EncountArea) []offlineEnemy {
	bd := w.game.Battle
	var out []offlineEnemy
	for i, gid := range a.Groups {
		g := bd.Groups[gid]
		if g == nil || g.AppearItem != -1 || g.HideItem != -1 {
			continue
		}
		gw := 1.0
		if i < len(a.GroupProbs) && a.GroupProbs[i] > 0 {
			gw = float64(a.GroupProbs[i])
		}
		for j, id := range g.Enemies {
			en := bd.Enemies[id]
			if en == nil {
				continue
			}
			ew := 1.0
			if j < len(g.Probs) && g.Probs[j] > 0 {
				ew = float64(g.Probs[j])
			}
			out = append(out, offlineEnemy{enemy: en, temp: bd.Temps[en.TempNo],
				weight: gw * ew, level: float64(en.LvMin+en.LvMax) / 2})
		}
	}
	return out
}

// offlineCalc 按记录快照与领取时间算收益。纯计算（道具掷骰种子固定为记录编号+开始时间，
// 同一笔记录重算结果一样），不改角色状态，方便测试与审计重现。
func (w *World) offlineCalc(o store.OfflineGrind, now int64) offlineGain {
	r := w.Rules
	elapsed := int((now - o.StartedAt) / 60)
	if elapsed < 0 {
		elapsed = 0 // 时钟倒退不给负收益
	}
	g := offlineGain{Minutes: elapsed}
	capMin := r.OfflineCapHours * 60
	minutes := elapsed
	if minutes > capMin {
		minutes, g.Capped = capMin, true
	}
	if minutes < r.OfflineMinMinutes || minutes <= 0 || r.OfflineRate <= 0 || w.game.Battle == nil {
		return g
	}
	area := w.game.Battle.AreaAt(o.Floor, o.X, o.Y)
	if area == nil {
		return g
	}
	enemies := w.offlineEnemies(area)
	if len(enemies) == 0 {
		return g
	}
	g.Battles = minutes * offlineBattlesPerHour / 60
	if g.Battles <= 0 {
		return g
	}
	avgEnemies := float64(1+min(max(area.EnemyMax, 1), 10)) / 2
	var totalWeight, expSum, petExpSum, rideExpSum, levelSum float64
	for _, oe := range enemies {
		lv := int(oe.level + 0.5)
		totalWeight += oe.weight
		expSum += oe.weight * float64(offlineExpFor(oe, o.CharLevel, lv))
		if o.PetSlot >= 0 {
			petExpSum += oe.weight * float64(offlineExpFor(oe, o.PetLevel, lv))
		}
		if o.RideSlot >= 0 && o.RideSlot != o.PetSlot {
			rideExpSum += oe.weight * float64(offlineExpFor(oe, o.RideLevel, lv))
		}
		// 石币按人物封顶后的有效等级算，不按敌人真实等级。
		levelSum += oe.weight * float64(offlineCappedLevel(o.CharLevel, lv))
	}
	if totalWeight <= 0 {
		return offlineGain{Minutes: elapsed, Capped: g.Capped}
	}
	scale := float64(g.Battles) * avgEnemies * r.OfflineRate / totalWeight
	g.Exp = int(expSum * scale)
	g.PetExp = int(petExpSum * scale)
	g.RideExp = int(rideExpSum * scale)
	g.Gold = int(levelSum * scale) // 每只敌人按平均等级每级 1 石币
	// 道具：逐场逐只照掉落表掷，机率乘效率；种子固定，同一笔记录结果可重现。
	if r.OfflineMaxItems > 0 {
		rng := rand.New(rand.NewPCG(uint64(o.ID), uint64(o.StartedAt)))
		maxPerBattle := min(max(area.EnemyMax, 1), 10)
		for b := 0; b < g.Battles && len(g.ItemIDs) < r.OfflineMaxItems; b++ {
			for n := 1 + rng.IntN(maxPerBattle); n > 0 && len(g.ItemIDs) < r.OfflineMaxItems; n-- {
				oe := pickOfflineEnemy(enemies, totalWeight, rng)
				for i, id := range oe.enemy.Items {
					p := int(float64(oe.enemy.ItemProbs[i]) * r.OfflineRate)
					// 掉落机率同样按人物封顶缩放：敌人远高于人物等级时按比例降低。
					if lv := int(oe.level + 0.5); lv > o.CharLevel+offlineLevelCapBonus && lv > 0 {
						p = p * (o.CharLevel + offlineLevelCapBonus) / lv
					}
					if p > 0 && id > 0 && rng.IntN(1000) < p {
						g.ItemIDs = append(g.ItemIDs, id)
						if len(g.ItemIDs) >= r.OfflineMaxItems {
							break
						}
					}
				}
			}
		}
	}
	return g
}

func pickOfflineEnemy(enemies []offlineEnemy, totalWeight float64, rng *rand.Rand) offlineEnemy {
	x := rng.Float64() * totalWeight
	for _, oe := range enemies {
		if x -= oe.weight; x < 0 {
			return oe
		}
	}
	return enemies[len(enemies)-1]
}

// claimOffline 上线时领取（Enter 里、送状态/道具/宠物之前调用，结算后送出的资料就是新的）。
// 没有可领的就恢复已开启状态（服务器重启后开启状态还在）。回传结算摘要（nil = 不用显示）。
func (w *World) claimOffline(e *entity) *proto.OfflineSummary {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	o, ok, err := w.db.ClaimOffline(ctx, e.char.AccountID, e.char.ID, w.now().Unix())
	if err != nil {
		w.log.Error("领取离线挂机失败", "char", e.name, "err", err)
		return nil
	}
	if !ok {
		if _, armed, err := w.db.ArmedOffline(ctx, e.char.AccountID, e.char.ID); err == nil && armed {
			e.offlineArmed = true
		}
		return nil
	}
	g := w.offlineCalc(o, w.now().Unix())
	if g.Minutes < w.Rules.OfflineMinMinutes {
		return nil // 下线太短就回来：记录已清掉，不给收益也不弹窗
	}
	sum := &proto.OfflineSummary{Minutes: g.Minutes, Capped: g.Capped, Exp: g.Exp, Gold: g.Gold,
		Items: []string{}}
	if f := w.game.Floors[o.Floor]; f != nil {
		sum.FloorName = f.Name
	}
	if g.Exp > 0 {
		sum.LevelUp = w.gainExp(e, g.Exp)
	}
	if g.Gold > 0 {
		room := max(0, maxGold(e.char.Trans)-e.char.Gold)
		sum.Gold = min(g.Gold, room)
		e.char.Gold += sum.Gold
	}
	for _, id := range g.ItemIDs {
		def := w.game.Items[id]
		if def == nil {
			continue
		}
		if w.addItem(e.inv, w.newItem(def)) < 0 {
			sum.LostItems++ // 道具栏满了拿不到，摘要里明说，不另外补偿
			continue
		}
		sum.Items = append(sum.Items, def.Name)
	}
	grantPet := func(slot, temp, exp int) int {
		if slot < 0 || slot >= PetSlots || exp <= 0 || e.pets == nil {
			return 0
		}
		p := e.pets.Pets[slot]
		if p == nil || p.TempNo != temp || p.Away {
			return 0 // 栏位里已经不是下线时那只，不给
		}
		sum.PetExp += exp
		return w.petGainExp(e, p, exp)
	}
	sum.PetLevelUp += grantPet(o.PetSlot, o.PetTemp, g.PetExp)
	if o.RideSlot != o.PetSlot {
		sum.PetLevelUp += grantPet(o.RideSlot, o.RideTemp, g.RideExp)
	}
	e.char.Items = e.inv.String()
	if e.pets != nil {
		e.char.Pets = e.pets.String()
	}
	w.saveProgress(e)
	result := fmt.Sprintf("离线 %d 分钟（等效 %d 场）经验 %d 升级 %d 石币 %d 道具 %d 件（满栏 %d）宠物经验 %d",
		g.Minutes, g.Battles, sum.Exp, sum.LevelUp, sum.Gold, len(sum.Items), sum.LostItems, sum.PetExp)
	if err := w.db.AddAudit(ctx, store.AuditEntry{GMAccount: "system", GMChar: e.name,
		Command: "offline-claim", Target: e.name, Result: result}); err != nil {
		w.log.Error("写离线挂机审计失败", "err", err)
	}
	w.log.Info("离线挂机领取", "char", e.name, "minutes", g.Minutes, "capped", g.Capped,
		"exp", sum.Exp, "gold", sum.Gold, "items", len(sum.Items), "petExp", sum.PetExp)
	return sum
}
