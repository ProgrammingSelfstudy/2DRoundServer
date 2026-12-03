package game

import (
	"2droundserver/internal/proto"
)

type hallowRule struct {
	Name, Description string
	Damage, Bleed     int64
	Targets           int
	Rates, Effects    []int64
}

// Only the selected, owned hallow participates. The non-targetable object has
// its own position and counters, separate from the hero carrying the team state.
type battleHallow struct {
	id, skill, grade, refine int64
	source                   fightUnit
}

func newBattleHallow(h *hwOne) *battleHallow {
	if h == nil || h.ID < 1 || h.ID > int64(len(hallowsCfg.Refine)) {
		return nil
	}
	id := hallowsCfg.SkillUp[hwKey(h.ID, h.SkillLev)].SkillBid
	if _, ok := hallowsCfg.Combat[id]; !ok {
		return nil
	}
	b := &battleHallow{id: h.ID, skill: id, grade: h.SkillLev}
	if h.Refine > 0 && h.Refine <= int64(len(hallowsCfg.Refine[h.ID-1])) {
		b.refine = hallowsCfg.Refine[h.ID-1][h.Refine-1].AddDps
	}
	base := hallowsCfg.Info[hwKey(h.ID, h.Step)].Attr
	b.source = fightUnit{ours: true, pos: 31, hp: 1, maxHP: 1}
	for _, v := range base {
		if v.Key == "hp_max" {
			b.source.hp, b.source.maxHP = v.Val, v.Val
		}
	}
	return b
}

func (b *battleHallow) object(h *hwOne) proto.Message {
	return proto.Message{"camp_type": 0, "career": 0, "extra_data": []proto.Message{{"extra_key": 3, "extra_value": 0}, {"extra_key": 4, "extra_value": h.Seal}, {"extra_key": 9, "extra_value": h.Refine}}, "face_id": 0, "group": 1, "hp": b.source.hp, "hp_max": b.source.maxHP, "lev": h.Step, "object_bid": h.ID, "object_id": h.ID, "object_name": hallowsCfg.Base[h.ID-1].Name, "object_type": 4, "owner_id": 0, "owner_srv_id": "", "pos": b.source.pos, "sex": 0, "skills": []proto.Message{{"end_round": 0, "skill_bid": b.skill}}, "sprites": []proto.Message{}, "star": h.Look}
}

func (c campaignTraining) applyHallow(u *fightUnit) {
	s := c.hallowAttrs
	u.atk += u.atk * s["atk_per"] / 1000
	inc := u.def * s["def_per"] / 1000
	u.def += inc
	u.bonusDefense += inc
	u.hallowHit = s["hit_rate"]
	u.hallowCure = s["cure"]
	u.healReceived += s["be_cure"]
	u.damageResist += s["res"]
	u.guild.tenacity += s["tenacity"]
	u.dodgeRate += s["dodge_rate"]
	u.crit += s["crit_rate"]
	u.critRatio += s["crit_ratio"]
}

func (f *fightSim) hallowPlay(b *battleHallow, order int) proto.Message {
	r := hallowsCfg.Combat[b.skill]
	foes, friends := f.alive(!b.source.ours), f.alive(b.source.ours)
	if len(foes) == 0 || len(friends) == 0 {
		return nil
	}
	targets := pickTargets(foes, skillRule{How: "random", N: r.Targets}, f.rng)
	var effects []proto.Message
	emit := func(t *fightUnit, eid, delta int64, entries []proto.Message) {
		e := roundStatusEffect(t, len(effects)+1, delta, entries)
		e["actor"], e["skill_bid_of_effect"], e["effect_bid"] = b.source.pos, b.skill, eid
		effects = append(effects, e)
	}
	stunned := 0
	for _, t := range targets {
		var entries []proto.Message
		damage := r.Damage + b.refine
		if barrier := t.has("shield"); barrier != nil {
			barrier.remain = 0
			t.dropBuff(barrier)
			entries = append(entries, buffEntry(2, barrier, t.pos, f.round))
			damage = 0
		}
		damage, entries = f.absorbNativeShield(t, damage, entries)
		if t.book != nil {
			damage = t.book.runtime.Absorb(t.bookIndex, damage)
		}
		damage = min(damage, t.hp)
		t.loseHP(&b.source, damage)
		emit(t, r.Effects[0], -damage, entries)
		if t.hp == 0 || b.id == 3 {
			continue
		}
		var br buffRule
		switch b.id {
		case 1:
			br = buffRule{Bid: 21319 + b.grade, Kind: "dot", Base: "flat", Pct: r.Bleed, Stack: true}
		case 2:
			br = buffRule{Bid: 23219 + b.grade, Kind: "atk_down", Pct: r.Rates[1] / 10}
		case 4:
			br = buffRule{Bid: 23501 + b.grade, Kind: "hit_down", Pct: r.Rates[1] / 10}
		case 5:
			if stunned >= 2 {
				continue
			}
			br = buffRule{Bid: 28202, Kind: "stun", IgnoreControlRate: true}
		}
		br.Negative, br.Rounds, br.Chance = true, 2, r.Rates[0]/10
		if e := f.addBuff(&b.source, t, br); e != nil {
			emit(t, r.Effects[1], 0, []proto.Message{e})
			if b.id == 5 {
				stunned++
			}
		}
	}
	var allies []*fightUnit
	if b.id == 3 {
		allies = pickTargets(friends, skillRule{How: "random", N: 2}, f.rng)
		for _, a := range allies {
			emit(a, r.Effects[1], a.gainHP(&b.source, a.maxHP*r.Rates[0]/1000), nil)
		}
	}
	if len(r.Effects) > 2 {
		pool := friends
		if b.id == 4 {
			pool = f.alive(!b.source.ours)
		}
		if allies == nil {
			allies = pickTargets(pool, skillRule{How: "random", N: 2}, f.rng)
		}
		idx := b.grade - 10
		for _, t := range allies {
			br := buffRule{Pct: r.Rates[len(r.Rates)-1] / 10, Rounds: 2, Chance: 100}
			switch b.id {
			case 1:
				br.Bid, br.Kind = 29001+idx, "bleed_bonus"
			case 2:
				br.Bid, br.Kind, br.Pct = 12001+idx, "hp_shield", t.maxHP*br.Pct/100
			case 3:
				br.Bid, br.Kind = 10601+idx, "hallow_def"
			case 4:
				br.Bid, br.Kind, br.Negative = 21201+idx, "vulnerable", true
			case 5:
				br.Bid, br.Kind = []int64{10204, 10200, 10201}[idx], "atk_up"
			}
			if e := f.addBuff(&b.source, t, br); e != nil {
				emit(t, r.Effects[2], 0, []proto.Message{e})
			}
		}
	}
	return proto.Message{"order": order, "actor": b.source.pos, "target": targets[0].pos, "skill_bid": b.skill, "talk_content": "", "talk_pos": 0, "effect_play": effects}
}

func (f *fightSim) hallowDamage(u, t *fightUnit, damage int64) int64 {
	if len(u.buffs) == 0 && len(t.buffs) == 0 {
		return damage
	}
	if pct := sumPct(u, "bleed_bonus"); pct > 0 {
		for _, b := range t.buffs {
			if trainingStatuses[b.bid].Name == "流血" {
				damage += damage * pct / 100
				break
			}
		}
	}
	damage += damage * sumPct(t, "vulnerable") / 100
	if pct := sumPct(t, "hallow_def"); pct > 0 {
		base := t.def + 600
		damage = damage * base / (base + t.def*pct/100)
	}
	return damage
}
