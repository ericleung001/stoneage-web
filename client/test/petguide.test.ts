// 可捉寵物／騎證指南測試。運行：node client/test/petguide.test.ts
import { CERTIFICATE_LINES, PET_GUIDE, captureDifficulty, filterPetGuide, petGuideLines } from "../src/petguide.ts";
import { GUIDE_SECTIONS, LOGIN_ANNOUNCE, wrapGuideText } from "../src/guide.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

ok(PET_GUIDE.length === 306, "306種");
ok(PET_GUIDE.filter((s) => s.available).length === 302, "302種遇得到");
ok(PET_GUIDE.filter((s) => !s.available).length === 4, "4種暫時遇不到有標示");
ok(PET_GUIDE.every((s) => s.name && s.locs.length >= 1 && s.locs.length <= 3), "每種有名同主要地點");
const black = PET_GUIDE.find((s) => s.name === "邦浦洛斯")!;
ok(black.locs[0].place === "吉鲁岛" && black.locs[0].lvMin === 1 && black.locs[0].x1 === 393, "黑人龍吉魯島Lv1地點");
ok(filterPetGuide("邦浦洛斯").some((s) => s.name === "邦浦洛斯"), "簡體搜尋");
ok(filterPetGuide("巴朵蘭恩").some((s) => s.name === "巴朵兰恩"), "繁體搜尋巴朵蘭恩");
ok(filterPetGuide("吉魯島").length > 0, "繁體地點搜尋");
ok(captureDifficulty(11) === "易捉" && captureDifficulty(-30) === "近乎捉不到", "捕捉難度分級");
ok(PET_GUIDE.some((s) => s.need.length > 0), "需帶道具標示");
ok(PET_GUIDE.every((s) => petGuideLines(s)[0].length <= 34), "標題唔溢出");
// 每頁4隻高度唔出窗（內容區約340px）
let maxPage = 0;
for (let i = 0; i < PET_GUIDE.length; i += 4) {
  let h = 0;
  for (const s of PET_GUIDE.slice(i, i + 4)) h += 16 + wrapGuideText(petGuideLines(s)[1], 27).length * 15 + 2;
  maxPage = Math.max(maxPage, h);
}
ok(maxPage <= 298, `每頁高度 ${maxPage}<=298`);
const certs = CERTIFICATE_LINES.join("");
for (const kw of ["新手包送", "左迪洛斯", "巴朵兰恩", "驯兽机暴", "5转", "免证书", "姆伊", "奇宝", "未开放", "格尔格"])
  ok(certs.includes(kw), `騎證包含「${kw}」`);
const guideText = GUIDE_SECTIONS.flatMap((s) => s.lines).join("") + LOGIN_ANNOUNCE.flatMap(([, b]) => b).join("");
ok(guideText.includes("姆伊、奇宝") && guideText.includes("先留住不要用"), "姆伊奇寶講法已修正");
ok(!guideText.includes("卡卡金宝、姆伊、奇宝；已开角色登入也会补送一次。捉到对应宠物"), "舊騎乘講法已移除");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
