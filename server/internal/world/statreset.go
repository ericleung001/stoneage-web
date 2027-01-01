package world

import (
	"fmt"

	"sa/server/internal/data"
	"sa/server/internal/store"
)

// 重置點數 NPC（Leung 2027-01-01 批准）：薩姆吉爾村，人物體腕耐敏全部
// 退回可分配點數重新分配；1-50 級免費，51 級起每次 10000 石幣。
const (
	statResetSeq      = 9101
	statResetFreeLv   = 50
	statResetCost     = 10000
	statResetFunction = "StatReset"
)

func statResetPrice(level int) int {
	if level <= statResetFreeLv {
		return 0
	}
	return statResetCost
}

func statTotal(c *store.Character) int { return c.Vital + c.Str + c.Tgh + c.Dex }

// applyStatReset 退回全部已分配點數；錢唔夠或冇點可退就唔郁，回傳退回點數。
func applyStatReset(c *store.Character) (int, bool) {
	refund := statTotal(c)
	if refund <= 0 || c.Gold < statResetPrice(c.Level) {
		return 0, false
	}
	c.Gold -= statResetPrice(c.Level)
	c.Vital, c.Str, c.Tgh, c.Dex = 0, 0, 0, 0
	c.Points += refund
	return refund, true
}

func (w *World) spawnStatResetNPC(id *int) {
	const floor, cx, cy = 1000, 80, 80
	f := w.game.Floors[floor]
	if f == nil {
		return
	}
	occupied := map[[2]int]bool{}
	sprite := 100000
	for _, e := range w.floors[floor] {
		occupied[[2]int{e.x, e.y}] = true
		if e.npc != nil && e.npc.Function == "ItemShop" {
			sprite = e.sprite
		}
	}
	for r := 2; r <= 16; r++ {
		for dy := -r; dy <= r; dy++ {
			for dx := -r; dx <= r; dx++ {
				if max(abs(dx), abs(dy)) != r {
					continue
				}
				x, y := cx+dx, cy+dy
				if occupied[[2]int{x, y}] || !w.game.Tiles.Walkable(f, x, y) {
					continue
				}
				if _, warp := w.game.WarpAt(floor, x, y); warp {
					continue
				}
				*id++
				n := &data.NPC{Floor: floor, X: x, Y: y, Dir: 7, Sprite: sprite,
					Name: "重置點數師", Function: statResetFunction}
				w.addToFloor(&entity{id: *id, kind: "npc", name: n.Name, sprite: sprite,
					floor: floor, x: x, y: y, dir: 7, npc: n})
				return
			}
		}
	}
}

func (w *World) statResetTalk(p, n *entity) {
	c := &p.char
	cost := statResetPrice(c.Level)
	price := "免費"
	if cost > 0 {
		price = fmt.Sprintf("%d 石幣", cost)
	}
	text := fmt.Sprintf("我可以幫你重置人物點數。\n\n而家體力 %d、腕力 %d、耐力 %d、敏捷 %d，\n重置後共 %d 點退回俾你重新分配。\n\n1-50 級免費，51 級起每次 10000 石幣。\n你今次收費：%s\n\n要重置嗎？",
		c.Vital, c.Str, c.Tgh, c.Dex, statTotal(c), price)
	w.sendWindow(p, n, "message", BtnYesNo, statResetSeq, text)
}

func (w *World) statResetReply(p, n *entity, button int) {
	if button != BtnYes {
		return
	}
	c := &p.char
	if statTotal(c) <= 0 {
		w.sendWindow(p, n, "message", BtnOK, statResetSeq, "你而家冇已分配點數，唔使重置。")
		return
	}
	if c.Gold < statResetPrice(c.Level) {
		w.sendWindow(p, n, "message", BtnOK, statResetSeq, "石幣唔夠，今次要 10000 石幣。")
		return
	}
	refund, ok := applyStatReset(c)
	if !ok {
		return
	}
	maxHP, maxMP := w.maxHPMP(p)
	if c.HP > maxHP {
		c.HP = maxHP
	}
	if c.MP > maxMP {
		c.MP = maxMP
	}
	w.sendStatus(p)
	w.saveProgress(p)
	w.sendWindow(p, n, "message", BtnOK, statResetSeq,
		fmt.Sprintf("重置完成，%d 點已退回。\n開狀態窗口重新分配啦。", refund))
}
