package game

import (
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

type guildDuelTraining struct {
	pending          store.GuildDuelLevel
	skill, heal      int64
	offense, defense [6]int64
	lastProc         int
}

func guildDuelTrainingOf(p store.Partner) guildDuelTraining {
	career := partnerTable[p.BID].Type
	return guildDuelTraining{pending: p.GuildDuelLevels[career]}
}

// All 656 client PvP attribute rows grow linearly, by 5 per mille per
// level except the critical chance and critical resistance nodes (3).
func (u *fightUnit) enableGuildDuel() {
	d := &u.duelTraining
	career := int(u.career)
	d.skill = gskillCfg.pvp[[2]int{career, d.pending.Skill}].SkillID
	for _, id := range gskillAttrIDs(career) {
		lev := d.pending.Attrs[id]
		if _, ok := gskillCfg.attr[[2]int{id, lev}]; !ok || lev == 0 {
			continue
		}
		rate := int64(lev) * 5
		switch id {
		case 10001, 20001:
			d.offense[4] = rate
		case 10002, 20002:
			d.offense[5] = rate
		case 30001, 40001:
			d.defense[3] = rate
		case 30002, 40002:
			d.defense[2] = rate
		case 10003, 20003:
			u.atk += u.atk * rate / 1000
		case 10004:
			u.critRatio += rate
		case 20004:
			u.crit += int64(lev) * 3
		case 30004:
			u.guild.tenacity += int64(lev) * 3
		case 40004:
			d.heal = rate
		case 30003, 40003:
			u.hp += u.hp * rate / 1000
			u.maxHP += u.maxHP * rate / 1000
			if u.openingObject != nil {
				u.openingObject["hp"], u.openingObject["hp_max"] = u.hp, u.maxHP
			}
		}
	}
}

func (d guildDuelTraining) damageTo(career int64) int64 {
	if career < 0 || career >= int64(len(d.offense)) {
		return 0
	}
	return d.offense[career]
}
func (d guildDuelTraining) resistFrom(career int64) int64 {
	if career < 0 || career >= int64(len(d.defense)) {
		return 0
	}
	return d.defense[career]
}

func (f *fightSim) guildCriticalDamage(u *fightUnit, damage int64) int64 {
	d := &u.duelTraining
	r := wornRules[d.skill]
	if r.Group == 10011 && (d.lastProc == 0 || f.round-d.lastProc >= 4) && f.rng.Int63n(1000) < r.Rates[0] {
		d.lastProc = f.round
		damage = damage * r.Rates[1] / 1000
	}
	return damage
}

// Guild statuses have distinct client buff families: 20301+ backlash,
// 12011+/12051+ protection, and 118301+ damage increase.
func (f *fightSim) guildHit(u, t *fightUnit) proto.Message {
	r := wornRules[u.duelTraining.skill]
	if r.Group != 10012 || t.hp <= 0 {
		return nil
	}
	return f.addBuff(u, t, buffRule{Bid: 20300 + r.Grade, Kind: "guild_backlash", Negative: true, Pct: r.Rates[1] / 10, Chance: r.Rates[0] / 10, Rounds: 2})
}

func (f *fightSim) guildAfterCast(u *fightUnit, rule skillRule, effects []proto.Message) []proto.Message {
	if u.hp <= 0 {
		return effects
	}
	if b := u.has("guild_backlash"); b != nil && rule.Side == 1 && (rule.Normal == 1 || rule.Dmg > 0 || rule.TargetHPPct > 0) {
		loss := min(u.hp, b.casterAtk*b.pct/100)
		u.loseHP(b.caster, loss)
		e := roundStatusEffect(u, len(effects)+1, -loss, nil)
		e["actor"] = b.caster.pos
		effects = append(effects, e)
	}
	d := &u.duelTraining
	r := wornRules[d.skill]
	if u.hp <= 0 || d.lastProc == f.round || (r.Group != 10013 && r.Group != 10014) {
		return effects
	}
	friends := f.alive(u.ours)
	if len(friends) == 0 {
		return effects
	}
	t := friends[0]
	status := buffRule{Keep: true, Chance: 100, Rounds: 1}
	switch r.Group {
	case 10013:
		for _, a := range friends[1:] {
			if a.hp < t.hp {
				t = a
			}
		}
		rate := r.Rates[0]
		baseID := int64(12010)
		if t.hp*1000 < t.maxHP*r.Rates[1] {
			rate = r.Rates[2]
			baseID = 12050
		}
		status.Bid, status.Kind, status.Pct = baseID+r.Grade, "hp_shield", u.maxHP*rate/1000
	case 10014:
		for _, a := range friends[1:] {
			if atkOf(a) > atkOf(t) {
				t = a
			}
		}
		status.Bid, status.Kind, status.Pct = 118300+r.Grade, "dmg_up", r.Rates[0]/10
	}
	if entry := f.addBuff(u, t, status); entry != nil {
		d.lastProc = f.round
		e := roundStatusEffect(t, len(effects)+1, 0, []proto.Message{entry})
		e["actor"], e["effect_bid"], e["skill_bid_of_effect"] = u.pos, r.Effect, d.skill
		effects = append(effects, e)
	}
	return effects
}
