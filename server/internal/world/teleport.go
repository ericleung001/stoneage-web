package world

// 傳送列表（額外新功能）：玩家一按傳送去各大城鎮與洞穴入口。
// 洞穴類只限最上層／入口層（地下一樓／１樓），永不傳送去深層——
// teleport_test.go 逐個驗證樓層存在、座標可走、唔係傳送格、洞穴名係入口層。
// 入口：指南「傳送列表」頁按鈕，或聊天指令 /tp、/teleport、/傳送列表。
// 服務端驗證：開關、戰鬥/觀戰/交易/擺攤/競技場排隊中唔得、隊員唔得
// （隊長傳送全隊+陪練跟隨）、冷卻（與練級傳送共用計時，防交替繞過）、費用。

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// TeleportConfig 是傳送列表設定（config.yaml rules.teleport）。
type TeleportConfig struct {
	Enabled     bool // 總開關（GM 可 /tp on|off 即時切換，入審計）
	Cost        int  // 每次傳送石幣費用（預設 0 免費；隊長俾一次，全隊跟隨）
	CooldownSec int  // 冷卻秒數（預設 30，與練級傳送共用）
}

func DefaultTeleportConfig() TeleportConfig {
	return TeleportConfig{Enabled: true, Cost: 0, CooldownSec: 30}
}

// TeleportDest 是一個傳送目的地。Min/Max 是推薦等級（0 = 不限，只顯示唔限制）。
type TeleportDest struct {
	ID    string // 指令用編號，如 t1000（城鎮）/ c8016（洞穴）
	Cat   string // town 城鎮 / cave 洞穴（只限最上層入口）
	Name  string // 顯示名（簡體源文字，客戶端 i18n 轉繁）
	Floor int
	X, Y  int
	Min   int
	Max   int
	Note  string
}

// TeleportDests 目的地表。座標全部經遊戲資料核實（地圖存在、可走、非傳送格）；
// 城鎮落點喺村中心附近，洞穴落點喺入口傳送落點旁。
var TeleportDests = []TeleportDest{
	// 城鎮
	{"t815", "town", "新手村", 815, 40, 35, 1, 10, "新手起點，醫院與訓練房都在這裡。"},
	{"t1000", "town", "萨姆吉尔村", 1000, 80, 80, 0, 0, "萨伊那斯的村庄，商店齊全。"},
	{"t1100", "town", "柯奥村", 1100, 65, 75, 0, 0, ""},
	{"t1200", "town", "柯尔克村", 1200, 64, 75, 0, 0, ""},
	{"t1300", "town", "霍特尔村", 1300, 50, 55, 0, 0, ""},
	{"t1400", "town", "卡坦村", 1400, 75, 80, 0, 0, ""},
	{"t2000", "town", "玛丽娜丝渔村", 2000, 75, 85, 0, 0, "出生村之一，近海。"},
	{"t3000", "town", "加加村", 3000, 85, 80, 0, 0, "出生村之一。"},
	{"t3100", "town", "塔姆塔姆村", 3100, 55, 60, 0, 0, ""},
	{"t3200", "town", "多多村", 3200, 55, 60, 0, 0, ""},
	{"t3300", "town", "乌鲁力村", 3300, 57, 55, 0, 0, ""},
	{"t3400", "town", "奇喀喀村", 3400, 55, 59, 0, 0, ""},
	{"t4000", "town", "卡鲁它那村", 4000, 80, 85, 0, 0, "出生村之一。"},
	{"t5000", "town", "福尔德村", 5000, 42, 35, 0, 0, "吉鲁岛南方的村庄。"},
	{"t5100", "town", "达那村", 5100, 45, 36, 0, 0, "吉鲁岛北方的村庄。"},
	{"t6000", "town", "奇努伊村", 6000, 58, 65, 0, 0, ""},
	{"t7350", "town", "蒙达村", 7350, 55, 50, 0, 0, "伊甸大陆的村庄。"},
	{"t7402", "town", "凯菈村", 7402, 100, 75, 0, 0, "伊甸大陆的村庄。"},
	{"t51100", "town", "欧乐村", 51100, 80, 80, 0, 0, ""},
	// 洞穴（只限最上層／入口層）
	{"c8016", "cave", "新手试练洞窟地下一楼", 8016, 21, 3, 1, 25, "敵人約1-10級，新手練功。"},
	{"c10001", "cave", "阿布的洞窟地下１楼", 10001, 39, 3, 15, 30, "敵人約20-22級。"},
	{"c31001", "cave", "加都洛的洞窟１楼", 31001, 25, 48, 0, 0, "吉鲁岛洞窟入口。"},
	{"c31101", "cave", "美鲁娜的洞窟１楼", 31101, 1, 28, 0, 0, "吉鲁岛洞窟入口。"},
	{"c31401", "cave", "奇努伊的海底通路", 31401, 12, 1, 0, 0, "海底通路入口。"},
	{"c31301", "cave", "吉鲁的海底通路", 31301, 29, 4, 25, 45, "敵人約35-38級。"},
	{"c31601", "cave", "方位的祠", 31601, 16, 68, 40, 55, "敵人約45-48級。"},
	{"c31701", "cave", "五兄弟的山寨地下１楼", 31701, 28, 48, 45, 65, "山寨入口，敵人50級起。"},
	{"c31901", "cave", "吉鲁采石场１楼", 31901, 1, 44, 50, 65, "敵人約55-57級。"},
	{"c31801", "cave", "阿斯玛鲁矿山１楼", 31801, 38, 48, 55, 80, "礦山入口，越深敵人越強。"},
	{"c5570", "cave", "水坝遗迹南方洞窟", 5570, 1, 55, 55, 75, "敵人約60-70級。"},
	{"c8010", "cave", "沙己夫洞窟地下一楼", 8010, 62, 22, 65, 85, "敵人約70-80級。"},
	{"c8001", "cave", "史东尔洞窟地下一楼", 8001, 1, 54, 75, 95, "敵人約80-90級。"},
	{"c32001", "cave", "漆黑的洞窟 地下1楼", 32001, 6, 3, 80, 100, "敵人約85-87級，轉生之路入口。"},
	{"c41", "cave", "梦幻的洞窟", 41, 10, 8, 0, 0, "沙姆岛的洞窟入口。"},
	{"c150", "cave", "龙蜥洞窟", 150, 43, 36, 110, 140, "敵人約120-140級，高手專用。"},
}

// FindTeleportDest 按編號或名稱（子字串）搵目的地。
func FindTeleportDest(key string) *TeleportDest {
	key = strings.ToLower(strings.TrimSpace(key))
	for i := range TeleportDests {
		if TeleportDests[i].ID == key {
			return &TeleportDests[i]
		}
	}
	for i := range TeleportDests {
		if strings.Contains(TeleportDests[i].Name, key) {
			return &TeleportDests[i]
		}
	}
	return nil
}

// teleportChat 處理 /tp、/teleport、/傳送列表：
//
//	/tp list [關鍵字]  列出目的地（可搜尋）
//	/tp <編號|名稱>    傳送
//	/tp on|off|status GM 開關（入審計）
//
// 回傳 true 表示已當指令處理。
func (w *World) teleportChat(e *entity, text string) bool {
	f := strings.Fields(text)
	if len(f) == 0 || (f[0] != "/tp" && f[0] != "/teleport" && f[0] != "/傳送列表" && f[0] != "/传送列表") {
		return false
	}
	cfg := w.Rules.Teleport
	if len(f) > 1 && (f[1] == "on" || f[1] == "off" || f[1] == "status") {
		if !e.gm {
			w.sysMsg(e, "只有 GM 可以開關傳送列表。", colorYellow)
			return true
		}
		if f[1] != "status" {
			w.Rules.Teleport.Enabled = f[1] == "on"
			w.auditGM(e, text, "傳送列表"+f[1])
		}
		w.sysMsg(e, fmt.Sprintf("傳送列表：%v，費用 %d 石幣，冷卻 %d 秒，共 %d 個目的地。",
			map[bool]string{true: "開啟", false: "關閉"}[w.Rules.Teleport.Enabled], cfg.Cost, cfg.CooldownSec, len(TeleportDests)), colorYellow)
		return true
	}
	if len(f) == 1 || f[1] == "list" {
		kw := ""
		if len(f) > 2 {
			kw = strings.Join(f[2:], " ")
		}
		var b strings.Builder
		b.WriteString("傳送列表（/tp 編號 傳送，洞穴只到入口層）：")
		n := 0
		for _, d := range TeleportDests {
			if kw != "" && !strings.Contains(d.Name, kw) && d.ID != strings.ToLower(kw) {
				continue
			}
			cat := "城鎮"
			if d.Cat == "cave" {
				cat = "洞穴"
			}
			rec := ""
			if d.Min > 0 {
				rec = fmt.Sprintf(" 推薦%d-%d級", d.Min, d.Max)
			}
			fmt.Fprintf(&b, "\n[%s] %s %s%s", cat, d.ID, d.Name, rec)
			n++
		}
		if n == 0 {
			b.WriteString("\n（沒有符合的目的地）")
		}
		w.sysMsg(e, b.String(), colorYellow)
		return true
	}
	d := FindTeleportDest(strings.Join(f[1:], " "))
	if d == nil {
		w.sysMsg(e, "找不到這個目的地，打 /tp list 看列表。", colorYellow)
		return true
	}
	w.teleportTo(e, d)
	return true
}

// teleportTo 驗證後傳送（隊伍與陪練經 placeOnFloor 跟隨）。
func (w *World) teleportTo(e *entity, d *TeleportDest) {
	cfg := w.Rules.Teleport
	switch {
	case e.companionOf != nil:
		return
	case !cfg.Enabled:
		w.sysMsg(e, "傳送列表暫時關閉。", colorYellow)
		return
	case e.fight != nil || e.watch != nil:
		w.sysMsg(e, "戰鬥中不能傳送。", colorYellow)
		return
	case slices.Contains(w.arena.queue, e):
		w.sysMsg(e, "競技場排隊中不能傳送，先取消排隊。", colorYellow)
		return
	case e.trade != nil || e.stall != nil || e.buying != nil:
		w.sysMsg(e, "交易/擺攤中不能傳送。", colorYellow)
		return
	case e.isFollower():
		w.sysMsg(e, "隊員不能自己傳送，請隊長使用傳送列表。", colorYellow)
		return
	case w.now().Before(e.levelSpotAt):
		w.sysMsg(e, fmt.Sprintf("傳送冷卻中，還有 %d 秒。", int(e.levelSpotAt.Sub(w.now()).Seconds())+1), colorYellow)
		return
	case cfg.Cost > 0 && e.char.Gold < cfg.Cost:
		w.sysMsg(e, fmt.Sprintf("傳送要 %d 石幣，你不夠。", cfg.Cost), colorYellow)
		return
	}
	floor := w.game.Floors[d.Floor]
	if floor == nil || !w.game.Tiles.Walkable(floor, d.X, d.Y) {
		w.log.Error("傳送目的地座標不可走", "dest", d.Name, "floor", d.Floor, "x", d.X, "y", d.Y)
		w.sysMsg(e, "傳送地點暫時不可用，請通知 GM。", colorYellow)
		return
	}
	if cfg.Cost > 0 {
		e.char.Gold -= cfg.Cost
	}
	cd := cfg.CooldownSec
	if cd < 0 {
		cd = 0
	}
	e.levelSpotAt = w.now().Add(time.Duration(cd) * time.Second)
	w.placeOnFloor(e, d.Floor, d.X, d.Y, e.dir)
	w.save(e)
	msg := fmt.Sprintf("已傳送到【%s】。", d.Name)
	if d.Note != "" {
		msg += d.Note
	}
	w.sysMsg(e, msg, colorYellow)
}
