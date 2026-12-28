package reserved

import "testing"

func TestIsReserved(t *testing.T) {
	blocked := []string{
		"admin", "Admin", "ADMIN", "admin01", "xadmin", "theadminx",
		"ａｄｍｉｎ", "a_d_m_i_n", "ad_min", "administrator", "sysadministrator",
		"gamemaster", "GameMaster", "game_master",
		"管理員", "管理员", "系統管理員", "游戏管理员", "管理員01",
		"gm", "GM", "ｇｍ", "g_m", "_gm_", "gm01", "01gm", "gm_01", "01_gm",
		"gm石器", "石器gm", "石器gm01",
	}
	for _, n := range blocked {
		if !IsReserved(n) {
			t.Errorf("%q 應該被封鎖", n)
		}
	}
	allowed := []string{
		"alice", "Bob01", "勇者", "石器勇者", "agm", "gmx", "magicgm", "kingdom",
		"admxin", "管員", "管理", "員管", "", "  ",
	}
	for _, n := range allowed {
		if IsReserved(n) {
			t.Errorf("%q 應該可以", n)
		}
	}
}
