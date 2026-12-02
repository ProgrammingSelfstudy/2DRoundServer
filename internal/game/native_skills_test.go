package game

import (
	"math/rand"
	"slices"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
)

func TestLifeSurgeryRanksAndPairing(t *testing.T) {
	lib, _ := skillbook.Default()
	display := NativePresentation(lib)
	for sid := int64(545401); sid <= 545404; sid++ {
		f := fightSim{units: []fightUnit{
			{pos: 4, ours: true, hp: 70, maxHP: 1000}, {pos: 2, ours: true, hp: 70, maxHP: 90},
			{pos: 1, ours: true, hp: 100, maxHP: 5000}, {pos: 3, ours: true, hp: 0, maxHP: 9999},
			{pos: 13, hp: 600, maxHP: 2000}, {pos: 12, hp: 600, maxHP: 1000},
			{pos: 10, hp: 300, maxHP: 300}, {pos: 11, hp: 0, maxHP: 9999},
		}}
		p := f.lifeSurgery(&f.units[0], sid, 6)
		if p.Int("order") != 6 || p.Int("actor") != 4 || p.Int("target") != 2 || len(p.Arr("effect_play")) != 4 {
			t.Fatalf("%d invalid swap action %+v", sid, p)
		}
		for i, want := range [][2]int64{{2, 90}, {12, 70}, {4, 600}, {13, 70}} {
			e := p.Arr("effect_play")[i]
			if e.Int("order") != int64(i+1) || e.Int("target") != want[0] || e.Int("hp") != want[1] ||
				e.Int("skill_bid_of_effect") != sid || e.Int("hp_changed") != 0 || e.Int("hp_exchange") != 1 || len(e.Arr("buff_list")) != 0 {
				t.Fatalf("rank %d exchange %d: %+v", sid, i, e)
			}
		}
		rule := skillTable[sid]
		if len(rule.Buffs) != 0 || rule.Description == "" || display[sid].Description != rule.Description ||
			f.units[2].hp != 100 || f.units[3].hp != 0 || f.units[6].hp != 300 {
			t.Fatalf("rank %d affected an unselected unit or retained the old rule", sid)
		}
	}
}

func TestLifeSurgeryAtRoundEndAgainstBoss(t *testing.T) {
	// Disable ordinary actions for one round so both directions of the swap can
	// be asserted independently of damage. Boss HP exceeds the signed hit field.
	law := fightUnit{pos: 1, ours: true, hp: 250, maxHP: 900, skills: []int64{545001, 545401}}
	boss, _ := monsterOf(monsterDef{Lev: 50}, 0)
	boss.hp, boss.maxHP = 3_000_000_000, 3_000_000_000
	for _, u := range []*fightUnit{&law, &boss} {
		u.buffs = []*activeBuff{{kind: "stun", remain: 2}}
	}
	r, _, sim := playFightOpts([]fightUnit{law}, []fightUnit{boss}, rand.New(rand.NewSource(8)), 1, true)
	plays := r[0].plays
	if len(plays) != 1 || plays[0].Int("skill_bid") != 545401 || len(plays[0].Arr("effect_play")) != 2 ||
		sim.units[0].hp != 900 || sim.units[1].hp != 250 || sim.units[0].damage != 0 || sim.units[0].healing != 0 || sim.units[1].taken != 0 {
		t.Fatalf("boss swap %+v, HP %d/%d", plays, sim.units[0].hp, sim.units[1].hp)
	}
	schema, err := proto.LoadSchema()
	if err != nil {
		t.Fatal(err)
	}
	fields := schema.Recv[20004]
	data, err := proto.Encode(proto.DefaultOptions(), fields, roundPlays(r[0], 1, combatDrama))
	if err != nil {
		t.Fatal(err)
	}
	report, err := proto.Decode(proto.DefaultOptions(), fields, data)
	if err != nil {
		t.Fatal(err)
	}
	sent := report.Arr("skill_plays")[0].Arr("effect_play")
	if len(sent) != 2 || sent[1].Int("hp") != 250 || sent[1].Int("hp_changed") != 0 || sent[0].Int("hp") != 900 {
		t.Fatalf("boss exchange on the wire: %+v", sent)
	}
	// Swap the sides. A full ally can lose HP when the highest enemy has less.
	sim.units[0].ours, sim.units[1].ours = false, true
	p := sim.lifeSurgery(&sim.units[0], 545401, 1)
	if sim.units[0].hp != 250 || sim.units[1].hp != 900 || len(p.Arr("effect_play")) != 2 {
		t.Fatalf("mirrored swap %+v", p)
	}
	sim.units[1].hp = 0
	if sim.lifeSurgery(&sim.units[0], 545401, 1) != nil || sim.lifeSurgery(&sim.units[1], 545401, 1) != nil {
		t.Fatal("a defeated side participated in a swap")
	}
}

func TestLifeSurgeryTrainingRound(t *testing.T) {
	l, sid, options := trainingCase(t, 545401)
	options.Health = map[int64]int64{1: 400, 2: 900, 4: 2600, 10: 2500, 11: 4700, 12: 4200, 13: 100, 14: 0, 15: 900}
	r := trainingStep(t, l, sid, options, "round")
	for pos, want := range map[int64]int64{1: 4700, 2: 4200, 4: 2600, 10: 2500, 11: 400, 12: 900, 14: 0} {
		if r.StateHealth[pos] != want {
			t.Fatalf("position %d got %d, want %d", pos, r.StateHealth[pos], want)
		}
	}
	if len(r.Passives) != 1 || !r.Passives[0].Triggered || len(r.Passives[0].Events) != 2 ||
		r.Statistics.TotalDamage != 0 || r.Statistics.TotalHealing != 0 || !damageRow(r.Statistics, 11).Exchanged {
		t.Fatalf("unexpected swap report %+v / %+v", r.Passives, r.Statistics)
	}
}

// Check the individual plays sent to the H5, not only the eventual HP totals.
func slashTargets(t *testing.T, plays []proto.Message, id, actor int64) []int64 {
	t.Helper()
	var hit []int64
	for _, p := range plays {
		if p.Int("skill_bid") != id || p.Int("actor") != actor {
			continue
		}
		effects := p.Arr("effect_play")
		if len(effects) < 2 || effects[0].Int("target") != p.Int("target") || effects[0].Int("effect_bid") != skillTable[id].Effects[0] ||
			effects[1].Int("target") != actor || effects[1].Int("effect_bid") != 5411011 || effects[1].Int("hp_cost") != 1 {
			t.Fatalf("invalid slash report: %+v", p)
		}
		for _, e := range effects[1:] {
			if e.Int("actor") == actor && e.Int("target") != actor && e.Int("hp_changed") < 0 {
				t.Fatalf("splash hit: %+v", p)
			}
		}
		hit = append(hit, p.Int("target"))
	}
	return hit
}

func TestPurgatorySlashGradesAndPursuit(t *testing.T) {
	lib, _ := skillbook.Default()
	for id := int64(541101); id <= 541104; id++ {
		opts := PreviewTraining{Interactive: true, EnemyDefense: 5000, TargetCount: 5, Health: map[int64]int64{10: 50, 11: 200, 12: 0}}
		report, err := PreviewGameSkill(lib, id, true, 5, 17, opts)
		if err != nil {
			t.Fatal(err)
		}
		positions := slashTargets(t, report.Actions.Arr("skill_plays"), id, 4)
		want := []int64{10, 11, 13}
		if !slices.Equal(positions, want) || !slices.Equal(report.Statistics.HitPositions, want) {
			t.Fatalf("%d: positions %v, hits %v", id, positions, report.Statistics.HitPositions)
		}
		damage := (100 + (id-541101)*30) * 10
		if report.Statistics.TotalDamage != 3*damage || report.Statistics.TotalHPLoss != 250+damage ||
			damageRow(report.Statistics, 4).HPCost != 2250 || damageRow(report.Statistics, 14).HPLoss != 0 {
			t.Fatalf("%d: %+v", id, report.Statistics)
		}
	}
	for _, c := range []struct {
		health map[int64]int64
		hits   []int64
	}{
		{nil, []int64{10}},
		{map[int64]int64{10: 0, 11: 0, 12: 0, 13: 1, 14: 1}, []int64{13, 14}},
		{map[int64]int64{4: 100, 10: 1}, []int64{10}},
		{map[int64]int64{10: 0, 11: 0, 12: 0, 13: 0, 14: 0}, nil},
	} {
		r, err := PreviewGameSkill(lib, 541101, true, 5, 17, PreviewTraining{Interactive: true, Health: c.health})
		if err != nil {
			t.Fatal(err)
		}
		if got := slashTargets(t, r.Actions.Arr("skill_plays"), 541101, 4); !slices.Equal(got, c.hits) {
			t.Fatalf("health %v: hits %v", c.health, got)
		}
	}
}

func TestPurgatorySlashInRealFightAndEnemyTeam(t *testing.T) {
	hero := fightUnit{pos: 4, ours: true, speed: 9999, hp: 1000, maxHP: 1000, atk: 100, skills: []int64{541001, 541101}}
	foes := []fightUnit{{pos: 16, hp: 5000, maxHP: 5000}, {pos: 13, hp: 2000, maxHP: 2000}, {pos: 10, hp: 10, maxHP: 10000}}
	r, _, _ := playFightOpts([]fightUnit{hero}, foes, rand.New(rand.NewSource(4)), 1, false)
	ps := r[0].plays
	if got := slashTargets(t, ps, 541101, 4); !slices.Equal(got, []int64{10, 13}) || ps[1].Arr("effect_play")[0].Int("hp_changed") != -100 ||
		ps[1].Arr("effect_play")[1].Int("hp") != 700 {
		t.Fatalf("formal slashes %+v", ps)
	}
	single := fightSim{round: 1, rng: rand.New(rand.NewSource(4)), units: []fightUnit{hero, foes[0]}}
	single.units[0].lastCast = map[int64]int{}
	single.castSkill(&single.units[0], 541101, 2)
	if single.units[0].hp != 850 || single.units[0].taken != 0 {
		t.Fatal("casting cost must be separate from damage received")
	}
	lib, _ := skillbook.Default()
	start := teamTestAction(t, lib, "", TeamAction{Action: "start", Members: []TeamSlot{{1, 10101, 1}, {2, 10101, 1}, {7, 10502, 5}, {13, 70501, 5}}})
	state, err := getTraining(start.Snapshot)
	if err != nil {
		t.Fatal(err)
	}
	state.Health[1], state.Health[2] = 1, 1
	team := teamTestAction(t, lib, saveTraining(state), TeamAction{Action: "cast", Actor: 13, Skill: 541101})
	if got := slashTargets(t, team.Actions.Arr("skill_plays"), 541101, 13); !slices.Equal(got, []int64{1, 2, 7}) {
		t.Fatalf("enemy-side team slashes %v", got)
	}
}

func TestNativeTargetPercentageInBattleAndPreview(t *testing.T) {
	lib, _ := skillbook.Default()
	slot, _ := FindGameSkill(151301)
	n := *slot.Native
	n.Mode, n.Order, n.Count, n.Percent, n.Damage, n.TargetHP = "percent", "front", 0, 50, 75, 2
	lib, err := TuneNativeSkill(lib, slot.BID, &n)
	if err != nil {
		t.Fatal(err)
	}
	report, err := PreviewGameSkill(lib, slot.BID, true, 6, 11, PreviewTraining{Health: map[int64]int64{10: 0}, TargetCount: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(report.Statistics.HitPositions, []int64{11, 12, 13}) || report.Statistics.TotalDamage != 3*(750+100) {
		t.Fatalf("percentage and attack/HP ratios: %+v", report.Statistics)
	}
	hero := fightUnit{pos: 4, ours: true, hp: 1000, maxHP: 1000, atk: 100, speed: 999, skills: []int64{151001, 151301}, publication: lib}
	var foes []fightUnit
	for pos := int64(10); pos < 15; pos++ {
		foes = append(foes, fightUnit{pos: pos, hp: 2000, maxHP: 2000})
	}
	// This spell first opens on round 2; request it directly on that round.
	sim := fightSim{round: 2, rng: rand.New(rand.NewSource(11)), units: append([]fightUnit{hero}, foes...)}
	u := &sim.units[0]
	u.lastCast = map[int64]int{}
	p := sim.castSkill(u, 151301, 2)
	if e := p.Arr("effect_play"); len(e) != 3 || e[0].Int("hp_changed") != -115 {
		t.Fatalf("formal configured skill: %+v", p)
	}
}

func TestTemplatePercentageUsesEligibleTargets(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	spell := *lib.Find("storm")
	spell.Targets = slices.Clone(spell.Targets)
	spell.Targets[0].Take = skillbook.All
	spell.Targets[0].TakePercent = 50
	lib, err = lib.EditSlot(151101, spell.ID, spell)
	if err != nil {
		t.Fatal(err)
	}
	r, err := PreviewGameSkill(lib, 151101, true, 5, 11, PreviewTraining{})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Statistics.HitPositions) != 3 {
		t.Fatalf("50%% of five enemies hit %v", r.Statistics.HitPositions)
	}
}
