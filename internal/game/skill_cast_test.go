package game

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"testing"
	"testing/fstest"

	"2droundserver/internal/proto"
	"2droundserver/internal/skill"
	"2droundserver/internal/store"
)

func injectedSkills(t testing.TB, defs ...string) skill.Snapshot {
	t.Helper()
	files := fstest.MapFS{}
	for i, def := range defs {
		files[fmt.Sprintf("%d.json", i)] = &fstest.MapFile{Data: []byte(def)}
	}
	s, err := skill.Load(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testCatalog(t testing.TB) skill.Snapshot {
	t.Helper()
	s, err := skill.Load(os.DirFS("testdata"), "skill_defs")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestDefinedCast(t *testing.T) {
	const sid = 990801
	// The same ID in the legacy table would heal the caster. Only one path may execute.
	withSkill(t, sid, skillRule{Type: "active_skill", Side: 5, Heal: 999})
	const seed = 19
	caster := wireFighter(1, 90, 151001, sid)
	caster.defs = testCatalog(t)
	caster.lastCast = map[int64]int{}
	caster.crit, caster.atk = 0, 150
	friend := wireFighter(2, 70, 151001)
	friend.hp = friend.maxHP - 60
	friend.buffs = []*activeBuff{{id: 70, bid: 7, remain: 2, negative: true}, {id: 71, bid: 8, remain: 2, keep: true, negative: true}}
	f := fightSim{realDamage: true, round: 2, rng: rand.New(rand.NewSource(seed)), units: []fightUnit{caster, friend}, nextBuff: 71}
	for pos := int64(16); pos >= 11; pos-- {
		f.units = append(f.units, wireFighter(pos, 80, 151001))
	}
	oracle := rand.New(rand.NewSource(seed))
	chosen := []int64{11, 12, 13, 14, 15, 16}
	oracle.Shuffle(6, func(i, j int) { chosen[i], chosen[j] = chosen[j], chosen[i] })
	chosen = chosen[:3]
	status := slices.Sorted(slices.Values(chosen))
	oracle.Shuffle(3, func(i, j int) { status[i], status[j] = status[j], status[i] })
	schema, err := proto.LoadSchema()
	if err != nil {
		t.Fatal(err)
	}
	play := f.act(&f.units[0], 3)
	frame := encodeBattleFrame(t, schema, 20004, roundPlays(fightRound{plays: []proto.Message{play}}, 1, combatPrimus))
	wire, err := proto.Decode(proto.DefaultOptions(), schema.Recv[20004], frame[proto.HeaderSize:])
	if err != nil {
		t.Fatal(err)
	}
	got := wire.Arr("skill_plays")[0]
	es := got.Arr("effect_play")
	if got.Int("target") != chosen[0] || got.Int("skill_bid") != sid || len(es) != 10 || got.Int("order") != 3 {
		t.Fatalf("cast header/length: %v", got)
	}
	for i, e := range es {
		if e.Int("order") != int64(i+1) || e.Int("actor") != 1 || e.Int("skill_bid_of_effect") != sid {
			t.Fatalf("effect provenance: %v", e)
		}
	}
	for i, e := range es[:6] {
		if e.Int("target") != chosen[i/2] || e.Int("hp_changed") != -150 || e.Int("hp") != 100000-150*int64(1+i%2) || e.Int("effect_bid") != 9908001 {
			t.Fatalf("hit %d: %v", i, e)
		}
	}
	for i, e := range es[6:8] {
		b := e.Arr("buff_list")[0]
		if e.Int("target") != status[i] || e.Int("effect_bid") != 9908002 || b.Int("buff_bid") != 99081 || b.Int("action_type") != 1 || b.Int("remain_round") != 2 {
			t.Fatalf("buff %d: %v", i, e)
		}
		oracle.Int63n(100)
	}
	oracle.Int63n(100) // purge chance
	b := es[9].Arr("buff_list")[0]
	if es[8].Int("effect_bid") != 9908003 || es[8].Int("target") != 2 || es[8].Int("hp_changed") != 60 || es[9].Int("effect_bid") != 9908004 || b.Int("id") != 70 || b.Int("action_type") != 2 {
		t.Fatalf("support: %v", es[8:])
	}
	if f.units[0].damage != 900 || f.units[0].healing != 60 || len(f.units[1].buffs) != 1 || !f.units[1].hasBid(8) || f.rng.Int63() != oracle.Int63() {
		t.Fatal("wrong accounting, purge or RNG consumption")
	}
}

func TestDefinedFightScheduling(t *testing.T) {
	catalog := testCatalog(t)
	team := []fightUnit{wireFighter(1, 1, 151001, 990801)}
	foes := []fightUnit{wireFighter(11, 500, 151001, 515101)}
	rounds, _, _ := playFightWithSkills(team, foes, rand.New(rand.NewSource(8)), 4, true, catalog)
	for i, want := range []int64{151001, 990801, 151001, 990801} {
		found := false
		for j, p := range rounds[i].plays {
			if p.Int("actor") == 1 {
				found = true
				if p.Int("skill_bid") != want || want == 990801 && j != 0 {
					t.Fatalf("round %d play %d: %v", i+1, j, p)
				}
			}
		}
		if !found {
			t.Fatalf("no cast in round %d", i+1)
		}
	}
	team[0].skills = []int64{990801}
	rounds, _, _ = playFightWithSkills(team, foes, rand.New(rand.NewSource(8)), 1, true, catalog)
	if len(rounds[0].plays) != 1 || rounds[0].plays[0].Int("actor") != 11 {
		t.Fatal("cast an unavailable skill", rounds[0].plays)
	}
}

func TestDefinedDamageMatchesLegacyWireAndRNG(t *testing.T) {
	const sid = 990751
	for _, tc := range []struct {
		name, school, description string
		real, ours                bool
	}{
		{"campaign-floor", "physical", "物理伤害", false, true},
		{"boss", "magic", "魔法伤害", true, true},
		{"enemy", "physical", "体术伤害", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const seed = 37
			withSkill(t, sid, skillRule{Description: tc.description, Normal: 1, Type: "active_skill", Side: 1, How: "random", N: 3, Dmg: 109})
			catalog := injectedSkills(t, fmt.Sprintf(`{"skillBid":%d,"kind":"normal","verified":true,"targets":[{"id":"targets","side":"enemy","order":"random","take":3}],
				"effects":[{"verified":true,"kind":"damage","group":"targets","atkPct":109,"school":%q,"effectBid":%d}]}`, sid, tc.school, skillEffect(sid)))
			schema, err := proto.LoadSchema()
			if err != nil {
				t.Fatal(err)
			}
			cast := func(defs skill.Snapshot) ([]byte, int64) {
				first, other := int64(1), int64(11)
				if !tc.ours {
					first, other = other, first
				}
				u := wireFighter(first, 100, sid)
				u.crit, u.guild.damage = 1000, 91
				u.lastCast, u.defs = map[int64]int{}, defs
				f := fightSim{round: 1, units: []fightUnit{u}, maxEnemy: 60000, teamSize: 3, realDamage: tc.real, rng: rand.New(rand.NewSource(seed))}
				for i := int64(0); i < 3; i++ {
					v := wireFighter(other+i, 65, 151001)
					v.guild = guildCombatBonus{resistMagic: 200, resistPhysical: 80, tenacity: 55}
					v.buffs = []*activeBuff{{kind: "dmg_reduce", remain: 2, pct: 98}}
					if i == 0 {
						v.buffs = append(v.buffs, &activeBuff{kind: "shield", remain: 1, bid: 12501, id: 88})
					}
					if i == 2 {
						v.hp = 1
					}
					f.units = append(f.units, v)
				}
				p := f.castSkill(&f.units[0], sid, 2)
				return encodeBattleFrame(t, schema, 20004, roundPlays(fightRound{plays: []proto.Message{p}}, 0, combatDrama)), f.rng.Int63()
			}
			want, roll := cast(skill.Snapshot{})
			if got, next := cast(catalog); !bytes.Equal(got, want) || next != roll {
				t.Fatalf("same three hits diverged: wire match %v, next roll %d, want %d", bytes.Equal(got, want), next, roll)
			}
		})
	}
}

func TestDefinedGroupSkipsDeadWithoutReselecting(t *testing.T) {
	const sid = 990601
	d := injectedSkills(t, `{"skillBid":990601,"kind":"active","verified":true,"targets":[{"id":"one","side":"enemy","take":1},{"id":"none","side":"enemy","filter":{"camps":[99]},"take":"all"}],
		"effects":[{"verified":true,"school":"none","kind":"damage","group":"none","atkPct":100,"effectBid":1},{"verified":true,"school":"none","kind":"damage","group":"one","atkPct":100,"hits":4,"effectBid":2},
		{"verified":true,"kind":"addBuff","group":"one","buff":{"bid":555,"kind":"stun","rounds":3},"effectBid":3}]}`)
	u := wireFighter(1, 100, 151001, sid)
	u.lastCast, u.defs = map[int64]int{}, d
	sim := fightSim{round: 1, rng: rand.New(rand.NewSource(1)), units: []fightUnit{u, wireFighter(11, 50, 151001), wireFighter(12, 50, 151001)}}
	sim.units[1].hp = 1
	play := sim.act(&sim.units[0], 2)
	es := play.Arr("effect_play")
	if len(es) != 1 || es[0].Int("effect_bid") != 2 || es[0].Int("target") != 11 || es[0].Int("is_dead") != 1 || sim.units[2].hp != 100000 || len(sim.units[1].buffs) != 0 {
		t.Fatal(play)
	}
}

func TestSkillFormationCells(t *testing.T) {
	for _, ours := range []bool{true, false} {
		for form := int64(1); form <= formTypes; form++ {
			heroes := map[int64]store.Partner{}
			var slots []store.FormationSlot
			for slot := int64(1); slot <= formMaxPos; slot++ {
				heroes[slot] = store.Partner{BID: 30506, PartnerID: slot, Star: 5, Lev: 100, BreakLev: 5}
				slots = append(slots, store.FormationSlot{Pos: slot, PartnerID: slot})
			}
			units, objects := sideUnits(1, "local", slots, form, heroes, ours)
			if len(units) != formMaxPos || len(objects) != formMaxPos {
				t.Fatalf("formation %d: got %d fighters and %d objects", form, len(units), len(objects))
			}
			for i, u := range units {
				cell := battleCell(form, int64(i+1))
				wire, native := cell, cell
				if !ours {
					wire += 10
					native += 9
				}
				row, col := skill.Cell(u.selectionPos())
				// Native display columns run left to right. Front ranks of both
				// armies face each other while sharing client pos_to_col lanes.
				display := int64(3 - row)
				if !ours {
					display = int64(2 + row)
				}
				if u.pos != wire || objects[i].Int("pos") != wire || row != int((cell-1)/3)+1 || col != int((cell-1)%3)+1 || battleColumn(native) != display || u.career != objects[i].Int("career") {
					t.Fatalf("form %d slot %d pos %d row %d col %d", form, i+1, u.pos, row, col)
				}
			}
		}
	}
	for i, pos := range monsterPos {
		u, obj := monsterOf(monsterDef{Career: 4, Camp: 3, Lev: 1}, i)
		row, col := skill.Cell(u.selectionPos())
		if u.career != obj.Int("career") || u.camp != obj.Int("camp_type") || pos != obj.Int("pos") || int64(row+2) != battleColumn(pos) || col != int((pos-10)%3)+1 {
			t.Fatalf("native monster %d: row %d lane %d", pos, row, col)
		}
	}
}

func TestCapturedShadowLine(t *testing.T) {
	var fixture struct {
		Shadow []struct {
			Source        string
			Actor, Target int
			Effects       []struct {
				Target, HP int
				Bid        int `json:"effect_bid"`
				Before     int `json:"hp_before"`
				Delta      int `json:"hp_changed"`
				Buffs      int `json:"buff_count"`
			}
		}
	}
	b, err := os.ReadFile("testdata/skill_capture.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(b, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		line        int
		targets, hp []int
	}{
		{24, []int{5, 9, 4, 2, 6}, []int{2390, 4396, 511, 2348, 524}},
		{64, []int{9, 5, 4, 6, 2}, []int{2913, 3567, 1690, 723, 2125}},
	} {
		source := fmt.Sprintf("original-2026-11-01/followup-tower.jsonl:%d", tc.line)
		found := false
		for _, cast := range fixture.Shadow {
			if cast.Source != source {
				continue
			}
			found = true
			if cast.Actor != 13 || len(cast.Effects) != len(tc.targets) || cast.Target != tc.targets[0] {
				t.Fatalf("cast header %s", source)
			}
			for i, e := range cast.Effects {
				if e.Target != tc.targets[i] || e.Bid != 5173011 || e.Buffs != 0 || e.HP != tc.hp[i] || e.Before+e.Delta != e.HP {
					t.Fatalf("%s effect %d: %+v", source, i, e)
				}
			}
		}
		if !found {
			t.Fatalf("missing cast at %s", source)
		}
	}
}

func TestDefinedCastNotifiesUnmigratedPassives(t *testing.T) {
	const sid = 990802
	d := injectedSkills(t, `{"skillBid":990802,"kind":"active","verified":true,"targets":[{"id":"one","side":"enemy","take":1}],
		"effects":[{"verified":true,"school":"none","kind":"damage","group":"one","atkPct":100,"effectBid":1},{"verified":true,"kind":"addBuff","group":"one","buff":{"bid":555,"kind":"dot","pct":5,"rounds":2,"negative":true},"effectBid":2}]}`)
	u, enemy := wireFighter(1, 100, 151001, sid), wireFighter(11, 50, 151001, 509401, 778401)
	u.lastCast, u.defs = map[int64]int{}, d
	f := fightSim{round: 1, realDamage: true, rng: rand.New(rand.NewSource(1)), units: []fightUnit{u, enemy}}
	p := f.act(&f.units[0], 2)
	hurt, active := 0, 0
	for _, e := range p.Arr("effect_play") {
		switch e.Int("skill_bid_of_effect") {
		case 509401:
			hurt++
		case 778401:
			active++
		}
	}
	if hurt != 1 || active != 1 || f.units[1].stackCount(10731) != 1 || f.units[1].stackCount(77911) != 1 {
		t.Fatalf("wanted one on-hit and one on-active reaction: %v", p)
	}
}

func TestDefinedNormalOnLegacyFallback(t *testing.T) {
	const normal, pure = 990803, 990804
	withSkill(t, pure, skillRule{Type: "active_skill", Side: 5})
	d := injectedSkills(t, `{"skillBid":990803,"kind":"normal","verified":true,"targets":[{"id":"one","side":"enemy","take":1}],
		"effects":[{"verified":true,"school":"none","kind":"damage","group":"one","atkPct":100,"effectBid":19}]}`)
	u := wireFighter(1, 100, pure, normal)
	u.lastCast, u.defs = map[int64]int{}, d
	f := fightSim{round: 1, realDamage: true, rng: rand.New(rand.NewSource(1)), units: []fightUnit{u, wireFighter(11, 50, 151001)}}
	p := f.castSkill(&f.units[0], pure, 2)
	if p.Int("skill_bid") != normal || len(p.Arr("effect_play")) != 1 || p.Arr("effect_play")[0].Int("effect_bid") != 19 || len(f.units[0].lastCast) != 1 || f.units[0].lastCast[normal] != 1 {
		t.Fatal(p)
	}
}

func TestDefinedCastTakeChangesWireTargets(t *testing.T) {
	for _, tc := range []struct {
		name, take, filter string
		want               []int64
	}{{"all", `"all"`, "", []int64{11, 12, 13, 14, 15, 16}}, {"three", "3", "", []int64{11, 12, 13}}, {"no candidates", "1", `,"filter":{"camps":[99]}`, nil}} {
		t.Run(tc.name, func(t *testing.T) {
			d := injectedSkills(t, fmt.Sprintf(`{"skillBid":990807,"kind":"active","verified":true,"targets":[{"id":"hit","side":"enemy","order":"position","take":%s%s}],
				"effects":[{"verified":true,"school":"none","kind":"damage","group":"hit","atkPct":100,"effectBid":17}]}`, tc.take, tc.filter))
			u := wireFighter(1, 90, 990807)
			u.lastCast, u.defs = map[int64]int{}, d
			f := fightSim{round: 1, realDamage: true, rng: rand.New(rand.NewSource(1)), units: []fightUnit{u}}
			for pos := int64(16); pos > 10; pos-- {
				f.units = append(f.units, wireFighter(pos, 80, 151001))
			}
			p := f.act(&f.units[0], 2)
			var got []int64
			for _, e := range p.Arr("effect_play") {
				got = append(got, e.Int("target"))
			}
			if !slices.Equal(got, tc.want) || len(got) == 0 && p != nil {
				t.Fatalf("take %s: got %v", tc.take, p)
			}
		})
	}
}

func TestSkillNativeAndHeroGridBoundary(t *testing.T) {
	for cell := int64(1); cell <= 9; cell++ {
		hero := wireFighter(cell+10, 100)
		native, _ := monsterOf(monsterDef{Lev: 1}, 0)
		native.pos = cell + 9
		ally := wireFighter(cell, 100)
		if hero.selectionPos() != cell+9 || native.selectionPos() != cell+9 || ally.selectionPos() != cell {
			t.Fatalf("cell %d maps to hero %d, native %d, ally %d", cell, hero.selectionPos(), native.selectionPos(), ally.selectionPos())
		}
	}
	invalid := wireFighter(10, 100)
	if invalid.selectionPos() != 0 {
		t.Fatal("out-of-range hero aliased the left side")
	}
}
