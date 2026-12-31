// 賣出數量選擇測試：運行 node client/test/shop.test.ts
import { clampSellCount, sellDefaultCount } from "../src/shop.ts";
import { display, setLang } from "../src/i18n.ts";
let fail = 0;
const ok = (c: boolean, w: string) => { console.log(`${c ? "✓" : "✗"} ${w}`); if (!c) fail++; };
ok(sellDefaultCount(99, 10, 0, 100000) === 99, "99塊肉預設全賣");
ok(sellDefaultCount(1, 10, 0, 100000) === 1, "唔疊道具照舊賣1");
ok(sellDefaultCount(99, 100, 99950, 100000) === 1, "金錢上限截數量（唔到上限）");
ok(sellDefaultCount(99, 0, 0, 100000) === 99, "零價全賣");
ok(clampSellCount(89, 99, 10, 0, 100000) === 89, "-10 後 89");
ok(clampSellCount(109, 99, 10, 0, 100000) === 99, "+10 唔過成疊");
ok(clampSellCount(-5, 99, 10, 0, 100000) === 1, "最少賣1");
setLang("zh-Hant"); ok(display("全卖") === "全賣", "繁體全賣");
setLang("zh-Hans"); ok(display("全卖") === "全卖", "簡體全卖");
console.log(fail ? `${fail} 项失败` : "全部通过");
if (fail) process.exit(1);
