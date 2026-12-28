// 世界 Boss 橫額狀態（服務端 WorldBoss 訊息）：spawn / active / update 顯示，
// kill / despawn 收起。純邏輯放呢度方便單元測試（client/test/worldboss.test.ts），
// main.ts 只負責畫。

import type { S2CWorldBoss } from "./proto.gen.ts";

export interface BossBanner {
  name: string;
  floorName: string;
  floor: number;
  x: number;
  y: number;
  hp: number;
  maxHp: number;
  endsAt: number; // unix 秒
  participants: number;
}

/** 收到一條 WorldBoss 訊息後嘅新橫額狀態（null = 唔顯示）。 */
export function bossBanner(prev: BossBanner | null, m: S2CWorldBoss): BossBanner | null {
  if (m.state === "kill" || m.state === "despawn") return null;
  if (m.state !== "spawn" && m.state !== "active" && m.state !== "update") return prev;
  return {
    name: m.name, floorName: m.floorName, floor: m.floor, x: m.x, y: m.y,
    hp: Math.max(0, m.hp), maxHp: Math.max(1, m.maxHp), endsAt: m.endsAt,
    participants: m.participants,
  };
}

/** 血量百分比（0..100，整數）。 */
export function bossHpPct(b: BossBanner): number {
  return Math.round(Math.min(100, Math.max(0, b.hp * 100 / b.maxHp)));
}

/** 橫額第一行：名 + 位置。 */
export function bossTitle(b: BossBanner): string {
  return `世界Boss ${b.name}｜${b.floorName}（${b.x},${b.y}）`;
}

/** 橫額第二行：血量 + 參與人數 + 剩餘時間（nowMs = Date.now()）。 */
export function bossDetail(b: BossBanner, nowMs: number): string {
  const left = Math.max(0, Math.floor(b.endsAt - nowMs / 1000));
  const mm = Math.floor(left / 60), ss = String(left % 60).padStart(2, "0");
  return `HP ${b.hp}/${b.maxHp}（${bossHpPct(b)}%）　參與 ${b.participants} 人　剩 ${mm}:${ss}`;
}
