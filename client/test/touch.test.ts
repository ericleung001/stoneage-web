// 觸控搖桿方向 / 死區 / 開關預設的單元測試。運行：node client/test/touch.test.ts
import { joystickDir, resolveTouchEnabled } from "../src/touch.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 8 方向與 keyDir 一致：下 0、左下 1、左 2、左上 3、上 4、右上 5、右 6、右下 7（螢幕座標右/下為正）
ok(joystickDir(0, 50) === 0, "推下 = 0");
ok(joystickDir(-50, 50) === 1, "推左下 = 1");
ok(joystickDir(-50, 0) === 2, "推左 = 2");
ok(joystickDir(-50, -50) === 3, "推左上 = 3");
ok(joystickDir(0, -50) === 4, "推上 = 4");
ok(joystickDir(50, -50) === 5, "推右上 = 5");
ok(joystickDir(50, 0) === 6, "推右 = 6");
ok(joystickDir(50, 50) === 7, "推右下 = 7");

// 死區：小幅抖動不移動，過死區才走
ok(joystickDir(0, 0) === -1, "中心不移動");
ok(joystickDir(5, -5) === -1, "死區內不移動");
ok(joystickDir(0, -15) === 4, "剛過死區向上");
ok(joystickDir(3, 3, 20) === -1, "自訂死區生效");

// 扇區邊界：接近對角但偏右上仍是右上，偏上則是上
ok(joystickDir(50, -30) === 5, "右上扇區");
ok(joystickDir(20, -50) === 4, "上扇區");

// 開關：玩家手動設定優先，未設定時觸控裝置預設開、桌面預設關
ok(resolveTouchEnabled(null, true) === true, "未設定 + 觸控裝置 = 開");
ok(resolveTouchEnabled(null, false) === false, "未設定 + 桌面 = 關");
ok(resolveTouchEnabled(undefined, true) === true, "舊設定檔沒有此項 + 觸控裝置 = 開");
ok(resolveTouchEnabled(false, true) === false, "手動關閉覆蓋觸控預設");
ok(resolveTouchEnabled(true, false) === true, "手動開啟覆蓋桌面預設");

if (fail) { console.error(`${fail} 個測試失敗`); process.exit(1); }
console.log("全部通過");
