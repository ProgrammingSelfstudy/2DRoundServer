package game

import (
	"2droundserver/internal/proto"
)

func (f *fightSim) procWorn(u *fightUnit, group int64, parameter int) bool {
	rate := u.worn.rate(group, parameter)
	return rate >= 1000 || rate > 0 && f.rng.Int63n(1000) < rate
}

func (f *fightSim) wornOpeningShield(plays []proto.Message) []proto.Message {
	for _, side := range []bool{true, false} {
		friends := f.alive(side)
		var caster *fightUnit
		var best int64
		for _, u := range friends {
			value := u.maxHP * u.worn.rate(70036, 0) / 1000
			if value > best {
				caster, best = u, value
			}
		}
		if caster == nil {
			continue
		}
		id := caster.worn.groups[70036]
		row := wornRules[id]
		br := supportStatus(12600+row.Grade, "hp_shield", best, 2)
		c := supportCast{f: f, u: caster, sid: id}
		for _, t := range friends {
			c.give(t, br)
		}
		if len(c.effects) > 0 {
			for _, e := range c.effects {
				e["effect_bid"] = row.Effect
			}
			plays = append(plays, proto.Message{"order": len(plays) + 1, "actor": caster.pos, "target": caster.pos, "skill_bid": id, "effect_play": c.effects})
		}
	}
	return plays
}

func (f *fightSim) wornHit(caster, target *fightUnit, damage int64, effects []proto.Message) []proto.Message {
	if damage <= 0 || caster.ours == target.ours {
		return effects
	}
	emit := func(from, to *fightUnit, group, delta int64, entries []proto.Message) {
		id := from.worn.groups[group]
		e := roundStatusEffect(to, len(effects)+1, delta, entries)
		e["actor"], e["skill_bid_of_effect"], e["effect_bid"] = from.pos, id, wornRules[id].Effect
		effects = append(effects, e)
	}

	if target.hp > 0 {
		inflict := func(group, id int64, kind string, pct int64, rounds int) {
			r := supportStatus(id, kind, pct, rounds)
			r.Negative = true
			if e := f.addBuff(caster, target, r); e != nil {
				emit(caster, target, group, 0, []proto.Message{e})
			}
		}
		if f.procWorn(caster, 70010, 0) && !target.hasBid(19901) && !target.hasBid(19902) {
			bid := map[int64]int64{100: 32101, 200: 32103, 300: 32107, 360: 32107}[caster.worn.rate(70010, 1)]
			inflict(70010, bid, "healing_down", caster.worn.rate(70010, 1)/10, 3)
		}
		if f.procWorn(caster, 70012, 0) {
			var entries []proto.Message
			for _, b := range target.dispelNative(true, 99) {
				entries = append(entries, buffEntry(2, b, target.pos, f.round))
			}
			if len(entries) > 0 {
				emit(caster, target, 70012, 0, entries)
			}
		}
		if damage*1000 > target.maxHP*caster.worn.rate(70013, 0) && f.procWorn(caster, 70013, 1) {
			inflict(70013, 33002, "stun", 0, 2)
		}
		if f.procWorn(caster, 70014, 0) && !target.hasBid(31108) {
			inflict(70014, 24002, "taunt", 0, 1)
		}
		if f.procWorn(caster, 70015, 0) {
			slow := caster.worn.rate(70015, 1) / 10
			id := int64(23001)
			if slow == 15 {
				id = 23002
			}
			inflict(70015, id, "speed_down", slow, 2)
		}
	}
	if f.procWorn(caster, 70011, 0) {
		if target.hp == 0 {
			target.noReviveThrough = f.round + 3
		} else {
			r := supportStatus(32111, "no_revive", 0, 4)
			if e := f.addBuff(caster, target, r); e != nil {
				emit(caster, target, 70011, 0, []proto.Message{e})
			}
		}
	}
	if f.procWorn(target, 70038, 0) && caster.hp > 0 {
		reflected := min(caster.hp, damage*target.worn.rate(70038, 1)/1000)
		caster.loseHP(target, reflected)
		emit(target, caster, 70038, -reflected, nil)
	}
	if target.hp <= 0 {
		if f.procWorn(target, 70016, 0) {
			br := supportStatus(10204, "atk_up", target.worn.rate(70016, 1)/10, 2)
			for _, ally := range f.alive(target.ours) {
				if e := f.addBuff(target, ally, br); e != nil {
					emit(target, ally, 70016, 0, []proto.Message{e})
				}
			}
		}
		if f.canRevive(target) && f.procWorn(target, 70023, 0) {
			target.hp = 1
			emit(target, target, 70023, 1, nil)
			effects = f.wornRevived(target, effects)
			if target.worn.groups[70023] == 700236 {
				br := supportStatus(10204, "atk_up", target.worn.rate(70023, 1)/10, 1)
				br.Keep = true
				if e := f.addBuff(target, target, br); e != nil {
					emit(target, target, 70023, 0, []proto.Message{e})
				}
			}
		} else if f.canRevive(target) && f.procWorn(target, 70024, 0) {
			target.hp = max(1, target.maxHP*target.worn.rate(70024, 1)/1000)
			emit(target, target, 70024, target.hp, nil)
			effects = f.wornRevived(target, effects)
		}
	}
	effects = f.shelterAlly(target, effects)
	if target.hp == 0 && target.worn.groups[70043] != 0 && caster.worn.groups[70044] == 0 && f.canRevive(target) && !target.soulSpent {
		target.soulSpent = true
		target.soulRound = f.round
	}
	return effects
}

func (f *fightSim) canRevive(t *fightUnit) bool {
	return t.previewMods["disableRevive"] == 0 && !t.hasBid(32111) && (t.noReviveThrough == 0 || t.noReviveThrough < f.round)
}

func (f *fightSim) wornRevived(t *fightUnit, effects []proto.Message) []proto.Message {
	for _, group := range []int64{70008, 70009} {
		id := t.worn.groups[group]
		if id == 0 {
			continue
		}
		kind, bid := "atk_up", int64(10204)
		value := t.worn.rate(group, 0) / 10
		if group == 70008 {
			kind = "dodge_up"
			bid = []int64{31400, 31402, 31404, 31404}[wornRules[id].Grade-1]
		}
		br := supportStatus(bid, kind, value, 2)
		if e := f.addBuff(t, t, br); e != nil {
			hit := speedEffect(t, t, id, []proto.Message{e})
			hit["effect_bid"], hit["order"] = wornRules[id].Effect, len(effects)+1
			effects = append(effects, hit)
		}
	}
	return effects
}

// Each follow-up consumes the originating action. A successful follow-up never
// grants itself another follow-up via the same talent.
func (f *fightSim) wornPursuit(u *fightUnit, play proto.Message, order int) proto.Message {
	if play.Int("worn_followup") != 0 || u.hp <= 0 || u.has("stun") != nil || u.book != nil && u.book.runtime.Held(u.bookIndex) {
		return nil
	}
	last := play.Int("skill_bid")
	r := u.nativeSkill(last)
	if u.boundSkill(last) != nil {
		return nil
	}
	if !physicalSkill(r) {
		return f.wornCombo(u, last, r, order)
	}

	var kill, crit bool
	for _, e := range play.Arr("effect_play") {
		if e.Int("actor") == u.pos && e.Int("hp_changed") < 0 && e.Int("skill_bid_of_effect") == last {
			kill = kill || e.Int("is_dead") != 0
			crit = crit || e.Int("is_crit") != 0
		}
	}
	foes := f.alive(!u.ours)
	if len(foes) == 0 {
		return nil
	}
	bonus := int64(1000)
	if kill && f.procWorn(u, 70002, 0) {
		if v := u.worn.rate(70002, 1); v > 0 {
			bonus = v
		}
	} else if !crit || !f.procWorn(u, 70003, 0) {
		return f.wornCombo(u, last, r, order)
	}
	id := u.normalSkill()
	r = u.nativeSkill(id)
	if r.Dmg == 0 {
		r.Dmg = 100
	}
	r.Dmg = r.Dmg * bonus / 1000
	p := f.castNativeSkill(u, id, r, order, foes, f.alive(u.ours), false)
	if p != nil {
		p["worn_followup"] = 1
	}
	return p
}

func (f *fightSim) wornCleanse(u *fightUnit, sid int64, effects []proto.Message) []proto.Message {
	r := u.nativeSkill(sid)
	_, supportsHeal := supportHeals[sid]
	if r.Type != "active_skill" || r.Normal == 1 || (!supportsHeal && r.Heal == 0) || !f.procWorn(u, 70037, 0) {
		return effects
	}
	base := f.alive(u.ours)
	id := u.worn.groups[70037]
	if id == 700376 {
		var preferred []*fightUnit
		for _, t := range base {
			if t.dispellableBuff(false) != nil || t.book != nil && t.book.runtime.HasDispellable(t.bookIndex, false) {
				preferred = append(preferred, t)
			}
		}
		if len(preferred) > 0 {
			base = preferred
		}
	}
	if len(base) == 0 {
		return effects
	}
	t := base[f.rng.Intn(len(base))]
	if es := f.purge(t, 99); len(es) > 0 {
		e := speedEffect(u, t, id, es)
		e["effect_bid"], e["order"] = wornRules[id].Effect, len(effects)+1
		effects = append(effects, e)
	}
	return effects
}

func (f *fightSim) shelterAlly(t *fightUnit, effects []proto.Message) []proto.Message {
	if t.hp > 0 || !f.canRevive(t) {
		return effects
	}
	for _, ally := range f.alive(t.ours) {
		id := ally.worn.groups[70105]
		if id == 0 || ally.hp*1000 < ally.maxHP*ally.worn.rate(70105, 1) {
			continue
		}
		if last, ok := ally.lastCast[id]; ok && f.round-last < 4 {
			continue
		}
		cost := ally.hp * ally.worn.rate(70105, 0) / 1000
		if cost <= 0 {
			continue
		}
		ally.lastCast[id] = f.round
		ally.hp -= cost
		t.hp = min(t.maxHP, cost)
		for _, unit := range []*fightUnit{ally, t} {
			e := speedEffect(ally, unit, id, nil)
			e["effect_bid"], e["order"] = wornRules[id].Effect, len(effects)+1
			if unit == ally {
				e["hp_changed"], e["hp_cost"] = -cost, 1
			} else {
				e["hp_changed"] = t.hp
			}
			effects = append(effects, e)
		}
		return f.wornRevived(t, effects)
	}
	return effects
}

// Holy Spirit gets its first roll the round after death and a guaranteed
// revival on the fifth round, while the fight is still in progress.
func (f *fightSim) wornSoulRound(plays []proto.Message) []proto.Message {
	for i := range f.units {
		u := &f.units[i]
		if u.soulRound == 0 {
			continue
		}
		if u.hp > 0 {
			u.soulRound = 0
			continue
		}
		age := f.round - u.soulRound
		if age <= 0 || !f.canRevive(u) {
			continue
		}
		chance := u.worn.rate(70043, 0) + int64(age-1)*u.worn.rate(70043, 2)
		if age < 5 && f.rng.Int63n(1000) >= chance {
			continue
		}
		id := u.worn.groups[70043]
		u.soulRound = 0
		u.hp = max(1, u.maxHP*u.worn.rate(70043, 1)/1000)
		e := speedEffect(u, u, id, nil)
		e["effect_bid"], e["order"], e["hp_changed"] = wornRules[id].Effect, 1, u.hp
		effects := f.wornRevived(u, []proto.Message{e})
		plays = append(plays, proto.Message{"actor": u.pos, "target": u.pos, "skill_bid": id, "order": len(plays) + 1, "effect_play": effects})
	}
	return plays
}
