package world

// 寵物排行榜測試：唔依賴 gamedata（手砌 World + 真 sqlite），
// 覆蓋頭三名/品種、身上+寄放、Away/Guard 排除、防回饋迴路、疊加、
// 五抗（出戰+騎乘）、同帳號限制、tie-break、交易換主人重算。

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"sa/server/internal/battle"
	"sa/server/internal/data"
	"sa/server/internal/proto"
	"sa/server/internal/store"
)

func prWorld(t *testing.T) (*World, store.Store) {
	t.Helper()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "pr.db"))
	if err != nil {
		t.Fatal(err)
	}
	w := &World{
		game: &data.Game{
			Battle: &data.BattleData{Temps: map[int]*data.EnemyTemp{}, Skills: map[int]*data.Skill{}},
			Items:  map[int]*data.ItemDef{999: {ID: 999, Name: "測試道具"}},
			Ride:   &data.Ride{},
		},
		db: db, log: slog.New(slog.NewTextHandler(io.Discard, nil)),
		cmds: make(chan func(), 1024), players: map[int]*entity{},
		now: time.Now, saves: make(chan func(), 4096), wake: make(chan struct{}, 1),
		Rules: DefaultRules(),
	}
	go func() {
		for f := range w.saves {
			f()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	go w.Run(ctx)
	t.Cleanup(func() { cancel(); db.Close() })
	return w, db
}

func prPet(temp int, name string, level, vit, str, tgh, dex int) *Pet {
	p := &Pet{TempNo: temp, Name: name, Sprite: 100001, Level: level, HP: 99999,
		Vital: vit, Str: str, Tgh: tgh, Dex: dex, Alloc: [4]int{10, 10, 10, 10},
		Attr: [4]int{10, 20, 30, 40}, Resist: [6]int{1, 2, 3, 4, 5, 6}, ModAI: 100}
	for i := range p.Skills {
		p.Skills[i] = -1
	}
	return p
}

// prChar 建角色（accountID 0 = 新帳號）；online 時放入 w.players（覆寫未存檔狀態）。
func prChar(t *testing.T, w *World, db store.Store, accountID int64, name string, bag *petBag, online bool) (store.Character, *fakeClient) {
	t.Helper()
	if accountID == 0 {
		acc, err := db.CreateAccount(context.Background(), name, "pw", "")
		if err != nil {
			t.Fatal(err)
		}
		accountID = acc.ID
	}
	c, err := db.CreateCharacter(context.Background(), store.Character{
		AccountID: accountID, Name: name, Sprite: 100000, Level: 50, Floor: 1000, X: 47, Y: 82,
		Vital: 20, Str: 20, Tgh: 10, Dex: 10, Earth: 10, Charm: 100, Pets: bag.String()})
	if err != nil {
		t.Fatal(err)
	}
	cl := &fakeClient{}
	if online {
		e := &entity{id: int(c.ID), kind: "player", name: name, sprite: 100000, client: cl,
			char: c, pets: bag, inv: &inventory{}, visible: map[int]bool{}}
		w.Do(func() { w.players[e.id] = e })
	}
	return c, cl
}

func prBag(carried ...*Pet) *petBag {
	b := &petBag{Battle: -1, Ride: -1}
	copy(b.Pets[:], carried)
	return b
}

func prBoard(t *testing.T, w *World, species int, board string) []*petRankCandidate {
	t.Helper()
	var out []*petRankCandidate
	w.Do(func() { out = w.petRankSnapshot().boards[species][board] })
	return out
}

func prOwners(list []*petRankCandidate) []string {
	out := []string{}
	for _, c := range list {
		out = append(out, c.ownerName)
	}
	return out
}

func TestPetRankTop3PerSpeciesCarriedAndPoolOnly(t *testing.T) {
	w, db := prWorld(t)
	strong := func(n int) *Pet {
		return prPet(10, "測試獸", 100, 10000+n*1000, 10000+n*1000, 10000+n*1000, 10000+n*1000)
	}
	prChar(t, w, db, 0, "pra", prBag(strong(5)), false)
	poolBag := prBag()
	poolBag.Pool = []*Pet{strong(4)} // 寄放嘅都入榜
	prChar(t, w, db, 0, "prb", poolBag, false)
	prChar(t, w, db, 0, "prc", prBag(strong(3)), false)
	prChar(t, w, db, 0, "prd", prBag(strong(2)), false)
	away := strong(99)
	away.Away = true // 寵物郵件飛咗出去，唔入榜
	guard := strong(98)
	guard.Guard = true // 家族守護獸，唔入個人榜
	prChar(t, w, db, 0, "pre", prBag(away, guard), false)
	prChar(t, w, db, 0, "prf", prBag(prPet(20, "另一獸", 100, 50000, 50000, 50000, 50000)), false)

	top := prBoard(t, w, 10, "total")
	if got := prOwners(top); len(got) != 3 || got[0] != "pra" || got[1] != "prb" || got[2] != "prc" {
		t.Fatalf("品種10總戰力頭三應係 pra/prb(寄放)/prc，得到 %v", got)
	}
	if top[1].key.loc != "pool" {
		t.Errorf("prb 應係寄放位置，得到 %q", top[1].key.loc)
	}
	// 總戰力公式：HP/4+攻+防+敏
	c := top[0]
	if c.total != c.hp/4+c.atk+c.def+c.agi {
		t.Errorf("總戰力公式唔啱：%d vs %d", c.total, c.hp/4+c.atk+c.def+c.agi)
	}
	// 另一品種獨立分榜；品種清單 count 唔計 Away/Guard
	var species []proto.PetRankSpecies
	w.Do(func() { species = w.petRankSnapshot().species })
	counts := map[int]int{}
	for _, s := range species {
		counts[s.Species] = s.Count
	}
	if counts[10] != 4 || counts[20] != 1 {
		t.Errorf("品種數量應係 10→4（唔計 Away/Guard）、20→1，得到 %v", counts)
	}
	if got := prOwners(prBoard(t, w, 20, "atk")); len(got) != 1 || got[0] != "prf" {
		t.Errorf("品種20攻擊榜應只有 prf，得到 %v", got)
	}
}

func TestPetRankAccountLimit(t *testing.T) {
	w, db := prWorld(t)
	acc, err := db.CreateAccount(context.Background(), "prmulti", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	mk := func(n int) *Pet {
		return prPet(10, "測試獸", 100, 10000+n*1000, 10000+n*1000, 10000+n*1000, 10000+n*1000)
	}
	prChar(t, w, db, acc.ID, "prmulti1", prBag(mk(9)), false) // 同帳號最強
	prChar(t, w, db, acc.ID, "prmulti2", prBag(mk(8)), false) // 同帳號第二強：唔入榜
	prChar(t, w, db, 0, "prother1", prBag(mk(7)), false)
	prChar(t, w, db, 0, "prother2", prBag(mk(6)), false)
	got := prOwners(prBoard(t, w, 10, "total"))
	want := []string{"prmulti1", "prother1", "prother2"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("同帳號只計最高一隻，頭三應係 %v，得到 %v", want, got)
	}
}

func TestPetRankTieBreak(t *testing.T) {
	w, db := prWorld(t)
	same := func(level, trans int) *Pet {
		p := prPet(10, "測試獸", level, 10000, 10000, 10000, 10000)
		p.Trans = trans
		return p
	}
	prChar(t, w, db, 0, "prtie1", prBag(same(90, 2)), false)  // 等級低啲
	prChar(t, w, db, 0, "prtie2", prBag(same(100, 0)), false) // 等級高、轉生少
	prChar(t, w, db, 0, "prtie3", prBag(same(100, 1)), false) // 等級高、轉生多 → 第一
	prChar(t, w, db, 0, "prtie4", prBag(same(100, 1)), false) // 同 prtie3，角色ID大 → 排後
	got := prOwners(prBoard(t, w, 10, "total"))
	want := []string{"prtie3", "prtie4", "prtie2"}
	if len(got) != 3 || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Fatalf("tie-break 應係等級→轉生→角色ID，頭三 %v，得到 %v", want, got)
	}
}

func TestPetRankBonusesStackingResistAndNoFeedback(t *testing.T) {
	w, db := prWorld(t)
	best := prPet(10, "測試獸", 100, 20000, 20000, 20000, 20000) // 總戰力+攻都第一
	ca, _ := prChar(t, w, db, 0, "prbest", prBag(best), true)
	second := prPet(10, "測試獸", 100, 19000, 19000, 19000, 19000)
	// 第二名身上道具攻+10000：排名唔計道具，唔可以靠道具爬頭（防回饋/防道具灌水）
	second.Items = make([]*Item, 7)
	second.Items[0] = &Item{ID: 999}
	second.Items[0].Mods[0] = 10000 // ModAtk
	prChar(t, w, db, 0, "prsecond", prBag(second), false)

	top := prBoard(t, w, 10, "atk")
	if len(top) < 2 || top[0].ownerName != "prbest" || top[1].ownerName != "prsecond" {
		t.Fatalf("攻擊榜唔應計道具，頭二應係 prbest/prsecond，得到 %v", prOwners(top))
	}
	raw := best.derive()
	if top[0].atk != raw.Atk || top[0].total != petRankTotal(raw.HP, raw.Atk, raw.Def, raw.Quick) {
		t.Errorf("排名值應係加成前原始值 atk=%d total=%d，得到 atk=%d total=%d",
			raw.Atk, petRankTotal(raw.HP, raw.Atk, raw.Def, raw.Quick), top[0].atk, top[0].total)
	}

	var pf, owner *battle.Fighter
	w.Do(func() {
		e := w.players[int(ca.ID)]
		e.pets.Battle = 0
		pf = w.petFighter(e, 0, 5)
		e.pets.Ride = 0
		owner = w.playerFighter(e, 0)
	})
	// 單項疊加：攻第一 +5%（計喺含道具最終值，呢隻冇道具）
	if want := raw.Atk + raw.Atk*5/100; pf.Atk != want {
		t.Errorf("出戰攻應係原始+5%%=%d，得到 %d", want, pf.Atk)
	}
	// 總戰力第一：五抗 +15（毒/眠/石/醉/亂），麻痹唔加；光環名次 1
	for _, st := range petRankFiveResist {
		base := best.Resist[st-1]
		if pf.Resist[st] != base+15 {
			t.Errorf("出戰五抗 st=%d 應係 %d，得到 %d", st, base+15, pf.Resist[st])
		}
	}
	if pf.Resist[battle.StParalysis] != best.Resist[1] {
		t.Errorf("麻痹抗唔應加，得到 %d", pf.Resist[battle.StParalysis])
	}
	if pf.AuraRank != 1 {
		t.Errorf("出戰光環名次應係 1，得到 %d", pf.AuraRank)
	}
	// 騎乘：主人五抗 +15、麻痹唔加、光環 1；坐騎攻 +5%
	for _, st := range petRankFiveResist {
		if owner.Resist[st] != 15 {
			t.Errorf("騎乘主人五抗 st=%d 應係 15，得到 %d", st, owner.Resist[st])
		}
	}
	if owner.Resist[battle.StParalysis] != 0 || owner.AuraRank != 1 {
		t.Errorf("騎乘主人麻痹抗應係 0、光環 1，得到 %d/%d", owner.Resist[battle.StParalysis], owner.AuraRank)
	}
	if owner.Ride == nil || owner.Ride.Atk != raw.Atk+raw.Atk*5/100 {
		t.Errorf("坐騎攻應含單項+5%%，得到 %+v", owner.Ride)
	}
	// 防回饋迴路：用過加成之後重算，排名值同名次不變
	w.Do(func() { w.petRankInvalidate() })
	top2 := prBoard(t, w, 10, "total")
	if top2[0].ownerName != "prbest" || top2[0].total != top[0].total || top2[0].atk != raw.Atk {
		t.Errorf("加成唔應改變排名：%+v", top2[0])
	}
}

func TestPetRankTradeOwnerChangeRecalc(t *testing.T) {
	w, db := prWorld(t)
	best := prPet(10, "測試獸", 100, 20000, 20000, 20000, 20000)
	ca, _ := prChar(t, w, db, 0, "prseller", prBag(best), true)
	cb, _ := prChar(t, w, db, 0, "prbuyer", prBag(), true)
	if got := prOwners(prBoard(t, w, 10, "total")); len(got) != 1 || got[0] != "prseller" {
		t.Fatalf("交易前榜首應係 prseller，得到 %v", got)
	}
	// 模擬交易：寵物由 A 搬去 B，兩邊 petsChanged（真交易流程都係咁，trade.go）
	w.Do(func() {
		a, b := w.players[int(ca.ID)], w.players[int(cb.ID)]
		b.pets.Pets[0] = a.pets.Pets[0]
		a.pets.Pets[0] = nil
		w.petsChanged(a)
		w.petsChanged(b)
	})
	if got := prOwners(prBoard(t, w, 10, "total")); len(got) != 1 || got[0] != "prbuyer" {
		t.Fatalf("交易後榜首應即刻變 prbuyer（失效重算），得到 %v", got)
	}
	var bonusA, bonusB petRankBonus
	w.Do(func() {
		bonusA = w.petRankBonusFor(w.players[int(ca.ID)], 0)
		bonusB = w.petRankBonusFor(w.players[int(cb.ID)], 0)
	})
	if bonusA.TotalRank != 0 || bonusB.TotalRank != 1 {
		t.Errorf("加成應跟新主人：A=%+v B=%+v", bonusA, bonusB)
	}
}

func TestPetRankBoardMessageAndGrowth(t *testing.T) {
	w, db := prWorld(t)
	p := prPet(10, "測試獸", 100, 20000, 20000, 20000, 20000)
	p.FreeName = "小測"
	c, cl := prChar(t, w, db, 0, "prboard", prBag(p), true)
	w.PetRank(int(c.ID), 10)
	board, ok := find[*proto.PetRankBoard](cl.take())
	if !ok || !board.Enabled || board.Selected != 10 || len(board.Species) != 1 {
		t.Fatalf("應收到排行榜訊息：%+v", board)
	}
	if len(board.Entries) != 4 { // 四張榜各 1 隻
		t.Fatalf("應有 4 條 entries（四榜各一），得到 %d", len(board.Entries))
	}
	e := board.Entries[0]
	if e.Board != "total" || e.Rank != 1 || e.OwnerName != "prboard" || e.FreeName != "小測" || e.TotalRank != 1 {
		t.Errorf("榜首 entry 唔啱：%+v", e)
	}
	if len(e.Attrs) != 4 || len(e.Resist) != 6 || len(e.Init) != 4 || len(e.Grow) != 4 || len(e.Predict) != 4 {
		t.Errorf("attrs/resist/成長表長度唔啱：%+v", e)
	}
	// 140預測 = 而家 + 每級成長×(140-100)
	cur := []int{e.Atk, e.Def, e.Agi, e.HP}
	for i := range cur {
		if want := cur[i] + e.Grow[i]*40/100; e.Predict[i] != want {
			t.Errorf("140預測[%d] 應係 %d，得到 %d", i, want, e.Predict[i])
		}
	}
	if e.Bonus == "" {
		t.Errorf("應有加成文字")
	}
}

func TestPetRankDisabled(t *testing.T) {
	w, db := prWorld(t)
	w.Do(func() { w.Rules.PetRank.Enabled = false })
	c, cl := prChar(t, w, db, 0, "proff", prBag(prPet(10, "測試獸", 100, 20000, 20000, 20000, 20000)), true)
	w.PetRank(int(c.ID), 10)
	board, ok := find[*proto.PetRankBoard](cl.take())
	if !ok || board.Enabled || len(board.Entries) != 0 || len(board.Species) != 0 {
		t.Fatalf("關閉時應回 enabled=false 空榜：%+v", board)
	}
	var bonus petRankBonus
	w.Do(func() { bonus = w.petRankBonusFor(w.players[int(c.ID)], 0) })
	if bonus != (petRankBonus{}) {
		t.Errorf("關閉時唔應有加成：%+v", bonus)
	}
}

func TestPetRankExcludesGMAdmin(t *testing.T) {
	w, db := prWorld(t)
	w.Do(func() { w.GMs = map[string]bool{"admin": true} })
	strongest := prPet(10, "測試獸", 100, 90000, 90000, 90000, 90000)
	adminBag := prBag(strongest)
	adminBag.Pool = []*Pet{prPet(10, "測試獸", 100, 80000, 80000, 80000, 80000)} // 寄放都唔入榜
	acc, err := db.CreateAccount(context.Background(), "admin", "pw", "")
	if err != nil {
		t.Fatal(err)
	}
	adminChar, _ := prChar(t, w, db, acc.ID, "adminchar", adminBag, true)
	w.Do(func() {
		e := w.players[int(adminChar.ID)]
		e.account, e.gm = "admin", true
	})
	playerChar, _ := prChar(t, w, db, 0, "prplayer", prBag(prPet(10, "測試獸", 100, 20000, 20000, 20000, 20000)), true)

	for _, board := range petRankBoards {
		if got := prOwners(prBoard(t, w, 10, board)); len(got) != 1 || got[0] != "prplayer" {
			t.Fatalf("%s 榜應只有非 GM 玩家 prplayer，得到 %v", board, got)
		}
	}
	var species []proto.PetRankSpecies
	var adminBonus, playerBonus petRankBonus
	w.Do(func() {
		species = w.petRankSnapshot().species
		adminBonus = w.petRankBonusFor(w.players[int(adminChar.ID)], 0)
		playerBonus = w.petRankBonusFor(w.players[int(playerChar.ID)], 0)
	})
	if len(species) != 1 || species[0].Count != 1 {
		t.Errorf("品種數量唔應計 GM 寵物，得到 %+v", species)
	}
	if adminBonus != (petRankBonus{}) {
		t.Errorf("admin 唔應有排行加成，得到 %+v", adminBonus)
	}
	if playerBonus.TotalRank != 1 || playerBonus.AtkRank != 1 {
		t.Errorf("非 GM 玩家應係各榜第一，得到 %+v", playerBonus)
	}
}
