// 傳送列表目的地與篩選測試。運行：node client/test/teleport.test.ts
import { TELEPORT_DESTS, clampDestPage, destPages, destRecommended, filterDests } from "../src/teleport.ts";
import { display, setLang } from "../src/i18n.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const towns = filterDests("town"), caves = filterDests("cave");
ok(towns.length >= 15 && caves.length >= 12, `城鎮 ${towns.length} 洞穴 ${caves.length}`);
ok(new Set(TELEPORT_DESTS.map((d) => d.id)).size === TELEPORT_DESTS.length, "編號不重複");
// 洞穴只限最上層入口，唔可以有深層
const deep = ["地下二", "地下三", "地下四", "地下五", "地下六", "地下２", "地下３", "２楼", "３楼", "2楼", "3楼", "第二层", "第三层", "第六层", "底层"];
ok(caves.every((d) => !deep.some((k) => d.name.includes(k))), "洞穴全部最上層入口");
// 搜尋篩選
ok(filterDests("all", "漆黑").length === 1 && filterDests("cave", "t1000").length === 0, "關鍵字搜尋");
ok(filterDests("town", "村").length === towns.length, "城鎮搜尋村");
// 推薦高亮
const dark = caves.find((d) => d.id === "c32001")!;
ok(destRecommended(dark, 90) && !destRecommended(dark, 50), "按等級推薦高亮");
ok(!destRecommended(towns[1], 50), "不限等級不高亮");
// 分頁
ok(destPages(19) === 3 && clampDestPage(99, 19) === 2 && clampDestPage(-1, 19) === 0, "分頁夾頁");
// 繁簡顯示
setLang("zh-Hant");
ok(display("传送列表") === "傳送列表" && display("萨姆吉尔村") === "薩姆吉爾村", "繁體轉換");
setLang("zh-Hans");
ok(display("传送列表") === "传送列表", "簡體原樣");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
