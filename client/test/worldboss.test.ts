// 世界 Boss 橫額狀態單元測試。運行：node client/test/worldboss.test.ts
import { bossBanner, bossDetail, bossHpPct, bossTitle } from "../src/worldboss.ts";
import type { S2CWorldBoss } from "../src/proto.gen.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const msg = (state: string, hp: number): S2CWorldBoss => ({
  t: "WorldBoss", state, name: "世界Boss・青龍", floor: 1006, floorName: "薩姆吉爾村",
  x: 18, y: 22, hp, maxHp: 30000, endsAt: 2000000000, participants: 3,
});

let b = bossBanner(null, msg("spawn", 30000));
ok(b !== null && b.hp === 30000 && bossHpPct(b) === 100, "spawn 顯示滿血橫額");
ok(b !== null && bossTitle(b).includes("薩姆吉爾村") && bossTitle(b).includes("18,22"), "標題有地圖同座標");
b = bossBanner(b, msg("update", 15000));
ok(b !== null && bossHpPct(b) === 50, "update 更新血量百分比");
ok(b !== null && bossDetail(b, (2000000000 - 90) * 1000).includes("剩 1:30"), "倒數格式 m:ss");
ok(b !== null && bossDetail(b, (2000000000 - 90) * 1000).includes("參與 3 人"), "顯示參與人數");
ok(bossBanner(b, msg("kill", 0)) === null, "kill 收起橫額");
ok(bossBanner(b, msg("despawn", 100)) === null, "despawn 收起橫額");
ok(bossBanner(b, msg("???", 100)) === b, "唔識嘅狀態唔郁現有橫額");

console.log(fail ? `${fail} 項失敗` : "全部通過");
process.exit(fail ? 1 : 0);
