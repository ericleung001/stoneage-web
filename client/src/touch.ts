// 手機 / 平板觸控控制：左邊虛擬搖桿（8 方向）+ 右邊動作按鈕，可由玩家在系統設定開關。
// 搖桿只輸出方向（-1 或 0..7，語義同方向鍵 keyDir），移動節奏仍由 Field.update 的步速決定，
// 不會比鍵盤快。按鈕只觸發既有動作（確定 / 取消 / 系統 / 聊天 / 自動戰鬥），不新增協議。
// 文字集中在 TOUCH_STRINGS，語言跟 i18n.ts 嘅登入畫面選擇（sa.lang）走。
import { getLang } from "./i18n.ts";

export const TOUCH_STRINGS = {
  "zh-Hant": { confirm: "確定", cancel: "取消", system: "系統", chat: "聊天", auto: "自動", on: "觸控按鈕：開", off: "觸控按鈕：關" },
  "zh-Hans": { confirm: "确定", cancel: "取消", system: "系统", chat: "聊天", auto: "自动", on: "触控按钮：开", off: "触控按钮：关" },
} as const;
export type TouchLang = keyof typeof TOUCH_STRINGS;

export function touchLang(): TouchLang {
  return getLang();
}

/**
 * 搖桿向量 → 遊戲方向（與 main.ts keyDir 一致：下 0、左下 1、左 2、左上 3、上 4、右上 5、右 6、右下 7）。
 * dx/dy 是螢幕座標（右/下為正）；長度未過死區回 -1。
 */
export function joystickDir(dx: number, dy: number, deadZone = 14): number {
  if (Math.hypot(dx, dy) < deadZone) return -1;
  // 以「右」為 0° 逆時針分 8 格，再對照方向表
  const sector = Math.round(Math.atan2(-dy, dx) / (Math.PI / 4));
  return [6, 5, 4, 3, 2, 1, 0, 7][((sector % 8) + 8) % 8];
}

/** 觸控控制是否顯示：玩家手動設定優先；未設定（null）時觸控裝置（pointer: coarse）預設開、桌面預設關 */
export function resolveTouchEnabled(stored: boolean | null | undefined, coarsePointer: boolean): boolean {
  return stored ?? coarsePointer;
}

export function coarsePointer(): boolean {
  try { return matchMedia("(pointer: coarse)").matches; } catch { return false; }
}

export interface TouchHandlers {
  confirm(): void;
  cancel(): void;
  system(): void;
  chat(): void;
  auto(): void;
}

const CSS = `
.sa-touch { position: absolute; inset: 0; pointer-events: none; z-index: 5;
  font-family: "Microsoft JhengHei", "PingFang TC", "Noto Sans TC", "Microsoft YaHei", "PingFang SC", sans-serif;
  touch-action: none; user-select: none; -webkit-user-select: none; -webkit-tap-highlight-color: transparent; }
.sa-touch[hidden] { display: none; }
.sa-touch .stick { position: absolute; left: max(18px, env(safe-area-inset-left)); bottom: max(64px, env(safe-area-inset-bottom));
  width: clamp(104px, 24vmin, 144px); height: clamp(104px, 24vmin, 144px); border-radius: 50%;
  background: rgba(20, 16, 10, 0.38); border: 2px solid rgba(255, 234, 57, 0.45); pointer-events: auto; touch-action: none; }
.sa-touch .knob { position: absolute; left: 50%; top: 50%; width: 44%; height: 44%; border-radius: 50%;
  background: rgba(255, 234, 57, 0.55); border: 2px solid rgba(0, 0, 0, 0.35);
  transform: translate(-50%, -50%); pointer-events: none; }
.sa-touch .btns { position: absolute; right: max(14px, env(safe-area-inset-right)); bottom: max(56px, env(safe-area-inset-bottom));
  display: grid; grid-template-columns: repeat(2, clamp(54px, 13vmin, 68px)); gap: 10px; pointer-events: none; }
.sa-touch button { pointer-events: auto; touch-action: none; width: clamp(54px, 13vmin, 68px); height: clamp(54px, 13vmin, 68px);
  border-radius: 50%; border: 2px solid rgba(255, 234, 57, 0.5); background: rgba(20, 16, 10, 0.45);
  color: #fff; font-size: clamp(13px, 3.4vmin, 16px); font-weight: 600; text-shadow: 1px 1px 0 #000; padding: 0; }
.sa-touch button:active, .sa-touch button.on { background: rgba(255, 234, 57, 0.55); color: #201a08; text-shadow: none; }
.sa-touch .confirm { grid-column: 2; width: clamp(64px, 16vmin, 80px); height: clamp(64px, 16vmin, 80px); justify-self: end; }
@media (orientation: portrait) {
  .sa-touch .stick { bottom: max(18px, env(safe-area-inset-bottom)); }
  .sa-touch .btns { bottom: max(14px, env(safe-area-inset-bottom)); }
}
`;

/**
 * DOM 觸控層，疊在 .stage 內（跟畫布同尺寸）。搖桿與按鈕各用 pointer capture，
 * 多點觸控可同時推搖桿 + 按按鈕；層本身 pointer-events: none，不擋畫布點擊移動。
 */
export class TouchControls {
  dir = -1; // 目前搖桿方向，-1 沒推
  private root: HTMLDivElement;
  private stick: HTMLDivElement;
  private knob: HTMLDivElement;
  private autoBtn: HTMLButtonElement;
  private stickPointer = -1;
  private enabled = false;
  private inField = false;
  private handlers: TouchHandlers;

  constructor(stage: HTMLElement, handlers: TouchHandlers) {
    this.handlers = handlers;
    const style = document.createElement("style");
    style.textContent = CSS;
    document.head.append(style);
    const s = TOUCH_STRINGS[touchLang()];
    this.root = document.createElement("div");
    this.root.className = "sa-touch";
    this.root.hidden = true;
    this.root.innerHTML = `
      <div class="stick"><div class="knob"></div></div>
      <div class="btns">
        <button type="button" data-act="system">${s.system}</button>
        <button type="button" data-act="chat">${s.chat}</button>
        <button type="button" data-act="auto">${s.auto}</button>
        <button type="button" data-act="cancel">${s.cancel}</button>
        <button type="button" class="confirm" data-act="confirm">${s.confirm}</button>
      </div>`;
    stage.append(this.root);
    this.stick = this.root.querySelector(".stick")!;
    this.knob = this.root.querySelector(".knob")!;
    this.autoBtn = this.root.querySelector('[data-act="auto"]')!;
    this.root.addEventListener("contextmenu", (e) => e.preventDefault());

    const move = (e: PointerEvent) => {
      if (e.pointerId !== this.stickPointer) return;
      const r = this.stick.getBoundingClientRect();
      const cx = r.left + r.width / 2, cy = r.top + r.height / 2;
      let dx = e.clientX - cx, dy = e.clientY - cy;
      const max = r.width / 2;
      const len = Math.hypot(dx, dy);
      if (len > max) { dx = dx / len * max; dy = dy / len * max; }
      this.knob.style.transform = `translate(calc(-50% + ${dx}px), calc(-50% + ${dy}px))`;
      this.dir = joystickDir(dx, dy, Math.max(10, r.width * 0.14));
    };
    const end = (e: PointerEvent) => {
      if (e.pointerId !== this.stickPointer) return;
      this.stickPointer = -1;
      this.dir = -1;
      this.knob.style.transform = "translate(-50%, -50%)";
    };
    this.stick.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      this.stickPointer = e.pointerId;
      this.stick.setPointerCapture(e.pointerId);
      move(e);
    });
    this.stick.addEventListener("pointermove", move);
    this.stick.addEventListener("pointerup", end);
    this.stick.addEventListener("pointercancel", end);

    for (const btn of this.root.querySelectorAll<HTMLButtonElement>("button[data-act]")) {
      btn.addEventListener("pointerdown", (e) => {
        e.preventDefault();
        e.stopPropagation();
        const act = btn.dataset.act as keyof TouchHandlers;
        this.handlers[act]();
      });
      // 避免按鈕搶走聊天輸入框焦點以外的鍵盤焦點；聊天鈕本身會主動 focus 輸入框
      btn.addEventListener("mousedown", (e) => e.preventDefault());
    }
  }

  /** 玩家開關（設定）與所在畫面（只在遊戲畫面顯示，登入畫面不擋輸入框） */
  setEnabled(on: boolean) { this.enabled = on; this.apply(); }
  setInField(on: boolean) { this.inField = on; this.apply(); }
  setAuto(on: boolean) { this.autoBtn.classList.toggle("on", on); }
  private apply() {
    const s = TOUCH_STRINGS[touchLang()];
    for (const btn of this.root.querySelectorAll<HTMLButtonElement>("button[data-act]")) {
      btn.textContent = s[btn.dataset.act as keyof TouchHandlers];
    }
    this.root.hidden = !(this.enabled && this.inField);
    if (this.root.hidden) { this.dir = -1; this.stickPointer = -1; this.knob.style.transform = "translate(-50%, -50%)"; }
  }
}
