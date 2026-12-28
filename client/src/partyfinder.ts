// 组队招募板（新功能）：队长发布招募（目的 + 等级范围），其他玩家浏览、申请，
// 队长在「我的招募」页邀请申请人入队。全部状态在服务端（partyfinder.go），
// 这里只画服务端送来的看板（PartyFinderBoard）并把操作送回去，服务端再验一次。
// 按鈕刻意做大（高 32–36），手機觸控都撳得到；文字照 i18n 顯示（簡體源文字，繁體時轉換），
// 玩家自己打的目的與名字用 raw 通道唔轉換。

import type { PartyApplicant, PartyListing, S2CPartyFinderBoard } from "./proto.gen.ts";
import { FONT, InputBox, measure, type Ui } from "./ui.ts";

export interface PartyFinderHost {
  ui: Ui;
  canvas: HTMLCanvasElement;
  send(cmd: string, id: number, purpose: string, minLevel: number, maxLevel: number, target: number, accept: boolean): void;
  chat(text: string, color: string): void;
  partyState(): "solo" | "leader" | "follower"; // 自己而家係冇隊 / 隊長 / 隊員
}

export const PF_LEVEL_MIN = 1, PF_LEVEL_MAX = 200, PF_PURPOSE_MAX = 40;

/** 等级范围整理：夹在 1–200，下限大于上限时把上限拉到下限（服务端会再验） */
export function clampLevelRange(min: number, max: number): [number, number] {
  const lo = Math.max(PF_LEVEL_MIN, Math.min(PF_LEVEL_MAX, Math.floor(min) || PF_LEVEL_MIN));
  const hi = Math.max(lo, Math.min(PF_LEVEL_MAX, Math.floor(max) || PF_LEVEL_MAX));
  return [lo, hi];
}

/** 目的文字合唔合法（同服务端同一套：1–40 字、无控制字符） */
export function validPurpose(s: string): boolean {
  const t = s.trim();
  return t.length > 0 && [...t].length <= PF_PURPOSE_MAX && !/[\u0000-\u001f\u007f]/.test(t);
}

/** 剩余时间文字（简体源文字，显示时按语言转换） */
export function expiresText(sec: number): string {
  if (sec <= 0) return "即将过期";
  if (sec < 60) return `剩余${sec}秒`;
  return `剩余${Math.ceil(sec / 60)}分钟`;
}

const W = 9, H = 11;               // 窗口 576×528（800 坐标置中）
const X = (800 - W * 64) / 2, Y = (600 - H * 48) / 2;
const PAGE = 6, ROW = 52;          // 列表每页 6 条、每条 52 高（触控好撳）
const APPLICANT_PAGE = 4;

export class PartyFinderWindow {
  open = false;
  private listings: PartyListing[] = [];
  private applicants: PartyApplicant[] = [];
  private tab = 0;                 // 0 招募列表、1 我的招募
  private page = 0;
  private minLevel = PF_LEVEL_MIN;
  private maxLevel = PF_LEVEL_MAX;
  private purposeBox: InputBox | null = null;
  private prefilledFor = 0;        // 已经用边条自己嘅招募预填过表单（listing id）
  private host: PartyFinderHost;

  constructor(host: PartyFinderHost) { this.host = host; }

  toggle() {
    this.open = !this.open;
    if (this.open) { this.page = 0; this.host.send("list", 0, "", 0, 0, 0, false); }
    else this.removeBox();
  }

  close() { this.open = false; this.removeBox(); }
  leave() { this.close(); }

  /** 服务端送来的看板 */
  set(m: S2CPartyFinderBoard) {
    this.listings = m.listings ?? [];
    this.applicants = m.applicants ?? [];
    const mine = this.mine();
    if (mine && this.prefilledFor !== mine.id) {
      this.prefilledFor = mine.id;
      this.minLevel = mine.minLevel;
      this.maxLevel = mine.maxLevel;
      if (this.purposeBox) this.purposeBox.value = mine.purpose;
    }
    if (!mine) this.prefilledFor = 0;
    this.page = Math.min(this.page, Math.max(0, Math.ceil(this.listings.length / PAGE) - 1));
  }

  private mine(): PartyListing | null { return this.listings.find((l) => l.mine) ?? null; }

  private removeBox() { this.purposeBox?.remove(); this.purposeBox = null; }

  private ensureBox(x: number, y: number, w: number) {
    if (!this.purposeBox) {
      this.purposeBox = new InputBox(this.host.canvas, x, y, w, 22, { maxLength: PF_PURPOSE_MAX, placeholder: "例如：刷经验，缺打手" });
      const mine = this.mine();
      if (mine) this.purposeBox.value = mine.purpose;
      this.purposeBox.el.addEventListener("keydown", (e) => { e.stopPropagation(); if (e.key === "Escape") this.close(); });
    } else this.purposeBox.setRect(x, y, w, 22);
  }

  /** 大按鈕：底框 + 置中文字，成個框都撳得（手機友善） */
  private button(x: number, y: number, w: number, h: number, label: string, id: string, color = FONT.WHITE, enabled = true): boolean {
    const ui = this.host.ui;
    ui.box(x, y, x + w, y + h, enabled ? "rgba(70,90,140,0.55)" : "rgba(60,60,60,0.45)", true);
    ui.box(x, y, x + w, y + h, "rgba(255,255,255,0.35)", false);
    ui.text(x + Math.max(4, (w - measure(label)) / 2), y + (h - 14) / 2, label, enabled ? color : FONT.GRAY);
    if (!enabled) return false;
    ui.hitBox(x, y, x + w, y + h, id, false);
    if (ui.hovered(id)) ui.box(x, y, x + w, y + h, "rgba(255,255,0,0.25)", false);
    return ui.clicked(id);
  }

  frame(rects: [number, number, number, number][], esc: boolean) {
    if (!this.open) return;
    if (esc) { this.close(); return; }
    const ui = this.host.ui, x = X, y = Y;
    ui.window(x, y, W, H, "pf-wnd");
    rects.push([x, y, x + W * 64, y + H * 48]);
    ui.box(x + 18, y + 40, x + W * 64 - 18, y + H * 48 - 14, "rgba(0,0,0,0.45)", true);
    ui.text(x + 28, y + 16, "组队招募", FONT.YELLOW, undefined, 16);
    if (this.button(x + W * 64 - 150, y + 8, 64, 30, "刷新", "pf-refresh", FONT.AQUA)) this.host.send("list", 0, "", 0, 0, 0, false);
    if (this.button(x + W * 64 - 78, y + 8, 56, 30, "关闭", "pf-close", FONT.AQUA)) { this.close(); return; }

    const mine = this.mine();
    const tabs = ["招募列表", mine && this.applicants.length ? `我的招募（${this.applicants.length}）` : "我的招募"];
    tabs.forEach((t, k) => {
      if (this.button(x + 28 + k * 150, y + 48, 142, 34, t, `pf-tab${k}`, k === this.tab ? FONT.YELLOW : FONT.AQUA)) {
        this.tab = k; this.page = 0;
        if (k === 0) this.removeBox();
      }
    });
    ui.text(x + 340, y + 58, `共 ${this.listings.length} 条招募`, FONT.GRAY);

    if (this.tab === 0) this.listPage(x, y);
    else this.minePage(x, y, mine);
  }

  private listPage(x: number, y: number) {
    const ui = this.host.ui;
    const list = this.listings;
    if (list.length === 0) {
      ui.text(x + 28, y + 110, "现在没有招募。去「我的招募」发布一条吧。", FONT.GRAY);
      return;
    }
    const inParty = this.host.partyState() !== "solo";
    list.slice(this.page * PAGE, this.page * PAGE + PAGE).forEach((l, i) => {
      const ry = y + 96 + i * ROW;
      if (i % 2 === 0) ui.box(x + 24, ry - 4, x + W * 64 - 24, ry + ROW - 8, "rgba(255,255,255,0.06)", true);
      // 第一行：队长名（raw）Lv、人數、所在樓層（轉換）、剩餘時間
      let cx = x + 32;
      ui.textRaw(cx, ry, l.leaderName, l.mine ? FONT.YELLOW : FONT.WHITE);
      cx += measure(l.leaderName) + 10;
      const meta = `Lv${l.leaderLevel}　${l.members}/5人　`;
      ui.text(cx, ry, meta, FONT.AQUA); cx += measure(meta);
      ui.text(cx, ry, l.floorName, FONT.WHITE); cx += measure(l.floorName) + 10;
      ui.text(cx, ry, expiresText(l.expiresIn), FONT.GRAY);
      // 第二行：目的（raw）+ 等级范围
      ui.textRaw(x + 32, ry + 22, l.purpose, FONT.WHITE);
      const range = `等级 ${l.minLevel}–${l.maxLevel}`;
      ui.text(x + W * 64 - 150 - measure(range), ry + 22, range, FONT.GRAY);
      const bx = x + W * 64 - 136;
      if (l.mine) this.button(bx, ry + 2, 104, 38, "我的招募", `pf-mine${i}`, FONT.YELLOW, false);
      else if (l.applied) {
        if (this.button(bx, ry + 2, 104, 38, "取消申请", `pf-cancel${l.id}`, FONT.AQUA)) this.host.send("cancel", l.id, "", 0, 0, 0, false);
      } else if (inParty) this.button(bx, ry + 2, 104, 38, "已有队伍", `pf-has${i}`, FONT.GRAY, false);
      else if (this.button(bx, ry + 2, 104, 38, "申请入队", `pf-apply${l.id}`, FONT.GREEN)) this.host.send("apply", l.id, "", 0, 0, 0, false);
    });
    const pages = Math.max(1, Math.ceil(list.length / PAGE));
    if (pages > 1) {
      const py = y + 96 + PAGE * ROW + 6;
      if (this.button(x + 28, py, 90, 34, "上一页", "pf-prev", FONT.AQUA, this.page > 0)) this.page--;
      ui.text(x + 140, py + 10, `第 ${this.page + 1} / ${pages} 页`, FONT.GRAY);
      if (this.button(x + 250, py, 90, 34, "下一页", "pf-next", FONT.AQUA, this.page < pages - 1)) this.page++;
    }
  }

  private minePage(x: number, y: number, mine: PartyListing | null) {
    const ui = this.host.ui;
    const state = this.host.partyState();
    let cy = y + 96;
    if (mine) {
      ui.text(x + 28, cy, `招募中：${mine.members}/5人　${expiresText(mine.expiresIn)}（重新发布可续期）`, FONT.YELLOW);
      if (this.button(x + W * 64 - 156, cy - 8, 124, 34, "关闭招募", "pf-close-listing", FONT.RED)) this.host.send("close", 0, "", 0, 0, 0, false);
      cy += 30;
    } else if (state === "follower") {
      ui.text(x + 28, cy, "只有队长可以发布招募。", FONT.GRAY);
      cy += 30;
    } else {
      ui.text(x + 28, cy, "发布招募，等其他玩家申请，你再邀请入队。", FONT.GRAY);
      cy += 30;
    }

    // 发布表单：目的输入框 + 等级范围步进 + 发布钮
    ui.text(x + 28, cy + 6, "招募目的", FONT.AQUA);
    this.ensureBox(x + 110, cy, 380);
    ui.box(x + 106, cy - 3, x + 494, cy + 27, "rgba(255,255,255,0.35)", false);
    cy += 40;
    const stepper = (label: string, value: number, id: string, set: (v: number) => void) => {
      ui.text(x + 28, cy + 9, label, FONT.AQUA);
      let bx = x + 110;
      for (const [d, t] of [[-10, "-10"], [-1, "-1"]] as const) {
        if (this.button(bx, cy, 48, 32, t, `${id}${t}`)) set(value + d);
        bx += 54;
      }
      ui.text(bx + 8, cy + 9, String(value), FONT.YELLOW);
      bx += 52;
      for (const [d, t] of [[1, "+1"], [10, "+10"]] as const) {
        if (this.button(bx, cy, 48, 32, t, `${id}${t}`)) set(value + d);
        bx += 54;
      }
      cy += 40;
    };
    stepper("等级下限", this.minLevel, "pf-min", (v) => { [this.minLevel, this.maxLevel] = clampLevelRange(v, this.maxLevel); });
    stepper("等级上限", this.maxLevel, "pf-max", (v) => { [this.minLevel, this.maxLevel] = clampLevelRange(this.minLevel, v); });
    const canPublish = state !== "follower";
    if (this.button(x + 110, cy, 180, 38, mine ? "更新招募（续期）" : "发布招募", "pf-publish", FONT.GREEN, canPublish)) {
      const purpose = this.purposeBox?.value ?? "";
      if (!validPurpose(purpose)) this.host.chat(`招募目的要 1–${PF_PURPOSE_MAX} 个字。`, FONT.RED);
      else this.host.send("create", 0, purpose.trim(), this.minLevel, this.maxLevel, 0, false);
    }
    cy += 48;

    // 申请人名单（只有自己的招募才有）
    ui.text(x + 28, cy, mine ? `申请人（${this.applicants.length}）` : "申请人", FONT.AQUA);
    cy += 24;
    if (!mine) { ui.text(x + 28, cy, "发布招募后，申请的人会列在这里。", FONT.GRAY); return; }
    if (this.applicants.length === 0) { ui.text(x + 28, cy, "还没有人申请。", FONT.GRAY); return; }
    this.applicants.slice(0, APPLICANT_PAGE).forEach((a, i) => {
      const ry = cy + i * 46;
      let cx = x + 32;
      ui.textRaw(cx, ry + 8, a.name, FONT.WHITE); cx += measure(a.name) + 10;
      const meta = `Lv${a.level}　`;
      ui.text(cx, ry + 8, meta, FONT.AQUA); cx += measure(meta);
      ui.text(cx, ry + 8, a.floorName, a.sameFloor ? FONT.WHITE : FONT.RED);
      if (!a.sameFloor) ui.text(cx + measure(a.floorName) + 8, ry + 8, "（不在同一楼层）", FONT.RED);
      if (this.button(x + W * 64 - 252, ry, 116, 38, "邀请入队", `pf-accept${a.charId}`, FONT.GREEN, a.sameFloor)) {
        this.host.send("decide", 0, "", 0, 0, a.charId, true);
      }
      if (this.button(x + W * 64 - 126, ry, 94, 38, "拒绝", `pf-reject${a.charId}`, FONT.RED)) {
        this.host.send("decide", 0, "", 0, 0, a.charId, false);
      }
    });
    if (this.applicants.length > APPLICANT_PAGE) {
      ui.text(x + 32, cy + APPLICANT_PAGE * 46, `还有 ${this.applicants.length - APPLICANT_PAGE} 人，处理完上面的人会再列出来。`, FONT.GRAY);
    }
  }
}
