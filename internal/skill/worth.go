package skill

import "math/bits"

type positionSet uint32

func slot(pos int64) positionSet { return 1 << pos }
func (s positionSet) count() int { return bits.OnesCount32(uint32(s)) }

// Bounds describe the size and membership of a group before any random draw.
type membership struct {
	certain, possible positionSet
	lower, upper      int
}

// CanAffect proves that a cast has a useful recipient without rolling targets.
// Ambiguous support casts yield to the next skill; actual shuffles stay unbiased.
func (d SkillDefinition) CanAffect(v View, useful func(Effect, int64) bool) bool {
	board := v.board()
	groups := make(map[string]membership, len(d.data.Targets))
	for _, g := range d.data.Targets {
		m := g.membership(v, &board, groups)
		groups[g.ID] = m
		if m.lower == 0 {
			continue
		}
		var benefit positionSet
		for _, e := range d.data.Effects {
			if e.Group != g.ID {
				continue
			}
			for ps := m.possible &^ benefit; ps != 0; ps &= ps - 1 {
				pos := int64(bits.TrailingZeros32(uint32(ps)))
				if useful(e, pos) {
					benefit |= slot(pos)
				}
			}
		}
		if m.certain&benefit != 0 || m.lower > (m.possible&^benefit).count() {
			return true
		}
	}
	return false
}

func (g TargetGroup) membership(v View, board *formation, groups map[string]membership) membership {
	if g.From != "" && g.From == g.Exclude {
		return membership{}
	}
	parent, excluded := groups[g.From], groups[g.Exclude]
	var candidates []*Unit
	var eligible positionSet
	for _, u := range board {
		if u == nil || !v.sideMatches(g.Side, u.Pos) || !g.Filter.matches(u) {
			continue
		}
		p := slot(u.Pos)
		if g.From != "" && parent.possible&p == 0 || excluded.certain&p != 0 {
			continue
		}
		candidates = append(candidates, u)
		eligible |= p
	}
	if g.From == "" {
		parent = membership{eligible, eligible, eligible.count(), eligible.count()}
	}
	certain := eligible & parent.certain &^ excluded.possible
	// With uncertain membership a different row/column can win the population
	// comparison. At least ceil(n/3) units will still be in the winning line.
	crowded := (g.Area == "mostRow" || g.Area == "mostColumn") && certain != eligible
	if !crowded {
		candidates = g.inArea(candidates, v)
		eligible = 0
		for _, u := range candidates {
			eligible |= slot(u.Pos)
		}
	}
	certain &= eligible
	// Remove at most the number of eligible slots that an uncertain exclusion
	// can still occupy. For example, excluding a random two from five leaves three.
	removed := min((eligible & excluded.possible).count(), excluded.upper-excluded.certain.count())
	lower := max(certain.count(), parent.lower-(parent.possible&^eligible).count()-removed)
	upper := min(parent.upper, eligible.count())
	if crowded {
		certain, lower = 0, (lower+2)/3
	}
	if g.Take == all || int(g.Take) >= len(candidates) {
		return membership{certain, eligible, lower, upper}
	}
	k := int(g.Take)
	if g.Order == "random" {
		return membership{0, eligible, min(k, lower), min(k, upper)}
	}
	// Sorting is deterministic. A possible candidate after k required units
	// cannot be selected. A required one in the first k is always selected.
	g.sort(candidates, nil)
	var must, may positionSet
	required := 0
	for i, u := range candidates {
		p := slot(u.Pos)
		may |= p
		if certain&p != 0 {
			if i < k {
				must |= p
			}
			required++
			if required == k {
				break
			}
		}
	}
	return membership{must, may, min(k, lower), min(k, upper)}
}
