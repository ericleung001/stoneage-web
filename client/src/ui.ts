// 立即模式界面，对应原客户端的 StockDispBuffer / StockFontBuffer / MakeHitBox / HitDispNo：
// 每帧重新登记要画的图和文字；鼠标命中按"上一帧最上层的那个"判定（原版也是用上一帧的 HitDispNo）。
// 坐标为逻辑像素：高固定 600、闊自適應 800..1280（viewport.ts 真闊螢幕）。
// 原版 800 座標嘅 UI 經 originX 偏移置中；貼邊元素將 originX 設 0 再用 rightX() 錨邊。

import type { Assets } from "./assets.ts";
import { display } from "./i18n.ts";
import type { Quad } from "./renderer.ts";
import { VIEW_H, VIEW_W, centeredNativeRect, coverRect, stageSizeFor, viewOx } from "./viewport.ts";
export { VIEW_H, VIEW_W, logicalWidthFor, stageSizeFor, viewOx } from "./viewport.ts";

export const OFFSET_640: [number, number] = [80, 60];

// 原版文字调色（loadrealbin.h FontPal）
export const FONT = {
  WHITE: "#ffffff", AQUA: "#00ffff", PURPLE: "#ff00ff", BLUE: "#4848fa", YELLOW: "#ffea39",
  GREEN: "#a0f43a", RED: "#b53817", GRAY: "#a0a0a4", BLUE2: "#a6caf0", GREEN2: "#c0dcc0",
};
// 原版系统色（directdraw.h SYSTEM_PAL_*，属性条等用）
export const SYS = { GREEN: "#00ff00", GREEN2: "#008000", AQUA: "#00ffff", AQUA2: "#008080", RED: "#ff0000", RED2: "#800000", YELLOW: "#ffff00", YELLOW2: "#808000", BLACK: "#000000" };

export const FONT_SIZE = 14; // FONT_SIZE1

// 原版悬停框的颜色（mouse.cpp BoxColorTbl，每帧换一格、60 帧一轮）：
// 调色板 250（亮绿）45 帧，再 15 / 2 / 15（directdraw.cpp 系统色 #28e128 / #008000）各 5 帧，看起来是一闪一闪的绿框
const BOX_COLOR_TBL: [string, number][] = [["#00ff00", 45], ["#28e128", 5], ["#008000", 5], ["#28e128", 5]];
export function boxColor(now = performance.now()): string {
  let f = Math.floor(now / (1000 / 60)) % 60;
  for (const [c, n] of BOX_COLOR_TBL) { if (f < n) return c; f -= n; }
  return BOX_COLOR_TBL[0][0];
}

export interface Text { x: number; y: number; text: string; color: string; size?: number; align?: CanvasTextAlign; bold?: boolean; }
/** 向量圓角矩形（高清按鈕/底欄用）：喺 2D overlay 按實際像素畫，唔係貼圖放大，放大唔糊。
 *  fill 可以係單色或 [上,下] 垂直漸變；grain=true 加木紋橫線。座標同 box 一樣經 originX。 */
export interface Shape { x: number; y: number; w: number; h: number; r: number; fill?: string | [string, string]; stroke?: string; lineWidth?: number; grain?: boolean; }
interface Hit { id: string; x1: number; y1: number; x2: number; y2: number; }
export interface Box { x1: number; y1: number; x2: number; y2: number; color: string; fill: boolean; }
/** 直接画在 2D 覆盖层上的小画布（自动地图这种逐像素画的东西），在方框与文字之前 */
export interface Pic { canvas: HTMLCanvasElement; x: number; y: number; }

export class Mouse {
  x = -1; y = -1; down = false; clicked = false; rightClicked = false; shift = false;
  downAt = 0; // 左键按下的时刻（原版 mouseLeftPushTime 用）
  attach(canvas: HTMLCanvasElement) {
    // Pointer Events 統一滑鼠 / 觸控 / 筆：手機點按就是左鍵點擊（選單、NPC、點擊移動照常），
    // 桌面滑鼠行為不變；多點觸控只認第一個落在畫布上的指標，搖桿那隻手指由 touch.ts 自己處理
    let activePointer = -1;
    const pos = (e: PointerEvent) => {
      const r = canvas.getBoundingClientRect(); // 画布的像素数跟着显示大小变（fitView），滑鼠要换算成邏輯座标（闊自適應）
      [this.x, this.y] = logicalPoint(e.clientX, e.clientY, r);
    };
    canvas.addEventListener("pointermove", (e) => {
      if (e.pointerType !== "mouse" && e.pointerId !== activePointer) return;
      pos(e);
    });
    canvas.addEventListener("pointerdown", (e) => {
      if (e.pointerType !== "mouse") {
        if (activePointer !== -1) return;
        activePointer = e.pointerId;
      }
      pos(e);
      if (e.button === 0) { this.down = true; this.clicked = true; this.downAt = performance.now(); }
      if (e.button === 2) { this.rightClicked = true; this.shift = e.shiftKey; }
    });
    const up = (e: PointerEvent) => {
      if (e.pointerId === activePointer) activePointer = -1;
      if (e.button === 0 || e.pointerType !== "mouse") this.down = false;
    };
    addEventListener("pointerup", up);
    addEventListener("pointercancel", up);
    canvas.addEventListener("pointerleave", (e) => { if (e.pointerType === "mouse") this.x = this.y = -1; });
    canvas.addEventListener("contextmenu", (e) => e.preventDefault());
  }
}

export class Ui {
  quads: Quad[] = [];
  texts: Text[] = [];
  boxes: Box[] = [];
  shapes: Shape[] = [];
  pics: Pic[] = [];
  private hits: Hit[] = [];
  private hot = "";     // 上一帧鼠标下最上层的元素
  private clickHot = ""; // 本帧要触发点击的元素
  bottomLine = "";      // 原版 ShowBottomLineString：画面左下角的说明文字
  // 这一帧点到了看得见的按钮（图、可点的字、会亮框的热区；窗口底图那种不亮框的不算）：主程序在帧末放点击声（SE 217）
  clickSound = false;
  private interactive = new Set<string>();
  bottomLineY = 580;    // 游戏画面里任务栏常驻在最下方，说明文字要往上挪
  originX = 0;          // 800 座標 UI 置中偏移（每幀 begin 重設做 viewOx()）；貼邊區段設 0
  /** 暫時切換 originX 畫一段貼邊 UI，畫完還原 */
  withOrigin<T>(ox: number, fn: () => T): T { const prev = this.originX; this.originX = ox; try { return fn(); } finally { this.originX = prev; } }
  debug = new URLSearchParams(location.search).has("hits"); // ?hits：画出所有热区，调布局用
  readonly assets: Assets;
  readonly mouse: Mouse;

  constructor(assets: Assets, mouse: Mouse) {
    this.assets = assets;
    this.mouse = mouse;
  }

  begin() {
    // 点击按按下那一刻的鼠标位置、对照上一帧的热区判定（鼠标移过去立刻按下，也不能漏掉）
    if (this.mouse.clicked) this.hot = this.hitAt(this.mouse.x, this.mouse.y);
    this.clickHot = this.mouse.clicked ? this.hot : "";
    this.quads = []; this.texts = []; this.boxes = []; this.shapes = []; this.hits = []; this.pics = [];
    this.bottomLine = "";
    this.originX = viewOx();
    this.clickSound = false;
    this.interactive.clear();
  }

  private hitAt(x: number, y: number): string {
    for (let i = this.hits.length - 1; i >= 0; i--) {
      const h = this.hits[i];
      if (x >= h.x1 && x < h.x2 && y >= h.y1 && y < h.y2) return h.id;
    }
    return "";
  }

  /** 帧末：算出鼠标下最上层的元素，供下一帧判定悬停与点击 */
  end() {
    this.hot = this.hitAt(this.mouse.x, this.mouse.y);
    if (this.bottomLine) this.withOrigin(0, () => this.text(8, this.bottomLineY, this.bottomLine, FONT.WHITE)); // text() 會按語言轉繁
    this.bottomLineY = 580;
    if (this.debug) this.withOrigin(0, () => { for (const h of this.hits) if (h.id !== "modal-block") this.box(h.x1, h.y1, h.x2, h.y2, "#ff00ff", false); });
    this.mouse.clicked = false;
    this.mouse.rightClicked = false;
  }

  hovered(id: string) { return this.hot === id; }
  /** 鼠标是否停在某个界面元素上（此时地图上的点击不生效） */
  overUi() { return this.hot !== ""; }
  clicked(id: string) {
    const c = this.clickHot === id;
    if (c && this.interactive.has(id)) this.clickSound = true;
    return c;
  }

  /**
   * 画一张图：num 默认是地图图号（原版 StockDispBuffer 的 CG 编号，经 realGetNo 换算），≥1000000 为高彩图号；
   * rawIndex 为 true 时 num 直接是图像索引（动画帧）。给了 id 就参与命中，返回是否悬停。
   * 悬停时照原版 HitMouseCursor（hitFlag 2）在图外围 2 像素画闪烁的框；highlight 为 false 相当于 hitFlag 1。
   */
  image(num: number, x: number, y: number, id?: string, rawIndex = false, highlight = true): boolean {
    const idx = rawIndex || num >= 1000000 ? num : this.assets.tile(num);
    if (idx === undefined) return false;
    const e = this.assets.image(idx);
    if (!e || e.page < 0) return false;
    const tex = this.assets.page(e.set, e.page);
    const qx = Math.round(x + this.originX + e.ox), qy = Math.round(y + e.oy);
    if (tex) this.quads.push({ tex, x: qx, y: qy, u: e.x, v: e.y, w: e.w, h: e.h });
    if (id) {
      this.hits.push({ id, x1: qx, y1: qy, x2: qx + e.w, y2: qy + e.h });
      if (highlight) this.interactive.add(id);
      const on = this.hovered(id);
      if (on && highlight) this.withOrigin(0, () => this.box(qx - 2, qy - 2, qx + e.w + 2, qy + e.h + 2, boxColor(), false));
      return on;
    }
    return false;
  }

  /** 背景圖 cover 填滿成個視口（唔變形、裁溢出）：登入/選角背景用，座標唔經 originX */
  coverImage(num: number) {
    const idx = num >= 1000000 ? num : this.assets.tile(num);
    if (idx === undefined) return;
    const e = this.assets.image(idx);
    if (!e || e.page < 0) return;
    const tex = this.assets.page(e.set, e.page);
    if (!tex) return;
    // 圖嘅錨點偏移令原圖喺 (400,300) 置中；cover 以圖本身尺寸計，偏移按比例縮放
    const [x, y, w, h] = coverRect(e.w, e.h);
    this.quads.push({ tex, x, y, u: e.x, v: e.y, w: e.w, h: e.h, dw: w, dh: h });
  }

  /**
   * 背景圖原生尺寸置中（唔放大）：選角/創角用。呢啲畫面文字係 640 座標 + OFFSET_640，
   * 背景燒入嘅標籤要跟同一映射；cover 放大 1.25 倍會令標籤漂移疊住數字（手機走位）。
   * 舞台四邊留黑邊係原版 4:3 呈現，唔係走位。
   */
  nativeImage(num: number) {
    const idx = num >= 1000000 ? num : this.assets.tile(num);
    if (idx === undefined) return;
    const e = this.assets.image(idx);
    if (!e || e.page < 0) return;
    const tex = this.assets.page(e.set, e.page);
    if (!tex) return;
    const [x, y, w, h] = centeredNativeRect(e.w, e.h, VIEW_W, VIEW_H);
    this.quads.push({ tex, x, y, u: e.x, v: e.y, w: e.w, h: e.h, dw: w, dh: h });
  }

  /** 原版的按钮：图本身就是热区，按下时可换一张"按下"图 */
  button(num: number, x: number, y: number, id: string, downNum?: number): boolean {
    const showDown = downNum !== undefined && this.hovered(id) && this.mouse.down;
    this.image(showDown ? downNum : num, x, y, id);
    return this.clicked(id);
  }

  /** MakeHitBox：矩形热区，悬停时画原版的闪烁框 */
  hitBox(x1: number, y1: number, x2: number, y2: number, id: string, highlight = true): boolean {
    x1 += this.originX; x2 += this.originX;
    this.hits.push({ id, x1, y1, x2, y2 });
    if (highlight) this.interactive.add(id);
    const on = this.hovered(id);
    if (on && highlight) this.withOrigin(0, () => this.box(x1, y1, x2, y2, boxColor(), false));
    return on;
  }

  /** StockFontBuffer：左上角对齐。给了 id 则文字可点击，悬停时照原版（hitFlag 2）加闪烁框 (x-3, y-4)–(x+宽+2, y+字高+4) */
  /** 畫文字（按目前語言顯示：繁體時簡→繁轉換）。玩家自己打嘅內容用 textRaw，唔轉換。 */
  text(x: number, y: number, text: string, color: string, id?: string, size = FONT_SIZE): boolean {
    return this.textRaw(x, y, display(text), color, id, size);
  }

  textRaw(x: number, y: number, text: string, color: string, id?: string, size = FONT_SIZE): boolean {
    if (id) {
      let x1 = x + this.originX, w = measure(text, size);
      if (text.startsWith(" ") || text.endsWith(" ")) {
        // 前后补了空格的字串，drawOverlay 把字放在宋体等宽时那段字的中点；框也以那里为中心、宽是整串的等宽宽度
        // （黑体的空格窄，用 measure 量会让框偏到字的左边）
        const lead = text.length - text.trimStart().length;
        const cx = x + this.originX + (lead * 7 + monoWidth(text.trim()) / 2) * size / 14;
        w = monoWidth(text) * size / 14;
        x1 = Math.round(cx - w / 2);
      }
      this.hits.push({ id, x1: x1 - 2, y1: y - 2, x2: x1 + w + 2, y2: y + size + 2 });
      this.interactive.add(id);
      if (this.hovered(id)) this.withOrigin(0, () => this.box(x1 - 3, y - 4, x1 + w + 2, y + size + 4, boxColor(), false));
    }
    this.texts.push({ x: x + this.originX, y, text, color, size });
    return id ? this.clicked(id) : false;
  }

  /** 画一个动画角色（原版 pattern()）。帧给出的是图像索引，不是地图图号 */
  actor(a: { frameOf(assets: Assets, now: number, walking: boolean): [number, number, number] | null },
    x: number, y: number, now: number, walking: boolean) {
    const f = a.frameOf(this.assets, now, walking);
    if (f) this.image(f[0], x + f[1], y + f[2], undefined, true);
  }

  textButton(x: number, y: number, text: string, color: string, id: string): boolean {
    return this.text(x, y, text, color, id);
  }

  /** 唔轉換嘅文字按鈕（語言選擇器本身嘅標籤要用原文） */
  textButtonRaw(x: number, y: number, text: string, color: string, id: string): boolean {
    return this.textRaw(x, y, text, color, id);
  }

  pic(canvas: HTMLCanvasElement, x: number, y: number) { this.pics.push({ canvas, x: x + this.originX, y }); }

  box(x1: number, y1: number, x2: number, y2: number, color: string, fill: boolean) {
    this.boxes.push({ x1: x1 + this.originX, y1, x2: x2 + this.originX, y2, color, fill });
  }

  /** 向量圓角矩形（見 Shape）；畫喺方框同文字之前 */
  shape(sh: Shape) { this.shapes.push({ ...sh, x: sh.x + this.originX }); }

  /** 置中粗體文字（高清按鈕標籤用，原文唔轉換，呼叫方按語言俾字） */
  textCenterRaw(x: number, y: number, text: string, color: string, size = FONT_SIZE) {
    this.texts.push({ x: x + this.originX, y, text, color, size, align: "center", bold: true });
  }

  /** MakeWindowDisp：原版九宫格窗口（CG_WND_G_0 = 26001 起 9 张 64×48），sizeX × sizeY 格 */
  window(x: number, y: number, sizeX: number, sizeY: number, id?: string) {
    const base = 26001;
    for (let j = 0; j < sizeY; j++) for (let i = 0; i < sizeX; i++) {
      const row = j === 0 ? 0 : j === sizeY - 1 ? 6 : 3;
      const col = i === 0 ? 0 : i === sizeX - 1 ? 2 : 1;
      this.image(base + row + col, x + 32 + i * 64, y + 24 + j * 48);
    }
    if (id) this.hits.push({ id, x1: x + this.originX, y1: y, x2: x + this.originX + sizeX * 64, y2: y + sizeY * 48 });
  }
}

/** 宋体等宽时的宽度（14 像素字：半角 7、全角 14） */
function monoWidth(text: string): number {
  let w = 0;
  for (const ch of text) w += ch.charCodeAt(0) < 0x100 || (ch >= "｡" && ch <= "ﾟ") ? 7 : 14;
  return w;
}

let measureCtx: CanvasRenderingContext2D | null = null;
export function measure(text: string, size = FONT_SIZE): number {
  measureCtx ??= document.createElement("canvas").getContext("2d");
  measureCtx!.font = `${size}px ${FONT_FAMILY}`;
  return measureCtx!.measureText(display(text)).width;
}

// 黑体类（笔画粗细均匀），不用宋体：宋体的横很细，放大后加上阴影在浅色地面上看起来像重影
export const FONT_FAMILY = `"Microsoft JhengHei", "PingFang TC", "Noto Sans TC", "Source Han Sans TC", "Microsoft YaHei", "PingFang SC", "Hiragino Sans GB", "Noto Sans CJK SC", "Source Han Sans SC", "WenQuanYi Micro Hei", sans-serif`;

/**
 * 画布的像素数跟着它在屏幕上的实际像素数走（CSS 大小 × devicePixelRatio，ResizeObserver 的 device-pixel-content-box，
 * 浏览器不支持时用 contentRect × devicePixelRatio），放大、缩小、高分屏都按实际像素画，不让浏览器拉伸 800×600 的画布。
 * 尺寸用 ResizeObserver 记下，避免每帧读布局；有上限（显卡纹理与 2D 画布每帧清屏重画的开销），超过就由浏览器再缩放。
 */
const deviceSize = new WeakMap<HTMLCanvasElement, [number, number]>();
function trackDeviceSize(canvas: HTMLCanvasElement, maxW: number, maxH: number): [number, number] {
  if (!deviceSize.has(canvas)) {
    deviceSize.set(canvas, [800, 600]);
    const set = (w: number, h: number) => deviceSize.set(canvas, [Math.max(1, Math.min(maxW, Math.round(w))), Math.max(1, Math.min(maxH, Math.round(h)))]);
    const ro = new ResizeObserver(([e]) => {
      const d = e.devicePixelContentBoxSize?.[0];
      if (d) set(d.inlineSize, d.blockSize);
      else set(e.contentRect.width * devicePixelRatio, e.contentRect.height * devicePixelRatio);
    });
    try { ro.observe(canvas, { box: "device-pixel-content-box" }); } catch { ro.observe(canvas); }
  }
  return deviceSize.get(canvas)!;
}

/** WebGL 画布：場景喺 Renderer 按邏輯尺寸（闊自適應 × 600）畫，再放大到呢個大小 */
export function fitView(canvas: HTMLCanvasElement) {
  const [w, h] = trackDeviceSize(canvas, 4096, 3072);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
}

/** 2D 覆盖层：字与方框按实际像素画，邏輯座標高 600、闊自適應（viewport.ts） */
export function fitOverlay(canvas: HTMLCanvasElement, ctx: CanvasRenderingContext2D) {
  const [w, h] = trackDeviceSize(canvas, 4096, 3072);
  if (canvas.width !== w || canvas.height !== h) { canvas.width = w; canvas.height = h; }
  ctx.setTransform(canvas.width / VIEW_W, 0, 0, canvas.height / VIEW_H, 0, 0);
}

/** 把界面的文字与方框画到 2D 覆盖层。原版是字右下错开 1 像素的黑影；放大后错开的黑影在浅色背景上看起来像重影，
 * 这里改成一圈贴着字的深色描边（四周一样粗），字形不偏、浅色地面上也清楚 */
export function drawOverlay(ctx: CanvasRenderingContext2D, ui: Ui) {
  ctx.imageSmoothingEnabled = false;
  for (const p of ui.pics) ctx.drawImage(p.canvas, p.x, p.y);
  for (const sh of ui.shapes) {
    ctx.beginPath();
    ctx.roundRect(sh.x, sh.y, sh.w, sh.h, sh.r);
    if (sh.fill) {
      if (Array.isArray(sh.fill)) {
        const g = ctx.createLinearGradient(0, sh.y, 0, sh.y + sh.h);
        g.addColorStop(0, sh.fill[0]); g.addColorStop(1, sh.fill[1]);
        ctx.fillStyle = g;
      } else ctx.fillStyle = sh.fill;
      ctx.fill();
    }
    if (sh.grain) { // 木紋：幾條半透明橫線，裁喺形狀入面
      ctx.save(); ctx.clip();
      ctx.strokeStyle = "rgba(60,32,10,0.18)"; ctx.lineWidth = 1;
      for (let gy = sh.y + 5; gy < sh.y + sh.h; gy += 7) {
        ctx.beginPath(); ctx.moveTo(sh.x, gy + Math.sin(gy * 1.7) * 1.2); ctx.lineTo(sh.x + sh.w, gy + Math.cos(gy * 1.3) * 1.2); ctx.stroke();
      }
      ctx.restore();
    }
    if (sh.stroke) { ctx.strokeStyle = sh.stroke; ctx.lineWidth = sh.lineWidth ?? 1; ctx.stroke(); }
  }
  for (const b of ui.boxes) {
    if (b.fill) { ctx.fillStyle = b.color; ctx.fillRect(b.x1, b.y1, b.x2 - b.x1, b.y2 - b.y1); }
    else { ctx.strokeStyle = b.color; ctx.lineWidth = 1; ctx.strokeRect(b.x1 + 0.5, b.y1 + 0.5, b.x2 - b.x1 - 1, b.y2 - b.y1 - 1); }
  }
  // 字的位置：原版是宋体（半角 7 像素、全角 14 像素等宽，字身贴着 y 往下 14 像素），界面的数字靠 padStart 补空格对齐。
  // 换成黑体后宽度不等宽、字身也偏低，所以：垂直用字身中线（y + 字高/2）对齐；前后补了空格的字串，
  // 按宋体等宽时那段字的中点放（数字栏、选单项目才对得齐），其余照原样
  ctx.textBaseline = "middle";
  for (const t of ui.texts) {
    const size = t.size ?? FONT_SIZE;
    ctx.font = `${t.bold ? "bold " : ""}${size}px ${FONT_FAMILY}`;
    let x = t.x, text = t.text, align = t.align ?? "left";
    if (align === "left" && (text.startsWith(" ") || text.endsWith(" "))) {
      const lead = text.length - text.trimStart().length;
      text = text.trim();
      x = t.x + (lead * 7 + monoWidth(text) / 2) * size / 14;
      align = "center";
    }
    const y = t.y + size / 2 + 0.5;
    ctx.textAlign = align;
    ctx.lineJoin = "round"; ctx.miterLimit = 2;
    ctx.lineWidth = 2.5; ctx.strokeStyle = "rgba(0,0,0,0.8)";
    ctx.strokeText(text, x, y);
    ctx.fillStyle = t.color;
    ctx.fillText(text, x, y);
  }
}

/**
 * 疊喺畫布上嘅 HTML 輸入框（中文輸入法要靠真實輸入框），位置用邏輯座標（預設 800 座標置中，anchored 係貼邊真座標）。
 */
export class InputBox {
  static live = new Set<InputBox>();
  /** 画布大小随窗口变化，每帧重新定位所有输入框 */
  static layoutAll() { for (const b of InputBox.live) b.layout(); }

  readonly el: HTMLInputElement;
  private canvas: HTMLCanvasElement;
  private rect: [number, number, number, number];
  private anchored: boolean; // true = 座標已係貼邊真座標（聊天輸入行）；false = 800 座標，跟 UI 置中偏移

  constructor(canvas: HTMLCanvasElement, x: number, y: number, w: number, h: number, opts: { password?: boolean; maxLength?: number; anchored?: boolean; placeholder?: string; solid?: boolean } = {}) {
    this.canvas = canvas;
    this.rect = [x, y, w, h];
    this.anchored = !!opts.anchored;
    const el = document.createElement("input");
    el.type = opts.password ? "password" : "text";
    if (opts.maxLength) el.maxLength = opts.maxLength;
    el.autocomplete = "off";
    el.autocapitalize = "off";
    el.enterKeyHint = "done";
    el.spellcheck = false;
    if (opts.placeholder) el.placeholder = opts.placeholder;
    Object.assign(el.style, {
      position: "absolute", background: opts.solid ? "rgba(0,0,0,0.92)" : "transparent", border: "0", outline: "none", padding: "0",
      color: FONT.WHITE, fontFamily: FONT_FAMILY, textShadow: "1px 1px 0 #000", caretColor: "#fff",
    });
    canvas.parentElement!.append(el);
    this.el = el;
    this.layout();
    InputBox.live.add(this);
  }

  /** 響應式佈局每幀更新位置（登入海報式表單跟視口闊度走） */
  setRect(x: number, y: number, w: number, h: number) { this.rect = [x, y, w, h]; this.layout(); }

  layout() {
    const r = this.canvas.getBoundingClientRect(), p = this.canvas.parentElement!.getBoundingClientRect();
    const k = r.width / VIEW_W; // 邏輯座標 → CSS 像素
    const [rx, y, w, h] = this.rect;
    const x = rx + (this.anchored ? 0 : viewOx());
    Object.assign(this.el.style, {
      left: `${r.left - p.left + x * k}px`, top: `${r.top - p.top + y * k}px`,
      // iOS 輸入框字體 <16px 一 focus 就自動放大成頁，之後按唔到掣；封底 16px
      width: `${w * k}px`, height: `${Math.max(h * k, 20)}px`, fontSize: `${Math.max(16, FONT_SIZE * k)}px`,
    });
  }

  get value() { return this.el.value; }
  set value(v: string) { this.el.value = v; }
  focus() { this.el.focus(); }
  remove() { this.el.remove(); InputBox.live.delete(this); }
}

/** 按原版的字节数（中文 2 字节）切行（宠物技能说明每行 24 字节、咒术说明 22 字节） */
export function wrapBytes(text: string, max: number): string[] {
  const out: string[] = [];
  let line = "", n = 0;
  for (const ch of text) {
    const w = ch.charCodeAt(0) < 0x80 ? 1 : 2;
    if (n + w > max) { out.push(line); line = ""; n = 0; }
    line += ch; n += w;
  }
  if (line) out.push(line);
  return out;
}

/** 螢幕座標 → 邏輯座標（闊自適應 800..1280 × 600；畫布 CSS 大小任何比例/DPR 都啱） */
export function logicalPoint(clientX: number, clientY: number, rect: { left: number; top: number; width: number; height: number }): [number, number] {
  return [(clientX - rect.left) * (VIEW_W / rect.width), (clientY - rect.top) * (VIEW_H / rect.height)];
}

/** 視窗入面舞台嘅 CSS 大小：邏輯闊跟比例擴闊（封頂 1280），舞台填滿闊螢幕、永遠唔拉伸 */
export function stageSize(viewW: number, viewH: number): [number, number] {
  const { cssW, cssH } = stageSizeFor(viewW, viewH);
  return [cssW, cssH];
}
