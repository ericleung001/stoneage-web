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

/** 第 i 行（共 n 行）嘅文字 y（頂邊） */
export function chatLineY(layout: ChatLayout, i: number, n: number): number {
  return layout.logBottom - (n - i) * CHAT_LINE_H;
}
