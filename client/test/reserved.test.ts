// 保留名預檢測試（與 server/internal/reserved 同案例）。運行：node client/test/reserved.test.ts
import { isReservedName } from "../src/reserved.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

for (const n of ["admin", "Admin", "admin01", "xadmin", "ａｄｍｉｎ", "a_d_m_i_n", "administrator",
  "gamemaster", "game_master", "管理員", "管理员", "系統管理員", "gm", "GM", "ｇｍ", "g_m",
  "gm01", "01gm", "gm_01", "gm石器", "石器gm"]) {
  ok(isReservedName(n), `${n} 被封鎖`);
}
for (const n of ["alice", "Bob01", "勇者", "agm", "gmx", "magicgm", "kingdom", "管理", ""]) {
  ok(!isReservedName(n), `${n || "(空)"} 可以`);
}
console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
