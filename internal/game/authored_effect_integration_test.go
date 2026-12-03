package game

import (
	"math/rand"
	"slices"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
	"2droundserver/internal/store"
)

func mixedSkillFight(t *testing.T, bindings map[int64]string, units ...fightUnit) *fightSim {
	t.Helper()
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	lib.Bindings = bindings
	f := &fightSim{rng: rand.New(rand.NewSource(17)), round: 1, realDamage: true, units: units}
	for i := range f.units {
		if f.units[i].maxHP == 0 {
			f.units[i].maxHP, f.units[i].hp = 5000, 5000
		}
		f.units[i].lastCast = map[int64]int{}
	}
	f.useSkillBook(lib)
	return f
}

func TestAuthoredSkillUsesDefendingPlayerFormationCells(t *testing.T) {
	var slots []store.FormationSlot
	partners := map[int64]store.Partner{}
	for i := int64(1); i <= 3; i++ {
		slots = append(slots, store.FormationSlot{Pos: i, PartnerID: i})
		partners[i] = store.Partner{PartnerID: i, BID: 10502, Star: 5, Lev: 50}
	}
	defenders, _ := sideUnits(1, "local", slots, 3, partners, false)
	units := append([]fightUnit{{pos: 1, ours: true, atk: 100, skills: []int64{151101}}}, defenders...)
	f := mixedSkillFight(t, map[int64]string{151101: "sweep"}, units...)
	play := f.castSkill(&f.units[0], 151101, 1)
	var hits []int64
	for _, e := range play.Arr("effect_play") {
		if e.Int("hp_changed") < 0 {
			hits = append(hits, e.Int("target"))
		}
	}
	if !slices.Equal(hits, []int64{11, 12, 13}) {
		t.Fatalf("front-row hits = %v, want defending player positions 11, 12 and 13", hits)
	}
}

func TestAuthoredSkillRemovesNativeShieldOnFirstHit(t *testing.T) {
	f := mixedSkillFight(t, map[int64]string{151101: "flurry"},
		fightUnit{pos: 1, ours: true, atk: 500, skills: []int64{151101}},
		fightUnit{pos: 10, buffs: []*activeBuff{{kind: "shield", id: 17, bid: 9001, remain: 1}}})
	play := f.castSkill(&f.units[0], 151101, 1)
	hits := play.Arr("effect_play")
	if len(hits) != 3 {
		t.Fatalf("got %d hits", len(hits))
	}
	removed := hits[0].Arr("buff_list")
	if hits[0].Int("hp_changed") != 0 || len(removed) != 1 || removed[0].Int("action_type") != 2 || removed[0].Int("id") != 17 ||
		hits[1].Int("hp_changed") >= 0 || hits[2].Int("hp_changed") >= 0 || f.units[1].has("shield") != nil {
		t.Fatalf("three-hit shield resolution = %v", hits)
	}
}

func TestAuthoredSkillDispelSharesLimitAndRespectsPolarity(t *testing.T) {
	f := mixedSkillFight(t, map[int64]string{151101: "a_cleanse", 151102: "storm", 151103: "a_steal"},
		fightUnit{pos: 1, ours: true, atk: 100, skills: []int64{151101, 151103}},
		fightUnit{pos: 10, atk: 100, skills: []int64{151102}})
	self, foe := &f.units[0], &f.units[1]
	self.buffs = []*activeBuff{{kind: "stun", id: 10, negative: true, remain: 2}, {kind: "atk_down", id: 11, negative: true, keep: true, remain: 2}, {kind: "dot", id: 12, negative: true, remain: 2}, {kind: "regen", id: 13, remain: 2}}
	r := f.book.runtime
	if !r.Useful(0, self.boundSkill(151101)) {
		t.Fatal("cleanse unavailable with native debuffs and full HP")
	}
	f.castSkill(foe, 151102, 1)
	if !r.HasDispellable(0, false) {
		t.Fatal("storm did not apply burn")
	}
	// Use the runtime directly to simulate an ally cleansing the stunned target.
	f.bookPlays(r.Cast(0, self.boundSkill(151101)))
	if r.HasDispellable(0, false) || self.has("dot") != nil || self.has("stun") == nil || self.has("atk_down") == nil || self.has("regen") == nil {
		t.Fatalf("two-effect cleanse left native statuses %v", self.buffs)
	}
	foe.buffs = []*activeBuff{{kind: "atk_up", id: 14, remain: 2}, {kind: "atk_down", id: 15, negative: true, remain: 2}}
	f.bookPlays(r.Cast(0, self.boundSkill(151103)))
	if foe.has("atk_up") != nil || foe.has("atk_down") == nil {
		t.Fatal("hostile dispel removed the wrong native statuses")
	}
	f.castSkill(foe, 151102, 2)
	self.buffs = nil
	if !f.worth(skillRule{Purge: 1}, []*fightUnit{self}) || !r.HasDispellable(0, false) {
		t.Fatal("native purge unavailable for authored burn")
	}
	removed := f.purge(self, 1)
	if len(removed) != 1 || removed[0].Int("action_type") != 2 || removed[0].Int("id") == 0 || r.HasDispellable(0, false) {
		t.Fatalf("native purge did not remove authored burn: %v", removed)
	}
}

func TestAuthoredSkillPeriodicCredit(t *testing.T) {
	f := mixedSkillFight(t, map[int64]string{151101: "storm", 151102: "a_rejuv"},
		fightUnit{pos: 1, ours: true, atk: 1000, skills: []int64{151101}},
		fightUnit{pos: 10, atk: 500, skills: []int64{151102}})
	caster, healer := &f.units[0], &f.units[1]
	f.castSkill(caster, 151101, 1)
	f.castSkill(healer, 151102, 2)
	damage := caster.damage
	plays := f.bookPlays(f.book.runtime.StartRound(2))
	if len(plays) != 2 || plays[0].Int("actor") != caster.pos || plays[0].Int("skill_bid") != 151101 || plays[1].Int("actor") != healer.pos || plays[1].Int("skill_bid") != 151102 {
		t.Fatalf("periodic actions = %v", plays)
	}
	if caster.damage-damage != 250 || healer.healing != 200 {
		t.Fatalf("periodic totals: damage %d, healing %d", caster.damage-damage, healer.healing)
	}
}

func TestAuthoredSkillDeathPreview(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	for id, perMille := range map[string]int64{"rekindle": 300, "p_phoenix": 280} {
		t.Run(id, func(t *testing.T) {
			replay, err := PreviewSkill(lib, *lib.Find(id), 0, 6, 17, PreviewTraining{})
			if err != nil {
				t.Fatal(err)
			}
			healed := replay.Caster.MaxHP * perMille / 1000
			if replay.Caster.HP != 0 || replay.CasterAfter.HP != healed || replay.Statistics.TotalHealing != healed || !slices.Equal(replay.Targets, []int64{4}) {
				t.Fatalf("entry HP %d, exit HP %d, healing %d, targets %v", replay.Caster.HP, replay.CasterAfter.HP, replay.Statistics.TotalHealing, replay.Targets)
			}
		})
	}
}

func TestReflectedKillTriggersReflectorsPublishedPassive(t *testing.T) {
	f := mixedSkillFight(t, map[int64]string{151101: "p_follow"},
		fightUnit{pos: 1, ours: true, maxHP: 1000, hp: 10, atk: 100},
		fightUnit{pos: 2, ours: true, maxHP: 1000, hp: 1000, atk: 100},
		fightUnit{pos: 11, atk: 1000, skills: []int64{151101}, worn: wornSkillsOf(store.Partner{Talents: []store.Talent{{SkillID: 700381}}})})
	f.bookPlays(f.book.runtime.StartRound(1))
	f.rng = rand.New(alwaysProc{})
	attacker, reflector := &f.units[0], &f.units[2]
	effects := f.wornHit(attacker, reflector, 100, nil)
	if len(effects) != 1 || effects[0].Int("actor") != reflector.pos || effects[0].Int("is_dead") != 1 {
		t.Fatalf("missing lethal reflection: %v", effects)
	}
	plays := f.authoredReactions(attacker, proto.Message{"actor": attacker.pos, "effect_play": effects})
	if len(plays) != 1 || plays[0].Int("actor") != reflector.pos || plays[0].Int("target") != f.units[1].pos || f.units[1].hp >= 1000 {
		t.Fatalf("reflector did not pursue the surviving enemy: %v", plays)
	}
}
