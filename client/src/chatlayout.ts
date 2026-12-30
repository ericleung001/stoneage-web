// 聊天欄版面：輸入行開着時，聊天記錄整體上移預留輸入行高度，
// 最新一行唔會俾輸入框遮住（2026-12-30 玩家截圖回報）。
// 邏輯座標高 600；高清底欄 556..600，輸入行喺底欄上面。

export const CHAT_LINE_H = 17;
export const CHAT_INPUT_TOP = 526;
export const CHAT_INPUT_BOTTOM = 550;
export const TASKBAR_TOP = 556;

export interface ChatLayout {
  /** 聊天記錄底邊 y（最後一行底）；輸入開着時上移到輸入行上方留 4px 空隙 */
  logBottom: number;
  /** 輸入行背景框 [x1,y1,x2,y2]（貼左邊真座標，闊螢幕唔拉闊） */
  inputBox: [number, number, number, number];
  /** 頻道標籤位置 */
  channel: [number, number];
  /** HTML 輸入框位置 [x,y,w,h]，喺頻道標籤右邊、背景框入面 */
  input: [number, number, number, number];
}

export function chatLayout(viewW: number, inputOpen: boolean): ChatLayout {
  const boxW = Math.min(680, viewW - 8);
  return {
    logBottom: inputOpen ? CHAT_INPUT_TOP - 4 : 548,
    inputBox: [4, CHAT_INPUT_TOP, 4 + boxW, CHAT_INPUT_BOTTOM],
    channel: [8, CHAT_INPUT_TOP + 4],
    input: [70, CHAT_INPUT_TOP + 4, boxW - 80, 16],
  };
}

export interface BattleChatLayout extends ChatLayout {
  /** 聊天記錄背景框上限 [x1,y1,x2,y2]（實際高度跟行數，見 battleLogBox） */
  logBox: [number, number, number, number];
  /** 未開輸入時提示行背景框（只包住頻道標籤+Enter 提示，唔係成幅 div） */
  hintBox: [number, number, number, number];
  /** 戰鬥中最多顯示幾行 */
  maxLines: number;
}

/** 戰鬥中聊天版面（2026-12-30 玩家截圖回報修復）：
 *  - 記錄永遠喺輸入/提示行上面（唔再同「[附近] Enter 說話」重疊）；
 *  - 背景框跟實際行數收窄收矮、半透明，唔好成幅 div 頂住畫面；
 *  - 右邊留返俾戰鬥指令面板（800 座標 x>=675）。 */
export function battleChatLayout(viewW: number, _inputOpen: boolean): BattleChatLayout {
  const boxW = Math.min(440, viewW - 140); // 右邊至少留 140 俾指令面板
  const logBottom = CHAT_INPUT_TOP - 4; // 開唔開輸入都預留底行，記錄唔跌落嚟重疊
  const maxLines = 5;
  return {
    logBottom,
    inputBox: [4, CHAT_INPUT_TOP, 4 + boxW, CHAT_INPUT_BOTTOM],
    channel: [8, CHAT_INPUT_TOP + 4],
    input: [70, CHAT_INPUT_TOP + 4, boxW - 80, 16],
    logBox: [4, logBottom - maxLines * CHAT_LINE_H - 4, 4 + boxW, logBottom + 2],
    hintBox: [4, CHAT_INPUT_TOP, 196, CHAT_INPUT_BOTTOM],
    maxLines,
  };
}

/** 記錄背景框跟實際行數：冇行唔畫框，幾多行幾高，唔預留空白 div。 */
export function battleLogBox(layout: BattleChatLayout, lines: number): [number, number, number, number] | null {
  if (lines <= 0) return null;
  const n = Math.min(lines, layout.maxLines);
  return [layout.logBox[0], layout.logBottom - n * CHAT_LINE_H - 4, layout.logBox[2], layout.logBottom + 2];
}

/** 第 i 行（共 n 行）嘅文字 y（頂邊） */
export function chatLineY(layout: ChatLayout, i: number, n: number): number {
  return layout.logBottom - (n - i) * CHAT_LINE_H;
}
