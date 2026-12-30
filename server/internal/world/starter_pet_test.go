package world

import (
	"context"
	"strings"
	"testing"

	"sa/server/internal/data"
)

func starterPetsOf(w *World, id int) []*Pet {
	var out []*Pet
	w.Do(func() {
		for _, p := range w.players[id].pets.Pets {
			if p != nil && p.StarterPet {
				out = append(out, p)
			}
		}
	})
	return out
}

// 新角色：新手包連朵拉比斯（Lv1、忠誠100、出戰），重登唔重派。
func TestStarterPetNewChar(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "newpet", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	pets := starterPetsOf(w, int(c.ID))
	if len(pets) != 1 {
		t.Fatalf("應派一隻新手寵：%d", len(pets))
	}
	p := pets[0]
	if p.TempNo != StarterPetTempNo || p.Level != 1 || p.VariableAI != 10000 {
		t.Fatalf("新手寵應 temp274 Lv1 忠誠100：%+v", p)
	}
	w.Do(func() {
		e := w.players[int(c.ID)]
		if e.pets.Battle < 0 || e.pets.Pets[e.pets.Battle] != p {
			t.Error("新手寵應設出戰")
		}
		if got := w.petLoyalty(e, p); got != 100 {
			t.Errorf("忠誠應 100：%d", got)
		}
	})
	if !strings.Contains(fmtMsgs(cl.take()), "朵拉比斯") {
		t.Error("應提示收到朵拉比斯")
	}
	w.Leave(int(c.ID), cl)
	c2, err := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	w.Enter(c2, &fakeClient{})
	if n := len(starterPetsOf(w, int(c.ID))); n != 1 {
		t.Fatalf("重登唔應重派新手寵：%d", n)
	}
}

// 舊角色（已領新手包+騎乘書）：登入補送朵拉比斯一次。
func TestStarterPetBackfill(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "oldpet", h.Floor, h.X, h.Y)
	claimer := db.(interface {
		ClaimStarterPackWithRideBooks(context.Context, int64, int64) (bool, error)
	})
	if ok, err := claimer.ClaimStarterPackWithRideBooks(t.Context(), c.AccountID, c.ID); err != nil || !ok {
		t.Fatalf("模擬舊角色失敗：%v %v", ok, err)
	}
	cl := &fakeClient{}
	w.Enter(c, cl)
	if n := len(starterPetsOf(w, int(c.ID))); n != 1 {
		t.Fatalf("舊角色應補送一隻：%d", n)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "補送") {
		t.Error("應提示補送")
	}
}

// 寵物欄滿：延遲唔消耗資格，整理後重登派返。
func TestStarterPetFullDefers(t *testing.T) {
	w, db, g := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "fullpet", h.Floor, h.X, h.Y)
	bag := parsePets("")
	for i := range bag.Pets {
		bag.Pets[i] = &Pet{TempNo: 71, Name: "x", Level: 1, HP: 10}
	}
	_ = g
	c.Pets = bag.String()
	cl := &fakeClient{}
	w.Enter(c, cl)
	if n := len(starterPetsOf(w, int(c.ID))); n != 0 {
		t.Fatalf("寵物欄滿唔應派：%d", n)
	}
	if !strings.Contains(fmtMsgs(cl.take()), "寵物欄已滿") {
		t.Error("應提示寵物欄已滿")
	}
	w.Do(func() {
		e := w.players[int(c.ID)]
		e.pets.Pets[0] = nil
		e.char.Pets = e.pets.String()
		_ = w.db.SaveProgress(t.Context(), e.char)
	})
	w.Leave(int(c.ID), cl)
	c2, _ := db.GetCharacter(t.Context(), c.AccountID, c.ID)
	w.Enter(c2, &fakeClient{})
	if n := len(starterPetsOf(w, int(c.ID))); n != 1 {
		t.Fatalf("整理後重登應派返：%d", n)
	}
}

// 綁定：唔可交易/擺攤/丟出，唔入排行榜。
func TestStarterPetBoundAndNoRank(t *testing.T) {
	w, db, _ := setup(t)
	w.Rules.Starter.Enabled = true
	h := data.Hometowns[0]
	c := newChar(t, db, "boundpet", h.Floor, h.X, h.Y)
	cl := &fakeClient{}
	w.Enter(c, cl)
	id := int(c.ID)
	slot := -1
	w.Do(func() {
		e := w.players[id]
		for i, p := range e.pets.Pets {
			if p != nil && p.StarterPet {
				slot = i
			}
		}
		// 交易攔截
		me := &tradeSide{e: e}
		other := &tradeSide{e: e}
		if w.tradePut(me, other, "pet", slot, 0) {
			t.Error("新手寵唔應可交易")
		}
		// 擺攤攔截
		w.vendorSet(e, "test", []int{1}, []int{slot}, []int{100})
		if e.stall != nil {
			t.Error("新手寵唔應可擺攤")
			w.vendorEnd(e)
		}
		// 排行榜排除
		snap := w.buildPetRankSnapshot(w.now())
		for _, sp := range snap.species {
			if sp.Species == StarterPetTempNo {
				t.Error("新手寵唔應入排行榜")
			}
		}
	})
	// 丟出攔截
	w.PetDrop(id, slot)
	if n := len(starterPetsOf(w, id)); n != 1 {
		t.Fatalf("丟出後新手寵應仲喺欄：%d", n)
	}
}
