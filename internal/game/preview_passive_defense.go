package game

// These defenses scale with the current missing health. They are recomputed,
// including after a heal, so repeatedly looking at the panel cannot stack them.
func (b *trainingBattle) healthDefense() {
	u := b.owner()
	if u.maxHP <= 0 {
		return
	}
	missing := 100 * (u.maxHP - u.hp) / u.maxHP
	for _, id := range b.ids {
		if u.boundSkill(id) != nil {
			continue
		}
		c := passiveCast{trainingBattle: b, u: u, id: id, row: skillTable[id], passiveEvent: passiveEvent{kind: "hp"}}
		var percent int64
		switch id / 10 {
		case 75520:
			percent = missing / c.num(`每减少(\d+)%`, 5) * c.num(`提升(\d+)%防御`, 1)
		case 55620:
			percent = missing / c.num(`每降低(\d+)%`, 10) * c.num(`提高(\d+)%防御`, 5)
		default:
			continue
		}
		key := "失血防御"
		old := int64(0)
		for _, m := range b.state.Marks {
			if m.Pos == u.pos && m.Source == id && m.Name == key {
				old = m.Mods["def"]
			}
		}
		if old != percent {
			c.mark(u, key, 0, 1, map[string]int64{"def": percent})
		}
	}
}
