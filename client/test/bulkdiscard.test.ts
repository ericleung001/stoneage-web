// 批量丟棄測試：運行 node client/test/bulkdiscard.test.ts
import { bulkEntries, bulkSelectable, pruneBulk, type BulkEntry } from "../src/bulkdiscard.ts";
import { display, setLang } from "../src/i18n.ts";
let fail = 0;
const ok = (c: boolean, w: string) => { console.log(`${c ? "✓" : "✗"} ${w}`); if (!c) fail++; };
const it = (slot: number, id: number, name: string, pile = 1) => ({ slot, id, name, pile } as never);
ok(bulkSelectable(it(9, 1236, "带骨的肉", 99)), "背包肉可勾");
ok(!bulkSelectable(it(2, 13088, "斧头")), "裝備格唔可勾");
ok(!bulkSelectable(it(10, 990001, "陪练公仔")), "陪練公仔唔可勾");
ok(!bulkSelectable(it(11, 999, "*特殊物品")), "特殊物品唔可勾");
const sel = new Map<number, BulkEntry>([[12, { slot: 12, id: 1, count: 99, name: "肉" }], [9, { slot: 9, id: 2, count: 1, name: "石" }]]);
ok(bulkEntries(sel).map((e) => e.slot).join(",") === "9,12", "清單按格位排");
pruneBulk(sel, [it(9, 2, "石"), it(12, 1, "肉", 50)]);
ok(sel.size === 1 && sel.has(9), "數量變咗剔走勾選");
setLang("zh-Hant"); ok(display("批量丢弃") === "批量丟棄", "繁體批量丟棄");
setLang("zh-Hans"); ok(display("批量丢弃") === "批量丢弃", "簡體批量丢弃");
console.log(fail ? `${fail} 项失败` : "全部通过");
if (fail) process.exit(1);
