// 宠物排行榜版面/純函數測試：幾何唔重疊、品种搜尋、捲動夾位、四榜分組、成長格式、繁簡標籤。
// 運行：node client/test/petrank.test.ts
import {
  PETRANK_BOARD_LABELS, PETRANK_LAYOUT, PETRANK_VISIBLE_ROWS,
  boardEntries, clampSpeciesScroll, filterSpecies, fmtGrow, wrapBonus,
} from "../src/petrank.ts";
import { rectsOverlap, type ShortcutRect } from "../src/shortcuts.ts";
import { display, setLang } from "../src/i18n.ts";
import type { PetRankEntry, PetRankSpecies } from "../src/proto.gen.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const L = PETRANK_LAYOUT;
const rects: [string, ShortcutRect][] = [
  ["search", L.search], ["speciesList", L.speciesList], ["note", L.note],
  ["tabs", L.tabs], ["cards", L.cards], ["detail", L.detail],
];
// 全部喺窗口入面、窗口喺 800×600 入面
ok(L.win.x >= 0 && L.win.y >= 0 && L.win.x + L.win.w <= 800 && L.win.y + L.win.h <= 600, "窗口唔出 800×600");
for (const [name, r] of rects) {
  ok(r.x >= L.win.x && r.y >= L.win.y && r.x + r.w <= L.win.x + L.win.w && r.y + r.h <= L.win.y + L.win.h,
    `${name} 喺窗口入面`);
}
// 區塊互不重疊（左欄搜尋/清單/說明、右欄分頁/卡片/詳情）
for (let i = 0; i < rects.length; i++) {
  for (let j = i + 1; j < rects.length; j++) {
    ok(!rectsOverlap(rects[i][1], rects[j][1]), `${rects[i][0]} 唔撞 ${rects[j][0]}`);
  }
}
// 觸控尺寸：品種行高、分頁高夠大
ok(PETRANK_VISIBLE_ROWS >= 8 && L.tabs.h >= 32, `清單可見 ${PETRANK_VISIBLE_ROWS} 行、分頁高 ${L.tabs.h}`);

// 品种搜尋
const species: PetRankSpecies[] = [
  { species: 1, name: "乌力", count: 3, sprite: 1 },
  { species: 2, name: "乌宝宝", count: 1, sprite: 2 },
  { species: 3, name: "凯比", count: 2, sprite: 3 },
];
ok(filterSpecies(species, "").length === 3, "空搜尋全部品種");
ok(filterSpecies(species, "乌").length === 2, "搜尋「乌」中兩個");
ok(filterSpecies(species, "不存在").length === 0, "搜尋唔存在回空");
ok(filterSpecies([{ species: 9, name: "巴朵兰恩", count: 1, sprite: 1 }], "巴朵蘭恩").length === 1, "繁體搜尋簡體品種名");

// 捲動夾位
ok(clampSpeciesScroll(-5, 100) === 0, "捲動唔負數");
ok(clampSpeciesScroll(999, 100) === 100 - PETRANK_VISIBLE_ROWS, "捲動唔過尾");
ok(clampSpeciesScroll(5, 3) === 0, "品種少過一頁唔捲");

// 四榜分組照名次
const entry = (board: string, rank: number): PetRankEntry => ({
  rank, board, species: 1, petName: "乌力", freeName: "", ownerName: "甲", level: 100, trans: 0,
  sprite: 1, hp: 700, atk: 125, def: 125, agi: 100, total: 525, attrs: [0, 0, 0, 0],
  resist: [0, 0, 0, 0, 0, 0], bonus: "", totalRank: rank, statRank: rank,
  init: [0, 0, 0, 0], grow: [123, 0, 0, 0], predict: [0, 0, 0, 0],
});
const entries = [entry("atk", 2), entry("total", 1), entry("atk", 1), entry("total", 2)];
ok(boardEntries(entries, "total").map((e) => e.rank).join() === "1,2", "总战力榜照名次");
ok(boardEntries(entries, "agi").length === 0, "冇敏榜 entries 回空");
ok(PETRANK_BOARD_LABELS.join("/") === "总战力/最高攻/最高防/最高敏", "四榜標籤");

// 成長格式 ×100 → 兩位小數
ok(fmtGrow(123) === "1.23" && fmtGrow(0) === "0.00" && fmtGrow(1050) === "10.50", "每級成長格式");

// 加成折行：最長四段（總戰力+攻+防+敏全第1）唔突穿詳情面板
const bonusW = L.detail.w - 64 - 20;
const widthOf = (t: string) => [...t].reduce((a, c) => a + (c.charCodeAt(0) < 128 ? 8 : 14), 0);
for (const bonus of [
  "总战力第1：出战五抗+15，骑乘主人五抗+15；攻击第1：攻击+5%；防御第1：防御+5%；敏捷第1：敏捷+5%",
  "總戰力第1：出戰五抗+15，騎乘主人五抗+15；攻擊第1：攻擊+5%；防禦第1：防禦+5%；敏捷第1：敏捷+5%",
]) {
  const lines = wrapBonus(bonus, bonusW, widthOf);
  ok(lines.every((l) => widthOf(l) <= bonusW), `加成每行唔過 ${bonusW}px（${lines.length} 行）`);
  ok(lines.length <= 3, `加成最多三行（實際 ${lines.length}）`);
  ok(lines.join("；").replace(/；；/g, "；") === bonus, "加成折行唔漏字");
}
// 詳情版面預算：屬性/抗性各22 + 加成三行18 + 間距6 + 表頭20 + 三行20 + 尾註，唔出面板底
ok(10 + 22 + 22 + 3 * 18 + 6 + 20 + 3 * 20 + 4 + 14 <= L.detail.h, "詳情內容唔出面板底");

// 繁簡標籤
setLang("zh-Hant");
ok(display("宠物排行榜") === "寵物排行榜" && display("宠物排行") === "寵物排行" && display("总战力") === "總戰力",
  "繁體標籤");
ok(display("搜索品种") === "搜尋品種" && display("140级预测") === "140級預測", "繁體搜尋/預測");
setLang("zh-Hans");
ok(display("宠物排行榜") === "宠物排行榜" && display("总战力") === "总战力", "簡體標籤");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
