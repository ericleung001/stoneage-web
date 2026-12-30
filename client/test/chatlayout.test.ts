// 聊天版面幾何測試：輸入行唔遮最新聊天行。運行：node client/test/chatlayout.test.ts
import { battleChatLayout, chatLayout, chatLineY, CHAT_LINE_H, CHAT_INPUT_TOP, CHAT_INPUT_BOTTOM, TASKBAR_TOP } from "../src/chatlayout.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

for (const viewW of [800, 1067, 1280]) {
  const open = chatLayout(viewW, true), closed = chatLayout(viewW, false);
  // 輸入開着：最新一行（第 n-1 行）底邊喺輸入行頂邊上方，至少留 4px
  for (const n of [1, 4, 8, 20]) {
    const lastBottom = chatLineY(open, n - 1, n) + CHAT_LINE_H;
    ok(lastBottom <= CHAT_INPUT_TOP - 4, `${viewW} 輸入開着 ${n} 行最新行唔俾遮（底 ${lastBottom} < 輸入頂 ${CHAT_INPUT_TOP}）`);
  }
  ok(closed.logBottom === 548 && open.logBottom < closed.logBottom, `${viewW} 輸入開着聊天記錄上移`);
  const [x1, y1, x2, y2] = open.inputBox;
  ok(x1 >= 0 && x2 <= viewW && y1 === CHAT_INPUT_TOP && y2 === CHAT_INPUT_BOTTOM && y2 < TASKBAR_TOP,
    `${viewW} 輸入背景框喺畫面內、底欄上面`);
  const [ix, iy, iw, ih] = open.input;
  ok(ix > open.channel[0] + 40 && ix + iw <= x2 && iy >= y1 && iy + ih <= y2,
    `${viewW} 輸入框喺頻道標籤右邊、背景框入面`);
}
// 戰鬥中聊天：左下窄框，右邊留俾指令面板（800 座標面板 x>=675，闊螢幕面板右移所以更寬裕）
for (const viewW of [800, 1067, 1280]) {
  for (const openInput of [true, false]) {
    const b = battleChatLayout(viewW, openInput);
    ok(b.inputBox[2] <= 675 && b.logBox[2] <= 675, `${viewW} 戰鬥聊天框唔入指令面板區（右邊 ${b.inputBox[2]}）`);
    ok(b.inputBox[0] >= 0 && b.input[0] + b.input[2] <= b.inputBox[2], `${viewW} 戰鬥輸入框喺框入面`);
    ok(b.logBox[3] <= (openInput ? CHAT_INPUT_TOP : 550), `${viewW} 戰鬥記錄唔遮輸入行`);
    ok(b.maxLines === 5 && b.logBox[3] - b.logBox[1] >= b.maxLines * CHAT_LINE_H, `${viewW} 戰鬥記錄容納 5 行`);
  }
}
if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
console.log("全部通过");
