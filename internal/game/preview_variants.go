package game

import (
	"2droundserver/internal/proto"
	_ "embed"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

//go:embed data/preview_variants.json
var previewVariantJSON []byte
var trainingVariants = func() map[int64]skillRule {
	var v struct{ Skills map[int64]skillRule }
	if err := json.Unmarshal(previewVariantJSON, &v); err != nil {
		panic(err)
	}
	return v.Skills
}()

// Some final transformation grades have no matching partner-star slot. Use the
// closest available base animation for the preview, keeping the chosen grade's rule.
func variantAnchor(id int64) (GameSkillSlot, bool) {
	if _, ok := trainingVariants[id]; !ok {
		return GameSkillSlot{}, false
	}
	family := map[int64]int64{52050: 52010, 52150: 52110, 54131: 54130, 54650: 54610, 55350: 55310, 76431: 76410, 77311: 77310}[id/10]
	for grade := id % 10; grade > 0; grade-- {
		if slot, err := FindGameSkill(10*family + grade); err == nil {
			return slot, true
		}
	}
	return GameSkillSlot{}, false
}

func (b *trainingBattle) attackRule(id int64, r skillRule, take int) (int64, skillRule) {
	u := b.owner()
	base := id
	for _, passive := range b.ids {
		if u.boundSkill(passive) != nil {
			continue
		}
		c := passiveCast{trainingBattle: b, id: passive, row: skillTable[passive], u: u, passiveEvent: passiveEvent{kind: "beforeAct"}}
		var family int64
		switch passive / 10 {
		case 24840:
			if r.Normal == 1 {
				r.Dmg = c.num(`转化为(\d+)%`, r.Dmg)
				c.log(passive, "beforeAct", u, "三连击 · 总倍率 %d%%", r.Dmg)
			}
		case 52030:
			if id/10 == 52010 && b.countMark(u, c.row.Name) > 0 {
				family = 52050
			}
		case 52130:
			if id/10 == 52110 && b.countMark(u, c.row.Name) > 0 {
				family = 52150
			}
		case 54140:
			if id/10 == 54130 && b.countMark(u, "阿修罗") > 0 {
				family = 54131
			}
		case 54640:
			if id/10 == 54610 && b.countMark(u, "最终姿态") > 0 {
				family = 54650
			}
		case 54940:
			if r.Normal == 1 {
				r.Dmg = c.num(`造成(\d+)%法术伤害`, 100)
				r.Description = "法术伤害"
				r.N = 1
			}
		case 55340:
			if id/10 == 55310 && b.countMark(u, c.row.Name) > 0 {
				family = 55350
			}
		case 73220:
			if r.Normal == 1 {
				r.Dmg = c.num(`造成(\d+)%法术伤害`, 80)
				r.How = "rear_low"
				r.N = 3
			}
		case 75430:
			if r.Normal == 1 {
				r.How = "front"
				r.N = 3
			}
		case 76440:
			if id/10 == 76410 && b.countMark(u, "炎帝") > 0 {
				family = 76431
			}
		case 77340:
			if id/10 == 77310 && b.countMark(u, "阿修罗拔剑·亡者戏") > 0 {
				family = 77311
			}
		case 77520:
			if r.Normal == 1 {
				r.Dmg = c.num(`攻击造成(\d+)%`, 100)
				r.Description = "真实伤害"
			}
		}
		if family != 0 {
			if v, ok := trainingVariants[family*10+id%10]; ok {
				id = family*10 + id%10
				r = v
				c.log(passive, "beforeAct", u, "「%s」变为「%s」", skillTable[base].Name, v.Name)
			}
		}
	}
	if u.hasNativeTuning(id) {
		r = applyNative(r, publishedTuning(id, u.publication.Native[id]))
	} else if take > 0 && r.Side == 1 && !purgatorySlash(id) {
		r.N = take
		if r.How == "all" || r.How == "front_middle" {
			r.How = "front"
		}
	}
	return id, r
}
func (b *trainingBattle) nativeBaseBonus(t *fightUnit, r skillRule, raw int64) int64 {
	u := b.owner()
	for _, id := range b.ids {
		if u.boundSkill(id) != nil {
			continue
		}
		c := passiveCast{trainingBattle: b, id: id, row: skillTable[id], u: u}
		if id/10 == 77520 && r.Normal == 1 {
			extra := min(5*atkOf(u), u.maxHP*c.num(`自身生命值(\d+)%`, 5)/100)
			raw += extra
			b.log(id, "before", t, "普通攻击附加真实伤害 %d", extra)
		}
	}
	if b.current/10 == 54430 {
		if foes := b.f.alive(!u.ours); len(foes) > 0 {
			raw = min(atkOf(u)*8, raw+b.shifted("伤害", false)/int64(len(foes)))
		}
	}
	key := "pAtk"
	if strings.Contains(r.Description, "法术") || strings.Contains(r.Description, "魔法") {
		key = "mAtk"
	}
	return raw * (1000 + u.previewMods[key]*10 + u.previewMods["~"+key]) / 1000
}

// Piercing Wille's four grades specify defense penetration and damage per
// active harmful effect. A stacked status is still one effect on its target.
func (b *trainingBattle) piercingWille(caster, target *fightUnit, sid int64) (ignoreDefense, extraDamage int64) {
	grade := sid - 545301
	if grade < 0 || grade > 3 {
		return 0, 0
	}
	debuffs := 0
	for _, active := range target.buffs {
		if active.negative && active.remain > 0 {
			debuffs++
		}
	}
	for _, mark := range b.state.Marks {
		if mark.Pos == target.pos && mark.Polarity == "negative" && mark.Stacks > 0 {
			debuffs++
		}
	}
	if target.book != nil {
		debuffs += target.book.runtime.DebuffCount(target.bookIndex)
	}
	penetration := [...]int64{20, 35, 50, 60}
	perThousandHP := [...]int64{10, 15, 20, 20}
	return penetration[grade], min(5*atkOf(caster), target.maxHP*perThousandHP[grade]*int64(debuffs)/1000)
}
func previewRank(pos int64) int64 { return (pos - 1) % 9 / 3 }

func (b *trainingBattle) attackCandidates(foes []*fightUnit, r skillRule) []*fightUnit {
	if r.How == "rear_low" {
		sorted := slices.Clone(foes)
		slices.SortStableFunc(sorted, func(a, c *fightUnit) int {
			row := previewRank(c.pos) - previewRank(a.pos)
			if row != 0 {
				return int(row)
			}
			if a.hp*c.maxHP < c.hp*a.maxHP {
				return -1
			}
			if a.hp*c.maxHP > c.hp*a.maxHP {
				return 1
			}
			return 0
		})
		return sorted[:min(r.N, len(sorted))]
	}
	if r.Normal != 1 {
		return nil
	}
	for _, id := range b.ids {
		if b.owner().boundSkill(id) != nil || !strings.Contains(skillTable[id].Description, "优先攻击处于") {
			continue
		}
		preferred := slices.Clone(foes)
		slices.SortStableFunc(preferred, func(a, c *fightUnit) int {
			if b.bleeding(a) == b.bleeding(c) {
				return 0
			}
			if b.bleeding(a) {
				return -1
			}
			return 1
		})
		return preferred[:min(r.N, len(preferred))]
	}
	return nil
}

var odenScale = regexp.MustCompile(`消耗生命值\*([0-9.]+)`)

func (b *trainingBattle) odenAttack(sid int64, r skillRule) proto.Message {
	u := b.owner()
	c := passiveCast{trainingBattle: b, id: sid, row: r, u: u, passiveEvent: passiveEvent{kind: "hit"}}
	foes := c.targets(false, "high", 1, nil)
	if len(foes) == 0 {
		return nil
	}
	t := foes[0]
	cost := min(u.hp, u.maxHP*numberIn(r.Description, `消耗自身(\d+)%`, 15)/100)
	damage := cost * 15 / 10
	ignore := int64(0)
	for _, id := range b.ids {
		if id/10 != 53940 || u.boundSkill(id) != nil {
			continue
		}
		n := int64(c.countMark(u, "阎魔"))
		p := skillTable[id].Description
		if m := odenScale.FindStringSubmatch(p); m != nil && n > 0 {
			mult, _ := strconv.ParseFloat(m[1], 64)
			extra := int64(float64(cost*n) * mult)
			damage += extra
			ignore = min(100, n*numberIn(p, `无视(\d+)%的防御`, 0))
			b.log(id, "before", t, "阎魔 %d 层 · 追加 %d · 忽略 %d%% 防御", n, extra, ignore)
		}
	}
	if b.targetArmor && b.defenseK > 0 {
		damage = damage * b.defenseK / (b.defenseK + defenseOf(t)*(100-ignore)/100)
	}
	damage = damage * dealtPct(u) / 100 * (100 + b.f.targetBonus(t, t.hp, t.maxHP, false)) / 100
	d := min(t.hp, damage)
	t.loseHP(u, d)
	e := roundStatusEffect(t, 1, -d, nil)
	e["actor"], e["skill_bid_of_effect"], e["effect_bid"], e["overkill"] = u.pos, sid, skillEffect(sid), damage-d
	for _, buff := range r.Buffs {
		if buff.Negative && t.hp > 0 {
			if add := b.f.addBuff(u, t, buff); add != nil {
				e["buff_list"] = append(e.Arr("buff_list"), add)
			}
		}
	}
	u.loseHP(nil, cost)
	self := roundStatusEffect(u, 2, -cost, nil)
	self["actor"], self["hp_cost"], self["skill_bid_of_effect"] = u.pos, 1, sid
	return proto.Message{"order": 1, "actor": u.pos, "target": t.pos, "skill_bid": sid, "effect_play": []proto.Message{e, self}}
}
