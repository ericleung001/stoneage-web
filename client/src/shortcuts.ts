// 左上快捷按鈕直排版面：新手指南／傳送列表／組隊招募／寵物排行／自動遇敵／自動戰鬥。
// 四個掣共用同一組常數，避免各自寫死座標疊埋（傳送列表曾經同組隊招募同 y 重疊）。
// 左貼邊、闊螢幕唔跟住拉闊；頂部避開原版左上選單（高約 63），底部遠離聊天同觸控掣。

export interface ShortcutRect { x: number; y: number; w: number; h: number; }

export const SHORTCUT_X = 16;
export const SHORTCUT_W = 116;
export const SHORTCUT_H = 28;
export const SHORTCUT_GAP = 6;
export const SHORTCUT_TOP = 68; // 原版左上選單底約 y=63，留 5px 間距

export interface ShortcutLayout {
  guide: ShortcutRect;
  teleport: ShortcutRect;
  partyFinder: ShortcutRect;
  petRank: ShortcutRect;
  autoEncounter: ShortcutRect;
  autoBattle: ShortcutRect;
}

/** viewW 只用嚟保證唔出畫面（800/1067/1280 都左貼邊同一位置） */
export function shortcutLayout(viewW: number): ShortcutLayout {
  const x = Math.max(8, Math.min(SHORTCUT_X, viewW - SHORTCUT_W - 8));
  const at = (i: number): ShortcutRect => ({
    x, y: SHORTCUT_TOP + i * (SHORTCUT_H + SHORTCUT_GAP), w: SHORTCUT_W, h: SHORTCUT_H,
  });
  return { guide: at(0), teleport: at(1), partyFinder: at(2), petRank: at(3), autoEncounter: at(4), autoBattle: at(5) };
}

export function rectsOverlap(a: ShortcutRect, b: ShortcutRect): boolean {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h;
}
