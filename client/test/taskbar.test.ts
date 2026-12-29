// 高清底欄 + 選角標籤：繁/簡標籤、佈局唔拉伸唔溢出。運行：node client/test/taskbar.test.ts
import { CHAR_BACK_W, CHAR_BUTTON_W, CHAR_PLATES, TASKBAR_BUTTONS, TASKBAR_Y, charLabel, taskBarHint, taskBarLabel, taskBarLayout } from "../src/taskbar.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

ok(TASKBAR_BUTTONS.length === 7, "底欄 7 個按鈕");
ok(TASKBAR_BUTTONS.map((b) => taskBarLabel(b, "zh-Hant")).join("/") === "地圖/狀況/寵物/道具/郵件/相簿/系統", "繁體標籤");
ok(TASKBAR_BUTTONS.map((b) => taskBarLabel(b, "zh-Hans")).join("/") === "地图/状况/宠物/道具/邮件/相册/系统", "简体標籤");
ok(taskBarHint(TASKBAR_BUTTONS[0], "zh-Hant").includes("Ctrl+M"), "提示含快捷鍵");
for (const w of [800, 1067, 1280]) {
  const { bar, buttons } = taskBarLayout(w);
  ok(bar.x === 0 && bar.w === w && bar.y === TASKBAR_Y, `${w} 底欄全闊貼底`);
  ok(buttons.every((b) => b.x >= 0 && b.x + b.w <= w && b.y >= bar.y && b.y + b.h <= 600), `${w} 按鈕唔溢出`);
  ok(buttons.every((b) => b.w === buttons[0].w && b.h >= 32), `${w} 按鈕等闊、觸控高度足夠`);
  const mid = (buttons[0].x + buttons[6].x + buttons[6].w) / 2;
  ok(Math.abs(mid - w / 2) <= 1, `${w} 按鈕組置中`);
}
ok(taskBarLayout(800).buttons[0].w === taskBarLayout(1280).buttons[0].w || taskBarLayout(1280).buttons[0].w === 104, "闊螢幕按鈕唔拉伸變形");
ok(charLabel("level", "zh-Hant") === "等級" && charLabel("level", "zh-Hans") === "等级", "選角 等級/等级");
ok(charLabel("atk", "zh-Hant") === "攻擊力" && charLabel("def", "zh-Hans") === "防御力", "選角 攻擊/防御");
ok(charLabel("wind", "zh-Hant") === "風屬性" && charLabel("logins", "zh-Hans") === "登入次数", "選角 風屬性/登入次数");
ok(charLabel("back", "zh-Hant") === "回上一頁" && charLabel("back", "zh-Hans") === "回上一页", "回上一頁/回上一页");
// 石牌覆蓋舊燒入標籤（Leung 截圖：DP/登入次數/屬性舊字右邊露出）
for (const [name, p] of Object.entries(CHAR_PLATES)) {
  const l = p.cx - p.w / 2, r = p.cx + p.w / 2;
  ok(l <= p.old[0] - 2 && r >= p.old[1] + 1, `${name} 石牌全覆蓋舊標籤（${l}..${r} ⊇ ${p.old[0]}..${p.old[1]}）`);
  ok(r < p.limit, `${name} 石牌右邊唔掂數值/屬性條（${r} < ${p.limit}）`);
}
ok(CHAR_PLATES.dp.w >= 56 && CHAR_PLATES.dp.cx - CHAR_PLATES.dp.w / 2 >= 126, "DP 石牌加闊右移、唔遮魅力數值");
ok(CHAR_BUTTON_W >= 112 && CHAR_BACK_W >= 126, "選角/創角按鈕加闊蓋舊圖");
console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
