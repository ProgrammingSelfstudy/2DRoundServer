package game

import (
	"math/rand"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
)

func TestDuelUsesAttackOnBothSides(t *testing.T) {
	for _, swapped := range []bool{true, false} {
		left := fightUnit{ours: true, pos: 1, hp: 10000, maxHP: 10000, atk: 100, skills: []int64{150001}}
		right := fightUnit{pos: 11, hp: 10000, maxHP: 10000, atk: 230, skills: []int64{150001}}
		if swapped {
			left.atk, right.atk = right.atk, left.atk
		}
		_, _, sim := playDuel([]fightUnit{left}, []fightUnit{right}, rand.New(rand.NewSource(7)), 1)
		if sim.units[0].taken != right.atk || sim.units[1].taken != left.atk {
			t.Fatalf("swapped=%v received %d / %d", swapped, sim.units[0].taken, sim.units[1].taken)
		}
	}
}

func TestAllTrainingVariantGrades(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	for id := range trainingVariants {
		for _, count := range []int{0, 1, 6} {
			r, err := PreviewGameSkill(lib, id, true, count, 17, PreviewTraining{})
			if err != nil || r.SID != id {
				t.Fatalf("skill %d count %d: %v, sid %d", id, count, err, r.SID)
			}
			if count > 0 && len(r.Actions.Arr("skill_plays")) == 0 {
				t.Fatalf("skill %d: no action", id)
			}
		}
	}
	if _, err := PreviewGameSkill(lib, 541315, true, 1, 17, PreviewTraining{Hero: 10503, Star: 5}); err == nil {
		t.Fatal("variant accepted unrelated hero")
	}
}

func TestEndlessChoicesReachFighters(t *testing.T) {
	checks := map[int64]func(*fightUnit) bool{
		101: func(u *fightUnit) bool { return u.atk == 110 }, 102: func(u *fightUnit) bool { return critOf(u) == 100 },
		103: func(u *fightUnit) bool { return critRatioOf(u) == 1600 }, 104: func(u *fightUnit) bool { return speedOf(u) == 110 },
		201: func(u *fightUnit) bool { return defenseOf(u) == 110 }, 202: func(u *fightUnit) bool { return u.guild.tenacity == 100 },
		203: func(u *fightUnit) bool { return u.effectResist == 100 }, 204: func(u *fightUnit) bool { return u.dodgeRate == 50 },
		301: func(u *fightUnit) bool { return u.gainHP(u, 50) == 55 }, 303: func(u *fightUnit) bool { return u.hp == 600 && u.openingObject.Int("hp") == 600 },
	}
	for id, check := range checks {
		team := []fightUnit{{atk: 100, speed: 100, def: 100, maxHP: 1000, hp: 500, critRatio: 1500, openingObject: proto.Message{}}}
		applyEndlessBuffs(team, []endBuffHold{{ID: id, Group: id / 100, Count: 1}})
		if !check(&team[0]) {
			t.Errorf("buff %d failed", id)
		}
	}
}

func TestFormationHaloHealthAndAttack(t *testing.T) {
	u := fightUnit{ours: true, pos: 1, camp: 7, atk: 100, hp: 500, maxHP: 1000, openingObject: proto.Message{}}
	boss := fightUnit{pos: 10, camp: 7, hp: 1000, maxHP: 1200, fixedEncounterHP: true, openingObject: proto.Message{"hp": 1000, "hp_max": 1200}}
	team := []fightUnit{u, boss}
	applyCombatHalos(team)
	if team[0].atk != 111 || team[0].maxHP != 1150 || u.openingObject.Int("hp") != 575 || u.openingObject.Int("hp_max") != 1150 || team[1].hp != 1000 {
		t.Fatal(team)
	}
}

func TestNianBossSkills(t *testing.T) {
	for _, event := range []int64{19003, 19053} {
		boss := fightUnit{skills: ymEvt(event).Skills, hp: 1000, maxHP: 1000, atk: 100, pos: 10, lastCast: map[int64]int{}}
		if boss.pickSkill(1, false) != 919101 || boss.normalSkill() != 919001 {
			t.Fatal(boss.skills)
		}
		f := fightSim{rng: rand.New(rand.NewSource(1)), round: 1, realDamage: true}
		a := fightUnit{ours: true, pos: 1, hp: 1000, maxHP: 1000}
		b := a
		b.pos = 2
		p := f.castNativeSkill(&boss, 919101, boss.nativeSkill(919101), 1, []*fightUnit{&a, &b}, []*fightUnit{&boss}, false)
		if len(p.Arr("effect_play")) != 2 || a.hp >= 1000 || b.hp >= 1000 {
			t.Fatal(p)
		}
		if f.addBuff(&a, &boss, buffRule{Bid: 1, Kind: "stun", Negative: true, Chance: 100}) != nil {
			t.Fatal("Nian accepted control")
		}
	}
}

func TestSpriteSlotsAndCooldowns(t *testing.T) {
	state := &elfinState{Break: 1}
	bag := map[int64]int64{}
	// Discover a second type from the same tier using the real grade one data.
	var first, second int64
	for id, sp := range elfinCfg.sprite {
		switch sp.Skill {
		case 21011:
			first = id
		case 21021:
			second = id
		}
	}
	bag[first], bag[second] = 1, 1
	sp := newCampaignSprite(state, []elfinSlot{{2, second}, {1, first}, {3, second}}, bag)
	if sp == nil || len(sp.actor.skills) != 2 || sp.actor.skills[0] != 21011 || sp.actor.skills[1] != 21021 {
		t.Fatal(sp)
	}
	sim := &fightSim{rng: rand.New(rand.NewSource(9)), units: []fightUnit{{ours: true, pos: 1, hp: 100000, maxHP: 100000}, {pos: 10, hp: 10000000, maxHP: 10000000}}}
	for i, want := range []int64{21011, 21021, 0, 0, 21011, 21021} {
		sim.round = i + 1
		p := sp.cast(sim, 1)
		if i == 0 && (len(sp.cooldowns()[0].Arr("cd_info")) != 2 || sp.cooldowns()[0].Arr("cd_info")[0].Int("end_round") != 4) {
			t.Fatal(sp.cooldowns())
		}
		if p.Int("skill_bid") != want || want != 0 && p.Int("actor") != spiritPos {
			t.Fatalf("round %d: %v", sim.round, p)
		}
	}
	if newCampaignSprite(state, []elfinSlot{{1, first}}, nil) != nil {
		t.Fatal("unowned sprite entered fight")
	}
}

func TestBaseSpriteGradesAndSkillIcons(t *testing.T) {
	for _, slot := range GameSkillSlots() {
		if !KnownSkillIcon(slot.Icon) {
			t.Fatalf("missing image for %d: %s", slot.BID, slot.Icon)
		}
	}
	for group := int64(2101); group <= 2105; group++ {
		for grade := int64(1); grade <= 5; grade++ {
			id := group*10 + grade
			sp := campaignSprite{actor: fightUnit{pos: spiritPos, ours: true, skills: []int64{id}, hp: 1000, maxHP: 1000, atk: 100}}
			f := fightSim{rng: rand.New(rand.NewSource(17)), round: 1, units: []fightUnit{{pos: 1, ours: true, hp: 10, maxHP: 1000}, {pos: 12, hp: 10000, maxHP: 10000}}}
			p := sp.cast(&f, 1)
			if p.Int("skill_bid") != id || len(p.Arr("effect_play")) == 0 {
				t.Fatalf("%d: %v", id, p)
			}
			e := p.Arr("effect_play")[0]
			if e.Int("effect_bid") != skillTable[id].Effects[0] || group == 2104 && e.Int("hp_changed") <= 0 || group == 2103 && len(e.Arr("buff_list")) != 1 || (group == 2101 || group == 2102 || group == 2105) && e.Int("hp_changed") >= 0 {
				t.Fatalf("wrong effect %d: %v", id, e)
			}
		}
	}
}

func TestEndlessBuffsChangeNativeHits(t *testing.T) {
	// The same boss hit and RNG seed are used for each comparison.
	strike := func(choice int64) (int64, proto.Message) {
		team := []fightUnit{{ours: true, pos: 1, hp: 100000, maxHP: 100000, def: 600}}
		if choice != 0 {
			applyEndlessBuffs(team, []endBuffHold{{ID: choice, Group: choice / 100, Count: 1}})
		}
		u := &team[0]
		boss := fightUnit{pos: 10, hp: 100000, maxHP: 100000, atk: 2000, skills: []int64{150001}, lastCast: map[int64]int{}}
		f := fightSim{rng: rand.New(rand.NewSource(17)), round: 1, teamSize: 5, realDamage: true}
		p := f.castNativeSkill(&boss, 150001, boss.nativeSkill(150001), 1, []*fightUnit{u}, []*fightUnit{&boss}, false)
		return u.taken, p
	}
	base, _ := strike(0)
	armored, _ := strike(201)
	if base <= armored || armored != base*1200/1260 {
		t.Fatalf("damage %d -> %d", base, armored)
	}
}

func TestDuelStatusUsesSameLethalThreshold(t *testing.T) {
	for _, side := range []bool{false, true} {
		attacker := fightUnit{ours: !side, pos: 1, atk: 100}
		victim := fightUnit{ours: side, pos: 11, hp: 30, maxHP: 40, buffs: []*activeBuff{{bid: 999, kind: "dot", pct: 100, remain: 1, caster: &attacker, casterAtk: 100}}}
		f := fightSim{units: []fightUnit{victim}, duel: true, round: 2}
		f.startOfRound()
		if f.units[0].hp != 0 || attacker.damage != 30 {
			t.Fatalf("side %v hp %d credited %d", side, f.units[0].hp, attacker.damage)
		}
	}
}
