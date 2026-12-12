package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"slices"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
)

type PreviewTraining struct {
	Team         *TeamAction     `json:"team,omitempty"`
	Snapshot     string          `json:"snapshot,omitempty"`
	Event        string          `json:"event,omitempty"`
	Interactive  bool            `json:"interactive,omitempty"`
	HitPercent   int             `json:"hitPercent,omitempty"`
	TargetStatus string          `json:"targetStatus,omitempty"`
	EnemyDefense int64           `json:"enemyDefense,omitempty"`
	TargetCareer int64           `json:"targetCareer,omitempty"`
	AllyCamp     int64           `json:"allyCamp,omitempty"`
	Hero         int64           `json:"hero,omitempty"`
	Star         int             `json:"star,omitempty"`
	Passives     []int64         `json:"passives,omitempty"`
	CasterMaxHP  int64           `json:"casterMaxHp,omitempty"`
	TargetCount  int             `json:"targetCount"`
	Attribute    string          `json:"attribute"`
	Bonus        int64           `json:"bonus"`
	Health       map[int64]int64 `json:"health,omitempty"`
}

func (t PreviewTraining) Validate() error {
	if t.EnemyDefense < 0 || t.EnemyDefense > 5000 || !validatedEvent(t.Event) || len(t.Snapshot) > 32 || t.HitPercent < 0 || t.HitPercent > 200 || t.TargetCareer < 0 || t.TargetCareer > 5 || t.AllyCamp < 0 || (t.AllyCamp > 5 && t.AllyCamp != 7) || !slices.Contains([]string{"", "出血", "大出血", "迟缓", "魅惑", "空间撕裂", "黑暗印记", "缓伤", "年糕附着", "高压", "低压", "弹簧阻击", "灼烧"}, t.TargetStatus) {
		return fmt.Errorf("无效的训练场景")
	}
	if t.TargetCount < 0 || t.TargetCount > 9 || t.Bonus < 0 || t.Bonus > 1000 || len(t.Health) > 18 || len(t.Passives) > 10 || t.CasterMaxHP < 0 || t.CasterMaxHP > 1000000000 {
		return fmt.Errorf("训练人数须为 0 至 9，加成须为 0 至 1000%%")
	}
	switch t.Attribute {
	case "", "atk", "def", "speed":
	default:
		return fmt.Errorf("未知训练属性")
	}
	for pos, hp := range t.Health {
		if pos < 1 || pos > 18 || hp < 0 || hp > 1000000000 {
			return fmt.Errorf("训练生命值无效")
		}
	}
	return nil
}

type PreviewAttribute struct {
	Key    string `json:"key"`
	Before int64  `json:"before"`
	After  int64  `json:"after"`
}
type SkillReplay struct {
	Team        *TeamReport       `json:"team,omitempty"`
	Snapshot    string            `json:"snapshot,omitempty"`
	RoundNumber int               `json:"roundNumber"`
	StateHealth map[int64]int64   `json:"stateHealth,omitempty"`
	Caster      PreviewCaster     `json:"caster"`
	CasterAfter PreviewCaster     `json:"casterAfter"`
	Passives    []previewPassive  `json:"passives"`
	Opening     proto.Message     `json:"opening"`
	Round       proto.Message     `json:"round"`
	Actions     proto.Message     `json:"actions"`
	Map         int               `json:"map"`
	Targets     []int64           `json:"targets"`
	SID         int64             `json:"sid"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Attribute   PreviewAttribute  `json:"attribute"`
	Statistics  PreviewStatistics `json:"statistics"`
	Buffs       map[int64][]any   `json:"buffs"`
}

// ResponseJSON enforces the same output budget for public and admin training.
func (r SkillReplay) ResponseJSON() ([]byte, error) {
	data, err := json.Marshal(r)
	if err == nil && len(data) > 2<<20 {
		return nil, fmt.Errorf("训练战报超过 2 MiB，请减少目标或技能效果")
	}
	return data, err
}

// Damage includes the killing hit's overkill. HP loss counts only health removed
// by hits, even if the target is subsequently healed during the same cast.
type PreviewStatistics struct {
	HitPositions    []int64         `json:"hitPositions"`
	LivingOpponents int             `json:"livingOpponents"`
	TotalDamage     int64           `json:"totalDamage"`
	TotalHPLoss     int64           `json:"totalHpLoss"`
	TotalHealing    int64           `json:"totalHealing"`
	DamagedTargets  int             `json:"damagedTargets"`
	Rows            []PreviewTarget `json:"rows"`
}

type PreviewTarget struct {
	Pos        int64  `json:"pos"`
	Name       string `json:"name"`
	Before     int64  `json:"before"`
	After      int64  `json:"after"`
	MaxHP      int64  `json:"maxHP"`
	Damage     int64  `json:"damage"`
	HPLoss     int64  `json:"hpLoss"`
	Healing    int64  `json:"healing"`
	DamageHits int    `json:"damageHits"`
	HPCost     int64  `json:"hpCost,omitempty"`
	Exchanged  bool   `json:"exchanged,omitempty"`
	Misses     int    `json:"misses"`
	Selected   bool   `json:"selected"`
}

func previewStatistics(objects, plays []proto.Message, selected []int64) PreviewStatistics {
	stats := PreviewStatistics{Rows: []PreviewTarget{}}
	rows := make(map[int64]*PreviewTarget, len(objects))
	for _, o := range objects {
		pos, hp := o.Int("pos"), o.Int("hp")
		rows[pos] = &PreviewTarget{Pos: pos, Name: o.Str("object_name"), Before: hp, After: hp, MaxHP: o.Int("hp_max"), Selected: slices.Contains(selected, pos)}
	}
	for _, play := range plays {
		for _, effect := range play.Arr("effect_play") {
			row := rows[effect.Int("target")]
			if row == nil {
				continue
			}
			row.Selected = true
			if effect.Int("is_hit") == 0 {
				row.Misses++
				continue
			}
			next := max(int64(0), effect.Int("hp"))
			if effect.Int("hp_exchange") != 0 {
				row.Exchanged = true
				row.After = next
				continue
			}
			if effect.Int("hp_cap") != 0 {
				row.After = next
				continue
			}
			if effect.Int("hp_cost") != 0 {
				row.HPCost += max(int64(0), row.After-next)
			} else if next < row.After {
				lost := row.After - next
				row.HPLoss += lost
				row.Damage += lost + effect.Int("overkill")
				row.DamageHits++
			} else {
				row.Healing += next - row.After
			}
			row.After = next
		}
	}
	for _, o := range objects {
		row := rows[o.Int("pos")]
		if !row.Selected && o.Int("group") == 1 {
			continue
		}
		if row.Damage > 0 {
			stats.DamagedTargets++
		}
		stats.TotalDamage += row.Damage
		stats.TotalHPLoss += row.HPLoss
		stats.TotalHealing += row.Healing
		stats.Rows = append(stats.Rows, *row)
	}
	return stats
}

// Count distinct, living opponents actually hit by this cast. Shields count as a hit,
// while missed, allied, and already dead targets do not.
func (s *PreviewStatistics) castHits(objects, plays []proto.Message, actor, sid int64) {
	s.HitPositions = []int64{}
	enemies := map[int64]bool{}
	for _, o := range objects {
		pos := o.Int("pos")
		if (pos <= 9) != (actor <= 9) && o.Int("hp") > 0 {
			enemies[pos] = true
			s.LivingOpponents++
		}
	}
	for _, p := range plays {
		if p.Int("actor") != actor || p.Int("skill_bid") != sid && !(isPreviewAsura(p.Int("skill_bid")) || trainingVariants[p.Int("skill_bid")].Name != "") {
			continue
		}
		for _, e := range p.Arr("effect_play") {
			pos := e.Int("target")
			if enemies[pos] && e.Int("is_hit") != 0 && e.Int("hp_cost") == 0 && e.Int("hp_exchange") == 0 && (e.Int("actor") == 0 || e.Int("actor") == actor) && (e.Int("skill_bid_of_effect") == 0 || e.Int("skill_bid_of_effect") == p.Int("skill_bid")) && !slices.Contains(s.HitPositions, pos) {
				s.HitPositions = append(s.HitPositions, pos)
			}
		}
	}
	slices.Sort(s.HitPositions)
}

func PreviewSkill(lib *skillbook.Library, s skillbook.Skill, bid int64, count int, seed int64, training PreviewTraining) (SkillReplay, error) {
	slot := GameSkillSlot{BID: 151101, Hero: 10502, Star: 5, HeroName: partnerTable[10502].Name}
	if bid != 0 {
		var err error
		slot, err = SkillSlot(bid, s.Kind)
		if err != nil {
			return SkillReplay{}, err
		}
	} else if s.Kind == "normal" {
		slot.BID = 151001
	}
	return previewCast(lib, slot, &s, count, seed, training)
}

// PreviewGameSkill resolves the selected game skill independently of a draft.
// The in-game hero page sees the same publication as new battles.
func PreviewGameSkill(lib *skillbook.Library, bid int64, usePublished bool, count int, seed int64, training PreviewTraining) (SkillReplay, error) {
	slot, err := FindGameSkill(bid)
	if anchor, ok := variantAnchor(bid); ok {
		slot, err = anchor, nil
		v := trainingVariants[bid]
		slot.BID, slot.Name, slot.Description = bid, v.Name, v.Description
		slot.First, slot.Cooldown, slot.Side = max(1, v.FireCD), v.CD, v.Side
		slot.Native, slot.StatusNames = nativeDefaults(bid, v), nil
	}
	if err != nil {
		return SkillReplay{}, err
	}
	var s *skillbook.Skill
	if !usePublished && training.Team != nil && lib.Bindings[bid] != "" {
		lib = lib.RestoreSlot(bid)
	}
	if usePublished {
		s = lib.Find(lib.Bindings[bid])
	}
	return previewCast(lib, slot, s, count, seed, training)
}

func previewCast(lib *skillbook.Library, slot GameSkillSlot, s *skillbook.Skill, count int, seed int64, training PreviewTraining) (SkillReplay, error) {
	if training.Team != nil {
		return previewTeams(lib, training, seed)
	}
	return runTraining(func(t PreviewTraining, skip int64) (SkillReplay, error) {
		return previewOnce(lib, slot, s, count, seed, t, skip)
	}, training)
}
func previewOnce(lib *skillbook.Library, slot GameSkillSlot, s *skillbook.Skill, count int, seed int64, training PreviewTraining, skip int64) (SkillReplay, error) {
	if count < 0 || count > 9 {
		return SkillReplay{}, fmt.Errorf("目标数量须为 0 至 9")
	}
	// A training target lives through a typical cast, with a visible change on a phone-sized HP bar.
	const trainingHP int64 = 5000
	if err := training.Validate(); err != nil {
		return SkillReplay{}, err
	}
	passiveIDs, err := training.heroSkills(&slot)
	if err != nil {
		return SkillReplay{}, err
	}
	state, err := getTraining(training.Snapshot)
	if err != nil {
		return SkillReplay{}, err
	}
	if len(state.Team) != 0 {
		return SkillReplay{}, fmt.Errorf("请选择组队试战战场")
	}
	if state.Hero != 0 && (state.Hero != slot.Hero || state.Star != slot.Star) {
		return SkillReplay{}, fmt.Errorf("战场与所选英雄星级不一致")
	}
	state.Hero, state.Star = slot.Hero, slot.Star
	if skip != 0 {
		passiveIDs = slices.DeleteFunc(passiveIDs, func(id int64) bool { return id == skip })
	}
	state.prune(passiveIDs)
	if state.Health != nil {
		h := maps.Clone(state.Health)
		maps.Copy(h, training.Health)
		training.Health = h
		if training.CasterMaxHP == 0 {
			training.CasterMaxHP = state.MaxHP
		}
	}
	rule := nativeSkill(lib, slot.BID)
	if v, ok := trainingVariants[slot.BID]; ok {
		rule = v
		if tuning, ok := lib.Native[slot.BID]; ok {
			rule = applyNative(rule, tuning)
		}
	}
	_, nativeTuned := lib.Native[slot.BID]
	if training.TargetCount > 0 && (s != nil || !nativeTuned && !purgatorySlash(slot.BID)) {
		if s != nil {
			edited := *s
			edited.Targets = slices.Clone(s.Targets)
			for i, g := range edited.Targets {
				if g.Side == "enemy" && g.From == "" && g.TakePercent == 0 {
					edited.Targets[i].Take = skillbook.Take(training.TargetCount)
				}
			}
			s = &edited
		} else if rule.Side == 1 {
			rule.N = training.TargetCount
			if rule.How == "all" || rule.How == "front_middle" {
				rule.How = "front"
			}
		}
	}
	ally, revive, heal := rule.Side == 2, false, rule.Heal > 0
	if s != nil {
		ally = slices.ContainsFunc(s.Targets, func(g skillbook.Group) bool { return g.Side == "ally" })
		revive = slices.ContainsFunc(s.Targets, func(g skillbook.Group) bool { return g.Filter.Dead })
		heal = slices.ContainsFunc(s.Effects, func(e skillbook.Effect) bool { return e.Kind == "heal" })
	}
	f := &fightSim{rng: rand.New(rand.NewSource(seed + int64(state.Step)*15485863)), round: state.Round, realDamage: true, trainingPreview: true, teamSize: 1}
	var objects []proto.Message
	attr := PreviewAttribute{Key: training.Attribute}
	if attr.Key == "" {
		attr.Key = "atk"
	}
	add := func(pos int64, friend bool, hero int64, star int, sids []int64, hp int64, name string) {
		group, typ := 2, 3
		if friend {
			group = 1
		}
		if len(sids) > 0 {
			typ = 2
		}
		if previous, ok := training.Health[pos]; ok {
			hp = min(previous, trainingHP)
			if capacity := state.MaxByPos[pos]; capacity > 0 && pos != 4 && previous > 0 {
				hp = max(1, trainingHP-(capacity-previous))
			}
		}
		unit := fightUnit{publication: lib, pos: pos, hp: hp, maxHP: trainingHP, atk: 1000, def: 15, speed: 100, ours: friend, career: int64(partnerTable[hero].Type), skills: sids, lastCast: map[int64]int{}}
		if len(sids) > 0 {
			stat := &unit.atk
			switch attr.Key {
			case "def":
				stat = &unit.def
			case "speed":
				stat = &unit.speed
			}
			attr.Before = *stat
			*stat = *stat * (100 + training.Bonus) / 100
			attr.After = *stat
		}
		unit.camp = int64(partnerTable[hero].Camp)
		if friend && len(sids) == 0 {
			unit.camp = training.AllyCamp
			if unit.camp == 0 {
				unit.camp = int64(partnerTable[slot.Hero].Camp)
			}
			unit.career = 3
		}
		if !friend && training.Interactive {
			unit.def = training.EnemyDefense
		}
		if !friend && training.TargetCareer > 0 {
			unit.career = training.TargetCareer
		}
		f.units = append(f.units, unit)
		objects = append(objects, proto.Message{"group": group, "pos": pos, "object_type": typ, "object_bid": hero, "star": star, "lev": 50, "hp": hp, "hp_max": trainingHP, "object_name": name, "extra_data": []proto.Message{}})
	}
	selfDeathDemo := s != nil && s.Kind == "passive" && s.Trigger != nil && s.Trigger.On == "onDeath" && s.Trigger.Who == "self" &&
		!training.Interactive && training.Snapshot == "" && (training.Event == "" || training.Event == "cast")
	casterHP := trainingHP
	if heal {
		casterHP = trainingHP * 7 / 10
	}
	if selfDeathDemo {
		casterHP = 0
	}
	add(4, true, slot.Hero, slot.Star, []int64{slot.BID}, casterHP, slot.HeroName)
	for i := 0; i < count; i++ {
		add(int64(i+10), false, 101011, 1, nil, trainingHP, "敌方木桩")
	}
	if ally || training.Interactive || training.Event != "" {
		remaining := count - 1
		if !ally {
			remaining = 2
		}
		if revive {
			remaining = count
		}
		for i := 1; remaining > 0 && i <= 9; i++ {
			if i == 4 {
				continue
			}
			hp := trainingHP * 7 / 10
			if revive {
				hp = 0
			}
			add(int64(i), true, 101011, 1, nil, hp, "友方木桩")
			remaining--
		}
	}
	var plays []proto.Message
	targets := []int64{}
	name, descr := slot.Name, slot.Description
	if nativeTuned {
		descr = nativeDescription(slot.BID, lib.Native[slot.BID])
	}
	b := &trainingBattle{f: f, targetArmor: training.Interactive, checks: map[int64][]passiveLog{}, defenseK: lib.Config.Rules.DefenseK, state: state, ids: passiveIDs, seed: seed, logs: map[int64][]passiveLog{}, rolls: map[int64]*rand.Rand{}, current: slot.BID, castTargets: map[int64]bool{}}
	f.preview = b
	passives := f.prepareTraining(lib, slot, s, passiveIDs, training)
	b.baseMax = map[int64]int64{}
	for i := range f.units {
		v := &f.units[i]
		b.baseMax[v.pos] = v.maxHP
		if f.book != nil {
			b.baseMax[v.pos] = f.book.baseHP[i]
		}
	}
	b.restore(training)
	for i := range objects {
		objects[i]["hp"], objects[i]["hp_max"] = f.units[i].hp, f.units[i].maxHP
	}
	caster := casterValues(&f.units[0])
	b.equip()
	b.healthDefense()
	if (training.Event == "" || training.Event == "cast") && f.units[0].hp > 0 && f.units[0].previewMods["held"] == 0 {
		b.dispatch(passiveEvent{kind: "beforeAct", target: &f.units[0], skill: slot.BID})
		if f.book != nil {
			f.syncBook()
			b.plays = append(b.plays, f.bookPlays(f.book.runtime.Before(0))...)
		}
	}
	if training.Event != "" && training.Event != "cast" {
		if training.Event != "equip" {
			b.trainingAction(training)
		}
		name = map[string]string{"equip": "切换被动", "round": "推进回合", "incoming": "敌方攻击", "allyHit": "友方受击", "allyAct": "友方行动", "allyCrit": "友方暴击", "allyControl": "友方受控", "controlSelf": "自身受控", "allySpeed": "友方加速", "allyDebuff": "我方中毒", "enemyBuff": "敌方获得增益", "enemyAct": "敌方施法", "selfDot": "我方持续伤害", "foeDot": "敌方出血", "healAlly": "我方施放治疗", "heroCrit": "我方打出暴击"}[training.Event]
	} else if f.units[0].previewMods["held"] > 0 || (slot.Kind == "passive" && training.Interactive) {
	} else if s != nil {
		name, descr = s.Name, lib.Describe(*s).Text
		if (f.units[0].hp > 0 || selfDeathDemo) && (count > 0 || !slices.ContainsFunc(s.Targets, func(g skillbook.Group) bool { return g.Side == "enemy" || g.Side == "attacker" || g.Side == "victim" })) {
			enemy := 0
			if count > 0 {
				enemy = 1
			}
			events := f.book.runtime.Demonstrate(0, enemy, s)
			plays = appendBookPlays(nil, f.bookPlays(events))
			for _, e := range events {
				if e.Type == "cast" {
					for _, idx := range e.Hits {
						targets = append(targets, f.units[idx].pos)
					}
					break
				}
			}
		}
	} else if f.units[0].hp > 0 {
		effective, updated := b.attackRule(slot.BID, rule, training.TargetCount)
		rule = updated
		if isPreviewAsura(effective) {
			if cast := previewAsura(f, effective, training.TargetCount); cast != nil {
				plays = []proto.Message{cast}
			}
		} else if effective/10 == 53930 {
			if cast := b.odenAttack(effective, rule); cast != nil {
				plays = []proto.Message{cast}
			}
		} else if slot.Kind == "passive" {
			// Native passives are dispatched by their battle events.
		} else if p := f.castNativeSkill(&f.units[0], effective, rule, 1, f.alive(false), f.alive(true), false); p != nil {
			plays = []proto.Message{p}
			if f.book != nil {
				plays = appendBookPlays(plays, f.authoredReactions(&f.units[0], p))
			}
		}
		for _, p := range plays {
			for _, e := range p.Arr("effect_play") {
				pos := e.Int("target")
				if e.Int("hp_cost") != 0 {
					continue
				}
				if !slices.Contains(targets, pos) {
					targets = append(targets, pos)
				}
			}
		}
	}
	if training.Event == "" || training.Event == "cast" {
		for len(plays) > 0 {
			b.plays = append(b.plays, plays...)
			b.consumeCast(plays, slot.BID)
			next := f.nextPursuit(&f.units[0], plays[0], len(b.plays)+1)
			if next == nil {
				break
			}
			plays = []proto.Message{next}
			if f.book != nil {
				plays = appendBookPlays(plays, f.authoredReactions(&f.units[0], next))
			}
		}
		if f.book != nil && len(plays) > 0 {
			f.syncBook()
			b.plays = append(b.plays, f.bookPlays(f.book.runtime.After(0))...)
		}
	}
	b.healthDefense()
	plays = b.plays
	for i, p := range plays {
		p["order"] = i + 1
		for _, e := range p.Arr("effect_play") {
			if pos := e.Int("target"); e.Int("hp_cost") == 0 && pos > 0 && !slices.Contains(targets, pos) {
				targets = append(targets, pos)
			}
		}
	}
	for i, o := range objects {
		o["hp_max"] = max(o.Int("hp_max"), f.units[i].maxHP)
	}
	if training.Event != "equip" {
		b.state.Step++
	}
	f.syncBook()
	if f.book != nil {
		if f.book.runtime.Exhausted() {
			return SkillReplay{}, fmt.Errorf("技能施放或战斗事件超过单场预算")
		}
		f.pullBook()
	}
	token := ""
	if skip == 0 && (training.Interactive || training.Event != "" || training.Snapshot != "") {
		token = b.persist()
	}
	for i := range passives {
		p := &passives[i]
		p.Events = b.logs[p.BID]
		p.Checks = b.checks[p.BID]
	}
	stats := previewStatistics(objects, plays, targets)
	stats.castHits(objects, plays, f.units[0].pos, slot.BID)
	round := fightRound{plays: nonNil(plays)}
	return SkillReplay{Snapshot: token, StateHealth: b.state.Health, RoundNumber: b.state.Round, Opening: proto.Message{"combat_type": combatDrama, "objects": objects}, Round: roundStart(round, b.state.Round-1, combatDrama), Actions: roundPlays(round, b.state.Round-1, combatDrama), Map: 10008, Targets: targets, SID: slot.BID, Name: name, Description: descr, Buffs: lib.BuffNames(), Attribute: attr, Statistics: stats, Caster: caster, CasterAfter: casterValues(&f.units[0]), Passives: passives}, nil
}

// The hero catalogue offers Zoro's transformed cast as five extra ranks outside the
// partner-star table. These HP costs, split multipliers and effect IDs are the
// 541311–541315 rows in the original skill data. Training starts without limit points.
func isPreviewAsura(bid int64) bool { return bid >= 541311 && bid <= 541315 }
func previewAsura(f *fightSim, bid int64, take int) proto.Message {
	rank := bid - 541311
	foes := f.alive(!f.preview.owner().ours)
	if take > 0 && len(foes) > take {
		foes = foes[:take]
	}
	if len(foes) == 0 {
		return nil
	}
	actor := f.preview.owner()
	hpPct := [5]int64{25, 33, 40, 40, 40}
	multiplier := [5]int64{300, 375, 450, 500, 600}
	cost := min(actor.hp, actor.maxHP*hpPct[rank]/100)
	perTarget := min(4*atkOf(actor), cost*multiplier[rank]/(100*int64(len(foes))))
	var effects []proto.Message
	for _, target := range foes {
		rolled := perTarget * (100 + f.targetBonus(target, target.hp, target.maxHP, false)) / 100
		dmg := min(target.hp, rolled)
		target.loseHP(actor, dmg)
		e := roundStatusEffect(target, len(effects)+1, -dmg, nil)
		if rolled > dmg {
			e["overkill"] = rolled - dmg
		}
		e["actor"], e["effect_bid"], e["skill_bid_of_effect"] = actor.pos, 5413104+rank, bid
		effects = append(effects, e)
	}
	actor.loseHP(nil, cost)
	e := roundStatusEffect(actor, len(effects)+1, -cost, nil)
	e["actor"], e["effect_bid"], e["skill_bid_of_effect"], e["hp_cost"] = actor.pos, 5413011+rank, bid, 1
	effects = append(effects, e)
	return proto.Message{"order": 1, "actor": actor.pos, "target": foes[0].pos, "skill_bid": bid, "effect_play": effects}
}
