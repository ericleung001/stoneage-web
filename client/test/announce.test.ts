// 登入公告外置檔測試。運行：node client/test/announce.test.ts
import { loadAnnounce, parseAnnounce } from "../src/announce.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const good = { pages: [["标题", ["第一行", "<script>alert(1)</script>"]], ["第二页", ["内容"]]] };
const parsed = parseAnnounce(good, "zh-Hans");
ok(parsed?.length === 2 && parsed[0][0] === "标题", "pages 格式解析");
ok(parsed?.[0][1][1] === "<script>alert(1)</script>", "HTML 字串只當純文字保留（canvas 繪製，唔執行）");

// 繁簡分開寫時按語言揀；冇該語言就用 pages
const both = { "zh-Hant": [["繁體", ["繁"]]], "zh-Hans": [["简体", ["简"]]], pages: [["通用", ["通"]]] };
ok(parseAnnounce(both, "zh-Hant")?.[0][0] === "繁體", "繁體揀 zh-Hant");
ok(parseAnnounce(both, "zh-Hans")?.[0][0] === "简体", "簡體揀 zh-Hans");
ok(parseAnnounce({ pages: both.pages }, "zh-Hant")?.[0][0] === "通用", "冇分語言用 pages");

// 爛格式全部回 null（用內置公告）
for (const bad of [null, 42, "x", {}, { pages: [] }, { pages: [["只有標題"]] },
  { pages: [[123, ["行"]]] }, { pages: [["題", [123]]] }, { pages: [["題", []]] },
  { pages: Array(21).fill(["題", ["行"]]) }])
  ok(parseAnnounce(bad, "zh-Hans") === null, `爛格式回 null：${JSON.stringify(bad)?.slice(0, 30)}`);

// 控制字元清走、超長截斷
const dirty = parseAnnounce({ pages: [["題\u0000目", ["行\u001f".repeat(200)]]] }, "zh-Hans");
ok(dirty?.[0][0] === "題目" && (dirty?.[0][1][0].length ?? 999) <= 500, "控制字元清走+超長截斷");

// loadAnnounce：no-store + 時間戳；404/網絡錯回 null
let seenUrl = "", seenCache = "";
const fakeFetch = async (url: string, init?: RequestInit) => {
  seenUrl = url; seenCache = String(init?.cache);
  return { ok: true, json: async () => good } as Response;
};
const loaded = await loadAnnounce("zh-Hans", fakeFetch as typeof fetch, 12345);
ok(loaded?.length === 2 && seenUrl === "announce.json?t=12345" && seenCache === "no-store", "fetch 用 no-store+時間戳防快取");
ok(await loadAnnounce("zh-Hans", (async () => ({ ok: false })) as typeof fetch) === null, "404 回 null 用內置");
ok(await loadAnnounce("zh-Hans", (async () => { throw new Error("net"); }) as typeof fetch) === null, "網絡錯回 null 用內置");
ok(await loadAnnounce("zh-Hans", (async () => ({ ok: true, json: async () => { throw new Error("bad json"); } })) as typeof fetch) === null, "爛 JSON 回 null 用內置");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
