// 防冒充管理員的保留名預檢，與 server/internal/reserved 同步實作（改一邊要改另一邊）。
// 權威檢查在 server；這裡只是即時提示，免得玩家填完整張表才被拒。
// 規則：全形轉半形、轉小寫、去分隔符後，admin/administrator/gamemaster/管理員/管理员
// 子字串封鎖；gm 只封 token 形式（gm、gm01、01gm、gm石器），不誤傷 agm/gmx/magicgm。

const SUBSTRINGS = ["administrator", "gamemaster", "admin", "管理員", "管理员"];
export const RESERVED_MESSAGE = "这个名字保留给管理员，请换一个名字";

function normalize(name: string): string {
  let out = "";
  for (const ch of name.trim()) {
    const c = ch.codePointAt(0)!;
    if (c >= 0xff21 && c <= 0xff3a) out += String.fromCharCode(c - 0xff21 + 0x61);
    else if (c >= 0xff41 && c <= 0xff5a) out += String.fromCharCode(c - 0xff41 + 0x61);
    else if (c >= 0xff10 && c <= 0xff19) out += String.fromCharCode(c - 0xff10 + 0x30);
    else if (ch === "＿") out += "_";
    else out += ch.toLowerCase();
  }
  return out;
}

const isSep = (ch: string) => ch === "_" || ch === "-" || ch === "." || ch === " " || ch === "　";
const isDigit = (s: string) => /^[0-9]+$/.test(s);

export function isReservedName(name: string): boolean {
  const norm = normalize(name);
  if (!norm) return false;
  const stripped = [...norm].filter((ch) => !isSep(ch)).join("");
  if (SUBSTRINGS.some((w) => stripped.includes(w))) return true;
  if (stripped === "gm") return true;
  for (const tok of norm.split(/[_\-. 　]+/).filter(Boolean)) {
    if (tok === "gm") return true;
    if (tok.startsWith("gm") && isDigit(tok.slice(2))) return true;
    if (tok.endsWith("gm") && isDigit(tok.slice(0, -2))) return true;
  }
  const runes = [...stripped];
  for (let i = 0; i + 1 < runes.length; i++) {
    if (runes[i] !== "g" || runes[i + 1] !== "m") continue;
    const beforeOK = i === 0 || !/[a-z]/.test(runes[i - 1]);
    const afterOK = i + 2 >= runes.length || !/[a-z]/.test(runes[i + 2]);
    if (beforeOK && afterOK) return true;
  }
  return false;
}
