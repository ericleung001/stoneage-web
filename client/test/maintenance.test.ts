// 維護長橫額狀態測試。運行：node client/test/maintenance.test.ts
import { maintenanceBanner, maintenanceLines } from "../src/maintenance.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

ok(maintenanceBanner({ t: "MaintenanceState", enabled: true, text: "今晚維護" })?.text === "今晚維護", "開維護顯示公告文字");
ok(maintenanceBanner({ t: "MaintenanceState", enabled: false, text: "今晚維護" }) === null, "重新開放橫額消失");
ok((maintenanceBanner({ t: "MaintenanceState", enabled: true, text: "  " })?.text.length ?? 0) > 0, "空文字用預設");

ok(maintenanceLines("短").join("/") === "短", "短文字一行");
const long = maintenanceLines("維".repeat(200));
ok(long.length === 3 && long[2].endsWith("…"), "長文字截三行加省略號");
ok(maintenanceLines("").length === 0, "空文字冇行");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
