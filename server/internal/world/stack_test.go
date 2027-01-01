package world

import (
	"strings"
	"testing"

	"sa/server/internal/data"
	"sa/server/internal/proto"
)

// 消耗品疊加：耐久藥1501/氣力藥1510/帶骨的肉1236 同種疊埋一格（上限99），
// 疊滿分去下一格，放唔落成批唔郁（原子性）。
func TestConsumableStackAdd(t *testing.T) {
	w, _, g := setup(t)
	for _, id := range []int{1501, 1510, 1236} {
		if g.Items[id].MaxPile != 99 {
			t.Fatalf("道具 %d 應疊 99，得到 %d", id, g.Items[id].MaxPile)
		}
	}
	inv := &inventory{}
	w.Do(func() {
		for range 10 {
			w.addItem(inv, w.newItem(g.Items[1501]))
		}
		slots := 0
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if inv[i] != nil {
				slots++
				if inv[i].count() != 10 {
					t.Fatalf("10 隻藥應疊一格 x10，得到 x%d", inv[i].count())
				}
			}
		}
		if slots != 1 {
			t.Fatalf("10 隻藥應只佔 1 格，佔咗 %d 格", slots)
		}
		// 疊滿 99 分去下一格
		big := w.newItem(g.Items[1501])
		big.Pile = 95
		if w.addItem(inv, big) < 0 {
			t.Fatal("95+10 應放得落（99+6）")
		}
		var piles []int
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if inv[i] != nil {
				piles = append(piles, inv[i].count())
			}
		}
		if len(piles) != 2 || piles[0] != 99 || piles[1] != 6 {
			t.Fatalf("應疊成 99+6，得到 %v", piles)
		}
		// 放唔落成批唔郁：塞滿背包再加 10000 隻
		full := &inventory{}
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			full[i] = &Item{ID: 1501, Pile: 99}
		}
		over := w.newItem(g.Items[1501])
		over.Pile = 1
		if w.addItem(full, over) >= 0 {
			t.Fatal("全部疊滿應放唔落")
		}
		// 非消耗品唔疊：騎乘書兩本佔兩格
		books := &inventory{}
		w.addItem(books, w.newItem(g.Items[26008]))
		w.addItem(books, w.newItem(g.Items[26008]))
		n := 0
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if books[i] != nil {
				n++
			}
		}
		if n != 2 {
			t.Fatalf("騎乘書唔應疊加，佔咗 %d 格", n)
		}
	})
}

// 登入合併：舊存檔散開嘅藥（每隻一格）Enter 時疊埋，騰返空格。
func TestMergeStacksOnLogin(t *testing.T) {
	w, db, _ := setup(t)
	c := newChar(t, db, "stacker", 1000, 47, 82)
	inv := &inventory{}
	for i := 0; i < 10; i++ {
		inv[data.EquipSlots+i] = &Item{ID: 1501, Pile: 1}
	}
	for i := 0; i < 5; i++ {
		inv[data.EquipSlots+10+i] = &Item{ID: 1236, Pile: 1}
	}
	c.Items = inv.String()
	cl := &fakeClient{}
	w.Enter(c, cl)
	w.Do(func() {
		e := w.players[int(c.ID)]
		if got := w.countItem(e, 1501); got != 10 {
			t.Fatalf("耐久藥總數應 10，得到 %d", got)
		}
		slots := 0
		for i := data.EquipSlots; i < data.ItemSlots; i++ {
			if e.inv[i] != nil {
				slots++
			}
		}
		if slots != 2 {
			t.Fatalf("合併後應只佔 2 格，佔咗 %d 格", slots)
		}
	})
}

// 用藥扣一隻唔成疊消失；丟棄都係丟一隻；交易分拆數量正確。
func TestStackUseDropTradeSplit(t *testing.T) {
	w, db, _ := setup(t)
	id, _ := enterReward(t, w, db, "stackuser")
	w.Do(func() {
		e := w.players[id]
		it := w.newItem(w.game.Items[1501])
		it.Pile = 10
		slot := w.addItem(e.inv, it)
		w.useUp(e, slot)
		if e.inv[slot] == nil || e.inv[slot].count() != 9 {
			t.Fatalf("用一隻應剩 9，得到 %+v", e.inv[slot])
		}
		// 交易分拆：拎 4 隻出嚟，原疊剩 5
		clone := cloneInventory(e.inv)
		parts := tradeTake(clone, [][2]int{{slot, 4}})
		if len(parts) != 1 || parts[0].count() != 4 || clone[slot].count() != 5 {
			t.Fatalf("交易分拆應 4+5，得到 parts=%v clone=%d", parts, clone[slot].count())
		}
		// 對方接收疊入自己嗰疊
		other := &inventory{}
		own := w.newItem(w.game.Items[1501])
		own.Pile = 3
		w.addItem(other, own)
		w.addItem(other, parts[0])
		if other[data.EquipSlots].count() != 7 {
			t.Fatalf("接收後應疊成 7，得到 %d", other[data.EquipSlots].count())
		}
	})
	// 丟棄一隻：原疊減一，地上係一隻
	w.ItemDrop(id, data.EquipSlots)
	w.Do(func() {
		e := w.players[id]
		if e.inv[data.EquipSlots] == nil || e.inv[data.EquipSlots].count() != 8 {
			t.Fatalf("丟一隻後應剩 8，得到 %+v", e.inv[data.EquipSlots])
		}
	})
}

// 商店：背包滿格但藥疊未滿都買得入疊；賣藥按數量扣疊。
func TestStackShopBuySell(t *testing.T) {
	w, db, g := setup(t)
	n := findNPC(t, w, "ItemShop", "ss_1001_17_13")
	c, _ := besideNPC(t, w, db, "stackshop", n)
	id := int(c.ID)
	// 搵店入面有冇回復藥賣，冇就直接測 shopBuy 容量邏輯要真貨單，跳過買入部分
	goods := w.shopGoods(n.npc.Arg)
	idx := -1
	for i, gd := range goods {
		if gd.def.MaxPile > 1 {
			idx = i
			break
		}
	}
	w.Do(func() {
		e := w.players[id]
		e.char.Gold = 100000
		// 塞滿所有格：第一格藥疊 x10，其餘塞唔疊嘅書
		it := w.newItem(g.Items[1501])
		it.Pile = 10
		e.inv[data.EquipSlots] = it
		for i := data.EquipSlots + 1; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(g.Items[26008])
		}
	})
	if idx >= 0 {
		def := goods[idx].def
		w.Do(func() {
			e := w.players[id]
			// 將第一格換成店賣嗰種藥疊
			it := w.newItem(def)
			it.Pile = 10
			e.inv[data.EquipSlots] = it
			if !w.shopBuy(e, n, itoa(idx+1)+"|5") {
				t.Fatal("滿格但疊未滿應買得入")
			}
			if e.inv[data.EquipSlots].count() != 15 {
				t.Fatalf("買 5 隻應疊成 15，得到 %d", e.inv[data.EquipSlots].count())
			}
		})
	}
	// 賣：收肉店（LimitItemNo 1234-1249）賣 4 隻帶骨的肉，原疊扣剩 6
	butcher := findNPC(t, w, "ItemShop", "lbis_20802_45_41")
	w.Do(func() {
		e := w.players[id]
		meat := w.newItem(g.Items[1236])
		meat.Pile = 10
		e.inv[data.EquipSlots] = meat
		gold := e.char.Gold
		if !w.shopSell(e, butcher, itoa(data.EquipSlots)+"|4") {
			t.Fatal("賣 4 隻肉應成功")
		}
		if e.inv[data.EquipSlots] == nil || e.inv[data.EquipSlots].count() != 6 {
			t.Fatalf("賣 4 隻後應剩 6，得到 %+v", e.inv[data.EquipSlots])
		}
		if e.char.Gold <= gold {
			t.Fatal("賣肉應收到錢")
		}
		// 超量賣出要拒絕且唔扣道具／唔俾錢；全賣後重覆同一請求唔可以再俾錢（防重覆）
		gold = e.char.Gold
		if w.shopSell(e, butcher, itoa(data.EquipSlots)+"|99") {
			t.Fatal("賣超過成疊應失敗")
		}
		if e.inv[data.EquipSlots].count() != 6 || e.char.Gold != gold {
			t.Fatal("超量賣出唔應改變道具或金錢")
		}
		if !w.shopSell(e, butcher, itoa(data.EquipSlots)+"|6") {
			t.Fatal("全賣剩低 6 隻應成功")
		}
		gold = e.char.Gold
		if w.shopSell(e, butcher, itoa(data.EquipSlots)+"|6") || e.char.Gold != gold {
			t.Fatal("全賣後重覆請求唔應再俾錢")
		}
	})
}

// 禮包兌換：新手包派完嘅背包（藥散開佔格經登入合併後）兌換開服碼成功，藥疊入現有疊。
func TestGiftRedeemWithStarterBagStacks(t *testing.T) {
	w, db, _ := rewardWorld(t)
	w.GMs = map[string]bool{"boss2": true}
	gmID, gmCl := enterReward(t, w, db, "boss2")
	id, cl := enterReward(t, w, db, "giftstack")
	// 模擬新手包後背包：藥疊 + 大量騎乘書/裝備佔格，近乎滿
	w.Do(func() {
		e := w.players[id]
		it := w.newItem(w.game.Items[1501])
		it.Pile = 10
		e.inv[data.EquipSlots] = it
		it2 := w.newItem(w.game.Items[1510])
		it2.Pile = 5
		e.inv[data.EquipSlots+1] = it2
		for i := data.EquipSlots + 2; i < data.ItemSlots; i++ {
			e.inv[i] = w.newItem(w.game.Items[26008])
		}
		e.char.Items = e.inv.String()
	})
	w.GmCommand(gmID, "/gift create stacktest 1 30 50000 1501x20,1510x10")
	var code string
	for _, m := range gmCl.take() {
		if cm, ok := m.(*proto.ChatMsg); ok && strings.HasPrefix(cm.Text, "【禮包碼】SA-") {
			code = strings.TrimPrefix(cm.Text, "【禮包碼】")
		}
	}
	if code == "" {
		t.Fatal("應生成禮包碼")
	}
	w.GiftRedeem(id, code)
	st := lastRewardStatus(t, cl)
	if !strings.Contains(st.Message, "兌換成功") {
		t.Fatalf("滿格但藥疊未滿應兌換成功：%+v", st)
	}
	w.Do(func() {
		e := w.players[id]
		if got := w.countItem(e, 1501); got != 30 {
			t.Fatalf("耐久藥應疊成 30，得到 %d", got)
		}
		if got := w.countItem(e, 1510); got != 15 {
			t.Fatalf("氣力藥應疊成 15，得到 %d", got)
		}
	})
}

// 素材/合寵藥/精石/金屬/寶石疊99；裝備/技能罐頭/騎乘書唔疊。
func TestMaterialStackScope(t *testing.T) {
	_, _, g := setup(t)
	for _, id := range []int{1546, 20790, 20285, 20287} {
		if g.Items[id] == nil || g.Items[id].MaxPile != 99 {
			t.Errorf("道具 %d 應疊99，得到 %+v", id, g.Items[id])
		}
	}
	for _, id := range []int{0, 2386, 26008, 19005, 1345} {
		if g.Items[id] != nil && g.Items[id].MaxPile > 1 {
			t.Errorf("道具 %d 唔應疊，MaxPile=%d", id, g.Items[id].MaxPile)
		}
	}
}
