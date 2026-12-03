package game

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"2droundserver/internal/proto"
)

// The extractor retains tenths of one percent for grades with fractional coefficients.
type spriteFormula struct {
	CasterHP     int64 `json:"caster_hp"`
	TargetHP     int64 `json:"target_hp"`
	Cap          int64 `json:"cap"`
	Chance       int64 `json:"chance"`
	IgnoreDef    int64 `json:"def_ignore"`
	BleedBonus   int64 `json:"bleed_bonus"`
	Bleed        int64 `json:"bleed"`
	Slow         int64 `json:"slow"`
	Stun         int64 `json:"stun"`
	Seal         int64 `json:"seal"`
	AntiCrit     int64 `json:"anti_crit"`
	Reduction    int64 `json:"reduction"`
	Speed        int64 `json:"speed"`
	AccuracyDown int64 `json:"accuracy_down"`
	CritDown     int64 `json:"crit_down"`
	CasterAtk    int64 `json:"caster_atk"`
	Magic        int64 `json:"magic"`
	Armor        int64 `json:"armor"`
	Retaliate    int64 `json:"retaliate"`
	BlockTargets int   `json:"block_targets"`
	BlockRounds  int   `json:"block_rounds"`
	Shock        int64 `json:"shock"`
	Guard        int64 `json:"guard"`
	GuardTargets int   `json:"guard_targets"`
}

func spriteMagic(r skillRule) bool {
	return strings.Contains(r.Description, "法术") || strings.Contains(r.Description, "魔法") || strings.Contains(r.Description, "法系")
}

type spriteCast struct {
	supportCast
	r skillRule
}

func (c *spriteCast) choose(team bool, how string, n int) []*fightUnit {
	units := c.f.alive(team)
	switch how {
	case "lowest":
		slices.SortStableFunc(units, func(a, b *fightUnit) int { return cmp.Compare(a.hp, b.hp) })
	case "protected":
		slices.SortStableFunc(units, func(a, b *fightUnit) int {
			if (a.rank() > 0) != (b.rank() > 0) {
				if a.rank() > 0 {
					return -1
				}
				return 1
			}
			return cmp.Compare(atkOf(b), atkOf(a))
		})
	default:
		return pickTargets(units, skillRule{How: how, N: n}, c.f.rng)
	}
	return units[:min(n, len(units))]
}

func (c *spriteCast) status(t *fightUnit, id int64, kind string, rounds int, prob int64, mods map[string]int64) {
	if prob <= 0 {
		return
	}
	br := supportStatus(id, kind, 0, rounds)
	br.Chance = prob / 10
	if e := c.f.addBuff(c.u, t, br); e != nil {
		for _, b := range t.buffs {
			if b.id == e.Int("id") {
				b.spriteMods = mods
				break
			}
		}
		c.emit(t, 0, []proto.Message{e})
	}
}

func (c *spriteCast) strike(t *fightUnit, base, cap int64, eid int64) (int64, bool) {
	r := c.r
	r.Dmg, r.Side, r.N, r.How = 100, 1, 1, "front"
	r.Buffs, r.Heal, r.Purge, r.spriteDamage, r.AttackCap = nil, 0, 0, max(1, base), cap
	p := c.f.castNativeSkill(c.u, c.sid, r, 1, []*fightUnit{t}, nil, false)
	var damage int64
	var hit bool
	for _, e := range p.Arr("effect_play") {
		e["order"] = len(c.effects) + 1
		if e.Int("target") == t.pos && e.Int("actor") == c.u.pos {
			e["effect_bid"] = eid
			damage -= min(0, e.Int("hp_changed"))
			hit = hit || e.Int("is_hit") != 0
		}
		c.effects = append(c.effects, e)
	}
	return damage, hit
}

func (c *spriteCast) attack(group int64) {
	x := c.r.Sprite
	how, n := "all", 99
	switch group {
	case 2201, 2301, 2401:
		how, n = "min_hp", 1
	case 2202, 2203:
		how, n = "random", 3
	}
	for _, t := range c.choose(false, how, n) {
		amount := atkOf(c.u)*c.r.Dmg/100 + t.maxHP*x.TargetHP/1000
		bleeds := 0
		for _, b := range t.buffs {
			if spriteBleed(b) {
				bleeds++
			}
		}
		if group == 2202 && bleeds > 0 {
			amount = amount * 12 / 10
		}
		amount = amount * (1000 + x.BleedBonus*int64(bleeds)) / 1000
		if x.Chance > 0 && c.f.rng.Int63n(1000) >= x.Chance {
			// The source describes a small heal without a coefficient.
			c.emit(t, 0, nil)
			continue
		}
		slowed := t.has("speed_down") != nil
		damage, hit := c.strike(t, amount, x.Cap, c.r.Effects[0])
		if !hit {
			continue
		}
		switch group {
		case 2201:
			if allies := c.choose(true, "lowest", 1); len(allies) > 0 {
				c.emit(allies[0], allies[0].gainHP(c.u, damage), nil)
			}
		case 2202:
			br := supportStatus(21008, "dot", 15, 2)
			br.Base, br.Chance = "caster_maxhp", x.Bleed/10
			c.give(t, br)
		case 2203:
			br := supportStatus(23011, "speed_down", 10, 2)
			br.Chance = x.Slow / 10
			c.give(t, br)
			if slowed {
				c.status(t, 28011, "stun", 1, 250, nil)
			}
		case 2303, 2403:
			if bleeds > 3 {
				c.status(t, 28210, "stun", 1, 1000, nil)
			}
		case 2305, 2405:
			if x.AccuracyDown > 0 {
				c.status(t, 40601+c.sid%10-1, "sprite", 2, 1000, map[string]int64{"hit_down": x.AccuracyDown / 10})
				c.status(t, 40701+c.sid%10-1, "sprite", 2, 1000, map[string]int64{"tenacity": -x.AccuracyDown / 10})
			}
		case 2309, 2409:
			c.status(t, 20903, "sprite_shock", 2, x.Shock, nil)
			if b := t.has("sprite_shock"); b != nil {
				b.keep = true
				b.pct = 25
			}
		}
	}
	switch group {
	case 2305, 2405:
		for _, t := range c.choose(true, "all", 99) {
			c.status(t, 10741+min(c.sid%10-1, 4), "sprite", 2, 1000, map[string]int64{"sprite_speed": speedOf(c.u) * x.Speed / 1000})
		}
	case 2309, 2409:
		if x.Guard > 0 && c.f.rng.Int63n(1000) < x.Guard {
			for _, t := range c.choose(true, "max_atk", x.GuardTargets) {
				id := int64(17501)
				if x.GuardTargets == 99 {
					id = 17502
				}
				c.status(t, id, "sprite_guard", 2, 1000, map[string]int64{"tenacity": 30, "dmg_reduce": 20})
			}
		}
	}
}

func spriteBleed(b *activeBuff) bool {
	if b.remain <= 0 {
		return false
	}
	switch trainingStatuses[b.bid].Name {
	case "出血", "大出血", "流血", "灼烧", "烈焰灼烧":
		return true
	}
	return false
}

func (c *spriteCast) magicBalls() {
	for i := range 5 {
		how := "random"
		if i == 0 {
			how = "rear"
		}
		targets := c.choose(false, how, 1)
		if len(targets) == 0 {
			break
		}
		t := targets[0]
		_, hit := c.strike(t, atkOf(c.u)*c.r.Dmg/100, 0, c.r.Effects[i])
		if hit {
			c.status(t, 28210, "stun", 1, c.r.Sprite.Stun, nil)
			c.status(t, 22001, "other", 1, c.r.Sprite.Seal, nil)
		}
	}
}

func (c *spriteCast) restoration(group int64) {
	x := c.r.Sprite
	n, how := 3, "lowest"
	switch group {
	case 2302, 2402:
		n, how = 99, "all"
	case 2408:
		n = 4
	}
	for _, t := range c.choose(true, how, n) {
		var removed []proto.Message
		if group == 2308 || group == 2408 {
			if group == 2308 && c.sid%10 <= 2 {
				removed = c.f.purgeNonControl(t)
			} else {
				removed = c.f.purge(t, math.MaxInt)
			}
		}
		amount := c.u.maxHP*x.CasterHP/1000 + t.maxHP*x.TargetHP/1000
		if group == 2204 && t.hp*100 < t.maxHP*30 {
			amount = amount * 15 / 10
		}
		c.emit(t, t.gainHP(c.u, amount), removed)
		if group == 2204 {
			c.status(t, 11701+c.sid%10-1, "sprite", 2, 1000, map[string]int64{"tenacity": x.AntiCrit / 10})
			c.status(t, 10991+c.sid%10-1, "sprite", 2, 1000, map[string]int64{"dmg_reduce": x.Reduction / 10})
		}
	}
	if x.BlockTargets > 0 {
		for _, t := range c.choose(true, "random", x.BlockTargets) {
			id := int64(16801)
			if group == 2408 && c.sid%10 >= 3 {
				id = 16802
			}
			c.status(t, id, "sprite_control_block", x.BlockRounds, 1000, nil)
			if b := t.has("sprite_control_block"); b != nil {
				b.pct = id - 16800
			}
		}
	}
}

func (f *fightSim) purgeNonControl(t *fightUnit) []proto.Message {
	var removed []proto.Message
	for i := len(t.buffs) - 1; i >= 0; i-- {
		b := t.buffs[i]
		if !b.negative || b.keep || spriteControl(b.kind, b.bid) {
			continue
		}
		t.dropBuff(b)
		b.remain = 0
		removed = append(removed, buffEntry(2, b, t.pos, f.round))
	}
	if t.book != nil {
		rt := t.book.runtime
		rt.Sync(t.bookIndex, t.hp, t.book.base(t))
		for _, e := range rt.DispelNonControl(t.bookIndex) {
			removed = append(removed, t.book.buff(f, t, e)...)
		}
		t.hp, t.bookStats = rt.Values(t.bookIndex)
		t.maxHP = t.bookStats["hp"]
	}
	return removed
}
func spriteControl(kind string, bid int64) bool {
	return kind == "stun" || strings.Contains(trainingStatuses[bid].Name, "封印")
}

func (c *spriteCast) protection(group int64) {
	x := c.r.Sprite
	if group == 2307 || group == 2407 {
		for _, t := range c.choose(true, "protected", 3) {
			c.status(t, 16701+c.sid%10-1, "sprite_armor", 2, 1000, map[string]int64{"def_up": x.Armor / 10, "tenacity": x.AntiCrit / 10, "retaliation": x.Retaliate / 10})
		}
		return
	}
	top := c.choose(false, "max_atk", 2)
	for _, t := range top {
		c.status(t, 61441, "sprite", 2, 1000, map[string]int64{"crit_down": x.CritDown / 10})
	}
	if strings.Contains(c.r.Description, "敌方全体施加") {
		top = c.choose(false, "all", 99)
	}
	for _, t := range top {
		c.status(t, 21403, "sprite_delayed", 2, 1000, nil)
	}
	for _, t := range c.choose(true, "max_atk", 2) {
		flat := atkOf(c.u)*x.CasterAtk/1000 + atkOf(t)*5/100
		c.status(t, 10101, "sprite", 2, 1000, map[string]int64{"atk_flat": flat, "magic_up": x.Magic / 10, "dmg_reduce": x.Reduction / 10})
	}
}

func (s *campaignSprite) castAdvanced(f *fightSim, id int64, r skillRule, order int) proto.Message {
	c := spriteCast{supportCast: supportCast{f: f, u: &s.actor, sid: id}, r: r}
	group := id / 10
	switch group {
	case 2204, 2302, 2402, 2308, 2408:
		c.restoration(group)
	case 2304, 2404:
		c.magicBalls()
	case 2306, 2406, 2307, 2407:
		c.protection(group)
	default:
		c.attack(group)
	}
	if len(c.effects) == 0 {
		return nil
	}
	s.actor.lastCast[id] = f.round
	return proto.Message{"order": order, "actor": spiritPos, "target": c.effects[0].Int("target"), "skill_bid": id, "effect_play": c.effects}
}

func (f *fightSim) afterSpriteHit(caster, target *fightUnit, id int64, effects []proto.Message) []proto.Message {
	if len(target.buffs) == 0 || target.hp == 0 {
		return effects
	}
	if shock := target.has("sprite_shock"); shock != nil {
		lost := min(target.hp, shock.casterAtk*shock.pct/100)
		target.loseHP(shock.caster, lost)
		e := roundStatusEffect(target, len(effects)+1, -lost, nil)
		e["actor"], e["skill_bid_of_effect"] = shock.caster.pos, id
		effects = append(effects, e)
	}
	if target.hp > 0 && caster.pos != spiritPos && target.has("sprite_guard") != nil {
		charge := supportStatus(20901, "sprite_shock", 15, 3)
		charge.Chance = 60
		if entry := f.addBuff(target, caster, charge); entry != nil {
			e := speedEffect(target, caster, id, []proto.Message{entry})
			e["order"] = len(effects) + 1
			effects = append(effects, e)
		}
	}
	if target.hp > 0 && !spriteMagic(skillTable[id]) {
		if armor := target.has("sprite_armor"); armor != nil {
			br := supportStatus(28002, "stun", 0, 2)
			br.Chance = armor.spriteMods["retaliation"]
			if entry := f.addBuff(target, caster, br); entry != nil {
				e := speedEffect(target, caster, id, []proto.Message{entry})
				e["order"] = len(effects) + 1
				effects = append(effects, e)
			}
		}
	}
	return effects
}
