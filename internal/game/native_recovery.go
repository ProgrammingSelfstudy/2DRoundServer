package game

import (
	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
)

func (f *fightSim) absorbNativeShield(t *fightUnit, damage int64, entries []proto.Message) (int64, []proto.Message) {
	for damage > 0 {
		b := t.has("hp_shield")
		if b == nil {
			break
		}
		absorbed := min(b.pct, damage)
		damage -= absorbed
		b.pct -= absorbed
		if b.pct == 0 {
			b.remain = 0
			t.dropBuff(b)
			entries = append(entries, buffEntry(2, b, t.pos, f.round))
		}
	}
	return damage, entries
}

// Oden sacrifices up to his current HP. The attack scales with the amount paid
// even if his current HP is below the listed percentage of maximum HP.
func (f *fightSim) odenSlash(u *fightUnit, sid int64, r skillRule, order int, foes []*fightUnit) proto.Message {
	if len(foes) == 0 {
		return nil
	}
	t := foes[0]
	for _, foe := range foes[1:] {
		if foe.hp > t.hp {
			t = foe
		}
	}
	cost := min(u.hp, u.maxHP*[]int64{15, 20, 25, 25}[sid%10-1]/100)
	damage := cost * 15 / 10 * dealtPct(u) / 100 * takenPct(t) / 100
	var entries []proto.Message
	if shield := t.has("shield"); shield != nil {
		damage = 0
		shield.remain = 0
		t.dropBuff(shield)
		entries = append(entries, buffEntry(2, shield, t.pos, f.round))
	}
	var effects []proto.Message
	damage = f.shareAttack(u, t, damage, sid, &effects)
	damage, entries = f.absorbNativeShield(t, damage, entries)
	if t.book != nil {
		damage = t.book.runtime.Absorb(t.bookIndex, damage)
	}
	damage = min(damage, t.hp)
	t.loseHP(u, damage)
	for _, status := range r.Buffs {
		if status.Negative {
			if e := f.addBuff(u, t, status); e != nil {
				entries = append(entries, e)
			}
		}
	}
	hit := roundStatusEffect(t, len(effects)+1, -damage, entries)
	hit["actor"], hit["skill_bid_of_effect"], hit["effect_bid"] = u.pos, sid, r.Effects[0]
	effects = append(effects, hit)
	if damage > 0 {
		effects = f.wornHit(u, t, damage, effects)
		effects = f.afterSupportHit(u, t, sid, effects)
	}
	if t.hp == 0 && f.preview == nil {
		t.buffs = nil
	}
	cost = min(cost, u.hp)
	u.hp -= cost
	self := roundStatusEffect(u, len(effects)+1, -cost, nil)
	self["skill_bid_of_effect"], self["effect_bid"], self["hp_cost"] = sid, r.Effects[1], 1
	u.lastCast[sid] = f.round
	return proto.Message{"order": order, "actor": u.pos, "target": t.pos, "skill_bid": sid, "talk_pos": 0, "talk_content": "", "effect_play": append(effects, self)}
}

func (f *fightSim) HealingReceived(source, target int, amount int64) int64 {
	t := &f.units[target]
	var u *fightUnit
	if source >= 0 {
		u = &f.units[source]
	}
	return t.effectiveHealing(trainingHeal(u, t, amount))
}
func (f *fightSim) CanRevive(target int) bool { return f.canRevive(&f.units[target]) }

// Damage transferred by these statuses does not recursively trigger another
// transfer. Do not count the raw hit and the transferred portion twice.
func (f *fightSim) shareAttack(caster, target *fightUnit, damage, sid int64, effects *[]proto.Message) int64 {
	if damage <= 0 || target.ours == caster.ours {
		return damage
	}
	transfer := func(to *fightUnit, amount int64) {
		delta := min(to.hp, amount)
		to.loseHP(caster, delta)
		entry := speedEffect(caster, to, sid, nil)
		entry["order"], entry["hp_changed"] = len(*effects)+1, -delta
		*effects = append(*effects, entry)
	}
	if b := target.has("soul_barrier"); b != nil {
		var linked []*fightUnit
		for _, other := range f.alive(target.ours) {
			if other != target && other.has("soul_barrier") != nil {
				linked = append(linked, other)
			}
		}
		share := damage / int64(len(linked)+1)
		if share > 0 {
			for _, other := range linked {
				transfer(other, share)
				damage -= share
			}
		}
	}
	if b := target.has("guard"); b != nil && b.caster != nil && b.caster != target && b.caster.hp > 0 {
		share := damage * b.pct / 100
		transfer(b.caster, share)
		damage -= share
	}
	return damage
}

func (f *fightSim) AbsorbDamage(target int, damage int64) (int64, []skillbook.NativeBuff) {
	left, entries := f.absorbNativeShield(&f.units[target], damage, nil)
	var removed []skillbook.NativeBuff
	for _, entry := range entries {
		removed = append(removed, skillbook.NativeBuff{ID: entry.Int("id"), BID: entry.Int("buff_bid")})
	}
	return left, removed
}

func (u *fightUnit) passivesBlocked() bool {
	return u.hasBid(538431) || u.hasBid(22001) || u.hasBid(22002) || u.hasBid(33040)
}

func (f *fightSim) BlocksPassives(target int) bool { return f.units[target].passivesBlocked() }

func (f *fightSim) sanctuary(target *fightUnit, sid int64) proto.Message {
	if target.hp*100 >= target.maxHP*40 {
		return nil
	}
	for _, b := range target.buffs {
		if b.bid != 16601 || b.remain <= 0 {
			continue
		}
		target.dropBuff(b)
		b.remain = 0
		amount := target.maxHP * 40 / 100
		if target.hp == 0 {
			if !f.canRevive(target) {
				return nil
			}
			amount = target.maxHP * 25 / 100
		}
		delta := target.gainHP(b.caster, amount)
		e := speedEffect(b.caster, target, sid, []proto.Message{buffEntry(2, b, target.pos, f.round)})
		e["hp_changed"] = delta
		return e
	}
	return nil
}

func (f *fightSim) afterSupportHit(caster, target *fightUnit, sid int64, effects []proto.Message) []proto.Message {
	effects = f.afterSpriteHit(caster, target, sid, effects)
	if e := f.sanctuary(target, sid); e != nil {
		e["order"] = len(effects) + 1
		effects = append(effects, e)
	}
	if target.hp > 0 {
		for _, b := range target.buffs {
			if b.bid < 16901 || b.bid > 16903 {
				continue
			}
			burn := supportStatus(21101, "dot", 7, 1)
			burn.Chance = []int64{50, 65, 80}[b.bid-16901]
			burn.Base = "caster_maxhp"
			if e := f.addBuff(target, caster, burn); e != nil {
				hit := speedEffect(target, caster, sid, []proto.Message{e})
				hit["order"] = len(effects) + 1
				effects = append(effects, hit)
			}
			break
		}
	}
	if caster.hasBid(538441) {
		stun := supportStatus(28001, "stun", 0, 2)
		stun.Chance = 33
		if e := f.addBuff(caster, caster, stun); e != nil {
			hit := speedEffect(caster, caster, sid, []proto.Message{e})
			hit["order"] = len(effects) + 1
			effects = append(effects, hit)
		}
	}
	return effects
}
