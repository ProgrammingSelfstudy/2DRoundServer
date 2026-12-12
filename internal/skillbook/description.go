package skillbook

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var statText = map[string]string{"hp": "生命", "atk": "攻击", "def": "防御", "speed": "速度", "hit": "命中", "dodge": "闪避", "crit": "暴击率", "critDmg": "暴击伤害", "dmgUp": "伤害", "dmgDown": "免伤"}
var orderText = map[string]string{"random": "随机", "nearest": "最近的", "lowestHP": "生命比例最低的", "highestAtk": "攻击最高的", "highestSpeed": "速度最高的", "lowestDef": "防御最低的"}
var areaText = map[string]string{"front": "前排", "middle": "中排", "back": "后排", "frontMiddle": "前中排", "middleBack": "中后排", "sameLane": "同一列", "sameRow": "同一排", "mostLane": "人数最多的一列", "mostRow": "人数最多的一排"}
var onText = map[string]string{"battleStart": "战斗开始时", "roundStart": "每回合开始时", "roundEnd": "每回合结束时", "beforeAction": "行动前", "afterAction": "行动后", "onHit": "命中时", "onCrit": "暴击时", "onDamaged": "受到伤害后", "onKill": "击败敌人时", "onDeath": "倒下时"}

func pct(v int64) string { return strconv.FormatFloat(float64(v)/10, 'f', -1, 64) + "%" }
func chance(n int) string {
	if n > 0 && n < 100 {
		return fmt.Sprintf("有%d%%概率", n)
	}
	return ""
}
func modText(m Mod) string {
	v := m.Add
	if m.Permille != 0 {
		v = m.Permille
	}
	word := "提升"
	if v < 0 {
		v = -v
		word = "降低"
	}
	rate := slices.Contains([]string{"hit", "dodge", "crit", "critDmg", "dmgUp", "dmgDown"}, m.Stat)
	n := strconv.FormatInt(v, 10)
	if rate || m.Permille != 0 {
		n = pct(v)
	}
	if rate && m.Permille != 0 {
		n += "（按比例）"
	}
	return statText[m.Stat] + word + n
}
func (l *Library) filterText(f Filter) string {
	var words []string
	for _, set := range []struct {
		keys  []string
		names map[string]string
	}{{f.Roles, map[string]string{"tank": "坦克", "fighter": "战士", "mage": "法师", "support": "辅助"}}, {f.Elements, map[string]string{"ember": "火系", "moss": "木系", "tide": "水系"}}} {
		var names []string
		for _, key := range set.keys {
			v := set.names[key]
			if v == "" {
				v = key
			}
			names = append(names, v)
		}
		if len(names) > 0 {
			words = append(words, strings.Join(names, "或"))
		}
	}
	if f.Status != "" {
		for _, s := range l.Config.Statuses {
			if s.ID == f.Status {
				words = append(words, "带有【"+s.Name+"】")
				break
			}
		}
	}
	if f.HPBelow != 0 {
		words = append(words, "生命低于"+pct(f.HPBelow))
	}
	if f.HPAbove != 0 {
		words = append(words, "生命高于"+pct(f.HPAbove))
	}
	if f.Dead {
		words = append(words, "已倒下")
	}
	return strings.Join(words, "、")
}
func (l *Library) groupText(g Group) string {
	filter := l.filterText(g.Filter)
	if self := map[string]string{"self": "自己", "attacker": "攻击者", "victim": "受击者"}[g.Side]; self != "" {
		if filter != "" && filter != "已倒下" {
			self += "（" + filter + "时）"
		}
		return self
	}
	if filter != "" {
		filter += "的"
	}
	reach := ""
	if g.Range > 0 {
		reach = fmt.Sprintf("（射程 %d 格）", g.Range)
	}
	order := orderText[g.Order]
	if g.From != "" {
		if g.TakePercent > 0 {
			return fmt.Sprintf("其中%s%d%%的符合条件目标（人数向上取整）%s", order, g.TakePercent, reach)
		}
		if g.Take == All {
			return "这些目标" + reach
		}
		return fmt.Sprintf("其中%s%d名%s目标%s", order, g.Take, filter, reach)
	}
	base := "敌方"
	if g.Side == "ally" {
		base = "友方"
	}
	if g.Exclude != "" {
		base = "其余" + base
	}
	area := areaText[g.Area]
	base += area
	if g.TakePercent > 0 {
		return fmt.Sprintf("%s%s%s单位的%d%%（人数向上取整）%s", base, order, filter, g.TakePercent, reach)
	}
	if g.Take == All {
		if area != "" {
			return base + "的所有" + filter + "单位" + reach
		}
		if filter != "" {
			return base + "全体" + filter + "单位" + reach
		}
		return base + "全体" + reach
	}
	if area != "" {
		base += "中"
	}
	if order == "" {
		order = "站位靠前的"
	}
	return fmt.Sprintf("%s%s%d名%s单位%s", base, order, g.Take, filter, reach)
}
func (l *Library) statusText(id string) string {
	for _, s := range l.Config.Statuses {
		if s.ID != id {
			continue
		}
		var parts []string
		if s.Control {
			parts = append(parts, "无法行动")
		}
		if s.DotPct > 0 {
			parts = append(parts, fmt.Sprintf("每回合受到施放者攻击力%d%%的伤害", s.DotPct))
		}
		if s.HotPct > 0 {
			parts = append(parts, fmt.Sprintf("每回合回复施放者攻击力%d%%的生命", s.HotPct))
		}
		for _, m := range s.Mods {
			parts = append(parts, modText(m))
		}
		if s.Rounds >= 90 {
			parts = append(parts, "持续到战斗结束")
		} else {
			parts = append(parts, fmt.Sprintf("持续%d回合", s.Rounds))
		}
		if s.MaxStacks > 1 {
			parts = append(parts, fmt.Sprintf("最多%d层", s.MaxStacks))
		}
		if !s.Dispellable {
			parts = append(parts, "不可驱散")
		}
		return "【" + s.Name + "】（" + strings.Join(parts, "，") + "）"
	}
	return "【" + id + "】"
}
func (l *Library) effectText(e Effect, g Group, who string) string {
	var amount []string
	if e.Pct != 0 {
		amount = append(amount, fmt.Sprintf("攻击力%d%%", e.Pct))
	}
	if e.TargetHP != 0 {
		amount = append(amount, "目标生命上限"+pct(e.TargetHP))
	}
	n := strings.Join(amount, "加")
	prefix := chance(e.Chance)
	switch e.Kind {
	case "damage":
		verb := "造成"
		if e.Hits > 1 {
			verb = fmt.Sprintf("连续攻击%d次，每次造成", e.Hits)
		}
		text := prefix + "对" + who + verb + n + "的伤害"
		var flags []string
		if e.True {
			flags = append(flags, "真实伤害")
		} else if e.IgnoreDefense {
			flags = append(flags, "无视防御")
		}
		if e.NoCrit {
			flags = append(flags, "不会暴击")
		}
		if e.SureHit {
			flags = append(flags, "必定命中")
		}
		if len(flags) > 0 {
			text += "（" + strings.Join(flags, "，") + "）"
		}
		if cond := l.filterText(e.When); cond != "" && e.Bonus != 0 {
			v := e.Bonus
			word := "提升"
			if v < 0 {
				word = "降低"
				v = -v
			}
			text += "，对" + cond + "的目标伤害" + word + pct(v)
		}
		return text
	case "heal":
		return prefix + "为" + who + "回复" + n + "的生命"
	case "shield":
		return prefix + "使" + who + "获得" + n + "的护盾"
	case "revive":
		return prefix + "使" + who + "复活，并回复" + n + "的生命"
	case "status":
		return prefix + "使" + who + "获得" + l.statusText(e.Status)
	case "dispel":
		count := fmt.Sprintf("%d个", e.Count)
		if e.Count >= 99 {
			count = "所有"
		}
		polarity := "减益"
		if g.Side == "enemy" {
			polarity = "增益"
		}
		return prefix + "驱散" + who + count + polarity + "状态"
	case "cast":
		if other := l.Find(e.Skill); other != nil {
			return prefix + "追加施放「" + other.Name + "」"
		}
	}
	return ""
}

type Description struct {
	Auto     string `json:"auto"`
	Text     string `json:"text"`
	Mismatch bool   `json:"mismatch"`
}

var numbers = regexp.MustCompile(`[0-9]+(?:\.[0-9]+)?%?`)

func (l *Library) Describe(s Skill) Description {
	var parts, mods, acts []string
	for _, m := range s.Mods {
		mods = append(mods, modText(m))
	}
	if len(mods) > 0 {
		parts = append(parts, "自身"+strings.Join(mods, "，")+"。")
	}
	groups := make(map[string]Group, len(s.Targets))
	for _, g := range s.Targets {
		groups[g.ID] = g
	}
	last := ""
	for _, e := range s.Effects {
		g, ok := groups[e.Group]
		if !ok {
			continue
		}
		who := l.groupText(g)
		if last == g.ID {
			who = "其"
			if g.Take == All || g.Take > 1 {
				who = "它们"
			}
		}
		last = g.ID
		acts = append(acts, l.effectText(e, g, who))
	}
	if len(acts) > 0 {
		sentence := strings.Join(acts, "；") + "。"
		if t := s.Trigger; t != nil {
			who := map[string]string{"ally": "队友", "enemy": "敌人", "any": "任意单位"}[t.Who]
			if who == "" && !slices.Contains([]string{"battleStart", "roundStart", "roundEnd"}, t.On) {
				who = "自己"
			}
			head := who + onText[t.On]
			if cond := l.filterText(t.Self); cond != "" {
				head += "，若自身" + cond
			}
			if ch := chance(t.Chance); ch != "" {
				head += "，" + ch
			}
			sentence = head + "，" + sentence
			var limits []string
			for _, v := range []struct {
				n      int
				format string
			}{{t.Limit.PerAction, "每次行动最多%d次"}, {t.Limit.PerRound, "每回合最多%d次"}, {t.Limit.PerBattle, "每场最多%d次"}, {t.Limit.Cooldown, "冷却%d回合"}} {
				if v.n > 0 {
					limits = append(limits, fmt.Sprintf(v.format, v.n))
				}
			}
			if len(limits) > 0 {
				sentence += strings.Join(limits, "，") + "。"
			}
		}
		parts = append(parts, sentence)
	}
	if s.Kind == "active" {
		var extra []string
		if s.FirstRound > 1 {
			extra = append(extra, fmt.Sprintf("第%d回合起可用", s.FirstRound))
		}
		if s.Cooldown > 0 {
			extra = append(extra, fmt.Sprintf("冷却%d回合", s.Cooldown))
		}
		if s.Priority > 0 {
			extra = append(extra, "优先于速度出手")
		}
		if s.IgnoreControl {
			extra = append(extra, "被控制时也能施放")
		}
		if len(extra) > 0 {
			parts = append(parts, strings.Join(extra, "，")+"。")
		}
	}
	auto := strings.Join(parts, "")
	d := Description{Auto: auto, Text: auto}
	if manual := strings.TrimSpace(s.Desc); manual != "" {
		d.Text = manual
		a, b := numbers.FindAllString(auto, -1), numbers.FindAllString(manual, -1)
		slices.Sort(a)
		slices.Sort(b)
		d.Mismatch = !slices.Equal(a, b)
	}
	return d
}
