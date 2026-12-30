// Favicon / PWA icon 測試。運行：node client/test/favicon.test.ts
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

let fail = 0;
const ok = (cond: boolean, what: string) => { console.log(`${cond ? "✓" : "✗"} ${what}`); if (!cond) fail++; };
const clientDir = join(dirname(fileURLToPath(import.meta.url)), "..");

const html = readFileSync(join(clientDir, "index.html"), "utf8");
for (const href of ["/favicon.ico", "/favicon-32x32.png", "/favicon-16x16.png", "/apple-touch-icon.png", "/manifest.webmanifest"])
  ok(html.includes(`href="${href}`), `index.html 連結 ${href}`);

const manifest = JSON.parse(readFileSync(join(clientDir, "manifest.webmanifest"), "utf8"));
ok(manifest.icons?.some((i: any) => i.sizes === "192x192") && manifest.icons?.some((i: any) => i.sizes === "512x512"), "manifest 有 192/512 icons");

const pngSize = (buf: Buffer) => [buf.readUInt32BE(16), buf.readUInt32BE(20)];
for (const [name, size] of [["favicon-16x16.png", 16], ["favicon-32x32.png", 32], ["favicon-48x48.png", 48], ["apple-touch-icon.png", 180], ["icon-192.png", 192], ["icon-512.png", 512]] as const) {
  const buf = Buffer.from(readFileSync(join(clientDir, "icons", name + ".b64"), "utf8").replace(/\s+/g, ""), "base64");
  ok(buf.subarray(0, 8).equals(Buffer.from([0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a])) && pngSize(buf)[0] === size && pngSize(buf)[1] === size, `${name} 係 ${size}x${size} PNG`);
}
const ico = Buffer.from(readFileSync(join(clientDir, "icons", "favicon.ico.b64"), "utf8").replace(/\s+/g, ""), "base64");
ok(ico.readUInt16LE(0) === 0 && ico.readUInt16LE(2) === 1 && ico.readUInt16LE(4) === 3, "favicon.ico 含 3 個尺寸（16/32/48）");

console.log(fail ? `${fail} 项失败` : "全部通过");
process.exit(fail ? 1 : 0);
