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
