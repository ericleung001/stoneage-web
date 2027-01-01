// 加工標記數量測試。運行：node client/test/mergeqty.test.ts
import { readFileSync } from "node:fs";
const items = readFileSync(new URL("../src/items.ts", import.meta.url), "utf8");
const ui = readFileSync(new URL("../src/ui.ts", import.meta.url), "utf8");
let fail = 0;
const ok = (c: boolean, w: string) => { console.log(`${c ? "✓" : "✗"} ${w}`); if (!c) fail++; };
ok(ui.includes("this.shift = e.shiftKey"), "右鍵記低Shift");
ok(items.includes("cur.count < Math.max(1, it.pile)"), "右鍵加數量上限係嗰疊");
ok(items.includes("if (cur.count > 1) cur.count--"), "Shift+右鍵減數量");
ok(items.includes("Array(m.count).fill(s)"), "送出同格重複代表數量");
ok(items.includes("×${this.mix.get(s)!.count}"), "顯示合成×N");
ok(items.includes("ui.text(x - 24, y - 24, MIX_LABEL"), "合成標籤喺左上角唔疊疊數");
console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
