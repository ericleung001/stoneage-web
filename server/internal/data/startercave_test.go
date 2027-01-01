package data

import "testing"

// 新手洞4隻新暴龍大幅降低出現率同捕獲率（Leung 2027-01-01 批准）。
func TestStarterCaveTyrantsRare(t *testing.T) {
	g := loadReal(t)
	for _, gid := range []int{1128, 1129} {
		grp := g.Battle.Groups[gid]
		if grp == nil {
			t.Fatalf("group %d missing", gid)
		}
		for i, id := range grp.Enemies {
			want := 700
			if id >= 1644 && id <= 1647 {
				want = 1
			}
			if grp.Probs[i] != want {
				t.Errorf("group %d enemy %d prob %d want %d", gid, id, grp.Probs[i], want)
			}
		}
	}
	for tempNo, want := range map[int]int{811: -1, 812: -5, 813: 2, 814: 2} {
		if got := g.Battle.Temps[tempNo].Get; got != want {
			t.Errorf("temp %d Get %d want %d", tempNo, got, want)
		}
	}
}
