package game

import (
	"fmt"
	"slices"
	"strconv"

	"2droundserver/internal/skillbook"
)

type PreviewCaster struct {
	Mitigation int64 `json:"mitigation"`
	Dodge      int64 `json:"dodge"`
	CritDamage int64 `json:"critDamage"`

	HP          int64 `json:"hp"`
	MaxHP       int64 `json:"maxHp"`
	Attack      int64 `json:"attack"`
	Speed       int64 `json:"speed"`
	Defense     int64 `json:"defense"`
	DamageBonus int64 `json:"damageBonus"`
	Crit        int64 `json:"crit"`
}

func casterValues(u *fightUnit) PreviewCaster {
	return PreviewCaster{Mitigation: 100 - takenPct(u), Dodge: u.previewMods["dodge"], CritDamage: critRatioOf(u), HP: u.hp, MaxHP: u.maxHP, Attack: atkOf(u), Speed: speedOf(u), Defense: defenseOf(u), DamageBonus: dealtPct(u) - 100, Crit: critOf(u)}
}

type previewPassive struct {
	passiveResult
	BID         int64  `json:"bid"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Mode        string `json:"mode"`
}

type previewDamageCondition struct {
	Source int64 `json:"-"`
	Above  int64 `json:"above"`
	Below  int64 `json:"below"`
	Career int64 `json:"career"`
	Normal bool  `json:"normal"`
	Pct    int64 `json:"pct"`
}

func (f *fightSim) targetBonus(t *fightUnit, hp, maximum int64, normal bool) int64 {
	var bonus int64
	for _, c := range f.previewBonuses {
		if c.Above > 0 && hp*100 <= c.Above*maximum || c.Below > 0 && hp*100 >= c.Below*maximum || c.Career != 0 && c.Career != t.career || c.Normal && !normal {
			continue
		}
		if c.Source/10 == 51240 && f.preview != nil && skillTable[f.preview.current].Name != "恶魔飞踢" {
			continue
		}
		if f.preview != nil {
			f.preview.log(c.Source, "before", t, "生命 %d/%d · 符合伤害条件 %+d%%", hp, maximum, c.Pct)
		}
		bonus += c.Pct
	}
	if f.preview != nil {
		bonus += f.preview.bonus(t, hp, maximum, normal)
	}
	return bonus
}

func (training PreviewTraining) heroSkills(slot *GameSkillSlot) ([]int64, error) {
	ids := slices.Clone(training.Passives)
	for i, bid := range ids {
		if skillTable[bid].Type != "passive_skill" || slices.Contains(ids[:i], bid) {
			return nil, fmt.Errorf("无效或重复的被动技能 %d", bid)
		}
	}
	if slot.Kind == "passive" && !slices.Contains(ids, slot.BID) {
		ids = append(ids, slot.BID)
	}
	if training.Hero == 0 && len(ids) == 0 {
		return ids, nil
	}
	hero := slot.Hero
	if training.Hero != 0 {
		hero = training.Hero
	}
	p := partnerTable[hero]
	base := slot.BID
	if anchor, ok := variantAnchor(base); ok {
		base = anchor.BID
	}
	for grade, row := range p.Stars {
		if training.Star != 0 && grade != strconv.Itoa(training.Star) {
			continue
		}
		matches := make(map[int64]bool, len(row.Skills))
		for _, sk := range row.Skills {
			matches[sk[1]] = true
		}
		if matches[base] && !slices.ContainsFunc(ids, func(id int64) bool { return !matches[id] }) {
			slot.Hero, slot.HeroName = hero, p.Name
			if training.Star != 0 {
				slot.Star = training.Star
			}
			return ids, nil
		}
	}
	return nil, fmt.Errorf("所选技能和被动须属于该英雄的同一星级")
}

// Prepare the actor once per cast. Each request starts from the same training base,
// so selecting the same passive again or requesting a forecast cannot stack a bonus.
func (f *fightSim) prepareTraining(lib *skillbook.Library, slot GameSkillSlot, active *skillbook.Skill, ids []int64, t PreviewTraining) []previewPassive {
	u := &f.units[0]
	priorHP, priorMax := u.hp, u.maxHP
	if hp, ok := t.Health[u.pos]; ok {
		priorHP = hp
	}
	if t.CasterMaxHP > 0 {
		priorMax = t.CasterMaxHP
	}
	bindings := map[int64]string{}
	if active != nil {
		bindings[slot.BID] = active.ID
	}
	base := map[string]int64{}
	var summaries []previewPassive
	for _, id := range ids {
		r := skillTable[id]
		item := previewPassive{BID: id, Name: r.Name, Description: r.Description, Mode: "trigger"}
		rule := lib.Find(lib.Bindings[id])
		if id == slot.BID {
			rule = active
		}
		if rule != nil {
			bindings[id] = rule.ID
			item.Name, item.Description = rule.Name, lib.Describe(*rule).Text
			item.Mode = "rule"
		} else {
			for k, v := range r.PassiveStats {
				base[k] += v
			}
			for _, v := range r.DamageBonuses {
				v.Source = id
				f.previewBonuses = append(f.previewBonuses, v)
			}
			if len(r.PassiveStats) > 0 {
				item.Mode = "stats"
			} else if len(r.DamageBonuses) > 0 {
				item.Mode = "condition"
			}
		}
		if !slices.Contains(u.skills, id) {
			u.skills = append(u.skills, id)
		}
		summaries = append(summaries, item)
	}
	applyTrainingStats(u, base)
	if t.Interactive {
		for _, sk := range partnerTable[slot.Hero].Stars[strconv.Itoa(slot.Star)].Skills {
			bid := sk[1]
			if bid != slot.BID && skillTable[bid].Type != "passive_skill" && lib.Bindings[bid] != "" {
				bindings[bid] = lib.Bindings[bid]
				if !slices.Contains(u.skills, bid) {
					u.skills = append(u.skills, bid)
				}
			}
		}
	}
	if len(bindings) > 0 {
		temp := *lib
		temp.Bindings = bindings
		f.useSkillBook(&temp)
		if len(f.previewBonuses) > 0 || f.preview != nil {
			f.book.runtime.SetHitBonus(func(actor, target int, skill string, hp, maxHP int64) int64 {
				if actor != 0 {
					return 0
				}
				s := temp.Find(skill)
				return f.targetBonus(&f.units[target], hp, maxHP, s != nil && s.Kind == "normal")
			})
		}
	}
	if f.preview == nil && len(ids) > 0 && slot.Kind != "passive" {
		f.openingPassives()
	}
	u.hp = 0
	if priorHP > 0 {
		// Preserve missing HP across max-HP changes. A living caster stays alive.
		u.hp = min(u.maxHP, max(1, u.maxHP-(priorMax-priorHP)))
	}
	f.syncBook()
	if f.book != nil {
		f.pullBook()
	}
	return summaries
}

func applyTrainingStats(u *fightUnit, base map[string]int64) {
	apply := func(v int64, flat, per string) int64 { return (v + base[flat]) * (1000 + base[per]) / 1000 }
	u.maxHP = apply(u.maxHP, "hp_max", "hp_max_per")
	u.atk = apply(u.atk, "atk", "atk_per")
	u.speed = apply(u.speed, "speed", "speed_per")
	u.def = apply(u.def, "def", "def_per")
	u.previewBase = map[string]int64{"dodge": base["dodge_rate"] / 10, "resist": base["dodge_magic"] / 10, "control": base["hit_magic"] / 10, "cure": base["cure"] / 10, "recv": base["be_cure"] / 10, "dmg_reduce": base["res"] / 10, "magic": base["res_s"] / 10, "antiCrit": base["tenacity"] / 10}
	u.crit += base["crit_rate"]
	u.critRatio = max(1500, u.critRatio) + base["crit_ratio"]
}
