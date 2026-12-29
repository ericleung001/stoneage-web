// 線路清單邏輯測試：server 隱藏關閉嘅線，client 判斷重連線仲入唔入得。
// 運行：node client/test/lines.test.ts
import { availableLineIds, lineAvailable } from "../src/lines.ts";
import type { ServerGroup } from "../src/proto.gen.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const onlyLine1: ServerGroup[] = [{ name: "石器时代", lines: [{ id: 1, name: "一线", online: 3 }] }];
ok(JSON.stringify(availableLineIds(onlyLine1)) === "[1]", "只開一線時清單只有 1");
ok(lineAvailable(onlyLine1, 1), "一線可重連");
ok(!lineAvailable(onlyLine1, 2), "二線關閉唔可重連");
ok(!lineAvailable(onlyLine1, 3), "三線關閉唔可重連");
ok(!lineAvailable([], 1), "冇清單唔可重連");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
