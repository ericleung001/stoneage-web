// 真闊螢幕視口測試：邏輯闊自適應/封頂、舞台尺寸、座標映射、錨點、背景 cover。
import assert from "node:assert/strict";
import test from "node:test";
import { MAX_VIEW_W, MIN_VIEW_W, coverRect, logicalWidthFor, rightX, setViewWidth, stageSizeFor, viewOx } from "../src/viewport.ts";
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
