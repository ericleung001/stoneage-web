// 画面上方的按钮（field.cpp drawField / fieldProc，VER25_RELEASE）与"游戏设定"窗口（etcSwitch，Ctrl+Q）。
//   左上：底图 CG_FIELD_MENU_LEFT_NEW 28553 在 (148, 27)；按钮图都画在锚点上（图本身的偏移把同一锚点的按钮分开）：
//     设定 26101 (52, 28)、名片 26103 (52, 28)、组队 26105 (52, 28)、交易 26234 (114, 18)、家族 26237 (115, 28)、摆摊 35227 (176, 19)，
//     新邮件的灯 26107 在 (52, 28) 每秒闪一次
//   右上（x = 504 + 160）：底图 26260 在 (rx + 54, 33)、参战 26111 与决斗 26113 在 (rx + 38, 32)、动作 26115 在 (rx + 68, 32)、
//     任务查询（原图 55237 不在资源里，用旧的 26248 / 26249）在 (rx + 115, 33)
//   有窗口开着时整排按钮都不画（drawFieldButtonFlag = 0）；送出的按钮共用 500 毫秒的间隔（FIELD_BTN_PUSH_WAIT）。
// 与原版不同：骑宠查询、队长切换、商城的图不在资源里（这台服务端按了也没有作用），不画；右上的昼夜条原版要裁在底图的小窗里，
// 这里画固定的 CG_FIELD_MENU_RIGHT_BACK 26121；摆摊与任务查询的窗口自己画（vendor.ts、quests.ts）。

import { FONT, boxColor, type Ui } from "./ui.ts";
import { VIEW_W, viewOx } from "./viewport.ts";
import { GuideWindow } from "./guide.ts";
import { shortcutLayout } from "./shortcuts.ts";
import { display } from "./i18n.ts";
import { measure } from "./ui.ts";

const CG = {
  LEFT: 28553, MENU: 26101, CARD: 26103, PARTY: 26105, TRADE: 26234, FAMILY: 26237, VENDOR: 35227, MAIL_LAMP: 26107,
  RIGHT: 26260, RIGHT_BACK: 26121, JOIN: 26111, DUEL: 26113, ACT: 26115, HELP: 26248, CLOSE: 26042,
};
const rx = () => VIEW_W - 136; // 右上按鈕組貼右邊（800 時代 RX=664，組寬約 136）
const PUSH_WAIT = 500;

// FS 的位元（PC_ETCFLAG_*）
export const ETC = { PARTY: 1, DUEL: 2, PARTYCHAT: 4, CARD: 8, TRADE: 16, TELL: 32, FM: 64, SAVE: 256, WORLD: 1024, ALL_SERV: 2048 };

// 组队钮不能按的楼层（field.cpp 2538-2558，比服务端的多）
function noPartyFloor(f: number): boolean {
  return [31706, 10204, 10919, 10920, 20711, 20712, 1008, 1021, 3008, 3021, 7025, 17001, 17003, 17005, 7027].includes(f)
    || f >= 10601 && f <= 10605 || f >= 8200 && f <= 8213 || f >= 30017 && f <= 30021;
}

export interface PanelHost {
  ui: Ui;
  floor(): number;
  hidden(): boolean;                 // 有窗口开着
  inParty(): boolean;
  isLeader(): boolean;
  front(): { battle: boolean } | null; // 面前那一格的玩家
  walking(): boolean;
  etc(): number;                     // pc.etcFlag
  setEtc(flags: number): void;       // lssproto_FS_send
  setEtcLocal(flags: number): void;  // 先改画面上的值（送出可能要等间隔）
  party(join: boolean): void;        // lssproto_PR_send
  card(): void;                      // lssproto_AAB_send
  trade(): void;                     // Ctrl+T → TD "D|D"
  vendor(): void;                    // 摆摊钮（lssproto_STREET_VENDOR_send "O|"）
  joinBattle(): void;                // lssproto_JB_send
  duel(): void;                      // lssproto_DU_send
  family(): void;                    // 家族功能
  broadcast(): boolean;              // 族长广播开着（pc.channel == 5，钮换成 CG_FIELD_CHANNEL_BTN_ON 26238）
  actions(): void;                   // 动作窗口
  quests(): void;                    // 任务查询窗口（quests.ts）
  partyFinder(): void;               // 组队招募板窗口（partyfinder.ts）
  petRank(): void;                   // 宠物排行榜窗口（petrank.ts）
  autoEncounter(): boolean;          // 自动遇敌开着没有（同战斗设定同步）
  toggleAutoEncounter(): void;
  autoBattle(): boolean;             // 自动战斗开着没有（settings.autoBattle，持久化）
  toggleAutoBattle(): void;
  mailLamp(): boolean;
  chat(text: string, color: string): void;
  level(): number;                   // 自己等級（指南練級推薦）
  trans(): number;                   // 自己轉生次數
  chatCommand(text: string): void;   // 送聊天指令俾服務端（如 /levelspot）
}

export class FieldPanel {
  private host: PanelHost;
  private pushAt = 0;
  etcOpen = false;          // menuBtn：游戏设定窗口
  readonly guide = new GuideWindow(() => ({ level: this.host.level(), trans: this.host.trans() }), (t) => this.host.chatCommand(t)); // 新手指南（guide.ts）：左上入口钮 + 第一次进游戏的提示横额
  private channelPage = false; // 频道开关（替换掉主窗口）
  private pendingFs = false;   // etcSwitchChangeFlag
  constructor(host: PanelHost) { this.host = host; }

  private canSend(): boolean {
    const now = performance.now();
    if (now - this.pushAt < PUSH_WAIT) return false;
    this.pushAt = now;
    return true;
  }

  toggleEtc() { this.etcOpen = !this.etcOpen; this.channelPage = false; }

  frame(rects: [number, number, number, number][]) {
    if (this.pendingFs && performance.now() - this.pushAt >= PUSH_WAIT) { this.pendingFs = false; this.pushAt = performance.now(); this.host.setEtc(this.host.etc()); }
    if (this.guide.open) { this.guide.frameWindow(this.host.ui, rects); return; } // 指南开着时只画它，关掉后顶栏照常回来
    if (this.etcOpen) this.etcWindow(rects);
    if (this.host.hidden() || this.etcOpen) return;
    const ui = this.host.ui, h = this.host, RX = rx();
    ui.originX = 0; // 頂欄貼邊真座標：左組貼左、右組貼右
    // 原版画在 (148, 27)，但这套资源的 28553 锚点偏了 17 像素（左边出画面、底图上的 Mail Call 字和新邮件灯 26107 错开），右移对齐
    ui.image(CG.LEFT, 148 + 17, 27);
    rects.push([0, 0, 328, 54]);
    const tip = (id: string, text: string) => { if (ui.hovered(id)) ui.bottomLine = text; };
    const btn = (img: number, x: number, y: number, id: string, pressed = img + 1) => {
      const down = ui.mouse.down && ui.hovered(id);
      ui.image(down ? pressed : img, x, y, id);
      return ui.clicked(id);
    };
    if (btn(CG.MENU, 52, 28, "fp-menu")) this.toggleEtc();
    tip("fp-menu", "游戏设定。");
    if (btn(CG.CARD, 52, 28, "fp-card") && !h.walking() && !h.inParty() && h.front() && this.canSend()) h.card();
    tip("fp-card", "交换名片。");
    const partyOk = !noPartyFloor(h.floor());
    if (btn(CG.PARTY, 52, 28, "fp-party") && partyOk) {
      if (h.inParty()) { if (this.canSend()) h.party(false); }
      else { const f = h.front(); if (f && !f.battle && this.canSend()) h.party(true); }
    }
    tip("fp-party", partyOk ? "加入队伍。" : "不能加入队伍。");
    if (h.mailLamp() && Math.floor(performance.now() / 1000) % 2 === 0) ui.image(CG.MAIL_LAMP, 52, 28);
    if (btn(CG.TRADE, 114, 18, "fp-trade") && !h.walking() && !h.inParty() && h.front() && this.canSend()) h.trade();
    tip("fp-trade", "进行交易。");
    if (btn(h.broadcast() ? CG.FAMILY + 1 : CG.FAMILY, 115, 28, "fp-family", CG.FAMILY + 1)) h.family();
    tip("fp-family", "家族功能。");
    if (btn(CG.VENDOR, 176, 19, "fp-vendor", CG.VENDOR - 1) && !h.walking() && this.canSend()) h.vendor();
    tip("fp-vendor", "摆摊：面前没人时设定自己的摊位；面向摆摊的人就看他的摊位。");

    // 右上
    ui.image(CG.RIGHT, RX + 54, 33);
    ui.image(CG.RIGHT_BACK, RX + 68, 32);
    rects.push([RX - 28, 0, RX + 136, 63]);
    const f = h.floor();
    const watchOnly = f < 10000 && Math.floor(f / 1000) > 0 && f % 1000 === 7 || f === 130;
    const noJoin = [1008, 1021, 3008, 3021, 10919, 10920, 20711, 20712, 10204].includes(f);
    if (btn(CG.JOIN, RX + 38, 32, "fp-join") && !noJoin && (!h.inParty() || h.isLeader())) {
      const t = h.front();
      if (t?.battle && this.canSend()) h.joinBattle();
    }
    tip("fp-join", watchOnly ? "观战。" : noJoin ? "不能加入战斗。" : "加入战斗。");
    if (btn(CG.DUEL, RX + 38, 32, "fp-duel") && (!h.inParty() || h.isLeader()) && h.front() && this.canSend()) h.duel();
    tip("fp-duel", "跟其他玩家决斗。");
    if (btn(CG.HELP, RX + 115, 33, "fp-help")) h.quests();
    tip("fp-help", "任务查询。");
    if (btn(CG.ACT, RX + 68, 32, "fp-act")) h.actions();
    tip("fp-act", "人物的各种动作。");
    // 组队招募板（新功能，原版没有图）：左上快捷直排第三个掣（指南／傳送下面，shortcuts.ts 統一版面，唔再同傳送列表重疊）
    const pf = shortcutLayout(VIEW_W).partyFinder;
    ui.box(pf.x, pf.y, pf.x + pf.w, pf.y + pf.h, ui.hovered("fp-partyfinder") ? "rgba(70,90,140,0.92)" : "rgba(40,52,84,0.92)", true);
    ui.box(pf.x, pf.y, pf.x + pf.w, pf.y + pf.h, "rgba(255,255,255,0.45)", false);
    rects.push([pf.x - 4, pf.y - 4, pf.x + pf.w + 4, pf.y + pf.h + 4]);
    ui.hitBox(pf.x, pf.y, pf.x + pf.w, pf.y + pf.h, "fp-partyfinder", false);
    ui.text(pf.x + Math.max(6, (pf.w - measure(display("组队招募"))) / 2), pf.y + 7, "组队招募", FONT.YELLOW);
    if (ui.clicked("fp-partyfinder")) h.partyFinder();
    tip("fp-partyfinder", "组队招募：发布招募或申请加入别人的队伍。");
    // 宠物排行榜（新功能）：左上快捷直排第四个掣（组队招募下面，shortcuts.ts 統一版面）
    const pr = shortcutLayout(VIEW_W).petRank;
    ui.box(pr.x, pr.y, pr.x + pr.w, pr.y + pr.h, ui.hovered("fp-petrank") ? "rgba(70,90,140,0.92)" : "rgba(40,52,84,0.92)", true);
    ui.box(pr.x, pr.y, pr.x + pr.w, pr.y + pr.h, "rgba(255,255,255,0.45)", false);
    rects.push([pr.x - 4, pr.y - 4, pr.x + pr.w + 4, pr.y + pr.h + 4]);
    ui.hitBox(pr.x, pr.y, pr.x + pr.w, pr.y + pr.h, "fp-petrank", false);
    ui.text(pr.x + Math.max(6, (pr.w - measure(display("宠物排行"))) / 2), pr.y + 7, "宠物排行", FONT.YELLOW);
    if (ui.clicked("fp-petrank")) h.petRank();
    tip("fp-petrank", "宠物排行榜：按品种看总战力与攻防敏头三名。");
    // 快速开关系列（玩家要求）：左上直排第五、六个掣，一按开关，状态同战斗设定同步；
    // 开 = 绿色底 + 「开」，关 = 灰蓝底 + 「关」。位置喺 shortcuts.ts 統一版面，
    // 底部去到 y=266，远离聊天（y>500）、底栏（556..600）同触控摇杆/按钮（底部两角）。
    const layout = shortcutLayout(VIEW_W);
    const quickToggle = (r: { x: number; y: number; w: number; h: number }, id: string, label: string, on: boolean, tipText: string, act: () => void) => {
      const hover = ui.hovered(id);
      ui.box(r.x, r.y, r.x + r.w, r.y + r.h, on ? (hover ? "rgba(46,120,64,0.95)" : "rgba(34,96,52,0.92)") : (hover ? "rgba(70,90,140,0.92)" : "rgba(40,52,84,0.92)"), true);
      ui.box(r.x, r.y, r.x + r.w, r.y + r.h, on ? "#8fe6a8" : "rgba(255,255,255,0.45)", false);
      rects.push([r.x - 4, r.y - 4, r.x + r.w + 4, r.y + r.h + 4]);
      ui.hitBox(r.x, r.y, r.x + r.w, r.y + r.h, id, false);
      const state = on ? "开" : "关";
      const text = `${label} ${state}`;
      ui.text(r.x + Math.max(6, (r.w - measure(display(text))) / 2), r.y + 7, text, on ? FONT.WHITE : FONT.YELLOW);
      if (hover) ui.bottomLine = tipText;
      if (ui.clicked(id)) act();
    };
    quickToggle(layout.autoEncounter, "fp-auto-enc", "自动遇敌", h.autoEncounter(),
      "自动遇敌：一按开关，唔使入战斗设定。手动移动、换地图或耐久力太低会自己停。",
      () => h.toggleAutoEncounter());
    quickToggle(layout.autoBattle, "fp-auto-battle", "自动战斗", h.autoBattle(),
      "自动战斗：一按开关，同战斗设定同步，设定会记住。",
      () => h.toggleAutoBattle());
    this.guide.frameEntry(ui); // 左上「新手指南」入口 + 第一次的提示横额（不挡操作）
  }

  /** 游戏设定（etcSwitch）：MakeWindowDisp(16, 16, 3, 5)，每行 (x + 20, y + 26 + 30i)，值在 x + 105，关闭钮在 (x + 96, 216) */
  private etcWindow(rects: [number, number, number, number][]) {
    const ui = this.host.ui, x = 16, y = 16;
    ui.originX = viewOx(); // 設定窗口跟 800 置中座標（同其他選單窗口一致）
    ui.window(x, y, 3, 5, "etc-wnd");
    rects.push([x + viewOx(), y, x + viewOx() + 192, y + 240]); // rects 用真座標俾 covered()
    const rows: [string, number, string][] = this.channelPage
      ? [["密语频道", ETC.TELL, ""], ["家族频道", ETC.FM, ""], ["对话储存", ETC.SAVE, ""], ["世界频道", ETC.WORLD, ""], ["星球频道", ETC.ALL_SERV, ""]]
      : [["组    队：", ETC.PARTY, "设定是否接受其他人加入你的队伍。"], ["决    斗：", ETC.DUEL, "设定是否接受其他人的挑战。"],
        ["交换名片：", ETC.CARD, "设定是否接受名片交换。"], ["频    道    开    关", 0, "设定各个频道的开启或关闭。"],
        ["交    易：", ETC.TRADE, "设定是否接受交易。"]];
    rows.forEach(([label, bit, hint], i) => {
      const id = `etc-${i}`, ry = y + 26 + 30 * i;
      const on = ui.hitBox(x + 18, y + 23 + 30 * i, x + 175, y + 45 + 30 * i, id, false);
      if (on) { ui.box(x + 18, y + 23 + 30 * i, x + 175, y + 45 + 30 * i, boxColor(), false); if (hint) ui.bottomLine = hint; }
      ui.text(x + 20, ry, label, FONT.WHITE);
      if (bit) ui.text(x + 105, ry, this.host.etc() & bit ? " ＹＥＳ" : " Ｎ  Ｏ", FONT.WHITE);
      if (!ui.clicked(id)) return;
      if (!bit) { this.channelPage = true; return; }
      let flags = this.host.etc() ^ bit;
      if (bit === ETC.FM && flags & bit) { this.host.chat("你尚未加入家族", FONT.RED); flags &= ~bit; }
      this.host.setEtcLocal(flags);
      if (performance.now() - this.pushAt >= PUSH_WAIT) { this.pushAt = performance.now(); this.host.setEtc(flags); } else this.pendingFs = true;
    });
    if (ui.image(CG.CLOSE, x + 96, 216, "etc-close") && ui.clicked("etc-close")) { this.etcOpen = false; this.channelPage = false; }
    if (ui.hovered("etc-close")) ui.bottomLine = "关闭选单视窗。";
  }
}
