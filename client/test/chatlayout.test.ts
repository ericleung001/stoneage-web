// 聊天版面幾何測試：輸入行唔遮最新聊天行。運行：node client/test/chatlayout.test.ts
import { battleChatLayout, battleLogBox, chatLayout, chatLineY, CHAT_LINE_H, CHAT_INPUT_TOP, CHAT_INPUT_BOTTOM, TASKBAR_TOP } from "../src/chatlayout.ts";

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
// 戰鬥中聊天：左下窄框，右邊留俾指令面板；記錄永遠喺提示/輸入行上面唔重疊（2026-12-30 截圖回報）
for (const viewW of [800, 1067, 1280]) {
  for (const openInput of [true, false]) {
    const b = battleChatLayout(viewW, openInput);
    ok(b.inputBox[2] <= 675 && b.logBox[2] <= 675, `${viewW} 戰鬥聊天框唔入指令面板區（右邊 ${b.inputBox[2]}）`);
    ok(b.logBox[2] - b.logBox[0] <= 440, `${viewW} 戰鬥聊天框收窄唔頂住畫面（闊 ${b.logBox[2] - b.logBox[0]}）`);
    ok(b.inputBox[0] >= 0 && b.input[0] + b.input[2] <= b.inputBox[2], `${viewW} 戰鬥輸入框喺框入面`);
    // 最新一行底邊喺提示/輸入行頂邊上面，開唔開輸入都一樣（截圖重疊位）
    const lastBottom = chatLineY(b, 4, 5) + CHAT_LINE_H;
    ok(lastBottom <= CHAT_INPUT_TOP - 4 && b.hintBox[1] === CHAT_INPUT_TOP, `${viewW} open=${openInput} 記錄唔同提示行重疊（底 ${lastBottom} < ${CHAT_INPUT_TOP}）`);
    ok(b.hintBox[2] <= 200 && b.hintBox[3] === CHAT_INPUT_BOTTOM, `${viewW} 提示框只包標籤唔係成幅 div`);
    ok(b.maxLines === 5, `${viewW} 戰鬥記錄最多 5 行`);
  }
  // 背景框跟行數：0 行冇框，1 行矮過 5 行，唔預留空白
  const b = battleChatLayout(viewW, false);
  ok(battleLogBox(b, 0) === null, `${viewW} 冇聊天唔畫背景框`);
  const one = battleLogBox(b, 1), five = battleLogBox(b, 5);
  ok(!!one && !!five && one[3] - one[1] < five[3] - five[1] && one[3] === five[3], `${viewW} 背景框高度跟行數`);
}
if (fail) { console.log(`${fail} 项失败`); process.exit(1); }
console.log("全部通过");
