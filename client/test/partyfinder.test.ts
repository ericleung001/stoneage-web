// 组队招募板 client 单元测试。運行：node client/test/partyfinder.test.ts
import { clampLevelRange, expiresText, validPurpose } from "../src/partyfinder.ts";
import { display, setLang } from "../src/i18n.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

// 等级范围整理（同服务端 1–200、min ≤ max 一致）
ok(JSON.stringify(clampLevelRange(1, 200)) === "[1,200]", "正常范围原样");
ok(JSON.stringify(clampLevelRange(0, 999)) === "[1,200]", "超出夹返 1–200");
ok(JSON.stringify(clampLevelRange(60, 40)) === "[60,60]", "下限大于上限时上限拉到下限");
ok(JSON.stringify(clampLevelRange(-5, -1)) === "[1,1]", "负数夹返下限");

// 目的文字（同服务端同一套）
ok(validPurpose("刷经验，缺打手"), "正常目的");
ok(!validPurpose(""), "空目的唔得");
ok(!validPurpose("   "), "全空白唔得");
ok(validPurpose("字".repeat(40)), "40 字啱啱好");
ok(!validPurpose("字".repeat(41)), "41 字太长");
ok(!validPurpose("有\n换行"), "控制字符唔得");

// 剩余时间
ok(expiresText(0) === "即将过期", "0 秒即将过期");
ok(expiresText(45) === "剩余45秒", "秒数");
ok(expiresText(61) === "剩余2分钟", "分钟向上取整");
ok(expiresText(1800) === "剩余30分钟", "30 分钟");

// 繁簡顯示：招募板文字跟語言選擇
setLang("zh-Hant");
ok(display("组队招募") === "組隊招募", "繁體：组队招募→組隊招募");
ok(display("申请入队") === "申請入隊", "繁體：申请入队→申請入隊");
ok(display("邀请入队") === "邀請入隊", "繁體：邀请入队→邀請入隊");
ok(display("发布招募") === "發佈招募", "繁體：发布招募→發佈招募");
ok(display("等级下限") === "等級下限", "繁體：等级下限→等級下限");
ok(display("不在同一楼层") === "不在同一樓層", "繁體：不在同一楼层→不在同一樓層");
ok(display(expiresText(1800)) === "剩餘30分鐘", "繁體：剩余时间");
setLang("zh-Hans");
ok(display("组队招募") === "组队招募", "簡體：原样");
ok(display("申请入队") === "申请入队", "簡體：申请入队原样");
setLang("zh-Hant");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
