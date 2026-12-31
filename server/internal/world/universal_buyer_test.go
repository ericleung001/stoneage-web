package world

import (
	"testing"

	"sa/server/internal/data"
)

// 全收購 NPC：乜都收原價兩成，陪練公仔／特殊（* 開頭）／零價唔收；
// 手下留情所有寵技店加賣，定價 3000 唔跟倍率。
func TestUniversalBuyerAndMercySkill(t *testing.T) {
	w := &World{}
	normal := &data.ItemDef{ID: 1236, Name: "帶骨的肉", Cost: 100}
	if price, ok := w.sellPrice(universalBuyerArg, normal); !ok || price != 20 {
		t.Errorf("全收購應收原價兩成 20：%d %v", price, ok)
	}
	cheap := &data.ItemDef{ID: 1, Name: "平嘢", Cost: 3}
	if price, ok := w.sellPrice(universalBuyerArg, cheap); !ok || price != 1 {
		t.Errorf("平嘢最少收 1：%d %v", price, ok)
	}
	for _, def := range []*data.ItemDef{
		{ID: DollItemID, Name: "陪練公仔", Cost: 100},
		{ID: 2, Name: "*特殊物品", Cost: 100},
		{ID: 3, Name: "無價", Cost: 0},
	} {
		if _, ok := w.sellPrice(universalBuyerArg, def); ok {
			t.Errorf("全收購唔應收 %s", def.Name)
		}
	}
	if universalSellable(&Item{ID: 1236, Name: "*改名綁定"}, normal) {
		t.Error("實例名 * 開頭唔應收")
	}
	// 批量賣出計價：疊 99 件每件兩成（shopSell 用 price*count，呢度驗單價）
	if price, _ := w.sellPrice(universalBuyerArg, normal); price*99 != 1980 {
		t.Errorf("99 件應共 1980：%d", price*99)
	}

	// 手下留情：清單自動加、定價 3000
	g := &data.Game{Battle: &data.BattleData{Skills: map[int]*data.Skill{
		1:   {ID: 1, Name: "攻擊", Price: 1000},
		626: {ID: 626, Name: "手下留情", Price: 0},
	}}}
	w2 := &World{game: g}
	n := &entity{npc: &data.NPC{Arg: "pet_skill:1|skill_rate:1.2"}}
	list := w2.petSkillShopList(n)
	if len(list) != 2 || list[1].ID != mercySkillID {
		t.Fatalf("寵技店清單應加手下留情：%+v", list)
	}
	if got := petSkillPrice(n, list[1]); got != 3000 {
		t.Errorf("手下留情應賣 3000（唔跟倍率）：%d", got)
	}
	if got := petSkillPrice(n, list[0]); got != 1200 {
		t.Errorf("其他技能照跟倍率：%d", got)
	}
	// 已有 626 嘅店唔重覆加
	n2 := &entity{npc: &data.NPC{Arg: "pet_skill:626,1|skill_rate:1.0"}}
	if list := w2.petSkillShopList(n2); len(list) != 2 {
		t.Errorf("已有手下留情唔應重覆：%d", len(list))
	}
}
