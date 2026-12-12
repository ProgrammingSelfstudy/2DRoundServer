package skill

import (
	"fmt"
	"math"
	"math/rand"
	"slices"
	"strings"
	"testing"
)

func testDefinition(t *testing.T, groups string) SkillDefinition {
	t.Helper()
	d, err := Decode([]byte(document(groups, hit)))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func unitsAt(positions ...int64) []Unit {
	var units []Unit
	for _, pos := range positions {
		units = append(units, Unit{Pos: pos, HP: 100, MaxHP: 100})
	}
	return units
}

func TestSelectCandidateCounts(t *testing.T) {
	for _, n := range []int{0, 1, 3, 5, 6} {
		for _, take := range []string{"9", "1", "3", "5", `"all"`} {
			t.Run(fmt.Sprintf("%d/%s", n, take), func(t *testing.T) {
				const seed = 712
				d := testDefinition(t, fmt.Sprintf(`{"id":"all","side":"enemy","order":"random","take":%s}`, take))
				view := View{Caster: 1, Units: unitsAt(15, 14, 13, 12, 11, 10)[:n]}
				got := d.Select(view, rand.New(rand.NewSource(seed)))["all"]
				// The input is reversed. The shuffle must start at stable position order.
				want := []int64{10, 11, 12, 13, 14, 15}[6-n:]
				rand.New(rand.NewSource(seed)).Shuffle(n, func(i, j int) { want[i], want[j] = want[j], want[i] })
				limit := map[string]int{"9": 9, "1": 1, "3": 3, "5": 5, `"all"`: n}[take]
				if !slices.Equal(got, want[:min(n, limit)]) {
					t.Fatalf("got %v, want %v", got, want[:min(n, limit)])
				}
			})
		}
	}
}

func TestSelectAreaOnBothSides(t *testing.T) {
	for _, tc := range []struct {
		area  string
		extra string
		want  []int64
	}{
		{"front", "", []int64{1, 2, 3}}, {"middle", "", []int64{4, 5, 6}}, {"back", "", []int64{7, 8, 9}},
		{"frontMiddle", "", []int64{1, 2, 3, 4, 5, 6}}, {"middleBack", "", []int64{4, 5, 6, 7, 8, 9}},
		{"row", `,"index":2`, []int64{4, 5, 6}}, {"column", `,"index":2`, []int64{2, 5, 8}},
		{"row", `,"anchor":"caster"`, []int64{4, 5, 6}}, {"column", `,"anchor":"caster"`, []int64{3, 6, 9}},
		{"mostRow", "", []int64{1, 2, 3}}, {"mostColumn", "", []int64{1, 4, 7}},
	} {
		for _, shift := range []int64{0, 9} {
			t.Run(fmt.Sprintf("%s%s/%d", tc.area, tc.extra, shift), func(t *testing.T) {
				d := testDefinition(t, fmt.Sprintf(`{"id":"all","side":"enemy","area":%q,"take":"all"%s}`, tc.area, tc.extra))
				v := View{Caster: 15 - shift} // cell 6 on the other side
				for pos := int64(9); pos > 0; pos-- {
					v.Units = append(v.Units, unitsAt(shift+pos)...)
				}
				got := d.Select(v, nil)["all"]
				want := slices.Clone(tc.want)
				for i := range want {
					want[i] += shift
				}
				if !slices.Equal(got, want) {
					t.Fatalf("got %v want %v", got, want)
				}
			})
		}
	}
}

func TestSelectPredicatesAndTies(t *testing.T) {
	v := View{Caster: 2, Attacker: 11, Victim: 3, Units: unitsAt(2, 3, 15, 14, 13, 12, 11, 10, 10, 0, 18, 41)}
	for i := range v.Units {
		u := &v.Units[i]
		u.Career, u.Camp, u.Buffs = 3, 4, []int64{8}
		switch u.Pos {
		case 10:
			u.Attack, u.Defense, u.Speed, u.HP = 20, 20, 20, 81
		case 11:
			u.Attack, u.Defense, u.Speed, u.HP = 30, 30, 30, 75
		case 12:
			u.Attack, u.Defense, u.Speed, u.HP = 30, 30, 30, 75
		case 13:
			u.HP, u.MaxHP, u.Career = 140, 200, 2
		case 14:
			u.Camp, u.HP = 1, 0
		case 15:
			u.Buffs = nil
		case 18:
			u.HP = 0
		}
	}
	for _, tc := range []struct {
		name, side, fields string
		want               []int64
	}{
		{"unique-live", "enemy", "", []int64{10, 11, 12, 13, 15}},
		{"ally", "ally", "", []int64{2, 3}}, {"self", "self", "", []int64{2}},
		{"attack", "enemy", `,"order":"highestAttack"`, []int64{11, 12, 10, 13, 15}},
		{"speed", "enemy", `,"order":"highestSpeed"`, []int64{11, 12, 10, 13, 15}},
		{"defense", "enemy", `,"order":"lowestDefense"`, []int64{13, 15, 10, 11, 12}},
		{"hp", "enemy", `,"order":"lowestHP"`, []int64{13, 11, 12, 10, 15}},
		{"combined-filter", "enemy", `,"filter":{"careers":[3],"camps":[4],"hasBuff":8,"minHPPermille":750,"maxHPPermille":800}`, []int64{11, 12}},
		{"camp-filter", "enemy", `,"filter":{"camps":[2]}`, nil},
		{"most-front", "enemy", `,"area":"mostRow"`, []int64{10, 11, 12}},
		{"most-column-tie", "enemy", `,"area":"mostColumn"`, []int64{10, 13}},
		{"front-order", "enemy", `,"order":"front"`, []int64{10, 11, 12, 13, 15}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testDefinition(t, fmt.Sprintf(`{"id":"all","side":%q,"take":"all"%s}`, tc.side, tc.fields))
			if got := d.Select(v, nil)["all"]; !slices.Equal(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
	if fraction(math.MaxInt64-1, math.MaxInt64, math.MaxInt64-2, math.MaxInt64-1) <= 0 {
		t.Fatal("large HP fractions lost precision")
	}
}

func TestRandomGroupsInDeclarationOrder(t *testing.T) {
	const groups = `{"id":"all","side":"enemy","order":"random","take":5},
	{"id":"child","from":"all","order":"random","take":2},
	{"id":"rest","side":"enemy","from":"all","exclude":"child","take":"all"}`
	d, err := Decode([]byte(document(groups, strings.Replace(hit, `"group":"all"`, `"group":"rest"`, 1))))
	if err != nil {
		t.Fatal(err)
	}
	v := View{Caster: 1, Units: unitsAt(14, 13, 15, 10, 12, 11)}
	before := slices.Clone(v.Units)
	rng, oracle := rand.New(rand.NewSource(31)), rand.New(rand.NewSource(31))
	got := d.Select(v, rng)
	all := []int64{10, 11, 12, 13, 14, 15}
	oracle.Shuffle(6, func(i, j int) { all[i], all[j] = all[j], all[i] })
	all = all[:5]
	child := slices.Sorted(slices.Values(all))
	oracle.Shuffle(5, func(i, j int) { child[i], child[j] = child[j], child[i] })
	child = child[:2]
	rest := slices.DeleteFunc(slices.Sorted(slices.Values(all)), func(p int64) bool { return slices.Contains(child, p) })
	if !slices.Equal(got["all"], all) || !slices.Equal(got["child"], child) || !slices.Equal(got["rest"], rest) || rng.Int63() != oracle.Int63() {
		t.Fatalf("selection %v, want %v / %v / %v and the same next roll", got, all, child, rest)
	}
	for i, u := range before {
		if u.Pos != v.Units[i].Pos {
			t.Fatal("selection reordered battlefield")
		}
	}
}

func TestCrowdedAreasAfterFiltering(t *testing.T) {
	v := View{Caster: 1, Units: unitsAt(11, 13, 14, 15, 16, 17, 18)}
	for i := range v.Units {
		v.Units[i].Camp = 3
	}
	v.Units[1].Camp = 2
	for _, tc := range []struct {
		area string
		want []int64
	}{{"mostRow", []int64{16, 17, 18}}, {"mostColumn", []int64{11, 14, 17}}} {
		d := testDefinition(t, fmt.Sprintf(`{"id":"all","side":"enemy","area":%q,"filter":{"camps":[3]},"take":"all"}`, tc.area))
		if got := d.Select(v, nil)["all"]; !slices.Equal(got, tc.want) {
			t.Fatalf("area %s, got %v want %v", tc.area, got, tc.want)
		}
	}
}

func TestSkillWorthBounds(t *testing.T) {
	v := View{Caster: 1, Units: unitsAt(10, 11, 12, 13, 14, 15)}
	for i := range v.Units {
		v.Units[i].Attack = int64(i)
		v.Units[i].Camp = int64(i % 2)
	}
	for _, tc := range []struct {
		name, groups string
		good         []int64
		want         bool
	}{
		{"exclude random two", `{"id":"two","side":"enemy","order":"random","take":2},{"id":"all","side":"enemy","exclude":"two","take":"all"}`, []int64{10, 11, 12}, true},
		{"exclude may remove all useful", `{"id":"two","side":"enemy","order":"random","take":2},{"id":"all","side":"enemy","exclude":"two","take":"all"}`, []int64{10, 11}, false},
		{"exclude self source", `{"id":"two","side":"enemy","order":"random","take":2},{"id":"all","from":"two","exclude":"two","take":"all"}`, []int64{10, 11, 12, 13, 14, 15}, false},
		{"derived ordered", `{"id":"five","side":"enemy","order":"random","take":5},{"id":"all","from":"five","order":"highestAttack","take":1}`, []int64{10, 11, 12, 13, 14, 15}, true},
		{"populated line after random", `{"id":"five","side":"enemy","order":"random","take":5},{"id":"all","from":"five","area":"mostRow","take":"all"}`, []int64{10, 11, 13, 14, 15}, true},
		{"uncertain filter", `{"id":"three","side":"enemy","order":"random","take":3},{"id":"all","from":"three","filter":{"camps":[1]},"take":1}`, []int64{11, 13, 15}, false},
		{"stable ordering", `{"id":"all","side":"enemy","order":"highestAttack","take":2}`, []int64{14}, true},
		{"stable ordering misses", `{"id":"all","side":"enemy","order":"highestAttack","take":2}`, []int64{13}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testDefinition(t, tc.groups)
			got := d.CanAffect(v, func(_ Effect, pos int64) bool { return slices.Contains(tc.good, pos) })
			if got != tc.want {
				t.Fatalf("guaranteed=%v, want %v", got, tc.want)
			}
			if got {
				for seed := int64(0); seed < 60; seed++ {
					selected := d.Select(v, rand.New(rand.NewSource(seed)))["all"]
					if !slices.ContainsFunc(selected, func(pos int64) bool { return slices.Contains(tc.good, pos) }) {
						t.Fatalf("seed %d, false guarantee %v", seed, selected)
					}
				}
			}
		})
	}
}
