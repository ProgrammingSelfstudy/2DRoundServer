import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { heroSkillGrades, searchHeroSkills } from "../src/domain/heroSkillSearch.js";

test("every shipped skill grade opens at a star that actually contains it", () => {
  const read = (name: string) => JSON.parse(readFileSync("../../internal/game/data/" + name + ".json", "utf8"));
  const partners: Record<string, { init_star: number; stars: Record<string, { skills: [number, number][] }> }> =
    read("partners").partners;
  const rules: Record<string, { name: string }> = read("skills").skills;
  const heroes = Object.entries(partners).map(([bid, h]) => ({
    bid: Number(bid),
    initialStar: h.init_star,
    stars: Object.fromEntries(Object.entries(h.stars).map(([star, r]) => [star, r.skills.map(s => s[1])]))
  }));
  const ids = new Set(heroes.flatMap(h => Object.values(h.stars).flat()));
  assert.equal(ids.size, 2052);
  const slots = [...ids].map(bid => ({ bid, name: rules[bid].name }));
  const grades = heroSkillGrades(heroes);
  const byID = new Map(heroes.map(h => [h.bid, h]));
  for (const id of ids) {
    const matches = searchHeroSkills(grades, slots, () => "", String(id));
    assert.ok(matches.size > 0, `missing skill ${id}`);
    for (const [hero, matched] of matches) {
      assert.ok(matched.includes(id));
      const star = grades.get(hero)!.get(id)!;
      assert.ok(byID.get(hero)!.stars[star].includes(id), `invalid star for hero ${hero}, skill ${id}`);
    }
  }
});

test("shared higher-star skills search by native or published name", () => {
  const grades = heroSkillGrades([
    { bid: 10, initialStar: 5, stars: { 4: [1], 5: [1], 7: [2] } },
    { bid: 20, initialStar: 8, stars: { 8: [2] } }
  ]);
  const slots = [
    { bid: 1, name: "普通攻击" },
    { bid: 2, name: "高阶追击" }
  ];
  const displayName = (bid: number) => (bid === 2 ? "Pierce" : "普通攻击");
  assert.equal(grades.get(10)!.get(1), 5);
  assert.equal(grades.get(10)!.get(2), 7);
  for (const q of ["高阶追击", "PIERCE", "2"]) {
    assert.deepEqual(
      [...searchHeroSkills(grades, slots, displayName, q)],
      [
        [10, [2]],
        [20, [2]]
      ]
    );
  }
});
