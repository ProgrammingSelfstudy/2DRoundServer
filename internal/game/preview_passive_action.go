package game

import (
	"strings"
)

func (c passiveCast) named(name string) bool {
	return strings.EqualFold(skillTable[c.skill].Name, name)
}
func (c passiveCast) onHit() {
	t, u := c.target, c.u
	switch c.id / 10 {
	case 15040:
		if c.amount > 0 && c.preHitHP(t)*100 < t.maxHP*70 && strings.Contains(c.row.Description, "破甲") && c.chance(c.prob()) {
			c.status(t, "破甲", 2)
		}
	case 15240:
		if c.named("旋风战斧") && c.chance(c.prob()) {
			c.status(t, "封印", 0)
		}
	case 24840:
		if c.chance(c.pct(1)) {
			c.mod(t, "def", -c.pct(2), 2, 1)
		}
	case 24940:
		if c.normal && c.chance(c.prob()) {
			c.status(t, "破甲", int(c.num(`持续(\d+)回合`, 2)))
		}
	case 25140:
		if c.normal && c.chance(c.prob()) {
			c.dotMark(t, "缓伤", atkOf(u)*c.pct(-1)/100, 2)
		}
	case 28330:
		if c.chance(c.prob()) {
			c.status(t, "中毒", 2)
		}
	case 50440:
		if c.chance(c.prob()) && t.hp > 0 {
			c.status(t, "影子缠绕", 0)
			c.mod(u, "atk_up", c.num(`提升月光莫利亚(\d+)%`, 0), 0, 10)
		}
	case 51030:
		if c.chance(c.prob()) {
			c.damage(t, atkOf(u)*c.pct(-1)/100)
		}
	case 51240:
		if c.named("恶魔飞踢") && t.career == 5 && c.chance(c.prob()) {
			c.status(t, "沉默", 2)
		}
	case 51640:
		if strings.Contains(c.row.Description, "每次攻击") && c.chance(c.prob()) {
			c.status(t, "空间撕裂", 2)
		}
	case 52140:
		if c.chance(c.prob()) && c.purge(t, false, 1) > 0 {
			c.status(t, "缓伤", 0)
		}
	case 52240:
		if c.normal {
			c.status(t, "甜甜印记", 2)
		}
	case 52530:
		if c.chance(c.prob()) {
			c.status(t, "熔岩刻印", 0)
		}
	case 52740:
		c.damage(t, min(3*atkOf(u), speedOf(u)*50/c.num(`自身等级/(\d+)`, 25)))
	case 53940:
		if c.named("桃源白泷") {
			n := int64(c.countMark(u, "天羽羽斩"))
			c.heal(u, c.amount*n*c.num(`物理伤害和(\d+)%`, 0)/100, false)
		}
	case 54020:
		if c.chance(c.prob()) {
			c.status(u, "白蛇驱", 0)
		}
	case 54140:
		if c.countMark(u, "阿修罗") > 0 && c.chance(c.prob()) {
			c.status(t, "霸王震慑", 2)
		}
	case 54940:
		if c.normal {
			c.status(t, "粉红毒素", 0)
			c.recipients(true, "random", 1, "治疗毒素", 2)
		}
	case 55440:
		if c.chance(c.pct(0)) {
			c.damage(t, atkOf(u)*c.pct(1)/100)
		}
	case 73220:
		if c.normal && c.chance(c.prob()) {
			c.status(t, "黑暗印记", 0)
		}
	case 75440:
		if c.countMark(t, "魅惑") > 0 && c.chance(c.prob()) {
			c.status(t, "俘虏", 0)
		}
	case 75820:
		if c.normal && strings.Contains(c.row.Description, "沉睡") && c.chance(c.prob()) {
			c.status(t, "沉睡", 0)
		}
	case 77440:
		if c.normal {
			c.status(t, "镣铐", 0)
		}
	case 77740:
		c.status(t, "灼烧", 0)
	case 77840:
		if c.normal {
			c.status(t, "感电效果", 0)
		}
	case 78040:
		if c.countMark(u, "果实觉醒") > 0 && c.chance(c.num(`每次攻击时有(\d+)%`, 0)) {
			c.status(t, "震荡", 0)
		}
	}
}
func (c passiveCast) dotMark(t *fightUnit, name string, amount int64, rounds int) {
	if t.hp <= 0 {
		return
	}
	c.put(trainingMark{Source: c.id, Pos: t.pos, Name: name, Cap: 1, End: expires(c.state.Round, rounds), Tick: amount, Polarity: "negative"}, t)
}
func (c passiveCast) preHitHP(t *fightUnit) int64 { return min(t.maxHP, t.hp+c.amount) }
func (c passiveCast) afterAction() {
	u := c.u
	switch c.id / 10 {
	case 22040:
		c.mod(u, "atk_up", c.pct(0), 0, int(c.num(`叠加(\d+)层`, 20)))
	case 25640, 28030:
		if !c.named("八尺琼勾玉") && !c.named("天绳地网") {
			return
		}
		n := int(c.num(`(?:随机|外的)(\d+)个`, 1))
		for _, t := range c.targets(false, "random", 9, nil) {
			if n == 0 {
				break
			}
			if c.castTargets[t.pos] {
				continue
			}
			n--
			c.damage(t, atkOf(u)*c.pct(0)/100)
			if c.id/10 == 28030 && c.chance(c.prob()) {
				c.status(t, "迟缓", 1)
			}
		}
	case 50340:
		if !c.firstAlly() && c.chance(c.prob()) {
			for _, t := range c.targets(false, "random", 9, nil) {
				if !c.castTargets[t.pos] {
					c.damage(t, c.amount*c.pct(-1)/100)
					break
				}
			}
		}
	case 50840, 76120, 76140:
		if c.normal {
			for _, t := range c.targets(true, "low", 1, nil) {
				p := c.num(`自身攻击力?(\d+)%的生命`, 30)
				c.heal(t, atkOf(u)*p/100, false)
				if strings.Contains(c.row.Description, "驱散") {
					c.purge(t, true, 99)
				}
			}
		}
	case 52440:
		for _, t := range c.targets(true, "random", int(c.num(`随机(\d+)个`, 3)), nil) {
			c.purgeNonControl(t, 1)
		}
	case 52640:
		if c.chance(c.prob()) {
			c.purgeNonControl(u, 99)
		}
	case 53620:
		if c.normal {
			for _, b := range c.row.Buffs {
				if strings.Contains(b.Name, "霍米兹") {
					c.status(u, b.Name, 0)
					break
				}
			}
			c.homie()
		}
	case 54420:
		if c.skill/10 == 54430 {
			c.shifted("伤害", true)
		}
	case 53940:
		if c.named("桃源十拳") {
			n := c.remove(u, "天羽羽斩")
			c.remove(u, "阎魔")
			if n > 0 {
				c.heal(u, int64(n)*u.maxHP*c.pct(-1)/100, false)
			}
		}
	case 77040:
		c.status(u, "露娜利亚族", 0)
		if c.countMark(u, "露娜利亚族") >= 5 {
			c.subcast("御守·火龙皇")
			c.purge(u, false, 99)
			c.remove(u, "露娜利亚族")
			c.status(u, "最终形态", 4)
		}
	case 77820:
		if !c.normal {
			c.status(u, "隐身", 0)
		}
	case 77920:
		if !c.normal {
			c.subcast("普通攻击")
		}
	case 77940:
		if !c.normal {
			c.allStatus(true, "掌控全局Ⅰ")
			p := c.num(`永久提升自身(\d+)%`, 5)
			c.mod(u, "atk_up", p, 0, 10)
			c.mod(u, "def", p, 0, 10)
		}
	}
	if p := u.previewMods["leech"]; p > 0 && c.amount > 0 {
		for _, m := range c.state.Marks {
			if m.Source == c.id && m.Pos == u.pos && m.Mods["leech"] > 0 {
				c.heal(u, c.amount*m.Mods["leech"]*int64(m.Stacks)/100, false)
			}
		}
	}
}
func (c passiveCast) homie() {
	targets := c.targets(false, "random", 1, nil)
	if len(targets) == 0 {
		return
	}
	t := targets[0]
	name := []string{"普罗米修斯", "宙斯", "拿破仑"}[c.random(c.id).Intn(3)]
	for _, v := range c.row.Buffs {
		if v.Name != name {
			continue
		}
		d := trainingStatuses[v.Bid].Text
		p := numberIn(d, `造成(\d+)%`, 100)
		if name == "宙斯" {
			high := numberIn(d, `%-(\d+)%`, 200)
			p += c.random(c.id).Int63n(max(1, high-p+1))
		}
		c.damage(t, atkOf(c.u)*p/100)
		c.log(c.id, c.kind, t, "%s追击 · %d%%", name, p)
		if c.chance(numberIn(d, `(\d+)%?概率`, 33)) {
			status := map[string]string{"普罗米修斯": "灼烧", "宙斯": "迟缓", "拿破仑": "破甲"}[name]
			c.status(t, status, 2)
		}
		return
	}
}
func (c passiveCast) firstAlly() bool {
	for _, t := range c.side(true) {
		if t != c.u && actsBefore(t, c.u) {
			return false
		}
	}
	return true
}
func (c passiveCast) action() {
	switch c.kind {
	case "allySpeed":
		if c.id/10 == 52720 {
			c.mark(c.u, "黑暗灵能", 0, 5, map[string]int64{"speed_up": c.num(`每层提升自身(\d+)%速度`, 1), "atk_up": c.num(`速度和(\d+)%攻击`, 2)})
		}
	case "beforeAct":
		if c.id/10 == 52640 {
			c.mod(c.u, "crit_up", c.num(`行动时提升自身(\d+)%暴击率`, 0), 1, 1)
		}
	case "hit":
		c.onHit()
	case "after":
		c.afterAction()
	case "crit":
		switch c.id / 10 {
		case 50740, 76720:
			for _, t := range c.side(true) {
				c.heal(t, c.amount*c.num(`伤害量的(\d+)%`, 7)/100, false)
			}
		case 53940:
			if c.chance(c.pct(0)) {
				c.status(c.u, "阎魔", 0)
			}
		case 73220:
			c.recipients(true, "random", int(c.num(`将对(\d+)名`, 1)), "能量倾斜", 0)
		case 77300:
			if c.chance(c.prob()) {
				c.damage(c.target, min(c.target.maxHP*c.pct(1)/100, atkOf(c.u)*12/10))
			}
		case 52530, 52540:
			if n := c.remove(c.target, "熔岩刻印"); n > 0 {
				c.damage(c.target, c.u.maxHP*4*int64(n)/100)
				for _, id := range c.ids {
					if id/10 == 52540 {
						shield := c
						shield.id = id
						shield.row = skillTable[id]
						for _, t := range c.side(true) {
							shield.shield(t, c.u.maxHP*shield.pct(-1)/100, 0, 10)
						}
						break
					}
				}
			}
		}
	case "allyAct":
		switch c.id / 10 {
		case 75430:
			if c.arena != nil && c.amount <= 0 {
				break
			}
			if c.perRound("追击", int(c.num(`最多触发(\d+)次`, 3))) {
				targets := c.targets(false, "front", 3, nil)
				for _, t := range targets {
					v := min(c.pct(1), c.pct(0)/int64(len(targets)))
					c.damage(t, atkOf(c.u)*v/100)
					if c.chance(c.prob()) {
						c.status(t, "魅惑", 0)
					}
				}
			}
		case 77720:
			if c.perRound("追击", int(c.num(`最多追击(\d+)次`, 3))) {
				c.subcast("橡胶·火箭炮")
			}
		}
	case "enemyAct":
		switch c.id / 10 {
		case 52240:
			if speedOf(c.u) > speedOf(c.target) && c.chance(c.prob()) {
				c.subcast("普通攻击")
			}
		case 77840:
			c.status(c.u, "高速移动", 0)
			if c.countMark(c.u, "高速移动") >= 3 && c.once("起电", 1, 0) {
				c.remove(c.u, "高速移动")
				c.subcast("起电针刺")
			}
		}
	case "heal":
		switch c.id / 10 {
		case 53220:
			c.status(c.target, "意识传达", 0)
		case 77400:
			c.shield(c.target, c.amount*c.pct(0)/100, 2, 1)
		}
	case "control":
		switch c.id / 10 {
		case 75830:
			if c.once("最强一击", int(c.num(`冷却(\d+)回合`, 4)), 0) {
				for _, t := range c.side(false) {
					c.damage(t, c.u.maxHP*c.pct(0)/100+atkOf(c.u)*c.pct(1)/100)
					c.status(t, "重伤", 0)
				}
			}
		case 77500:
			if c.target == c.u && c.once("玄护", 1, 0) {
				c.heal(c.u, c.u.maxHP*c.pct(0)/100, false)
			}
		}
	case "dot":
		if c.id/10 == 52840 {
			team := c.side(true)
			for _, t := range team {
				c.heal(t, min(2*atkOf(c.u), c.amount*c.pct(0)/100/int64(len(team))), false)
			}
		}
	}
}
func (c passiveCast) purgeNonControl(t *fightUnit, n int) {
	// Control statuses are ineligible for these cleanses.
	var keep []trainingMark
	for i := range c.state.Marks {
		m := &c.state.Marks[i]
		if m.Pos == t.pos && m.Mods["held"] > 0 && !m.Keep {
			keep = append(keep, *m)
			m.Keep = true
		}
	}
	for _, b := range t.buffs {
		if b.kind == "stun" && !b.keep {
			b.keep = true
			defer func(b *activeBuff) { b.keep = false }(b)
		}
	}
	c.purge(t, true, n)
	for i := range c.state.Marks {
		m := &c.state.Marks[i]
		for _, k := range keep {
			if m.Pos == k.Pos && m.Name == k.Name && m.Source == k.Source {
				m.Keep = false
			}
		}
	}
}
