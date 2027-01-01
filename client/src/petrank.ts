// 宠物排行榜（新功能，界面同文案原創）：按品种分榜，左邊品种清單可搜尋/捲動
// （遊戲資料冇「家族」分類，唔虛構——清單就係全部有宠物嘅品种），
// 右邊四榜（总战力/最高攻/最高防/最高敏）頭三名卡片 + 點選睇詳情
// （属性/抗性/加成/成長表）。全部數值由服務端計（petrank.go），呢度只畫同送請求。
// 排名用加成前原始值（唔計道具同排行加成）；总战力 = 血/4 + 攻 + 防 + 敏。

import type { PetRankEntry, PetRankSpecies, S2CPetRankBoard } from "./proto.gen.ts";
import { FONT, InputBox, measure, type Ui } from "./ui.ts";
import { viewOx } from "./viewport.ts";
import { toSimplified, toTraditional } from "./i18n.ts";

export interface PetRankHost {
  ui: Ui;
  canvas: HTMLCanvasElement;
  send(species: number): void;
  wheel(): number; // 本幀滾輪格數（正=向下），品种清單捲動用
}

export const PETRANK_BOARDS = ["total", "atk", "def", "agi"] as const;
export const PETRANK_BOARD_LABELS = ["总战力", "最高攻", "最高防", "最高敏"];

// 版面（800×600 座標）：窗口 704×528 置中；左品种欄、右榜單+詳情，互不重疊（測試驗幾何）
export const PETRANK_LAYOUT = {
  win: { x: 48, y: 36, w: 704, h: 528 },
  search: { x: 66, y: 84, w: 178, h: 26 },
  speciesList: { x: 66, y: 118, w: 178, h: 330 }, // 11 行 × 30
  note: { x: 66, y: 456, w: 178, h: 92 },
  tabs: { x: 262, y: 84, w: 472, h: 34 },
  cards: { x: 262, y: 126, w: 472, h: 186 },     // 3 張 × 58 + 間距
  detail: { x: 262, y: 320, w: 472, h: 228 },
};
export const PETRANK_ROW_H = 30;
export const PETRANK_VISIBLE_ROWS = Math.floor(PETRANK_LAYOUT.speciesList.h / PETRANK_ROW_H);

/** 品种搜尋：名字包含查詢（唔分大小寫）先顯示；空查詢全部 */
export function filterSpecies(list: PetRankSpecies[], query: string): PetRankSpecies[] {
  const q = query.trim().toLowerCase();
  if (!q) return list;
  const qs = toSimplified(q), qt = toTraditional(q);
  return list.filter((s) => {
    const name = s.name.toLowerCase();
    return name.includes(q) || toSimplified(name).includes(qs) || toTraditional(name).includes(qt);
  });
}

export function clampSpeciesScroll(scroll: number, count: number): number {
  return Math.max(0, Math.min(scroll, Math.max(0, count - PETRANK_VISIBLE_ROWS)));
}

/** 某一榜嘅 entries（照名次排） */
export function boardEntries(entries: PetRankEntry[], board: string): PetRankEntry[] {
  return entries.filter((e) => e.board === board).sort((a, b) => a.rank - b.rank);
}

/** 每級成長顯示：服務端 ×100 整數 → 兩位小數 */
export function fmtGrow(v: number): string {
  return (v / 100).toFixed(2);
}

/** 加成文字換行：先按「；」分段，再逐字量闊度折行，唔突穿詳情面板右邊 */
export function wrapBonus(text: string, maxWidth: number, widthOf: (s: string) => number = measure): string[] {
  const lines: string[] = [];
  let line = "";
  const push = () => { if (line) lines.push(line); line = ""; };
  for (const seg of text.split("；")) {
    const piece = line ? `；${seg}` : seg;
    if (widthOf(line + piece) <= maxWidth) { line += piece; continue; }
    push();
    // 單段本身太長就逐字折
    for (const ch of seg) {
      if (line && widthOf(line + ch) > maxWidth) push();
      line += ch;
    }
  }
  push();
  return lines.length ? lines : [""];
}

export class PetRankWindow {
  open = false;
  private enabled = true;
  private species: PetRankSpecies[] = [];
  private entries: PetRankEntry[] = [];
  private selected = 0;      // 而家睇緊嘅品种（服務端 selected 為準）
  private board = 0;         // 0 总战力 1 攻 2 防 3 敏
  private pick = 0;          // 詳情睇緊第幾名（0 起）
  private scroll = 0;
  private searchBox: InputBox | null = null;
  private query = "";
  private drag: { startY: number; startScroll: number; candidate: number; moved: boolean } | null = null;
  private wasDown = false;
  private host: PetRankHost;

  constructor(host: PetRankHost) { this.host = host; }

  toggle() {
    this.open = !this.open;
    if (this.open) this.host.send(this.selected);
    else this.removeBox();
  }

  close() { this.open = false; this.removeBox(); }
  leave() { this.close(); }

  /** 服務端送來嘅榜 */
  set(m: S2CPetRankBoard) {
    this.enabled = m.enabled;
    this.species = m.species ?? [];
    this.entries = m.entries ?? [];
    if (m.selected !== this.selected) { this.selected = m.selected; this.pick = 0; }
    this.scroll = clampSpeciesScroll(this.scroll, filterSpecies(this.species, this.query).length);
  }

  private removeBox() { this.searchBox?.remove(); this.searchBox = null; }

  private ensureBox() {
    const r = PETRANK_LAYOUT.search;
    if (!this.searchBox) {
      this.searchBox = new InputBox(this.host.canvas, r.x + 4, r.y + 3, r.w - 8, 20,
        { maxLength: 20, placeholder: "搜索品种" });
      this.searchBox.el.value = this.query;
      this.searchBox.el.addEventListener("keydown", (e) => { e.stopPropagation(); if (e.key === "Escape") this.close(); });
    } else this.searchBox.setRect(r.x + 4, r.y + 3, r.w - 8, 20);
  }

  private button(x: number, y: number, w: number, h: number, label: string, id: string, color = FONT.WHITE, active = false): boolean {
    const ui = this.host.ui;
    ui.box(x, y, x + w, y + h, active ? "rgba(120,90,30,0.75)" : "rgba(70,90,140,0.55)", true);
    ui.box(x, y, x + w, y + h, "rgba(255,255,255,0.35)", false);
    ui.text(x + Math.max(4, (w - measure(label)) / 2), y + (h - 14) / 2, label, color);
    ui.hitBox(x, y, x + w, y + h, id, false);
    if (ui.hovered(id)) ui.box(x, y, x + w, y + h, "rgba(255,255,0,0.25)", false);
    return ui.clicked(id);
  }

  frame(rects: [number, number, number, number][], esc: boolean) {
    if (!this.open) return;
    if (esc) { this.close(); return; }
    const ui = this.host.ui, L = PETRANK_LAYOUT;
    ui.window(L.win.x, L.win.y, 11, 11, "pr-wnd");
    rects.push([L.win.x, L.win.y, L.win.x + L.win.w, L.win.y + L.win.h]);
    ui.box(L.win.x + 14, L.win.y + 40, L.win.x + L.win.w - 14, L.win.y + L.win.h - 12, "rgba(0,0,0,0.45)", true);
    ui.text(L.win.x + 24, L.win.y + 14, "宠物排行榜", FONT.YELLOW, undefined, 16);
    if (this.button(L.win.x + L.win.w - 150, L.win.y + 8, 64, 30, "刷新", "pr-refresh", FONT.AQUA)) this.host.send(this.selected);
    if (this.button(L.win.x + L.win.w - 78, L.win.y + 8, 56, 30, "关闭", "pr-close", FONT.AQUA)) { this.close(); return; }

    if (!this.enabled) {
      ui.text(L.win.x + 24, L.win.y + 70, "宠物排行榜暂时关闭。", FONT.GRAY);
      return;
    }
    this.speciesPanel();
    this.boardPanel();
  }

  private speciesPanel() {
    const ui = this.host.ui, L = PETRANK_LAYOUT;
    this.ensureBox();
    if (this.searchBox && this.searchBox.el.value !== this.query) {
      this.query = this.searchBox.el.value;
      this.scroll = 0;
    }
    ui.box(L.search.x, L.search.y, L.search.x + L.search.w, L.search.y + L.search.h, "rgba(255,255,255,0.35)", false);
    const list = filterSpecies(this.species, this.query);
    this.scroll = clampSpeciesScroll(this.scroll, list.length);

    // 捲動：滾輪（滑鼠喺清單上）+ 拖拉（手機觸控同滑鼠都得；拖咗就唔當點選）
    const mx = ui.mouse.x - viewOx(), my = ui.mouse.y;
    const inList = mx >= L.speciesList.x && mx < L.speciesList.x + L.speciesList.w
      && my >= L.speciesList.y && my < L.speciesList.y + L.speciesList.h;
    if (inList && this.host.wheel() !== 0) {
      this.scroll = clampSpeciesScroll(this.scroll + this.host.wheel() * 3, list.length);
    }
    const down = ui.mouse.down;
    if (down && !this.wasDown && inList) {
      const row = Math.floor((my - L.speciesList.y) / PETRANK_ROW_H);
      this.drag = { startY: my, startScroll: this.scroll, candidate: this.scroll + row, moved: false };
    } else if (down && this.drag) {
      const dy = my - this.drag.startY;
      if (Math.abs(dy) > 6) this.drag.moved = true;
      if (this.drag.moved) {
        this.scroll = clampSpeciesScroll(this.drag.startScroll - Math.round(dy / PETRANK_ROW_H), list.length);
      }
    } else if (!down && this.wasDown && this.drag) {
      if (!this.drag.moved) {
        const s = list[this.drag.candidate];
        if (s && s.species !== this.selected) {
          this.selected = s.species;
          this.pick = 0;
          this.host.send(s.species);
        }
      }
      this.drag = null;
    }
    this.wasDown = down;

    ui.box(L.speciesList.x, L.speciesList.y, L.speciesList.x + L.speciesList.w,
      L.speciesList.y + L.speciesList.h, "rgba(255,255,255,0.18)", false);
    ui.hitBox(L.speciesList.x, L.speciesList.y, L.speciesList.x + L.speciesList.w,
      L.speciesList.y + L.speciesList.h, "pr-list", false);
    if (list.length === 0) {
      ui.text(L.speciesList.x + 8, L.speciesList.y + 8, this.species.length ? "没有这个品种" : "还没有宠物上榜", FONT.GRAY);
    }
    list.slice(this.scroll, this.scroll + PETRANK_VISIBLE_ROWS).forEach((s, i) => {
      const ry = L.speciesList.y + i * PETRANK_ROW_H;
      const active = s.species === this.selected;
      if (active) ui.box(L.speciesList.x + 2, ry + 2, L.speciesList.x + L.speciesList.w - 2, ry + PETRANK_ROW_H - 2, "rgba(120,90,30,0.65)", true);
      else if (i % 2 === 0) ui.box(L.speciesList.x + 2, ry + 2, L.speciesList.x + L.speciesList.w - 2, ry + PETRANK_ROW_H - 2, "rgba(255,255,255,0.05)", true);
      ui.textRaw(L.speciesList.x + 8, ry + 8, s.name, active ? FONT.YELLOW : FONT.WHITE);
      const cnt = `${s.count}只`;
      ui.text(L.speciesList.x + L.speciesList.w - 10 - measure(cnt), ry + 8, cnt, FONT.GRAY);
    });
    // 捲軸
    if (list.length > PETRANK_VISIBLE_ROWS) {
      const trackH = L.speciesList.h - 4;
      const thumbH = Math.max(24, trackH * PETRANK_VISIBLE_ROWS / list.length);
      const maxScroll = list.length - PETRANK_VISIBLE_ROWS;
      const thumbY = L.speciesList.y + 2 + (trackH - thumbH) * (maxScroll ? this.scroll / maxScroll : 0);
      ui.box(L.speciesList.x + L.speciesList.w - 6, thumbY, L.speciesList.x + L.speciesList.w - 2, thumbY + thumbH, "rgba(255,255,255,0.45)", true);
    }
    ui.text(L.note.x, L.note.y, "按品种分榜（资料无家族分类）", FONT.GRAY);
    ui.text(L.note.x, L.note.y + 20, "排名用加成前原始值", FONT.GRAY);
    ui.text(L.note.x, L.note.y + 40, "不计道具与排行加成", FONT.GRAY);
    ui.text(L.note.x, L.note.y + 60, "同账号每榜只计最高一只", FONT.GRAY);
  }

  private boardPanel() {
    const ui = this.host.ui, L = PETRANK_LAYOUT;
    const tabW = Math.floor(L.tabs.w / 4) - 6;
    PETRANK_BOARD_LABELS.forEach((label, k) => {
      if (this.button(L.tabs.x + k * (tabW + 8), L.tabs.y, tabW, L.tabs.h, label, `pr-tab${k}`,
        k === this.board ? FONT.YELLOW : FONT.AQUA, k === this.board)) {
        this.board = k;
        this.pick = 0;
      }
    });
    const entries = boardEntries(this.entries, PETRANK_BOARDS[this.board]);
    if (entries.length === 0) {
      ui.text(L.cards.x + 8, L.cards.y + 12, "这个品种还没有宠物上榜。", FONT.GRAY);
      return;
    }
    this.pick = Math.min(this.pick, entries.length - 1);
    entries.forEach((e, i) => {
      const cy = L.cards.y + i * 64, ch = 58;
      const active = i === this.pick;
      ui.box(L.cards.x, cy, L.cards.x + L.cards.w, cy + ch,
        active ? "rgba(120,90,30,0.55)" : "rgba(255,255,255,0.07)", true);
      ui.box(L.cards.x, cy, L.cards.x + L.cards.w, cy + ch, "rgba(255,255,255,0.30)", false);
      ui.hitBox(L.cards.x, cy, L.cards.x + L.cards.w, cy + ch, `pr-card${i}`, false);
      if (ui.clicked(`pr-card${i}`)) this.pick = i;
      // 名次徽章
      ui.box(L.cards.x + 8, cy + 10, L.cards.x + 52, cy + 48, i === 0 ? "rgba(200,160,40,0.85)" : "rgba(90,100,120,0.85)", true);
      ui.text(L.cards.x + 16, cy + 20, `第${e.rank}`, FONT.WHITE, undefined, 16);
      let cx = L.cards.x + 64;
      const petName = e.freeName || e.petName;
      ui.textRaw(cx, cy + 8, petName, FONT.YELLOW);
      cx += measure(petName) + 10;
      if (e.freeName) { ui.textRaw(cx, cy + 8, `(${e.petName})`, FONT.GRAY); cx += measure(`(${e.petName})`) + 10; }
      const meta = `Lv${e.level}${e.trans ? ` ${e.trans}转` : ""}`;
      ui.text(cx, cy + 8, meta, FONT.AQUA);
      cx = L.cards.x + 64;
      ui.text(cx, cy + 32, "主人", FONT.GRAY); cx += measure("主人") + 6;
      ui.textRaw(cx, cy + 32, e.ownerName, FONT.WHITE); cx += measure(e.ownerName) + 16;
      const stats = `血${e.hp} 攻${e.atk} 防${e.def} 敏${e.agi} 总战力${e.total}`;
      ui.text(cx, cy + 32, stats, FONT.WHITE);
    });
    this.detail(entries[this.pick]);
  }

  private detail(e: PetRankEntry) {
    const ui = this.host.ui, L = PETRANK_LAYOUT, x = L.detail.x, y = L.detail.y;
    ui.box(x, y, x + L.detail.w, y + L.detail.h, "rgba(255,255,255,0.05)", true);
    ui.box(x, y, x + L.detail.w, y + L.detail.h, "rgba(255,255,255,0.25)", false);
    let cy = y + 10;
    ui.text(x + 12, cy, "属性", FONT.AQUA);
    const attrs = ["地", "水", "火", "风"].map((n, i) => `${n}${e.attrs[i] ?? 0}`).join("　");
    ui.text(x + 64, cy, attrs, FONT.WHITE);
    cy += 22;
    ui.text(x + 12, cy, "抗性", FONT.AQUA);
    const resist = ["毒", "麻", "眠", "石", "醉", "乱"].map((n, i) => `${n}${e.resist[i] ?? 0}`).join("　");
    ui.text(x + 64, cy, resist, FONT.WHITE);
    ui.text(x + 64 + measure(resist) + 14, cy, "（五抗加成不含麻）", FONT.GRAY);
    cy += 22;
    ui.text(x + 12, cy, "加成", FONT.AQUA);
    // 加成可長達四段，折行入面板闊度（右邊留 20px），唔再突穿右邊
    for (const line of wrapBonus(e.bonus, L.detail.w - 64 - 20)) {
      ui.text(x + 64, cy, line, FONT.YELLOW);
      cy += 18;
    }
    cy += 6;
    // 成長表：欄 攻/防/敏/血，行 1级初值/每级成长/140级预测
    const cols = ["攻", "防", "敏", "血"];
    const colX = [x + 150, x + 230, x + 310, x + 390];
    cols.forEach((c, i) => ui.text(colX[i], cy, c, FONT.AQUA));
    cy += 20;
    const rows: [string, string[]][] = [
      ["1级初值", e.init.map(String)],
      ["每级成长", e.grow.map(fmtGrow)],
      ["140级预测", e.predict.map(String)],
    ];
    for (const [label, vals] of rows) {
      ui.text(x + 12, cy, label, FONT.GRAY);
      vals.forEach((v, i) => ui.text(colX[i], cy, v, FONT.WHITE));
      cy += 20;
    }
    cy += 4;
    ui.text(x + 12, cy, "总战力 = 血/4 + 攻 + 防 + 敏；点上面卡片看其他名次。", FONT.GRAY);
  }
}
