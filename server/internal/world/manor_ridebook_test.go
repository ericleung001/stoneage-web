package world

import (
	"testing"

	"sa/server/internal/data"
)

func TestManorRideBook(t *testing.T) {
	if manorRideBook(0) != 26000 || manorRideBook(1) != 26001 {
		t.Fatal("秘書應按守護精靈俾騎乘書")
	}
	for id, want := range map[int]int{19005: 8, 19006: 9, 19007: 8, 19008: 9} {
		if bit, ok := proofStoneLicence(id); !ok || bit != want {
			t.Errorf("證明石 %d 應學證書位 %d：%d %v", id, want, bit, ok)
		}
	}
	if _, ok := proofStoneLicence(19004); ok {
		t.Error("邀請函唔應當證明石")
	}
	for _, id := range []int{19005, 26000, 26001} {
		x := invItem(0, &Item{ID: id}, &data.ItemDef{ID: id, Name: "x", Image: 1})
		if x.Image != 24176 {
			t.Errorf("道具 %d icon 應係 24176：%d", id, x.Image)
		}
	}
}
