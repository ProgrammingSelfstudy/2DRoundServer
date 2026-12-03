package game

import "2droundserver/internal/proto"

// A secondary cast is evaluated against the surviving formation. The scale is
// scoped to this cast and is restored before any further unit acts.
func (f *fightSim) wornCombo(u *fightUnit, sid int64, r skillRule, order int) proto.Message {
	var group int64
	switch {
	case physicalSkill(r):
		group = 75020
	case magicSkill(r):
		group = 75000
	default:
		return nil
	}
	if !f.procWorn(u, group, 0) {
		return nil
	}
	foes := f.alive(!u.ours)
	if len(foes) == 0 {
		return nil
	}
	u.wornCastScale = u.worn.rate(group, 1)
	defer func() { u.wornCastScale = 0 }()
	p := f.castNativeSkill(u, sid, r, order, foes, f.alive(u.ours), false)
	if p != nil {
		p["worn_followup"] = 1
	}
	return p
}

func scaledCast(u *fightUnit, value int64) int64 {
	if u.wornCastScale == 0 {
		return value
	}
	return value * u.wornCastScale / 1000
}

func (f *fightSim) advanceAgility(u *fightUnit) {
	u.agileSpeed = 0
	if u.worn.groups[70102] == 0 || u.camp == 0 {
		return
	}
	count := 0
	for _, ally := range f.alive(u.ours) {
		if ally != u && ally.camp == u.camp {
			count++
		}
	}
	if count > 0 {
		u.agileSpeed = u.worn.rate(70102, min(4, count)-1)
	}
}

func (f *fightSim) accumulateCharge(u *fightUnit) {
	id := u.worn.groups[70101]
	if id == 0 || u.lastCast[id] == f.round {
		return
	}
	u.lastCast[id] = f.round
	u.chargeBonus += u.worn.rate(70101, 0)
}

func (f *fightSim) modifyActiveBuff(caster *fightUnit, r buffRule) buffRule {
	if caster.wornActive == 0 {
		return r
	}
	if r.Negative {
		r.Chance = min(100, r.Chance+caster.worn.rate(70106, 1)/10)
		if spriteControl(r.Kind, r.Bid) {
			r.Chance = scaledCast(caster, r.Chance)
		}
	} else if caster.longBuff && r.Rounds > 0 && r.Rounds < 99 {
		r.Rounds++
	}
	return r
}

func (f *fightSim) startActiveBuffs(caster *fightUnit, sid int64, r skillRule) {
	if r.Type != "active_skill" || r.Normal == 1 {
		return
	}
	caster.wornActive = sid
	id := caster.worn.groups[70106]
	if id == 0 || r.Side == 1 {
		return
	}
	if last, ok := caster.lastCast[id]; ok && f.round-last < 2 {
		return
	}
	positive := false
	for _, b := range r.Buffs {
		if !b.Negative {
			positive = true
			break
		}
	}
	if positive && f.procWorn(caster, 70106, 0) {
		caster.longBuff = true
		caster.lastCast[id] = f.round
	}
}

func (f *fightSim) shieldPierce(u, t *fightUnit, damage int64) (int64, int64) {
	rate := u.worn.rate(70100, 1)
	if rate == 0 {
		return damage, 0
	}
	shielded := t.has("shield") != nil || t.has("hp_shield") != nil || t.book != nil && t.book.runtime.HasShield(t.bookIndex)
	if !shielded && f.preview != nil {
		for _, m := range f.preview.state.Marks {
			if m.Pos == t.pos && (m.Shield > 0 || m.Mods["blockOne"] > 0) {
				shielded = true
				break
			}
		}
	}
	if !shielded {
		return damage, 0
	}
	damage = damage * (1000 + u.worn.rate(70100, 0)) / 1000
	direct := damage * rate / 1000
	return damage - direct, direct
}

func (f *fightSim) wornControlHeal(u *fightUnit) proto.Message {
	id := u.worn.groups[70021]
	if id != 700216 || u.lastCast[id] == f.round {
		return nil
	}
	u.lastCast[id] = f.round
	delta := u.gainHP(u, u.maxHP*u.worn.rate(70021, 1)/1000)
	if delta <= 0 {
		return nil
	}
	e := speedEffect(u, u, id, nil)
	e["hp_changed"], e["effect_bid"] = delta, wornRules[id].Effect
	return e
}
