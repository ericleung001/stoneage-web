// 底部任務欄（menu bar）高清按鈕：唔再用原版燒入圖片嘅細字按鈕圖，
// 改用 2D overlay 向量繪製（ui.ts shapes + 文字按實際像素畫），闊螢幕唔拉伸、
// 標籤跟登入畫面揀嘅語言（繁體/简体）即時切換。呢個檔案只放純佈局/標籤，方便單元測試。
import type { Lang } from "./i18n.ts";

export interface TaskBarButton {
  id: string;
  hant: string; // 繁體中文標籤
  hans: string; // 简体中文標籤
  hintHant: string;
  hintHans: string;
}

export const TASKBAR_BUTTONS: TaskBarButton[] = [
  { id: "tb-map", hant: "地圖", hans: "地图", hintHant: "地圖（Ctrl+M）", hintHans: "地图（Ctrl+M）" },
  { id: "tb-status", hant: "狀況", hans: "状况", hintHant: "狀況（Ctrl+S）", hintHans: "状况（Ctrl+S）" },
  { id: "tb-pet", hant: "寵物", hans: "宠物", hintHant: "寵物（Ctrl+P）", hintHans: "宠物（Ctrl+P）" },
  { id: "tb-item", hant: "道具", hans: "道具", hintHant: "道具（Ctrl+I）", hintHans: "道具（Ctrl+I）" },
  { id: "tb-mail", hant: "郵件", hans: "邮件", hintHant: "郵件（Ctrl+E）", hintHans: "邮件（Ctrl+E）" },
  { id: "tb-album", hant: "相簿", hans: "相册", hintHant: "相簿（Ctrl+A）", hintHans: "相册（Ctrl+A）" },
  { id: "tb-system", hant: "系統", hans: "系统", hintHant: "系統（Esc）", hintHans: "系统（Esc）" },
];

export function taskBarLabel(btn: TaskBarButton, lang: Lang): string {
  return lang === "zh-Hant" ? btn.hant : btn.hans;
}
export function taskBarHint(btn: TaskBarButton, lang: Lang): string {
  return lang === "zh-Hant" ? btn.hintHant : btn.hintHans;
}

export const TASKBAR_H = 44; // 底欄高（邏輯像素，600 高入面貼底）
export const TASKBAR_Y = 600 - TASKBAR_H;

export interface TaskBarRect { x: number; y: number; w: number; h: number; }

/**
 * 按鈕組置中佈局：底欄全闊，按鈕闊固定唔跟視口拉伸（文字唔變形），
 * 闊螢幕只係兩邊木紋底長啲。800 邏輯闊（直身手機 letterbox）都放得落。
 */
export function taskBarLayout(viewW: number): { bar: TaskBarRect; buttons: TaskBarRect[] } {
  const n = TASKBAR_BUTTONS.length;
  const gap = 8;
  const btnW = Math.min(104, Math.floor((viewW - 24 - gap * (n - 1)) / n));
  const btnH = 34;
  const total = btnW * n + gap * (n - 1);
  const x0 = Math.round((viewW - total) / 2);
  const y = TASKBAR_Y + Math.round((TASKBAR_H - btnH) / 2);
  return {
    bar: { x: 0, y: TASKBAR_Y, w: viewW, h: TASKBAR_H },
    buttons: TASKBAR_BUTTONS.map((_, i) => ({ x: x0 + i * (btnW + gap), y, w: btnW, h: btnH })),
  };
}

// 選角畫面標籤（原版燒入背景石牌，繁簡改唔到）：覆蓋高清石牌 + 向量文字
export const CHAR_LABELS: Record<string, [string, string]> = {
  level: ["等級", "等级"], hp: ["耐久力", "耐久力"], atk: ["攻擊力", "攻击力"],
  def: ["防禦力", "防御力"], agi: ["敏捷力", "敏捷力"], charm: ["魅力", "魅力"],
  earth: ["地屬性", "地属性"], water: ["水屬性", "水属性"], fire: ["火屬性", "火属性"],
  wind: ["風屬性", "风属性"], dp: ["DP", "DP"], logins: ["登入次數", "登入次数"],
  login: ["登入", "登入"], del: ["消除", "消除"], newChar: ["新人物", "新人物"],
  back: ["回上一頁", "回上一页"], ok: ["決定", "决定"],
};
export function charLabel(key: string, lang: Lang): string {
  const p = CHAR_LABELS[key];
  return p ? (lang === "zh-Hant" ? p[0] : p[1]) : key;
}
