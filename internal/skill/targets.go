package skill

import (
	"cmp"
	"math/bits"
	"math/rand"
	"slices"
)

// Unit uses the capture's formation positions: 1..9 on the left, 10..18 on the right.
type Unit struct {
	Pos, HP, MaxHP, Attack, Defense, Speed int64
	Career, Camp                           int64
	Buffs                                  []int64
}

type View struct {
	Units                    []Unit
	Caster, Attacker, Victim int64
}

// Cell returns the depth (front to back) and lane (across depths), both 1..3.
// A spirit or an absent event participant has no cell.
func Cell(pos int64) (row, column int) {
	if pos > 9 {
		pos -= 9
	}
	if pos < 1 || pos > 9 {
		return 0, 0
	}
	return int((pos-1)/3) + 1, int((pos-1)%3) + 1
}

// Compare HP fractions without truncation or overflowing a signed cross-product.
func fraction(a, b, c, d int64) int {
	hi, lo := bits.Mul64(uint64(a), uint64(d))
	otherHi, otherLo := bits.Mul64(uint64(c), uint64(b))
	return cmp.Or(cmp.Compare(hi, otherHi), cmp.Compare(lo, otherLo))
}

func (f Filter) matches(u *Unit) bool {
	return (len(f.Careers) == 0 || slices.Contains(f.Careers, u.Career)) &&
		(len(f.Camps) == 0 || slices.Contains(f.Camps, u.Camp)) &&
		(f.HasBuff == 0 || slices.Contains(u.Buffs, f.HasBuff)) &&
		(f.MinHP == nil || fraction(u.HP, u.MaxHP, *f.MinHP, 1000) >= 0) &&
		(f.MaxHP == nil || fraction(u.HP, u.MaxHP, *f.MaxHP, 1000) <= 0)
}

func (v View) sideMatches(side string, pos int64) bool {
	switch side {
	case "": // a derived group already has a source group
		return true
	case "self":
		return pos == v.Caster
	case "attacker":
		return pos == v.Attacker
	case "victim":
		return pos == v.Victim
	case "ally":
		return (pos <= 9) == (v.Caster <= 9)
	case "enemy":
		return (pos <= 9) != (v.Caster <= 9)
	}
	return false
}

func axis(pos int64, area string) int {
	row, col := Cell(pos)
	if area == "column" || area == "mostColumn" {
		return col
	}
	return row
}

func (g TargetGroup) inArea(units []*Unit, v View) []*Unit {
	switch g.Area {
	case "", "any":
		return units
	case "front", "middle", "back", "frontMiddle", "middleBack":
		return slices.DeleteFunc(units, func(u *Unit) bool {
			row, _ := Cell(u.Pos)
			switch g.Area {
			case "front":
				return row != 1
			case "middle":
				return row != 2
			case "back":
				return row != 3
			case "frontMiddle":
				return row == 3
			default:
				return row == 1
			}
		})
	}
	index := g.Index
	switch g.Anchor {
	case "caster":
		index = axis(v.Caster, g.Area)
	case "attacker":
		index = axis(v.Attacker, g.Area)
	case "victim":
		index = axis(v.Victim, g.Area)
	}
	if g.Area == "mostRow" || g.Area == "mostColumn" {
		var counts [4]int
		for _, u := range units {
			counts[axis(u.Pos, g.Area)]++
		}
		// units are in position order; equal populations keep the group
		// containing the lowest eligible position.
		for _, u := range units {
			if a := axis(u.Pos, g.Area); counts[a] > counts[index] {
				index = a
			}
		}
	}
	return slices.DeleteFunc(units, func(u *Unit) bool { return axis(u.Pos, g.Area) != index })
}

func (g TargetGroup) sort(units []*Unit, rng *rand.Rand) {
	switch g.Order {
	case "", "position", "front":
		// Position order already puts the front rank first.
	case "random":
		rng.Shuffle(len(units), func(i, j int) { units[i], units[j] = units[j], units[i] })
	default:
		slices.SortStableFunc(units, func(a, b *Unit) int {
			switch g.Order {
			case "lowestHP":
				return fraction(a.HP, a.MaxHP, b.HP, b.MaxHP)
			case "highestAttack":
				return cmp.Compare(b.Attack, a.Attack)
			case "highestSpeed":
				return cmp.Compare(b.Speed, a.Speed)
			default: // lowestDefense
				return cmp.Compare(a.Defense, b.Defense)
			}
		})
	}
}

type formation [19]*Unit

func (v View) board() formation {
	var board formation
	for i := range v.Units {
		u := &v.Units[i]
		if row, _ := Cell(u.Pos); row != 0 && u.HP > 0 && u.MaxHP > 0 && board[u.Pos] == nil {
			board[u.Pos] = u
		}
	}
	return board
}

// Select resolves every declared group once, before running any effect. Returned
// positions belong to this cast. No candidate order, buff or stat in v is changed.
func (d SkillDefinition) Select(v View, rng *rand.Rand) map[string][]int64 {
	board := v.board()
	groups := make(map[string][]int64, len(d.data.Targets))
	for _, g := range d.data.Targets {
		var candidates []*Unit
		for _, u := range board {
			if u == nil || !v.sideMatches(g.Side, u.Pos) || !g.Filter.matches(u) {
				continue
			}
			if g.From != "" && !slices.Contains(groups[g.From], u.Pos) || slices.Contains(groups[g.Exclude], u.Pos) {
				continue
			}
			candidates = append(candidates, u)
		}
		candidates = g.inArea(candidates, v)
		g.sort(candidates, rng)
		if g.Take != all {
			candidates = candidates[:min(int(g.Take), len(candidates))]
		}
		positions := make([]int64, len(candidates))
		for i, u := range candidates {
			positions[i] = u.Pos
		}
		groups[g.ID] = positions
	}
	return groups
}
