package game

import (
	_ "embed"
	"encoding/json"
	"strings"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

//go:embed data/worn_skills.json
var wornSkillsJSON []byte

type wornRule struct {
	Name, Description    string
	Group, Grade, Effect int64
	Attrs                map[string]int64
	Rates                []int64
}

var wornRules = func() map[int64]wornRule {
	var rows map[int64]wornRule
	if err := json.Unmarshal(wornSkillsJSON, &rows); err != nil {
		panic(err)
	}
	return rows
}()

type wornBattleSkills struct {
	groups map[int64]int64
	attrs  map[string]int64
}

func wornSkillsOf(p store.Partner) (w wornBattleSkills) {
	add := func(id int64) {
		r, ok := wornRules[id]
		if !ok || r.Group < 70000 || w.groups[r.Group] != 0 && wornRules[w.groups[r.Group]].Grade >= r.Grade {
			return
		}
		if w.groups == nil {
			w.groups = make(map[int64]int64)
		}
		w.groups[r.Group] = id
	}
	for _, t := range p.Talents {
		add(t.SkillID)
	}
	for _, a := range p.Artifacts {
		for _, id := range a.Skills {
			add(id)
		}
	}
	if w.groups[70102] != 0 {
		delete(w.groups, 70007)
	}
	for _, id := range w.groups {
		for key, value := range wornRules[id].Attrs {
			if w.attrs == nil {
				w.attrs = make(map[string]int64)
			}
			w.attrs[key] += value
		}
	}
	return
}

func (w wornBattleSkills) rate(group int64, index int) int64 {
	rates := wornRules[w.groups[group]].Rates
	if index >= len(rates) {
		return 0
	}
	return rates[index]
}

func physicalSkill(r skillRule) bool {
	return strings.Contains(r.Description, "物理伤害") || strings.Contains(r.Description, "体术伤害")
}

func magicSkill(r skillRule) bool {
	return strings.Contains(r.Description, "法系伤害") || strings.Contains(r.Description, "魔法伤害") || strings.Contains(r.Description, "法术伤害") || strings.Contains(r.Description, "忍术伤害")
}

func (f *fightSim) trainingDamage(u, t *fightUnit, rule skillRule, damage int64, critical bool) int64 {
	w, other := u.worn, t.worn
	if w.groups == nil && other.groups == nil && !f.duel {
		return damage
	}
	bonus, resist := u.duelTraining.damageTo(t.career)+u.chargeBonus, t.duelTraining.resistFrom(u.career)
	if t.career == 4 || t.career == 5 {
		bonus += w.rate(70031, 1)
	}
	if u.maxHP > 0 {
		bonus += w.rate(70006, 0) * (u.maxHP - u.hp) / u.maxHP
	}
	if t.worn.groups[70024] != 0 || t.worn.groups[70023] != 0 {
		bonus += w.rate(70011, 1)
	}
	if other.groups[70029] != 0 || other.groups[70022] != 0 {
		bonus += w.rate(70018, 0)
	}
	if other.groups[70017] != 0 || other.groups[70007] != 0 {
		bonus += w.rate(70019, 1)
	}
	if other.groups[70043] != 0 {
		bonus += w.rate(70044, 0)
	}
	if w.groups[70000] != 0 || w.groups[70001] != 0 {
		resist += other.rate(70017, 1)
	}
	if w.groups[70005] != 0 || w.groups[75000] != 0 || w.groups[75020] != 0 {
		resist += other.rate(70028, 0)
	}
	if critical {
		resist += other.rate(70025, 1)
	}
	if physicalSkill(rule) {
		bonus += w.attrs["dam_p"]
		resist += other.attrs["res_p"]
		if t.hp*2 >= t.maxHP {
			resist += other.rate(70104, 1)
		}
		if f.round <= 2 {
			bonus += w.rate(70039, 0)
		}
	}
	if magicSkill(rule) {
		bonus += w.attrs["dam_s"]
		resist += other.attrs["res_s"]
		if f.round <= 2 {
			bonus += w.rate(70040, 0)
		}
		if low, high := w.rate(70041, 0), w.rate(70041, 1); low > 0 && high >= low {
			damage = damage * (low + f.rng.Int63n(high-low+1)) / 1000
		}
	}
	damage = damage * max(0, 1000+bonus) / 1000 * max(0, 1000-resist) / 1000
	if threshold := other.rate(70042, 1); threshold > 0 && damage*1000 > t.maxHP*threshold {
		// 神赦 includes its static attack percentage first, then the hit threshold, chance and reduction.
		if f.rng.Int63n(1000) < other.rate(70042, 2) {
			damage -= damage * other.rate(70042, 3) / 1000
		}
	}
	damage += min(t.maxHP*w.rate(70103, 0)/1000, damage*w.rate(70103, 1)/1000)
	return f.guildCriticalDamage(u, damage)
}

func trainingHeal(u, t *fightUnit, amount int64) int64 {
	var out int64
	if u != nil {
		out = u.worn.attrs["cure"] + u.duelTraining.heal + u.hallowCure - 10*sumPct(u, "healing_down")
	}
	in := t.worn.attrs["be_cure"] - 10*sumPct(t, "healing_down")
	if t.hp*2 < t.maxHP {
		in += t.worn.rate(70104, 3)
	}
	return amount * max(0, 1000+out) / 1000 * max(0, 1000+in) / 1000
}

func activeTrainingHeal(u, t *fightUnit, amount int64) int64 {
	var in int64
	if t.maxHP > 0 && t.hp*1000 < t.maxHP*u.worn.rate(70107, 0) {
		in += u.worn.rate(70107, 1) * (t.maxHP - t.hp) / t.maxHP
	}
	return amount * (1000 + in) / 1000
}

// startTrainingRound emits the actual recovery and cleanse at their round boundary even without existing statuses.
func (f *fightSim) startTrainingRound(plays []proto.Message) []proto.Message {
	for i := range f.units {
		u := &f.units[i]
		if u.hp <= 0 {
			continue
		}
		f.advanceAgility(u)
		for _, group := range []int64{70020, 70022} {
			id := u.worn.groups[group]
			if id == 0 {
				continue
			}
			var entries []proto.Message
			var change int64
			if group == 70020 && (len(u.buffs) > 0 || u.book != nil && u.book.runtime.HasDispellable(u.bookIndex, false)) && f.rng.Int63n(1000) < u.worn.rate(group, 0) {
				entries = f.purge(u, 9999)
			}
			if group == 70022 {
				change = u.gainHP(u, u.maxHP*u.worn.rate(group, 0)/1000)
			}
			if len(entries) == 0 && change == 0 {
				continue
			}
			e := roundStatusEffect(u, 1, change, entries)
			e["skill_bid_of_effect"], e["effect_bid"] = id, wornRules[id].Effect
			plays = append(plays, proto.Message{"order": len(plays) + 1, "actor": u.pos, "target": u.pos, "skill_bid": id, "effect_play": []proto.Message{e}})
		}
	}
	return plays
}

func (f *fightSim) lifeSteal(u *fightUnit, rule skillRule, dealt int64) int64 {
	if u.worn.groups[75040] == 0 && u.worn.groups[70045] == 0 {
		return 0
	}
	var rate int64
	if physicalSkill(rule) {
		rate = u.worn.rate(75040, 0)
	}
	if magicSkill(rule) {
		rate = u.worn.rate(70045, 0)
	}
	if rate == 0 || u.hp <= 0 {
		return 0
	}
	value := dealt * rate / 1000
	received := u.effectiveHealing(trainingHeal(u, u, value))
	actual := u.gainHP(u, value)
	if magicSkill(rule) && u.worn.groups[70045] == 700456 && received > actual {
		sh := supportStatus(16301, "hp_shield", min(atkOf(u)*2, received-actual), 2)
		if entry := f.addBuff(u, u, sh); entry != nil {
			e := speedEffect(u, u, 700456, []proto.Message{entry})
			e["effect_bid"] = wornRules[700456].Effect
			u.wornHeals = append(u.wornHeals, e)
		}
	}
	return actual
}
