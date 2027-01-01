package world

import "testing"

func TestZhTradSimp(t *testing.T) {
	cases := [][2]string{
		{"在卡坦有梦德", "在卡坦有夢德"}, // warp_msg 暗號
		{"巴朵兰恩", "巴朵蘭恩"},     // 寵物榜搜尋
		{"买东西", "買東西"},       // buy_msg
		{"卖东西", "賣東西"},       // sell_msg
		{"账号", "帳號"},         // 詞彙覆寫
		{"帐号", "帳號"},
	}
	for _, c := range cases {
		if !zhEqual(c[0], c[1]) || !zhEqual(c[1], c[0]) {
			t.Errorf("繁簡應等值：%q vs %q（simp %q / trad %q）", c[0], c[1], zhToSimp(c[1]), zhToTrad(c[0]))
		}
	}
	if zhEqual("在卡坦有梦德", "在卡坦有夢") {
		t.Error("唔同暗號唔應等值")
	}
	if !zhContains("我想買東西", "买") || !zhContains("我想卖东西", "賣") {
		t.Error("zhContains 繁簡應成立")
	}
	if zhContains("我想買東西", "卖") {
		t.Error("zhContains 唔應誤中")
	}
	// quiz 寫答案：繁體答案含簡體預期
	if !zhContains("夢德", "梦") {
		t.Error("quiz 繁體答案應成立")
	}
}
