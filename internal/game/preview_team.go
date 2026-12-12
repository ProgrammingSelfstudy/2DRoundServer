package game

import (
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"sort"
	"strconv"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
	"2droundserver/internal/store"
)

type TeamSlot struct {
	Pos  int64 `json:"pos"`
	Hero int64 `json:"hero"`
	Star int   `json:"star"`
}
type TeamAction struct {
	Action  string     `json:"action"`
	Members []TeamSlot `json:"members,omitempty"`
	Actor   int64      `json:"actor,omitempty"`
	Skill   int64      `json:"skill,omitempty"`
}
type teamProgress struct {
	Uses  map[string]int
	Last  map[int64]int
	Acted int
}
type teamMove struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitempty"`
}
type teamFighter struct {
	TeamSlot
	Name   string        `json:"name"`
	Level  int           `json:"level"`
	Before PreviewCaster `json:"before"`
	After  PreviewCaster `json:"after"`
	Acted  bool          `json:"acted"`
	Skills []teamMove    `json:"skills"`
}
type teamImpact struct {
	Pos       int64         `json:"pos"`
	Off       PreviewCaster `json:"off"`
	On        PreviewCaster `json:"on"`
	DamageOff int64         `json:"damageOff"`
	DamageOn  int64         `json:"damageOn"`
	LossOff   int64         `json:"lossOff"`
	LossOn    int64         `json:"lossOn"`
}
type teamTrace struct {
	Owner   int64        `json:"owner"`
	Skill   int64        `json:"skill"`
	Name    string       `json:"name"`
	Events  []passiveLog `json:"events,omitempty"`
	Impacts []teamImpact `json:"impacts,omitempty"`
}
type TeamReport struct {
	Members []teamFighter `json:"members"`
	Traces  []teamTrace   `json:"traces"`
	Actor   int64         `json:"actor"`
	Next    int64         `json:"next"`
	Result  string        `json:"result,omitempty"`
}
type teamSource struct{ pos, id int64 }
type teamMember struct {
	slot         TeamSlot
	u            *fightUnit
	level        int
	ids          []int64
	bonuses      []previewDamageCondition
	logs, checks map[int64][]passiveLog
	rolls        map[int64]*rand.Rand
	progress     *teamProgress
}
type teamArena struct {
	*trainingBattle
	members   []*teamMember
	byPos     map[int64]*teamMember
	active    *teamMember
	firing    map[teamSource]bool
	reflected []teamReflection
}

func (b *trainingBattle) owner() *fightUnit {
	if b.arena != nil {
		return b.arena.active.u
	}
	return &b.f.units[0]
}
func (a *teamArena) use(m *teamMember) {
	a.active = m
	a.ids, a.logs, a.checks, a.rolls = m.ids, m.logs, m.checks, m.rolls
	a.f.previewBonuses = m.bonuses
	a.state.Hero, a.state.Star, a.state.Uses = m.slot.Hero, m.slot.Star, m.progress.Uses
}
func (a *teamArena) as(m *teamMember, fn func()) {
	old := a.active
	if m == nil {
		return
	}
	if m != old {
		a.use(m)
		defer a.use(old)
	}
	fn()
}
func (b *trainingBattle) markLogAt(m trainingMark, kind string, t *fightUnit, format string, args ...any) {
	if b.arena != nil {
		b.arena.as(b.arena.byPos[m.Owner], func() { b.log(m.Source, kind, t, format, args...) })
		return
	}
	b.log(m.Source, kind, t, format, args...)
}
func (a *teamArena) authoredCast(u *fightUnit, sid int64, event string) {
	m := a.byPos[u.pos]
	if m != nil && slices.Contains(m.ids, sid) {
		a.as(m, func() { a.log(sid, "apply", u, "配置被动触发 · %s", event) })
	}
}
func validateTeam(slots []TeamSlot) error {
	var count [2]int
	seen := map[int64]bool{}
	for _, s := range slots {
		side := 0
		if s.Pos > 9 {
			side = 1
		}
		p := partnerTable[s.Hero]
		row, ok := p.Stars[strconv.Itoa(s.Star)]
		if !ok || len(row.Skills) == 0 || s.Pos < 1 || s.Pos > 18 || seen[s.Pos] {
			return fmt.Errorf("请选择有效的英雄、星级和上阵位置")
		}
		seen[s.Pos] = true
		count[side]++
	}
	if count[0] < 1 || count[0] > 5 || count[1] < 1 || count[1] > 5 {
		return fmt.Errorf("我方和敌方各需上阵 1 至 5 名英雄")
	}
	return nil
}
func newTeamArena(lib *skillbook.Library, state trainingState, seed int64, skip teamSource) *teamArena {
	f := &fightSim{round: state.Round, realDamage: true, trainingPreview: true, rng: rand.New(rand.NewSource(seed + int64(state.Step)*15485863))}
	b := &trainingBattle{f: f, seed: seed, state: state, targetArmor: true, defenseK: lib.Config.Rules.DefenseK, baseMax: map[int64]int64{}, castTargets: map[int64]bool{}}
	a := &teamArena{trainingBattle: b, firing: map[teamSource]bool{}, byPos: map[int64]*teamMember{}}
	b.arena = a
	f.preview = b
	f.units = make([]fightUnit, len(state.Team))
	bindings := map[int64]string{}
	if b.state.Participants == nil {
		b.state.Participants = map[int64]*teamProgress{}
	}
	if skip.id != 0 {
		b.state.Marks = slices.DeleteFunc(b.state.Marks, func(m trainingMark) bool { return m.Owner == skip.pos && m.Source == skip.id })
	}
	for i, slot := range state.Team {
		p := partnerTable[slot.Hero]
		grade := p.Stars[strconv.Itoa(slot.Star)]
		level := min(50, max(1, grade.LevMax))
		hp, atk, def, speed := partnerStats(store.Partner{BID: slot.Hero, Star: slot.Star, Lev: level})
		u := &f.units[i]
		*u = fightUnit{publication: lib, pos: slot.Pos, ours: slot.Pos <= 9, maxHP: hp, hp: hp, atk: atk, def: def, speed: speed, camp: int64(p.Camp), career: int64(p.Type), level: int64(level), crit: baseCritRate + p.Attr["crit_rate"], critRatio: max(1500, p.Attr["crit_ratio"]), power: atk}
		prog := b.state.Participants[u.pos]
		if prog == nil {
			prog = &teamProgress{Uses: map[string]int{}, Last: map[int64]int{}}
			b.state.Participants[u.pos] = prog
		}
		u.lastCast = prog.Last
		m := &teamMember{slot: slot, u: u, level: level, progress: prog, logs: map[int64][]passiveLog{}, checks: map[int64][]passiveLog{}, rolls: map[int64]*rand.Rand{}}
		a.members = append(a.members, m)
		a.byPos[u.pos] = m
		base := map[string]int64{}
		for _, s := range grade.Skills {
			id := s[1]
			row, ok := skillTable[id]
			if !ok || slices.Contains(u.skills, id) || (teamSource{u.pos, id}) == skip {
				continue
			}
			u.skills = append(u.skills, id)
			if bound := lib.Bindings[id]; bound != "" {
				bindings[id] = bound
			}
			if row.Type != "passive_skill" {
				continue
			}
			m.ids = append(m.ids, id)
			if lib.Bindings[id] != "" {
				continue
			}
			for k, v := range row.PassiveStats {
				base[k] += v
			}
			for _, c := range row.DamageBonuses {
				c.Source = id
				m.bonuses = append(m.bonuses, c)
			}
		}
		applyTrainingStats(u, base)
		u.hp = u.maxHP
		b.baseMax[u.pos] = u.maxHP
		if u.ours {
			f.teamSize++
		}
	}
	a.use(a.members[0])
	if len(bindings) > 0 {
		library := *lib
		library.Bindings = bindings
		f.useSkillBook(&library)
		f.book.runtime.SetHitBonus(func(actor, target int, skill string, hp, mx int64) int64 {
			var bonus int64
			a.as(a.members[actor], func() {
				s := lib.Find(skill)
				bonus = f.targetBonus(&f.units[target], hp, mx, s != nil && s.Kind == "normal")
			})
			return bonus
		})
	}
	b.restore(PreviewTraining{})
	if f.book != nil && len(state.Book) > 0 {
		f.book.runtime.RestoreTrainingState(state.Book)
		f.pullBook()
	}
	for _, m := range a.members {
		u := m.u
		if h, ok := state.Health[u.pos]; ok {
			u.hp = 0
			if h > 0 {
				u.hp = min(u.maxHP, max(1, u.maxHP-(state.MaxByPos[u.pos]-h)))
			}
		} else {
			u.hp = u.maxHP
		}
	}
	f.syncBook()
	return a
}

func (a *teamArena) opening() {
	for _, m := range a.members {
		a.as(m, func() {
			for _, id := range m.ids {
				r := skillTable[id]
				if len(r.PassiveStats) > 0 && m.u.boundSkill(id) == nil {
					a.log(id, "apply", m.u, "常驻属性生效")
				}
			}
			a.dispatchOwner(passiveEvent{kind: "start", target: m.u})
		})
	}
	if a.f.book != nil {
		a.f.syncBook()
		a.plays = append(a.plays, a.f.bookPlays(a.f.book.runtime.StartRound(1))...)
	}
	a.dispatch(passiveEvent{kind: "round"})
	a.dispatch(passiveEvent{kind: "hp"})
}
func (a *teamArena) result() string {
	left, right := len(a.f.alive(true)), len(a.f.alive(false))
	switch {
	case left == 0 && right == 0:
		return "双方平局"
	case left == 0:
		return "敌方获胜"
	case right == 0:
		return "我方获胜"
	case a.state.Round >= maxFightRounds && a.next() == nil:
		return "达到回合上限 · 平局"
	}
	return ""
}
func (a *teamArena) next() *teamMember {
	var next *teamMember
	for _, m := range a.members {
		if m.u.hp > 0 && m.progress.Acted != a.state.Round && (next == nil || actsBefore(m.u, next.u)) {
			next = m
		}
	}
	return next
}
func (a *teamArena) skillName(u *fightUnit, id int64) string {
	if s := u.boundSkill(id); s != nil {
		return s.Name
	}
	return skillTable[id].Name
}
func (a *teamArena) moves(m *teamMember) []teamMove {
	var list []teamMove
	for _, id := range m.u.skills {
		r := skillTable[id]
		if r.Type == "passive_skill" {
			continue
		}
		first, cd := r.FireCD, r.CD
		if s := m.u.boundSkill(id); s != nil {
			first, cd = s.FirstRound, s.Cooldown
		}
		move := teamMove{ID: id, Name: a.skillName(m.u, id), Ready: true}
		round := a.state.Round
		if r.Normal != 1 && round < first {
			move.Reason = fmt.Sprintf("第%d回合可用", first)
		} else if last, ok := m.progress.Last[id]; r.Normal != 1 && ok && round-last <= cd {
			move.Reason = fmt.Sprintf("第%d回合可用", last+cd+1)
		}
		if m.u.boundSkill(id) == nil && !m.u.hasNativeTuning(id) {
			switch id / 10 {
			case 53540:
				if round%4 != 0 {
					move.Reason = fmt.Sprintf("第%d回合可用", round+4-round%4)
				} else if m.progress.Last[id] != round {
					move.Reason = ""
				}
			case 53510:
				if round%4 == 0 {
					move.Reason = fmt.Sprintf("第%d回合可用", round+1)
				} else if m.progress.Last[id] != round {
					move.Reason = ""
				}
			}
		}
		if id/10 == 77030 && m.u.boundSkill(id) == nil && a.countMark(m.u, "露娜利亚族") < 5 {
			move.Reason = "需要5层露娜利亚族"
		}
		move.Ready = move.Reason == ""
		list = append(list, move)
	}
	return list
}
func (a *teamArena) snapshotFighters() []teamFighter {
	out := make([]teamFighter, 0, len(a.members))
	for _, m := range a.members {
		v := casterValues(m.u)
		out = append(out, teamFighter{TeamSlot: m.slot, Name: partnerTable[m.slot.Hero].Name, Level: m.level, Before: v, After: v, Acted: m.progress.Acted == a.state.Round, Skills: a.moves(m)})
	}
	return out
}

func previewTeams(lib *skillbook.Library, t PreviewTraining, seed int64) (SkillReplay, error) {
	if err := t.Validate(); err != nil {
		return SkillReplay{}, err
	}
	q := *t.Team
	state, err := getTraining(t.Snapshot)
	if err != nil {
		return SkillReplay{}, err
	}
	switch q.Action {
	case "start":
		if t.Snapshot != "" {
			return SkillReplay{}, fmt.Errorf("新对局需要重新布阵")
		}
		if err = validateTeam(q.Members); err != nil {
			return SkillReplay{}, err
		}
		state.Team = slices.Clone(q.Members)
		sort.Slice(state.Team, func(i, j int) bool { return state.Team[i].Pos < state.Team[j].Pos })
	case "next", "cast":
		if len(state.Team) == 0 || t.Snapshot == "" || len(q.Members) != 0 {
			return SkillReplay{}, fmt.Errorf("请先从阵容开始对战")
		}
	default:
		return SkillReplay{}, fmt.Errorf("无效的组队行动")
	}
	// Each branch reads the same pre-action state. Replaying never writes a comparison to the cache.
	initial := state
	fresh := func(skip teamSource) *teamArena {
		s := initial
		if t.Snapshot != "" {
			s = cloneTeamState(initial)
		}
		return newTeamArena(lib, s, seed, skip)
	}
	a := fresh(teamSource{})
	q, err = a.resolve(q)
	if err != nil {
		return SkillReplay{}, err
	}
	r := a.run(q, lib, true)
	if a.f.book != nil && a.f.book.runtime.Exhausted() {
		return SkillReplay{}, fmt.Errorf("技能施放或战斗事件超过单场预算")
	}
	for _, m := range a.members {
		for _, id := range m.ids {
			source := teamSource{m.u.pos, id}
			other := fresh(source)
			off := other.run(q, lib, false)
			if other.f.book != nil && other.f.book.runtime.Exhausted() {
				return SkillReplay{}, fmt.Errorf("技能施放或战斗事件超过单场预算")
			}
			tr := teamTrace{Owner: m.u.pos, Skill: id, Name: a.skillName(m.u, id), Events: m.logs[id]}
			for i, v := range r.Team.Members {
				j := off.Team.Members[i]
				x, y := damageRow(off.Statistics, v.Pos), damageRow(r.Statistics, v.Pos)
				stats := v.After != j.After
				changed := x.Damage != y.Damage || x.HPLoss != y.HPLoss
				if changed || stats && (q.Action == "start" || len(tr.Events) > 0 || v.After != v.Before && j.After == j.Before) {
					tr.Impacts = append(tr.Impacts, teamImpact{v.Pos, j.After, v.After, x.Damage, y.Damage, x.HPLoss, y.HPLoss})
				}
			}
			if len(tr.Events)+len(tr.Impacts) > 0 {
				r.Team.Traces = append(r.Team.Traces, tr)
			}
		}
	}
	return r, nil
}
func damageRow(s PreviewStatistics, pos int64) PreviewTarget {
	for _, r := range s.Rows {
		if r.Pos == pos {
			return r
		}
	}
	return PreviewTarget{}
}
func cloneTeamState(s trainingState) trainingState {
	s.Marks = slices.Clone(s.Marks)
	for i := range s.Marks {
		s.Marks[i].Mods = maps.Clone(s.Marks[i].Mods)
	}
	members := make(map[int64]*teamProgress, len(s.Participants))
	for p, v := range s.Participants {
		members[p] = &teamProgress{maps.Clone(v.Uses), maps.Clone(v.Last), v.Acted}
	}
	s.Participants = members
	return s
}
func (a *teamArena) resolve(q TeamAction) (TeamAction, error) {
	if q.Action == "start" {
		return q, nil
	}
	if a.result() != "" {
		return q, fmt.Errorf("对战已结束，请重新开战")
	}
	if q.Action == "next" {
		m := a.next()
		if m == nil {
			q.Action = "round"
			return q, nil
		}
		q.Action = "cast"
		q.Actor = m.u.pos
		q.Skill = m.u.pickSkill(a.state.Round, a.f.injured(m.u.ours))
		if q.Skill == 0 || skillTable[q.Skill].Type == "passive_skill" {
			q.Skill = 0
			for _, s := range a.moves(m) {
				if s.Ready {
					q.Skill = s.ID
					break
				}
			}
		}
		return q, nil
	}
	m := a.byPos[q.Actor]
	if m == nil || m.u.hp <= 0 || m.progress.Acted == a.state.Round {
		return q, fmt.Errorf("该英雄本回合无法出手")
	}
	for _, s := range a.moves(m) {
		if s.ID == q.Skill {
			if !s.Ready {
				return q, fmt.Errorf("%s", s.Reason)
			}
			return q, nil
		}
	}
	return q, fmt.Errorf("请选择出手英雄在该星级的主动技能或普攻")
}
func (a *teamArena) run(q TeamAction, lib *skillbook.Library, commit bool) SkillReplay {
	before := a.snapshotFighters()
	objects := make([]proto.Message, 0, len(before))
	for _, v := range before {
		group := 1
		if v.Pos > 9 {
			group = 2
		}
		objects = append(objects, proto.Message{"group": group, "pos": v.Pos, "object_type": 2, "object_bid": v.Hero, "star": v.Star, "lev": v.Level, "hp": v.After.HP, "hp_max": v.After.MaxHP, "object_name": v.Name, "extra_data": []proto.Message{}})
	}
	title := "战斗开始"
	switch q.Action {
	case "start":
		a.opening()
	case "round":
		a.nextRound()
		title = "进入下一回合"
	case "cast":
		m := a.byPos[q.Actor]
		a.use(m)
		title = a.skillName(m.u, q.Skill)
		if q.Skill == 0 || !a.castMember(m, q.Skill) {
			title = "跳过行动"
		}
		m.progress.Acted = a.state.Round
	}
	a.state.Step++
	a.dispatch(passiveEvent{kind: "hp"})
	for _, m := range a.members {
		a.as(m, func() { a.healthDefense() })
	}
	if a.f.book != nil {
		a.f.syncBook()
		a.f.pullBook()
	}
	rep := &TeamReport{Members: a.snapshotFighters(), Actor: q.Actor, Result: a.result(), Traces: []teamTrace{}}
	for i := range rep.Members {
		rep.Members[i].Before = before[i].Before
	}
	if next := a.next(); next != nil {
		rep.Next = next.u.pos
	}
	for i, p := range a.plays {
		p["order"] = i + 1
	}
	plays := fightRound{plays: nonNil(a.plays)}
	r := SkillReplay{Team: rep, SID: q.Skill, Name: title, RoundNumber: a.state.Round, Map: 10008, Opening: proto.Message{"combat_type": combatDrama, "objects": objects}, Round: roundStart(plays, a.state.Round-1, combatDrama), Actions: roundPlays(plays, a.state.Round-1, combatDrama), Statistics: previewStatistics(objects, a.plays, nil)}
	r.Statistics.castHits(objects, a.plays, q.Actor, q.Skill)
	if commit {
		r.Buffs = lib.BuffNames()
		if a.f.book == nil || !a.f.book.runtime.Exhausted() {
			r.Snapshot = a.persist()
		}
		r.StateHealth = a.state.Health
	}
	return r
}
