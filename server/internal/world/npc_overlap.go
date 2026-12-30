package world

import "sa/server/internal/data"

// NPC 同格重疊分離：原版資料有任務 NPC 同普通村民擺喺同一格（例如霍特爾村
// 70,51 嘅馬祖同村莊青年同圖同格），玩家點嚟點去都只點到其中一個，
// 接唔到任務。生成時如果兩個 NPC 同格，將低優先嗰個（普通村民／告示牌）
// 移去相鄰可走、無人、非傳送點嘅格，任務／功能 NPC 留原位。
// 按時間出現（TimeMan）同會走動（Bus／Airplane）嘅 NPC 唔移：
// 前者同格係唔同時段輪流出現，後者有固定路線。

// npcPriority 越大越要留原位；-1 表示唔可以移。
func npcPriority(n *data.NPC) int {
	switch n.Function {
	case "TimeMan", "Bus", "Airplane":
		return -1
	case "TownPeople":
		return 0
	case "SignBoard", "Dengon":
		return 1
	case "ExChangeMan":
		return 3
	default:
		return 2
	}
}

// npcMovable 係咪可以為咗避開高優先 NPC 而移位（只移普通村民／告示牌類）。
func npcMovable(n *data.NPC) bool {
	p := npcPriority(n)
	return p >= 0 && p <= 1
}

// separateNPC 處理新 NPC e 同已生成 NPC 同格：需要時移走低優先嗰個。
// occupied 係呢層已生成 NPC 嘅格 → 實體，呼叫後會更新到包含 e。
func (w *World) separateNPC(e *entity, occupied map[[2]int]*entity) {
	key := [2]int{e.x, e.y}
	other, clash := occupied[key]
	if clash && other != e {
		switch {
		case npcMovable(e.npc) && npcPriority(e.npc) < npcPriority(other.npc):
			// 新嚟嘅係低優先：移走新嚟嘅
			if x, y, ok := w.freeAdjacent(e.floor, e.x, e.y, occupied); ok {
				e.x, e.y = x, y
			}
		case npcMovable(other.npc) && npcPriority(other.npc) < npcPriority(e.npc):
			// 已生成嘅係低優先：移走佢，新 NPC 留原位（仲未有玩家上線，唔使廣播）
			if x, y, ok := w.freeAdjacent(other.floor, other.x, other.y, occupied); ok {
				delete(occupied, key)
				other.x, other.y = x, y
				occupied[[2]int{x, y}] = other
			}
		}
	}
	// 同格留低嘅（例如兩個功能 NPC）唔覆寫先到嗰個，之後嘅低優先 NPC 仍然識避
	if _, taken := occupied[[2]int{e.x, e.y}]; !taken {
		occupied[[2]int{e.x, e.y}] = e
	}
}

// freeAdjacent 喺 (x,y) 周圍半徑 1、2 格搵可走、無 NPC、非傳送點嘅格；
// 先直向後斜向，令移位盡量貼近原位。
func (w *World) freeAdjacent(floor, x, y int, occupied map[[2]int]*entity) (int, int, bool) {
	f := w.game.Floors[floor]
	if f == nil {
		return 0, 0, false
	}
	dirs := [][2]int{{-1, 0}, {1, 0}, {0, -1}, {0, 1}, {-1, -1}, {-1, 1}, {1, -1}, {1, 1}}
	for _, r := range []int{1, 2} {
		for _, d := range dirs {
			nx, ny := x+d[0]*r, y+d[1]*r
			if _, taken := occupied[[2]int{nx, ny}]; taken {
				continue
			}
			if _, warp := w.game.WarpAt(floor, nx, ny); warp {
				continue
			}
			if w.game.Tiles.Walkable(f, nx, ny) {
				return nx, ny, true
			}
		}
	}
	return 0, 0, false
}
