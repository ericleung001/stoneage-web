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

/** 每畫面視口模式：wide = 闊螢幕擴闊（登入/遊戲）；4:3 = 固定 800×600（選角/創角，Leung 要求唔改） */
export type ViewportMode = "wide" | "4:3";

/** 窗口 CSS 大小 → 邏輯闊度：比例闊過 4:3 先擴闊，封頂 MAX_VIEW_W；4:3 模式永遠 800 */
export function logicalWidthFor(viewW: number, viewH: number, mode: ViewportMode = "wide"): number {
  if (mode === "4:3") return MIN_VIEW_W;
  if (!(viewW > 0) || !(viewH > 0)) return MIN_VIEW_W;
  return Math.max(MIN_VIEW_W, Math.min(MAX_VIEW_W, VIEW_H * viewW / viewH));
}

/**
 * 窗口入面舞台嘅 CSS 大小 + 邏輯闊度：舞台比例 = 邏輯闊:600，永遠唔拉伸。
 * 16:9 窗口舞台填滿；超闊封頂後左右留邊；直身上下留邊。
 */
export function stageSizeFor(viewW: number, viewH: number, mode: ViewportMode = "wide"): { cssW: number; cssH: number; logicalW: number } {
  const logicalW = logicalWidthFor(viewW, viewH, mode);
  const cssW = Math.min(viewW, viewH * logicalW / VIEW_H);
  return { cssW, cssH: cssW * VIEW_H / logicalW, logicalW };
}

/** 背景圖 cover 填滿視口（唔變形、裁走溢出）：回傳繪製矩形 [x, y, w, h]，置中 */
export function coverRect(imgW: number, imgH: number, viewW = VIEW_W, viewH = VIEW_H): [number, number, number, number] {
  const s = Math.max(viewW / imgW, viewH / imgH);
  const w = imgW * s, h = imgH * s;
  return [(viewW - w) / 2, (viewH - h) / 2, w, h];
}

export interface SafeInsets { top: number; right: number; bottom: number; left: number; }

/**
 * 安全區內舞台矩形：喺 visualViewport 扣走 safe-area insets（iPhone home
 * indicator / 瀏海 / Safari 工具列）之後嘅可用範圍入面置中，底行永遠喺
 * 安全區上面㩒得到。offsetX/offsetY 係 visualViewport 喺 layout viewport
 * 嘅偏移（軟鍵盤彈出、工具列伸縮時 iOS 會移位）。
 */
export function stageRectFor(viewW: number, viewH: number, insets: SafeInsets = { top: 0, right: 0, bottom: 0, left: 0 }, offsetX = 0, offsetY = 0, mode: ViewportMode = "wide") {
  const availW = Math.max(0, viewW - insets.left - insets.right);
  const availH = Math.max(0, viewH - insets.top - insets.bottom);
  const { cssW, cssH, logicalW } = stageSizeFor(availW, availH, mode);
  return {
    cssW, cssH, logicalW,
    left: offsetX + insets.left + (availW - cssW) / 2,
    top: offsetY + insets.top + (availH - cssH) / 2,
  };
}

/** CSS env(safe-area-inset-*) 讀數解析（"34px" → 34，讀唔到 → 0） */
export function parseInset(v: string | null | undefined): number {
  const n = parseFloat(v ?? "");
  return Number.isFinite(n) && n > 0 ? n : 0;
}

/** 登入頁右上角工具列：Discord 按鈕喺語言選擇左邊，同一條 pill bar，窄屏 800 都唔出界唔疊標題 */
export const DISCORD_INVITE_URL = "https://discord.gg/qdXbbfzu9D";
export function loginTopBarRect(viewW: number, langW: number) {
  const discordW = 148, gap = 14, y = 7, h = 26;
  const langX = viewW - langW - 18;
  const discordX = langX - gap - discordW;
  return { barX: discordX - 10, barY: y - 5, barW: viewW - 8 - (discordX - 10), barH: h + 10, discordX, discordY: y, discordW, discordH: h, langX, langY: 12 };
}

/** 登入海報式佈局：闊（≥1000）左右兩欄；窄置中單欄，公告面板改覆蓋式（唔擋表單） */
export function loginLayout(viewW: number) {
  if (viewW >= 1000) {
    const leftW = Math.round(viewW * 0.42) - 72;
    const panelX = Math.round(viewW * 0.47);
    return { wide: true, leftX: 48, leftW, panelX, panelW: viewW - panelX - 40, panelY: 84, panelH: 452 };
  }
  const leftW = Math.min(440, viewW - 48);
  return { wide: false, leftX: (viewW - leftW) / 2, leftW, panelX: 24, panelW: viewW - 48, panelY: 420, panelH: 156 };
}

/** 註冊/找回密碼對話框矩形（384×240）：闊屏放左欄同右邊公告並排，唔重疊；窄屏置中 */
export function loginDialogRect(viewW: number) {
  const w = 384, h = 240, L = loginLayout(viewW);
  const x = L.wide ? Math.max(24, (L.panelX - w) / 2) : (viewW - w) / 2;
  return { x, y: 150, w, h };
}

/**
 * 原版 640×480 背景圖喺 800×600 舞台嘅原生置中矩形（唔放大）：
 * 選角/創角啲文字座標係 640 座標 + OFFSET_640(80,60)，背景圖入面燒咗嘅
 * 標籤/欄位必須跟同一映射（640 座標 (x,y) → 舞台 (x+80, y+60)）先對得齊。
 * 若用 cover 放大 1.25 倍填滿，燒入標籤會向左上漂移、疊住數字欄（手機截圖走位）。
 */
export function centeredNativeRect(imgW: number, imgH: number, viewW = MIN_VIEW_W, viewH = VIEW_H): [number, number, number, number] {
  return [(viewW - imgW) / 2, (viewH - imgH) / 2, imgW, imgH];
}
