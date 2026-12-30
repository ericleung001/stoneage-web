// 登入公告外置檔：服務端每次請求即時讀 announce.json（config announceFile，
// 預設 repo 根目錄 announce.json，唔喺 client/dist 入面，部署覆寫 dist 唔會冚走）。
// 改公告只需改嗰個檔，唔使重啟服務端、唔使 rebuild；玩家重新整理登入頁就見到新版。
// 格式（純文字，canvas 繪製，唔經 HTML，冇注入問題）：
//   { "pages": [["標題", ["一行", "另一行"]], ...] }
// 亦可分繁簡：{ "zh-Hant": [...pages], "zh-Hans": [...pages] }；
// 只寫 pages 時當簡體源文字，繁體模式經 i18n 顯示轉換（同內置公告一致）。
// 攞唔到／格式唔啱就用返內置 LOGIN_ANNOUNCE，登入頁永遠有公告睇。

import type { Lang } from "./i18n.ts";

export type AnnouncePages = [string, string[]][];

const MAX_PAGES = 20;
const MAX_LINES = 50;
const MAX_TITLE = 80;
const MAX_LINE = 500;

function cleanText(v: unknown, max: number): string | null {
  if (typeof v !== "string") return null;
  // 去控制字元（保留一般文字）；超長截斷，唔俾一個爛檔整爆版面
  const s = v.replace(/[\u0000-\u001f\u007f]/g, "").trim();
  return s ? s.slice(0, max) : null;
}

function parsePages(v: unknown): AnnouncePages | null {
  if (!Array.isArray(v) || v.length === 0 || v.length > MAX_PAGES) return null;
  const pages: AnnouncePages = [];
  for (const page of v) {
    if (!Array.isArray(page) || page.length !== 2) return null;
    const title = cleanText(page[0], MAX_TITLE);
    if (!title || !Array.isArray(page[1]) || page[1].length === 0 || page[1].length > MAX_LINES) return null;
    const lines: string[] = [];
    for (const line of page[1]) {
      const s = cleanText(line, MAX_LINE);
      if (!s) return null;
      lines.push(s);
    }
    pages.push([title, lines]);
  }
  return pages;
}

/** 驗證 announce.json 內容；唔啱格式回 null（用內置公告）。 */
export function parseAnnounce(data: unknown, lang: Lang): AnnouncePages | null {
  if (!data || typeof data !== "object") return null;
  const obj = data as Record<string, unknown>;
  return parsePages(obj[lang]) ?? parsePages(obj.pages);
}

/** 攞外置公告原始 JSON（no-store + 時間戳防快取）；任何失敗回 null。渲染時先 parseAnnounce，語言切換即時跟。 */
export async function loadAnnounceData(
  fetchFn: typeof fetch = fetch,
  now: number = Date.now(),
): Promise<unknown> {
  try {
    const res = await fetchFn(`announce.json?t=${now}`, { cache: "no-store" });
    if (!res.ok) return null;
    return await res.json();
  } catch {
    return null;
  }
}

/** 攞外置公告並按語言解析；任何失敗回 null。 */
export async function loadAnnounce(
  lang: Lang,
  fetchFn: typeof fetch = fetch,
  now: number = Date.now(),
): Promise<AnnouncePages | null> {
  return parseAnnounce(await loadAnnounceData(fetchFn, now), lang);
}
