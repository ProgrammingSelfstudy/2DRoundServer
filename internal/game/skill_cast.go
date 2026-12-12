package game

import (
	"embed"

	"2droundserver/internal/proto"
	"2droundserver/internal/skill"
)

// all: includes the placeholder so a checkout with no migrated IDs still builds.
//
//go:embed all:data/skill_defs
var skillFiles embed.FS

var embeddedSkills = func() skill.Snapshot {
	defs, err := skill.Load(skillFiles, "data/skill_defs")
	if err != nil {
		panic(err)
	}
	return defs
}()

func (u *fightUnit) castPriority(sid int64) (priority int, ignoreControl bool) {
	if d, ok := u.defs.Lookup(sid); ok {
		return d.Cast().Priority, d.Cast().IgnoreControl
	}
	if ignore, ok := initiative.First[sid]; ok {
		return 1, ignore
	}
	return 0, false
}

func (u *fightUnit) selectionPos() int64 {
	// sideUnits puts right-side heroes one slot past the native grid. Remove
	// this adapter when their wire positions are corrected; monsters are native.
	if !u.ours && !u.nativePos {
		if u.pos < 11 || u.pos > 19 {
			return 0
		}
		return u.pos - 1
	}
	return u.pos
}

func (f *fightSim) skillView(caster *fightUnit) (skill.View, [19]*fightUnit) {
	var positions [19]*fightUnit
	view := skill.View{Caster: caster.selectionPos(), Units: make([]skill.Unit, 0, len(f.units))}
	for i := range f.units {
		u := &f.units[i]
		pos := u.selectionPos()
		if row, _ := skill.Cell(pos); row == 0 || u.hp <= 0 || u.maxHP <= 0 || positions[pos] != nil {
			continue
		}
		positions[pos] = u
		unit := skill.Unit{Pos: pos, HP: u.hp, MaxHP: u.maxHP, Attack: atkOf(u), Speed: speedOf(u), Defense: u.def,
			Career: u.career, Camp: u.camp}
		for _, b := range u.buffs {
			if b.remain > 0 || b.kind == "shield" {
				unit.Buffs = append(unit.Buffs, b.bid)
			}
		}
		view.Units = append(view.Units, unit)
	}
	return view, positions
}

type definedCast struct {
	view  skill.View
	units [19]*fightUnit
}

func configuredBuff(e skill.Effect) buffRule {
	b := e.Buff
	return buffRule{Bid: b.Bid, Kind: b.Kind, Pct: b.Pct, Rounds: b.Rounds, Base: b.Base, Stack: b.Stack,
		Negative: b.Negative, Keep: b.Keep, Chance: e.Chance}
}

func effectUseful(caster, t *fightUnit, e skill.Effect) bool {
	switch e.Kind {
	case skill.Damage:
		return true
	case skill.Heal:
		return t.hp < t.maxHP && scaleAmount(atkOf(caster), e.AtkPct, 100) > 0
	case skill.Purge:
		for _, b := range t.buffs {
			if e.Chance > 0 && b.negative && !b.keep {
				return true
			}
		}
	case skill.AddBuff:
		r := configuredBuff(e)
		chance := e.Chance * 10
		if r.Kind == "stun" {
			chance += caster.guild.control - t.guild.resistControl
		}
		if chance <= 0 || blocksBuff(t, r) {
			return false
		}
		cap := initiative.Buffs[r.Bid].Cap
		return !t.hasBid(r.Bid) || r.Stack && (cap == 0 || t.stackCount(r.Bid) < cap)
	}
	return false
}

// Initiative and slot selection inspect the same board without drawing targets.
func (f *fightSim) planDefined(caster *fightUnit, d skill.SkillDefinition) *definedCast {
	view, units := f.skillView(caster)
	if !d.CanAffect(view, func(e skill.Effect, pos int64) bool { return effectUseful(caster, units[pos], e) }) {
		return nil
	}
	return &definedCast{view, units}
}

func (f *fightSim) selectAction(u *fightUnit) (int64, *definedCast) {
	var plan *definedCast
	sid := u.chooseSkill(f.round, f.injured(u.ours), func(d skill.SkillDefinition) bool {
		if candidate := f.planDefined(u, d); candidate != nil {
			plan = candidate
			return true
		}
		return false
	})
	return sid, plan
}

// Effects execute in declaration order, then group order, then hit order.
// attachTo only changes where the resulting entries are serialized.
func (f *fightSim) castDefined(caster *fightUnit, d skill.SkillDefinition, order int, plan *definedCast) proto.Message {
	if plan == nil {
		plan = f.planDefined(caster, d)
		if plan == nil {
			return nil
		}
	}
	groups := d.Select(plan.view, f.rng)
	sid := d.SkillBid()
	caster.lastCast[sid] = f.round
	var effects, hits []proto.Message
	var anchors map[string]map[int64]proto.Message
	for e := range d.Effects() {
		var last map[int64]proto.Message
		if e.ID != "" && (e.Kind == skill.Damage || e.Kind == skill.Heal) {
			if anchors == nil {
				anchors = make(map[string]map[int64]proto.Message)
			}
			last = make(map[int64]proto.Message)
			anchors[e.ID] = last
		}
		for _, pos := range groups[e.Group] {
			t := plan.units[pos]
			for hit := 0; hit < e.Hits && t.hp > 0; hit++ {
				var delta, crit int64
				var buffs []proto.Message
				switch e.Kind {
				case skill.Damage:
					delta, crit, buffs = f.damageTarget(caster, t, e.AtkPct, skillRule{school: e.School})
				case skill.Heal:
					delta = healTarget(caster, t, e.AtkPct)
				case skill.AddBuff:
					if entry := f.addBuff(caster, t, configuredBuff(e)); entry != nil {
						buffs = append(buffs, entry)
					}
				case skill.Purge:
					if f.rng.Int63n(100) < e.Chance {
						buffs = f.purge(t, e.Count)
					}
				}
				if e.AttachTo != "" {
					if len(buffs) > 0 {
						anchor := anchors[e.AttachTo][pos]
						anchor["buff_list"] = append(anchor.Arr("buff_list"), buffs...)
					}
					continue
				}
				if t.hp <= 0 {
					t.buffs = nil
				}
				effect := castEffect(caster, t, sid, e.EffectBid, len(effects)+1, delta, crit, buffs)
				effects = append(effects, effect)
				if last != nil {
					last[pos] = effect
				}
				if e.Kind == skill.Damage {
					hits = append(hits, effect)
				}
			}
		}
	}
	// Unmigrated passive holders observe the settled hits and attached entries.
	effects = f.afterAction(caster, 0, effects, hits, d.Kind() == "active")
	return proto.Message{"order": order, "actor": caster.pos, "target": effects[0].Int("target"), "skill_bid": sid,
		"talk_pos": 0, "talk_content": "", "effect_play": effects}
}
