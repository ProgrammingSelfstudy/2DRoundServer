package game

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand"
	"os"
	"slices"
	"testing"

	"2droundserver/internal/proto"
)

const (
	reviewHit   = `{"verified":true,"id":"hit","kind":"damage","group":"g","effectBid":801,"atkPct":100,"school":"none"}`
	reviewHeal  = `{"verified":true,"kind":"heal","group":"g","effectBid":802,"atkPct":50}`
	reviewPurge = `{"verified":true,"kind":"purge","group":"g","effectBid":803,"count":1}`
	reviewBuff  = `{"verified":true,"kind":"addBuff","group":"g","effectBid":804,"buff":{"kind":"other","rounds":3,"bid":98765}}`
)

func reviewSkill(id int64, kind, fields, groups, effects string) string {
	return fmt.Sprintf(`{"skillBid":%d,"kind":%q,"verified":true,%s"targets":[%s],"effects":[%s]}`, id, kind, fields, groups, effects)
}

func TestDefinedWorthAndFallback(t *testing.T) {
	const support, attack = 991101, 991102
	const self = `{"id":"g","side":"self","take":1}`
	const enemy = `{"id":"g","side":"enemy","take":"all"}`
	const empty = `{"id":"g","side":"enemy","filter":{"camps":[99]},"take":1}`
	neg := &activeBuff{bid: 9090, remain: 2, negative: true}
	keep := &activeBuff{bid: 9091, remain: 2, negative: true, keep: true}
	have := &activeBuff{bid: 98765, remain: 1, kind: "other"}
	tests := []struct {
		name, group, effect string
		missing             int64
		buffs               []*activeBuff
		want                bool
	}{
		{"full heal", self, reviewHeal, 0, nil, false}, {"injured heal", self, reviewHeal, 7, nil, true},
		{"empty purge", self, reviewPurge, 0, nil, false}, {"protected purge", self, reviewPurge, 0, []*activeBuff{keep}, false}, {"removable purge", self, reviewPurge, 0, []*activeBuff{neg}, true},
		{"already buffed", self, reviewBuff, 0, []*activeBuff{have}, false}, {"new buff", self, reviewBuff, 0, nil, true},
		{"stacking buff", self, `{"verified":true,"kind":"addBuff","group":"g","effectBid":804,"buff":{"kind":"other","rounds":3,"bid":98765,"stack":true}}`, 0, []*activeBuff{have}, true},
		{"empty damage group", empty, reviewHit, 0, nil, false}, {"empty mixed groups", empty, reviewHit + "," + reviewBuff, 0, nil, false},
		{"one useful effect", self, reviewHeal + "," + reviewPurge, 0, []*activeBuff{neg}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defs := injectedSkills(t, reviewSkill(support, "active", `"cast":{"priority":3},`, tc.group, tc.effect), reviewSkill(attack, "active", "", enemy, reviewHit))
			for _, fallback := range []int64{attack, 151001, 0} {
				slots := []int64{support}
				if fallback != 0 {
					slots = append(slots, fallback, 527201)
				}
				f := skillBattle(11, wireFighter(1, 100, slots...), wireFighter(11, 80))
				u := &f.units[0]
				u.defs = defs
				u.hp -= tc.missing
				for _, b := range tc.buffs {
					copy := *b
					u.buffs = append(u.buffs, &copy)
				}
				want := fallback
				if tc.want {
					want = support
				}
				p := f.act(u, 2)
				if want == 0 {
					if p != nil || len(u.lastCast) != 0 {
						t.Fatalf("skipped action wrote %v, %v", p, u.lastCast)
					}
				} else if p.Int("skill_bid") != want || len(u.lastCast) != 1 || u.lastCast[want] != 1 {
					t.Fatalf("want %d, got %v, cooldowns %v", want, p, u.lastCast)
				}
			}
		})
	}
	for _, slots := range [][]int64{nil, {527201}, {999999991}, {support, 527201}} {
		f := skillBattle(9, wireFighter(1, 80, slots...), wireFighter(11, 40))
		f.units[0].defs = injectedSkills(t, reviewSkill(support, "normal", "", self, reviewHeal))
		if p := f.act(&f.units[0], 2); p != nil || len(f.units[0].lastCast) != 0 {
			t.Fatalf("no usable attack in %v: %v", slots, p)
		}
	}
	f := skillBattle(9, wireFighter(1, 80, support, attack), wireFighter(11, 40))
	f.units[0].defs = injectedSkills(t, reviewSkill(support, "normal", "", self, reviewHeal), reviewSkill(attack, "normal", "", enemy, reviewHit))
	if p := f.act(&f.units[0], 2); p.Int("skill_bid") != attack || len(f.units[0].lastCast) != 1 {
		t.Fatalf("first useful normal: %v", p)
	}

}

type countedSource struct {
	rand.Source
	draws int
}

func (s *countedSource) Int63() int64 { s.draws++; return s.Source.Int63() }

func TestDefinedRandomWorthUsesCastTargetsOnce(t *testing.T) {
	const sid = 991103
	const pool = `{"id":"pool","side":"ally","order":"random","take":2},{"id":"g","from":"pool","order":"random","take":1}`
	const filtered = `{"id":"g","side":"ally","filter":{"maxHPPermille":999},"order":"random","take":1}`
	const two = `{"id":"g","side":"ally","order":"random","take":2}`
	for _, tc := range []struct {
		name, groups string
		wounded      int
		cast         bool
	}{
		{"none", pool, 0, false}, {"ambiguous derived group", pool, 2, false}, {"all injured", pool, 3, true},
		{"explicit injury filter", filtered, 2, true}, {"at least one of two", two, 2, true}, {"may miss injury", two, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := injectedSkills(t, reviewSkill(sid, "active", `"cast":{"priority":2},`, tc.groups, reviewHeal))
			for seed := int64(0); seed < 8; seed++ {
				f := skillBattle(seed, wireFighter(1, 50, sid, 151001), wireFighter(2, 40), wireFighter(3, 30), wireFighter(11, 80))
				source := &countedSource{Source: rand.NewSource(seed)}
				f.rng = rand.New(source)
				u := &f.units[0]
				u.defs = d
				u.crit = 0
				for i := 0; i < tc.wounded; i++ {
					f.units[i].hp -= 300
				}
				want := int64(151001)
				if tc.cast {
					want = sid
				}
				for range 3 {
					if got, _ := f.selectAction(u); got != want || source.draws != 0 {
						t.Fatalf("preview picked %d and drew %d words", got, source.draws)
					}
				}
				oracle := rand.New(rand.NewSource(seed))
				positions := []int64{1, 2, 3}
				shuffle := func(ps []int64) { oracle.Shuffle(len(ps), func(i, j int) { ps[i], ps[j] = ps[j], ps[i] }) }
				if tc.cast {
					switch tc.groups {
					case pool:
						shuffle(positions)
						positions = positions[:2]
						slices.Sort(positions)
						shuffle(positions)
						positions = positions[:1]
					case filtered:
						positions = positions[:tc.wounded]
						shuffle(positions)
						positions = positions[:1]
					case two:
						shuffle(positions)
						positions = positions[:2]
					}
				} else {
					positions = []int64{11}
				}
				p := f.act(u, 2)
				if p.Int("skill_bid") != want || !slices.Equal(effectTargets(p), positions) || len(u.lastCast) != 1 || u.lastCast[want] != 1 || tc.cast && u.healing <= 0 || f.rng.Int63() != oracle.Int63() {
					t.Fatalf("seed %d: skill %d, targets %v, expected %v, healing %d", seed, p.Int("skill_bid"), effectTargets(p), positions, u.healing)
				}
			}
		})
	}
}

func TestDefinedUselessPriorityDoesNotChangeInitiative(t *testing.T) {
	const id = 991104
	d := injectedSkills(t, reviewSkill(id, "active", `"cast":{"priority":4},`, `{"id":"g","side":"self","take":1}`, reviewHeal))
	rounds, _, f := playFightWithSkills([]fightUnit{wireFighter(1, 10, id, 151001)}, []fightUnit{wireFighter(11, 100, 151001)}, rand.New(rand.NewSource(8)), 1, true, d)
	p := rounds[0].plays
	if len(p) != 2 || p[0].Int("actor") != 11 || p[1].Int("skill_bid") != id || f.units[0].lastCast[id] != 1 {
		t.Fatalf("heal should become useful after the faster enemy attacks: %v", p)
	}
}

func TestDefinedAttachedEffects(t *testing.T) {
	const id = 991105
	const groups = `{"id":"g","side":"enemy","take":"all"},{"id":"part","from":"g","filter":{"camps":[2]},"take":"all"}`
	const hit = `{"verified":true,"id":"hit","kind":"damage","group":"g","effectBid":21,"school":"none","atkPct":100,"hits":2}`
	const stun = `{"verified":true,"kind":"addBuff","group":"part","effectBid":22,"chance":55,"attachTo":"hit","buff":{"kind":"stun","rounds":2,"bid":941}}`
	const purge = `{"verified":true,"kind":"purge","group":"g","effectBid":23,"chance":70,"count":1,"attachTo":"hit"}`
	const single = `{"verified":true,"kind":"addBuff","group":"part","effectBid":24,"buff":{"kind":"other","rounds":1,"bid":942}}`
	d := injectedSkills(t, reviewSkill(id, "active", "", groups, hit+","+stun+","+purge+","+single))
	schema, err := proto.LoadSchema()
	if err != nil {
		t.Fatal(err)
	}
	results := make(map[[2]bool]bool)
	for seed := int64(0); seed < 12; seed++ {
		f := skillBattle(seed, wireFighter(1, 100, id), wireFighter(11, 50), wireFighter(12, 50), wireFighter(13, 50))
		u := &f.units[0]
		u.defs = d
		u.atk, u.crit = 10, 500
		for i := 1; i <= 3; i++ {
			f.units[i].camp = int64(1 + i%2)
			f.units[i].buffs = []*activeBuff{{id: int64(i + 10), bid: 943, kind: "other", negative: true, remain: 2}}
		}
		f.units[3].hp = 1
		p := f.act(u, 2)
		frame := encodeBattleFrame(t, schema, 20004, roundPlays(fightRound{plays: []proto.Message{p}}, 0, combatDrama))
		wire, err := proto.Decode(proto.DefaultOptions(), schema.Recv[20004], frame[proto.HeaderSize:])
		if err != nil {
			t.Fatal(err)
		}
		play := wire.Arr("skill_plays")[0]
		es := play.Arr("effect_play")
		if !slices.Equal(effectTargets(play), []int64{11, 11, 12, 12, 13, 11}) {
			t.Fatalf("rows %v", effectTargets(play))
		}
		oracle := rand.New(rand.NewSource(seed))
		for i, e := range es[:5] {
			wantCrit := oracle.Int63n(1000) < 500
			if (e.Int("is_crit") != 0) != wantCrit || e.Int("effect_bid") != 21 || e.Int("order") != int64(i+1) {
				t.Fatalf("seed %d wrong hit %d", seed, i)
			}
		}
		add := oracle.Int63n(100) < 55
		purge1, purge2 := oracle.Int63n(100) < 70, oracle.Int63n(100) < 70
		results[[2]bool{add, purge1}] = true
		oracle.Int63n(100) // standalone grant, after both attached effects
		want := make([][]int64, 6)
		if add {
			want[1] = append(want[1], 941)
		}
		if purge1 {
			want[1] = append(want[1], -943)
		}
		if purge2 {
			want[3] = append(want[3], -943)
		}
		want[5] = []int64{942}
		for i, e := range es {
			var got []int64
			for _, b := range e.Arr("buff_list") {
				bid := b.Int("buff_bid")
				if b.Int("action_type") == 2 {
					bid = -bid
				}
				got = append(got, bid)
			}
			if !slices.Equal(got, want[i]) {
				t.Fatalf("seed %d row %d buffs %v want %v", seed, i, got, want[i])
			}
		}
		if es[4].Int("is_dead") != 1 || len(f.units[3].buffs) != 0 || es[5].Int("effect_bid") != 24 || f.rng.Int63() != oracle.Int63() {
			t.Fatalf("death, independent effect or RNG at seed %d", seed)
		}
	}
	if len(results) != 4 {
		t.Fatalf("missing probability outcomes: %v", results)
	}
	t.Run("preserve shield removal", func(t *testing.T) {
		const effects = reviewHit + `,{"kind":"addBuff","verified":true,"effectBid":22,"group":"g","attachTo":"hit","buff":{"bid":947,"kind":"other","rounds":2}}`
		f := skillBattle(9, wireFighter(1, 80, id), wireFighter(11, 70))
		u, target := &f.units[0], &f.units[1]
		u.crit = 1000
		u.defs = injectedSkills(t, reviewSkill(id, "active", "", `{"id":"g","side":"enemy","take":1}`, effects))
		target.buffs = []*activeBuff{{id: 77, bid: 12501, kind: "shield", remain: 1}}
		es := f.act(u, 2).Arr("effect_play")
		oracle := rand.New(rand.NewSource(9))
		oracle.Int63n(100) // the status rolls; a shield absorbs before the crit roll
		if len(es) != 1 || es[0].Int("hp_changed") != 0 || es[0].Int("is_crit") != 0 || f.rng.Int63() != oracle.Int63() {
			t.Fatalf("shielded hit: %v", es)
		}
		b := es[0].Arr("buff_list")
		if len(b) != 2 || b[0].Int("buff_bid") != 12501 || b[0].Int("action_type") != 2 || b[1].Int("buff_bid") != 947 || b[1].Int("action_type") != 1 {
			t.Fatalf("merged status entries: %v", b)
		}
	})

}

func TestDefinedAttachPurgeToHeal(t *testing.T) {
	const id = 991106
	e := `{"verified":true,"id":"heal","kind":"heal","group":"g","effectBid":61,"atkPct":100,"hits":2},
	{"verified":true,"kind":"purge","group":"g","effectBid":62,"count":1,"attachTo":"heal"}`
	f := skillBattle(4, wireFighter(1, 100, id), wireFighter(11, 50))
	u := &f.units[0]
	u.defs = injectedSkills(t, reviewSkill(id, "active", "", `{"id":"g","side":"self","take":1}`, e))
	u.hp -= 3
	u.buffs = []*activeBuff{{bid: 123, negative: true, remain: 2}}
	hits := f.act(u, 2).Arr("effect_play")
	if len(hits) != 2 || len(hits[0].Arr("buff_list")) != 0 || hits[0].Int("hp_changed") != 3 || hits[1].Int("hp_changed") != 0 || hits[1].Int("effect_bid") != 61 || len(hits[1].Arr("buff_list")) != 1 || hits[1].Arr("buff_list")[0].Int("action_type") != 2 || len(u.buffs) != 0 {
		t.Fatal(hits)
	}
}

func TestDefinedInt64Settlement(t *testing.T) {
	const top = math.MaxInt64
	for _, tc := range []struct{ a, pct, div, want int64 }{{top, 1, 100, top / 100}, {top, 99, 100, top - top/100 - 1}, {top, 100, 100, top}, {top, 1000, 100, top}, {11, 50, 100, 5}} {
		if got := scaleAmount(tc.a, tc.pct, tc.div); got != tc.want {
			t.Fatalf("%d * %d / %d: %d want %d", tc.a, tc.pct, tc.div, got, tc.want)
		}
	}
	u := wireFighter(1, 80)
	u.atk = top
	v := wireFighter(11, 60)
	v.hp, v.maxHP = top, top
	v.guild.resistPhysical, v.guild.resistMagic = 200, 400
	f := skillBattle(4, u, v)
	caster, target := &f.units[0], &f.units[1]
	caster.crit = 0
	target.buffs = []*activeBuff{{kind: "dmg_reduce", pct: 50, remain: 2}}
	for _, tc := range []struct {
		school string
		resist int64
	}{{"none", 0}, {"physical", 200}, {"magic", 400}} {
		target.hp = top
		delta, _, _ := f.damageTarget(caster, target, 1000, skillRule{school: tc.school, Description: "物理伤害"})
		base := int64(top)
		if tc.school != "none" {
			base /= 2
		}
		if want := base - scaleAmount(base, tc.resist, 1000); delta != -want || target.hp != top-want {
			t.Fatalf("%s: delta %d want %d", tc.school, delta, -want)
		}
	}
	target.hp = 1
	if heal := healTarget(caster, target, 1000); heal != top-1 || target.hp != top || caster.damage != top {
		t.Fatalf("max heal or totals: %d, %+v", heal, caster)
	}
	target.buffs = []*activeBuff{{kind: "dot", base: "target_maxhp", pct: 99, casterAtk: top, remain: 2, caster: caster}}
	f.startOfRound()
	if target.hp != top/100+1 {
		t.Fatalf("DOT overflow: %d", target.hp)
	}
}

func TestSkillCaptureDamageCampsAndPositions(t *testing.T) {
	b, err := os.ReadFile("testdata/skill_capture.json")
	if err != nil {
		t.Fatal(err)
	}
	var data struct {
		Damage []struct {
			Attacker, Defender *int
			Zero, One          int
		} `json:"opposing_damage_camps"`
		Heroes []struct {
			Pos, Count int
			Source     string
		} `json:"opposing_hero_positions"`
	}
	if err := json.Unmarshal(b, &data); err != nil {
		t.Fatal(err)
	}
	want := map[[2]int]int{{1, 2}: 2, {2, 3}: 1, {3, 1}: 66, {5, 4}: 1, {7, 1}: 90, {7, 2}: 117, {7, 3}: 67, {7, 4}: 32, {7, 5}: 46}
	var ones, zeros, unknown int
	for _, row := range data.Damage {
		zeros += row.Zero
		ones += row.One
		if row.Attacker == nil || row.Defender == nil {
			unknown += row.Zero
			if row.One != 0 {
				t.Fatal(row)
			}
			continue
		}
		pair := [2]int{*row.Attacker, *row.Defender}
		if pair == [2]int{4, 5} || row.One != want[pair] || row.One > 0 && row.Zero != 0 {
			t.Fatalf("unexpected damage pair %v: %d/%d", pair, row.Zero, row.One)
		}
		delete(want, pair)
	}
	if len(want) != 0 || ones != 422 || unknown != 68 || zeros != 571 {
		t.Fatalf("missing %v, zero=%d, one=%d, unknown=%d", want, zeros, ones, unknown)
	}
	var pos []int
	total := 0
	for _, h := range data.Heroes {
		if h.Count <= 0 || h.Source == "" {
			t.Fatal(h)
		}
		pos = append(pos, h.Pos)
		total += h.Count
	}
	if !slices.Equal(pos, []int{10, 11, 12, 13, 14, 15, 16, 17, 18}) || total != 430 {
		t.Fatalf("opposing hero positions %v, n=%d", pos, total)
	}
}
