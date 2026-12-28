// 每日登入獎勵與禮包碼窗口（額外新功能，系統窗口「獎勵/禮包」進入）：
// 狀態全部由服務端算（RewardStatus：香港日期、連續天數、今日領了沒有、獎勵表），
// 客戶端只顯示與送出領取 / 兌換請求，派什麼、能不能領都由服務端決定。

import type { S2CRewardStatus } from "./proto.gen.ts";
import { FONT, InputBox, measure, type Ui } from "./ui.ts";

/** 把玩家輸入的禮包碼正規化（去空白 / 連字號、大寫、去 SA 前綴）；格式不對回空字串。與服務端同一規則。 */
export function normalizeGiftCode(s: string): string {
  const t = s.toUpperCase().trim().replace(/[-\s]/g, "").replace(/^SA/, "");
  return /^[0-9A-HJKMNP-TV-Z]{20}$/.test(t) ? t : "";
}

/** GM 回覆裡的禮包碼明文行（不存進 GM 記錄的 localStorage）。 */
export function isGiftCodeReply(text: string): boolean {
  return text.startsWith("【禮包碼】");
}

export interface RewardHost {
  ui: Ui;
  canvas: HTMLCanvasElement;
  chat(text: string, color: string): void;
  req(): void;              // RewardReq：要最新狀態
  claim(): void;            // RewardClaim：領今日獎勵
  redeem(code: string): void; // GiftRedeem：兌換禮包碼
}

const W = 7, H = 9; // 448×432
const X = (800 - W * 64) / 2, Y = (600 - H * 48) / 2;

export class RewardWindow {
  open = false;
  private status: S2CRewardStatus | null = null;
  private box: InputBox | null = null;
  private host: RewardHost;

  constructor(host: RewardHost) { this.host = host; }

  setStatus(m: S2CRewardStatus) {
    this.status = m;
    if (m.message.includes("兌換成功") && this.box) this.box.value = "";
  }

  toggle() { if (this.open) this.close(); else this.show(); }

  show() {
    this.open = true;
    this.status = null;
    this.host.req();
    this.removeBox();
    this.box = new InputBox(this.host.canvas, X + 36, Y + 344, 250, 16, { maxLength: 32, placeholder: "SA-XXXXX-XXXXX-XXXXX-XXXXX" });
    this.box.el.addEventListener("keydown", (e) => {
      e.stopPropagation();
      if (e.key === "Enter") this.submit();
      if (e.key === "Escape") this.close();
    });
  }

  close() { this.open = false; this.removeBox(); }
  leave() { this.close(); }
  private removeBox() { this.box?.remove(); this.box = null; }

  private submit() {
    const raw = this.box?.value ?? "";
    if (!normalizeGiftCode(raw)) {
      this.host.chat("禮包碼格式不對（SA-XXXXX-XXXXX-XXXXX-XXXXX）。", FONT.RED);
      return;
    }
    this.host.redeem(raw.trim());
  }

  frame(rects: [number, number, number, number][], esc: boolean) {
    if (!this.open) return;
    if (esc) { this.close(); return; }
    const ui = this.host.ui, x = X, y = Y, st = this.status;
    ui.window(x, y, W, H, "reward-wnd");
    rects.push([x, y, x + W * 64, y + H * 48]);
    ui.box(x + 22, y + 22, x + W * 64 - 22, y + H * 48 - 10, "rgba(0,0,0,0.45)", true);
    const tx = x + 36;
    let ty = y + 40;
    ui.text(tx, ty, "每日登入獎勵", FONT.YELLOW);
    if (st?.today) ui.text(x + W * 64 - 36 - measure(st.today), ty, st.today, FONT.GRAY);
    ty += 26;
    if (!st) {
      ui.text(tx, ty, "讀取中…", FONT.GRAY);
    } else if (!st.enabled) {
      ui.text(tx, ty, "每日登入獎勵未開放。", FONT.GRAY);
      ty += 24;
    } else {
      ui.text(tx, ty, st.claimed
        ? `連續登入第 ${st.streak} 日，今日已領取，明天再來。`
        : `連續登入第 ${st.streak} 日，今日（第 ${st.day} 日獎勵）還沒領。`, FONT.WHITE);
      ty += 26;
      // 獎勵表：今日那一項標黃，已領的今日項標綠；表太長就分兩欄
      const cols = st.rewards.length > 9 ? 2 : 1;
      const rows = Math.ceil(st.rewards.length / cols);
      st.rewards.forEach((r, i) => {
        const day = i + 1, isToday = day === st.day;
        const label = `第 ${day} 日：${r}${isToday ? (st.claimed ? "　（已領）" : "　（今日）") : ""}`;
        ui.text(tx + 12 + Math.floor(i / rows) * 196, ty + (i % rows) * 21, label,
          isToday ? (st.claimed ? FONT.GREEN : FONT.YELLOW) : FONT.GRAY);
      });
      ty += rows * 21;
      ty += 6;
      if (!st.claimed && ui.text(tx + 12, ty, "【 領取今日獎勵 】", FONT.GREEN, "reward-claim")) {
        this.host.claim();
      }
      ty += 28;
    }
    // 禮包碼兌換（每日獎勵關了也能兌換）
    const gy = y + 318;
    ui.text(tx, gy, "禮包碼兌換", FONT.YELLOW);
    ui.box(x + 32, gy + 22, x + 292, gy + 44, "rgba(255,255,255,0.35)", false);
    if (ui.hitBox(x + 32, gy + 22, x + 292, gy + 44, "gift-input", false) && ui.clicked("gift-input")) this.box?.focus();
    if (ui.text(x + 304, gy + 26, "【 兌換 】", FONT.GREEN, "gift-redeem")) this.submit();
    if (st?.message) {
      const ok = st.message.includes("成功") || st.message.includes("每日登入獎勵（");
      ui.text(tx, gy + 56, st.message, ok ? FONT.GREEN : FONT.RED);
    }
    if (ui.text(x + W * 32 - 28, y + H * 48 - 36, "關　閉", FONT.AQUA, "reward-close")) this.close();
  }
}
