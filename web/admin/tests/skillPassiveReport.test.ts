import assert from "node:assert/strict";
import test from "node:test";
import { passiveAttributes, passiveComparison, type PassiveResult } from "../src/domain/skillPassiveReport.js";

const result: PassiveResult = { bid: 1, name: "情绪激励", triggered: false };

test("passive comparisons use counterfactual caster stats and the wire units", () => {
  const rows = passiveAttributes({
    ...result,
    statsWithout: { attack: 0, crit: 155, critDamage: 1500, mitigation: 5, dodge: 4 },
    statsWith: { attack: 1000, crit: 255, critDamage: 1500, mitigation: 12, dodge: 0 }
  });
  assert.deepEqual(
    rows.map(r => [r.key, r.without, r.with, r.changed]),
    [
      ["attack", "0", "1,000", true],
      ["crit", "15.5%", "25.5%", true],
      ["critDamage", "150%", "150%", false],
      ["mitigation", "5%", "12%", true],
      ["dodge", "4%", "0%", true]
    ]
  );
});

test("a missing before or after snapshot does not create a zero-valued comparison", () => {
  assert.deepEqual(passiveAttributes(result), []);
  assert.deepEqual(passiveAttributes({ ...result, statsWithout: { hp: 0 }, statsWith: { attack: 100 } }), []);
});

test("passive comparison only shows changed paired fields, and distinguishes missing history", () => {
  const stats = {
    hp: 850,
    maxHp: 1000,
    attack: 10,
    defense: 0,
    speed: 20,
    crit: 0,
    critDamage: 1500,
    damageBonus: 0,
    mitigation: 0,
    dodge: 0
  };
  assert.equal(passiveComparison({ ...result, statsWith: stats, statsWithout: stats }).unchangedSummary, "本次施法者属性无变化");
  assert.equal(passiveComparison(result).unchangedSummary, "");
  assert.equal(
    passiveComparison({ ...result, statsWith: { crit: 0 }, statsWithout: { crit: 0 } }).unchangedSummary,
    "本次有对照记录的施法者属性无变化"
  );
  const mixed = passiveComparison({ ...result, statsWithout: stats, statsWith: { ...stats, crit: 100 } });
  assert.deepEqual(
    mixed.changed.map(row => row.key),
    ["crit"]
  );
});
