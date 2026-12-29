// GM 選單左清單捲動幾何：管理頁 22 項唔再溢出面板，選中項保持可見。
import assert from "node:assert/strict";
import test from "node:test";
import { GM_LIST_BOTTOM, GM_LIST_ROWS, GM_LIST_TOP, gmClampScroll, gmEnsureVisible, gmThumb } from "../src/gm.ts";

test("可視行數裝得落面板（底留關閉鈕位）", () => {
  assert.equal(GM_LIST_ROWS, 18);
  assert.ok(GM_LIST_TOP + GM_LIST_ROWS * 22 <= GM_LIST_BOTTOM);
  assert.ok(GM_LIST_BOTTOM <= 11 * 48 - 36, "清單底喺關閉鈕之上");
});

test("22 項管理頁：捲動範圍 0..4，最後一項捲得到", () => {
  assert.equal(gmClampScroll(0, 22), 0);
  assert.equal(gmClampScroll(99, 22), 4);
  assert.equal(gmClampScroll(-3, 22), 0);
  assert.equal(gmEnsureVisible(0, 21, 22), 4); // 選最後一項（改安全碼）自動捲落
  assert.equal(gmEnsureVisible(4, 0, 22), 0);
  assert.equal(gmEnsureVisible(2, 5, 22), 2); // 已可見唔郁
});

test("少過一頁嘅分頁唔捲", () => {
  for (const n of [2, 4, 6, 7, 8, 15, 18]) assert.equal(gmClampScroll(5, n), 0);
});

test("捲軸拇指：比例同位置", () => {
  const top = gmThumb(22, 0), bottom = gmThumb(22, 4);
  assert.ok(top.height < GM_LIST_BOTTOM - GM_LIST_TOP);
  assert.equal(top.top, 0);
  assert.ok(Math.abs(bottom.top + bottom.height - (GM_LIST_BOTTOM - GM_LIST_TOP)) < 0.01);
  assert.equal(gmThumb(8, 0).height, GM_LIST_BOTTOM - GM_LIST_TOP);
});
