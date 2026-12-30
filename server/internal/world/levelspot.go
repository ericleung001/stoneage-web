package world

// 新手練級傳送（額外新功能）：指南面板按等級推薦練級地點，一按傳送過去。
// 地點全部經遊戲資料核實：樓層存在、座標可走、該格在遇敵區內、敵人等級合適
// （starter_test.go TestLevelSpotsVerified 逐個驗證，資料改版會即刻發現）。
// 傳送經聊天指令 /levelspot [編號]（指南按鈕送出），唔使改協議；
// 服務端驗證：戰鬥/觀戰/交易/擺攤中唔得、隊員唔得（隊長傳送全隊+陪練跟隨）、30 秒冷卻。

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// LevelSpot 是一個練級推薦地點。
type LevelSpot struct {
	Min, Max   int    // 推薦等級範圍（0轉）
	Name       string // 地點名（同地圖顯示名一致）
	Floor      int
	X, Y       int
	EnemyRange string // 敵人等級（資料核實）
	Note       string
}

// LevelSpots 是推薦表（經驗 3 倍節奏：敵人等級貼近範圍上半，陪練助戰下安全）。
var LevelSpots = []LevelSpot{
	{1, 25, "新手试练洞窟地下一楼", 8016, 21, 3, "3-10", "先在這裡熟悉戰鬥與自動戰鬥，之後往阿布的洞窟推進。"},
	{25, 45, "吉鲁的海底通路", 31301, 29, 4, "35-38", "怪物密集，記得帶回復道具與陪練。"},
	{45, 60, "五兄弟的山寨地下3楼", 31703, 22, 3, "54-56", "山寨練功升級穩定，組隊或雙陪練更安全。"},
	{60, 80, "阿斯玛鲁矿山6楼", 31806, 6, 4, "60-63", "礦山深處經驗好，注意補血設定。"},
	{80, 100, "漆黑的洞窟 地下1楼", 32001, 6, 3, "87", "漆黑洞窟入口，往深層敵人更強，量力而行。"},
	{100, 120, "斯洛克洞窟第六层", 60071, 10, 5, "101-110", "衝 120 級準備轉生前置，裝備與寵物要跟上。"}, // 6,2 係孤立可走格（四邊岩石封死），10,5 先係開闊練功區
}

// RecommendedSpot 按等級（轉生後按當下等級）回傳推薦地點編號（0 起）。
func RecommendedSpot(level, trans int) int {
	for i, s := range LevelSpots {
		if level <= s.Max {
			return i
		}
	}
	return len(LevelSpots) - 1
}

const levelSpotCooldown = 30 * time.Second

// levelSpotChat 處理 /levelspot [編號]（編號 1..6，不寫用推薦）。回傳 true 表示已當指令處理。
func (w *World) levelSpotChat(e *entity, text string) bool {
	f := strings.Fields(text)
	if len(f) == 0 || (f[0] != "/levelspot" && f[0] != "/練級傳送" && f[0] != "/练级传送") {
		return false
	}
	idx := RecommendedSpot(e.char.Level, e.char.Trans)
	if len(f) > 1 {
		n, err := strconv.Atoi(f[1])
		if err != nil || n < 1 || n > len(LevelSpots) {
			w.sysMsg(e, fmt.Sprintf("用法：/levelspot [1-%d]，不寫編號傳送去推薦地點。", len(LevelSpots)), colorYellow)
			return true
		}
		idx = n - 1
	}
	w.teleportLevelSpot(e, idx)
	return true
}

// teleportLevelSpot 驗證後傳送去練級地點（隊伍與陪練經 placeOnFloor 跟隨）。
func (w *World) teleportLevelSpot(e *entity, idx int) {
	spot := LevelSpots[idx]
	switch {
	case e.companionOf != nil:
		return
	case e.fight != nil || e.watch != nil:
		w.sysMsg(e, "戰鬥中不能傳送。", colorYellow)
		return
	case e.trade != nil || e.stall != nil || e.buying != nil:
		w.sysMsg(e, "交易/擺攤中不能傳送。", colorYellow)
		return
	case e.isFollower():
		w.sysMsg(e, "隊員不能自己傳送，請隊長使用練級傳送。", colorYellow)
		return
	case w.now().Before(e.levelSpotAt):
		w.sysMsg(e, fmt.Sprintf("練級傳送冷卻中，還有 %d 秒。", int(e.levelSpotAt.Sub(w.now()).Seconds())+1), colorYellow)
		return
	}
	floor := w.game.Floors[spot.Floor]
	if floor == nil || !w.game.Tiles.Walkable(floor, spot.X, spot.Y) {
		w.log.Error("練級地點座標不可走", "spot", spot.Name, "floor", spot.Floor, "x", spot.X, "y", spot.Y)
		w.sysMsg(e, "傳送地點暫時不可用，請通知 GM。", colorYellow)
		return
	}
	e.levelSpotAt = w.now().Add(levelSpotCooldown)
	w.placeOnFloor(e, spot.Floor, spot.X, spot.Y, e.dir)
	w.save(e)
	w.sysMsg(e, fmt.Sprintf("已傳送到【%s】（推薦 %d-%d 級，敵人約 %s 級）。%s",
		spot.Name, spot.Min, spot.Max, spot.EnemyRange, spot.Note), colorYellow)
}
