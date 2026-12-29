// 左上快捷按鈕版面測試：指南／傳送列表／組隊招募／寵物排行互不重疊。運行：node client/test/shortcuts.test.ts
import { SHORTCUT_H, SHORTCUT_W, rectsOverlap, shortcutLayout, type ShortcutRect } from "../src/shortcuts.ts";
import { display, setLang } from "../src/i18n.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

for (const viewW of [800, 1067, 1280]) {
  const l = shortcutLayout(viewW);
  const all = [l.guide, l.teleport, l.partyFinder, l.petRank];
  ok(all.every((a, i) => all.every((b, j) => i >= j || !rectsOverlap(a, b))),
    `${viewW} 四掣互不重疊（傳送唔再疊組隊、寵物排行唔疊組隊）`);
  ok(all.every((r) => r.x >= 8 && r.x + r.w <= viewW - 8), `${viewW} 唔出畫面左右`);
  // 原版左上選單約 y 0..63；小地圖右上 x=viewW-168..；聊天/底欄 y>500；觸控掣喺底部兩角
  const topMenu: ShortcutRect = { x: 0, y: 0, w: 240, h: 63 };
  const minimap: ShortcutRect = { x: viewW - 168, y: 88, w: 160, h: 112 };
  const chat: ShortcutRect = { x: 0, y: 500, w: viewW, h: 100 };
  ok(all.every((r) => !rectsOverlap(r, topMenu) && !rectsOverlap(r, minimap) && !rectsOverlap(r, chat)),
    `${viewW} 唔撞頂部選單/小地圖/聊天區`);
  ok(all.every((r) => r.w >= 104 && r.h >= 26), `${viewW} 觸控範圍夠大 ${SHORTCUT_W}x${SHORTCUT_H}`);
  ok(l.guide.y < l.teleport.y && l.teleport.y < l.partyFinder.y && l.partyFinder.y < l.petRank.y, `${viewW} 直排順序指南>傳送>組隊>寵物排行`);
}
// 標籤繁簡（4 字，掣闊容得下置中文字）
setLang("zh-Hant");
ok(display("传送列表") === "傳送列表" && display("组队招募") === "組隊招募" && display("新手指南") === "新手指南" && display("宠物排行") === "寵物排行", "繁體標籤");
setLang("zh-Hans");
ok(display("传送列表") === "传送列表" && display("组队招募") === "组队招募" && display("宠物排行") === "宠物排行", "簡體標籤");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
