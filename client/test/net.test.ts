// ?debug 日志遮凭据的单元测试。运行：node client/test/net.test.ts
import { redactForLog } from "../src/net.ts";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };

const login = redactForLog({ t: "Login", account: "abc", password: "deadbeef" }) as Record<string, unknown>;
ok(login.password === "***" && login.account === "abc" && login.t === "Login", "密码遮掉、其他栏位保留");

const auth = redactForLog({ t: "AuthResult", ok: true, token: "secret-token" }) as Record<string, unknown>;
ok(auth.token === "***" && auth.ok === true, "登录令牌遮掉");

const reset = redactForLog({ t: "ResetPassword", account: "abc", secret: "s3cret", password: "x" }) as Record<string, unknown>;
ok(reset.secret === "***" && reset.password === "***", "安全码与新密码都遮掉");

const orig = { t: "ChangePassword", old: "old-md5", password: "new-md5" };
redactForLog(orig);
ok(orig.old === "old-md5" && orig.password === "new-md5", "不改动原消息");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
