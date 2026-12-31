// 批量丟棄（勾選多格背包道具，一次確認直接刪除）：純邏輯，方便測試。
import type { InvItem } from "./proto.gen.ts";

export const DOLL_ITEM_ID = 990001; // 陪練公仔（server starter.go DollItemID）
export interface BulkEntry { slot: number; id: number; count: number; name: string; }

/** 可以批量丟棄嗎：只限背包格（slot >= 9），陪練公仔同特殊/綁定物品（名字 * 開頭）唔得。 */
export function bulkSelectable(it: InvItem): boolean {
  return it.slot >= 9 && it.id !== DOLL_ITEM_ID && !it.name.startsWith("*");
}

/** 勾選清單（按格位排）；疊住嘅成疊刪，count 係成疊數量。 */
export function bulkEntries(sel: Map<number, BulkEntry>): BulkEntry[] {
  return [...sel.values()].sort((a, b) => a.slot - b.slot);
}

/** 背包變咗（道具唔見/換咗/數量變）就剔走對唔上嘅勾選，防誤刪。 */
export function pruneBulk(sel: Map<number, BulkEntry>, items: InvItem[]): void {
  for (const [slot, e] of sel) {
    const it = items.find((i) => i.slot === slot);
    if (!it || it.id !== e.id || it.pile !== e.count || !bulkSelectable(it)) sel.delete(slot);
  }
}
