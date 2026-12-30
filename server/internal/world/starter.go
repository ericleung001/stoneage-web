package world

// 新手包 + 陪練公仔（額外新功能，starter.go）：
//
//	新手包  每個角色一生領一次：新創角色首次上線派，已開角色補送，
//	        經 store 台賬（starter_pack_claims）原子防重複，重登/重部署唔會再派。
//	        背包放唔下就唔消耗資格，整理好下次上線再派（唔會唔見）。
//	陪練公仔  道具欄點擊免費召喚一名「金牌陪練」入隊助戰：唔消耗公仔、無限時、
//	        最多同時 DollMax 名（預設 2），隊長踢走後可再點擊召喚。
//	        等級與轉生跟主人一樣，但最多 0轉100級（主人超過上限陪練停喺 0轉100級），
//	        數值按等級/轉生即時換算，唔使練、唔畢業。
//	        唔可以打排位（PvP 擂台）、決鬥/亂鬥、世界 Boss；普通遇敵同 NPC 戰鬥照入。
//	        陪練打倒敵人的經驗計返俾主人（唔搶經驗），陪練自己唔攞經驗/戰利品/DP。
//	        主人下線、解散隊伍即消失；戰鬥後回滿 HP/MP，倒下唔會永久死亡。
//	        公仔唔可以交易、丟棄、販賣、寄放、寵物郵寄（VanishDrop + 丟棄攔截）。

import (
	"context"
	"fmt"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

// DollItemID 是陪練公仔的合成道具編號（原版道具表最大 32777，呢個編號唔會撞）。
const DollItemID = 990001

// dollUseFunc 是公仔道具的 usefunc（itemuse.go 分派）。
const dollUseFunc = "ITEM_useDoll"

// companionIDBase 是陪練實體編號起點（NPC 1,000,000 起、地上物另有範圍，呢度用 2,000,000 起）。
const companionIDBase = 2_000_000

// dollDef 是陪練公仔的道具定義（開機注入 game.Items，見 ensureDollDef）。
func dollDef() *data.ItemDef {
	return &data.ItemDef{
		ID: DollItemID, Name: "陪練公仔", SecretName: "陪練公仔",
		Memo:       "點擊免費召喚1名「金牌陪練」永久入隊助戰（不消耗公仔、不限時間，最多同時2名；可隨時踢除並再次點擊召喚，不可打排位及亂鬥）。陪練等級與轉生跟主人一樣。",
		UseFunc:    dollUseFunc,
		Image:      24316, // 願藏娃娃圖示
		Type:       data.ItemOther,
		Field:      2,    // 只在地圖用
		VanishDrop: true, // 擋交易/擺攤/寄放（丟棄另有攔截，唔會唔見）
		CanPetMail: false,
		MagicID:    -1,
	}
}

// ensureDollDef 把公仔定義注入道具表（各線共用同一份 game，只注入一次）。
func ensureDollDef(game *data.Game) {
	if game == nil {
		return
	}
	if game.Items == nil {
		game.Items = map[int]*data.ItemDef{}
	}
	if _, ok := game.Items[DollItemID]; !ok {
		game.Items[DollItemID] = dollDef()
	}
}

type starterStore interface {
	StarterPackClaimed(ctx context.Context, charID int64) (bool, error)
	StarterRideBooksClaimed(ctx context.Context, charID int64) (bool, error)
	ClaimStarterRideBooks(ctx context.Context, accountID, charID int64) (bool, error)
	ClaimStarterPackWithRideBooks(ctx context.Context, accountID, charID int64) (bool, error)
}

func (w *World) starter() starterStore {
	if ss, ok := w.db.(starterStore); ok {
		return ss
	}
	return nil
}

func (w *World) starterCfg() StarterConfig {
	cfg := w.Rules.Starter
	if cfg.DollMax < 1 {
		cfg.DollMax = 2
	}
	if cfg.DollMax > 2 {
		cfg.DollMax = 2
	}
	if cfg.DollLevelCap < 1 || cfg.DollLevelCap > MaxLevel {
		cfg.DollLevelCap = 100
	}
	if cfg.DollTransCap < 0 {
		cfg.DollTransCap = 0
	}
	if cfg.DollScale <= 0 {
		cfg.DollScale = 1
	}
	return cfg
}

// starterGrant 是新手包內容（公仔必派，config Items 之外）。
func (w *World) starterGrant() RewardGrant {
	cfg := w.starterCfg()
	items := append([]RewardItem{{ID: DollItemID, Count: 1}}, cfg.Items...)
	items = append(items, cfg.RideBooks...)
	return RewardGrant{Gold: cfg.Gold, Items: items}
}

// grantStarterPack 上線時派新手包（Enter 呼叫，送狀態之前）：
// 已領過跳過；背包/石幣放唔下就提示兼唔消耗資格，下次上線再派；
// 台賬原子登記成功先派獎，派完同步存檔（崩潰唔會重派又唔會唔見）。
func (w *World) grantStarterPack(e *entity) {
	cfg := w.starterCfg()
	if !cfg.Enabled || e.companionOf != nil {
		return
	}
	ss := w.starter()
	if ss == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	claimed, err := ss.StarterPackClaimed(ctx, e.char.ID)
	if err != nil {
		w.log.Error("查新手包台賬失敗", "char", e.name, "err", err)
		return
	}
	rideClaimed, err := ss.StarterRideBooksClaimed(ctx, e.char.ID)
	if err != nil {
		w.log.Error("查騎乘書台賬失敗", "char", e.name, "err", err)
		return
	}
	if claimed && rideClaimed {
		return
	}
	backfillBooks := claimed && !rideClaimed
	g := w.starterGrant()
	label := "新手包"
	if backfillBooks {
		g = RewardGrant{Items: append([]RewardItem{}, cfg.RideBooks...)}
		label = "常用騎乘書補送"
	}
	if reason := w.grantFits(e, g); reason != "" {
		w.sysMsg(e, label+"未領取："+reason+"，整理好後重新登入即可領取。", colorYellow)
		return
	}
	var ok bool
	if backfillBooks {
		ok, err = ss.ClaimStarterRideBooks(ctx, e.char.AccountID, e.char.ID)
	} else {
		ok, err = ss.ClaimStarterPackWithRideBooks(ctx, e.char.AccountID, e.char.ID)
	}
	if err != nil {
		w.log.Error("登記新手包台賬失敗", "char", e.name, "err", err)
		return
	}
	if !ok {
		return // 已領過（多線同時上線得一筆入到）
	}
	e.char.Gold += g.Gold
	for _, it := range g.Items {
		def := w.game.Items[it.ID]
		if def == nil {
			continue
		}
		for n := 0; n < it.Count; n++ {
			if w.addItem(e.inv, w.newItem(def)) < 0 {
				w.log.Error("派新手包時背包滿了（預檢後狀態變了）", "char", e.name, "item", it.ID)
				break
			}
		}
	}
	e.char.Items = e.inv.String()
	if err := w.db.SaveProgress(ctx, e.char); err != nil {
		w.log.Error("新手包存檔失敗（下線/定期存檔會再存）", "char", e.name, "err", err)
	}
	if backfillBooks {
		w.sysMsg(e, "收到常用騎乘書補送："+w.grantText(g)+"。寵物忠誠100時使用對應騎乘書，即可騎乘。", colorYellow)
	} else {
		w.sysMsg(e, "收到新手包："+w.grantText(g)+"。點擊道具欄的「陪練公仔」即可召喚金牌陪練入隊助戰！", colorYellow)
	}
}

// companionsOf 是 e 而家召喚緊的陪練（在隊伍入面、主人是 e）。
func (w *World) companionsOf(e *entity) []*entity {
	var out []*entity
	if e.party != nil {
		for _, m := range e.party.slots {
			if m != nil && m.companionOf == e {
				out = append(out, m)
			}
		}
	}
	return out
}

// useDoll 點擊陪練公仔：召喚一名金牌陪練入隊（唔消耗公仔）。
func (w *World) useDoll(e *entity) {
	cfg := w.starterCfg()
	if e.companionOf != nil || e.fight != nil || e.watch != nil || e.trade != nil {
		return
	}
	if e.isFollower() {
		w.sysMsg(e, "隊員不能召喚陪練，請隊長召喚或先離隊。", colorYellow)
		return
	}
	if n := len(w.companionsOf(e)); n >= cfg.DollMax {
		w.sysMsg(e, fmt.Sprintf("陪練已達上限（最多同時 %d 名），踢走一名後可再召喚。", cfg.DollMax), colorYellow)
		return
	}
	if e.party != nil && e.party.free() < 0 {
		w.sysMsg(e, "隊伍已滿，陪練入唔到隊。", colorYellow)
		return
	}
	c := w.newCompanion(e)
	w.addToFloor(c)
	w.announce(c)
	w.joinPartyMain(c, e)
	w.sysMsg(e, fmt.Sprintf("金牌陪練加入隊伍！（%d轉%d級，跟主人一樣）", c.char.Trans, c.char.Level), colorYellow)
}

// newCompanion 建立陪練實體：合成角色（唔入資料庫）、nopClient、空背包/寵物欄。
func (w *World) newCompanion(owner *entity) *entity {
	w.companionSeq++
	c := &entity{
		id: companionIDBase + w.companionSeq, kind: "player", name: "金牌陪練",
		sprite: 100010, floor: owner.floor, x: owner.x, y: owner.y, dir: owner.dir,
		client: nopClient{}, visible: map[int]bool{}, companionOf: owner,
		inv: &inventory{}, pets: parsePets(""), magic: &battle.MagicSkill{},
	}
	c.char = store.Character{Name: c.name, Sprite: c.sprite, HP: -1, MP: 100, Charm: 100, Luck: 3}
	w.syncCompanion(c)
	return c
}

// syncCompanion 把陪練等級/轉生同步主人，數值按等級與轉生換算：
// 基本狀態點數隨等級成長（約主人裸裝加點水平），每轉再加 50%（跟轉到尾都跟得上）。
// 主人升級/轉生後，陪練下場戰鬥同隊伍顯示即刻跟返（joinRoom/partyMember 呼叫）。
func (w *World) syncCompanion(c *entity) {
	owner := c.companionOf
	if owner == nil {
		return
	}
	cfg := w.starterCfg()
	lv := min(max(1, owner.char.Level), cfg.DollLevelCap)
	trans := min(max(0, owner.char.Trans), cfg.DollTransCap) // 最多 0轉（config 可調）
	c.char.Level, c.char.Trans = lv, trans
	grow := float64(lv-1) * (1 + 0.5*float64(trans)) * cfg.DollScale
	c.char.Vital = int((10 + 2*grow) * cfg.DollScale)
	c.char.Str = int((10 + 2*grow) * cfg.DollScale)
	c.char.Tgh = int((6 + 1.5*grow) * cfg.DollScale)
	c.char.Dex = int((6 + 1.5*grow) * cfg.DollScale)
	c.char.Earth, c.char.Water, c.char.Fire, c.char.Wind = owner.char.Earth, owner.char.Water, owner.char.Fire, owner.char.Wind
}

// despawnCompanion 陪練消失：離隊、離開樓層（踢走/主人下線/解散隊伍時）。
// 唔經 leaveParty 遞迴：直接摘走隊伍格位並通知隊員。
func (w *World) despawnCompanion(c *entity) {
	if c == nil || c.companionOf == nil {
		return
	}
	if p := c.party; p != nil {
		slot := -1
		for i, m := range p.slots {
			if m == c {
				slot = i
				p.slots[i] = nil
			}
		}
		c.party = nil
		alone := true
		for _, m := range p.slots {
			if m == nil {
				continue
			}
			if slot >= 0 {
				m.client.Send(&proto.PartyMember{Slot: slot})
			}
			alone = alone && m == p.leader()
		}
		if alone && p.leader() != nil {
			l := p.leader()
			p.slots[0], l.party = nil, nil
			w.broadcastMark(l)
		}
	}
	w.removeFromFloor(c)
	c.companionOf = nil
}

// despawnCompanionsOf 主人下線/解散前收走全部陪練。
func (w *World) despawnCompanionsOf(e *entity) {
	for _, c := range w.companionsOf(e) {
		w.despawnCompanion(c)
	}
}

// companionCommand 陪練每回合 AI：隊友 HP 低過 35% 就治療（扣 MP），
// 否則攻擊血量最低的敵人。冇敵人就待機。
func (w *World) companionCommand(c *entity) battle.Command {
	ft := c.fight
	b := ft.b
	me := b.F[ft.slot]
	if me == nil || !me.Alive() {
		return battle.Command{Kind: battle.None}
	}
	// 治療：我方（同邊）活人 HP < 35%，陪練 MP >= 15
	if me.MP >= 15 {
		var hurt *battle.Fighter
		for _, f := range b.F {
			if f == nil || !f.Alive() || f.Slot/battle.SideOffset != ft.slot/battle.SideOffset {
				continue
			}
			if f.HP*100 < f.MaxHP*35 && (hurt == nil || f.HP*100/f.MaxHP < hurt.HP*100/hurt.MaxHP) {
				hurt = f
			}
		}
		if hurt != nil {
			me.MP -= 15
			heal := 60 + c.char.Level*4 + c.char.Trans*100
			return battle.Command{Kind: battle.UseItem, Target: hurt.Slot,
				ItemFunc: "ITEM_useRecovery", ItemArg: fmt.Sprintf("体%d", heal),
				ItemName: "陪練治療", ItemSlot: -1}
		}
	}
	var target *battle.Fighter
	for _, f := range b.F {
		if f == nil || !f.Alive() || f.Slot/battle.SideOffset == ft.slot/battle.SideOffset {
			continue
		}
		if target == nil || f.HP < target.HP {
			target = f
		}
	}
	if target == nil {
		return battle.Command{Kind: battle.None}
	}
	return battle.Command{Kind: battle.Attack, Target: target.Slot}
}

// fillCompanionCommands 結算前幫陪練落指令（tryResolve 呼叫）。
func (w *World) fillCompanionCommands(room *battleRoom) {
	for _, m := range room.members {
		if m.companionOf != nil && m.fight != nil && m.fight.cmd == nil {
			cmd := w.companionCommand(m)
			m.fight.cmd = &cmd
		}
	}
}

// companionKillCredit：敵人係 e 的陪練打倒的，經驗計返俾主人 e（唔搶經驗）。
func (w *World) companionKillCredit(e *entity, ft *fight, killedBy int) bool {
	killer := ft.room.member(killedBy)
	return killer != nil && killer.companionOf == e
}
