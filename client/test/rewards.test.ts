// 每日獎勵 / 禮包碼客戶端純函數測試。運行：node client/test/rewards.test.ts
import { isGiftCodeReply, normalizeGiftCode } from "../src/rewards.ts";
import { redactForLog } from "../src/net.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

ok(normalizeGiftCode("SA-ABCDE-FGHJK-MNPQR-STVWX") === "ABCDEFGHJKMNPQRSTVWX", "完整格式正規化");
ok(normalizeGiftCode("abcde fghjk mnpqr stvwx") === "ABCDEFGHJKMNPQRSTVWX", "小寫加空白正規化");
ok(normalizeGiftCode("ABCDEFGHJKMNPQRSTVWX") === "ABCDEFGHJKMNPQRSTVWX", "無前綴無連字號");
ok(normalizeGiftCode("SA-ABCDE") === "", "太短不合法");
ok(normalizeGiftCode("SA-ABCDE-FGHJK-MNPQR-STVWI") === "", "I 不在字母表（免混淆）");
ok(normalizeGiftCode("") === "", "空字串不合法");
ok(normalizeGiftCode("SA-ABCDE-FGHJK-MNPQR-STVWXY") === "", "太長不合法");

ok(isGiftCodeReply("【禮包碼】SA-ABCDE-FGHJK-MNPQR-STVWX"), "禮包碼明文行認得出（不存 GM 記錄）");
ok(!isGiftCodeReply("已生成禮包碼批次 launch × 2"), "一般回覆不是明文行");

const redeem = redactForLog({ t: "GiftRedeem", code: "SA-ABCDE-FGHJK-MNPQR-STVWX" }) as Record<string, unknown>;
ok(redeem.code === "***", "debug 日志遮禮包碼");

console.log(fail ? `${fail} 項失敗` : "全部通過");
process.exit(fail ? 1 : 0);
