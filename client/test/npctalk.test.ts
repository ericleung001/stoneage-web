// 點擊 NPC 講嘢嘅對象選擇：貼身時陪練／玩家圖框同 NPC 重疊唔可以遮住。
// 运行：node client/test/npctalk.test.ts
import { pickTalkActor } from "../src/field.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const npc = { kind: "npc", id: 1 };
const companion = { kind: "player", id: 2 };
const pet = { kind: "pet", id: 3 };
const item = { kind: "item", id: 4 };

// 陪練圖框喺 NPC 之後（更靠前）而且完全重疊：仍然揀 NPC
ok(pickTalkActor([[npc, 0, 0, 64, 80], [companion, 0, 0, 64, 80]], 32, 40) === npc, "陪練遮住都揀 NPC");
// 地上寵物同樣優先過玩家
ok(pickTalkActor([[pet, 0, 0, 64, 80], [companion, 0, 0, 64, 80]], 32, 40) === pet, "地上寵物優先過玩家");
// 兩個 NPC 重疊：揀最靠前嗰個
const npc2 = { kind: "npc", id: 5 };
ok(pickTalkActor([[npc, 0, 0, 64, 80], [npc2, 10, 10, 74, 90]], 32, 40) === npc2, "NPC 重疊揀最靠前");
// 冇 NPC／寵物中：回 null（交返行路處理）
ok(pickTalkActor([[companion, 0, 0, 64, 80], [item, 0, 0, 64, 80]], 32, 40) === null, "只有玩家/道具回 null");
// 點擊喺圖框外：回 null
ok(pickTalkActor([[npc, 0, 0, 64, 80]], 100, 40) === null, "圖框外回 null");

if (fail) { console.log(`${fail} 項失敗`); process.exit(1); }
console.log("全部通過");
