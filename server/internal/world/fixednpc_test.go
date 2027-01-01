package world

import (
	"math/rand/v2"
	"os"
	"testing"

	"sa/server/internal/data"
)

// 大範圍隨機 NPC 固定企中心格（Leung 2027-01-01 批准，只固定 6 個大範圍，細範圍維持隨機）。
func TestFixedLargeRangeNPC(t *testing.T) {
	if _, err := os.Stat("../../../gamedata"); err != nil {
		t.Skip("没有原版数据")
	}
	g, err := data.Load("../../../gamedata")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][3]int{ // 名字 → floor, x, y（出生矩形中心）
		"卡坦":         {100, 377, 190},
		"天缺浪人 Lv：87": {7000, 98, 115},
		"女子":         {7000, 170, 172},
		"欧兰多　Lv:100": {7005, 39, 25},
		"屋大维　Lv:93":  {7008, 1, 9},
		"琉息斯　Lv:114": {7008, 16, 17},
	}
	found := 0
	for floor, list := range g.NPCs {
		for i := range list {
			n := &list[i]
			if n.X2-n.X1 <= 5 && n.Y2-n.Y1 <= 5 {
				continue
			}
			found++
			w, ok := want[n.Name]
			if !ok {
				t.Errorf("大範圍 NPC %q floor %d rect (%d,%d)-(%d,%d) 唔喺預期 6 個入面", n.Name, floor, n.X1, n.Y1, n.X2, n.Y2)
				continue
			}
			if floor != w[0] || n.X != w[1] || n.Y != w[2] {
				t.Errorf("%s 中心應係 floor %d (%d,%d)，實際 floor %d (%d,%d)", n.Name, w[0], w[1], w[2], floor, n.X, n.Y)
			}
			if !g.Tiles.Walkable(g.Floors[floor], n.X, n.Y) {
				t.Errorf("%s 中心 (%d,%d) 唔可走", n.Name, n.X, n.Y)
			}
			// 唔同 seed 都企同一格（唔隨機）
			for seed := uint64(1); seed <= 3; seed++ {
				world := &World{game: g, rnd: rand.New(rand.NewPCG(seed, 1))}
				if x, y := world.bornPoint(n); x != n.X || y != n.Y {
					t.Errorf("%s seed %d bornPoint=(%d,%d)，應固定中心 (%d,%d)", n.Name, seed, x, y, n.X, n.Y)
				}
			}
		}
	}
	if found != 6 {
		t.Errorf("大範圍隨機 NPC 應得 6 個，實際 %d", found)
	}
}

// 隨機 NPC 出生避開傳送格。
func TestBornPointExcludesWarp(t *testing.T) {
	w, _, g := setup(t)
	checked := 0
	for floor, list := range g.NPCs {
		for i := range list {
			n := &list[i]
			if n.X2 <= n.X1 && n.Y2 <= n.Y1 {
				continue
			}
			// 只驗矩形內有非傳送可走格嘅 NPC
			has := false
			for y := n.Y1; y <= n.Y2 && !has; y++ {
				for x := n.X1; x <= n.X2; x++ {
					if _, warp := g.WarpAt(floor, x, y); !warp && g.Tiles.Walkable(g.Floors[floor], x, y) {
						has = true
						break
					}
				}
			}
			if !has {
				continue
			}
			checked++
			for seed := uint64(1); seed <= 5; seed++ {
				world := &World{game: g, rnd: rand.New(rand.NewPCG(seed, 7))}
				x, y := world.bornPoint(n)
				if _, warp := g.WarpAt(floor, x, y); warp {
					t.Errorf("%s floor %d bornPoint (%d,%d) 企傳送格", n.Name, floor, x, y)
				}
			}
			_ = w
		}
	}
	if checked == 0 {
		t.Fatal("冇隨機 NPC 可驗")
	}
}
