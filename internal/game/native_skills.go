package game

import (
	"cmp"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
)

func purgatorySlash(id int64) bool { return id >= 541101 && id <= 541104 }

const lifeSurgeryGroup = 54540

// Lock both rankings before any HP changes. alive orders ties by formation slot.
func (f *fightSim) lifeSurgery(caster *fightUnit, sid int64, order int) proto.Message {
	if caster.hp <= 0 {
		return nil
	}
	allies, enemies := f.alive(caster.ours), f.alive(!caster.ours)
	pairs := min(skillTable[sid].N, len(allies), len(enemies))
	if pairs == 0 {
		return nil
	}
	slices.SortStableFunc(allies, func(a, b *fightUnit) int { return cmp.Compare(a.hp, b.hp) })
	slices.SortStableFunc(enemies, func(a, b *fightUnit) int { return cmp.Compare(b.hp, a.hp) })

	effects := make([]proto.Message, 0, 2*pairs)
	setHP := func(t *fightUnit, incoming int64) {
		t.hp = min(incoming, t.maxHP)
		// The wire carries absolute HP as uint64 but a hit delta as int32.
		// Send an HP assignment so even a high-HP boss exchanges exactly.
		e := speedEffect(caster, t, sid, nil)
		e["order"], e["hp_exchange"] = len(effects)+1, 1
		effects = append(effects, e)
	}
	for i := range pairs {
		ally, enemy := allies[i], enemies[i]
		allyHP, enemyHP := ally.hp, enemy.hp
		setHP(ally, enemyHP)
		setHP(enemy, allyHP)
		if f.preview != nil {
			f.preview.log(sid, "end", ally, "%d号位 %d → %d，与%d号位 %d → %d 互换生命", ally.pos, allyHP, ally.hp, enemy.pos, enemyHP, enemy.hp)
		}
	}
	return proto.Message{"order": order, "actor": caster.pos, "target": allies[0].pos, "skill_bid": sid, "effect_play": effects}
}

func nativeDefaults(id int64, r skillRule) *skillbook.NativeTuning {
	// Oden's damage is based on HP actually spent rather than attack.
	if r.Type != "active_skill" || r.Side != 1 && r.Side != 2 || id/10 == 53930 {
		return nil
	}
	n := skillbook.NativeTuning{RuleVersion: 1, Mode: "count", Count: max(1, r.N), Order: r.How, Damage: r.Dmg, Heal: r.Heal,
		Cost: r.CostPct, Cap: r.AttackCap, Chase: r.ChaseKill}
	if r.How == "all" || r.N >= 9 {
		n.Mode, n.Count = "all", 0
	}
	if r.How == "all" {
		n.Order = "front"
	}
	for _, b := range r.Buffs {
		if b.Negative == (r.Side == 1) && !handledSpeedStatus(id, b.Bid) {
			if n.StatusChance == nil {
				n.StatusChance = make(map[int64]int64)
			}
			n.StatusChance[b.Bid] = b.Chance
		}
	}
	return &n
}

func applyNative(r skillRule, n skillbook.NativeTuning) skillRule {
	r.How, r.N, r.TargetPercent = n.Order, n.Count, n.Percent
	r.tunedTargets = true
	if n.Mode == "all" {
		r.N = 99
	}
	r.Dmg, r.Heal, r.TargetHPPct = n.Damage, n.Heal, n.TargetHP
	r.CostPct, r.AttackCap, r.ChaseKill = n.Cost, n.Cap, n.Chase
	if len(n.StatusChance) != 0 {
		r.Buffs = slices.Clone(r.Buffs)
		for i, b := range r.Buffs {
			if chance, ok := n.StatusChance[b.Bid]; ok {
				r.Buffs[i].Chance = chance
			}
		}
	}
	return r
}

// resolvedNative is the base for the slot editor, preview, and production casts.
func resolvedNative(id int64) skillRule {
	r := withNativeAttackFormula(id, skillTable[id])
	if h, ok := supportHeals[id]; ok && h.maxHP == 0 {
		r.N, r.Side, r.Heal, r.How = h.targets, 2, h.attack, "min_hp"
		if h.targets == 99 {
			r.How = "all"
		}
	}
	return r
}

func followsSupportRule(id int64) bool {
	h, ok := supportHeals[id]
	return ok && h.maxHP == 0
}

func publishedTuning(id int64, n skillbook.NativeTuning) skillbook.NativeTuning {
	if n.RuleVersion != 0 {
		return n
	}
	raw := skillTable[id]
	resolved := resolvedNative(id)
	// Older publications saved an entire form, even when only one field
	// was edited. Carry its changes over the corrected base in memory.
	old, current := nativeDefaults(id, raw), nativeDefaults(id, resolved)
	if old == nil || current == nil {
		return n
	}
	if n.Mode == old.Mode && n.Count == old.Count && n.Percent == old.Percent {
		n.Mode, n.Count, n.Percent = current.Mode, current.Count, current.Percent
	}
	if n.Order == old.Order {
		n.Order = current.Order
	}
	if n.Damage == old.Damage {
		n.Damage = current.Damage
	}
	if n.Heal == old.Heal || resolved.Side == 1 {
		n.Heal = current.Heal
	}
	if n.Cap == old.Cap {
		n.Cap = current.Cap
	}
	if n.Chase == old.Chase {
		n.Chase = current.Chase
	}
	if current.StatusChance != nil || n.StatusChance != nil {
		changes := maps.Clone(current.StatusChance)
		for bid, chance := range n.StatusChance {
			if _, ok := changes[bid]; ok && chance != old.StatusChance[bid] {
				changes[bid] = chance
			}
		}
		n.StatusChance = changes
	}
	n.RuleVersion = current.RuleVersion
	return n
}

func PublishedNative(lib *skillbook.Library) map[int64]skillbook.NativeTuning {
	out := make(map[int64]skillbook.NativeTuning, len(lib.Native))
	for id, n := range lib.Native {
		out[id] = publishedTuning(id, n)
	}
	return out
}

func nativeSkill(lib *skillbook.Library, id int64) skillRule {
	r := resolvedNative(id)
	if lib != nil {
		if n, ok := lib.Native[id]; ok {
			return applyNative(r, publishedTuning(id, n))
		}
	}
	return r
}

func (u *fightUnit) nativeSkill(id int64) skillRule { return nativeSkill(u.publication, id) }

func (u *fightUnit) hasNativeTuning(id int64) bool {
	if u.publication == nil {
		return false
	}
	_, ok := u.publication.Native[id]
	return ok
}

func TuneNativeSkill(lib *skillbook.Library, id int64, n *skillbook.NativeTuning) (*skillbook.Library, error) {
	slot, err := FindGameSkill(id)
	if err != nil || slot.Native == nil {
		return nil, fmt.Errorf("该技能没有可调整的原有主效果")
	}
	if lib.Bindings[id] != "" {
		return nil, fmt.Errorf("此技能使用模板，请在模板的目标与效果中修改")
	}
	if n != nil {
		copy := publishedTuning(id, *n)
		copy.RuleVersion = slot.Native.RuleVersion
		n = &copy
	}
	if n == nil || reflect.DeepEqual(*n, *slot.Native) {
		return lib.WithNative(id, nil), nil
	}
	if !(n.Mode == "all" && n.Count == 0 && n.Percent == 0 ||
		n.Mode == "count" && n.Count >= 1 && n.Count <= 9 && n.Percent == 0 ||
		n.Mode == "percent" && n.Percent >= 1 && n.Percent <= 100 && n.Count == 0) {
		return nil, fmt.Errorf("目标须为全体、1 至 9 人或存活人数的 1%% 至 100%%")
	}
	if !slices.Contains([]string{"front", "random", "min_hp", "max_atk", "front_middle", "rear"}, n.Order) {
		return nil, fmt.Errorf("选取顺序无效")
	}
	if n.Damage < 0 || n.Damage > 10000 || n.Heal < 0 || n.Heal > 10000 || n.TargetHP < 0 || n.TargetHP > 100 ||
		n.Cost < 0 || n.Cost > 100 || n.Cap < 0 || n.Cap > 100 {
		return nil, fmt.Errorf("请检查伤害、治疗、消耗及上限的数值范围")
	}
	if slot.Side == 1 && n.Heal != slot.Native.Heal || slot.Side == 2 && (n.TargetHP != 0 || n.Damage != slot.Native.Damage) {
		return nil, fmt.Errorf("目标阵营和效果类型不一致")
	}
	if n.Cost != 0 && !purgatorySlash(id) || n.Cap != 0 && slot.Native.Cap == 0 {
		return nil, fmt.Errorf("此技能没有耗血与伤害上限配置")
	}
	if n.Chase && (slot.Side != 1 || n.Mode != "count" || n.Count != 1 || n.Damage+n.TargetHP == 0) {
		return nil, fmt.Errorf("击杀追击需要伤害技能且每次只选取 1 名敌人")
	}
	for bid, chance := range n.StatusChance {
		if _, ok := slot.Native.StatusChance[bid]; !ok || chance < 0 || chance > 100 {
			return nil, fmt.Errorf("请为此技能已有的状态填写 0%% 至 100%% 的触发概率")
		}
	}
	return lib.WithNative(id, n), nil
}

func nativeDescription(id int64, n skillbook.NativeTuning) string {
	n = publishedTuning(id, n)
	r := applyNative(resolvedNative(id), n)
	side := "敌方"
	if r.Side == 2 {
		side = "友方"
	}
	order := map[string]string{"front": "前排优先", "random": "随机选取", "min_hp": "生命比例最低优先", "max_atk": "攻击最高优先", "rear": "后排优先", "front_middle": "限前中排"}[n.Order]
	target := side + "全体"
	if n.Mode == "percent" {
		target = fmt.Sprintf("%s符合条件的存活单位的%d%%（人数向上取整，%s）", side, n.Percent, order)
	} else if n.Mode == "count" {
		target = fmt.Sprintf("%s%d人（%s）", side, n.Count, order)
	} else if n.Order == "front_middle" {
		target = side + "前中排全体"
	}
	var b strings.Builder
	if n.Cost > 0 {
		fmt.Fprintf(&b, "每次施放消耗自身最大生命值的%d%%。", n.Cost)
	}
	fmt.Fprintf(&b, "选取%s。", target)
	if n.Damage > 0 || n.TargetHP > 0 {
		kind := "伤害"
		if purgatorySlash(id) {
			kind = "真实伤害"
		}
		if r.attack.split {
			fmt.Fprintf(&b, "本次总%s为自身攻击力的%d%%，由选中目标均摊", kind, n.Damage)
		} else {
			fmt.Fprintf(&b, "基础%s为自身攻击力的%d%%", kind, n.Damage)
		}
		if n.TargetHP > 0 {
			fmt.Fprintf(&b, "加上目标最大生命值的%d%%", n.TargetHP)
		}
		b.WriteString("。")
	}
	if purgatorySlash(id) {
		b.WriteString("无视防御和免伤。")
	}
	if n.Cap > 0 {
		fmt.Fprintf(&b, "单次伤害上限为自身攻击力的%d倍。", n.Cap)
	}
	if n.Heal > 0 {
		fmt.Fprintf(&b, "每个目标回复相当于自身攻击力%d%%的生命值。", n.Heal)
	}
	if supportHeals[id].overflow {
		b.WriteString("溢出治疗转为等量护盾，持续2回合。")
	}
	for _, status := range r.Buffs {
		if status.Negative == (r.Side == 1) && status.Name != "" {
			fmt.Fprintf(&b, "有%d%%概率附加【%s】。", status.Chance, status.Name)
		}
	}
	if n.Chase {
		b.WriteString("击杀本次目标后立即再次施放，直至目标存活或一方无人存活。")
	}
	return b.String()
}

func NativeDescriptions(lib *skillbook.Library) map[int64]string {
	out := make(map[int64]string, len(lib.Native))
	for id, n := range lib.Native {
		out[id] = nativeDescription(id, n)
	}
	return out
}

// Expose native balance text through the H5 presentation overlay. This preserves
// its original icon, buff glossary and animation, and respects a custom description.
func NativePresentation(lib *skillbook.Library) map[int64]skillbook.SkillPresentation {
	out := maps.Clone(lib.Presentation)
	if out == nil {
		out = make(map[int64]skillbook.SkillPresentation)
	}
	add := func(id int64, description string) {
		if p := out[id]; lib.Bindings[id] == "" && p.Description == "" {
			p.Description = description
			out[id] = p
		}
	}
	for id, n := range lib.Native {
		add(id, nativeDescription(id, n))
	}
	for id := int64(541101); id <= 541104; id++ {
		add(id, skillTable[id].Description)
	}
	for id := int64(545401); id <= 545404; id++ {
		add(id, skillTable[id].Description)
	}
	return out
}

// Re-check the selected victim after on-hit and on-death effects (including
// revival). Each successful pursuit removes one living opponent before retargeting.
func (f *fightSim) nextPursuit(u *fightUnit, play proto.Message, order int) proto.Message {
	id := play.Int("skill_bid")
	r := u.nativeSkill(id)
	if !r.ChaseKill {
		return f.wornPursuit(u, play, order)
	}
	if u.boundSkill(id) != nil || u.hp <= 0 || u.previewMods["held"] > 0 || u.book != nil && u.book.runtime.Held(u.bookIndex) {
		return nil
	}
	pos := play.Int("target")
	hits := play.Arr("effect_play")
	if !slices.ContainsFunc(hits, func(hit proto.Message) bool {
		return hit.Int("target") == pos && hit.Int("is_dead") != 0 && hit.Int("hp_changed") < 0 && hit.Int("is_hit") != 0
	}) {
		return nil
	}
	foes := f.alive(!u.ours)
	if len(foes) == 0 || slices.ContainsFunc(foes, func(t *fightUnit) bool { return t.pos == pos }) {
		return nil
	}
	if id/10 == 75930 && !u.hasNativeTuning(id) {
		if u.lastFireFlowerPursuit == f.round {
			return nil
		}
		u.lastFireFlowerPursuit = f.round
	}
	return f.castNativeSkill(u, id, r, order, foes, f.alive(u.ours), false)
}
