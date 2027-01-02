// 登录前的各个画面，按原客户端 login.cpp 的画面与流程实现，图都是原版资源：
//   输入账号密码（idPasswordProc / inputIdPassword）
//   选择大区与线路（titleProc / selectGroup / selectServer）
//   角色选择（selectCharacterProc）
//   创建角色：选形象与颜色（selCharGraNo / selCharGraColorWin）→ 设定（editCharParam）→ 出生地（selHomeTown）
// 原版 640×480 坐标的画面统一加 OFFSET_640 放到 800×600 中央。

import { forgetToken, loadResume, loadToken, rememberedToken, saveResume, saveToken, type LoginToken } from "./authtoken.ts";
import { Actor } from "./field.ts";
import type { Connection } from "./net.ts";
import type { CharSummary, ServerGroup } from "./proto.gen.ts";
import { FONT, InputBox, OFFSET_640, SYS, measure, type Ui } from "./ui.ts";
import { LANGS, getLang, setLang } from "./i18n.ts";
import { DISCORD_INVITE_URL, VIEW_W, loginDialogRect, loginLayout, loginTopBarRect, type ViewportMode } from "./viewport.ts";
import { LOGIN_ANNOUNCE, LOGIN_TUTORIAL, paginateInfoPages } from "./guide.ts";
import { loadAnnounceData, parseAnnounce } from "./announce.ts";
import { RESERVED_MESSAGE, isReservedName } from "./reserved.ts";
import { lineAvailable } from "./lines.ts";
import { CHAR_BACK_W, CHAR_BUTTON_W, CHAR_PLATES, charLabel } from "./taskbar.ts";

const [OX, OY] = OFFSET_640;

// 原版图号（anim_tbl.h，按 VER25_RELEASE 的宏求值，见 h5/tools/macros.mjs）
export const CG = {
  MOUSE_CURSOR: 25000, GRID_CURSOR: 25001,
  TITLE: 29025, ID_PASS: 26301, ID_PASS_OK: 26302, ID_PASS_QUIT: 26303,
  CHR_SEL_BG: 29032, CHR_SEL_LOGIN_BTN: 29033, CHR_SEL_NEW_BTN: 29034, CHR_SEL_DEL_BTN: 29035, CHR_SEL_BACK_BTN: 29036,
  CHR_MAKE_SEL_BG: 29030, CHR_MAKE_BG: 29031, CHR_MAKE_SEL2_BG: 29039, CHR_MAKE_OK_BTN: 29037, CHR_MAKE_BACK_BTN: 29038,
  CHR_MAKE_HOME_NAME0: 29040, CHR_MAKE_EYE_SEL: 29044, CHR_MAKE_NOSE_SEL: 29045, CHR_MAKE_FACE: 30000,
  PREV_BTN: 26180, PREV_BTN_DOWN: 26181, NEXT_BTN: 26182, NEXT_BTN_DOWN: 26183,
  COMMON_WIN_YORO: 26090, COMMON_YES_BTN: 26091, COMMON_NO_BTN: 26092,
};

export const HOMETOWNS = ["萨姆吉尔村", "玛丽娜丝村", "加加村", "卡鲁它那村"];

/** 各画面共享的应用状态与操作（由 main.ts 实现） */
export interface App {
  ui: Ui;
  canvas: HTMLCanvasElement;
  net: Connection | null;
  connect(): Promise<Connection>;
  disconnect(): void;
  go(screen: Screen): void;
  message(text: string, then?: () => void): void;      // 原版 commonMsgWin
  confirm(text: string, then: (yes: boolean) => void): void; // 原版 commonYesNoWindow
  groups: ServerGroup[];
  lineName: string;
  lineId: number;
  chars: CharSummary[];
  maxChars: number;
  /** 服务端 Hello 说注册已关闭时为 true（连线后才知道；未连线前 undefined，照常显示注册入口，服务端仍会挡） */
  registrationClosed?: boolean;
  enterGame(charId: number): void;
  /** 叫服务端作废登录令牌（另开一条连线送 TokenRevoke，不影响现在的画面） */
  revokeTokens(tokens: string[]): void;
}

export interface Screen {
  /** 視口模式：選角/創角固定 4:3，登入/遊戲闊螢幕（main.ts go() 套用） */
  viewportMode?: ViewportMode;
  enter?(): void;
  leave?(): void;
  frame(now: number): void;
}

// ---------------------------------------------------------------------------
// 输入账号密码。这一版的面板图（26301「失落的世界」）与代码里 2.5 版的坐标不同，热区按面板图本身的位置。

export class LoginScreen implements Screen {
  private app: App;
  private id!: InputBox;
  private pass!: InputBox;
  private busy = false;
  // H5 新增的两个对话框（原版账号由官网注册、找回密码也在官网）：注册（账号 / 密码 / 确认密码 / 安全码）、找回密码（账号 / 安全码 / 新密码 / 确认）
  private dialog: "register" | "reset" | null = null;
  private fields: InputBox[] = [];
  // 记住我（H5 新增）：勾了的话登录后浏览器留着服务端发的令牌（authtoken.ts），下次打开自动登录；预设照上次
  private remember = rememberedToken() !== null;
  private rememberAccount = true; // 只記帳號名（sa-account），永遠唔記密碼
  private panel: "announce" | "tutorial" = "announce";
  private announceData: unknown = null; // 外置 announce.json 原始內容，渲染時按語言解析；攞唔到用內置
  private panelOpen = false; // 窄屏公告/教學覆蓋面板（闊屏常駐右欄）
  private panelTall = false; // 窄屏主動開公告/教學時用高面板逐頁睇；維護自動開維持細面板唔擋表單
  private panelPage = 0;     // 公告/教學面板分頁（每頁一個小節，窄屏都睇得晒）
  private active = false;  // 这个画面还开着（自动登录 / 重连的循环看它决定要不要继续）
  private announceTimer: ReturnType<typeof setInterval> | null = null; // 登入頁定期重讀公告（維護公告長顯示/改字/重新開放即時跟）
  private status = "";     // 自动登录 / 重新连接中的提示，开着时登录页的输入框藏起来
  private cancelled = false;
  private opts: { auto?: boolean; reconnect?: boolean };
  /**
   * auto：开页面时有令牌就自动登录（这个分页记着角色的话直接回到游戏里）；
   * reconnect：断线后自动重连，每 3 秒试一次、最多 60 秒，回到断线前的角色
   */
  constructor(app: App, opts: { auto?: boolean; reconnect?: boolean } = {}) { this.app = app; this.opts = opts; }

  enter() {
    this.active = true;
    // 外置公告：改 announce.json 唔使重啟/rebuild；每 15 秒重讀，
    // 維護模式開住時第一頁長顯示維護公告（GM 改字即時跟），重新開放自動消失；失敗靜默用內置公告
    void this.refreshAnnounce();
    this.announceTimer = setInterval(() => { void this.refreshAnnounce(); }, 15000);
    this.id = new InputBox(this.app.canvas, 0, 0, 200, 24, { maxLength: 16, anchored: true, placeholder: "账号" });
    this.pass = new InputBox(this.app.canvas, 0, 0, 200, 24, { password: true, maxLength: 64, anchored: true, placeholder: "密码" });
    for (const box of [this.id, this.pass]) box.el.addEventListener("keydown", (e) => {
      if (e.key === "Enter") { e.preventDefault(); if (box === this.id) this.pass.focus(); else this.submit("Login"); }
      if (e.key === "Tab") { e.preventDefault(); (box === this.id ? this.pass : this.id).focus(); }
    });
    try { this.id.value = localStorage.getItem("sa-account") ?? ""; } catch {}
    if ((this.opts.auto || this.opts.reconnect) && loadToken()) { void this.autoLogin(!!this.opts.reconnect); return; }
    setTimeout(() => (this.id.value ? this.pass : this.id).focus(), 0);
  }

  leave() {
    this.active = false;
    if (this.announceTimer) { clearInterval(this.announceTimer); this.announceTimer = null; }
    this.id.remove(); this.pass.remove(); this.closeDialog();
  }

  private async refreshAnnounce() {
    const data = await loadAnnounceData();
    if (!data || !this.active) return;
    this.announceData = data;
    const pages = parseAnnounce(data, getLang());
    if (pages?.[0]?.[0] === "維護公告") {
      this.panel = "announce"; this.panelPage = 0; this.panelOpen = true; // 維護公告長顯示，窄屏都自動開面板
    }
  }

  private showInputs(on: boolean) { for (const b of [this.id, this.pass]) b.el.style.display = on ? "" : "none"; }

  /**
   * 用存着的令牌登录（TokenLogin）。令牌被拒（过期、改过密码、作废了）就清掉、回到输入密码；
   * 连不上时 reconnect 模式每 3 秒再试，60 秒还不行就放弃。成功后这个分页记着角色就照原线路、原角色进游戏，否则到选线路。
   */
  private async autoLogin(reconnect: boolean) {
    this.busy = true; this.cancelled = false;
    this.showInputs(false);
    const until = performance.now() + 60000;
    let lastErr = "";
    for (let n = 1; this.active && !this.cancelled; n++) {
      this.status = reconnect ? `与服务器的连接中断，正在重新连接…（第 ${n} 次）` : "自动登录中…";
      const tok = loadToken();
      if (!tok) break;
      try {
        if (await this.tokenLogin(tok)) return; // 已经换到别的画面
        // 令牌被拒：清掉，改用密码
        forgetToken();
        lastErr = "登录已过期，请重新输入密码。";
        break;
      } catch (e) {
        lastErr = (e as Error).message;
        this.app.disconnect();
        if (!reconnect || performance.now() > until) break;
        await new Promise((r) => setTimeout(r, 3000));
      }
    }
    if (!this.active) return;
    this.busy = false; this.status = "";
    this.showInputs(true);
    if (this.cancelled) saveResume(null);
    else if (lastErr) this.app.message(reconnect ? `与服务器的连接中断：${lastErr}` : lastErr, () => this.pass.focus());
    setTimeout(() => (this.id.value ? this.pass : this.id).focus(), 0);
  }

  /** 送 TokenLogin 并接着走到选线路或游戏里；令牌被拒回 false，连线问题丢出错误 */
  private async tokenLogin(tok: LoginToken): Promise<boolean> {
    const net = await this.app.connect();
    net.send({ t: "TokenLogin", account: tok.account, token: tok.token });
    const r = await net.once("AuthResult");
    if (!r.ok) return false;
    saveToken({ account: tok.account, token: tok.token, remember: r.remember });
    const list = await net.once("ServerList");
    this.app.groups = list.groups;
    const resume = loadResume();
    if (resume && lineAvailable(this.app.groups, resume.line)) {
      net.send({ t: "SelectLine", id: resume.line });
      // 啱啱俾 Admin 關咗線：server 回 Error line_closed，唔好等 LineSelected 等到超時
      const sel = await Promise.race([
        net.once("LineSelected"),
        net.once("Error").then((e) => { throw new Error(e.message); }),
      ]).catch(() => null);
      if (!sel) { this.app.go(new LineScreen(this.app)); return true; }
      this.app.lineName = sel.name; this.app.lineId = sel.id;
      net.send({ t: "CharList" });
      await net.once("CharListResult");
      if (this.app.chars.some((c) => c.id === resume.char)) {
        this.app.enterGame(resume.char);
        await net.once("EnterFloor"); // 进不去（服务端回 Error）就当这次没成功，重连模式会再试
        return true;
      }
      this.app.go(new CharSelectScreen(this.app));
      return true;
    }
    this.app.go(new LineScreen(this.app));
    return true;
  }

  /** 勾 / 取消"记住我"：取消时马上清掉记住的令牌并叫服务端作废（也就是"切换帐号"） */
  private toggleRemember() {
    this.remember = !this.remember;
    if (!this.remember) this.app.revokeTokens(forgetToken());
  }

  /** 右上角工具列：Discord 社群按鈕（新分頁）+ 語言選擇器（繁體中文 / 简体中文，即按即換、存 localStorage） */
  private langSelector() {
    const ui = this.app.ui;
    const labels = LANGS.map((l) => l.label);
    const w = labels.reduce((a, t) => a + measure(t), 0) + 34;
    const R = loginTopBarRect(VIEW_W, w);
    const x = R.langX, y = R.langY;
    ui.box(R.barX, R.barY, R.barX + R.barW, R.barY + R.barH, "rgba(20,14,8,0.72)", true);
    ui.box(R.barX, R.barY, R.barX + R.barW, R.barY + R.barH, "#c8a060", false);
    // Discord 按鈕：品牌紫底白字，撳開新分頁去社群邀請（noopener 防新頁操控原頁）
    const dHover = ui.hovered("discord-link");
    ui.box(R.discordX, R.discordY, R.discordX + R.discordW, R.discordY + R.discordH, dHover ? "#7289da" : "#5865f2", true);
    ui.box(R.discordX, R.discordY, R.discordX + R.discordW, R.discordY + R.discordH, "#c8a060", false);
    const dLabel = getLang() === "zh-Hant" ? "加入 Discord 社群" : "加入 Discord 社区";
    ui.textRaw(R.discordX + (R.discordW - measure(dLabel)) / 2, R.discordY + 6, dLabel, FONT.WHITE);
    ui.hitBox(R.discordX, R.discordY, R.discordX + R.discordW, R.discordY + R.discordH, "discord-link", false);
    if (ui.clicked("discord-link")) window.open(DISCORD_INVITE_URL, "_blank", "noopener,noreferrer");
    if (dHover) ui.bottomLine = getLang() === "zh-Hant" ? "加入 Discord 社群：公告、組隊招募、問題回報。" : "加入 Discord 社区：公告、组队招募、问题回报。";
    let cx = x;
    LANGS.forEach((l, i) => {
      const on = getLang() === l.id;
      if (ui.textButtonRaw(cx, y, l.label, on ? FONT.YELLOW : FONT.GRAY, `lang-${l.id}`)) setLang(l.id);
      if (ui.hovered(`lang-${l.id}`)) ui.bottomLine = "選擇顯示語言（繁體中文 / 简体中文）。";
      cx += measure(l.label) + 8;
      if (i + 1 < LANGS.length) { ui.textRaw(cx, y, "|", FONT.GRAY); cx += 10; }
    });
  }

  /** 木牌按鈕（真座標，origin 0 區段內用） */
  private woodButton(x: number, y: number, w: number, h: number, label: string, id: string, enabled = true): boolean {
    const ui = this.app.ui;
    const hover = enabled && ui.hovered(id);
    ui.box(x, y, x + w, y + h, enabled ? (hover ? "#8a5a2b" : "#6f4520") : "#4a4038", true);
    ui.box(x, y, x + w, y + h, "#e6c078", false);
    ui.box(x + 3, y + 3, x + w - 3, y + h - 3, "rgba(0,0,0,0.35)", false);
    const tw = measure(label, 16);
    ui.text(x + (w - tw) / 2, y + (h - 16) / 2, label, enabled ? FONT.YELLOW : FONT.GRAY, undefined, 16);
    if (!enabled) return false;
    ui.hitBox(x, y, x + w, y + h, id, false);
    return ui.clicked(id);
  }

  /** 右欄公告/教學面板（我哋自己寫嘅通用文字，經 i18n 顯示轉換） */
  private infoPanel(x: number, y: number, w: number, h: number) {
    const ui = this.app.ui;
    ui.box(x, y, x + w, y + h, "rgba(12,10,8,0.82)", true);
    ui.box(x, y, x + w, y + h, "#c8a060", false);
    ui.box(x, y, x + w, y + 38, "rgba(111,69,32,0.9)", true);
    const title = this.panel === "announce" ? "公告" : "新手教程";
    ui.text(x + 18, y + 10, title, FONT.YELLOW, undefined, 18);
    if (!loginLayout(VIEW_W).wide && this.woodButton(x + w - 76, y + 6, 64, 26, "关闭", "panel-close")) { this.panelOpen = false; this.panelTall = false; }
    // 公告 = 歡迎 + 新手速覽 + 操作提示；新手教程 = 指南各章 + 全屏說明（內容在 guide.ts，經 i18n 顯示轉換）
    const raw = this.panel === "announce" ? (parseAnnounce(this.announceData, getLang()) ?? LOGIN_ANNOUNCE) : LOGIN_TUTORIAL;
    // 按面板實際闊高拆頁：長小節變多頁（續頁），唔再俾面板底截斷睇唔晒
    const maxChars = Math.max(10, Math.floor((w - 36) / 14));
    const rows = Math.max(1, Math.floor((h - 58 - 82) / 22) + 1);
    const pages = paginateInfoPages(raw, maxChars, rows);
    this.panelPage = Math.max(0, Math.min(this.panelPage, pages.length - 1));
    const [head, body] = pages[this.panelPage];
    let cy = y + 56;
    ui.text(x + 18, cy, head, FONT.AQUA, undefined, 16); cy += 26;
    for (const line of body) {
      if (line) ui.text(x + 18, cy, line, FONT.WHITE);
      cy += 22;
    }
    if (pages.length > 1) {
      const fy = y + h - 32;
      if (this.panelPage > 0 && ui.text(x + 18, fy, "《 上一页", FONT.AQUA, "panel-prev")) this.panelPage--;
      const ind = `${this.panelPage + 1} / ${pages.length}`;
      ui.text(x + (w - measure(ind)) / 2, fy, ind, FONT.GRAY);
      if (this.panelPage < pages.length - 1 && ui.text(x + w - 18 - measure("下一页 》"), fy, "下一页 》", FONT.AQUA, "panel-next")) this.panelPage++;
    }
  }

  frame() {
    const ui = this.app.ui;
    ui.coverImage(CG.CHR_MAKE_SEL_BG); // 乾淨村莊背景 cover 填滿：舊 ID_PASS 圖燒咗帳號/密碼/OK/Quit 舊 UI，手機比例 cover 裁切會露晒出嚟走位
    ui.withOrigin(0, () => {
      // 海報式暗角襯底，令左右兩欄文字可讀
      ui.box(0, 0, VIEW_W, 600, "rgba(10,16,10,0.28)", true);
      const L = loginLayout(VIEW_W);
      const formY = L.wide ? 196 : 150;
      // 標題（我哋自己嘅文字排版，唔用任何第三方標誌/美術）
      ui.text(L.leftX + 3, 43, "STONEAGE", "#201408", undefined, 40);
      ui.text(L.leftX, 40, "STONEAGE", FONT.YELLOW, undefined, 40);
      ui.text(L.leftX + 3, 93, "石器时代", "#201408", undefined, 38);
      ui.text(L.leftX, 90, "石器时代", FONT.WHITE, undefined, 38);
      if (this.status) {
        this.showInputs(false);
        ui.box(L.leftX, formY, L.leftX + L.leftW, formY + 120, "rgba(43,28,16,0.92)", true);
        ui.box(L.leftX, formY, L.leftX + L.leftW, formY + 120, "#c8a060", false);
        ui.text(L.leftX + (L.leftW - measure(this.status)) / 2, formY + 34, this.status, FONT.YELLOW);
        if (this.woodButton(L.leftX + L.leftW / 2 - 60, formY + 68, 120, 34, "取　消", "auto-cancel")) { this.cancelled = true; this.app.disconnect(); }
        ui.bottomLine = this.opts.reconnect ? "按取消回到登录画面。" : "用记住的登录进入游戏，按取消改用密码。";
      } else if (this.dialog) {
        // 對話框喺下面 dialogFrame 畫（800 置中座標）
      } else {
        this.showInputs(!(this.panelOpen && this.panelTall && !L.wide)); // 窄屏高面板覆蓋時藏輸入框，唔疊內容
        // 木牌登入表單
        const fx = L.leftX, fw = L.leftW;
        ui.box(fx, formY, fx + fw, formY + 178, "rgba(74,48,24,0.94)", true);
        ui.box(fx, formY, fx + fw, formY + 178, "#e6c078", false);
        ui.box(fx + 6, formY + 6, fx + fw - 6, formY + 172, "rgba(0,0,0,0.35)", false);
        const labelW = 64, inputX = fx + 20 + labelW, inputW = fw - 40 - labelW;
        ui.text(fx + 20, formY + 24, "账号", FONT.WHITE, undefined, 16);
        ui.text(fx + 20, formY + 66, "密码", FONT.WHITE, undefined, 16);
        for (const [box, iy] of [[this.id, formY + 18], [this.pass, formY + 60]] as const) {
          ui.box(inputX, iy, inputX + inputW, iy + 30, "rgba(255,248,230,0.92)", true);
          ui.box(inputX, iy, inputX + inputW, iy + 30, "#8a5a2b", false);
          box.setRect(inputX + 8, iy + 4, inputW - 16, 22);
          box.el.placeholder = getLang() === "zh-Hant" ? (box === this.id ? "帳號" : "密碼") : (box === this.id ? "账号" : "密码");
          box.el.style.color = "#2b1c10"; box.el.style.textShadow = "none"; box.el.style.caretColor = "#2b1c10";
        }
        if (ui.hitBox(inputX, formY + 18, inputX + inputW, formY + 48, "id", false) && ui.clicked("id")) this.id.focus();
        if (ui.hitBox(inputX, formY + 60, inputX + inputW, formY + 90, "pass", false) && ui.clicked("pass")) this.pass.focus();
        const bw = (fw - 52) / 2;
        if (this.app.registrationClosed) {
          this.woodButton(fx + 20, formY + 106, bw, 40, "注册暂时关闭", "register-closed", false);
        } else if (this.woodButton(fx + 20, formY + 106, bw, 40, "注　册", "register")) this.openDialog("register");
        if (ui.hovered("register")) ui.bottomLine = "填写账号、密码与安全码注册新账号。";
        if (this.woodButton(fx + 32 + bw, formY + 106, bw, 40, "登　录", "ok")) this.submit("Login");
        if (ui.hovered("ok")) ui.bottomLine = "进入游戏。";
        const rem = `${this.remember ? "■" : "□"} 记住我`;
        if (ui.textButton(fx + 20, formY + 156, rem, FONT.WHITE, "remember")) this.toggleRemember();
        if (ui.hovered("remember")) ui.bottomLine = this.remember && rememberedToken() ? "取消就忘掉记住的登录（换别的帐号时用）。" : "这台电脑下次打开时自动登录（30 天）；公用电脑不要勾。";
        // 提示橫額 + 輔助按鈕行
        const hy = formY + 192;
        ui.box(fx, hy, fx + fw, hy + 30, "rgba(12,10,8,0.72)", true);
        ui.box(fx, hy, fx + fw, hy + 30, "#c8a060", false);
        const hint = "提示：安全码用于找回密码，请记好。";
        ui.text(fx + (fw - measure(hint)) / 2, hy + 8, hint, FONT.YELLOW);
        const aux: [string, string, () => void][] = [
          [`${this.rememberAccount ? "■" : "□"} 记住账号`, "remember-account", () => { this.rememberAccount = !this.rememberAccount; if (!this.rememberAccount) { try { localStorage.removeItem("sa-account"); } catch {} } }],
          ["忘记密码", "reset", () => this.openDialog("reset")],
          ["公告", "aux-announce", () => { this.panel = "announce"; this.panelPage = 0; this.panelOpen = true; this.panelTall = true; }],
          ["新手教程", "aux-tutorial", () => { this.panel = "tutorial"; this.panelPage = 0; this.panelOpen = true; this.panelTall = true; }],
        ];
        const aw = (fw - 36) / 4;
        aux.forEach(([label, id, fn], i) => {
          if (this.woodButton(fx + i * (aw + 12), hy + 42, aw, 34, label, id)) fn();
        });
        if (ui.hovered("reset")) ui.bottomLine = "用注册时填的安全码重设密码。";
        if (ui.hovered("remember-account")) ui.bottomLine = "只记住账号名，不会记住密码。";
      }
      if (L.wide) this.infoPanel(L.panelX, L.panelY, L.panelW, L.panelH);
      else if (this.panelOpen && !this.dialog && !this.status) {
        // 窄屏主動開：高覆蓋面板（84..556）逐頁睇得晒；維護自動開：細面板唔擋登入表單
        if (this.panelTall) this.infoPanel(24, 84, VIEW_W - 48, 472);
        else this.infoPanel(L.panelX, L.panelY, L.panelW, L.panelH);
      }
    });
    ui.withOrigin(0, () => this.langSelector()); // 貼右邊座標，唔經 800 置中偏移（闊屏先唔會推出界）
    if (this.dialog) this.dialogFrame();
  }

  // ---------------- 注册 / 找回密码对话框 ----------------
  // 6×5 格窗口（384×240）；位置跟 loginDialogRect：闊屏左欄同公告並排，窄屏置中
  private static readonly ROWS: Record<"register" | "reset", { label: string; password: boolean; max: number }[]> = {
    register: [{ label: "账　　号", password: false, max: 16 }, { label: "密　　码", password: true, max: 64 },
      { label: "确认密码", password: true, max: 64 }, { label: "安 全 码", password: true, max: 32 }],
    reset: [{ label: "账　　号", password: false, max: 16 }, { label: "安 全 码", password: true, max: 32 },
      { label: "新 密 码", password: true, max: 64 }, { label: "确认密码", password: true, max: 64 }],
  };

  private openDialog(kind: "register" | "reset") {
    this.closeDialog();
    this.dialog = kind;
    this.id.el.style.display = "none"; this.pass.el.style.display = "none"; // 登录页的输入框先藏起来
    const { x, y } = loginDialogRect(VIEW_W);
    this.fields = LoginScreen.ROWS[kind].map((r, i) => new InputBox(this.app.canvas, x + 120, y + 66 + i * 32, 200, 16, { password: r.password, maxLength: r.max, anchored: true }));
    this.fields[0].value = this.id.value.trim();
    this.fields.forEach((box, i) => box.el.addEventListener("keydown", (e) => {
      if (e.key === "Enter") { e.preventDefault(); if (i + 1 < this.fields.length) this.fields[i + 1].focus(); else this.submitDialog(); }
      if (e.key === "Tab") { e.preventDefault(); this.fields[(i + 1) % this.fields.length].focus(); }
      if (e.key === "Escape") { e.preventDefault(); this.closeDialog(); }
    }));
    setTimeout(() => (this.fields[0].value ? this.fields[1] : this.fields[0]).focus(), 0);
  }

  /** 对话框里弹提示：提示窗画在画布上、输入框是 DOM，会盖在提示上面，所以先藏起来，按掉提示再显示 */
  private msgOpen = false; // 提示窗开着：对话框整个不画（只留暗幕），免得把提示窗盖住
  private say(text: string) {
    for (const f of this.fields) f.el.style.display = "none";
    this.msgOpen = true;
    this.app.message(text, () => { this.msgOpen = false; for (const f of this.fields) f.el.style.display = ""; });
  }

  private closeDialog() {
    for (const f of this.fields) f.remove();
    this.fields = []; this.dialog = null;
    if (this.id) { this.id.el.style.display = ""; this.pass.el.style.display = ""; }
  }

  private dialogFrame() {
    const ui = this.app.ui, kind = this.dialog!;
    const { x, y } = loginDialogRect(VIEW_W);
    ui.withOrigin(0, () => ui.hitBox(0, 0, VIEW_W, 600, "dlg-block", false)); // 擋住後面登入頁點擊（成個視口）
    ui.withOrigin(0, () => ui.box(0, 0, VIEW_W, 600, "rgba(0,0,0,0.45)", true));
    if (this.msgOpen) return; // 提示窗（main.ts 的 modal）画在最上面，这时对话框不画
    this.fields.forEach((f, i) => f.setRect(x + 120, y + 66 + i * 32, 200, 16)); // resize 跟住左欄/置中
    ui.withOrigin(0, () => this.dialogBody(kind, x, y));
  }

  private dialogBody(kind: "register" | "reset", x: number, y: number) {
    const ui = this.app.ui;
    ui.window(x, y, 6, 5, "login-dlg");
    ui.box(x + 22, y + 10, x + 362, y + 230, "rgba(0,0,0,0.55)", true);
    const title = kind === "register" ? "注册新账号" : "找回密码";
    ui.text(x + (384 - measure(title)) / 2, y + 22, title, FONT.YELLOW);
    LoginScreen.ROWS[kind].forEach((r, i) => {
      const ry = y + 66 + i * 32;
      ui.text(x + 40, ry, r.label, FONT.WHITE);
      ui.box(x + 116, ry - 2, x + 324, ry + 18, "rgba(255,255,255,0.35)", false);
      if (ui.hitBox(x + 116, ry - 2, x + 324, ry + 18, `dlg-f${i}`, false) && ui.clicked(`dlg-f${i}`)) this.fields[i].focus();
    });
    const hint = kind === "register" ? "密码 8–64 位；安全码 4–32 位，找回密码时要用，请记好。" : "安全码连错几次会暂时锁住。";
    ui.text(x + 24, y + 196, hint, FONT.GRAY, undefined, 12); // 細字先入得晒 384 闊窗口
    const okLabel = kind === "register" ? "注　册" : "重　设";
    if (ui.textButton(x + 110, y + 214, okLabel, FONT.YELLOW, "dlg-ok")) this.submitDialog();
    if (ui.textButton(x + 230, y + 214, "取　消", FONT.AQUA, "dlg-cancel")) this.closeDialog();
  }

  private async submitDialog() {
    if (this.busy || !this.dialog) return;
    const kind = this.dialog, v = this.fields.map((f) => f.value);
    const account = v[0].trim();
    const check = (password: string, confirm: string, secret: string): string | null => {
      if (!account) return "请输入账号！";
      if (!/^[A-Za-z0-9_]{3,16}$/.test(account)) return "账号为 3–16 位字母、数字或下划线。";
      if (password.length < 8 || password.length > 64) return "密码要 8–64 位。";
      if (password !== confirm) return "两次输入的密码不一样。";
      if (secret.length < 4 || secret.length > 32) return "安全码要 4–32 位。";
      return null;
    };
    const err = kind === "register"
      ? check(v[1], v[2], v[3]) ?? (isReservedName(account) ? RESERVED_MESSAGE : null)
      : check(v[2], v[3], v[1]);
    if (err) { this.say(err); return; }
    this.busy = true;
    try {
      const net = await this.app.connect();
      if (kind === "register") {
        net.send({ t: "Register", account, password: v[1], secret: v[3] }); // 明文经加密连线（WSS）送出，服务端 Argon2id 哈希储存
        const r = await net.once("AuthResult");
        if (!r.ok) { this.say(r.message); return; }
        this.closeDialog();
        this.id.value = account; this.pass.value = "";
        try { if (this.rememberAccount) localStorage.setItem("sa-account", account); else localStorage.removeItem("sa-account"); } catch {}
        this.keepToken(account, r.token, false);
        const list = await net.once("ServerList");
        this.app.groups = list.groups;
        this.app.go(new LineScreen(this.app));
      } else {
        net.send({ t: "ResetPassword", account, secret: v[1], password: v[2] });
        const r = await net.once("AuthResult");
        if (r.message.includes("已重设")) {
          this.closeDialog(); this.id.value = account; this.pass.value = "";
          this.app.message(r.message, () => this.pass.focus());
        } else this.say(r.message);
      }
    } catch (e) {
      this.say((e as Error).message);
    } finally {
      this.busy = false;
    }
  }

  /** 登录成功后留下服务端发的令牌；换掉的旧令牌（别的帐号的、以前记住的）叫服务端作废 */
  private keepToken(account: string, token: string, remember: boolean) {
    const old = forgetToken().filter((t) => t !== token);
    if (old.length) this.app.revokeTokens(old);
    if (token) saveToken({ account, token, remember });
  }

  private async submit(kind: "Login") {
    if (this.busy) return;
    const account = this.id.value.trim(), password = this.pass.value;
    if (!account || !password) { this.app.message("请输入账号和密码！"); return; }
    if (password.length < 8 || password.length > 64) { this.app.message("密码要 8–64 位。"); return; }
    this.busy = true;
    try {
      const net = await this.app.connect();
      net.send({ t: kind, account, password, remember: this.remember }); // 明文经 WSS 送出，服务端只存 Argon2id 杂凑
      const r = await net.once("AuthResult");
      if (!r.ok) { this.app.message(r.message); return; }
      try { if (this.rememberAccount) localStorage.setItem("sa-account", account); else localStorage.removeItem("sa-account"); } catch {}
      this.keepToken(account, r.token, r.remember);
      const list = await net.once("ServerList");
      this.app.groups = list.groups;
      this.app.go(new LineScreen(this.app));
    } catch (e) {
      this.app.message((e as Error).message);
    } finally {
      this.busy = false;
    }
  }
}

// ---------------------------------------------------------------------------
// 选择大区与线路：标题背景上的九宫格窗口，每列 4 项，黄色文字，最后一项是「回上一页」。

export class LineScreen implements Screen {
  private app: App;
  private group = -1;
  private busy = false;
  constructor(app: App) { this.app = app; }

  frame() {
    const ui = this.app.ui, groups = this.app.groups;
    ui.coverImage(CG.TITLE);
    const items = this.group < 0 ? groups.map((g) => g.name) : groups[this.group].lines.map((l) => l.name);
    const counts = this.group < 0 ? [] : groups[this.group].lines.map((l) => l.online);
    const rows = (items.length >> 2) + 1;
    // MakeWindowDisp 的 800×600 修正：x > 40 时右移 DISPLACEMENT_X/2，y > 40 时下移 DISPLACEMENT_Y/2
    const x = [256, 192, 128, 64][Math.min(rows, 4) - 1] + 80, y = 270 + 60;
    ui.window(x, y, rows * 2, 3);
    const tx = x + 22, ty = y + 28;
    items.forEach((name, i) => {
      const ix = tx + (i >> 2) * 128, iy = ty + (i % 4) * 25;
      if (ui.textButton(ix, iy, name, FONT.YELLOW, `item${i}`)) this.pick(i);
      if (this.group >= 0) ui.text(ix + 70, iy, `${counts[i]}人`, FONT.GREEN);
    });
    if (ui.textButton(tx + (items.length >> 2) * 128, ty + 75, "  回上一页  ", FONT.YELLOW, "back")) {
      if (this.group < 0) {
        // 回登录页等于登出这个帐号：这个分页的断线重连令牌作废（记住我的留着，登录页取消勾选才忘掉）
        saveResume(null);
        const t = loadToken();
        if (t && !t.remember) { forgetToken(); this.app.revokeTokens([t.token]); }
        this.app.disconnect(); this.app.go(new LoginScreen(this.app));
      }
      else this.group = -1;
    }
    ui.bottomLine = this.group < 0 ? "请选择大区。" : "请选择线路。";
  }

  private async pick(i: number) {
    if (this.group < 0) { this.group = i; return; }
    if (this.busy || !this.app.net) return;
    this.busy = true;
    const net = this.app.net, line = this.app.groups[this.group].lines[i];
    try {
      net.send({ t: "SelectLine", id: line.id });
      // 線俾 Admin 關咗：server 回 Error（main.ts 會彈訊息，經 i18n 顯示），留喺選線畫面
      const sel = await Promise.race([
        net.once("LineSelected"),
        net.once("Error").then((e) => { throw new Error(e.message); }),
      ]);
      this.app.lineName = sel.name; this.app.lineId = sel.id;
      net.send({ t: "CharList" });
      await net.once("CharListResult");
      this.app.go(new CharSelectScreen(this.app));
    } catch {
      // 錯誤訊息已由 Error 處理彈出；唔好卡住 busy
    } finally {
      this.busy = false;
    }
  }
}

// ---------------------------------------------------------------------------
// 角色选择：两个栏位，显示头像、名字、等级、耐久/攻击/防御/敏捷/魅力、DP、四属性条、登入次数。

const ATTR_COLORS: [string, string][] = [[SYS.GREEN, SYS.GREEN2], [SYS.AQUA, SYS.AQUA2], [SYS.RED, SYS.RED2], [SYS.YELLOW, SYS.YELLOW2]];

function attrBar(ui: Ui, x1: number, y1: number, value: number, color: [string, string]) {
  if (value <= 0) return;
  const x2 = x1 + value * 8, y2 = y1 + 8;
  ui.box(x1 + 2, y1 + 2, x2 + 2, y2 + 2, color[1], true);
  ui.box(x1 + 1, y1 + 1, x2 + 1, y2 + 1, color[1], true);
  ui.box(x1, y1, x2, y2, color[0], true);
}

/** 原版 sprintf("%3d") 右对齐：每个半角字符约 7 像素 */
function num(ui: Ui, x: number, y: number, v: number, width: number) {
  const s = String(v);
  ui.text(x + (width - s.length) * 7, y, s, FONT.WHITE);
}

// 一页两个角色位（原版的画面）；服务端的 maxChars 超过 2 时可以翻页（额外新功能，原版固定 2 个），翻到哪一页记着，建完角色回来还在那页。
let charPage = 0;

/** 高清石牌標籤：覆蓋背景燒入嘅模糊簡體字，文字按實際像素畫、跟語言繁/簡 */
function hdPlaque(ui: Ui, cx: number, cy: number, w: number, label: string) {
  ui.shape({ x: cx - w / 2, y: cy - 10, w, h: 20, r: 5, fill: ["#d7dcd6", "#9aa39b"], stroke: "rgba(30,34,30,0.8)", lineWidth: 1.5 });
  ui.textCenterRaw(cx, cy - 8, label, "#1440c8", 14);
}
/** 高清按鈕：原圖保留做熱區/底，上面覆蓋石牌形狀 + 高清繁/簡文字 */
function hdButton(ui: Ui, num: number, x: number, y: number, id: string, label: string, color = "#0a7ea8", w = CHAR_BUTTON_W): boolean {
  const clicked = ui.button(num, x, y, id);
  const hover = ui.hovered(id), pressed = hover && ui.mouse.down;
  ui.shape({ x: x - w / 2, y: y - 15 + (pressed ? 1 : 0), w, h: 30, r: 8,
    fill: hover ? ["#e2e7e0", "#aab3aa"] : ["#cfd6cf", "#939d94"], stroke: "rgba(25,28,25,0.9)", lineWidth: 2 });
  ui.textCenterRaw(x, y - 9 + (pressed ? 1 : 0), label, color, 16);
  return clicked;
}

export class CharSelectScreen implements Screen {
  readonly viewportMode = "4:3" as const; // 選角/創角唔改，用返 4:3
  private app: App;
  constructor(app: App) { this.app = app; }

  frame() {
    const ui = this.app.ui, ix = OX, iy = OY;
    ui.nativeImage(CG.CHR_SEL_BG); // 原生置中：燒入標籤跟 640+OFFSET 座標對齊，唔好 cover 放大漂移
    const pages = Math.max(1, Math.ceil(Math.max(this.app.maxChars, this.app.chars.length) / 2));
    charPage = Math.min(charPage, pages - 1);
    if (pages > 1) {
      // 翻页：箭头放在背景图两侧的黑边上（借用宠物窗口的上一只 / 下一只钮），页数写在背景图上方
      if (charPage > 0 && ui.button(CG.PREV_BTN, ix - 30, 300, "chr-prev", CG.PREV_BTN + 1)) charPage--;
      if (charPage < pages - 1 && ui.button(CG.NEXT_BTN, 800 - ix + 30, 300, "chr-next", CG.NEXT_BTN + 1)) charPage++;
      if (ui.hovered("chr-prev") || ui.hovered("chr-next")) ui.bottomLine = "翻到别的角色位。";
      const label = `角色位 第 ${charPage + 1} / ${pages} 页`;
      ui.text(400 - measure(label) / 2, iy - 30, label, FONT.YELLOW);

    }
    for (let i = 0; i < 2; i++) {
      const k = charPage * 2 + i;
      const c = this.app.chars[k], px = i * 304 + ix;
      // 高清標籤覆蓋燒入石牌（空位都畫，背景本身有字）；座標跟數值行對齊，4:3 佈局不變
      const lang = getLang();
      ["level", "hp", "atk", "def", "agi", "charm"].forEach((key, j) =>
        hdPlaque(ui, CHAR_PLATES.left.cx + px, 160 + j * 22 + iy, CHAR_PLATES.left.w, charLabel(key, lang)));
      ["earth", "water", "fire", "wind"].forEach((key, j) =>
        hdPlaque(ui, CHAR_PLATES.attr.cx + px, 181 + j * 22 + iy, CHAR_PLATES.attr.w, charLabel(key, lang)));
      hdPlaque(ui, CHAR_PLATES.dp.cx + px, 270 + iy, CHAR_PLATES.dp.w, charLabel("dp", lang));
      hdPlaque(ui, CHAR_PLATES.logins.cx + px, 292 + iy, CHAR_PLATES.logins.w, charLabel("logins", lang));
      if (c) {
        ui.image(c.face, 169 + px, 84 + iy);
        const w = measure(c.name);
        ui.text(93 + px + (144 - w) / 2, 127 + iy, c.name, FONT.WHITE);
        num(ui, 104 + px, 152 + iy, c.level, 3);
        num(ui, 104 + px, 174 + iy, c.hp, 3);
        num(ui, 104 + px, 196 + iy, c.atk, 3);
        num(ui, 104 + px, 218 + iy, c.def, 3);
        num(ui, 104 + px, 240 + iy, c.agi, 3);
        num(ui, 104 + px, 262 + iy, c.charm, 3);
        num(ui, 188 + px, 262 + iy, c.dp, 8);
        c.attrs.forEach((a, j) => attrBar(ui, 208 + px, 177 + j * 22 + iy, a, ATTR_COLORS[j]));
        num(ui, 156 + px, 284 + iy, Math.min(c.logins, 9999), 4);
        if (hdButton(ui, CG.CHR_SEL_LOGIN_BTN, 100 + px, 342 + iy, `login${i}`, charLabel("login", getLang()))) this.app.enterGame(c.id);
        if (hdButton(ui, CG.CHR_SEL_DEL_BTN, 230 + px, 342 + iy, `del${i}`, charLabel("del", getLang()), "#c81e1e"))
          this.app.confirm(`确定要删除「${c.name}」吗？`, (yes) => { if (yes) this.app.net?.send({ t: "CharDelete", id: c.id }); });
        if (ui.hovered(`login${i}`)) ui.bottomLine = "用这个人物进行游戏。";
        if (ui.hovered(`del${i}`)) ui.bottomLine = "删除这个人物。";
      } else if (k < this.app.maxChars) {

        if (hdButton(ui, CG.CHR_SEL_NEW_BTN, 160 + px, 342 + iy, `new${i}`, charLabel("newChar", getLang()))) this.app.go(new MakeSelectScreen(this.app));
        if (ui.hovered(`new${i}`)) ui.bottomLine = "制作新的人物。";
      }
    }
    if (hdButton(ui, CG.CHR_SEL_BACK_BTN, 320 + ix, 432 + iy, "back", charLabel("back", getLang()), "#c81e1e", CHAR_BACK_W)) this.app.go(new LineScreen(this.app));
    if (ui.hovered("back")) ui.bottomLine = "回到线路选择。";
    ui.text(8, 8, this.app.lineName, FONT.YELLOW);
  }
}

// ---------------------------------------------------------------------------
// 创建角色 1：在村子背景上选 12 种形象之一，再用小窗口改颜色、转方向。

const SEL_SPRITES = [100000, 100020, 100040, 100060, 100080, 100100, 100120, 100140, 100160, 100180, 100200, 100220];
// selectGraLocate（_NEW_WIN_POS_，已是 800×600 坐标）与 selectGraHitArea
const SEL_POS = [[305, 290], [240, 360], [410, 500], [330, 400], [200, 240], [480, 430], [560, 410], [600, 340], [500, 310], [380, 240], [460, 200], [280, 200]];
const SEL_HIT = [[-32, -56, 63, 65], [-21, -72, 42, 88], [-19, -78, 38, 94], [-20, -67, 41, 80], [-30, -80, 60, 100], [-36, -84, 72, 100],
  [-30, -51, 59, 64], [-19, -77, 40, 88], [-18, -72, 34, 83], [-22, -72, 43, 89], [-18, -78, 35, 90], [-20, -76, 40, 90]];

interface MakeState { body: number; color: number[]; dir: number[]; }

export class MakeSelectScreen implements Screen {
  readonly viewportMode = "4:3" as const; // 選角/創角唔改，用返 4:3
  private app: App;
  private state: MakeState;
  private actors: Actor[];
  private selected = -1;
  constructor(app: App, state?: MakeState) {
    this.app = app;
    this.state = state ?? { body: -1, color: Array(12).fill(0), dir: Array(12).fill(0) };
    this.actors = SEL_SPRITES.map((s, i) => new Actor({ id: i, kind: "player", name: "", sprite: s, x: 0, y: 0, dir: 0 }));
  }

  frame(now: number) {
    const ui = this.app.ui, st = this.state;
    ui.coverImage(CG.CHR_MAKE_SEL_BG);
    for (let i = 0; i < 12; i++) {
      const [x, y] = SEL_POS[i], [hx, hy, hw, hh] = SEL_HIT[i], a = this.actors[i];
      a.sprite = SEL_SPRITES[i] + st.color[i] * 5;
      a.dir = st.dir[i];
      const hot = this.selected < 0 && ui.hitBox(x + hx, y + hy, x + hx + hw, y + hy + hh, `chr${i}`, false);
      if (this.selected === i) ui.box(x + hx, y + hy, x + hx + hw, y + hy + hh, SYS.AQUA, false);
      ui.actor(a, x, y, now, hot || this.selected === i);
      if (hot && ui.clicked(`chr${i}`)) this.selected = i;
    }
    if (this.selected < 0) {
      ui.bottomLine = "请选择一个人物。";
      if (hdButton(ui, CG.CHR_MAKE_BACK_BTN, 64, 520, "back", charLabel("back", getLang()), "#c81e1e", CHAR_BACK_W)) this.app.go(new CharSelectScreen(this.app));
      if (ui.hovered("back")) ui.bottomLine = "回到前一个画面。";
      return;
    }
    // selCharGraColorWin：(496, 41) 的 2×3 窗口，800×600 下修正为 (656, 101)
    const wx = 656, wy = 101, i = this.selected;
    ui.window(wx, wy, 2, 3, "colorwin");
    const items = ["   决定   ", " 改变颜色 ", " 转动方向 ", "   取消   "];
    const hints = ["决定目前所选择的人物。", "改变人物的颜色。", "转动人物的方向。", "回到选择人物的画面。"];
    items.forEach((t, k) => {
      if (ui.textButton(wx + 22, wy + k * 22 + 32, t, FONT.YELLOW, `menu${k}`)) {
        if (k === 0) { st.body = i; this.app.go(new MakeEditScreen(this.app, st)); }
        if (k === 1) st.color[i] = (st.color[i] + 1) % 4;
        if (k === 2) st.dir[i] = (st.dir[i] + 1) % 8;
        if (k === 3) this.selected = -1;
      }
      if (ui.hovered(`menu${k}`)) ui.bottomLine = hints[k];
    });
  }
}

// ---------------------------------------------------------------------------
// 创建角色 2：姓名、长相（眼睛/嘴巴）、基本状态 20 点、属性 10 点（editCharParam，640×480 坐标）。

class EditState {
  name = "";
  eye = 0; mouth = 0;
  stat = [10, 10, 0, 0];   // 体力 腕力 耐力 速度：原版初始 10/10/0/0，剩余 0
  statPoint = 0;
  attr = [0, 0, 0, 0];     // 地 水 火 风
  attrPoint = 10;
}

const STAT_POS = [[111, 250], [111, 278], [111, 305], [111, 334]];
const ATTR_POS = [[297, 255], [297, 279], [297, 303], [297, 327]];
const STAT_HINTS = ["这项主要与耐久力有关。", "这项主要与攻击力有关。", "这项主要与防御力有关。", "这项主要与战斗时的行动顺序有关。"];
const ATTR_HINTS = ["地属性。与水属性的对手战斗时较为有利。", "水属性。与火属性的对手战斗时较为有利。",
  "火属性。与风属性的对手战斗时较为有利。", "风属性。与地属性的对手战斗时较为有利。"];

export class MakeEditScreen implements Screen {
  readonly viewportMode = "4:3" as const; // 選角/創角唔改，用返 4:3
  private app: App;
  private make: MakeState;
  private st: EditState;
  private nameBox!: InputBox;
  constructor(app: App, make: MakeState, st = new EditState()) {
    this.app = app;
    this.make = make;
    this.st = st;
  }

  enter() {
    this.nameBox = new InputBox(this.app.canvas, 104 + OX, 102 + OY, 150, 16, { maxLength: 8 });
    this.nameBox.value = this.st.name;
    setTimeout(() => this.nameBox.focus(), 0);
  }
  leave() { this.st.name = this.nameBox.value; this.nameBox.remove(); }

  get face() {
    return CG.CHR_MAKE_FACE + this.make.body * 100 + this.make.color[this.make.body] * 25 + this.st.eye * 5 + this.st.mouth;
  }

  frame() {
    const ui = this.app.ui, st = this.st, body = this.make.body;
    const P = (x: number, y: number): [number, number] => [x + OX, y + OY];
    ui.nativeImage(CG.CHR_MAKE_BG); // 同選角：640 座標畫面，背景原生置中對齊
    ui.image(body === 0 || body === 6 ? CG.CHR_MAKE_NOSE_SEL : CG.CHR_MAKE_EYE_SEL, ...P(320, 240));
    ui.image(this.face, ...P(93, 172));
    // 长相：第 0 行眼睛（豆丁两种为鼻子），第 1 行嘴巴，各 0..4 循环
    for (let i = 0; i < 2; i++) {
      const key = i === 0 ? "eye" : "mouth";
      if (ui.button(CG.PREV_BTN, ...P(156, 172 + i * 24), `${key}-`, CG.PREV_BTN_DOWN)) st[key] = (st[key] + 4) % 5;
      if (ui.button(CG.NEXT_BTN, ...P(260, 172 + i * 24), `${key}+`, CG.NEXT_BTN_DOWN)) st[key] = (st[key] + 1) % 5;
      if (ui.hovered(`${key}-`) || ui.hovered(`${key}+`))
        ui.bottomLine = i === 0 ? (body === 0 || body === 6 ? "改变鼻子的形状。" : "改变眼睛的形状。") : "改变嘴巴的形状。";
    }
    // 基本状态
    num(ui, ...P(161, 224), st.statPoint, 3);
    STAT_POS.forEach(([x, y], i) => {
      num(ui, ...P(x, y), st.stat[i], 3);
      if (ui.button(CG.PREV_BTN, ...P(x + 51, y + 8), `s${i}-`, CG.PREV_BTN_DOWN) && st.stat[i] > 0) { st.stat[i]--; st.statPoint++; }
      if (ui.button(CG.NEXT_BTN, ...P(x + 87, y + 8), `s${i}+`, CG.NEXT_BTN_DOWN) && st.statPoint > 0) { st.stat[i]++; st.statPoint--; }
      if (ui.hovered(`s${i}-`) || ui.hovered(`s${i}+`)) ui.bottomLine = STAT_HINTS[i];
    });
    // 属性：相克（地-火、水-风）的一方有点数时，另一方的按钮不显示
    num(ui, ...P(350, 224), st.attrPoint, 3);
    ATTR_POS.forEach(([x, y], i) => {
      attrBar(ui, ...P(x, y), st.attr[i], ATTR_COLORS[i]);
      const opp = i < 2 ? i + 2 : i - 2;
      if (st.attr[opp] !== 0) return;
      if (ui.button(CG.PREV_BTN, ...P(x + 101, y + 5), `a${i}-`, CG.PREV_BTN_DOWN) && st.attr[i] > 0) { st.attr[i]--; st.attrPoint++; }
      if (ui.button(CG.NEXT_BTN, ...P(x + 137, y + 5), `a${i}+`, CG.NEXT_BTN_DOWN)) {
        if (st.attrPoint > 0) { st.attr[i]++; st.attrPoint--; }
        else {
          // 点数用完时从另一种属性挪一点过来（原版行为）
          const from = st.attr.findIndex((v, k) => k !== i && v > 0);
          if (from >= 0) { st.attr[from]--; st.attr[i]++; }
        }
      }
      if (ui.hovered(`a${i}-`) || ui.hovered(`a${i}+`)) ui.bottomLine = ATTR_HINTS[i];
    });
    if (hdButton(ui, CG.CHR_MAKE_OK_BTN, 320 + OX, 410 + OY, "ok", charLabel("ok", getLang()))) this.ok();
    if (hdButton(ui, CG.CHR_MAKE_BACK_BTN, 420 + OX, 410 + OY, "back", charLabel("back", getLang()), "#c81e1e", CHAR_BACK_W)) this.app.go(new MakeSelectScreen(this.app, this.make));
    if (ui.hovered("ok")) ui.bottomLine = "决定人物的设定。";
    if (ui.hovered("back")) ui.bottomLine = "回到前一个画面。";
    if (!ui.bottomLine) ui.bottomLine = "设定姓名、长相、基本状态与属性。";
  }

  private ok() {
    const name = this.nameBox.value.trim(), st = this.st;
    // 原版的检查顺序与提示（editCharParamProcNo 100..108）
    if (!name) return this.app.message("没有输入名字！");
    if (st.statPoint > 0) return this.app.message("请将状态的点数分配完毕！");
    if (st.attrPoint > 0) return this.app.message("请将属性的点数分配完毕！");
    if (this.app.chars.some((c) => c.name === name)) return this.app.message("已经有同名的人物存在了！");
    if (/\s/.test(this.nameBox.value) || /\s/.test(name)) return this.app.message("名字里面不可以有空白！");
    if (isReservedName(name)) return this.app.message(RESERVED_MESSAGE);
    st.name = name;
    this.app.go(new HomeTownScreen(this.app, this.make, st, this.face));
  }
}

// ---------------------------------------------------------------------------
// 创建角色 3：在地图上选出身地（selHomeTown），然后创建并直接进入游戏。

const TOWN_TEXT = [
  ["位在萨伊那斯的东边，", "是四个村子中最大", "也是最整齐的村子。"],
  ["位在萨伊那斯的西边", "面向美丽海滩的村子。"],
  ["位在加鲁卡的东边，", "四周被森林围绕着", "绿意盎然的村子。"],
  ["位在加鲁卡的西边。", "村子是在好几个小小", "的岛上建立起来的。"],
];

export class HomeTownScreen implements Screen {
  readonly viewportMode = "4:3" as const; // 選角/創角唔改，用返 4:3
  private app: App;
  private make: MakeState;
  private st: EditState;
  private face: number;
  private busy = false;
  constructor(app: App, make: MakeState, st: EditState, face: number) {
    this.app = app; this.make = make; this.st = st; this.face = face;
  }

  frame() {
    const ui = this.app.ui;
    ui.nativeImage(CG.CHR_MAKE_SEL2_BG); // 同選角：640 座標畫面，背景原生置中對齊
    let hot = -1;
    for (let i = 0; i < 4; i++) {
      // 四个村名图都以画面中心为锚点，本身就是热区
      if (ui.image(CG.CHR_MAKE_HOME_NAME0 + i, 400, 300, `town${i}`)) hot = i;
      if (ui.clicked(`town${i}`)) this.create(i);
    }
    const back = hdButton(ui, CG.CHR_MAKE_BACK_BTN, 675, 450, "back", charLabel("back", getLang()), "#c81e1e", CHAR_BACK_W);
    if (back) this.app.go(new MakeEditScreen(this.app, this.make, this.st));
    const tx = 390 + OX, ty = OY;
    if (hot >= 0) {
      ui.text(454 + OX, 135 + ty, HOMETOWNS[hot], FONT.BLUE);
      TOWN_TEXT[hot].forEach((line, k) => ui.text(tx - 4, 158 + k * 20 + ty, line, FONT.BLUE));
    } else {
      ui.text(tx, 176 + ty, ui.hovered("back") ? "回到前一个画面。" : "请选择出身地。", FONT.BLUE);
    }
  }

  private async create(town: number) {
    const net = this.app.net;
    if (this.busy || !net) return;
    this.busy = true;
    const st = this.st, body = this.make.body;
    net.send({
      t: "CharCreate", name: st.name, sprite: SEL_SPRITES[body] + this.make.color[body] * 5, face: this.face,
      vital: st.stat[0], str: st.stat[1], tgh: st.stat[2], dex: st.stat[3],
      earth: st.attr[0], water: st.attr[1], fire: st.attr[2], wind: st.attr[3], hometown: town,
    });
    const r = await net.once("CharCreateResult");
    this.busy = false;
    if (!r.ok) { this.app.message(r.message, () => this.app.go(new CharSelectScreen(this.app))); return; }
    await net.once("CharListResult");
    this.app.enterGame(r.id); // 原版创建后直接以新角色登入（PROC_CHAR_LOGIN_START）
  }
}
