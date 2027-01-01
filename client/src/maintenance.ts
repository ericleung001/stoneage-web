// 維護模式長橫額狀態（服務端 MaintenanceState）：enabled 先顯示，
// GM 改公告文字即時更新，重新開放（enabled=false）即消失。
import type { S2CMaintenanceState } from "./proto.gen.ts";

export interface MaintenanceBanner {
  text: string;
}

/** 收到一條 MaintenanceState 後嘅新橫額狀態（null = 唔顯示）。 */
export function maintenanceBanner(m: S2CMaintenanceState): MaintenanceBanner | null {
  if (!m.enabled) return null;
  return { text: m.text?.trim() || "伺服器維護中，請稍後再登入。" };
}

/** 橫額文字分行（每行最多 maxChars 個字，太長截到 3 行加省略號）。 */
export function maintenanceLines(text: string, maxChars = 34): string[] {
  const chars = [...text.trim()];
  if (chars.length === 0) return [];
  const lines: string[] = [];
  for (let i = 0; i < chars.length && lines.length < 3; i += maxChars) {
    lines.push(chars.slice(i, i + maxChars).join(""));
  }
  if (chars.length > maxChars * 3) lines[2] = lines[2].slice(0, -1) + "…";
  return lines;
}
