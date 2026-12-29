// 傳送列表目的地（與服務端 teleport.go 同表；傳送由服務端驗證座標/冷卻/狀態/費用）。
// 洞穴類只限最上層／入口層。名稱簡體源文字，顯示經 i18n 轉繁。

export interface TeleportDest {
  id: string; cat: "town" | "cave"; name: string; min: number; max: number; note: string;
}

export const TELEPORT_DESTS: TeleportDest[] = [
  { id: "t815", cat: "town", name: "新手村", min: 1, max: 10, note: "新手起點" },
  { id: "t1000", cat: "town", name: "萨姆吉尔村", min: 0, max: 0, note: "商店齊全" },
  { id: "t1100", cat: "town", name: "柯奥村", min: 0, max: 0, note: "" },
  { id: "t1200", cat: "town", name: "柯尔克村", min: 0, max: 0, note: "" },
  { id: "t1300", cat: "town", name: "霍特尔村", min: 0, max: 0, note: "" },
  { id: "t1400", cat: "town", name: "卡坦村", min: 0, max: 0, note: "" },
  { id: "t2000", cat: "town", name: "玛丽娜丝渔村", min: 0, max: 0, note: "出生村" },
  { id: "t3000", cat: "town", name: "加加村", min: 0, max: 0, note: "出生村" },
  { id: "t3100", cat: "town", name: "塔姆塔姆村", min: 0, max: 0, note: "" },
  { id: "t3200", cat: "town", name: "多多村", min: 0, max: 0, note: "" },
  { id: "t3300", cat: "town", name: "乌鲁力村", min: 0, max: 0, note: "" },
  { id: "t3400", cat: "town", name: "奇喀喀村", min: 0, max: 0, note: "" },
  { id: "t4000", cat: "town", name: "卡鲁它那村", min: 0, max: 0, note: "出生村" },
  { id: "t5000", cat: "town", name: "福尔德村", min: 0, max: 0, note: "吉鲁岛南" },
  { id: "t5100", cat: "town", name: "达那村", min: 0, max: 0, note: "吉鲁岛北" },
  { id: "t6000", cat: "town", name: "奇努伊村", min: 0, max: 0, note: "" },
  { id: "t7350", cat: "town", name: "蒙达村", min: 0, max: 0, note: "伊甸大陆" },
  { id: "t7402", cat: "town", name: "凯菈村", min: 0, max: 0, note: "伊甸大陆" },
  { id: "t51100", cat: "town", name: "欧乐村", min: 0, max: 0, note: "" },
  { id: "c8016", cat: "cave", name: "新手试练洞窟地下一楼", min: 1, max: 25, note: "敵人約1-10級" },
  { id: "c10001", cat: "cave", name: "阿布的洞窟地下１楼", min: 15, max: 30, note: "敵人約20-22級" },
  { id: "c31001", cat: "cave", name: "加都洛的洞窟１楼", min: 0, max: 0, note: "吉鲁岛入口" },
  { id: "c31101", cat: "cave", name: "美鲁娜的洞窟１楼", min: 0, max: 0, note: "吉鲁岛入口" },
  { id: "c31401", cat: "cave", name: "奇努伊的海底通路", min: 0, max: 0, note: "通路入口" },
  { id: "c31301", cat: "cave", name: "吉鲁的海底通路", min: 25, max: 45, note: "敵人約35-38級" },
  { id: "c31601", cat: "cave", name: "方位的祠", min: 40, max: 55, note: "敵人約45-48級" },
  { id: "c31701", cat: "cave", name: "五兄弟的山寨地下１楼", min: 45, max: 65, note: "敵人50級起" },
  { id: "c31901", cat: "cave", name: "吉鲁采石场１楼", min: 50, max: 65, note: "敵人約55-57級" },
  { id: "c31801", cat: "cave", name: "阿斯玛鲁矿山１楼", min: 55, max: 80, note: "礦山入口" },
  { id: "c5570", cat: "cave", name: "水坝遗迹南方洞窟", min: 55, max: 75, note: "敵人約60-70級" },
  { id: "c8010", cat: "cave", name: "沙己夫洞窟地下一楼", min: 65, max: 85, note: "敵人約70-80級" },
  { id: "c8001", cat: "cave", name: "史东尔洞窟地下一楼", min: 75, max: 95, note: "敵人約80-90級" },
  { id: "c32001", cat: "cave", name: "漆黑的洞窟 地下1楼", min: 80, max: 100, note: "敵人約85-87級" },
  { id: "c41", cat: "cave", name: "梦幻的洞窟", min: 0, max: 0, note: "沙姆岛入口" },
  { id: "c150", cat: "cave", name: "龙蜥洞窟", min: 110, max: 140, note: "敵人約120-140級" },
];

export const TELEPORT_PAGE = 9; // 每頁行數

/** 按分類（＋關鍵字）篩選目的地 */
export function filterDests(cat: "town" | "cave" | "all", kw = ""): TeleportDest[] {
  return TELEPORT_DESTS.filter((d) =>
    (cat === "all" || d.cat === cat) && (!kw || d.name.includes(kw) || d.id === kw.toLowerCase()));
}

/** 呢個目的地啱唔啱而家等級（推薦高亮；不限等級唔高亮） */
export function destRecommended(d: TeleportDest, level: number): boolean {
  return d.min > 0 && level >= d.min && level <= d.max;
}

/** 頁數與夾頁 */
export function destPages(count: number): number {
  return Math.max(1, Math.ceil(count / TELEPORT_PAGE));
}
export function clampDestPage(page: number, count: number): number {
  return Math.max(0, Math.min(page, destPages(count) - 1));
}
