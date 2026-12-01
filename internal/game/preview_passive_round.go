package game

import (
	"fmt"
	"strings"
)

func (c passiveCast) handle() {
	switch c.kind {
	case "start":
		c.opening()
	case "round":
		c.roundStart()
	case "end":
		c.roundEnd()
	case "beforeAct", "allySpeed", "after", "hit", "crit", "heal", "allyAct", "enemyAct", "control", "dot", "dodge":
		c.action()
	case "attacked", "allyHit", "death", "hp":
		c.reaction()
	}
}
func (c passiveCast) campMods(camp int64, key string, p int64, exceptSelf bool) {
	for _, t := range c.side(true) {
		if (camp == 0 || t.camp == camp) && (!exceptSelf || t != c.u) {
			c.mod(t, key, p, 0, 1)
		}
	}
}
func (c passiveCast) opening() {
	u := c.u
	switch c.id / 10 {
	case 15140:
		for _, t := range c.side(false) {
			c.mark(t, "迟缓", 2, 1, map[string]int64{"speed_up": -8})
		}
	case 20230:
		c.shield(u, u.maxHP*c.pct(0)/100, 2, 1)
	case 22640:
		for _, t := range c.side(false) {
			c.mod(t, "recv", -c.pct(0), int(c.num(`持续(\d+)回合`, 3)), 1)
		}

	case 50540:
		for _, t := range c.side(false) {
			c.mod(t, "atk_up", -c.pct(0), 2, 1)
		}
	case 51940, 55540:
		c.mod(u, "crit_dmg_up", c.num(`暴击伤害提升(\d+)%`, 0), 0, 1)
		c.mod(u, "atk_up", c.num(`攻击(?:力)?(?:提升)?(\d+)%`, 0), 0, 1)
		camp := int64(0)
		if c.id/10 == 51940 {
			camp = 4
		}
		c.campMods(camp, "atk_up", c.pct(-1), true)
	case 53130:
		c.status(u, "替死草人", 0)
		for _, t := range c.targets(true, "random", int(c.num(`自己和(\d+)名`, 0)), u) {
			c.status(t, "替死草人", 0)
		}
	case 53140:
		t := u
		if c.chance(c.pct(0)) {
			v := c.targets(false, "random", 1, nil)
			if len(v) == 0 {
				return
			}
			t = v[0]
		}
		c.damage(t, t.hp)
	case 53320:
		c.campMods(5, "dodge", c.pct(-1), false)
	case 53420:
		c.campMods(5, "def", c.pct(-1), false)
	case 53520:
		c.campMods(4, "atk_up", c.pct(-1), false)
	case 53620:
		c.campMods(5, "magic", c.pct(-1), false)
	case 53720:
		c.status(u, "海王光环", 0)
	case 53820:
		c.allStatus(true, "激励")
	case 54020:
		c.campMods(2, "crit_up", c.num(`草帽团暴击率提高(\d+)%`, 0), true)
	case 54040:
		c.status(u, "镜山", int(c.num(`持续(\d+)回合`, 2)))
	case 54320:
		c.status(u, "痛觉延迟", 0)
	case 54420:
		c.status(u, "时空法阵", 0)
		c.allStatus(true, "治愈迁跃")
		c.allStatus(false, "伤害迁跃")
	case 54620:
		c.campMods(5, "resist", c.pct(-1), false)
	case 54820:
		if strings.Contains(c.row.Description, "五皇团") {
			c.campMods(5, "hp", c.pct(-1), false)
		}

	case 55120:
		c.status(u, "绝缘橡胶", 0)
		n := 2
		if strings.Contains(c.row.Description, "三名") {
			n = 3
		}
		c.recipients(true, "random", n, "控制免疫", 1)
	case 55640:
		c.mod(u, "hp", c.pct(0), 0, 1)
		n := int(c.num(`攻击最高的(\d+)`, 1))
		if strings.Contains(c.row.Description, "全体队友") {
			n = 9
		}
		for _, t := range c.targets(true, "atk", n, u) {
			c.mod(t, "hp", c.pct(1), 0, 1)
			c.status(t, "荆棘护盾", 0)
		}
	case 55740:
		c.state.Uses[fmt.Sprintf("%d/领域", c.id)] = 1
	case 55820:
		c.campMods(0, "atk_up", c.pct(-1), true)
	case 70520:
		c.recipients(false, "low", int(c.num(`最小的(\d+)`, 1)), "土星·压制", 0)
	case 73240:
		for _, t := range c.side(true) {
			c.mod(t, "atk_up", c.pct(1), 2, 2)
		}
	case 75440:
		for _, t := range c.side(true) {
			if t.career == 2 {
				c.mod(t, "mAtk", c.pct(-1), 2, 1)
			}
		}
	case 75740:
		c.status(u, "航海王", 0)
		c.allStatus(true, "航海王庇佑")
	case 75820:
		c.mark(u, "开局免控", int(c.num(`前(\d+)回合`, 2)), 1, map[string]int64{"ward": 1})
	case 75940:
		c.status(u, "大吃一惊", 0)
	case 76240:
		c.mod(u, "def", c.pct(0), 0, 1)
	case 76340:
		c.allStatus(true, "灵魂之王")
	case 76740:
		for _, t := range c.side(true) {
			c.status(t, "糖果人", 2)
			c.mod(t, "atk_up", c.pct(0), 2, 1)
		}
		c.allStatus(false, "禁止复活", "攻击降低")
	case 76940:
		c.allStatus(true, "治疗提升")
		for _, t := range c.side(true) {
			if t.camp == 7 {
				c.status(t, "森森攻击", 0)
				c.status(t, "森森防御", 0)
			}
		}
		c.status(u, "自然之力", 0)
	case 77040:
		c.status(u, "露娜利亚族", 0)
		c.status(u, "负面状态免疫", 1)
	case 77120:
		c.mark(u, c.row.Name, 0, 1, map[string]int64{"debuffWard": 1, "ward": 1})
	case 77520:
		c.status(u, "鬼姬", 0)
	case 77640:
		c.allStatus(true, "四皇庇佑")
		c.status(u, "四皇", 0)
	case 77740:
		c.status(u, "流樱", 0)
	case 77940:
		c.status(u, "香克斯右腕Ⅰ", 0)
	case 78340:
		if c.chance(c.prob()) {
			c.status(u, "黑足", 4)
		}
	case 89140:
		c.allStatus(true, "冻冻果实")
	}
}
func (c passiveCast) roundStart() {
	u := c.u
	switch c.id / 10 {
	case 51340:
		if u.hp*100 >= u.maxHP*c.pct(0) {
			c.mod(u, "crit_up", c.pct(1), 1, 1)
		} else {
			c.mod(u, "atk_up", c.pct(-1), 1, 1)
		}
	case 51740:
		top := c.targets(false, "speed", 1, nil)
		if len(top) == 0 {
			return
		}
		if speedOf(u) > speedOf(top[0]) {
			c.mod(u, "dodge", c.pct(0), 1, 1)
		} else {
			c.mod(u, "speed_up", c.pct(1), 1, 1)
		}
	case 51840:
		for _, t := range c.targets(true, "low", 1, nil) {
			c.heal(t, atkOf(u)*c.pct(0)/100, false)
			if c.chance(c.prob()) {
				c.mod(t, "antiCrit", c.pct(-1), 1, 1)
			}
		}
	case 52340:
		allies := c.targets(true, "low", 9, u)
		for _, t := range allies[:min(len(allies), int(c.num(`最低的(\d+)`, 1)))] {
			if t.hp*100 < t.maxHP*c.pct(0) {
				c.status(t, "绝对援护", 1)
				c.mod(t, "dmg_reduce", c.pct(1), 1, 1)
			}
		}
	case 52940:
		if c.chance(c.pct(0)) {
			c.mod(u, "dmg_up", c.pct(1), 1, 1)
		} else {
			c.mod(u, "dmg_up", -c.pct(3), 1, 1)
		}
	case 53530:
		c.shield(u, atkOf(u)*c.pct(0)/100, 1, 1)
	case 53720:
		for _, b := range c.row.Buffs {
			if strings.Contains(b.Name, "海王光环") {
				p := c.numFrom(b.Bid, `攻击力(\d+)%`, 0)
				for _, t := range c.targets(true, "low", 8, u) {
					c.heal(t, atkOf(u)*p/100, false)
				}
				break
			}
		}
	case 54520:
		if c.chance(c.prob()) {
			c.recipients(false, "random", int(c.num(`敌方(\d+)个`, 1)), "寂静领域", 1)
		}
	case 54720:
		c.recipients(false, "random", int(c.num(`随机(\d+)名`, 1)), "橡胶毒气", 0)
	case 55220:
		c.recipients(false, "random", int(c.num(`随机(\d+)名`, 1)), "眩晕", 1)
	case 55320:
		c.allStatus(true, "正义")
	case 55520:
		if p := c.num(`每回合回复自身(\d+)%`, 0); p > 0 {
			c.heal(u, u.maxHP*p/100, false)
		}
	case 55720:
		c.allStatus(true, "伤害提升")
	case 55840:
		c.recipients(false, "random", int(c.num(`随机(\d+)名`, 1)), "毛皮族注视", 0)
	case 70540:
		c.allStatus(true, "土星·降临")
		n := 1
		if strings.Contains(c.row.Description, "两个") {
			n = 2
		}
		c.recipients(false, "high", n, "土星·标记", 0)
	case 75640:
		if c.once("榨榨", int(c.num(`进入(\d+)回合`, 4)), 0) {
			for _, t := range c.targets(true, "atk", int(c.num(`最高的(\d+)`, 1)), nil) {
				c.mark(t, "榨榨果实", 2, 1, map[string]int64{"ward": 1, "atk_up": c.pct(0), "crit_up": c.pct(1)})
			}
		}
	case 75920:
		for _, t := range c.targets(false, "random", 2, nil) {
			n := atkOf(u) * c.num(`造成(\d+)%`, 0) / 100
			if c.chance(c.num(`有(\d+)%驱散`, 50)) && c.purge(t, false, 1) > 0 {
				n += min(atkOf(u)*4, t.maxHP*c.pct(-1)/100)
			}
			c.damage(t, n)
		}
	case 76120:
		for _, t := range c.targets(false, "random", 1, nil) {
			c.damage(t, atkOf(u))
		}
	case 76520:
		n := int(c.num(`友方(\d+)名`, 1))
		allies := c.chance(c.num(`有(\d+)%给友方`, 80))
		c.recipients(allies, "random", n, "方徨曲谱", 0)
	case 77200:
		c.mod(u, "dmg_up", c.pct(0), 0, 5)
	case 77220:
		c.recipients(false, "random", int(c.num(`随机(\d+)名`, 1)), "灼烧", 0)
	case 77420:
		c.recipients(false, "random", int(c.num(`随机(\d+)名`, 1)), "镣铐", 0)
	case 77440:
		c.status(u, "槛槛果实", 0)
		for _, t := range c.side(false) {
			if speedOf(t) < speedOf(u) {
				c.status(t, "黑戟之印", 0)
			}
		}
	case 78120:
		c.status(u, "和平主义者", 0)
	case 78140:
		c.status(u, "肉球复活", 0)
		if c.chance(c.prob()) {
			c.status(u, "肉球果实", 4)
		}
	case 78240:
		c.status(u, "控制免疫", 1)
		k := []string{"crit_up", "atk_up", "dmg_reduce", "speed_up"}[c.random(c.id).Intn(4)]
		for _, t := range c.side(true) {
			c.mod(t, k, c.pct(0), 1, 1)
		}
	}
}
func (c passiveCast) numFrom(bid int64, rx string, fallback int64) int64 {
	return numberIn(trainingStatuses[bid].Text, rx, fallback)
}
func (c passiveCast) roundEnd() {
	u := c.u
	switch c.id / 10 {
	case 24140:
		for _, t := range c.targets(true, "low", int(c.num(`最低的(\d+)个`, 1)), u) {
			c.shield(t, atkOf(u)*c.pct(0)/100, 2, 1)
		}
	case 53840:
		var dead []*fightUnit
		for i := range c.f.units {
			t := &c.f.units[i]
			if t != u && t.ours == u.ours && t.hp == 0 {
				dead = append(dead, t)
			}
		}
		if len(dead) > 0 {
			t := dead[c.random(c.id).Intn(len(dead))]
			c.heal(t, t.maxHP*c.pct(0)/100, true)
		} else {
			for _, t := range c.targets(true, "random", 1, u) {
				c.mod(t, "dmg_up", c.pct(1), 2, 1)
			}
		}
	case 54240:
		for _, s := range []bool{true, false} {
			idx := 1
			if s {
				idx = 0
			}
			if !c.chance(c.pct(idx)) {
				continue
			}
			for i := range c.state.Marks {
				m := &c.state.Marks[i]
				if (m.Pos <= 9) == (s == u.ours) && (m.Polarity == "negative") != s && m.End > 0 {
					m.End++
					c.log(c.id, c.kind, c.unit(m.Pos), "%s 延长1回合", m.Name)
				}
			}
			for _, t := range c.side(s) {
				for _, b := range t.buffs {
					if b.negative != s {
						b.remain++
						c.log(c.id, c.kind, t, "%s 延长1回合", trainingStatuses[b.bid].Name)
					}
				}
			}
		}
	case 54440:
		team := c.side(true)
		if len(team) == 0 {
			return
		}
		pool := c.shifted("治疗", true)
		for _, t := range team {
			c.heal(t, atkOf(u)*c.pct(0)/100+int64(pool)/int64(len(team)), false)
			if c.chance(c.num(`同时(\d+)%驱散`, 100)) {
				c.purge(t, true, 1)
			}
		}
	case 54540:
		for _, t := range c.targets(true, "low", 1, nil) {
			c.heal(t, t.maxHP*c.pct(0)/100, false)
			c.status(t, "抗菌武装", 2)
		}
	case 76540:
		for _, t := range c.side(true) {
			n := map[int64]string{2: "法术伤害提升", 3: "物理伤害提升", 4: "防御提升", 5: "治疗提升"}[t.career]
			if n != "" {
				c.status(t, n, 0)
			}
		}
	case 77620, 89120:
		c.heal(u, u.maxHP*c.pct(-1)/100, false)
		if c.id/10 == 77620 {
			c.purge(u, true, 99)
		}
	case 78220:
		for i := range c.f.units {
			t := &c.f.units[i]
			if c.countMark(t, "低压") > 0 {
				c.damage(t, t.maxHP*c.num(`扣血(\d+)%`, 3)/100)
			}
			if c.countMark(t, "高压") > 0 {
				c.heal(t, u.maxHP*c.pct(-1)/100, false)
			}
		}
	}
}
