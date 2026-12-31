import assert from "node:assert/strict";
import test from "node:test";
import { BATTLE_AUTO_TOGGLE, BattleScreen } from "../src/battle.ts";
import type { BattleFighter, S2CBattleStart } from "../src/proto.gen.ts";

function setup(auto: boolean) {
  let on = auto, sends = 0;
  const host = {
    root: "data:,",
    quick: () => false,
    assets: { anim: () => null, tile: () => undefined, image: () => null },
    ui: {
      texts: [], bottomLine: "",
      image: () => false, box: () => {}, text: () => false, hitBox: () => false, window: () => {},
      hovered: () => false, clicked: (id: string) => id === "battle-auto-toggle",
      withOrigin: (_ox: number, fn: () => unknown) => fn(),
      mouse: { rightClicked: false },
    },
    names: () => false,
    chat: () => {},
    finish: () => {},
    captured: () => {},
    auto: () => on,
    toggleAuto: () => { on = !on; },
    send: () => { sends++; },
    sendPet: () => {},
    pets: () => null,
    inventory: () => ({ items: [] }),
    place: () => [0, 0, 0],
  } as unknown as ConstructorParameters<typeof BattleScreen>[0];
  const fighter = (slot: number): BattleFighter =>
    ({ slot, hp: 100, maxHp: 100, mp: 50, maxMp: 50, sprite: 100100 + slot } as BattleFighter);
  const screen = new BattleScreen(host,
    { mySlot: 0, watch: false, field: 0, speed: 100, turnTime: 30000, fighters: [fighter(0), fighter(10)] } as S2CBattleStart);
  screen["queue"] = [];
  screen["tiles"] = new Uint16Array(0);
  return { screen, on: () => on, sends: () => sends };
}

test("battle auto toggle can cancel after the auto command was already sent", () => {
  const { screen, on, sends } = setup(true);
  screen["sent"] = true; // 本回合自動指令已送出
  screen.frame(1000);
  assert.equal(on(), false, "撳掣取消自動戰鬥，下一回合自己下指令");
  assert.equal(sends(), 0, "唔會改／重送已送出嘅指令");
});

test("battle auto toggle can enable during battle", () => {
  const { screen, on } = setup(false);
  screen.frame(1000);
  assert.equal(on(), true);
});

test("battle auto toggle layout avoids command panel and chat", () => {
  const r = BATTLE_AUTO_TOGGLE;
  assert.ok(r.x >= 0 && r.y >= 36, "避開戰場屬性文字");
  assert.ok(r.x + r.w < 680, "唔撞右邊指令面板");
  assert.ok(r.y + r.h < 430, "唔撞左下聊天區");
});
