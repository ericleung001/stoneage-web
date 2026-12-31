package world

import (
	"context"
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

func countBooks(w *World, id int) map[int]int {
	out := map[int]int{}
	w.Do(func() {
		for _, it := range w.players[id].inv {
			if it != nil {
				for _, b := range w.Rules.Starter.RideBooks {
					if it.ID == b.ID {
						out[it.ID]++
					}
				}
			}
		}
	})
	return out
}

func TestStarterRideBooksDefsAndBackfill(t *testing.T) {
	w, db, g := setup(t)
	w.Rules.Starter.Enabled = true
	wantArg := map[int]string{26004: "RIDE_PET3|拉奇鲁哥", 26008: "RIDE_PET2|朵拉比斯", 26003: "RIDE_PET1|玛恩摩洛斯", 26005: "RIDE_PET5|卡达鲁卡斯", 26006: "RIDE_PET4|蓝人龙", 26007: "RIDE_PET6|卡卡金宝", 26010: "RIDE_PET20|姆伊", 26013: "RIDE_PET24|奇宝"}
	if len(w.Rules.Starter.RideBooks) != len(wantArg) {
		t.Fatalf("常用騎乘書應 %d 本，實際 %d", len(wantArg), len(w.Rules.Starter.RideBooks))
	}
	for _, b := range w.Rules.Starter.RideBooks {
		def := g.Items[b.ID]
		if def == nil || def.Argument != wantArg[b.ID] || def.UseFunc != "ITEM_useLearnRideCode" {
			t.Fatalf("騎乘書 %d 定義不符：%+v", b.ID, def)
		}
	}
	// 已領舊新手包、未領騎乘書的舊角色：登入補派一次，重登唔重派。
	h := data.Hometowns[0]
	c := newChar(t, db, "oldrider", h.Floor, h.X, h.Y)
	claimer := db.(interface {
		ClaimStarterPack(context.Context, int64, int64) (bool, error)
	})
	if ok, err := claimer.ClaimStarterPack(t.Context(), c.AccountID, c.ID); err != nil || !ok {
		t.Fatalf("模擬舊角色已領新手包失敗：%v %v", ok, err)
	}
	cl := &fakeClient{}
	w.Enter(c, cl)
	if got := countBooks(w, int(c.ID)); len(got) != 8 {
		t.Fatalf("舊角色應補派 8 本書：%v", got)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "補送") {
		t.Error("應提示騎乘書補送")
	}
	w.Leave(int(c.ID), cl)
	c2, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	cl2 := &fakeClient{}
	w.Enter(c2, cl2)
	for id, n := range countBooks(w, int(c.ID)) {
		if n != 1 {
			t.Errorf("重登唔應重派騎乘書 %d：%d 本", id, n)
		}
	}
}

func TestStarterRideBooksBagFullDefers(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "fullrider", h.Floor, h.X, h.Y)
	claimer := db.(interface {
		ClaimStarterPack(context.Context, int64, int64) (bool, error)
	})
	_, _ = claimer.ClaimStarterPack(t.Context(), c.AccountID, c.ID)
	inv := &inventory{}
	for i := data.EquipSlots; i < data.ItemSlots; i++ {
		inv[i] = &Item{ID: 13088, Pile: 1} // 騎乘書唔疊加，塞滿先係真滿
	}
	c.Items = inv.String()
	cl := &fakeClient{}
	w.Enter(c, cl)
	if len(countBooks(w, int(c.ID))) != 0 || !strings.Contains(fmtMsgs(cl.take()), "未領取") {
		t.Fatal("背包滿應延遲補派並提示")
	}
	w.Do(func() {
		e := w.players[int(c.ID)]
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			e.inv[i] = nil
		}
		e.char.Items = e.inv.String()
		_ = w.db.SaveProgress(t.Context(), e.char)
	})
	w.Leave(int(c.ID), cl)
	c2, _ := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	w.Enter(c2, &fakeClient{})
	if len(countBooks(w, int(c.ID))) != 8 {
		t.Fatal("整理背包後重登應補派騎乘書")
	}
}

func TestStarterRideBookEnablesRide(t *testing.T) {
	w, db, g := setup(t)
	w.Rules.Starter.Enabled = true
	pet := petByTemp(t, g, 71) // 拉奇魯哥
	c, cl := petOwner(t, w, db, "bookrider", 20, 100)
	id := int(c.ID)
	slot := givePet(t, w, id, pet, 1)
	w.Do(func() { w.players[id].pets.Pets[slot].VariableAI = 100 * 100 })
	w.PetRide(id, slot)
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p != nil && p.Ride == slot {
		t.Fatal("未用騎乘書唔應騎到拉奇魯哥")
	}
	bag := -1
	w.Do(func() {
		for i, it := range w.players[id].inv {
			if it != nil && it.ID == 26004 {
				bag = i
			}
		}
	})
	if bag < 0 {
		t.Fatal("新手包應有拉奇魯哥騎乘書 26004")
	}
	w.ItemUse(id, bag, 0)
	cl.take()
	w.PetRide(id, slot)
	if p, _ := find[*proto.Pets](lastOf(cl.take())); p == nil || p.Ride != slot {
		t.Fatalf("忠誠100+用書後應騎到：%+v", p)
	}
}
