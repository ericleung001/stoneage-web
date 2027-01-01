package world

import (
	"testing"

	"sa/server/internal/data"
)

func TestManorRideBook(t *testing.T) {
	// 原版 itemset6：26001=左迪洛斯（藍暴）、26000=巴朵蘭恩（紅暴），唔好再寫反
	if manorRideBook(0) != 26001 || manorRideBook(1) != 26000 {
		t.Fatal("秘書應按守護精靈俾騎乘書：光明26001藍暴、黑暗26000紅暴")
	}
	// 證明石跟家族守護精靈，唔按編號奇偶（村）分：光明學左迪洛斯位8、黑暗學巴朵蘭恩位9
	if proofStoneLicence(0) != 8 || proofStoneLicence(1) != 9 {
		t.Fatal("證明石應按守護精靈俾證書位")
	}
	for _, id := range []int{19005, 19006, 19007, 19008} {
		if !isProofStone(id) {
			t.Errorf("%d 應係證明石", id)
		}
	}
	if isProofStone(19004) || isProofStone(19009) {
		t.Error("邀請函/其他道具唔應當證明石")
	}
	for _, id := range []int{19005, 26000, 26001} {
		x := invItem(0, &Item{ID: id}, &data.ItemDef{ID: id, Name: "x", Image: 1})
		if x.Image != 24176 {
			t.Errorf("道具 %d icon 應係 24176：%d", id, x.Image)
		}
	}
}
