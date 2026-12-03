package game

import (
	"math/rand"
	"testing"

	"2droundserver/internal/store"
)

func supportFixture() *fightSim {
	f := &fightSim{round: 1, realDamage: true, rng: rand.New(rand.NewSource(4))}
	for _, pos := range []int64{1, 2, 3, 10, 11} {
		f.units = append(f.units, fightUnit{pos: pos, ours: pos < 10, hp: 500, maxHP: 1000, atk: 100 + pos, lastCast: map[int64]int{}, skills: []int64{150001}})
	}
	return f
}

func TestNativeSupportGradesCastThroughAI(t *testing.T) {
	for _, slot := range GameSkillSlots() {
		id := slot.BID
		if !nativeSupportGroup(id / 10) {
			continue
		}
		f := supportFixture()
		f.round = max(1, skillTable[id].FireCD)
		u := &f.units[0]
		u.skills = append(u.skills, id)
		p := f.act(u, 1)
		if p.Int("skill_bid") != id || len(p.Arr("effect_play")) == 0 {
			t.Errorf("%d did not resolve through AI: %v", id, p)
		}
	}
}

func TestNativeHealGradesHealAndRevive(t *testing.T) {
	for sid, h := range supportHeals {
		f := supportFixture()
		u := &f.units[0]
		u.atk = 100
		for i := range f.units {
			f.units[i].maxHP = 10000
			f.units[i].hp = 5000
		}
		if h.revive > 0 {
			f.units[1].hp = 0
		}
		p := f.castSkill(u, sid, 1)
		want := h.attack + h.flat
		if h.revive > 0 {
			want = h.revive
		}
		if h.maxHP > 0 {
			want = 100 * h.maxHP
		}
		e := p.Arr("effect_play")[0]
		if got := e.Int("hp_changed"); got != want {
			t.Errorf("grade %d heal = %d want %d", sid, got, want)
		}
		if h.revive > 0 && (e.Int("target") != 2 || e.Int("is_dead") != 0) {
			t.Errorf("revive grade %d: %v", sid, e)
		}
	}
}

func TestNativeOpeningAndOdenGrades(t *testing.T) {
	for g := int64(0); g < 4; g++ {
		f := supportFixture()
		u, front, high := &f.units[0], &f.units[3], &f.units[4]
		front.hp, high.hp, high.maxHP = 300, 850, 3000
		u.skills = []int64{150001, 202301, 505401 + g}
		f.openingPassives()
		if s := u.has("hp_shield"); s == nil || s.pct != 150 || s.remain != 2 {
			t.Fatalf("opening shield = %+v", s)
		}
		for _, foe := range []*fightUnit{front, high} {
			want := foe.atk * (100 - []int64{10, 15, 20, 20}[g]) / 100
			if got := atkOf(foe); got != want || len(f.purge(foe, 99)) != 0 {
				t.Fatalf("grade %d opening atk=%d want=%d", g+1, got, want)
			}
		}
		sid := 539301 + g
		cost := []int64{150, 200, 250, 250}[g]
		p := f.castSkill(u, sid, 1)
		if p.Int("target") != high.pos || u.hp != 500-cost || high.hp != 850-cost*15/10 || front.hp != 300 {
			t.Fatalf("grade %d Oden = %v", g+1, p)
		}
	}
	for _, id := range []int64{247201, 247202, 247203, 311201} {
		slot, err := SkillSlot(id, "passive")
		u := fightUnit{skills: []int64{id, 150001}}
		if err != nil || slot.BID != id || u.normalSkill() != 150001 {
			t.Fatalf("passive %d entered normal slot", id)
		}
	}
}

func TestNativeAndAuthoredHealsRespectAntiHealing(t *testing.T) {
	f := mixedSkillFight(t, map[int64]string{151101: "mend", 151102: "a_rejuv"},
		fightUnit{ours: true, pos: 1, hp: 500, maxHP: 1000, atk: 100, skills: []int64{151101, 151102}},
		fightUnit{pos: 10, atk: 100})
	u := &f.units[0]
	f.addBuff(&f.units[1], u, buffRule{Bid: 21890, Negative: true, Chance: 100, Rounds: 2})
	f.castSkill(u, 216101, 1)
	f.castSkill(u, 151101, 2)
	f.castSkill(u, 151102, 3)
	f.bookPlays(f.book.runtime.StartRound(2))
	if u.hp != 500 || u.healing != 0 {
		t.Fatalf("blocked healing: hp=%d healing=%d", u.hp, u.healing)
	}
	f.purge(u, 1)
	u.healReceived = 500
	if got := u.gainHP(u, 100); got != 150 {
		t.Fatalf("received healing = %d", got)
	}
}

func TestNativeGuardBarrierAndOverflow(t *testing.T) {
	f := supportFixture()
	u, v, attacker := &f.units[0], &f.units[1], &f.units[3]
	f.castSkill(u, 248101, 1)
	if v.has("guard") == nil || v.has("control_resist") == nil {
		t.Fatal("highest allies missing protection")
	}
	p := f.castNativeSkill(attacker, 150001, skillRule{Side: 1, Normal: 1, Dmg: 100, How: "front", N: 1}, 2, []*fightUnit{v}, nil, false)
	if u.hp >= 500 || v.hp >= 500 || len(p.Arr("effect_play")) < 2 {
		t.Fatalf("protection did not distribute damage %v", p)
	}
	f = supportFixture()
	u = &f.units[0]
	f.castSkill(u, 514302, 1)
	f.round = 2
	f.startOfRound()
	f.round = 3
	f.startOfRound()
	if u.hp != 582 || u.has("soul_barrier") != nil {
		t.Fatalf("barrier expiry heal = %d", u.hp)
	}
	u.hp = u.maxHP - 10
	f.castSkill(u, 518301, 1)
	if b := u.has("hp_shield"); b == nil || b.pct != 80 {
		t.Fatalf("overflow shield = %+v", b)
	}
}

func TestNativeHealWithoutDebuffAndLunarianAtFiveStacks(t *testing.T) {
	for _, id := range []int64{254101, 254102, 254103} {
		f := supportFixture()
		u := &f.units[0]
		u.atk = 100
		u.skills = append(u.skills, id)
		p := f.act(u, 1)
		if p.Int("skill_bid") != id || p.Arr("effect_play")[0].Int("hp_changed") != []int64{189, 227, 272}[id%10-1] {
			t.Fatalf("sphere heal %d: %v", id, p)
		}
	}
	for id := int64(770301); id <= 770304; id++ {
		f := supportFixture()
		u := &f.units[0]
		u.skills = append(u.skills, id, id+100)
		for range 5 {
			f.addBuff(u, u, speedRule(initiative.Refs[id+100][0]))
		}
		p := f.act(u, 1)
		if p.Int("skill_bid") != id {
			t.Fatalf("five-stack grade %d: %v", id, p)
		}
	}
}

func TestNativeOpeningShieldAlsoAbsorbsAuthoredHits(t *testing.T) {
	f := mixedSkillFight(t, map[int64]string{151101: "flurry"},
		fightUnit{pos: 1, ours: true, atk: 20, skills: []int64{151101}}, fightUnit{pos: 10, skills: []int64{202301}})
	f.openingPassives()
	u := &f.units[1]
	shield := u.has("hp_shield")
	if shield == nil {
		t.Fatal("no opening shield")
	}
	before := shield.pct
	p := f.castSkill(&f.units[0], 151101, 1)
	if len(p.Arr("effect_play")) < 2 || u.hp != u.maxHP || shield.pct >= before {
		t.Fatalf("numeric shield versus template skill = %v, remaining %d", p, shield.pct)
	}
}

func TestWornAttackAndRevivalReactions(t *testing.T) {
	f := supportFixture()
	f.rng = rand.New(alwaysProc{})
	u, v := &f.units[0], &f.units[3]
	u.worn.groups = map[int64]int64{70010: 700105, 70011: 700116, 70012: 700126, 70013: 700136, 70014: 700146, 70015: 700156}
	v.buffs = []*activeBuff{{kind: "atk_up", bid: 10204, id: 5, remain: 2}}
	f.wornHit(u, v, 400, nil)
	if v.has("taunt") == nil || v.has("stun") == nil || v.has("speed_down") == nil || v.has("healing_down") == nil || v.has("atk_up") != nil || f.canRevive(v) {
		t.Fatalf("on-hit status effects %+v", v.buffs)
	}
	v.buffs = nil
	v.hp = 0
	v.worn.groups = map[int64]int64{70024: 700246, 70008: 700086, 70009: 700096}
	u.worn.groups = nil
	effects := f.wornHit(u, v, 10, nil)
	if v.hp != 550 || v.has("dodge_up") == nil || v.has("atk_up") == nil || len(effects) != 3 {
		t.Fatalf("revival effects %v", effects)
	}
	u.worn.groups = map[int64]int64{70036: 700366}
	f.units[1].worn.groups = map[int64]int64{70036: 700361}
	f.openingPassives()
	for _, tgt := range f.alive(true) {
		if b := tgt.has("hp_shield"); b == nil || b.pct != 150 {
			t.Fatalf("opening shield %v", b)
		}
	}
}

func TestWornPursuitEndsAfterOneNormal(t *testing.T) {
	f := supportFixture()
	f.rng = rand.New(alwaysProc{})
	u := &f.units[0]
	u.worn.groups = map[int64]int64{70002: 700026}
	var physical int64
	for _, s := range GameSkillSlots() {
		if s.Kind == "normal" && physicalSkill(skillTable[s.BID]) {
			physical = s.BID
			break
		}
	}
	u.skills = []int64{physical}
	f.units[3].hp = 1
	p := f.act(u, 1)
	if p.Arr("effect_play")[0].Int("is_dead") == 0 {
		t.Fatalf("setup did not kill front target %v", p)
	}
	next := f.nextPursuit(u, p, 2)
	if next == nil || next.Int("skill_bid") != physical || f.nextPursuit(u, next, 3) != nil {
		t.Fatalf("physical kill pursuit %v", next)
	}
}

func TestWornShelterCooldownAndCleanse(t *testing.T) {
	f := supportFixture()
	f.rng = rand.New(alwaysProc{})
	healer, ally, attacker := &f.units[0], &f.units[1], &f.units[3]
	healer.worn.groups = map[int64]int64{70105: 701057, 70037: 700376}
	ally.hp = 0
	f.wornHit(attacker, ally, 500, nil)
	if ally.hp != 100 || healer.hp != 400 {
		t.Fatalf("shelter target %d, donor %d", ally.hp, healer.hp)
	}
	ally.hp = 0
	f.round = 4
	f.wornHit(attacker, ally, 500, nil)
	if ally.hp != 0 {
		t.Fatal("shelter cooldown skipped")
	}
	f.round = 5
	f.wornHit(attacker, ally, 500, nil)
	if ally.hp != 80 {
		t.Fatal("shelter did not recover at fourth round")
	}
	f.addBuff(attacker, ally, buffRule{Bid: 33002, Kind: "stun", Negative: true, Chance: 100, Rounds: 2})
	f.castSkill(healer, 266101, 1)
	if ally.has("stun") != nil {
		t.Fatal("super cleanse did not prioritize controlled ally")
	}
}

func TestWornNamedTierWinsOverSourceLevel(t *testing.T) {
	p := store.Partner{Talents: []store.Talent{{SkillID: 700105}}, Artifacts: []store.ArtPiece{{Skills: []int64{700106}}}}
	if id := wornSkillsOf(p).groups[70010]; id != 700106 {
		t.Fatalf("selected grade %d", id)
	}
}

func TestWornHolySpiritOnNextRoundAndBanish(t *testing.T) {
	for _, banish := range []bool{false, true} {
		f := supportFixture()
		f.rng = rand.New(alwaysProc{})
		u, tgt := &f.units[0], &f.units[3]
		tgt.worn.groups = map[int64]int64{70043: 700436}
		if banish {
			u.worn.groups = map[int64]int64{70044: 700446}
		}
		tgt.hp = 0
		f.wornHit(u, tgt, 500, nil)
		f.round = 2
		f.wornSoulRound(nil)
		if banish && tgt.hp != 0 || !banish && tgt.hp != 300 {
			t.Fatalf("banish %v hp %d", banish, tgt.hp)
		}
		tgt.hp = 0
		f.wornHit(u, tgt, 500, nil)
		f.round = 3
		f.wornSoulRound(nil)
		if tgt.hp != 0 {
			t.Fatal("holy spirit repeated")
		}
	}
}
