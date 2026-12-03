package game

import (
	"slices"

	"2droundserver/internal/proto"
)

// Each row corresponds to one native grade. Healing and shields use the
// coefficient of the named caster, even when a different ally receives them.
type supportHeal struct {
	targets                            int
	attack, flat, maxHP, revive, regen int64
	overflow                           bool
}

var supportHeals = map[int64]supportHeal{
	246301: {targets: 3, attack: 135},
	247101: {targets: 3, attack: 57, flat: 82, regen: 10}, 247102: {targets: 4, attack: 65, flat: 95, regen: 15}, 247103: {targets: 4, attack: 80, flat: 108, regen: 20},
	247301: {targets: 1, attack: 185, flat: 110, revive: 109}, 247302: {targets: 1, attack: 207, flat: 128, revive: 128}, 247303: {targets: 1, attack: 230, flat: 146, revive: 157},
	248301: {targets: 1, maxHP: 15}, 248302: {targets: 1, maxHP: 20}, 248303: {targets: 1, maxHP: 25}, 248304: {targets: 1, maxHP: 25},
	266101: {targets: 2, attack: 130},
	518301: {targets: 99, attack: 90, overflow: true}, 518302: {targets: 99, attack: 108, overflow: true}, 518303: {targets: 99, attack: 130, overflow: true},
	528101: {targets: 3, attack: 76}, 528102: {targets: 3, attack: 90}, 528103: {targets: 3, attack: 108}, 528104: {targets: 3, attack: 108},
	532101: {targets: 99, attack: 50, overflow: true}, 532102: {targets: 99, attack: 60, overflow: true}, 532103: {targets: 99, attack: 70, overflow: true}, 532104: {targets: 99, attack: 70, overflow: true},
	557101: {targets: 99, attack: 100}, 557102: {targets: 99, attack: 130}, 557103: {targets: 99, attack: 160}, 557104: {targets: 99, attack: 200},
}

func nativeSupportGroup(group int64) bool {
	switch group {
	case 24630, 24710, 24730, 24810, 24830, 26610, 50930, 51430, 51830, 52210, 52810, 53210, 53510, 53830, 54930, 55710:
		return true
	}
	return false
}

type supportCast struct {
	f       *fightSim
	u       *fightUnit
	sid     int64
	effects []proto.Message
}

func (c *supportCast) emit(t *fightUnit, delta int64, entries []proto.Message) {
	e := speedEffect(c.u, t, c.sid, entries)
	e["order"], e["hp_changed"] = len(c.effects)+1, delta
	c.effects = append(c.effects, e)
}

func supportStatus(id int64, kind string, value int64, rounds int) buffRule {
	s := trainingStatuses[id]
	return buffRule{Bid: id, Name: s.Name, Kind: kind, Pct: value, Rounds: rounds, Chance: 100, Keep: s.Keep, Stack: s.Stack, Negative: s.Negative}
}

func (c *supportCast) give(t *fightUnit, status buffRule) {
	if e := c.f.addBuff(c.u, t, status); e != nil {
		c.emit(t, 0, []proto.Message{e})
	}
}

func (c *supportCast) healAllies(h supportHeal, r skillRule, friends, foes []*fightUnit) {
	grade := int(c.sid % 10)
	targets := c.f.targetsOf(c.u, r, foes, friends)
	amount := atkOf(c.u)*r.Heal/100 + h.flat
	if h.revive > 0 {
		for i := range c.f.units {
			t := &c.f.units[i]
			if t.ours == c.u.ours && t.hp == 0 && c.f.canRevive(t) {
				c.emit(t, t.gainHP(c.u, atkOf(c.u)*h.revive/100), nil)
				c.effects = c.f.wornRevived(t, c.effects)
				return
			}
		}
	}
	if h.maxHP > 0 {
		targets = []*fightUnit{c.u}
		amount = c.u.maxHP * h.maxHP / 100
	}
	if c.sid == 247103 && c.u.hp*100 < c.u.maxHP*35 {
		amount = amount * 3 / 2
		h.regen = h.regen * 3 / 2
	}
	for cast := 0; cast < 3; cast++ {
		for _, t := range targets {
			var entries []proto.Message
			if h.maxHP > 0 {
				entries = c.f.purge(t, 99)
			}
			value := activeTrainingHeal(c.u, t, amount)
			if c.f.preview != nil {
				value = c.f.preview.shift(t, value, true, c.sid)
			}
			adjusted := t.effectiveHealing(trainingHeal(c.u, t, value))
			delta := t.gainHP(c.u, value)
			if h.overflow && adjusted > delta {
				sh := supportStatus(16301, "hp_shield", adjusted-delta, 2)
				for _, br := range r.Buffs {
					if br.Bid == sh.Bid {
						sh.Chance = br.Chance
						break
					}
				}
				if e := c.f.addBuff(c.u, t, sh); e != nil {
					entries = append(entries, e)
				}
			}
			c.emit(t, delta, entries)
			switch c.sid / 10 {
			case 24630:
				br := r.Buffs[0]
				br.Kind, br.Pct = "control_resist", 10
				c.give(t, br)
			case 24710:
				c.give(t, supportStatus(51010+int64(grade), "regen", h.regen, 2))
			case 51830:
				if grade > 1 {
					c.give(t, r.Buffs[1])
				}
			case 52810:
				if grade >= 3 {
					c.give(t, r.Buffs[1])
				}
			}
		}
		if c.sid/10 != 53210 || cast == 2 {
			break
		}
		chance := []int{20, 30, 40, 40}[grade-1]
		if cast == 1 {
			chance = []int{10, 10, 20, 20}[grade-1]
		}
		if c.f.rng.Intn(100) >= chance {
			break
		}
	}
	switch c.sid / 10 {
	case 52810:
		for _, t := range pickTargets(targets, skillRule{How: "random", N: min(grade, 2)}, c.f.rng) {
			c.give(t, r.Buffs[0])
		}
	case 55710:
		rank := skillRule{How: "max_atk", N: grade + 1}
		for _, t := range pickTargets(friends, rank, c.f.rng) {
			c.give(t, r.Buffs[0])
		}
		for _, t := range pickTargets(foes, rank, c.f.rng) {
			c.give(t, r.Buffs[1])
		}
	}
}

func (c *supportCast) guard(r skillRule, friends []*fightUnit) {
	grade := c.sid % 10
	count := 1
	share, resist, resistID := int64(50), int64(15), int64(10902)
	if c.sid/10 == 24810 {
		count = 2
		share = []int64{40, 40, 50, 50}[grade-1]
		resist = []int64{5, 10, 15, 15}[grade-1]
		resistID = []int64{10905, 10901, 10902, 10902}[grade-1]
	} else if grade == 3 {
		resist, resistID = 20, 10903
	}
	others := slices.DeleteFunc(slices.Clone(friends), func(t *fightUnit) bool { return t == c.u })
	guarded := pickTargets(others, skillRule{How: "max_atk", N: count}, c.f.rng)
	for _, t := range guarded {
		if c.sid/10 == 50930 {
			if es := c.f.purge(t, 99); len(es) > 0 {
				c.emit(t, 0, es)
			}
		}
		id := int64(12801)
		if share == 40 {
			id = 12802
		}
		c.give(t, supportStatus(id, "guard", share, 2))
	}
	if c.sid/10 == 24810 || grade >= 2 {
		guarded = append(guarded, c.u)
	}
	for _, t := range guarded {
		c.give(t, r.Buffs[0])
		c.give(t, supportStatus(resistID, "control_resist", resist, 2))
	}
}

func (f *fightSim) castNativeSupport(u *fightUnit, sid int64, r skillRule, order int, foes, friends []*fightUnit) proto.Message {
	c := supportCast{f: f, u: u, sid: sid}
	grade := int(sid % 10)
	if h, ok := supportHeals[sid]; ok {
		c.healAllies(h, r, friends, foes)
	} else {
		switch sid / 10 {
		case 24810, 50930:
			c.guard(r, friends)
		case 51430:
			for _, t := range friends {
				br := r.Buffs[0]
				br.Kind = "soul_barrier"
				br.Pct = []int64{10, 10, 15, 15}[grade-1]
				c.give(t, br)
			}
		case 52210:
			for i, t := range pickTargets(friends, skillRule{How: "max_atk", N: []int{3, 3, 4, 4}[grade-1]}, f.rng) {
				c.give(t, supportStatus(r.Buffs[0].Bid, "def_up", []int64{10, 15, 20, 20}[grade-1], 2))
				if i == 0 {
					c.give(t, r.Buffs[len(r.Buffs)-1])
				}
				if grade > 1 && t.camp == 5 {
					c.give(t, r.Buffs[1])
				}
			}
		case 53510:
			br := r.Buffs[0]
			pct := []int64{6, 9, 12, 12}[grade-1]
			for _, t := range foes {
				stolen := atkOf(t) * pct / 100
				c.give(t, supportStatus(br.Bid+1, "atk_down", pct, 4))
				c.give(u, supportStatus(br.Bid, "atk_flat", stolen, 4))
			}
		case 53830:
			for _, t := range friends {
				for _, br := range []buffRule{supportStatus(538410+int64(min(grade, 3)), "dmg_up", int64(min(grade, 3)*10), min(grade+1, 4)), supportStatus(538421, "crit_up", 30, min(grade+1, 4))} {
					br.Chance = 50
					c.give(t, br)
				}
			}
			for _, t := range foes {
				for _, id := range []int64{538431, 538441} {
					br := supportStatus(id, "other", 0, 2)
					br.Chance = 50
					br.Negative = true
					c.give(t, br)
				}
			}
		case 54930:
			for _, t := range pickTargets(friends, skillRule{How: "random", N: []int{3, 4, 99, 99}[grade-1]}, f.rng) {
				cost := min(t.hp, t.maxHP*[]int64{20, 16, 10, 10}[grade-1]/100)
				t.hp -= cost
				c.emit(t, -cost, f.purge(t, []int{2, 3, 99, 99}[grade-1]))
				b := supportStatus(54931, "regen", 7, 4)
				b.Base = "target_maxhp"
				c.give(t, b)
			}
		}
	}
	c.effects = f.wornCleanse(u, sid, c.effects)
	u.lastCast[sid] = f.round
	if len(c.effects) == 0 {
		c.emit(u, 0, nil)
	}
	return proto.Message{"order": order, "actor": u.pos, "target": c.effects[0].Int("target"), "skill_bid": sid, "talk_pos": 0, "talk_content": "", "effect_play": c.effects}
}
