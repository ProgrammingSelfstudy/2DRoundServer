package game

import (
	"cmp"
	"slices"

	"2droundserver/internal/proto"
)

// The tree is a support actor. It never occupies a hero slot or keeps a defeated side alive.
type campaignSprite struct {
	actor fightUnit
	slots []elfinSlot
}

func newCampaignSprite(state *elfinState, slots []elfinSlot, bag map[int64]int64) *campaignSprite {
	step, _ := elfinCfg.step(state.Break)
	ordered := slices.Clone(slots)
	slices.SortStableFunc(ordered, func(a, b elfinSlot) int { return cmp.Compare(a.Pos, b.Pos) })
	seenType := map[int64]bool{}
	var active []elfinSlot
	for _, slot := range ordered {
		info, ok := elfinCfg.sprite[slot.Bid]
		if !ok || slot.Pos < 1 || slot.Pos > step.SkillNum || bag[slot.Bid] == 0 || seenType[info.Type] || len(active) > 0 && active[len(active)-1].Pos == slot.Pos {
			continue
		}
		seenType[info.Type] = true
		active = append(active, slot)
	}
	if len(active) == 0 {
		return nil
	}
	attr := (&elfinSvc{}).treeAttrs(state)
	a := fightUnit{ours: true, pos: spiritPos, atk: attr["atk"], hp: attr["hp_max"], maxHP: attr["hp_max"], speed: attr["speed"], def: attr["def"], crit: attr["crit_rate"], critRatio: attr["crit_ratio"]}
	for _, sl := range active {
		a.skills = append(a.skills, elfinCfg.sprite[sl.Bid].Skill)
	}
	return &campaignSprite{actor: a, slots: active}
}

func (s *campaignSprite) opening(o proto.Message) {
	o["hp"], o["hp_max"] = s.actor.hp, s.actor.maxHP
	o["sprites"] = slotMessages(s.slots)
	var skills []proto.Message
	for _, id := range s.actor.skills {
		skills = append(skills, proto.Message{"skill_bid": id, "end_round": 0})
	}
	o["skills"] = skills
}

func (s *campaignSprite) cooldowns() []proto.Message {
	var cd []proto.Message
	for _, id := range s.actor.skills {
		end := 0
		if last, used := s.actor.lastCast[id]; used {
			end = last + skillTable[id].CD - 1
		}
		cd = append(cd, proto.Message{"skill_bid": id, "end_round": end})
	}
	return []proto.Message{{"pos": spiritPos, "cd_info": nonNil(cd)}}
}

func (s *campaignSprite) cast(f *fightSim, order int) proto.Message {
	a := &s.actor
	if a.lastCast == nil {
		a.lastCast = map[int64]int{}
	}
	for _, id := range a.skills {
		r, ok := skillTable[id]
		if !ok || f.round < max(1, r.FireCD) {
			continue
		}
		if last, used := a.lastCast[id]; used && f.round-last < r.CD {
			continue
		}
		if r.Sprite != nil {
			return s.castAdvanced(f, id, r, order)
		}
		if id/10 == 2104 { // Nurture is based on both fighters' maximum HP.
			targets := pickTargets(f.alive(true), skillRule{How: "min_hp", N: 1}, f.rng)
			if len(targets) == 0 {
				return nil
			}
			t := targets[0]
			grade := id%10 - 1
			value := a.maxHP*[5]int64{48, 58, 69, 83, 100}[grade]/100 + t.maxHP*[5]int64{6, 7, 8, 9, 10}[grade]/100
			if t.hp*100 < t.maxHP*30 {
				value = value * 12 / 10
			}
			delta := t.gainHP(a, value)
			e := roundStatusEffect(t, 1, delta, nil)
			e["actor"], e["effect_bid"], e["skill_bid_of_effect"] = a.pos, r.Effects[0], id
			a.lastCast[id] = f.round
			return proto.Message{"order": order, "actor": a.pos, "target": t.pos, "skill_bid": id, "effect_play": []proto.Message{e}}
		}
		if id/10 == 2103 {
			r.How = "max_atk"
		}
		return f.castNativeSkill(a, id, r, order, f.alive(false), f.alive(true), false)
	}
	return nil
}
