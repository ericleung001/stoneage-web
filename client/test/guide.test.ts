// 新手指南內容與提示邏輯測試。運行：node client/test/guide.test.ts
import { GUIDE_ROWS_PER_PAGE, GUIDE_SECTIONS, LEVEL_SPOTS, LOGIN_ANNOUNCE, LOGIN_TUTORIAL, GuideWindow, guideSectionPages, paginateInfoPages, recommendedSpot, shouldShowGuideHint, wrapGuideText } from "../src/guide.ts";
import { display, setLang } from "../src/i18n.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 章節齊全：练级、宠物捕捉与交换、骑乘、组队、转生、活动
const ids = GUIDE_SECTIONS.map((s) => s.id);
ok(JSON.stringify(ids) === JSON.stringify(["leveling", "teleport", "pets", "riding", "petguide", "certificates", "party", "rebirth", "events"]), "九章齊全且順序正確（含傳送/可捉寵物/騎證）");
const all = GUIDE_SECTIONS.map((s) => s.title + s.lines.join("")).join("");
for (const kw of ["记录点", "任务查询", "捕捉", "交易", "骑乘", "忠诚", "组队", "80 级", "精灵王", "守护兽", "活动", "公告"])
  ok(all.includes(kw), `指南內容包含「${kw}」`);
ok(GUIDE_SECTIONS.every((s) => s.lines.length >= 2 && s.lines.every((l) => l.length > 10)), "每章都有實質內容");

// 活動章唔預設倍率/時段，只講以公告為準（活動框架未必已開）
const events = GUIDE_SECTIONS.find((s) => s.id === "events")!;
ok(events.lines.join("").includes("以当次公告"), "活動以公告為準");
ok(!/\d+\s*倍/.test(events.lines.join("")), "活動章不寫死倍率");

// 登录公告有新手速覽，教程包含全部指南章節
ok(LOGIN_ANNOUNCE.some(([h]) => h === "新手速览"), "登入公告有新手速覽");
ok(LOGIN_ANNOUNCE.flatMap(([, b]) => b).join("").includes("新手指南"), "公告指向遊戲內新手指南入口");
for (const s of GUIDE_SECTIONS) ok(LOGIN_TUTORIAL.some(([h]) => h === s.title), `登入教程包含「${s.title}」`);

// TC/SC：源文字簡體，繁體模式經 i18n 轉換、簡體原樣
setLang("zh-Hant");
ok(display(GUIDE_SECTIONS.find((x) => x.id === "pets")!.title) === "寵物捕捉與交換", "繁體模式轉換章節標題");
ok(display("组队练级") === "組隊練級", "繁體模式轉換內容");
const petsText = GUIDE_SECTIONS.find((x) => x.id === "pets")!.lines.join("");
ok(petsText.includes("残血") && petsText.includes("睡着再捉"), "簡體捉寵提示：殘血瞓着再捉");
ok(display(petsText).includes("殘血") && display(petsText).includes("睡著再捉"), "繁體捉寵提示：殘血睡著再捉");
setLang("zh-Hans");
ok(display(GUIDE_SECTIONS.find((x) => x.id === "pets")!.title) === "宠物捕捉与交换", "簡體模式原樣");

// 第一次提示：未看過先顯示，看過（"1"）不再顯示
ok(shouldShowGuideHint(null) && shouldShowGuideHint("") && shouldShowGuideHint("0"), "未看過顯示提示");
ok(!shouldShowGuideHint("1"), "看過不再顯示提示");

// 折行：全角計 1、半角計 0.5，唔超闊、唔丟字
const wrapped = wrapGuideText("组队练级与打任务怪都比单人稳，尤其新手期先组队再走远路。", 10);
ok(wrapped.every((l) => [...l].length <= 10), "折行不超闊");
ok(wrapped.join("") === "组队练级与打任务怪都比单人稳，尤其新手期先组队再走远路。", "折行不丟字");
ok(wrapGuideText("Ctrl+P 宠物窗口", 27).length === 1, "短句不折行");

// 練級推薦地點：十段逐級接駁（2026-12-30 玩家回饋 Lv12 打唔贏舊 1-25 段後細分）
ok(LEVEL_SPOTS.length === 10 && LEVEL_SPOTS[0].min === 1 && LEVEL_SPOTS[9].max === 120, "練級地點十段 1-120");
ok(LEVEL_SPOTS.every((s, i) => i === 0 || s.min === LEVEL_SPOTS[i - 1].max + 1), "練級分段連續唔跳級");
ok(recommendedSpot(1) === 0 && recommendedSpot(12) === 1 && recommendedSpot(25) === 3
  && recommendedSpot(58) === 6 && recommendedSpot(100) === 9 && recommendedSpot(120) === 9
  && recommendedSpot(140) === 9, "按等級推薦地點正確（Lv12 去第二段）");
ok(all.includes("不用每场重新换"), "指南說明出戰寵保留設定");
ok(all.includes("陪练公仔") && all.includes("金牌陪练"), "指南包含陪練公仔說明");

// 長章節分頁：每頁唔超窗口行數、唔丟字，長章（寵物/騎乘/組隊/轉生/活動）多過一頁
for (const s of GUIDE_SECTIONS) {
  const pages = guideSectionPages(s.lines);
  ok(pages.every((pg) => pg.length <= GUIDE_ROWS_PER_PAGE), `「${s.title}」每頁 <= ${GUIDE_ROWS_PER_PAGE} 行`);
  ok(pages.flat().filter(Boolean).join("") === s.lines.flatMap((l) => wrapGuideText(l, 27)).join(""), `「${s.title}」分頁唔丟字`);
  ok(pages.every((pg) => pg[0] !== "" && pg[pg.length - 1] !== ""), `「${s.title}」頁首尾冇空行`);
}
for (const id of ["pets", "riding", "party", "rebirth", "events"])
  ok(guideSectionPages(GUIDE_SECTIONS.find((s) => s.id === id)!.lines).length > 1, `${id} 長章節有分頁`);
// 幾何：內容 Y+64 起行距19，17行尾 Y+368，分頁掣 Y+406、頁腳 Y+436 唔重疊
ok(64 + (GUIDE_ROWS_PER_PAGE - 1) * 19 + 14 < 480 - 74, "指南尾行唔疊分頁掣");
// 登入面板拆頁：闊屏（約50字x15行）同窄屏高面板（約51字x15行）都唔截斷唔丟字
for (const [maxChars, rows] of [[50, 15], [51, 15], [28, 15]] as const) {
  const pages = paginateInfoPages(LOGIN_TUTORIAL, maxChars, rows);
  ok(pages.every(([, b]) => b.length <= rows), `登入教程 ${maxChars}字x${rows}行 每頁唔超行數`);
  ok(pages.flatMap(([, b]) => b).filter(Boolean).join("") ===
     LOGIN_TUTORIAL.flatMap(([, b]) => b.flatMap((l) => wrapGuideText(l, maxChars))).join(""),
     `登入教程 ${maxChars}字 拆頁唔丟字`);
  ok(pages.some(([h]) => h.includes("（续）")), `登入教程 ${maxChars}字 長章有續頁`);
}

// 關閉指南：撳窗口外、右上角✕、底部關閉掣都閂到（close 唔再無限遞迴）
{
  const mockUi = (clickedId: string) => ({
    originX: 0, bottomLine: "",
    window() {}, box() {}, hitBox() { return false; },
    hovered() { return false; },
    clicked(id: string) { return id === clickedId; },
    text(_x: number, _y: number, _t: string, _c: string, id?: string) { return id === clickedId; },
  }) as never;
  for (const id of ["guide-outside", "guide-close-x", "guide-close"]) {
    const g = new GuideWindow();
    g.open = true;
    g.frameWindow(mockUi(id), []);
    ok(!g.open, `撳 ${id} 關閉指南`);
  }
  const g = new GuideWindow();
  g.open = true;
  g.frameWindow(mockUi(""), []);
  ok(g.open, "冇撳關閉時指南保持開啟");
  g.close();
  ok(!g.open, "close() 直接關閉");
}

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
