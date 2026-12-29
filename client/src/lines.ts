// 線路清單純邏輯：server 只會送開啟中嘅線（Admin /line off 嘅線隱藏），
// client 用呢度判斷斷線重連記住嘅線仲入唔入得。

import type { ServerGroup } from "./proto.gen.ts";

/** 全部可選線編號（server 已隱藏關閉嘅線） */
export function availableLineIds(groups: ServerGroup[]): number[] {
  return groups.flatMap((g) => g.lines.map((l) => l.id));
}

/** 記住嘅線仲喺清單入面（未俾 Admin 關閉）先可以自動重連入返 */
export function lineAvailable(groups: ServerGroup[], id: number): boolean {
  return availableLineIds(groups).includes(id);
}
