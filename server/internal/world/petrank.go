package world

// 寵物排行榜（額外新功能，原版沒有；介面同文案都係本服原創，只借「按品種分榜、頭三名有加成」嘅機制概念）。
//
// 品種：遊戲資料冇「家族/系」欄位，所以唔虛構家族——品種鍵 = Pet.TempNo（0 時用名字 hash 做負數鍵），
// 顯示名 = 寵物原名（Name）。客戶端品種清單可搜尋、可捲動，誠實咁列晒有寵物嘅品種。
//
// 入榜範圍：只計身上寵物（petBag.Pets）+ 寄放寵物（petBag.Pool）。
// 排除：GM/admin 帳號（config gms）嘅全部寵物、Away（寵物郵件飛咗出去，唔喺主人手上）、
// Guard（家族守護獸，屬家族唔屬個人，唔入個人榜）。GM 寵物唔入榜亦冇排行加成。
// 陪練公仔唔係 Pet（starter.go 嘅實體），天然唔入榜。
//
// 排名數值（防回饋迴路）：一律用加成前原始值 p.derive()（只睇 Vital/Str/Tgh/Dex），
// 唔計寵物身上道具、唔計排行榜加成本身——加成唔會令自己排名再升。
// 總戰力 = HP/4 + 攻 + 防 + 敏（derive 出嚟嘅整數，HP 整除 4）。
// 每個品種四張榜（總戰力/最高攻/最高防/最高敏）各頭 3 名。
// 同分 tie-break（deterministic）：榜值高 → 等級高 → 轉生多 → 角色 ID 細 → 身上先過寄放 → 格位細。
//
// 防多開：同一品種同一張榜，同一帳號只計佢最高嗰隻（accountID 嚟自 Character；
// 線上實體用 e.char.AccountID）。限制：離線角色冇 IP 資料，同一 IP 多帳號無法辨識，
// 呢度只做到同帳號限制，唔聲稱做到同 IP 限制。
//
// 資料：全部角色（store.AllCharacters）+ 線上實體覆寫未存檔狀態。快照 TTL 30 秒，
// petsChanged 時失效（下次用先重算）；衍生資料，唔開 DB 表。加成身份用
// (charID, 身上/寄放, 格位) 認，交易/換主人後經 petsChanged 失效重算即反映新主人。
//
// 加成（服務端權威，config rules.petRank，預設見 DefaultPetRankConfig）：
//   - 總戰力頭 1/2/3：出戰時五抗（毒/眠/石/醉/亂，唔包麻痹）各 +15/+10/+5 點。
//   - 騎住總戰力頭 1/2/3：主人五抗各 +15/+10/+5 點（構想寫嘅 % 一律當抗性點數，唔係百分比）。
//   - 單項頭 1/2/3：該項（攻/防/敏）+5%/+3%/+2%，百分比計喺「含寵物道具、未計排行加成」
//     嘅最終值上（整數截尾），同總戰力加成疊加；騎寵嘅單項加成加喺坐騎數值（mount）上。
//   - 光環：BattleFighter.auraRank 帶總戰力名次（出戰寵物；騎住上榜寵嘅主人亦有），客戶端畫排行徽章。

import (
	"context"
	"fmt"
	"hash/fnv"
	"sort"
	"strings"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/proto"
)

const petRankTTL = 30 * time.Second

var petRankBoards = []string{"total", "atk", "def", "agi"}

// petRankFiveResist 是五抗喺 battle.Fighter.Resist 嘅下标（St* 常數）：毒/眠/石/醉/亂，唔包麻痹。
// 寵物 Pet.Resist[6] 順序係毒/麻/眠/石/醉/亂（petFromFighter 對應 Resist[i+1]），顯示時照原順序送。
var petRankFiveResist = []int{battle.StPoison, battle.StSleep, battle.StStone, battle.StDrunk, battle.StConfusion}

type petRankKey struct {
	charID int64
	loc    string // "carried" 身上 / "pool" 寄放
	index  int
}

type petRankBonus struct {
	TotalRank int // 總戰力名次 1..3，0 冇
	AtkRank   int
	DefRank   int
	AgiRank   int
}

func (b petRankBonus) statRank(board string) int {
	switch board {
	case "atk":
		return b.AtkRank
	case "def":
		return b.DefRank
	case "agi":
		return b.AgiRank
	}
	return 0
}

type petRankCandidate struct {
	key         petRankKey
	accountID   int64
	ownerName   string
	species     int
	speciesName string
	pet         Pet // 副本（快照當刻嘅值）
	hp          int
	atk         int
	def         int
	agi         int
	total       int
}

func (c *petRankCandidate) value(board string) int {
	switch board {
	case "atk":
		return c.atk
	case "def":
		return c.def
	case "agi":
		return c.agi
	}
	return c.total
}

type petRankSnapshot struct {
	at      time.Time
	species []proto.PetRankSpecies
	boards  map[int]map[string][]*petRankCandidate // species → board → 頭3
	bonuses map[petRankKey]petRankBonus
}

type petRankState struct {
	snap    *petRankSnapshot
	dirty   bool
	lastReq map[int]time.Time
}

func (w *World) petRankState() *petRankState {
	if w.petRank == nil {
		w.petRank = &petRankState{dirty: true, lastReq: map[int]time.Time{}}
	}
	return w.petRank
}

// petRankInvalidate：寵物欄變咗（petsChanged）就標記快照過期，下次用先重算，唔即刻查庫。
func (w *World) petRankInvalidate() {
	if w.petRank != nil {
		w.petRank.dirty = true
	}
}

// petRankSpeciesKey：品種鍵 = TempNo；TempNo 為 0（舊資料/特殊寵）時用名字 hash 做負數鍵，唔同真 TempNo 撞。
func petRankSpeciesKey(p *Pet) int {
	if p.TempNo != 0 {
		return p.TempNo
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(p.Name))
	return -int(h.Sum32()%1_000_000_000) - 1
}

// petRankTotal 是總戰力公式：HP/4 + 攻 + 防 + 敏（derive 整數，HP 整除 4）。
func petRankTotal(hp, atk, def, agi int) int { return hp/4 + atk + def + agi }

func (w *World) petRankSnapshot() *petRankSnapshot {
	st := w.petRankState()
	now := w.now()
	if st.snap != nil && !st.dirty && now.Sub(st.snap.at) < petRankTTL {
		return st.snap
	}
	st.snap = w.buildPetRankSnapshot(now)
	st.dirty = false
	return st.snap
}

// petRankGMAccountIDs 把 config gms 帳號名換成帳號 ID，離線角色都排除得到。
// 帳號未註冊就查唔到，略過（冇角色自然冇寵物入榜）。
func (w *World) petRankGMAccountIDs() map[int64]bool {
	ids := map[int64]bool{}
	rs, ok := w.db.(interface {
		RewardAccountID(ctx context.Context, name string) (int64, error)
	})
	if !ok {
		return ids
	}
	for name, isGM := range w.GMs {
		if !isGM {
			continue
		}
		if id, err := rs.RewardAccountID(context.Background(), name); err == nil && id != 0 {
			ids[id] = true
		}
	}
	return ids
}

func (w *World) buildPetRankSnapshot(now time.Time) *petRankSnapshot {
	snap := &petRankSnapshot{at: now, species: []proto.PetRankSpecies{},
		boards: map[int]map[string][]*petRankCandidate{}, bonuses: map[petRankKey]petRankBonus{}}
	if !w.Rules.PetRank.Enabled {
		return snap
	}
	type source struct {
		accountID int64
		ownerName string
		bag       *petBag
	}
	gmAccountIDs := w.petRankGMAccountIDs()
	sources := map[int64]source{}
	if w.db != nil {
		chars, err := w.db.AllCharacters(context.Background())
		if err != nil {
			if w.log != nil {
				w.log.Error("寵物排行榜讀全部角色失敗，只用線上資料", "err", err)
			}
		} else {
			for _, c := range chars {
				if gmAccountIDs[c.AccountID] {
					continue // GM/admin 寵物唔入榜
				}
				sources[c.ID] = source{accountID: c.AccountID, ownerName: c.Name, bag: parsePets(c.Pets)}
			}
		}
	}
	// 線上實體覆寫：未存檔嘅寵物欄狀態以線上為準（交易/升級即時反映，唔等存檔）。
	for _, e := range w.players {
		if e == nil || e.pets == nil || e.companionOf != nil {
			continue
		}
		if e.gm || w.GMs[strings.ToLower(e.account)] || gmAccountIDs[e.char.AccountID] {
			delete(sources, e.char.ID) // GM/admin 線上覆寫都唔入榜，連 DB 來源一齊剔走
			continue
		}
		sources[e.char.ID] = source{accountID: e.char.AccountID, ownerName: e.name, bag: e.pets}
	}

	var all []*petRankCandidate
	add := func(charID int64, src source, loc string, index int, p *Pet) {
		if p == nil || p.Away || p.Guard || p.StarterPet {
			return
		}
		d := p.derive() // 加成前原始值：唔計道具、唔計排行加成
		all = append(all, &petRankCandidate{
			key:       petRankKey{charID: charID, loc: loc, index: index},
			accountID: src.accountID, ownerName: src.ownerName,
			species: petRankSpeciesKey(p), speciesName: p.Name, pet: *p,
			hp: d.HP, atk: d.Atk, def: d.Def, agi: d.Quick,
			total: petRankTotal(d.HP, d.Atk, d.Def, d.Quick),
		})
	}
	for charID, src := range sources {
		if src.bag == nil {
			continue
		}
		for i, p := range src.bag.Pets {
			add(charID, src, "carried", i, p)
		}
		for i, p := range src.bag.Pool {
			add(charID, src, "pool", i, p)
		}
	}

	bySpecies := map[int][]*petRankCandidate{}
	for _, c := range all {
		bySpecies[c.species] = append(bySpecies[c.species], c)
	}
	for species, list := range bySpecies {
		// 品種顯示名：同 TempNo 理論上同名；萬一唔同，揀出現最多嘅（同數揀字典序細嘅，deterministic）
		names := map[string]int{}
		sprite := 0
		for _, c := range list {
			names[c.speciesName]++
			if sprite == 0 {
				sprite = c.pet.Sprite
			}
		}
		bestName, bestCount := "", -1
		for name, n := range names {
			if n > bestCount || (n == bestCount && name < bestName) {
				bestName, bestCount = name, n
			}
		}
		snap.species = append(snap.species, proto.PetRankSpecies{Species: species, Name: bestName, Count: len(list), Sprite: sprite})
		snap.boards[species] = map[string][]*petRankCandidate{}
		for _, board := range petRankBoards {
			sorted := append([]*petRankCandidate(nil), list...)
			sort.SliceStable(sorted, func(i, j int) bool {
				a, b := sorted[i], sorted[j]
				if a.value(board) != b.value(board) {
					return a.value(board) > b.value(board)
				}
				if a.pet.Level != b.pet.Level {
					return a.pet.Level > b.pet.Level
				}
				if a.pet.Trans != b.pet.Trans {
					return a.pet.Trans > b.pet.Trans
				}
				if a.key.charID != b.key.charID {
					return a.key.charID < b.key.charID
				}
				if a.key.loc != b.key.loc {
					return a.key.loc == "carried"
				}
				return a.key.index < b.key.index
			})
			// 防多開：同品種同榜同帳號只計最高嗰隻（accountID 0 當每角色獨立，唔誤併）
			seenAccount := map[int64]bool{}
			top := []*petRankCandidate{}
			for _, c := range sorted {
				acc := c.accountID
				if acc == 0 {
					acc = -c.key.charID
				}
				if seenAccount[acc] {
					continue
				}
				seenAccount[acc] = true
				top = append(top, c)
				if len(top) == 3 {
					break
				}
			}
			snap.boards[species][board] = top
			for i, c := range top {
				bonus := snap.bonuses[c.key]
				switch board {
				case "total":
					bonus.TotalRank = i + 1
				case "atk":
					bonus.AtkRank = i + 1
				case "def":
					bonus.DefRank = i + 1
				case "agi":
					bonus.AgiRank = i + 1
				}
				snap.bonuses[c.key] = bonus
			}
		}
	}
	sort.Slice(snap.species, func(i, j int) bool {
		if snap.species[i].Name != snap.species[j].Name {
			return snap.species[i].Name < snap.species[j].Name
		}
		return snap.species[i].Species < snap.species[j].Species
	})
	return snap
}

// petRankBonusFor 是身上第 idx 格寵物而家嘅排行加成（冇上榜/功能關閉回零值）。
func (w *World) petRankBonusFor(e *entity, idx int) petRankBonus {
	if !w.Rules.PetRank.Enabled || e == nil || idx < 0 || e.gm || w.GMs[strings.ToLower(e.account)] {
		return petRankBonus{} // GM/admin 冇排行加成（快照已排除，呢度再擋一層）
	}
	return w.petRankSnapshot().bonuses[petRankKey{charID: e.char.ID, loc: "carried", index: idx}]
}

// petRankApplyStats 把單項百分比加成加到攻/防/敏上（百分比計喺傳入值，整數截尾）。
func (w *World) petRankApplyStats(bonus petRankBonus, atk, def, agi int) (int, int, int) {
	cfg := w.Rules.PetRank
	apply := func(v, rank int) int {
		if rank < 1 || rank > 3 {
			return v
		}
		return v + v*cfg.StatPct[rank-1]/100
	}
	return apply(atk, bonus.AtkRank), apply(def, bonus.DefRank), apply(agi, bonus.AgiRank)
}

// petRankApplyResist 把五抗加成加到 Fighter.Resist（毒/眠/石/醉/亂，唔包麻痹）。
func petRankApplyResist(f *battle.Fighter, points int) {
	if points == 0 {
		return
	}
	for _, st := range petRankFiveResist {
		f.Resist[st] += points
	}
}

func (w *World) petRankBonusText(bonus petRankBonus) string {
	cfg := w.Rules.PetRank
	text := ""
	add := func(s string) {
		if text != "" {
			text += "；"
		}
		text += s
	}
	if bonus.TotalRank >= 1 && bonus.TotalRank <= 3 {
		add(fmt.Sprintf("总战力第%d：出战五抗+%d，骑乘主人五抗+%d",
			bonus.TotalRank, cfg.TotalResist[bonus.TotalRank-1], cfg.RideResist[bonus.TotalRank-1]))
	}
	for _, it := range []struct {
		board, label string
		rank         int
	}{{"atk", "攻击", bonus.AtkRank}, {"def", "防御", bonus.DefRank}, {"agi", "敏捷", bonus.AgiRank}} {
		if it.rank >= 1 && it.rank <= 3 {
			add(fmt.Sprintf("%s第%d：%s+%d%%", it.label, it.rank, it.label, cfg.StatPct[it.rank-1]))
		}
	}
	if text == "" {
		return "无加成"
	}
	return text
}

// petRankGrowth 是成長表三行（順序攻/防/敏/HP，同 petExt）：1級初值、每級成長（×100）、140級預測。
// 140預測 = 而家原始值 + 每級成長 × (140 − 等級)，等級到/過 140 就係而家值（cap）。
func (w *World) petRankGrowth(c *petRankCandidate) (init, grow, predict []int) {
	ext := w.petExt(&c.pet)
	pad := func(v []int) []int {
		out := []int{0, 0, 0, 0}
		copy(out, v)
		return out
	}
	init, grow = pad(ext.Init), pad(ext.Grow)
	cur := []int{c.atk, c.def, c.agi, c.hp}
	predict = make([]int, 4)
	levels := max(0, 140-c.pet.Level)
	for i := range predict {
		predict[i] = cur[i] + grow[i]*levels/100
	}
	return init, grow, predict
}

// PetRank 是排行榜入口（session 分派 PetRankReq）：species 0/唔存在就揀清單第一個品種。
func (w *World) PetRank(charID, species int) {
	w.Do(func() {
		e := w.players[charID]
		if e == nil {
			return
		}
		st := w.petRankState()
		now := w.now()
		if last, ok := st.lastReq[charID]; ok && now.Sub(last) < 250*time.Millisecond {
			return // 防刷：太密就靜默（畫面上有上一份）
		}
		st.lastReq[charID] = now
		snap := w.petRankSnapshot()
		msg := &proto.PetRankBoard{Enabled: w.Rules.PetRank.Enabled,
			Species: snap.species, Entries: []proto.PetRankEntry{}}
		if msg.Species == nil {
			msg.Species = []proto.PetRankSpecies{}
		}
		selected := species
		if _, ok := snap.boards[selected]; !ok {
			selected = 0
			if len(snap.species) > 0 {
				selected = snap.species[0].Species
			}
		}
		msg.Selected = selected
		for _, board := range petRankBoards {
			for i, c := range snap.boards[selected][board] {
				bonus := snap.bonuses[c.key]
				init, grow, predict := w.petRankGrowth(c)
				msg.Entries = append(msg.Entries, proto.PetRankEntry{
					Rank: i + 1, Board: board, Species: c.species,
					PetName: c.pet.Name, FreeName: c.pet.FreeName, OwnerName: c.ownerName,
					Level: c.pet.Level, Trans: c.pet.Trans, Sprite: c.pet.Sprite,
					HP: c.hp, Atk: c.atk, Def: c.def, Agi: c.agi, Total: c.total,
					Attrs:  append([]int(nil), c.pet.Attr[:]...),
					Resist: append([]int(nil), c.pet.Resist[:]...),
					Bonus:  w.petRankBonusText(bonus), TotalRank: bonus.TotalRank,
					StatRank: bonus.statRank(board), Init: init, Grow: grow, Predict: predict,
				})
			}
		}
		e.client.Send(msg)
	})
}
