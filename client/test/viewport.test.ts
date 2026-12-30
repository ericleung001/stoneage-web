// 真闊螢幕視口測試：邏輯闊自適應/封頂、舞台尺寸、座標映射、錨點、背景 cover。
import assert from "node:assert/strict";
import test from "node:test";
import { MAX_VIEW_W, MIN_VIEW_W, coverRect, logicalWidthFor, parseInset, rightX, setViewWidth, stageRectFor, stageSizeFor, viewOx } from "../src/viewport.ts";
import { logicalPoint } from "../src/ui.ts";

test("邏輯闊跟比例：4:3=800、16:9≈1067、超闊封頂 1280、直身 800", () => {
  assert.equal(logicalWidthFor(1024, 768), 800);
  assert.ok(Math.abs(logicalWidthFor(1920, 1080) - 1066.67) < 0.01);
  assert.ok(Math.abs(logicalWidthFor(1366, 768) - 1067.19) < 0.01);
  assert.equal(logicalWidthFor(3440, 1440), MAX_VIEW_W);
  assert.equal(logicalWidthFor(390, 844), MIN_VIEW_W);
  assert.equal(logicalWidthFor(0, 0), MIN_VIEW_W);
});

test("舞台尺寸：16:9 填滿、超闊留邊、直身上下留邊、唔變形", () => {
  const fhd = stageSizeFor(1920, 1080);
  assert.equal(fhd.cssW, 1920); assert.equal(fhd.cssH, 1080); assert.ok(Math.abs(fhd.logicalW - 1066.67) < 0.01);
  const uw = stageSizeFor(3440, 1440);
  assert.equal(uw.logicalW, 1280);
  assert.equal(uw.cssH, 1440);
  assert.equal(uw.cssW, 3072); // 1440 × 1280/600，左右各留 184
  const ph = stageSizeFor(390, 844);
  assert.equal(ph.logicalW, 800);
  assert.equal(ph.cssW, 390);
  assert.ok(Math.abs(ph.cssH - 292.5) < 0.01);
  for (const [w, h] of [[1920, 1080], [3440, 1440], [390, 844], [800, 600]] as const) {
    const s = stageSizeFor(w, h);
    assert.ok(Math.abs(s.cssW / s.cssH - s.logicalW / 600) < 0.01, "舞台比例 = 邏輯比例");
  }
});

test("座標映射：800 / 1067 / 1280 闊中心同角落", () => {
  for (const w of [800, 1067, 1280]) {
    setViewWidth(w);
    assert.equal(viewOx(), (w - 800) / 2);
    assert.equal(rightX(8), w - 8);
    const rect = { left: 100, top: 50, width: w * 1.5, height: 900 };
    assert.deepEqual(logicalPoint(100, 50, rect), [0, 0]);
    const [cx, cy] = logicalPoint(100 + rect.width / 2, 50 + 450, rect);
    assert.ok(Math.abs(cx - w / 2) < 0.01 && cy === 300, `中心 → (${w / 2},300)`);
    const [ex] = logicalPoint(100 + rect.width, 50, rect);
    assert.ok(Math.abs(ex - w) < 0.01, "右緣 → 邏輯闊");
  }
  setViewWidth(800);
});

test("setViewWidth 封頂封底", () => {
  setViewWidth(9999); assert.equal(viewOx(), (MAX_VIEW_W - 800) / 2);
  setViewWidth(100); assert.equal(viewOx(), 0);
});

test("背景 cover：唔變形填滿、置中裁溢出", () => {
  // 800×600 圖喺 1067×600 視口：按闊放大，上下裁
  const [x, y, w, h] = coverRect(800, 600, 1067, 600);
  assert.ok(Math.abs(w - 1067) < 0.01 && Math.abs(h - 800.25) < 0.01);
  assert.equal(x, 0); assert.ok(y < 0);
  assert.ok(Math.abs(w / h - 800 / 600) < 0.001, "比例不變");
  // 800 視口原圖原大
  assert.deepEqual(coverRect(800, 600, 800, 600), [0, 0, 800, 600]);
});

test("safe-area：iPhone 橫屏舞台扣瀏海/home indicator，底邊喺安全區內", () => {
  // 844×390，左右瀏海 47、底 home indicator 21
  const r = stageRectFor(844, 390, { top: 0, right: 47, bottom: 21, left: 47 });
  assert.ok(r.left >= 47 && r.left + r.cssW <= 844 - 47 + 0.01);
  assert.ok(r.top + r.cssH <= 390 - 21 + 0.01, "底行避開 home indicator");
  assert.ok(Math.abs(r.cssW / r.cssH - r.logicalW / 600) < 0.01, "唔變形");
});

test("safe-area：直屏 + 軟鍵盤 offset，舞台喺可見範圍內", () => {
  const r = stageRectFor(390, 500, { top: 47, right: 0, bottom: 34, left: 0 }, 0, 120);
  assert.equal(r.cssW, 390);
  assert.ok(r.top >= 120 + 47);
  assert.ok(r.top + r.cssH <= 120 + 500 - 34 + 0.01);
  // 無 inset 時同 stageSizeFor 一致、置中
  const d = stageRectFor(1920, 1080);
  assert.deepEqual([d.cssW, d.cssH, d.left, d.top], [1920, 1080, 0, 0]);
});

test("parseInset：px 字串解析，垃圾值回 0", () => {
  assert.equal(parseInset("34px"), 34);
  assert.equal(parseInset(" 0px"), 0);
  assert.equal(parseInset(""), 0);
  assert.equal(parseInset(null), 0);
  assert.equal(parseInset("-5px"), 0);
});

import { loginLayout, logicalWidthFor as lwf, stageRectFor as srf } from "../src/viewport.ts";
test("每畫面模式：登入/遊戲 wide 擴闊、選角/創角 4:3 固定 800", () => {
  assert.ok(Math.abs(lwf(1920, 1080, "wide") - 1066.67) < 0.01);
  assert.equal(lwf(1920, 1080, "4:3"), 800);
  assert.equal(lwf(3440, 1440, "4:3"), 800);
  const r = srf(1920, 1080, { top: 0, right: 0, bottom: 0, left: 0 }, 0, 0, "4:3");
  assert.equal(r.logicalW, 800); assert.equal(r.cssH, 1080); assert.equal(r.cssW, 1440); // 4:3 置中留邊
  assert.equal(r.left, 240);
});
test("登入佈局：闊屏兩欄、窄屏單欄面板唔擋表單", () => {
  const w = loginLayout(1067);
  assert.equal(w.wide, true); assert.ok(w.leftX + w.leftW < w.panelX); assert.ok(w.panelX + w.panelW <= 1067);
  const n = loginLayout(800);
  assert.equal(n.wide, false); assert.ok(n.leftX >= 0 && n.leftX + n.leftW <= 800);
  assert.ok(n.panelY >= 420);
});

import { centeredNativeRect } from "../src/viewport.ts";
test("選角背景原生置中：640 圖喺 800 舞台 = (80,60)，燒入標籤同數字欄唔疊", () => {
  assert.deepEqual(centeredNativeRect(640, 480), [80, 60, 640, 480]);
  assert.deepEqual(centeredNativeRect(800, 600), [0, 0, 800, 600]);
  // 選角左欄（640 座標）：數字欄 x=104..125、屬性標籤 x≈160、屬性條 x=208
  // 原生映射 +80：數字 184..205、標籤 240、條 288 —— 互不重疊
  const [ox] = centeredNativeRect(640, 480);
  assert.ok(ox + 125 < ox + 160 && ox + 160 < ox + 208);
  // 舊 cover 放大 1.25 倍時標籤去到 200、條去到 260，同數字欄 184..205 疊住（手機截圖走位）
  assert.ok(160 * 1.25 < 205, "cover 映射會疊，證明唔可以用 cover");
});

test("手機比例：登入兩欄/單欄唔出界、選角 4:3 舞台置中", () => {
  const insets = { top: 0, right: 47, bottom: 21, left: 47 };
  for (const [w, h] of [[844, 390], [932, 430]] as const) {
    const login = stageRectFor(w, h, insets, 0, 0, "wide");
    const L = loginLayout(login.logicalW);
    assert.equal(L.wide, true);
    assert.ok(L.leftX + L.leftW < L.panelX && L.panelX + L.panelW <= login.logicalW, "登入兩欄唔重疊唔出界");
    const chr = stageRectFor(w, h, insets, 0, 0, "4:3");
    assert.equal(chr.logicalW, 800);
    assert.ok(Math.abs(chr.cssW / chr.cssH - 4 / 3) < 0.01);
    assert.ok(chr.left >= insets.left && chr.top + chr.cssH <= h - insets.bottom + 0.01);
  }
  const portrait = stageRectFor(390, 844, { top: 47, right: 0, bottom: 34, left: 0 }, 0, 0, "wide");
  const P = loginLayout(portrait.logicalW);
  assert.equal(P.wide, false);
  assert.ok(P.leftX >= 0 && P.leftX + P.leftW <= portrait.logicalW, "直屏單欄唔出界");
});

import { DISCORD_INVITE_URL, loginTopBarRect } from "../src/viewport.ts";
test("登入頁 Discord 按鈕：右上角語言列左邊，800/1067/1280 唔出界唔重疊", () => {
  assert.equal(DISCORD_INVITE_URL, "https://discord.gg/qdXbbfzu9D");
  for (const viewW of [800, 1067, 1280]) {
    const langW = 190; // 繁體中文 | 简体中文 約闊
    const R = loginTopBarRect(viewW, langW);
    assert.ok(R.barX >= 320, "唔疊左上標題");
    assert.ok(R.discordX + R.discordW < R.langX, "Discord 同語言列唔重疊");
    assert.ok(R.langX + langW <= viewW - 8, "語言列唔出右界");
    assert.ok(R.discordH >= 26 && R.discordW >= 140, "手機㩒得到");
  }
});

import { loginDialogRect } from "../src/viewport.ts";
test("註冊/找回對話框：800/1067/1280 唔疊公告唔出界，輸入框同按鈕入框內", () => {
  for (const viewW of [800, 1067, 1280]) {
    const D = loginDialogRect(viewW), L = loginLayout(viewW);
    assert.ok(D.x >= 0 && D.x + D.w <= viewW && D.y >= 0 && D.y + D.h <= 600, `${viewW} 對話框出界`);
    if (L.wide) assert.ok(D.x + D.w < L.panelX, `${viewW} 對話框疊公告面板`);
    // 輸入框（x+120..x+320）同按鈕行（y+214）全部喺框內
    assert.ok(D.x + 320 <= D.x + D.w && D.y + 214 + 16 <= D.y + D.h);
    const R = loginTopBarRect(viewW, 190);
    assert.ok(D.y > R.barY + R.barH, `${viewW} 對話框疊 Discord/語言頂欄`);
  }
  // 手機橫屏邏輯闊同樣並排唔重疊
  for (const [w, h] of [[844, 390], [932, 430]] as const) {
    const logicalW = stageRectFor(w, h, { top: 0, right: 47, bottom: 21, left: 47 }, 0, 0, "wide").logicalW;
    const D = loginDialogRect(logicalW), L = loginLayout(logicalW);
    assert.ok(D.x + D.w < L.panelX, `${w}x${h} 對話框疊公告`);
  }
});
