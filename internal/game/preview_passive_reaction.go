package game

import (
	"fmt"
	"strconv"
	"strings"
)

func (c passiveCast) reaction() {
	u, t := c.u, c.target
	switch c.kind {
	case "death":
		c.death()
	case "hp":
		c.healthRule()
	case "allyHit":
		if c.id/10 == 53940 && c.chance(c.pct(1)) {
			c.status(u, "天羽羽斩", 0)
		}
	case "attacked":
		switch c.id / 10 {
		case 21340:
			if c.chance(c.prob()) {
				c.dotMark(t, "大出血", u.maxHP*c.pct(-1)/100, 1)
			}
		case 24840:
			if c.chance(c.num(`有(\d+)%(?:有)?概率以此反击`, 100)) {
				c.damage(t, atkOf(u)*c.pct(3)/100)
			}
		case 50620:
			if strings.Contains(c.row.Description, "出血") && c.chance(c.prob()) {
				c.status(t, "出血", 2)
			}
		case 50940:
			c.mod(u, "speed_up", c.pct(0), 0, 5)
			if c.chance(c.prob()) {
				n := atkOf(u) * c.num(`攻击力(\d+)%的反击`, 100) / 100
				if t.career == 3 && strings.Contains(c.row.Description, "必定暴击") {
					n = n * critRatioOf(u) / 1000
				}
				c.damage(t, n)
			}
		case 51040:
			if c.chance(c.prob()) {
				c.subcast("特大铁球")
			}
		case 51140:
			if c.chance(c.prob()) {
				c.status(t, "缓伤", 0)
			}
		case 51540:
			c.status(u, "怒气", 0)
		case 52540:
			p := c.pct(0)
			if t.career == 5 && strings.Contains(c.row.Description, "辅助") {
				p = c.num(`概率提高为【(\d+)%`, p)
			}
			if c.chance(p) {
				c.status(t, "熔岩刻印", 0)
			}
		case 53240:
			if c.chance(c.prob()) {
				c.subcast("共鸣演说")
			}
		case 53420:
			if c.amount > 0 {
				c.state.Uses[fmt.Sprintf("%d/怒火", c.id)] += int(c.amount)
				c.log(c.id, c.kind, u, "怒火压抑储存伤害 +%d", c.amount)
			}
		case 54340:
			if c.chance(c.prob()) {
				c.status(t, "离间", 2)
				c.allStatus(true, "情绪低落")
			} else {
				c.mod(t, "dmg_up", c.pct(-1), 2, 1)
				c.allStatus(true, "大受鼓舞")
			}
		case 54630:
			if c.chance(c.prob()) {
				c.status(u, "钢铁肌肉", 0)
				if c.countMark(u, "钢铁肌肉") >= int(c.num(`累计获得(\d+)层`, 6)) {
					c.remove(u, "钢铁肌肉")
					c.status(u, "魔鬼形态", 0)
				}
			}
		case 54920:
			if c.chance(c.prob()) {
				c.status(t, "粉红毒素", 0)
			}
		case 55040:
			c.status(u, "见闻色霸气", 0)
		case 55440:
			if c.chance(c.num(`被攻击时(\d+)%`, 100)) {
				c.damage(t, atkOf(u)*c.num(`使用伤害率为(\d+)%`, 100)/100)
			}
			c.heal(u, u.maxHP*c.num(`恢复生命上限(\d+)%`, 0)/100, false)
		case 75530:
			for _, v := range c.targets(false, "low", 1, nil) {
				factor := .1
				if m := numberFactor.FindStringSubmatch(c.row.Description); m != nil {
					factor, _ = strconv.ParseFloat(m[1], 64)
				}
				c.damage(v, atkOf(u)*c.pct(0)/100+int64(float64(defenseOf(u))*factor))
			}
			c.status(u, "饼干护甲", 0)
		case 75620:
			if c.chance(c.num(`受到攻击时，(\d+)%`, 50)) {
				c.status(t, "暴击降低", 0)
			}
		case 75720:
			most := c.biggestRow()
			for _, v := range most {
				c.damage(v, min(5*atkOf(u), atkOf(u)*c.pct(-1)/100/int64(len(most))))
			}
		case 75840:
			if u.hp*100 <= u.maxHP*70 && c.once("强化", 2, 0) {
				c.purge(u, true, 99)
				for _, v := range c.side(true) {
					c.heal(v, atkOf(u), false)
					c.status(v, "强化", 0)
				}
			}
			if strings.Contains(c.row.Description, "≤50%") && u.hp*100 <= u.maxHP*50 && c.once("霸气", 2, 0) {
				for _, v := range c.side(false) {
					c.damage(v, u.maxHP*8/100+atkOf(u)*150/100)
					if strings.Contains(c.row.Description, "震慑") {
						c.status(v, "震慑效果", 0)
					}
				}
				if strings.Contains(c.row.Description, "眩晕") {
					c.recipients(false, "random", 1, "眩晕", 1)
				}
			}
		case 76240:
			if u.previewMods["sealed"] == 0 {
				c.mark(u, "人体肉盾", 0, int(c.num(`叠加(\d+)层`, 10)), map[string]int64{"def": c.pct(1)})
			}
		case 76820:
			c.status(u, "改造人", 0)
		case 76840:
			c.status(u, "血统因子", 0)
			if c.countMark(u, "血统因子") >= 5 {
				c.status(u, "血统因子·觉醒", 0)
			}
		case 77100:
			c.damage(t, u.maxHP*25/1000)
		case 78340:
			c.status(u, "黑足", 4)
		case 78040:
			if c.countMark(u, "果实觉醒") > 0 && c.chance(c.num(`受击时有(\d+)%`, 0)) {
				c.status(t, "震荡", 0)
			}
		}
	}
}
func (c passiveCast) death() {
	u, t := c.u, c.target
	self := t == u
	switch c.id / 10 {
	case 15720:
		if t.ours != u.ours {
			for _, v := range c.targets(false, "front", 1, nil) {
				c.damage(v, atkOf(u)*c.num(`以(\d+)%的攻击力`, 50)/100)
			}
			c.mod(u, "atk_up", c.pct(-1), 0, 99)
		}
	case 21330:
		if self && c.once("复活", 0, 1) {
			c.heal(u, u.maxHP*c.pct(0)/100, true)
			c.mod(u, "dmg_reduce", c.pct(1), 2, 1)
		}
	case 21440:
		if c.perRound(fmt.Sprintf("阵亡-%d", t.pos), 1) {
			c.heal(u, u.maxHP*c.pct(0)/100, false)
			c.mod(u, "dmg_up", c.pct(1), 0, 99)
		}
	case 51440:
		if self && c.once("正义", 0, int(c.num(`最多可触发(\d+)次`, 1))) {
			for _, v := range c.side(true) {
				c.heal(v, atkOf(u)*c.pct(0)/100, false)
			}
		}
	case 51640:
		if t.ours != u.ours && c.rifted {
			for _, v := range c.side(true) {
				c.heal(v, atkOf(u)*c.pct(0)/100, false)
			}
		}
	case 53740:
		if c.chance(c.prob()) {
			c.subcast("古代兵器")
		}
	case 54640:
		if t.ours == u.ours && !self {
			c.status(u, "BULLET", 0)
			if c.countMark(u, "BULLET") >= 4 {
				c.remove(u, "BULLET")
				c.status(u, "最终姿态", 0)
			}
		}
	case 54740:
		if c.once("炸弹", 1, 0) {
			c.recipients(false, "random", int(c.num(`随机(\d+)个`, 1)), "橡胶炸弹", 2)
		}
	case 55140, 70540, 76040, 76140, 77140, 77320, 77540, 77940:
		if !self || !c.once("复活", 0, 1) {
			return
		}
		p := c.pct(0)
		if c.id/10 == 77320 || c.id/10 == 70540 {
			p = c.pct(-1)
		}
		if c.id/10 == 77940 {
			p = 100
		}
		c.heal(u, u.maxHP*p/100, true)
		switch c.id / 10 {
		case 55140:
			c.status(u, "果实觉醒", 0)
			for _, v := range c.targets(true, "random", 2, nil) {
				c.purgeNonControl(v, 99)
			}
		case 70540:
			c.status(u, "土星·暴走", 0)
		case 76040:
			c.status(u, "super", 0)
		case 77140:
			c.status(u, "狼神", 0)
		case 77540:
			c.recipients(false, "random", 1, "冰冻", 1)
		}
	case 55240:
		c.heal(u, u.maxHP*c.pct(0)/100, false)
		c.subcast("雷鸣八卦")
	case 55740:
		if c.state.Uses[fmt.Sprintf("%d/领域", c.id)] > 0 {
			for _, v := range c.targets(true, "random", 3, nil) {
				c.purgeNonControl(v, 1)
			}
			c.recipients(false, "random", 2, "幻觉", 0)
		}
	case 73240:
		if t.ours != u.ours {
			c.opening()
		}
	case 75940:
		if t.ours != u.ours {
			c.status(u, "海上战士", 0)
		}
	case 76020:
		if t.ours != u.ours {
			c.allStatus(true, "火上浇油")
			c.recipients(false, "random", 1, "眩晕", 1)
		}
	case 78140:
		if self && c.countMark(u, "肉球复活") > 0 {
			c.remove(u, "肉球复活")
			for _, v := range c.row.Buffs {
				if v.Name == "肉球复活" {
					c.heal(u, u.maxHP*c.numFrom(v.Bid, `生命上限(\d+)%`, 25)/100, true)
					break
				}
			}
		}
		if t.ours == u.ours && !self {
			c.status(u, "肉球果实", 4)
		}
	}
}
func (c passiveCast) healthRule() {
	u := c.u
	if u.hp == 0 {
		return
	}
	limit := c.num(`(?:低于|以下|降低至|低至|＝＜|达到)(\d+)%`, 0)
	eligible := limit > 0 && u.hp*100 < u.maxHP*limit
	if strings.Contains(c.row.Description, "＝＜") || strings.Contains(c.row.Description, "降低至") || strings.Contains(c.row.Description, "低至") {
		eligible = limit > 0 && u.hp*100 <= u.maxHP*limit
	}
	if !eligible {
		return
	}
	switch c.id / 10 {
	case 25230:
		if c.countMark(u, "残暴") == 0 {
			c.mark(u, "残暴", 2, 1, map[string]int64{"dmg_reduce": c.pct(1), "leech": c.pct(2)})
		}
	case 52030, 52130, 55340:
		if !c.once("变身", 0, 1) {
			return
		}
		c.purge(u, true, 99)
		c.heal(u, u.maxHP*c.num(`回复自身(\d+)%`, 0)/100, false)
		c.mark(u, c.row.Name, 4, 1, map[string]int64{"atk_up": c.num(`提升自身(\d+)%攻击`, 0), "crit_up": c.num(`、(\d+)%暴击率`, 0), "crit_dmg_up": c.num(`、(\d+)%暴击伤害`, 0), "dmg_reduce": c.num(`、(\d+)%免伤`, 0), "magic": c.num(`、(\d+)%魔法免伤`, 0), "ward": 1})
		if c.id/10 != 52030 {
			for _, v := range c.side(true) {
				if c.id/10 == 55340 || v.camp == 5 {
					c.status(v, "伤害提升", 4)
				}
			}
		}
	case 53640:
		if c.once("暴走", 0, 1) {
			for i := range c.f.units {
				v := &c.f.units[i]
				if v != u {
					c.status(v, "恐惧震慑", int(c.num(`持续(\d+)回合`, 1)))
				}
			}
			c.status(u, "暴走", int(c.num(`此后(\d+)个回合`, 3)))
		}
	case 54140:
		if c.once("阿修罗", 4, 0) {
			c.purge(u, true, 99)
			c.heal(u, u.maxHP-u.hp, false)
			c.status(u, "阿修罗", 2)
			c.status(u, "无惧死神", 2)
			c.allStatus(true, "闪避提升")
		}
	case 54840:
		if c.once("猛犸", 0, 1) {
			c.heal(u, u.maxHP*c.pct(-1)/100, false)
			c.purge(u, true, 99)
			c.status(u, "猛犸象形态", 0)
		}
	case 55840:
		if c.once("觉醒", 0, 1) {
			c.status(u, "月之狮子·觉醒", 0)
			c.status(u, "月之狮子·暴走", 0)
		}
	case 75540:
		if c.countMark(u, "饼干骑士") == 0 {
			c.status(u, "饼干反刺", 0)
			c.status(u, "饼干骑士", 0)
			c.status(u, "免疫控制", 0)
		}
	case 76320:
		if c.once("幻想曲", 0, 1) {
			c.purge(u, true, 99)
			c.mark(u, "幻想曲", 0, 1, map[string]int64{"debuffWard": 1, "ward": 1})
		}
	case 76440:
		if c.once("炎帝", 4, 0) {
			c.heal(u, u.maxHP-u.hp, false)
			c.status(u, "炎帝", 0)
			c.status(u, "镜火炎", 0)
			c.status(u, "阳炎", 0)
		}
	case 77240:
		if c.once("爆发", 0, 1) {
			c.status(u, "烈焰爆发", 0)
			c.subcast("火花·双重·回旋")
		}
	case 77340:
		if c.once("亡者戏", 0, 1) {
			c.heal(u, u.maxHP-u.hp, false)
			c.status(u, "阿修罗拔剑·亡者戏", 0)
		}
	case 78040:
		if c.countMark(u, "果实觉醒") == 0 && c.once("觉醒", 0, 1) {
			c.purge(u, true, 99)
			c.mark(u, "果实觉醒", 2, 1, map[string]int64{"immune": 1})
		}
	case 78320:
		if c.once("基因改造", 4, 0) {
			c.purge(u, true, 99)
			c.heal(u, u.maxHP*c.num(`恢复(\d+)%生命`, 10)/100, false)
			c.status(u, "基因改造", 0)
			c.mod(u, "dmg_reduce", c.num(`增加自身(\d+)%免伤`, 10), 0, 1)
		}
	}
}
