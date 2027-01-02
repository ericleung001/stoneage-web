import assert from "node:assert/strict";
import test from "node:test";
import { ANIM, type AnimAction } from "../src/assets.ts";
import { BattleScreen } from "../src/battle.ts";
import { fillDefaults, type BattleFighter, type S2CBattleStart, type S2CBattleTurn } from "../src/proto.gen.ts";

function playback(speed = 100) {
  const texts: { x: number; text: string }[] = [];
  const actions = Array.from({ length: 8 }, (_, dir) =>
    Object.values(ANIM).map((type): AnimAction => ({
      dir,
      type,
      ticks: 2,
      frames: type === ANIM.ATTACK
        ? [[-1, 0, 0, 0], [-1, 0, 0, 10000], [-1, 0, 0, 0], [-1, 0, 0, 10000], [-1, 0, 0, 0], [-1, 0, 0, 10000], [-1, 0, 0, 0]]
        : [[-1, 0, 0, 0], [-1, 0, 0, 0]],
    }))).flat();
  const host = {
    root: "data:,",
    quick: () => false,
    assets: { anim: () => ({ actions }), tile: () => null, image: () => null },
    ui: { texts, image: () => {}, box: () => {}, text: () => false, withOrigin: (_ox: number, fn: () => unknown) => fn() },
    names: () => false,
    chat: () => {},
    finish: () => {},
  } as unknown as ConstructorParameters<typeof BattleScreen>[0];
  const fighter = (slot: number, hp: number, rideHp = 0): BattleFighter => ({
    slot, hp, rideHp, maxHp: 300, rideMaxHp: rideHp ? 300 : 0, sprite: 100100 + slot, fallSprite: 100200 + slot, auraRank: 0,
  } as BattleFighter);
  const screen = new BattleScreen(host, {
    mySlot: 0, watch: true, field: 0, speed, fighters: [fighter(0, 200), fighter(10, 270, 230)],
  } as S2CBattleStart);
  const attacker = screen["fighters"].get(0)!;
  const defender = screen["fighters"].get(10)!;
  const seenFx = new Set<object>();
  const popups: string[] = [];
  const collectPopups = () => {
    for (const fx of screen["fx"]) {
      if (seenFx.has(fx)) continue;
      seenFx.add(fx);
      const before = texts.length;
      fx.draw(0, 0);
      popups.push(...texts.slice(before).map(({ text }) => text));
    }
  };
  const run = (stepMs: number) => {
    const states: [number, number][] = [];
    let last = "";
    screen.onTurn(fillDefaults({ t: "BattleTurn", events: [{
      kind: "attack", result: "normal", actor: 0, target: 10, guardian: -1,
      damage: 99, petDamage: 60, actorHp: 200, hp: 171, rideHp: 170,
    }] } as S2CBattleTurn));
    for (let now = 1; now < 30_000; now += stepMs) {
      screen.frame(now);
      collectPopups();
      const state = `${defender.hp}/${defender.rideHp}`;
      if (state !== last && defender.hp !== 270) {
        states.push([defender.hp, defender.rideHp]);
        last = state;
      }
      if (defender.hp === 171 && defender.rideHp === 170 && popups.length >= 6) break;
    }
    return { states, popups };
  };
  return { attacker, defender, run };
}

test("multi-hit animation pops every damage segment and steps HP and mount HP", () => {
  const { defender, run } = playback(100);
  const { states, popups } = run(16);
  assert.deepEqual(states, [[237, 210], [204, 190], [171, 170]]);
  assert.deepEqual(popups, ["33", "20", "33", "20", "33", "20"]);
  assert.equal(popups.filter((_, i) => i % 2 === 0).reduce((sum, n) => sum + Number(n), 0), 99);
  assert.equal(defender.hp, 171);
  assert.equal(defender.rideHp, 170);
});

test("multi-hit segments are not lost when frames jump at high battle speed", () => {
  const { defender, run } = playback(1000);
  const { popups } = run(250);
  assert.deepEqual(popups, ["33", "20", "33", "20", "33", "20"]);
  assert.equal(defender.hp, 171);
  assert.equal(defender.rideHp, 170);
});
