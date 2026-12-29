package world

import (
	"strings"
	"testing"

	"sa/server/internal/data"
)

// 傳送目的地全部核實：樓層存在、座標可走、唔係傳送格；洞穴只限最上層入口。
func TestTeleportDestsVerified(t *testing.T) {
	_, _, g := setup(t)
	seen := map[string]bool{}
	towns, caves := 0, 0
	for _, d := range TeleportDests {
		if seen[d.ID] {
			t.Errorf("目的地編號重複：%s", d.ID)
		}
		seen[d.ID] = true
		f := g.Floors[d.Floor]
		if f == nil {
			t.Fatalf("%s 樓層 %d 不存在", d.Name, d.Floor)
		}
		if !g.Tiles.Walkable(f, d.X, d.Y) {
			t.Errorf("%s 座標 %d,%d 不可走", d.Name, d.X, d.Y)
		}
		if _, isWarp := g.WarpAt(d.Floor, d.X, d.Y); isWarp {
			t.Errorf("%s 落點 %d,%d 係傳送格", d.Name, d.X, d.Y)
		}
		switch d.Cat {
		case "town":
			towns++
		case "cave":
			caves++
			// 只限最上層／入口：名唔可以係深層（地下二樓或更深、第二層或更深）
			for _, deep := range []string{"地下二", "地下三", "地下四", "地下五", "地下六", "地下七", "地下２", "地下３", "地下４", "２楼", "３楼", "４楼", "５楼", "６楼", "2楼", "3楼", "4楼", "5楼", "6楼", "第二层", "第三层", "第四层", "第五层", "第六层", "底层"} {
				if strings.Contains(d.Name, deep) || strings.Contains(f.Name, deep) {
					t.Errorf("洞穴目的地 %s（%s）唔係最上層入口", d.Name, f.Name)
				}
			}
		default:
			t.Errorf("%s 分類不對：%s", d.Name, d.Cat)
		}
	}
	if towns < 15 || caves < 12 {
		t.Errorf("目的地太少：城鎮 %d 洞穴 %d", towns, caves)
	}
	if FindTeleportDest("t1000") == nil || FindTeleportDest("萨姆吉尔") == nil || FindTeleportDest("不存在") != nil {
		t.Error("按編號/名稱搜尋不對")
	}
}

// 傳送：成功、冷卻、戰鬥中拒絕、費用、開關、陪練跟隨。
func TestTeleportList(t *testing.T) {
	w, db, _ := setup(t)
	h := data.Hometowns[0]
	c := newChar(t, db, "porter", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.char.Gold = 5000
		w.Rules.Starter.Enabled = true
		w.useDoll(e)
	})
	// 去城鎮
	w.Chat(int(c.ID), "near", "/tp t1000", 0, 3)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.floor != 1000 {
			t.Errorf("應傳送去萨姆吉尔村：floor=%d", e.floor)
		}
		for _, comp := range w.companionsOf(e) {
			if comp.floor != 1000 {
				t.Error("陪練應跟隨傳送")
			}
		}
	})
	// 冷卻中唔郁（與練級傳送共用）
	w.Chat(int(c.ID), "near", "/tp c8016", 0, 3)
	w.Do(func() {
		if w.players[int(c.ID)].floor != 1000 {
			t.Error("冷卻中唔應傳送")
		}
		w.players[int(c.ID)].levelSpotAt = w.now()
	})
	// 費用
	w.Do(func() { w.Rules.Teleport.Cost = 1000 })
	w.Chat(int(c.ID), "near", "/tp 漆黑", 0, 3)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.floor != 32001 {
			t.Errorf("應傳送去漆黑洞窟入口：floor=%d", e.floor)
		}
		if e.char.Gold != 4000 {
			t.Errorf("應扣 1000 石幣：gold=%d", e.char.Gold)
		}
		e.levelSpotAt = w.now()
		e.char.Gold = 10 // 不夠俾
	})
	w.Chat(int(c.ID), "near", "/tp t3000", 0, 3)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.floor != 32001 {
			t.Error("石幣不夠唔應傳送")
		}
		e.char.Gold = 5000
		w.Rules.Teleport.Cost = 0
		e.fight = &fight{} // 戰鬥中
	})
	w.Chat(int(c.ID), "near", "/tp t3000", 0, 3)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.floor != 32001 {
			t.Error("戰鬥中唔應傳送")
		}
		e.fight = nil
		w.Rules.Teleport.Enabled = false // 關閉
	})
	w.Chat(int(c.ID), "near", "/tp t3000", 0, 3)
	w.Do(func() {
		if w.players[int(c.ID)].floor != 32001 {
			t.Error("傳送列表關閉時唔應傳送")
		}
		w.Rules.Teleport.Enabled = true
	})
	// 列表搜尋
	w.Do(func() { w.players[int(c.ID)].chatTokens = 99 })
	cl.take()
	w.Chat(int(c.ID), "near", "/tp list 洞窟", 0, 3)
	if msgs := fmtMsgs(cl.take()); !strings.Contains(msgs, "c32001") || strings.Contains(msgs, "t1000") {
		t.Errorf("列表搜尋不對：%s", msgs)
	}
}
