package game

import (
	"fmt"
	"testing"
)

func TestNativeAttackFormulaGrades(t *testing.T) {
	// An attack of 1000, maximum HP of 10000 and three foes with 200 attack.
	// Each entry is total HP lost across all three, accounting for per-target rounding.
	for _, tc := range []struct {
		group int64
		hits  int
		loss  [4]int64
	}{
		{51630, 2, [4]int64{2220, 2680, 3200, 3200}},
		{51930, 3, [4]int64{5208, 6258, 7509, 7509}},
		{53540, 3, [4]int64{9000, 11250, 13500, 13500}},
		{53630, 3, [4]int64{2940, 3870, 4980, 4980}},
		{55530, 3, [4]int64{6000, 7998, 9999, 12000}},
		{75930, 2, [4]int64{3880, 5800, 7880, 9800}},
		{77110, 3, [4]int64{2640, 3360, 3960, 4680}},
	} {
		for i, want := range tc.loss {
			id := tc.group*10 + int64(i) + 1
			t.Run(fmt.Sprint(id), func(t *testing.T) {
				f := mixedSkillFight(t, nil, fightUnit{pos: 1, ours: true, atk: 1000, maxHP: 10000, hp: 10000, critRatio: 1500, skills: []int64{151001, id}})
				for _, pos := range []int64{10, 13, 16} {
					f.units = append(f.units, fightUnit{pos: pos, atk: 200, hp: 100000, maxHP: 100000})
				}
				u := &f.units[0]
				f.round = max(1, u.nativeSkill(id).FireCD)
				if !u.usable(id, f.round, false) {
					t.Fatal("skill unavailable on opening round")
				}
				p := f.act(u, 1)
				if p.Int("skill_bid") != id {
					t.Fatalf("selected skill %d", p.Int("skill_bid"))
				}
				hits := 0
				for _, e := range p.Arr("effect_play") {
					if e.Int("hp_changed") < 0 {
						hits++
						if tc.group == 51630 && e.Int("target") != 16 {
							t.Fatal("did not hit rear row")
						}
						if tc.group == 53540 && e.Int("is_crit") != 1 {
							t.Fatal("missing critical hit")
						}
					}
				}
				if hits != tc.hits || u.damage != want {
					t.Fatalf("got %d hits and %d damage, want %d hits and %d damage", hits, u.damage, tc.hits, want)
				}
				if tc.group == 53540 && (u.usable(id, 5, false) || !u.usable(id, 8, false) || u.has("stun") == nil) {
					t.Fatal("cannon recoil or repeat schedule missing")
				}
			})
		}
	}
}

func TestNativeExecutionAndPursuit(t *testing.T) {
	// Whitebeard's second slash executes through a remaining shield, subject to his attack cap.
	f := mixedSkillFight(t, nil, fightUnit{pos: 1, ours: true, atk: 100, skills: []int64{516302}},
		fightUnit{pos: 10, hp: 500, maxHP: 5000, buffs: []*activeBuff{{id: 1, bid: 101, kind: "shield"}, {id: 2, bid: 102, kind: "shield"}}})
	u, foe := &f.units[0], &f.units[1]
	p := f.castSkill(u, 516302, 1)
	hits := p.Arr("effect_play")
	if len(hits) != 2 || hits[0].Int("hp_changed") != 0 || hits[1].Int("hp_changed") != -400 || foe.hp != 100 || foe.has("shield") == nil {
		t.Fatalf("Whitebeard execution = %v", hits)
	}
	// Fire Flower may pursue once even when both its original and follow-up target die.
	f = mixedSkillFight(t, nil, fightUnit{pos: 1, ours: true, atk: 1000, skills: []int64{759301}},
		fightUnit{pos: 10, hp: 3900, maxHP: 4000}, fightUnit{pos: 13, hp: 100, maxHP: 4000}, fightUnit{pos: 16, hp: 100, maxHP: 4000})
	u = &f.units[0]
	p = f.castSkill(u, 759301, 1)
	if len(p.Arr("effect_play")) != 2 || f.units[1].hp != 0 {
		t.Fatalf("first target survived: %v", p)
	}
	next := f.nextPursuit(u, p, 2)
	if next == nil || f.units[2].hp != 0 || f.nextPursuit(u, next, 3) != nil || f.units[3].hp == 0 {
		t.Fatal("Fire Flower did not stop after one pursuit")
	}
	// Big Mom gains one mark for each executed opponent.
	f = mixedSkillFight(t, nil, fightUnit{pos: 1, ours: true, atk: 100, skills: []int64{536303}},
		fightUnit{pos: 10, hp: 200, maxHP: 4000}, fightUnit{pos: 13, hp: 200, maxHP: 4000})
	f.castSkill(&f.units[0], 536303, 1)
	if len(f.units[0].buffs) != 2 || !f.units[0].hasBid(53611) || f.units[1].hp+f.units[2].hp != 0 {
		t.Fatal("Big Mom execute did not grant both marks")
	}
}
