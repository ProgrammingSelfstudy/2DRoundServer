package game

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"2droundserver/internal/proto"
)

//go:embed data/preview_statuses.json
var previewStatusJSON []byte

type trainingStatus struct {
	Name, Label, Text     string
	Rounds                int
	Negative, Stack, Keep bool
}

var trainingStatuses = func() map[int64]trainingStatus {
	var m map[int64]trainingStatus
	if err := json.Unmarshal(previewStatusJSON, &m); err != nil {
		panic(err)
	}
	return m
}()
var statIDsByName = func() map[string][]int64 {
	m := map[string][]int64{}
	for id, s := range trainingStatuses {
		m[s.Name] = append(m[s.Name], id)
		if s.Label != "" && s.Label != s.Name {
			m[s.Label] = append(m[s.Label], id)
		}
	}
	for _, ids := range m {
		slices.Sort(ids)
	}
	return m
}()
var percentRE = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)%`)
var numberFactor = regexp.MustCompile(`防御\*([0-9.]+)`)
var trainingPatterns sync.Map

func numberIn(text, pattern string, fallback int64) int64 {
	val, ok := trainingPatterns.Load(pattern)
	if !ok {
		val, _ = trainingPatterns.LoadOrStore(pattern, regexp.MustCompile(pattern))
	}
	m := val.(*regexp.Regexp).FindStringSubmatch(text)
	if len(m) < 2 {
		return fallback
	}
	v, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil {
		return fallback
	}
	return v
}

type passiveLog struct {
	Event  string `json:"event"`
	Pos    int64  `json:"pos,omitempty"`
	Detail string `json:"detail"`
}
type passiveResult struct {
	Checks        []passiveLog  `json:"checks,omitempty"`
	HPLossWith    int64         `json:"hpLossWith"`
	HPLossWithout int64         `json:"hpLossWithout"`
	Triggered     bool          `json:"triggered"`
	Events        []passiveLog  `json:"events,omitempty"`
	DamageWithout int64         `json:"damageWithout"`
	DamageWith    int64         `json:"damageWith"`
	TakenWithout  int64         `json:"takenWithout"`
	TakenWith     int64         `json:"takenWith"`
	StatsWithout  PreviewCaster `json:"statsWithout"`
	StatsWith     PreviewCaster `json:"statsWith"`
}
type trainingBattle struct {
	arena       *teamArena
	targetArmor bool
	checks      map[int64][]passiveLog
	defenseK    int64
	f           *fightSim
	state       trainingState
	ids         []int64
	logs        map[int64][]passiveLog
	rolls       map[int64]*rand.Rand
	seed        int64
	plays       []proto.Message
	baseMax     map[int64]int64
	current     int64
	castTargets map[int64]bool
}
type passiveEvent struct {
	kind                 string
	target               *fightUnit
	amount               int64
	skill                int64
	normal, crit, rifted bool
}
type passiveCast struct {
	*trainingBattle
	passiveEvent
	id  int64
	row skillRule
	u   *fightUnit
}

var eventNames = map[string]string{"start": "战斗开始", "round": "回合开始", "end": "回合结束", "before": "伤害结算前", "hit": "命中", "crit": "友方暴击", "attacked": "自身受击", "allyHit": "友方受击", "allyAct": "友方行动", "enemyAct": "敌方行动", "death": "单位阵亡", "after": "出手后", "heal": "治疗", "control": "受到控制", "dodge": "闪避", "dot": "持续伤害", "hp": "生命条件", "tick": "状态结算", "apply": "面板属性", "allySpeed": "队友获得加速", "beforeAct": "自身出手前"}

func (b *trainingBattle) unit(pos int64) *fightUnit {
	for i := range b.f.units {
		if b.f.units[i].pos == pos {
			return &b.f.units[i]
		}
	}
	return nil
}
func (b *trainingBattle) log(id int64, ev string, t *fightUnit, format string, values ...any) {
	if id == 0 || len(b.logs[id]) >= 80 {
		return
	}
	msg := passiveLog{eventNames[ev], t.pos, fmt.Sprintf(format, values...)}
	if !slices.Contains(b.logs[id], msg) {
		b.logs[id] = append(b.logs[id], msg)
	}
}
func (b *trainingBattle) random(id int64) *rand.Rand {
	r := b.rolls[id]
	if r == nil {
		r = rand.New(rand.NewSource(b.randomSeed(id)))
		b.rolls[id] = r
	}
	return r
}
func (c passiveCast) chance(n int64) bool {
	if n >= 100 {
		return true
	}
	roll := c.random(c.id).Int63n(100) + 1
	if roll > n {
		if c.id != 0 && len(c.checks[c.id]) < 12 {
			t := c.target
			if t == nil {
				t = c.u
			}
			c.checks[c.id] = append(c.checks[c.id], passiveLog{eventNames[c.kind], t.pos, fmt.Sprintf("概率 %d%% · 掷值 %d，未命中", n, roll)})
		}
		return false
	}
	return true
}
func (c passiveCast) pct(index int) int64 {
	v := percentRE.FindAllStringSubmatch(c.row.Description, -1)
	if index < 0 {
		index += len(v)
	}
	if index < 0 || index >= len(v) {
		return 0
	}
	n, _ := strconv.ParseInt(v[index][1], 10, 64)
	return n
}
func (c passiveCast) prob() int64 { return c.num(`(\d+)%(?:的|有)?(?:概率|几率)`, 100) }
func (c passiveCast) perRound(key string, limit int) bool {
	k := fmt.Sprintf("%d/%s", c.id, key)
	if c.state.Uses[k+"#"] != c.state.Round {
		c.state.Uses[k+"#"] = c.state.Round
		c.state.Uses[k] = 0
	}
	if c.state.Uses[k] >= limit {
		return false
	}
	c.state.Uses[k]++
	return true
}
func (c passiveCast) once(key string, cooldown, limit int) bool {
	k := fmt.Sprintf("%d/%s", c.id, key)
	if limit > 0 && c.state.Uses[k] >= limit || c.state.Uses[k+"@"] > c.state.Round {
		return false
	}
	c.state.Uses[k]++
	c.state.Uses[k+"@"] = c.state.Round + cooldown
	return true
}
func (c passiveCast) mark(t *fightUnit, name string, rounds, cap int, mods map[string]int64) {
	if t == nil || t.hp <= 0 || name == "" {
		return
	}
	c.put(trainingMark{Source: c.id, Pos: t.pos, Name: name, Cap: cap, End: expires(c.state.Round, rounds), Mods: mods}, t)
}
func expires(now, duration int) int {
	if duration <= 0 || duration >= 99 {
		return 0
	}
	return now + duration
}
func (c passiveCast) put(m trainingMark, t *fightUnit) {
	before := casterValues(t)
	defer func() {
		after := casterValues(t)
		c.recordChange(c.id, c.kind, t, before, after)
		if after.MaxHP != before.MaxHP && after.HP != before.HP {
			c.effects(c.u, t, after.HP-before.HP, 0)
			c.plays[len(c.plays)-1].Arr("effect_play")[0]["hp_cap"] = 1
		}
	}()
	m.Owner = c.u.pos
	m.Stacks = 1
	prior := 0
	for i, old := range c.state.Marks {
		if old.Owner == m.Owner && old.Source == m.Source && old.Pos == m.Pos && old.Name == m.Name {
			prior = old.Stacks
			m.Stacks = min(max(1, m.Cap), old.Stacks+1)
			if m.Shield > 0 && m.Cap > 1 {
				m.Shield += old.Shield
			}
			c.state.Marks[i] = m
			c.refreshMods()
			c.markLog(m, prior, t)
			return
		}
	}
	c.state.Marks = append(c.state.Marks, m)
	c.refreshMods()
	c.markLog(m, prior, t)
}
func (c passiveCast) markLog(m trainingMark, old int, t *fightUnit) {
	note := m.Name
	if m.Cap > 1 {
		note += fmt.Sprintf(" %d → %d层", old, m.Stacks)
	}
	if m.Shield > 0 {
		note += fmt.Sprintf(" · 护盾 %d", m.Shield)
	}
	var vals []string
	for k, n := range m.Mods {
		if n != 0 && modLabels[k] != "" {
			vals = append(vals, fmt.Sprintf("%s%+d%%", modLabels[k], n*int64(m.Stacks)))
		}
	}
	sort.Strings(vals)
	if len(vals) > 0 {
		note += " · " + strings.Join(vals, "、")
	}
	c.log(c.id, c.kind, t, "%s", note)
}

var modLabels = map[string]string{"atk_up": "攻击", "def": "防御", "speed_up": "速度", "hp": "生命上限", "crit_up": "暴击率", "crit_dmg_up": "暴击伤害", "dmg_up": "伤害", "dmg_reduce": "免伤", "leech": "吸血", "cure": "治疗", "recv": "受疗", "dodge": "闪避", "resist": "抗控", "control": "控制", "antiCrit": "抗暴", "physical": "物理免伤", "magic": "魔法免伤", "immune": "伤害免疫", "ward": "控制免疫", "debuffWard": "负面免疫", "disableRevive": "禁止复活", "mAtk": "魔法增伤", "pAtk": "物理增伤"}

func (b *trainingBattle) refreshMods() {
	for i := range b.f.units {
		u := &b.f.units[i]
		u.previewMods = maps.Clone(u.previewBase)
		if u.previewMods == nil {
			u.previewMods = map[string]int64{}
		}
	}
	for _, m := range b.state.Marks {
		u := b.unit(m.Pos)
		if u == nil {
			continue
		}
		for k, v := range m.Mods {
			u.previewMods[k] += v * int64(m.Stacks)
		}
	}
	for i := range b.f.units {
		u := &b.f.units[i]
		if base := b.baseMax[u.pos]; base > 0 {
			old := u.maxHP
			capacity := base * max(1, 100+u.previewMods["hp"]) / 100
			if b.f.book != nil {
				old = b.f.book.baseHP[i]
				b.f.book.baseHP[i] = capacity
			} else {
				u.maxHP = capacity
			}
			if u.hp > 0 {
				u.hp = max(1, u.hp+capacity-old)
			}
		}
	}
	if b.f.book != nil {
		b.f.syncBook()
		b.f.pullBook()
	}
}
func (b *trainingBattle) countMark(t *fightUnit, names ...string) int {
	if t == nil {
		return 0
	}
	n := 0
	for _, m := range b.state.Marks {
		if m.Pos == t.pos && slices.Contains(names, m.Name) {
			n += m.Stacks
		}
	}
	for _, v := range t.buffs {
		matched := slices.ContainsFunc(names, func(n string) bool {
			return trainingStatuses[v.bid].Name == n || previewStatusAliases[n] == trainingStatuses[v.bid].Name
		})
		if v.remain > 0 && matched {
			n++
		}
	}
	return n
}
func (c passiveCast) targets(side bool, order string, n int, exclude *fightUnit) []*fightUnit {
	units := slices.DeleteFunc(c.f.alive(side == c.u.ours), func(t *fightUnit) bool { return t == exclude })
	switch order {
	case "random":
		c.random(c.id).Shuffle(len(units), func(i, j int) { units[i], units[j] = units[j], units[i] })
	case "low", "high", "atk", "speed":
		sort.SliceStable(units, func(i, j int) bool {
			a, b := units[i], units[j]
			switch order {
			case "atk":
				return atkOf(a) > atkOf(b)
			case "speed":
				return speedOf(a) > speedOf(b)
			case "high":
				return a.hp*b.maxHP > b.hp*a.maxHP
			}
			return a.hp*b.maxHP < b.hp*a.maxHP
		})
	}
	return units[:min(n, len(units))]
}
func (c passiveCast) side(side bool) []*fightUnit { return c.f.alive(side == c.u.ours) }
func (c passiveCast) effects(actor, target *fightUnit, delta, over int64) {
	e := roundStatusEffect(target, 1, delta, nil)
	e["actor"], e["skill_bid_of_effect"] = actor.pos, c.id
	if over > 0 {
		e["overkill"] = over
	}
	if len(c.row.Effects) > 0 {
		e["effect_bid"] = c.row.Effects[0]
	}
	c.plays = append(c.plays, proto.Message{"order": len(c.plays) + 1, "actor": actor.pos, "target": target.pos, "skill_bid": c.id, "effect_play": []proto.Message{e}})
}
func (c passiveCast) damage(t *fightUnit, n int64) {
	if t == nil || n <= 0 || t.hp <= 0 {
		return
	}
	n = c.shift(t, n, false, c.id)
	n = c.absorb(t, n)
	lost := min(t.hp, n)
	t.loseHP(c.u, lost)
	c.effects(c.u, t, -lost, n-lost)
	c.log(c.id, c.kind, t, "追加伤害 %d · 扣血 %d", n, lost)
	if c.arena != nil && c.kind != "tick" && c.u != nil && c.u.ours != t.ours && lost > 0 {
		c.arena.hitReactions(c.u, t, n, c.id, false)
	}
	if t.hp == 0 {
		c.dispatch(passiveEvent{kind: "death", target: t, skill: c.id})
	}
}
func (c passiveCast) heal(t *fightUnit, n int64, revive bool) {
	if t == nil || n <= 0 || t.hp == 0 && !revive || revive && (t.hp > 0 || t.previewMods["disableRevive"] > 0) {
		return
	}
	n = n * max(0, 100+c.u.previewMods["cure"]) / 100 * max(0, 100+t.previewMods["recv"]) / 100
	if !revive {
		n = c.shift(t, n, true, c.id)
	}
	old := t.hp
	d := min(t.maxHP-t.hp, n)
	t.gainHP(c.u, d)
	c.effects(c.u, t, d, 0)
	if d > 0 && !revive && c.id != 0 {
		c.dispatch(passiveEvent{kind: "heal", target: t, amount: d, skill: c.id})
	}
	kind := "治疗"
	if revive {
		kind = "复活"
	}
	c.log(c.id, c.kind, t, "%s %d → %d（+%d）", kind, old, t.hp, d)
}
func (c passiveCast) shield(t *fightUnit, n int64, rounds, cap int) {
	if t == nil || t.hp <= 0 || n <= 0 {
		return
	}
	c.put(trainingMark{Source: c.id, Pos: t.pos, Name: c.row.Name + "护盾", Shield: n, Cap: cap, End: expires(c.state.Round, rounds)}, t)
}
func (b *trainingBattle) absorb(t *fightUnit, n int64) int64 {
	for i := range b.state.Marks {
		m := &b.state.Marks[i]
		if m.Pos == t.pos && n > 0 && m.Mods["blockOne"] > 0 {
			delete(m.Mods, "blockOne")
			b.markLogAt(*m, "before", t, "格挡本次伤害 %d", n)
			b.refreshMods()
			return 0
		}
		if m.Pos == t.pos && m.Shield > 0 && n > 0 {
			d := min(n, m.Shield)
			m.Shield -= d
			n -= d
			b.markLogAt(*m, "before", t, "护盾吸收 %d · 剩余 %d", d, m.Shield)
		}
	}
	return n
}
func (c passiveCast) purge(t *fightUnit, neg bool, n int) int {
	before := n
	c.state.Marks = slices.DeleteFunc(c.state.Marks, func(m trainingMark) bool {
		if n > 0 && m.Pos == t.pos && !m.Keep && (m.Polarity == "negative") == neg {
			n--
			return true
		}
		return false
	})
	t.buffs = slices.DeleteFunc(t.buffs, func(b *activeBuff) bool {
		if n > 0 && b.negative == neg && !b.keep {
			n--
			return true
		}
		return false
	})
	if before > n {
		c.refreshMods()
		c.log(c.id, c.kind, t, "驱散 %d 个状态", before-n)
	}
	return before - n
}

func normalStatus(s string) string {
	return strings.NewReplacer("·", "", " ", "", "Ⅰ", "I", "（", "(", "）", ")").Replace(s)
}

var statusStats = []struct{ key, term string }{
	{"hp", "最大生命值|生命值上限|生命上限"}, {"atk_up", "攻击力|攻击"}, {"def", "物理防御|防御力|防御"}, {"speed_up", "速度"}, {"crit_up", "暴击率|暴击几率"}, {"crit_dmg_up", "暴击伤害|爆伤"}, {"dmg_reduce", "伤害减免|免伤"}, {"pAtk", "物理伤害"}, {"mAtk", "法术伤害|魔法伤害"}, {"dmg_up", "伤害加成|造成的伤害|^伤害|每一层伤害"}, {"dodge", "闪避率|闪避"}, {"leech", "吸血效果|吸血"}, {"cure", "治疗效果"}, {"recv", "被治疗效果|受疗效果"}, {"resist", "效果抵抗|抗控"}, {"control", "控制命中|控制率"}, {"antiCrit", "抗暴"},
}
var statusCache sync.Map

func statusMods(text string) map[string]int64 {
	if s, ok := statusCache.Load(text); ok {
		return s.(map[string]int64)
	}
	m := map[string]int64{}
	for _, stat := range statusStats {
		term := "(?:" + stat.term + ")"
		for _, x := range []struct {
			word string
			sign int64
		}{{"提升|提高|增加", 1}, {"下降|减少|降低", -1}} {
			// Only accept the inverse wording if the number is followed by this attribute.
			pattern := term + "(?:将)?(?:" + x.word + ")(" + `\d+(?:\.\d+)?` + ")%|(?:" + x.word + ")(?:自身|目标)?(" + `\d+(?:\.\d+)?` + ")%(?:的)?" + term
			compiled, ok := trainingPatterns.Load(pattern)
			if !ok {
				compiled, _ = trainingPatterns.LoadOrStore(pattern, regexp.MustCompile(pattern))
			}
			hit := compiled.(*regexp.Regexp).FindStringSubmatch(text)
			if hit != nil {
				v, _ := strconv.ParseFloat(hit[1]+hit[2], 64)
				tenths := int64(v*10+.5) * x.sign
				m[stat.key] += tenths / 10
				if tenths%10 != 0 {
					m["~"+stat.key] = tenths % 10
				}
			}
		}
	}
	for _, flag := range []struct{ match, key string }{{"免疫所有控制", "ward"}, {"免疫控制", "ward"}, {"无视所有控制", "ward"}, {"免疫所有负面", "debuffWard"}, {"免疫一切伤害", "immune"}, {"无法复活", "disableRevive"}, {"不可复活", "disableRevive"}} {
		if strings.Contains(text, flag.match) {
			m[flag.key] = 1
		}
	}
	statusCache.Store(text, m)
	return m
}
func (c passiveCast) status(t *fightUnit, name string, duration int) {
	if t == nil || t.hp <= 0 {
		return
	}
	lookup := normalStatus(name)
	var defs []trainingStatus
	for _, v := range c.row.Buffs {
		d := trainingStatuses[v.Bid]
		n := normalStatus(d.Name)
		if normalStatus(d.Label) == lookup || n == lookup || previewStatusAliases[name] == d.Name || strings.HasPrefix(n, lookup+"(") || strings.HasPrefix(n, lookup) && len(n) > len(lookup) && n[len(lookup)] >= '0' && n[len(lookup)] <= '9' {
			defs = append(defs, d)
		}
	}
	if len(defs) == 0 {
		ids := statIDsByName[name]
		if len(ids) == 0 {
			ids = statIDsByName[previewStatusAliases[name]]
		}
		if len(ids) > 0 {
			defs = append(defs, trainingStatuses[ids[0]])
		}
	}
	m := trainingMark{Source: c.id, Pos: t.pos, Name: name, Cap: 1, Mods: map[string]int64{}}
	for _, d := range defs {
		if d.Negative && t.previewMods["debuffWard"] > 0 {
			return
		}
		if duration == 0 {
			duration = d.Rounds
		}
		m.Keep = m.Keep || d.Keep
		if d.Negative {
			m.Polarity = "negative"
		}
		if d.Stack {
			m.Cap = max(m.Cap, int(numberIn(d.Text, `(?:最多|最高|最大|可)叠加(?:至)?(\d+)层`, 99)))
		}
		for k, v := range statusMods(d.Text) {
			m.Mods[k] = v
		}
		if v := numberIn(d.Text, `(?:每回合损失|回合后受到)[^，。]*?(?:施法者)?攻击力\*?(\d+)%`, 0); v > 0 {
			m.Tick = atkOf(c.u) * v / 100
		}
		if v := numberIn(d.Text, `每回合损失[^，。]*?生命(?:值)?上限\*(\d+)%`, 0); v > 0 {
			m.Tick = t.maxHP * v / 100
		}
	}
	switch name {
	case "眩晕", "沉睡", "冰冻", "恐惧震慑", "离间":
		if t.previewMods["ward"] > 0 || t.previewMods["debuffWard"] > 0 {
			return
		}
		m.Mods["held"] = 1
		m.Polarity = "negative"
	case "禁止复活":
		m.Mods["disableRevive"] = 1
	case "免疫控制", "控制免疫", "负面状态免疫":
		m.Mods["ward"] = 1
	case "封印":
		m.Mods["sealed"] = 1
		m.Polarity = "negative"
	}
	m.End = expires(c.state.Round, duration)
	for _, d := range defs {
		c.stampStatusNumbers(c, &m, d, t)
	}
	if m.Mods["held"] > 0 && t.previewMods["ward"] > 0 {
		return
	}
	c.put(m, t)
	if c.arena != nil && m.Mods["held"] > 0 {
		c.dispatch(passiveEvent{kind: "control", target: t, skill: c.id})
	}
}
func (c passiveCast) allStatus(side bool, names ...string) {
	for _, u := range c.side(side) {
		for _, name := range names {
			c.status(u, name, 0)
		}
	}
}
func (c passiveCast) remove(t *fightUnit, name string) int {
	n := c.countMark(t, name)
	c.state.Marks = slices.DeleteFunc(c.state.Marks, func(m trainingMark) bool { return m.Pos == t.pos && m.Name == name })
	c.refreshMods()
	return n
}
func (c passiveCast) mod(t *fightUnit, key string, p int64, rounds, cap int) {
	if p != 0 {
		c.mark(t, c.row.Name+"·"+modLabels[key], rounds, cap, map[string]int64{key: p})
	}
}
func (c passiveCast) recipients(side bool, order string, n int, name string, rounds int) {
	for _, t := range c.targets(side, order, n, nil) {
		c.status(t, name, rounds)
	}
}
func (c passiveCast) subcast(name string) {
	if name == "共鸣演说" {
		c.resonance()
		return
	}
	if name == "橡胶·火箭炮" {
		c.rocket()
		return
	}
	var sid int64
	for _, id := range c.stateHeroSkills() {
		if strings.EqualFold(normalStatus(skillTable[id].Name), normalStatus(name)) {
			sid = id
			break
		}
	}
	if sid == 0 {
		return
	}
	r := c.u.nativeSkill(sid)
	p := c.f.castNativeSkill(c.u, sid, r, len(c.plays)+1, c.side(false), c.side(true), false)
	for ; p != nil; p = c.f.nextPursuit(c.u, p, len(c.plays)+1) {
		c.plays = append(c.plays, p)
		c.log(c.id, c.kind, c.u, "释放「%s」", r.Name)
		if c.arena != nil {
			c.arena.observe([]proto.Message{p})
			if c.f.book != nil {
				c.arena.addBookEvents(c.f.authoredReactions(c.u, p))
			}
		}
	}
}
func (c passiveCast) stateHeroSkills() []int64 {
	var ids []int64
	for _, x := range partnerTable[c.state.Hero].Stars[strconv.Itoa(c.state.Star)].Skills {
		ids = append(ids, x[1])
	}
	return ids
}
func (b *trainingBattle) dispatch(e passiveEvent) {
	if e.kind == "death" {
		// Some passives use the status present when the unit died. Clear native
		// statuses before a reaction can revive the unit or apply new ones.
		e.rifted = b.countMark(e.target, "空间撕裂") > 0
		e.target.buffs = nil
	}
	if b.arena != nil && b.arena.broadcast(e) {
		return
	}
	b.dispatchOwner(e)
}
func (b *trainingBattle) dispatchOwner(e passiveEvent) {
	if len(b.plays) > 90 {
		return
	}
	for _, id := range b.ids {
		if b.owner().boundSkill(id) != nil {
			continue
		}
		c := passiveCast{b, e, id, skillTable[id], b.owner()}
		if c.u.hp == 0 && !(e.kind == "death" && e.target == c.u) {
			continue
		}
		if b.arena != nil {
			b.arena.fire(c)
		} else {
			c.handle()
		}
	}
}

func (c passiveCast) num(pattern string, fallback int64) int64 {
	return numberIn(c.row.Description, pattern, fallback)
}
