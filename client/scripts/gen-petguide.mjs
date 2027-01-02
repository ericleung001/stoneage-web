// 由 gamedata 生成可捉寵物指南資料：node client/scripts/gen-petguide.mjs
// 判定跟 server：enemy PetFlag、encount 優先度（完全被高優先度區遮住嘅區實際遇唔到）、
// group 權重、captureNeeds、新手洞暴龍權重/Get 調整。唔好手改 petguide-data.ts。
import { readFileSync, readdirSync, statSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const repo = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const root = join(repo, "gamedata");
const dec = new TextDecoder("gbk");
const lines = (p) => dec.decode(readFileSync(p)).split(/\r?\n/).map((s) => s.trim()).filter((s) => s && !s.startsWith("#"));
const num = (s, d = 0) => { const m = String(s ?? "").trim().match(/^[+-]?\d+/); return m ? +m[0] : d; };

const temps = new Map();
for (const l of lines(join(root, "battle/enemybase1.txt"))) {
  const c = l.split(","); if (c.length < 39) continue;
  const v = (i) => num(c[6 + i], -1);
  temps.set(v(0), { temp: v(0), name: c[0].trim(), get: v(8) });
}
for (const t of [811, 812, 813, 814]) if (temps.get(t)?.get > 2) temps.get(t).get = 2; // 新手洞暴龍封頂

const enemies = new Map();
for (const l of lines(join(root, "battle/enemy1.txt"))) {
  const c = l.split(","); if (c.length < 14) continue;
  const v = (i) => num(c[3 + i]);
  const e = { id: v(0), temp: v(1), lvMin: v(2), lvMax: v(3), pet: v(10) };
  if (!temps.has(e.temp)) continue;
  if (!e.lvMin) e.lvMin = e.lvMax;
  [e.lvMin, e.lvMax] = [Math.min(e.lvMin, e.lvMax), Math.max(e.lvMin, e.lvMax)];
  enemies.set(e.id, e);
}
const groups = new Map();
for (const l of lines(join(root, "battle/group1.txt"))) {
  const c = l.split(","); if (c.length < 24) continue;
  const v = (i) => num(c[1 + i], -1);
  const g = { id: v(0), appear: v(1), hide: v(2), enemies: [], probs: [] };
  for (let i = 0; i < 10; i++) {
    const id = v(3 + i);
    if (id !== -1 && enemies.has(id)) { g.enemies.push(id); g.probs.push(Math.max(0, v(13 + i))); }
  }
  if (g.enemies.length) groups.set(g.id, g);
}
for (const gid of [1128, 1129]) groups.get(gid)?.enemies.forEach((id, i) => { if (id < 1644 || id > 1647) groups.get(gid).probs[i] = 700; });

const areas = [];
for (const l of lines(join(root, "battle/encount.txt"))) {
  const c = l.split(","); if (c.length < 10) continue;
  const v = (i, d) => i < c.length ? num(c[i], d) : d;
  const a = { floor: v(1, 0), x1: Math.min(v(2, 0), v(4, 0)), x2: Math.max(v(2, 0), v(4, 0)),
    y1: Math.min(v(3, 0), v(5, 0)), y2: Math.max(v(3, 0), v(5, 0)), z: v(9, 0), groups: [], probs: [] };
  for (let i = 0; i < 10; i++) { const gid = v(10 + i, -1); if (gid !== -1) { a.groups.push(gid); a.probs.push(Math.max(0, v(20 + i, -1))); } }
  areas.push(a);
}
function covered(a) {
  const hs = areas.filter((b) => b.floor === a.floor && b.z > a.z && b.x2 >= a.x1 && b.x1 <= a.x2 && b.y2 >= a.y1 && b.y1 <= a.y2);
  if (!hs.length) return false;
  const xs = [...new Set([a.x1, a.x2 + 1, ...hs.flatMap((b) => [Math.max(a.x1, b.x1), Math.min(a.x2, b.x2) + 1])])].sort((x, y) => x - y);
  const ys = [...new Set([a.y1, a.y2 + 1, ...hs.flatMap((b) => [Math.max(a.y1, b.y1), Math.min(a.y2, b.y2) + 1])])].sort((x, y) => x - y);
  for (let i = 0; i < xs.length - 1; i++) for (let j = 0; j < ys.length - 1; j++)
    if (!hs.some((b) => xs[i] >= b.x1 && xs[i] <= b.x2 && ys[j] >= b.y1 && ys[j] <= b.y2)) return false;
  return true;
}

const floors = new Map();
(function walk(d) {
  for (const n of readdirSync(d).sort()) {
    const p = join(d, n);
    if (statSync(p).isDirectory()) { walk(p); continue; }
    const b = readFileSync(p);
    if (b.subarray(0, 6).toString() !== "LS2MAP") continue;
    let show = b.subarray(8, 40); const z = show.indexOf(0); if (z >= 0) show = show.subarray(0, z);
    floors.set(b.readUInt16BE(6), dec.decode(show).split("|")[0].trim());
  }
})(join(root, "map"));

const items = new Map();
for (const l of lines(join(root, "item/itemset6.txt"))) {
  const c = l.split(","); if (c.length < 94) continue;
  const id = num(c[16]); if (!items.has(id)) items.set(id, c[0].trim());
}
const itemName = (id) => items.get(id) ?? `道具${id}`;
// server/internal/world/petfight.go captureNeeds（要帶齊先捉到，捉到後收走）
const captureNeeds = { 524: [2456], 961: [20219], 953: [20223], 962: [20222], 777: [20253], 796: [20247], 812: [20259], 1105: [1690, 1691, 1692], 8: [1810], 145: [2236], 146: [2236] };

const species = new Map();
for (const a of areas) {
  const shadowed = a.z <= 0 || covered(a);
  const gsum = a.probs.reduce((s, x) => s + x, 0);
  a.groups.forEach((gid, gi) => {
    const g = groups.get(gid); if (!g || !a.probs[gi]) return;
    const esum = g.probs.reduce((s, x) => s + x, 0);
    g.enemies.forEach((eid, ei) => {
      const e = enemies.get(eid); if (!e.pet || !g.probs[ei]) return;
      const score = (gsum ? a.probs[gi] / gsum : 0) * (esum ? g.probs[ei] / esum : 0);
      let s = species.get(e.temp);
      if (!s) { s = { temp: e.temp, name: temps.get(e.temp).name, get: temps.get(e.temp).get, lvMin: 999, lvMax: 0, locs: new Map() }; species.set(e.temp, s); }
      if (!shadowed) { s.lvMin = Math.min(s.lvMin, e.lvMin); s.lvMax = Math.max(s.lvMax, e.lvMax); }
      const key = [a.floor, a.x1, a.y1, a.x2, a.y2, e.lvMin, e.lvMax, g.appear, g.hide, shadowed].join(":");
      let loc = s.locs.get(key);
      if (!loc) {
        loc = { floor: a.floor, place: floors.get(a.floor) || `楼层${a.floor}`, x1: a.x1, y1: a.y1, x2: a.x2, y2: a.y2,
          lvMin: e.lvMin, lvMax: e.lvMax, score: 0, shadowed,
          note: [g.appear !== -1 ? `带「${itemName(g.appear)}」才出现` : "", g.hide !== -1 ? `带「${itemName(g.hide)}」不出现` : ""].filter(Boolean).join("；") };
        s.locs.set(key, loc);
      }
      loc.score = Math.max(loc.score, score);
    });
  });
}

const out = [...species.values()].sort((a, b) => a.lvMin - b.lvMin || a.temp - b.temp).map((s) => {
  const locs = [...s.locs.values()];
  const live = locs.filter((l) => !l.shadowed);
  const pick = (live.length ? live : locs).sort((a, b) => a.lvMin - b.lvMin || b.score - a.score);
  // 主要地點：最低等級優先、唔同地圖最多3個
  const main = []; const seenFloor = new Set();
  for (const l of pick) { if (seenFloor.has(l.floor)) continue; seenFloor.add(l.floor); main.push(l); if (main.length === 3) break; }
  return {
    temp: s.temp, name: s.name, get: s.get,
    lvMin: live.length ? s.lvMin : pick[0].lvMin, lvMax: live.length ? s.lvMax : pick[0].lvMax,
    available: live.length > 0, places: new Set(live.map((l) => l.floor)).size,
    need: (captureNeeds[s.temp] ?? []).map(itemName),
    locs: main.map((l) => ({ place: l.place, x1: l.x1, y1: l.y1, x2: l.x2, y2: l.y2, lvMin: l.lvMin, lvMax: l.lvMax, score: +l.score.toFixed(4), note: l.note })),
  };
});
if (out.length !== 306) throw new Error(`species=${out.length}, expected 306`);
const body = `// 由 client/scripts/gen-petguide.mjs 從 gamedata 生成，唔好手改。\n` +
  `export interface PetGuideLoc { place: string; x1: number; y1: number; x2: number; y2: number; lvMin: number; lvMax: number; score: number; note: string; }\n` +
  `export interface PetGuideEntry { temp: number; name: string; get: number; lvMin: number; lvMax: number; available: boolean; places: number; need: string[]; locs: PetGuideLoc[]; }\n` +
  `export const PET_GUIDE: PetGuideEntry[] = ${JSON.stringify(out)};\n`;
writeFileSync(join(repo, "client/src/petguide-data.ts"), body);
console.log(`petguide: ${out.length} species, ${out.filter((s) => s.available).length} available, ${out.filter((s) => !s.available).length} shadowed`);
