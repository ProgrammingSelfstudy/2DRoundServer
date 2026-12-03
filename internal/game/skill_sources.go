package game

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// SkillSourceEntry describes a rule in the context that activates it.
// A talent can also occur on an engraving, so the source is part of its identity.
type SkillSourceEntry struct {
	Source      string `json:"source"`
	BID         int64  `json:"bid"`
	Name        string `json:"name"`
	Requirement string `json:"requirement"`
	Description string `json:"description"`
}

func SkillSourceCatalog() []SkillSourceEntry { return skillSourceCatalog() }

var skillSourceCatalog = sync.OnceValue(func() []SkillSourceEntry {
	var items []SkillSourceEntry
	add := func(source string, bid int64, name, requirement, description string) {
		if name == "" {
			name = fmt.Sprintf("技能 %d", bid)
			description = "来源配置引用了此编号，当前战斗技能表缺少对应规则。"
		}
		items = append(items, SkillSourceEntry{source, bid, name, requirement, description})
	}
	careerNames := map[int]string{2: "法师", 3: "战士", 4: "坦克", 5: "辅助"}
	addWorn := func(source string, bid int64, requirement string) {
		rule := wornRules[bid]
		add(source, bid, rule.Name, requirement, rule.Description)
	}
	for bid := range talent.Back {
		requirement := "英雄学习并装配此天赋"
		var careers []string
		for _, career := range talent.Learn[talentBase(bid)].Careers {
			careers = append(careers, careerNames[career])
		}
		if len(careers) > 0 {
			requirement += "（" + strings.Join(careers, "、") + "）"
		}
		addWorn("英雄天赋", bid, requirement)
	}
	for _, pool := range artTable.Skills {
		for _, bid := range pool {
			addWorn("刻印", bid, "英雄装备带有此技能的战技")
		}
	}
	for _, row := range gskillCfg.PvpSkills {
		if row.SkillID > 0 {
			addWorn("公会", row.SkillID, fmt.Sprintf("%s职业的公会对战技能达到 %d 级，在对战中生效", careerNames[row.Career], row.Lev))
		}
	}
	for i, base := range hallowsCfg.Base {
		for grade := int64(1); grade <= hallowsCfg.SkillMaxLev[i]; grade++ {
			bid := hallowsCfg.SkillUp[hwKey(int64(i+1), grade)].SkillBid
			skill := hallowsCfg.Combat[bid]
			requirement := fmt.Sprintf("出战神器「%s」，技能 %d 级", base.Name, grade)
			items = append(items, SkillSourceEntry{"神器", bid, skill.Name, requirement, skill.Description})
		}
	}
	// Different sprites or events may activate the same skill.
	spriteOwners := make(map[int64][]string)
	for bid, sprite := range elfinCfg.sprite {
		name := itemNames[bid]
		if name == "" {
			name = fmt.Sprintf("精灵 %d", bid)
		}
		spriteOwners[sprite.Skill] = append(spriteOwners[sprite.Skill], name)
	}
	eventNames := make(map[int64][]string)
	for _, event := range ymCfg.Events {
		for _, bid := range event.Skills {
			eventNames[bid] = append(eventNames[bid], event.Name)
		}
	}
	addSkills := func(source, prefix string, owners map[int64][]string) {
		for bid, names := range owners {
			slices.Sort(names)
			requirement := prefix + strings.Join(slices.Compact(names), "、")
			rule := skillTable[bid]
			add(source, bid, rule.Name, requirement, rule.Description)
		}
	}
	addSkills("精灵", "精灵技能位装备：", spriteOwners)
	addSkills("年兽", "活动遭遇：", eventNames)
	camps := map[int64]string{1: "海贼新星", 2: "草帽联盟", 3: "强者", 4: "海军", 5: "五皇团", 7: "传奇"}
	attributes := map[string]string{"hp_max_per": "生命上限", "atk_per": "攻击", "res": "免伤", "dam": "伤害", "dodge_rate": "闪避", "crit_rate": "暴击", "hit_magic": "控制命中"}
	for _, halo := range combatHalos {
		var formation, bonuses []string
		for _, pos := range halo.PosInfo {
			formation = append(formation, fmt.Sprintf("%s %d 人", camps[pos[0]], pos[1]))
		}
		for _, attr := range halo.Attrs {
			value := strconv.FormatFloat(float64(attr.Val)/10, 'f', -1, 64)
			bonuses = append(bonuses, attributes[attr.Key]+" +"+value+"%")
		}
		items = append(items, SkillSourceEntry{"阵营光环", halo.ID, fmt.Sprintf("阵营光环 %d", halo.ID), "同侧阵容各有" + strings.Join(formation, "、"), strings.Join(bonuses, "，")})
	}
	slices.SortFunc(items, func(a, b SkillSourceEntry) int {
		return cmp.Or(cmp.Compare(a.Source, b.Source), cmp.Compare(a.BID, b.BID))
	})
	return items
})
