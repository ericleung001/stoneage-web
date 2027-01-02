// 可捉寵物／騎證指南資料邏輯（資料由 scripts/gen-petguide.mjs 生成）。
import { PET_GUIDE, type PetGuideEntry } from "./petguide-data.ts";
import { toSimplified, toTraditional } from "./i18n.ts";

export { PET_GUIDE, type PetGuideEntry };
export const PETGUIDE_PAGE = 4;

export function filterPetGuide(query: string): PetGuideEntry[] {
  const q = query.trim().toLowerCase();
  if (!q) return PET_GUIDE;
  const qs = toSimplified(q), qt = toTraditional(q);
  return PET_GUIDE.filter((s) => {
    const hay = [s.name, ...s.locs.map((l) => l.place)].join(" ").toLowerCase();
    return hay.includes(q) || toSimplified(hay).includes(qs) || toTraditional(hay).includes(qt);
  });
}

export function captureDifficulty(get: number): string {
  if (get >= 9) return "易捉";
  if (get >= 5) return "普通";
  if (get >= 1) return "难捉";
  if (get >= -1) return "极难";
  return "近乎捉不到";
}

export function encounterRarity(score: number): string {
  if (score >= 0.2) return "常见";
  if (score >= 0.05) return "普通";
  if (score >= 0.01) return "少见";
  return "稀有";
}

export function petGuideLines(s: PetGuideEntry): [string, string] {
  const lv = s.lvMin === s.lvMax ? `Lv.${s.lvMin}` : `Lv.${s.lvMin}-${s.lvMax}`;
  const head = `${s.name}　${lv}　捕捉:${captureDifficulty(s.get)}${s.available ? "" : "　【目前遇不到】"}${s.need.length ? `　需带:${s.need.join("、")}` : ""}`;
  const locs = s.locs.map((l) =>
    `${l.place}(${l.x1},${l.y1}-${l.x2},${l.y2}) Lv.${l.lvMin}${l.lvMax !== l.lvMin ? `-${l.lvMax}` : ""} ${encounterRarity(l.score)}${l.note ? ` ${l.note}` : ""}`).join("；");
  return [head, locs + (s.places > s.locs.length ? `；等${s.places}处` : "")];
}

/** 騎證：只列真正拎得到嘅；冇來源／未支援嘅講明未開放，唔好誤導玩家去刷。 */
export const CERTIFICATE_LINES: string[] = [
  "【新手包送】拉奇鲁哥、朵拉比斯、玛恩摩洛斯、卡达鲁卡斯、蓝人龙、卡卡金宝骑乘书：新角色第一次登入派，已开角色登入补送一次。用掉学会后，宠物忠诚100即可骑。",
  "【庄园】左迪洛斯（蓝暴）：光明守护精灵家族入庄园找秘书拎书。巴朵兰恩（红暴）：黑暗守护精灵家族入庄园找秘书拎书。先要是占领庄园的家族成员，或用邀请函／通行证入场；旧证明石跟自己家族守护精灵学。",
  "【机暴】帖拉所伊朵机暴骑乘学习同意书：5转或6转后去萨姆吉尔庄园坐标(23,20)找「驯兽机暴」领取；未5转领不到，领过不会再派。",
  "【免证书】四色老虎按人物颜色骑对应颜色；雷龙类按人物形象配对。免证书不等于免条件：仍要忠诚100、骑乘课程等级够、宠物最多比人高10级、转生宠不能骑。",
  "【未开放／未支援】姆伊、奇宝骑乘书新手包有送，但目前骑乘名单未支援这两只，学了也骑不到，先留住不要用。",
  "【未开放】格尔格、史卡鲁、罗多克雷、佩露夏、斑尼迪克等骑乘书目前没有取得来源，刷怪、任务、商店都拿不到，不要花时间找。",
  "道具表里其他骑乘书／同意书多是旧版残留：没有来源，或证书位与现行骑乘名单对不上，一律当未开放；开放时会公告并更新这页。",
  "不知道还差什么：宠物窗口详细资料第一行会写这只能不能骑、还缺哪些条件。",
];
