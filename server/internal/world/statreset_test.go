package world

import (
	"testing"

	"sa/server/internal/store"
)

func TestStatReset(t *testing.T) {
	// 50 級免費，51 級收 10000
	if statResetPrice(50) != 0 || statResetPrice(51) != 10000 {
		t.Fatal("收費界線錯")
	}
	c := &store.Character{Level: 50, Gold: 0, Vital: 10, Str: 20, Tgh: 5, Dex: 5, Points: 3}
	refund, ok := applyStatReset(c)
	if !ok || refund != 40 || c.Points != 43 || statTotal(c) != 0 || c.Gold != 0 {
		t.Errorf("50級免費重置錯：%+v refund=%d ok=%v", c, refund, ok)
	}
	c2 := &store.Character{Level: 80, Gold: 9999, Vital: 10, Str: 10}
	if _, ok := applyStatReset(c2); ok || c2.Gold != 9999 || statTotal(c2) != 20 {
		t.Errorf("錢唔夠唔應郁：%+v", c2)
	}
	c2.Gold = 15000
	if refund, ok := applyStatReset(c2); !ok || refund != 20 || c2.Gold != 5000 || c2.Points != 20 {
		t.Errorf("51級後收費重置錯：%+v refund=%d", c2, refund)
	}
	// 傳送列表唔再有新手村 floor815，薩姆吉爾村保留
	for _, d := range TeleportDests {
		if d.Floor == 815 || d.ID == "t815" {
			t.Error("傳送列表仲有新手村")
		}
	}
	found := false
	for _, d := range TeleportDests {
		if d.ID == "t1000" && d.Floor == 1000 {
			found = true
		}
	}
	if !found {
		t.Error("薩姆吉爾村傳送唔見咗")
	}
}
