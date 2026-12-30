package world

import (
	"testing"

	"sa/server/internal/proto"
)

// 滑鼠指住其他玩家顯示 Lv0（Leung 2026-12-30 回報）：
// ObjInfo.Level 要帶角色真等級，唔係地上寵物用嘅 e.level 預設 0；
// 組隊與否都一樣，升級後附近玩家要即刻收到新等級。
func TestPlayerObjInfoLevel(t *testing.T) {
	w, db, _ := setup(t)
	ca, cla := petOwner(t, w, db, "lvadmin", 13, 60)
	cb, clb := petOwner(t, w, db, "lvbob", 50, 60)
	a, b := int(ca.ID), int(cb.ID)

	objLevel := func(msgs []proto.Message, name string) (int, bool) {
		for _, m := range msgs {
			if ap, ok := m.(*proto.ObjAppear); ok {
				for _, o := range ap.Objs {
					if o.Name == name {
						return o.Level, true
					}
				}
			}
		}
		return 0, false
	}
	if lv, ok := objLevel(cla.take(), "lvbob"); !ok || lv != 50 {
		t.Fatalf("非組隊睇隊友應顯示 Lv50，得到 ok=%v lv=%d", ok, lv)
	}
	w.Do(func() { w.refreshObjInfo(w.players[a]) })
	if lv, ok := objLevel(clb.take(), "lvadmin"); !ok || lv != 13 {
		t.Fatalf("對方睇返應顯示 Lv13，得到 ok=%v lv=%d", ok, lv)
	}
	// 自己嘅 info 都要係真等級（唔可以 0）
	w.Do(func() {
		if lv := w.players[a].info().Level; lv != 13 {
			t.Errorf("自己 info 應 Lv13，得到 %d", lv)
		}
		// 組隊後再睇，仍然真等級
		w.joinPartyMain(w.players[b], w.players[a])
		if lv := w.players[b].info().Level; lv != 50 {
			t.Errorf("組隊後 info 應 Lv50，得到 %d", lv)
		}
	})
	cla.take()
	clb.take()
	// 升級後附近玩家即刻收到新等級，唔使等對方走出視野再返嚟
	w.Do(func() {
		e := w.players[b]
		if ups := w.gainExp(e, w.game.Battle.NextLevelExp(e.char.Level)); ups != 1 || e.char.Level != 51 {
			t.Fatalf("應升到 51 級：ups=%d lv=%d", ups, e.char.Level)
		}
	})
	if lv, ok := objLevel(cla.take(), "lvbob"); !ok || lv != 51 {
		t.Fatalf("升級後附近玩家應收到 Lv51，得到 ok=%v lv=%d", ok, lv)
	}
}
