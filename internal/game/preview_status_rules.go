package game

import (
	"strings"
)

// Some localized skills rename the original buff in their description. Resolve
// these against the buff references of the selected rank before reading numbers.
var previewStatusAliases = map[string]string{
	"出血": "灼烧", "大出血": "烈焰灼烧", "缓伤": "诅咒", "弹簧阻击": "法术反噬", "影子缠绕": "森林印记", "熔岩刻印": "神灵暴印", "改造人": "血统因子", "治疗毒素": "再生毒素", "致命打击": "深海复仇", "迟缓": "减速", "空间撕裂": "死亡印记",
}

func (b *trainingBattle) recordChange(id int64, event string, t *fightUnit, from, to PreviewCaster) {
	values := []struct {
		label string
		a, b  int64
	}{{"生命上限", from.MaxHP, to.MaxHP}, {"攻击力", from.Attack, to.Attack}, {"防御力", from.Defense, to.Defense}, {"速度", from.Speed, to.Speed}}
	for _, v := range values {
		if v.a != v.b {
			b.log(id, event, t, "%s %d → %d（%+d）", v.label, v.a, v.b, v.b-v.a)
		}
	}
}
func (b *trainingBattle) stampStatusNumbers(c passiveCast, m *trainingMark, d trainingStatus, t *fightUnit) {
	if d.Stack || strings.Contains(d.Text, "可叠加") || strings.Contains(d.Text, "最大叠加") {
		m.Cap = max(m.Cap, int(numberIn(d.Text, `(?:最大|最多|最高|可)(?:可)?叠加(?:至)?(\d+)层`, 99)))
	}
	if p := numberIn(d.Text, `(\d+)回合后受到`, 0); p > 0 {
		m.End = expires(b.state.Round, int(p))
		m.Base = "delayed"
		per := numberIn(d.Text, `施法者(\d+)%攻击力`, 0)
		if per > 0 {
			m.Tick = atkOf(c.u) * per / 100
		}
	}
	if p := numberIn(d.Text, `每回合(?:恢复|回复)[^，。；]*?(?:最大生命值|生命值上限)(?:\*)?(\d+)%`, 0); p > 0 {
		m.Tick = -t.maxHP * p / 100
	}
	if p := numberIn(d.Text, `每回合(?:恢复|回复)[^，。；]*?攻击力(?:\*)?(\d+)%`, 0); p > 0 {
		m.Tick = -atkOf(c.u) * p / 100
	}
	if p := numberIn(d.Text, `(?:吸收|抵挡)[^，。；]*?攻击力的?(\d+)%`, 0); p > 0 {
		m.Shield = atkOf(c.u) * p / 100
	}
	if strings.Contains(d.Text, "免疫1次伤害") {
		m.Mods["blockOne"] = 1
	}
	if p := numberIn(d.Text, `被攻击时反弹(\d+)%伤害`, 0); p > 0 {
		m.Mods["reflect"] = p
	}
	if strings.Contains(d.Text, "无法行动") {
		m.Mods["held"] = 1
	}
	if m.Name == "土星·标记" {
		p := numberIn(d.Text, `每回合降低(\d+)%`, 0)
		m.Tick = t.maxHP * p / 100
	}
}
func (c passiveCast) rocket() {
	for _, sk := range c.row.Buffs {
		if sk.Name != "橡胶·火箭炮" {
			continue
		}
		text := trainingStatuses[sk.Bid].Text
		targets := c.biggestRow()
		for _, t := range targets {
			hit := atkOf(c.u) * numberIn(text, `造成(\d+)%`, 0) / 100
			hit += atkOf(c.u)*numberIn(text, `攻击力(\d+)%`, 0)/100 + c.u.maxHP*numberIn(text, `生命值(\d+)%`, 0)/100
			if c.bleeding(t) {
				hit = hit * critRatioOf(c.u) / 1000
			}
			c.damage(t, hit)
			c.status(t, "灼烧", 0)
		}
		return
	}
}
func (c passiveCast) biggestRow() []*fightUnit {
	var rows [3][]*fightUnit
	for _, v := range c.side(false) {
		i := previewRank(v.pos)
		rows[i] = append(rows[i], v)
	}
	best := rows[0]
	for _, v := range rows {
		if len(v) > len(best) {
			best = v
		}
	}
	return best
}
func (c passiveCast) resonance() {
	for cast := 0; cast < 3; cast++ {
		if cast == 1 && !c.chance(c.pctFromResonance(1)) || cast == 2 && !c.chance(c.pctFromResonance(2)) {
			break
		}
		s := c.resonanceRule()
		p := numberIn(s.Description, `攻击力(\d+)%的生命值`, 0)
		if p == 0 {
			return
		}
		n := atkOf(c.u) * p / 100
		for _, t := range c.side(true) {
			excess := max(0, n-(t.maxHP-t.hp))
			c.heal(t, n, false)
			if excess > 0 {
				c.shield(t, excess, 2, 1)
			}
		}
		c.log(c.id, c.kind, c.u, "释放「共鸣演说」第 %d 次", cast+1)
	}
}
func (c passiveCast) resonanceRule() skillRule {
	for _, id := range c.stateHeroSkills() {
		if id/10 == 53210 {
			return skillTable[id]
		}
	}
	return skillRule{}
}
func (c passiveCast) pctFromResonance(n int) int64 { c.row = c.resonanceRule(); return c.pct(n) }
