// 語言/i18n + 畫面座標單元測試。運行：node client/test/i18n.test.ts
import { display, getLang, setLang, toTraditional } from "../src/i18n.ts";
import { logicalPoint, stageSize } from "../src/ui.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 預設繁體
ok(getLang() === "zh-Hant", "預設繁體中文");
// 詞彙覆寫（港台講法，唔係逐字）
ok(toTraditional("账号") === "帳號", "账号→帳號");
ok(toTraditional("服务器连接中断") === "伺服器連線中斷", "服务器连接中断→伺服器連線中斷");
ok(toTraditional("登录游戏") === "登入遊戲", "登录游戏→登入遊戲");
ok(toTraditional("头发") === "頭髮" && toTraditional("发现") === "發現", "髮/發 語境");
ok(toTraditional("注册新账号") === "註冊新帳號", "注册新账号→註冊新帳號");
ok(toTraditional("宠物战斗经验") === "寵物戰鬥經驗", "逐字轉換");
ok(toTraditional("离线挂机10分钟起") === "離線掛機10分鐘起", "離線掛機最少10分鐘提示繁體");
ok(toTraditional("ABC 123") === "ABC 123", "冇中文原樣");
ok(toTraditional("繁體中文") === "繁體中文", "已係繁體原樣");
// display 跟語言
setLang("zh-Hans");
ok(display("账号") === "账号", "簡體模式唔轉");
setLang("zh-Hant");
ok(display("账号") === "帳號", "繁體模式轉換");
// 真闊螢幕舞台：16:9 填滿、超闊封頂留邊、直身上下留邊、唔變形（詳見 viewport.test.ts）
const [w1, h1] = stageSize(1920, 1080);
ok(w1 === 1920 && h1 === 1080, "1920×1080 → 填滿 1920×1080");
const [w2, h2] = stageSize(3440, 1440);
ok(w2 === 3072 && h2 === 1440, "超闊 3440×1440 → 封頂 3072×1440");
const [w3, h3] = stageSize(390, 844);
ok(w3 === 390 && Math.abs(h3 - 292.5) < 0.01, "直身手機 390×844 → 390×292.5");
const [w4, h4] = stageSize(1366, 768);
ok(w4 === 1366 && h4 === 768, "1366×768 → 填滿");
// 滑鼠座標映射（邏輯闊預設 800 時；擴闊後見 viewport.test.ts）
const [lx, ly] = logicalPoint(240 + 720, 540, { left: 240, top: 0, width: 1440, height: 1080 });
ok(lx === 400 && ly === 300, "舞台中心 → 邏輯 (400,300)");
const [cx, cy] = logicalPoint(240, 0, { left: 240, top: 0, width: 1440, height: 1080 });
ok(cx === 0 && cy === 0, "舞台左上角 → (0,0)");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
