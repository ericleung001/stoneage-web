package world

import "testing"

// 霍特爾村 70,51：任務 NPC 馬祖（changeevent／ExChangeMan）同普通村民
// 村莊青年（npcgen_man／TownPeople）原版資料同圖同格，玩家點唔到馬祖接任務。
// 生成後馬祖要留原位，村莊青年移去相鄰可走格，兩個都點得到。
func TestNPCOverlapHotoruMarju(t *testing.T) {
	w, _, g := setup(t)
	var marju, youth *entity
	for _, e := range w.floors[1300] {
		if e.kind != "npc" {
			continue
		}
		switch e.name {
		case "马祖":
			marju = e
		case "村庄青年":
			if e.npc != nil && e.npc.X == 70 && e.npc.Y == 51 {
				youth = e
			}
		}
	}
	if marju == nil || youth == nil {
		t.Fatalf("搵唔到馬祖／村莊青年：marju=%v youth=%v", marju, youth)
	}
	if marju.x != 70 || marju.y != 51 {
		t.Fatalf("馬祖應該留喺 70,51，而家喺 %d,%d", marju.x, marju.y)
	}
	if youth.x == marju.x && youth.y == marju.y {
		t.Fatalf("村莊青年仲同馬祖同格 %d,%d，玩家點唔到任務 NPC", youth.x, youth.y)
	}
	dx, dy := youth.x-marju.x, youth.y-marju.y
	if dx < -2 || dx > 2 || dy < -2 || dy > 2 {
		t.Fatalf("村莊青年移得太遠：%d,%d", youth.x, youth.y)
	}
	if !g.Tiles.Walkable(g.Floors[1300], youth.x, youth.y) {
		t.Fatalf("村莊青年移咗去唔可走格 %d,%d", youth.x, youth.y)
	}
	if _, warp := g.WarpAt(1300, youth.x, youth.y); warp {
		t.Fatalf("村莊青年移咗去傳送格 %d,%d", youth.x, youth.y)
	}
	t.Logf("馬祖 %d,%d；村莊青年移去 %d,%d", marju.x, marju.y, youth.x, youth.y)
}
