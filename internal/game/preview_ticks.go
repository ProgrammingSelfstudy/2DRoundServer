package game

import (
	"fmt"
	"slices"
	"strings"
)

func (b *trainingBattle) dotAmount(t *fightUnit, name string, d int64) int64 {
	if b.arena == nil {
		return b.ownerDot(t, name, d)
	}
	for _, m := range b.arena.members {
		b.arena.as(m, func() { d = b.ownerDot(t, name, d) })
	}
	return d
}
func (b *trainingBattle) ownerDot(t *fightUnit, name string, d int64) int64 {
	u := b.owner()
	for _, id := range b.ids {
		if u.boundSkill(id) != nil || u.hp <= 0 {
			continue
		}
		c := passiveCast{trainingBattle: b, u: u, id: id, row: skillTable[id]}
		was := d
		switch id / 10 {
		case 52040:
			if t.ours != u.ours && slices.Contains([]string{"出血", "大出血", "灼烧", "烈焰灼烧"}, name) {
				d += atkOf(u) * c.pct(0) / 100
			}
		case 76420:
			if t.ours != u.ours && strings.Contains(name, "灼烧") {
				d = d * (100 + c.num(`伤害提升%?(\d+)`, 10)) / 100
			}
		case 77600:
			if t == u {
				d = d * (100 - c.pct(0)) / 100
			}
		}
		if was != d {
			b.log(id, "tick", t, "%s伤害 %d → %d（%+d）", name, was, d, d-was)
		}
	}
	return d
}
func (b *trainingBattle) tickNative() {
	for i := range b.f.units {
		t := &b.f.units[i]
		if t.hp <= 0 {
			continue
		}
		buffs := slices.Clone(t.buffs)
		for _, v := range buffs {
			if t.hp <= 0 {
				break
			}
			if v.kind != "dot" {
				continue
			}
			c := passiveCast{trainingBattle: b, u: v.caster, passiveEvent: passiveEvent{kind: "tick"}}
			n := v.casterAtk * v.pct / 100
			if v.base == "target_maxhp" {
				n = min(t.maxHP*v.pct/100, 10*v.casterAtk)
			}
			d := b.dotAmount(t, trainingStatuses[v.bid].Name, max(1, n))
			c.damage(t, d)
			if b.arena != nil || !t.ours {
				b.dispatch(passiveEvent{kind: "dot", target: t, amount: d})
			}
		}
		for _, v := range buffs {
			if v.kind == "regen" && t.hp > 0 {
				base := v.casterAtk
				if v.base == "maxhp" {
					base = v.casterMaxHP
				}
				c := passiveCast{trainingBattle: b, u: v.caster, passiveEvent: passiveEvent{kind: "tick"}}
				c.heal(t, base*v.pct/100, false)
			}
			if v.kind != "shield" && (v.firstSpeedRound == 0 || b.state.Round > v.firstSpeedRound) {
				v.remain--
			}
			if t.hp == 0 || v.remain <= 0 {
				t.dropBuff(v)
			}
		}
	}
}
func (b *trainingBattle) shift(t *fightUnit, n int64, heal bool, source int64) int64 {
	if b.arena == nil {
		return b.shiftOwner(t, n, heal, source)
	}
	for _, m := range b.arena.members {
		if m.u.ours != t.ours || m.u.hp <= 0 {
			continue
		}
		was := n
		b.arena.as(m, func() { n = b.shiftOwner(t, n, heal, source) })
		if n != was {
			break
		}
	}
	return n
}
func (b *trainingBattle) shiftOwner(t *fightUnit, n int64, heal bool, source int64) int64 {
	if n <= 0 || heal && source/10 == 54440 || !heal && source/10 == 54430 {
		return n
	}
	for _, id := range b.ids {
		if id/10 != 54420 || b.owner().boundSkill(id) != nil {
			continue
		}
		name, key := "伤害迁跃", "伤害"
		if heal {
			name, key = "治愈迁跃", "治疗"
		}
		if b.countMark(t, name) == 0 {
			return n
		}
		c := passiveCast{trainingBattle: b, id: id, row: skillTable[id], u: b.owner(), passiveEvent: passiveEvent{kind: "before", target: t}}
		for _, ref := range c.row.Buffs {
			if ref.Name != name {
				continue
			}
			txt := trainingStatuses[ref.Bid].Text
			if c.chance(numberIn(txt, `(\d+)%概率`, 0)) {
				stored := n * 3 / 2
				b.state.Uses[fmt.Sprintf("%d/迁跃%s", id, key)] += int(stored)
				b.log(id, "before", t, "%s %d · 储存 %d", name, n, stored)
				if heal {
					return 0
				}
				return 1
			}
			break
		}
	}
	return n
}
func (b *trainingBattle) shifted(key string, consume bool) int64 {
	var n int64
	for _, id := range b.ids {
		if id/10 == 54420 {
			k := fmt.Sprintf("%d/迁跃%s", id, key)
			n += int64(b.state.Uses[k])
			if consume {
				delete(b.state.Uses, k)
			}
		}
	}
	return n
}
