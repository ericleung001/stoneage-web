// 真闊螢幕視口：邏輯高度固定 600，邏輯闊度跟螢幕比例自適應，封頂唔拉伸變形。
//   4:3 或更窄（直身手機）→ 800×600，舞台 letterbox 置中（同以前一樣）
//   16:9 → 約 1067×600，填滿螢幕，野外睇多左右兩邊地圖
//   超闊（21:9 以上）→ 封頂 1280×600，兩邊留少量襯底
// 封頂同時係公平上限：闊螢幕玩家視野優勢有上限，server 視野半徑 16 格基本覆蓋
// 1280 闊嘅可見範圍（等角投影下可見格 |dx|,|dy| ≤ 約 16.3，角落差唔夠 1 格），
// 唔使改 server / 協議，client 亦冇得要求無限視野。
// 原版 800 座標嘅 UI 經 ui.ts 嘅 originX 偏移置中；貼邊元素（聊天、小地圖、
// 頂欄）用 originX=0 加 rightX() 錨去真邊緣。

export const VIEW_H = 600;
export const MIN_VIEW_W = 800;
export const MAX_VIEW_W = 1280;

/** 目前邏輯闊度（main.ts 每幀按窗口大小更新；resize 即時生效，唔使 reload） */
export let VIEW_W = MIN_VIEW_W;
export function setViewWidth(w: number) {
  // 唔取整：16:9 係 1066.67，取整會留 0.3px 黑邊；渲染紋理嗰邊先取整
  VIEW_W = Math.max(MIN_VIEW_W, Math.min(MAX_VIEW_W, w));
}
/** 800 座標 UI 置中偏移：(VIEW_W − 800) / 2 */
export function viewOx(): number { return (VIEW_W - MIN_VIEW_W) / 2; }
/** 貼右邊錨點：離右邊 offset 像素嘅 x（800 時代嘅 792 = rightX(8)） */
export function rightX(offset: number): number { return VIEW_W - offset; }

/** 窗口 CSS 大小 → 邏輯闊度：比例闊過 4:3 先擴闊，封頂 MAX_VIEW_W */
export function logicalWidthFor(viewW: number, viewH: number): number {
  if (!(viewW > 0) || !(viewH > 0)) return MIN_VIEW_W;
  return Math.max(MIN_VIEW_W, Math.min(MAX_VIEW_W, VIEW_H * viewW / viewH));
}

/**
 * 窗口入面舞台嘅 CSS 大小 + 邏輯闊度：舞台比例 = 邏輯闊:600，永遠唔拉伸。
 * 16:9 窗口舞台填滿；超闊封頂後左右留邊；直身上下留邊。
 */
export function stageSizeFor(viewW: number, viewH: number): { cssW: number; cssH: number; logicalW: number } {
  const logicalW = logicalWidthFor(viewW, viewH);
  const cssW = Math.min(viewW, viewH * logicalW / VIEW_H);
  return { cssW, cssH: cssW * VIEW_H / logicalW, logicalW };
}

/** 背景圖 cover 填滿視口（唔變形、裁走溢出）：回傳繪製矩形 [x, y, w, h]，置中 */
export function coverRect(imgW: number, imgH: number, viewW = VIEW_W, viewH = VIEW_H): [number, number, number, number] {
  const s = Math.max(viewW / imgW, viewH / imgH);
  const w = imgW * s, h = imgH * s;
  return [(viewW - w) / 2, (viewH - h) / 2, w, h];
}
