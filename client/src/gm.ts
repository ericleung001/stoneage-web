// GM 指令窗口（额外新功能，原版没有）：服务端只给 config.yaml 的 gms 里的账号发 GmMenu，
// 收到了系统窗口才出现"GM 指令"；别的玩家的客户端没有这份清单，送 GmCommand 服务端也不执行。
// 上面一排是分页（GmItem.group），左边是这一页的指令，右边填参数、按"执行"（或在输入框按 Enter）。
// 参数的输入方式按 GmItem.kinds（server/internal/world/gm.go 的 gmMenu）：直接打字、从清单挑（道具 / 敌人 / 玩家，
// 清单向服务端要一次就记着，玩家每次重要）、选自己的宠物、几个固定的选项。服务端的回应（ChatMsg，from "GM"）列在下方。

import type { GmEntry, GmItem, PetInfo, S2CGmDetail, S2CGmGiftList, S2CStatus } from "./proto.gen.ts";
import { ANIM, findAction, type Assets } from "./assets.ts";
import { FONT, InputBox, measure, wrapBytes, type Ui } from "./ui.ts";

export interface GmHost {
  ui: Ui;
  canvas: HTMLCanvasElement;
  send(text: string): void;           // GmCommand
  list(kind: string): void;           // GmListReq
  detail(kind: string, id: number): void; // GmDetailReq（清单里滑鼠停着的那一项）
  place(): [number, number, number];  // 楼层、x、y（预设值 $floor / $x / $y）
  status(): S2CStatus | null;         // 预设值 $level、$vit 等
  pets(): PetInfo[];                  // 参数种类 pet
  gift(req: { cmd: string; page: number; filter: string; batch: string; count: number; days: number; gold: number; item: number; itemCount: number; maxUses: number }): void; // GmGiftReq
  wheel(): number;                    // 本幀滾輪格數（正=向下），清單捲動用
  key(name: string): boolean;         // 本幀按下的鍵（ArrowUp/Down 清單導航）
}

const W = 9, H = 11; // 576×528（管理頁 22 項，舊 432 高會溢出面板底）
const ROW = 22;
const PICK_ROWS = 10;
const PICK_TITLE: Record<string, string> = { item: "选择道具", enemy: "选择敌人（给宠物）", player: "选择玩家", skill: "选择宠物技能" };
const PLAYERS_TAB = "玩家";
const GIFT_TAB = "禮包碼";
const HIST_TAB = "记录";
const PLAYER_ROWS = 14;
const OPT_ROWS = 3; // 选项（opt: / 宠物）一页最多几行
const HIST_KEY = "sa.gm.history";
const HIST_MAX = 300;
const HIST_ROWS = 14;
// 左邊指令清單可視區：頂 y+80、底留關閉鈕位；超出就捲動（滾輪/觸控拖/捲軸/方向鍵）
export const GM_LIST_TOP = 80;
export const GM_LIST_BOTTOM = H * 48 - 52;
export const GM_LIST_ROWS = Math.floor((GM_LIST_BOTTOM - GM_LIST_TOP) / ROW);
export function gmClampScroll(scroll: number, count: number): number {
  return Math.max(0, Math.min(scroll, Math.max(0, count - GM_LIST_ROWS)));
}
export function gmEnsureVisible(scroll: number, pos: number, count: number): number {
  if (pos < scroll) scroll = pos;
  if (pos >= scroll + GM_LIST_ROWS) scroll = pos - GM_LIST_ROWS + 1;
  return gmClampScroll(scroll, count);
}
export function gmThumb(count: number, scroll: number): { top: number; height: number } {
  const track = GM_LIST_BOTTOM - GM_LIST_TOP;
  if (count <= GM_LIST_ROWS) return { top: 0, height: track };
  const height = Math.max(24, track * GM_LIST_ROWS / count);
  const max = count - GM_LIST_ROWS;
  return { top: (track - height) * gmClampScroll(scroll, count) / max, height };
}

/** 一个参数怎么输入：打字（含可从清单挑的）、选项、宠物 */
function argMode(kind: string): "text" | "opt" | "pet" {
  if (kind.startsWith("opt:")) return "opt";
  return kind === "pet" ? "pet" : "text";
}

export class GmWindow {
  open = false;
  items: GmItem[] = [];
  private group = "";
  private sel = 0;                         // items 的下标
  private boxes: (InputBox | null)[] = []; // 每个参数一个；选项与宠物没有输入框
  private vals: string[] = [];             // 选项与宠物的值
  private optPage: Record<number, number> = {}; // 选项太多时（/town2 的村庄）每个参数翻到第几页
  private lists = new Map<string, GmEntry[]>();
  private picker: { arg: number; kind: string; page: number; search: InputBox; filter: string } | null = null;
  // 清单的详情（GmDetail）：kind:id → 图与文字；hover 是最后停着的那一项
  private details = new Map<string, S2CGmDetail | null>();
  private hover: { kind: string; id: number } | null = null;
  // 执行记录（"记录"分页）：时间、种类（cmd 送出的指令 / reply 服务端的回应 / note 客户端的提示）、文字；存 localStorage
  private history: { at: string; kind: "cmd" | "reply" | "note"; text: string }[] = [];
  private histPage = -1;           // -1 是最后一页
  // "玩家"分页：在线玩家清单（GmList "player"），选一个看详情、对他下指令；三个输入框（禁言分钟、道具编号与个数、密码 / 安全码）放在 boxes 里
  private listScroll = 0; // 左清單第一個可見項（group 內序號）
  private drag: { startY: number; startScroll: number; candidate: number; moved: boolean } | null = null;
  private giftData: S2CGmGiftList | null = null;
  private giftFilter = "all";
  private giftItem = 0;
  private giftItemName = "（不送道具）";
  private giftMsg = "";
  private pSel = -1;
  private pPage = 0;
  private host: GmHost;

  constructor(host: GmHost) {
    this.host = host;
    try { this.history = JSON.parse(localStorage.getItem(HIST_KEY) ?? "[]"); } catch { this.history = []; }
    if (!Array.isArray(this.history)) this.history = [];
  }


  /** 有选单才是 GM */
  get enabled() { return this.items.length > 0; }

  setMenu(items: GmItem[]) {
    this.items = items;
    if (this.sel >= items.length) this.sel = 0;
    this.group = items[this.sel]?.group ?? "";
  }

  /** 服务端回来的详情（GmDetail） */
  setDetail(m: S2CGmDetail) { this.details.set(`${m.kind}:${m.id}`, m); }

  /** 服务端回来的清单（GmList） */
  setList(kind: string, entries: GmEntry[]) { this.lists.set(kind, entries); }
  setGiftList(m: S2CGmGiftList) { this.giftData = m; if (m.message) this.giftMsg = m.message; }

  show() { if (this.enabled) { this.open = true; this.pick(this.sel); } }

  close() { this.open = false; this.closePicker(); this.removeBoxes(); this.showOthers(); }

  // 别的窗口的 DOM 输入框（道具窗口的石币、邮件、家族……）开着 GM 窗口时藏起来，关掉再放回来
  private hidden = new Set<InputBox>();
  private hideOthers() {
    const mine = new Set<InputBox>([...this.boxes.filter((b): b is InputBox => b !== null), ...(this.picker ? [this.picker.search] : [])]);
    for (const b of InputBox.live) if (!mine.has(b) && !this.hidden.has(b)) { b.el.style.visibility = "hidden"; this.hidden.add(b); }
  }
  private showOthers() { for (const b of this.hidden) b.el.style.visibility = ""; this.hidden.clear(); }

  /** 离开地图画面：拿掉 DOM 输入框（回来时 frame 重建） */
  leave() { this.closePicker(); this.removeBoxes(); this.showOthers(); }


  /** 服务端的回应（禮包碼明文行不存記錄：明文只在聊天欄出現一次，不落 localStorage） */
  reply(text: string) { if (!text.startsWith("【禮包碼】")) this.addLog(text, "reply"); }

  private addLog(text: string, kind: "cmd" | "reply" | "note") {
    // 结果不再列在指令页（在聊天栏与"记录"分页）
    const d = new Date(), p = (n: number) => String(n).padStart(2, "0");
    this.history.push({ at: `${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`, kind, text });
    while (this.history.length > HIST_MAX) this.history.shift();
    this.histPage = -1;
    try { localStorage.setItem(HIST_KEY, JSON.stringify(this.history)); } catch { /* 存不了就算了 */ }
  }

  private removeBoxes() { for (const b of this.boxes) b?.remove(); this.boxes = []; }

  /** 面板底加深色底：原版窗口圖半透明，喺光亮地圖上文字睇唔清 */
  private backdrop(x: number, y: number, w: number, h: number) {
    this.host.ui.box(x + 3, y + 3, x + w - 3, y + h - 3, "rgba(8,16,10,0.90)", true);
  }

  private origin(): [number, number] { return [(800 - W * 64) / 2, (600 - H * 48) / 2]; }

  private groups(): string[] { return [...new Set(this.items.map((i) => i.group)), GIFT_TAB, PLAYERS_TAB, HIST_TAB]; }

  private input(x: number, y: number, w: number, onEnter: () => void): InputBox {
    const b = new InputBox(this.host.canvas, x, y, w, 16, { maxLength: 100 });
    // 打字时不要触发游戏的快捷键（回车开聊天、Ctrl+字母开窗口）
    b.el.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "Enter") onEnter();
      if (e.key === "Escape") { if (this.picker) this.closePicker(); else this.close(); }
    });
    return b;
  }

  /** 选一条指令：照参数建输入框，填上预设值 */
  private pick(i: number) {
    this.closePicker();
    this.removeBoxes();
    this.sel = i;
    const it = this.items[i];
    if (it) {
      const groupItems = this.items.filter((m) => m.group === it.group);
      this.listScroll = gmEnsureVisible(this.listScroll, groupItems.indexOf(it), groupItems.length);
    }
    if (!it) return;
    this.group = it.group;
    const [x, y] = this.origin(), [floor, gx, gy] = this.host.place(), st = this.host.status();
    const attr = (k: number) => String(Math.round((st?.attrs[k] ?? 0) / 10));
    const subst: Record<string, string> = {
      $floor: String(floor), $x: String(gx), $y: String(gy), $level: String(st?.level ?? 1),
      $vit: String(st?.vital ?? 0), $str: String(st?.str ?? 0), $tgh: String(st?.tgh ?? 0), $dex: String(st?.dex ?? 0),
      $earth: attr(0), $water: attr(1), $fire: attr(2), $wind: attr(3),
    };
    this.vals = [];
    this.optPage = {};
    (it.args ?? []).forEach((_, k) => {
      const kind = it.kinds?.[k] ?? "", d = it.defaults?.[k] ?? "", v = subst[d] ?? d;
      if (argMode(kind) === "text") {
        const b = this.input(x + 250, this.argY(k) , kind ? 110 : 280, () => this.run());
        b.value = v;
        this.boxes.push(b);
        this.vals.push("");
      } else {
        this.boxes.push(null);
        this.vals.push(argMode(kind) === "pet" ? String(this.host.pets()[0]?.slot ?? "") : v);
      }
    });
    setTimeout(() => this.boxes.find((b) => b)?.focus(), 0);
  }

  /** 第 k 个参数那一行的 y（宠物、选项可能折成两行，按上面的参数推下来） */
  private argY(k: number): number {
    const [, y] = this.origin(), it = this.items[this.sel];
    let ay = y + 150;
    for (let j = 0; j < k; j++) ay += this.argRows(it?.kinds?.[j] ?? "") * 30;
    return ay;
  }

  private argRows(kind: string): number {
    const lines = this.optLines(kind);
    if (lines.length === 0) return 1; // 打字的参数（/warp 的楼层 x y）一行一个
    return Math.min(lines.length, OPT_ROWS) + (lines.length > OPT_ROWS ? 1 : 0); // 超过 OPT_ROWS 行就分页，多一行放翻页
  }

  /** 把选项排成每行最宽 290 像素的几行（每项宽 = 文字 + 14） */
  private optLines(kind: string): [string, string][][] {
    const lines: [string, string][][] = [[]];
    let w = 0;
    for (const o of this.options(kind)) {
      const lw = measure(o[1]) + 14;
      if (w + lw > 290 && lines[lines.length - 1].length) { lines.push([]); w = 0; }
      lines[lines.length - 1].push(o); w += lw;
    }
    return lines[0].length ? lines : [];
  }

  /** 选项（[值, 显示]）：opt: 的固定选项，或自己的宠物 */
  private options(kind: string): [string, string][] {
    if (kind.startsWith("opt:")) return kind.slice(4).split("|").map((o) => [o, o]);
    if (kind === "pet") return this.host.pets().map((p) => [String(p.slot), `${p.slot + 1}.${p.freeName || p.name}(${p.level})`]);
    return [];
  }

  private run() {
    const it = this.items[this.sel];
    if (!it) return;
    const args = (it.args ?? []).map((_, k) => (this.boxes[k]?.value ?? this.vals[k] ?? "").trim());
    while (args.length && args[args.length - 1] === "") args.pop();
    if (args.includes("")) { this.addLog(`${it.name}：参数还没填完`, "note"); return; }
    const text = [it.cmd, ...args].join(" ");
    this.addLog(text, "cmd");
    this.host.send(text);
  }

  // ---------------- 清单（道具 / 敌人 / 玩家） ----------------

  private openPicker(arg: number, kind: string) {
    this.closePicker();
    if (!this.lists.has(kind) || kind === "player") { this.lists.delete(kind); this.host.list(kind); }
    for (const b of this.boxes) if (b) b.el.style.display = "none"; // DOM 输入框会盖在清单上
    const [x, y] = this.origin();
    const search = this.input(x + 8 + 90, y + 66 + 44, 196, () => {});
    search.el.addEventListener("input", () => { if (this.picker) { this.picker.filter = search.value.trim(); this.picker.page = 0; } });
    this.picker = { arg, kind, page: 0, search, filter: "" };
    this.hover = null;
    setTimeout(() => search.focus(), 0);
  }

  private closePicker() {
    if (!this.picker) return;
    this.picker.search.remove();
    this.picker = null;
    for (const b of this.boxes) if (b) b.el.style.display = "";
  }

  private pickerFrame(x: number, y: number) {
    const ui = this.host.ui, p = this.picker!;
    // 在分页那一排下面（y + 66）靠左开一个 5×7 的清单窗口（盖住指令列表），右边 4×7 是滑鼠停着那一项的详情
    const px = x + 8, py = y + 66, pw = 5 * 64;
    this.backdrop(px, py, 5 * 64, 7 * 48); ui.window(px, py, 5, 7, "gm-pick");
    ui.text(px + 24, py + 20, PICK_TITLE[p.kind] ?? "选择", FONT.YELLOW);
    ui.text(px + 24, py + 46, "搜寻", FONT.WHITE);
    ui.box(px + 86, py + 41, px + 294, py + 63, "rgba(0,0,0,0.45)", true);
    ui.box(px + 86, py + 41, px + 294, py + 63, "rgba(255,255,255,0.35)", false);
    const all = this.lists.get(p.kind);
    if (!all) { ui.text(px + 24, py + 80, "读取中…", FONT.GRAY); }
    else {
      const f = p.filter.toLowerCase();
      const hit = f ? all.filter((e) => e.name.toLowerCase().includes(f) || String(e.id).startsWith(f)) : all;
      const pages = Math.max(1, Math.ceil(hit.length / PICK_ROWS));
      p.page = Math.min(p.page, pages - 1);
      hit.slice(p.page * PICK_ROWS, (p.page + 1) * PICK_ROWS).forEach((e, i) => {
        const ry = py + 78 + i * ROW, id = `gm-pk${i}`;
        const label = p.kind === "player" ? e.name : `${e.id}  ${e.name}`;
        if (ui.text(px + 24, ry, label, FONT.WHITE, id)) {
          if (p.arg === -1) { this.giftItem = e.id; this.giftItemName = `${e.id} ${e.name}`; }
          const b = this.boxes[p.arg];
          if (b) b.value = p.kind === "player" ? e.name : String(e.id);
          this.closePicker();
          return;
        }
        // 说明放不下就截短，不超出窗口
        const ix = px + 24 + Math.max(150, measure(label) + 12);
        let info = e.info;
        while (info && measure(info) > px + pw - 24 - ix) info = info.length > 2 ? info.slice(0, -2) + "…" : "";
        ui.text(ix, ry, info, FONT.GRAY);
        if (ui.hovered(id)) {
          ui.bottomLine = `${e.name}　${e.info}`;
          const key = `${p.kind}:${e.id}`;
          this.hover = { kind: p.kind, id: e.id };
          if (!this.details.has(key)) { this.details.set(key, null); this.host.detail(p.kind, e.id); }
        }
      });
      if (!this.picker) return;
      const by = py + 78 + PICK_ROWS * ROW + 6;
      ui.text(px + 24, by, `${hit.length} 项 ${p.page + 1}/${pages} 页`, FONT.AQUA);
      if (p.page > 0 && ui.text(px + 170, by, "◀上一页", FONT.YELLOW, "gm-pk-prev")) p.page--;
      if (p.page < pages - 1 && ui.text(px + 238, by, "下一页▶", FONT.YELLOW, "gm-pk-next")) p.page++;
    }
    if (ui.text(px + pw - 64, py + 20, "取　消", FONT.AQUA, "gm-pk-close")) { this.closePicker(); return; }
    this.detailFrame(px + pw, py);
  }

  /** 详情窗口（4×7）：上面是图（道具的图、宠物与玩家的站立动画），下面是服务端给的几行字 */
  private detailFrame(dx: number, dy: number) {
    const ui = this.host.ui, h = this.hover, cx = dx + 128;
    this.backdrop(dx, dy, 4 * 64, 7 * 48); ui.window(dx, dy, 4, 7, "gm-detail");
    const d = h ? this.details.get(`${h.kind}:${h.id}`) : undefined;
    if (!h) { wrapBytes("滑鼠移到清单上的一项，这里显示它的图与详情。", 28).forEach((l, i) => ui.text(dx + 18, dy + 24 + i * 18, l, FONT.GRAY)); return; }
    if (!d) { ui.text(dx + 18, dy + 24, "读取中…", FONT.GRAY); return; }
    let ty = dy + 22;
    if (d.image > 0) {
      if (d.image >= 100000 && d.image < 140000) {
        // 动画（宠物、玩家）：站立动作循环播放，脚底对齐
        const id = d.image;
        ui.actor({ frameOf: (assets: Assets, now: number) => {
          const def = assets.anim(id), act = def && findAction(def, 1, ANIM.STAND);
          if (!act || act.frames.length === 0) return null;
          const fr = act.frames[Math.floor(now / (Math.max(1, act.ticks) * 1000 / 60)) % act.frames.length];
          return fr[0] < 0 ? null : [fr[0], fr[1], fr[2]];
        } }, cx, dy + 100, performance.now(), false);
        ty = dy + 108;
      } else {
        ui.image(d.image, cx, dy + 50); // 道具的图（地图图号，画在中心）
        ty = dy + 84;
      }
    }
    const lines: [string, string][] = [];
    d.lines.forEach((l, i) => wrapBytes(l, 30).forEach((w) => lines.push([w, i === 0 ? FONT.YELLOW : FONT.WHITE])));
    const rows = Math.floor((dy + 7 * 48 - 14 - ty) / 17);
    lines.slice(0, rows).forEach(([l, c], i) => ui.text(dx + 18, ty + i * 17, l, c));
    if (lines.length > rows) ui.text(dx + 4 * 64 - 30, dy + 7 * 48 - 28, "…", FONT.YELLOW);

  }

  // ---------------- 每帧 ----------------

  frame(rects: [number, number, number, number][], esc: boolean) {
    if (!this.open) return;
    if (esc) { if (this.picker) this.closePicker(); else { this.close(); return; } }
    const ui = this.host.ui, [x, y] = this.origin();
    const it = this.items[this.sel], hist = this.group === HIST_TAB, players = this.group === PLAYERS_TAB, gift = this.group === GIFT_TAB;
    if (!hist && !players && !gift && this.boxes.length === 0 && (it?.args?.length ?? 0) > 0) this.pick(this.sel);
    this.hideOthers();
    this.backdrop(x, y, W * 64, H * 48); ui.window(x, y, W, H, "gm-wnd");
    rects.push([x, y, x + W * 64, y + H * 48]);
    ui.text(x + W * 32 - 28, y + 16, "GM 指令", FONT.YELLOW);
    // 分页
    let tx = x + 28;
    for (const g of this.groups()) {
      const on = g === this.group;
      if (ui.text(tx, y + 44, g, on ? FONT.YELLOW : FONT.AQUA, `gm-g-${g}`) && !on) {
        if (g === HIST_TAB) { this.closePicker(); this.removeBoxes(); this.group = g; this.histPage = -1; }
        else if (g === GIFT_TAB) this.openGift();
        else if (g === PLAYERS_TAB) this.openPlayers();
        else this.pick(this.items.findIndex((m) => m.group === g));
        return;
      }
      if (on) ui.box(tx - 4, y + 60, tx + measure(g) + 4, y + 62, "#ffd84a", true);
      tx += measure(g) + 24;
    }
    ui.box(x + 24, y + 66, x + W * 64 - 24, y + 67, "rgba(255,255,255,0.25)", true);
    if (hist) { this.historyFrame(x, y); return; }
    if (players) { this.playersFrame(x, y); return; }
    if (gift) { this.giftFrame(x, y); if (this.picker) this.pickerFrame(x, y); return; }
    // 这一页的指令：可視區內捲動（清單開着時被清單窗口蓋住，不畫）
    if (!this.picker) this.listFrame(x, y);
    ui.box(x + 150, y + 76, x + 151, y + H * 48 - 24, "rgba(255,255,255,0.25)", true);
    if (it && !this.picker) { // 清单开着时右边让给清单（窗口是半透明的，叠着看不清）
      const rx = x + 170;
      ui.text(rx, y + 80, `${it.name}　${it.cmd}`, FONT.YELLOW);
      wrapBytes(it.hint || "", 52).slice(0, 2).forEach((l, k) => ui.text(rx, y + 104 + k * 20, l, FONT.AQUA));
      (it.args ?? []).forEach((a, k) => this.argRow(it, k, a, rx, x));
      const ry = this.argY(it.args?.length ?? 0) + 6;
      if (ui.text(rx, ry, "【 执  行 】", FONT.GREEN, "gm-run")) this.run();
      ui.text(rx + 120, ry, "结果写在聊天栏与\"记录\"分页", FONT.GRAY);
    }
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "关　闭", FONT.AQUA, "gm-close")) this.close();
    if (this.picker) this.pickerFrame(x, y);
  }

  /** 左邊指令清單：只畫可視行，滾輪/觸控拖拽/捲軸/方向鍵捲動，選中項保持可見 */
  private listFrame(x: number, y: number) {
    const ui = this.host.ui;
    const groupItems = this.items.map((m, i) => ({ m, i })).filter(({ m }) => m.group === this.group);
    const count = groupItems.length;
    const selPos = groupItems.findIndex(({ i }) => i === this.sel);
    this.listScroll = gmClampScroll(this.listScroll, count);
    const ax = x + ui.originX; // 真座標（滑鼠座標系）
    const inList = ui.mouse.x >= ax + 16 && ui.mouse.x < ax + 150 && ui.mouse.y >= y + GM_LIST_TOP - 4 && ui.mouse.y < y + GM_LIST_BOTTOM;
    if (inList && this.host.wheel() !== 0) this.listScroll = gmClampScroll(this.listScroll + this.host.wheel() * 3, count);
    // 方向鍵導航（打字中唔搶：有輸入框 focus 時跳過）
    const typing = document.activeElement?.tagName === "INPUT";
    if (!typing && selPos >= 0 && (this.host.key("ArrowDown") || this.host.key("ArrowUp"))) {
      const next = Math.max(0, Math.min(count - 1, selPos + (this.host.key("ArrowDown") ? 1 : -1)));
      if (next !== selPos) { this.pick(groupItems[next].i); return; }
    }
    groupItems.slice(this.listScroll, this.listScroll + GM_LIST_ROWS).forEach(({ m, i }, row) => {
      const ly = y + GM_LIST_TOP + row * ROW;
      if (i === this.sel) ui.box(x + 20, ly - 3, x + 136, ly + 17, "rgba(255,216,74,0.18)", true);
      ui.text(x + 28, ly, m.name, i === this.sel ? FONT.YELLOW : FONT.WHITE, `gm-i${i}`);
      if (ui.hovered(`gm-i${i}`)) ui.bottomLine = `${m.cmd} ${(m.args ?? []).join(" ")}`;
    });
    // 拖拽熱區蓋住清單（最上層）：按下記錄、拖動捲動、放開冇拖先當點選
    ui.hitBox(x + 16, y + GM_LIST_TOP - 4, x + 150, y + GM_LIST_BOTTOM, "gm-list", false);
    if (ui.clicked("gm-list")) {
      const row = Math.floor((ui.mouse.y - (y + GM_LIST_TOP)) / ROW);
      const cand = groupItems[this.listScroll + row]?.i ?? -1;
      this.drag = { startY: ui.mouse.y, startScroll: this.listScroll, candidate: cand, moved: false };
    }
    if (this.drag) {
      if (ui.mouse.down) {
        const dy = ui.mouse.y - this.drag.startY;
        if (Math.abs(dy) > 6) this.drag.moved = true;
        if (this.drag.moved) this.listScroll = gmClampScroll(this.drag.startScroll - Math.round(dy / ROW), count);
      } else {
        const d = this.drag; this.drag = null;
        if (!d.moved && d.candidate >= 0 && d.candidate !== this.sel) { this.pick(d.candidate); return; }
      }
    }
    if (count > GM_LIST_ROWS) { // 捲軸軌 + 拇指 + 上下箭咀
      const tx = x + 140, top = y + GM_LIST_TOP, bottom = y + GM_LIST_BOTTOM;
      ui.box(tx, top, tx + 5, bottom, "rgba(255,255,255,0.15)", true);
      const th = gmThumb(count, this.listScroll);
      ui.box(tx, top + th.top, tx + 5, top + th.top + th.height, "#c8a060", true);
      if (this.listScroll > 0 && ui.text(x + 132, top - 20, "▲", FONT.YELLOW, "gm-list-up")) this.listScroll = gmClampScroll(this.listScroll - 1, count);
      if (this.listScroll < count - GM_LIST_ROWS && ui.text(x + 132, bottom + 2, "▼", FONT.YELLOW, "gm-list-down")) this.listScroll = gmClampScroll(this.listScroll + 1, count);
    }
  }


  // ---------------- "禮包碼"分页 ----------------

  private giftReq(cmd: string, page = this.giftData?.page ?? 0, batch = "") {
    this.host.gift({ cmd, page, filter: this.giftFilter, batch, count: 0, days: 0, gold: 0, item: 0, itemCount: 0, maxUses: 0 });
  }

  private openGift() {
    this.closePicker();
    this.removeBoxes();
    this.group = GIFT_TAB;
    this.giftData = null;
    const [x, y] = this.origin();
    const mk = (bx: number, by: number, w: number, v: string) => { const b = this.input(bx, by, w, () => {}); b.value = v; return b; };
    // boxes: 批次 數量 天數 石幣 每碼次數 道具數量 搜尋批次
    this.boxes = [
      mk(x + 76, y + 104, 104, "launch"), mk(x + 252, y + 104, 44, "10"), mk(x + 372, y + 104, 44, "30"),
      mk(x + 76, y + 134, 104, "5000"), mk(x + 252, y + 134, 44, "1"), mk(x + 372, y + 134, 44, "1"),
      mk(x + 452, y + 194, 92, ""),
    ];
    if (!this.lists.has("item")) this.host.list("item");
    this.giftReq("list", 0);
  }

  private copyText(text: string, batch: string) {
    const done = () => { this.giftMsg = "已複製到剪貼簿"; this.giftReq("copy", this.giftData?.page ?? 0, batch); };
    const fallback = () => {
      const ta = document.createElement("textarea");
      ta.value = text; ta.style.position = "fixed"; ta.style.opacity = "0";
      document.body.append(ta); ta.select();
      try { document.execCommand("copy"); done(); } catch { this.giftMsg = "複製失敗，請手動抄下"; }
      ta.remove();
    };
    if (navigator.clipboard?.writeText) navigator.clipboard.writeText(text).then(done, fallback);
    else fallback();
  }

  private giftFrame(x: number, y: number) {
    const ui = this.host.ui, d = this.giftData;
    ui.text(x + 28, y + 80, "建立禮包碼", FONT.YELLOW);
    const lab = (lx: number, ly: number, t: string, bx: number, w: number) => {
      ui.text(lx, ly, t, FONT.WHITE);
      ui.box(bx - 4, ly - 3, bx + w + 4, ly + 17, "rgba(0,0,0,0.45)", true);
      ui.box(bx - 4, ly - 3, bx + w + 4, ly + 17, "rgba(255,255,255,0.35)", false);
    };
    lab(x + 28, y + 104, "批次", x + 76, 104); lab(x + 196, y + 104, "數量", x + 252, 44); lab(x + 316, y + 104, "天數", x + 372, 44);
    lab(x + 28, y + 134, "石幣", x + 76, 104); lab(x + 196, y + 134, "每碼次", x + 252, 44); lab(x + 316, y + 134, "道具數", x + 372, 44);
    ui.text(x + 28, y + 164, "道具", FONT.WHITE);
    if (!this.picker && ui.text(x + 76, y + 164, `【${this.giftItemName.length > 16 ? this.giftItemName.slice(0, 16) + "…" : this.giftItemName} ▾】`, FONT.AQUA, "gm-gift-item")) this.openPicker(-1, "item");
    if (this.giftItem > 0 && ui.text(x + 360, y + 164, "清除道具", FONT.GRAY, "gm-gift-item-clear")) { this.giftItem = 0; this.giftItemName = "（不送道具）"; }
    if (ui.text(x + 452, y + 164, "【 建立 】", FONT.GREEN, "gm-gift-create")) {
      const n = (i: number) => parseInt(this.boxes[i]?.value ?? "0", 10) || 0;
      this.host.gift({ cmd: "create", page: 0, filter: "all", batch: (this.boxes[0]?.value ?? "").trim(),
        count: n(1), days: n(2), gold: n(3), item: this.giftItem, itemCount: n(5), maxUses: n(4) });
      this.giftFilter = "all";
    }
    // 篩選 + 搜尋 + 複製本頁
    const filters: [string, string][] = [["all", "全部"], ["active", "可用"], ["used", "已兌完"], ["expired", "已過期"], ["disabled", "已停用"]];
    let fx = x + 28;
    for (const [v, t] of filters) {
      if (ui.text(fx, y + 194, t, this.giftFilter === v ? FONT.YELLOW : FONT.AQUA, `gm-gift-f-${v}`)) { this.giftFilter = v; this.giftReq("list", 0); }
      fx += measure(t) + 16;
    }
    if (ui.text(x + 386, y + 194, "搜尋", FONT.GREEN, "gm-gift-search")) {
      const q = (this.boxes[6]?.value ?? "").trim();
      this.giftFilter = q || "all"; this.giftReq("list", 0);
    }
    ui.box(x + 448, y + 191, x + 548, y + 211, "rgba(255,255,255,0.35)", false);
    if (!d) { ui.text(x + 28, y + 224, "讀取中…", FONT.GRAY); }
    else {
      d.entries.forEach((e, i) => {
        const ry = y + 224 + i * 20;
        const hasCode = !e.code.startsWith("（");
        ui.text(x + 28, ry, e.code, hasCode ? FONT.WHITE : FONT.GRAY);
        if (hasCode && ui.text(x + 252, ry, "複製", FONT.GREEN, `gm-gift-copy${i}`)) this.copyText(e.code, e.batch);
        const meta = `${e.batch} ${e.status} ${e.uses}/${e.maxUses || "∞"} ${e.expires} ${e.reward}`;
        let metaT = meta;
        while (metaT && measure(metaT) > 248) metaT = metaT.slice(0, -2) + "…";
        ui.text(x + 300, ry, metaT, FONT.GRAY);
        if (ui.hovered(`gm-gift-copy${i}`)) ui.bottomLine = `${e.code}　${e.batch}　${e.reward}　建立 ${e.created}　到期 ${e.expires}`;
      });
      const by = y + 224 + 12 * 20 + 4;
      ui.text(x + 28, by, `共 ${d.total} 個　第 ${d.page + 1} / ${d.pages} 頁`, FONT.AQUA);
      if (d.page > 0 && ui.text(x + 220, by, "◀上一頁", FONT.YELLOW, "gm-gift-prev")) this.giftReq("list", d.page - 1);
      if (d.page < d.pages - 1 && ui.text(x + 300, by, "下一頁▶", FONT.YELLOW, "gm-gift-next")) this.giftReq("list", d.page + 1);
      const codes = d.entries.filter((e) => !e.code.startsWith("（")).map((e) => e.code);
      if (codes.length && ui.text(x + 400, by, "複製本頁全部", FONT.GREEN, "gm-gift-copyall")) this.copyText(codes.join("\n"), "page");
      if (ui.text(x + 520, by, "刷新", FONT.YELLOW, "gm-gift-refresh")) this.giftReq("list", d.page);
    }
    if (this.giftMsg) ui.text(x + 28, y + H * 48 - 36, this.giftMsg, FONT.GREEN);
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "關　閉", FONT.AQUA, "gm-close")) this.close();
  }

  // ---------------- "玩家"分页 ----------------

  /** 切到"玩家"分页：向服务端要在线玩家清单，建三个输入框 */
  private openPlayers() {
    this.closePicker();
    this.removeBoxes();
    this.group = PLAYERS_TAB;
    this.pPage = 0;
    this.lists.delete("player");
    this.host.list("player");
    const [x, y] = this.origin(), rx = x + 318;
    const run = () => {};
    const mins = this.input(rx + 54, y + 300, 50, run); mins.value = "10";
    const item = this.input(rx + 70, y + 330, 120, run); item.value = "";
    const pw = this.input(rx + 70, y + 360, 160, run); pw.value = "";
    this.boxes = [mins, item, pw];
  }

  private playerCmd(text: string) { this.addLog(text, "cmd"); this.host.send(text); }

  /** 左边是在线玩家（名字、等级、位置），右边是选中那个人的详情与管理按钮 */
  private playersFrame(x: number, y: number) {
    const ui = this.host.ui, all = this.lists.get("player"), rx = x + 318;
    ui.text(x + 28, y + 80, "在线玩家", FONT.AQUA);
    if (ui.text(x + 120, y + 80, "刷新", FONT.YELLOW, "gm-p-refresh")) { this.lists.delete("player"); this.host.list("player"); }
    if (!all) ui.text(x + 28, y + 104, "读取中…", FONT.GRAY);
    else {
      const pages = Math.max(1, Math.ceil(all.length / PLAYER_ROWS));
      this.pPage = Math.min(this.pPage, pages - 1);
      all.slice(this.pPage * PLAYER_ROWS, (this.pPage + 1) * PLAYER_ROWS).forEach((e, i) => {
        const ry = y + 104 + i * 20, on = e.id === this.pSel, id = `gm-p${i}`;
        if (ui.hitBox(x + 24, ry - 2, x + 296, ry + 17, id, false)) ui.box(x + 24, ry - 2, x + 296, ry + 17, "rgba(255,255,255,0.08)", true);
        if (on) ui.box(x + 24, ry - 2, x + 296, ry + 17, "rgba(255,216,74,0.2)", true);
        ui.text(x + 28, ry, e.name, on ? FONT.YELLOW : FONT.WHITE);
        ui.text(x + 130, ry, e.info, FONT.GRAY);
        if (ui.clicked(id)) { this.pSel = e.id; this.hover = { kind: "player", id: e.id }; if (!this.details.has(`player:${e.id}`)) { this.details.set(`player:${e.id}`, null); this.host.detail("player", e.id); } }
      });
      const by = y + 104 + PLAYER_ROWS * 20 + 4;
      ui.text(x + 28, by, `${all.length} 人　第 ${this.pPage + 1} / ${pages} 页`, FONT.AQUA);
      if (this.pPage > 0 && ui.text(x + 180, by, "◀", FONT.YELLOW, "gm-p-prev")) this.pPage--;
      if (this.pPage < pages - 1 && ui.text(x + 210, by, "▶", FONT.YELLOW, "gm-p-next")) this.pPage++;
    }
    ui.box(x + 304, y + 76, x + 305, y + H * 48 - 24, "rgba(255,255,255,0.25)", true);
    const sel = all?.find((e) => e.id === this.pSel);
    if (!sel) { ui.text(rx, y + 80, "点左边的玩家。", FONT.GRAY); for (const b of this.boxes) if (b) b.el.style.display = "none"; }
    else {
      for (const b of this.boxes) if (b) b.el.style.display = "";
      const d = this.details.get(`player:${sel.id}`);
      ui.text(rx, y + 80, sel.name, FONT.YELLOW);
      if (ui.text(rx + 200, y + 80, "重读", FONT.GREEN, "gm-p-reload")) { this.details.delete(`player:${sel.id}`); this.details.set(`player:${sel.id}`, null); this.host.detail("player", sel.id); }
      const lines: string[] = [];
      (d?.lines ?? ["读取中…"]).forEach((l) => wrapBytes(l, 32).forEach((w) => lines.push(w)));
      lines.slice(0, 7).forEach((l, i) => ui.text(rx, y + 102 + i * 17, l, FONT.WHITE));
      const n = sel.name;
      const btn = (bx: number, by: number, label: string, id: string, color = FONT.GREEN) => ui.text(bx, by, label, color, `gm-pb-${id}`);
      let by = y + 232;
      if (btn(rx, by, "查看", "look")) this.playerCmd(`/look ${n}`);
      if (btn(rx + 50, by, "去找", "goto")) this.playerCmd(`/goto ${n}`);
      if (btn(rx + 100, by, "叫来", "call")) this.playerCmd(`/call ${n}`);
      if (btn(rx + 150, by, "踢下线", "kick", FONT.RED)) this.playerCmd(`/kick ${n}`);
      by += 30; // y + 262
      ui.text(rx, by + 38, "禁言", FONT.WHITE); // 输入框在 y + 300
      ui.box(rx + 50, by + 35, rx + 108, by + 55, "rgba(255,255,255,0.35)", false);
      ui.text(rx + 112, by + 38, "分钟", FONT.WHITE);
      if (btn(rx + 150, by + 38, "执行", "mute")) this.playerCmd(`/mute ${n} ${this.boxes[0]?.value.trim() || "10"}`);
      if (btn(rx + 196, by + 38, "解除", "unmute")) this.playerCmd(`/mute ${n} 0`);
      ui.text(rx, by + 68, "给道具", FONT.WHITE); // y + 330
      ui.box(rx + 66, by + 65, rx + 194, by + 85, "rgba(255,255,255,0.35)", false);
      if (btn(rx + 200, by + 68, "执行", "give")) { const v = (this.boxes[1]?.value ?? "").trim(); if (v) this.playerCmd(`/give ${n} ${v}`); else this.addLog("给道具：先填\"编号 个数\"", "note"); }
      ui.text(rx, by + 98, "新密码", FONT.WHITE); // y + 360
      ui.box(rx + 66, by + 95, rx + 234, by + 115, "rgba(255,255,255,0.35)", false);
      if (btn(rx, by + 124, "改密码", "setpw")) { const v = this.boxes[2]?.value ?? ""; if (v.length >= 8) this.playerCmd(`/setpw ${n} ${v}`); else this.addLog("密码要 8 位以上", "note"); }
      if (btn(rx + 70, by + 124, "改安全码", "setsecret")) { const v = this.boxes[2]?.value ?? ""; if (v.length >= 4) this.playerCmd(`/setsecret ${n} ${v}`); else this.addLog("安全码要 4 位以上", "note"); }
      ui.text(rx, by + 148, "道具填\"编号 个数\"；密码框兼作安全码。", FONT.GRAY);
    }
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "关　闭", FONT.AQUA, "gm-close")) this.close();
  }

  /** "记录"分页：执行过的指令与回应，新的在下面，一页 HIST_ROWS 行；可以翻页、清除 */
  private historyFrame(x: number, y: number) {
    const ui = this.host.ui;
    const lines: [string, string, string][] = [];
    for (const h of this.history) {
      const color = h.kind === "cmd" ? FONT.YELLOW : h.kind === "note" ? FONT.RED : FONT.WHITE;
      wrapBytes(h.kind === "cmd" ? `> ${h.text}` : h.text, 54).forEach((l, i) => lines.push([i === 0 ? h.at : "", l, color]));
    }
    const pages = Math.max(1, Math.ceil(lines.length / HIST_ROWS));
    const page = this.histPage < 0 ? pages - 1 : Math.min(this.histPage, pages - 1);
    if (lines.length === 0) ui.text(x + 40, y + 84, "还没有执行过指令。", FONT.GRAY);
    lines.slice(page * HIST_ROWS, (page + 1) * HIST_ROWS).forEach(([at, l, c], i) => {
      if (at) ui.text(x + 28, y + 80 + i * 20, at, FONT.GRAY);
      ui.text(x + 150, y + 80 + i * 20, l, c);
    });
    const by = y + 80 + HIST_ROWS * 20 + 6;
    ui.text(x + 28, by, `${this.history.length} 笔　第 ${page + 1} / ${pages} 页`, FONT.AQUA);
    if (page > 0 && ui.text(x + 250, by, "◀ 上一页", FONT.YELLOW, "gm-h-prev")) this.histPage = page - 1;
    if (page < pages - 1 && ui.text(x + 330, by, "下一页 ▶", FONT.YELLOW, "gm-h-next")) this.histPage = page + 1 >= pages - 1 ? -1 : page + 1;
    if (this.history.length && ui.text(x + 470, by, "清除记录", FONT.RED, "gm-h-clear")) {
      this.history = []; this.histPage = -1;

      try { localStorage.removeItem(HIST_KEY); } catch { /* */ }
    }
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "关　闭", FONT.AQUA, "gm-close")) this.close();
  }

  /** 一个参数：名称 + 输入框（可从清单挑的多一个"选择"与挑到的名字）、或一排可点的选项 */
  private argRow(it: GmItem, k: number, label: string, rx: number, x: number) {
    const ui = this.host.ui, kind = it.kinds?.[k] ?? "", by = this.argY(k);
    ui.text(rx, by, label, FONT.WHITE);
    if (argMode(kind) === "text") {
      const w = kind ? 110 : 280;
      ui.box(x + 246, by - 3, x + 254 + w, by + 17, "rgba(0,0,0,0.45)", true);
      ui.box(x + 246, by - 3, x + 254 + w, by + 17, "rgba(255,255,255,0.35)", false);
      if (!kind) return;
      if (!this.picker && ui.text(x + 372, by, "选择", FONT.GREEN, `gm-sel${k}`)) this.openPicker(k, kind);
      // 打的编号对得上清单时，显示名字
      const v = this.boxes[k]?.value.trim() ?? "", hit = this.lists.get(kind)?.find((e) => String(e.id) === v || e.name === v);
      if (hit && kind !== "player") ui.text(x + 412, by, hit.name.length > 9 ? hit.name.slice(0, 9) + "…" : hit.name, FONT.AQUA);
      return;
    }
    const lines = this.optLines(kind);
    if (lines.length === 0) { ui.text(x + 250, by, kind === "pet" ? "（没有宠物）" : "", FONT.GRAY); return; }
    const pages = Math.ceil(lines.length / OPT_ROWS), page = Math.min(pages - 1, this.optPage[k] ?? 0);
    lines.slice(page * OPT_ROWS, (page + 1) * OPT_ROWS).forEach((line, row) => {
      let ox = x + 250;
      const oy = by + row * 30;
      for (const [v, text] of line) {
        const w = measure(text) + 14, on = this.vals[k] === v;
        if (on) ui.box(ox - 3, oy - 3, ox + w - 9, oy + 17, "rgba(255,216,74,0.25)", true);
        if (ui.text(ox, oy, text, on ? FONT.YELLOW : FONT.WHITE, `gm-o${k}-${v}`)) this.vals[k] = v;
        ox += w;
      }
    });
    if (pages > 1) { // 翻页行：◀ 第 n / m 页 ▶（选中的在哪一页也写出来）
      const py = by + OPT_ROWS * 30, sel = lines.findIndex((l) => l.some(([v]) => v === this.vals[k]));
      if (page > 0 && ui.text(x + 250, py, "◀", FONT.YELLOW, `gm-op${k}-`)) this.optPage[k] = page - 1;
      ui.text(x + 280, py, `第 ${page + 1} / ${pages} 页` + (sel >= 0 && Math.floor(sel / OPT_ROWS) !== page ? `　（选的在第 ${Math.floor(sel / OPT_ROWS) + 1} 页）` : ""), FONT.GRAY);
      if (page < pages - 1 && ui.text(x + 250 + 270, py, "▶", FONT.YELLOW, `gm-op${k}+`)) this.optPage[k] = page + 1;
    }
  }
}
