// 自動戰鬥補氣測試：運行 node client/test/aismart.test.ts
import { defaultAi } from "../src/ai.ts";
import { AiMemory, smartChoose, type SmartContext } from "../src/aismart.ts";
let fail = 0;
const ok = (c: boolean, w: string) => { console.log(`${c ? "✓" : "✗"} ${w}`); if (!c) fail++; };
const magic = (slot: number, func: string, mp: number, name = "精灵") =>
  ({ slot, name: "装备", memo: "", magic: name, magicFunc: func, magicMp: mp, magicField: 1, magicTarget: 1, magicOption: "50" } as never);
const item = (slot: number, name: string, memo: string) =>
  ({ slot, name, memo, magic: "", magicFunc: "", magicMp: 0, magicField: 0, magicTarget: 0, magicOption: "" } as never);
function choose(mp: number, inv: never[], mpAt = 0, maxMp = 100) {
  const s = defaultAi(); s.escape = false; s.mpAt = mpAt;
  const c: SmartContext = {
    me: 0, first: false, myAtk: 50, pet: null, capturePlace: false, noEscape: true,
    mem: new AiMemory("test"),
    fighters: new Map([
      [0, { slot: 0, name: "我", hp: 100, maxHp: 100, mp, maxMp, level: 20, status: 0, gone: false }],
      [10, { slot: 10, name: "敌", hp: 100, maxHp: 100, mp: 0, level: 10, status: 0, gone: false }],
    ]),
    inv,
  };
  return smartChoose(s, c);
}
const revive = item(9, "复活药", "气绝回复");
const mpPot = item(10, "气力回复药", "气力20前后回复");
// 補血精靈要10MP、得8MP：全額判斷唔夠，要飲氣力藥；復活藥排前面都唔可以誤揀
let r = choose(8, [magic(1, "MAGIC_Recovery", 10), revive, mpPot]);
ok(r.kind === "item" && r.item === 10, "MP8/補血要10：飲氣力藥唔飲復活藥");
// 只有滋潤精靈（OtherRecovery）都要識補氣
r = choose(8, [magic(1, "MAGIC_OtherRecovery", 10), mpPot]);
ok(r.kind === "item" && r.item === 10, "只有滋潤精靈都識補氣");
// MP啱啱夠10：唔使飲藥
r = choose(10, [magic(1, "MAGIC_Recovery", 10), mpPot]);
ok(r.kind === "attack", "MP啱啱夠補血精靈：唔飲藥");
// 只有復活藥、冇氣力藥：唔可以拎復活藥當補氣
r = choose(8, [magic(1, "MAGIC_Recovery", 10), revive]);
ok(r.kind === "attack", "冇氣力藥唔誤飲復活藥");
// 攻擊精靈要10MP、得8MP：全額唔夠就普通攻擊，唔會送出必失敗嘅施法
r = choose(8, [magic(1, "MAGIC_AttMagic", 10, "攻击精灵"), mpPot]);
ok(r.kind === "attack", "攻擊精靈MP全額唔夠：改普通攻擊");
// 補氣百分比同補血分開：MP29/100低過30%就飲，唔使有補血精靈
r = choose(29, [mpPot], 30);
ok(r.kind === "item" && r.item === 10, "補氣30%：MP29%飲氣力藥");
// 啱啱30%唔低過門檻，唔飲
r = choose(30, [mpPot], 30);
ok(r.kind === "attack", "補氣30%：MP啱啱30%唔飲藥");
// 預設0%維持舊行為：冇補血精靈就唔因MP低飲藥
r = choose(5, [mpPot], 0);
ok(r.kind === "attack", "補氣0%：冇補血精靈唔飲藥");
// 百分比門檻都唔可以誤飲復活藥
r = choose(5, [revive], 30);
ok(r.kind === "attack", "補氣百分比唔誤飲復活藥");
console.log(fail ? `${fail} 项失败` : "全部通过");
if (fail) process.exit(1);
