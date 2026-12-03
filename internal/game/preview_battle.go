package game

import (
	"2droundserver/internal/proto"
	"fmt"
	"slices"
	"strings"
)

func defenseOf(u *fightUnit) int64 {
	if u.bookStats != nil {
		return u.bookStats["def"]
	}
	permille := 1000 + (sumPct(u, "def_up")-sumPct(u, "def_down"))*10 + u.previewMods["def"]*10 + u.previewMods["~def"]
	if u.previewMods != nil {
		for _, m := range u.buffs {
			if m.remain > 0 && m.kind != "def_up" && m.kind != "def_down" {
				mods := statusMods(trainingStatuses[m.bid].Text)
				permille += mods["def"]*10 + mods["~def"]
			}
		}
	}
	return u.def * max(0, permille) / 1000
}
func (b *trainingBattle) hitCrit(t *fightUnit, normal bool) int64 {
	var extra int64
	for _, id := range b.ids {
		if b.owner().boundSkill(id) != nil {
			continue
		}
		c := passiveCast{trainingBattle: b, id: id, u: b.owner(), row: skillTable[id]}
		var n int64
		switch id / 10 {
		case 24440, 51240:
			if b.bleeding(t) {
				n = c.num(`(?:提升自身|暴击率提升)(\d+)%`, 0)
			}
		case 50340:
			if c.firstAlly() {
				n = c.num(`和(\d+)%暴击率`, 0)
			}
		case 75420:
			if t.hp*100 < t.maxHP*c.num(`对生命低于(\d+)%`, 0) {
				n = c.pct(-1)
			}
		}
		if n != 0 {
			b.log(id, "before", t, "本次暴击率 +%d%%", n)
			extra += n
		}
	}
	return extra
}
func (b *trainingBattle) bleeding(t *fightUnit) bool {
	return b.countMark(t, "出血", "大出血", "灼烧", "烈焰灼烧") > 0
}
func (b *trainingBattle) bonus(t *fightUnit, hp, maximum int64, normal bool) int64 {
	var total int64
	for _, id := range b.ids {
		u := b.owner()
		if u.boundSkill(id) != nil {
			continue
		}
		c := passiveCast{trainingBattle: b, id: id, row: skillTable[id], u: u}
		var p int64
		switch id / 10 {
		case 15140, 27030:
			if b.countMark(t, "迟缓", "速度降低") > 0 || hasStatusGroup(t, 230) {
				p = c.pct(-1)
			}
		case 22440, 24440, 50640:
			if b.bleeding(t) {
				p = c.pct(0)
			}
		case 50340:
			if c.firstAlly() {
				p = c.pct(0)
			}
		case 50440:
			if b.countMark(t, "影子缠绕") >= 3 {
				p = c.num(`受到的伤害增加(\d+)%`, 0)
			}
		case 52140:
			p = min(c.num(`最多可提升(\d+)%`, 0), int64(b.countMark(t, "缓伤"))*c.num(`将提升(\d+)%`, 0))
		case 53940:
			if skillTable[b.current].Name == "桃源白泷" {
				p = int64(b.countMark(u, "天羽羽斩")) * c.num(`提高(\d+)%的物理`, 0)
			}
		case 73240:
			if b.countMark(t, "黑暗印记") > 0 {
				p = c.pct(0)
			}
		case 76100, 76200, 76300, 76400:
			if t.career == map[int64]int64{76100: 2, 76200: 3, 76300: 4, 76400: 5}[id/10] {
				p = c.pct(0)
			}
		case 78140:
			if t.career == 2 {
				p = c.pct(0)
			}
		}
		if p != 0 {
			b.log(id, "before", t, "满足伤害条件 · 伤害 %+d%%", p)
			total += p
		}
	}
	return total
}
func (b *trainingBattle) restore(t PreviewTraining) {
	b.refreshMods()
	for _, sv := range b.state.Native {
		u, c := b.unit(sv.Pos), b.unit(sv.Caster)
		if u == nil || c == nil {
			continue
		}
		u.buffs = append(u.buffs, &activeBuff{id: sv.ID, bid: sv.Bid, kind: sv.Kind, pct: sv.Pct, remain: sv.Remain, firstSpeedRound: sv.First, speedFlat: sv.Flat, casterAtk: sv.Atk, caster: c, casterMaxHP: sv.HP, base: sv.Base, negative: sv.Negative, keep: sv.Keep})
		b.f.nextBuff = max(b.f.nextBuff, sv.ID)
	}
	if t.TargetStatus != "" {
		for _, u := range b.f.alive(false) {
			b.state.Marks = append(b.state.Marks, trainingMark{Pos: u.pos, Name: t.TargetStatus, Stacks: 1, Polarity: "negative", Base: "fixture"})
		}
	}
	b.f.syncBook()
	if b.f.book != nil {
		b.f.pullBook()
	}
}
func (b *trainingBattle) persist() string {
	s := &b.state
	s.Native = nil
	s.Enabled = slices.Clone(b.ids)
	s.Marks = slices.DeleteFunc(s.Marks, func(m trainingMark) bool { return m.Base == "fixture" })
	s.Health = map[int64]int64{}
	s.MaxByPos = map[int64]int64{}
	s.MaxHP = b.owner().maxHP
	for i := range b.f.units {
		u := &b.f.units[i]
		s.Health[u.pos] = u.hp
		s.MaxByPos[u.pos] = u.maxHP
		for _, v := range u.buffs {
			if v.caster != nil && v.remain > 0 {
				s.Native = append(s.Native, trainingBuff{u.pos, v.caster.pos, v.bid, v.id, v.pct, v.casterAtk, v.casterMaxHP, v.speedFlat, v.kind, v.base, v.remain, v.firstSpeedRound, v.negative, v.keep})
			}
		}
	}
	if b.f.book != nil {
		s.Book = b.f.book.runtime.TrainingState()
	} else {
		s.Book = nil
	}
	return saveTraining(*s)
}
func (b *trainingBattle) equip() {
	u := b.owner()
	for _, id := range b.ids {
		if slices.Contains(b.state.Enabled, id) || u.hp == 0 {
			continue
		}
		c := passiveCast{trainingBattle: b, id: id, row: skillTable[id], u: u}
		if len(c.row.PassiveStats) > 0 && u.boundSkill(id) == nil {
			b.log(id, "apply", u, "常驻属性生效")
		}
		if b.state.Step != 0 || u.boundSkill(id) != nil {
			continue
		}
		c.kind = "start"
		c.opening()
	}
	for _, id := range b.ids {
		if b.state.Step == 0 && !slices.Contains(b.state.Enabled, id) && u.hp > 0 && u.boundSkill(id) == nil {
			c := passiveCast{trainingBattle: b, id: id, row: skillTable[id], u: u}
			c.kind = "round"
			c.roundStart()
		}
	}
	if b.f.book != nil {
		b.f.syncBook()
		if len(b.state.Book) > 0 {
			b.f.book.runtime.RestoreTrainingState(b.state.Book)
		} else if b.state.Step == 0 {
			b.plays = append(b.plays, b.f.bookPlays(b.f.book.runtime.StartRound(1))...)
		}
		b.f.pullBook()
	}
	b.dispatch(passiveEvent{kind: "hp", target: u})
}
func (b *trainingBattle) reinforceEncouragement(sid int64, target *fightUnit) {
	if sid/10 != 21630 {
		return
	}
	u := b.owner()
	for _, id := range b.ids {
		if id/10 == 21640 && u.boundSkill(id) == nil {
			c := passiveCast{trainingBattle: b, id: id, u: u, row: skillTable[id], passiveEvent: passiveEvent{kind: "after"}}
			c.mod(target, "crit_up", c.pct(0), 2, 1)
		}
	}
}

func (b *trainingBattle) springBacklash(target *fightUnit, damage int64) {
	u := b.owner()
	c := passiveCast{trainingBattle: b, u: u, passiveEvent: passiveEvent{kind: "enemyAct"}}
	for _, id := range b.ids {
		if id/10 == 24340 && u.boundSkill(id) == nil {
			c.id, c.row = id, skillTable[id]
			damage = damage * (100 + c.pct(0)) / 100
			break
		}
	}
	c.damage(target, damage)
}

func (b *trainingBattle) consumeCast(plays []proto.Message, sid int64) {
	u := b.owner()
	var damage int64
	any := false
	for _, p := range plays {
		if p.Int("actor") != u.pos {
			continue
		}
		any = true
		for _, e := range p.Arr("effect_play") {
			t := b.unit(e.Int("target"))
			if t == nil || e.Int("is_hit") == 0 || e.Int("hp_cost") != 0 {
				continue
			}
			v := -e.Int("hp_changed") + e.Int("overkill")
			evt := passiveEvent{target: t, skill: sid, normal: skillTable[sid].Normal == 1, amount: v, crit: e.Int("is_crit") != 0}
			if t.ours {
				b.reinforceEncouragement(sid, t)
				if v < 0 {
					evt.kind = "heal"
					evt.amount = -v
					b.dispatch(evt)
				}
				continue
			}
			b.castTargets[t.pos] = true
			if v > 0 {
				damage += v
				evt.kind = "hit"
				b.dispatch(evt)
				if evt.crit {
					evt.kind = "crit"
					b.dispatch(evt)
				}
			}
			if e.Int("is_dead") != 0 {
				evt.kind = "death"
				b.dispatch(evt)
			}
		}
	}
	if any {
		if skillTable[sid].Name == "肌肉松弛剂" {
			b.state.Uses["肌肉松弛剂"] = 1
		}
		b.dispatch(passiveEvent{kind: "after", skill: sid, normal: skillTable[sid].Normal == 1, amount: damage})
		b.dispatch(passiveEvent{kind: "hp", target: u})
	}
}
func (b *trainingBattle) nextRound() {
	u := b.owner()
	b.dispatch(passiveEvent{kind: "end", target: u})
	if b.f.book != nil {
		b.f.syncBook()
		b.plays = append(b.plays, b.f.bookPlays(b.f.book.runtime.EndRound())...)
	}
	if b.arena != nil {
		for _, m := range b.arena.members {
			b.arena.as(m, b.tickPainPool)
		}
	} else {
		b.tickPainPool()
	}
	b.state.Round++
	b.f.round = b.state.Round
	previous := slices.Clone(b.state.Marks)
	for _, m := range previous {
		t := b.unit(m.Pos)
		if t == nil || t.hp == 0 || m.Tick == 0 || m.Base == "delayed" && m.End != b.state.Round {
			continue
		}
		apply := func() {
			c := passiveCast{trainingBattle: b, id: m.Source, row: skillTable[m.Source], u: b.owner(), passiveEvent: passiveEvent{kind: "tick"}}
			if m.Tick < 0 {
				c.heal(t, -m.Tick*int64(m.Stacks), false)
				return
			}
			d := m.Tick * int64(m.Stacks)
			d = b.dotAmount(t, m.Name, d)
			c.damage(t, d)
			if b.arena != nil || !t.ours {
				b.dispatch(passiveEvent{kind: "dot", target: t, amount: d})
			}
		}
		if b.arena != nil {
			b.arena.as(b.arena.byPos[m.Owner], apply)
		} else {
			apply()
		}
	}
	b.state.Marks = slices.DeleteFunc(b.state.Marks, func(m trainingMark) bool {
		if m.End > 0 && m.End <= b.state.Round {
			if t := b.unit(m.Pos); t != nil {
				b.markLogAt(m, "tick", t, "%s 到期", m.Name)
			}
			return true
		}
		return false
	})
	b.refreshMods()
	b.tickNative()
	if b.f.book != nil {
		b.f.syncBook()
		b.plays = append(b.plays, b.f.bookPlays(b.f.book.runtime.StartRound(b.state.Round))...)
	}
	b.dispatch(passiveEvent{kind: "round", target: u})
	b.dispatch(passiveEvent{kind: "hp", target: u})
}
func (b *trainingBattle) trainingAction(t PreviewTraining) {
	u := b.owner()
	foes := b.f.alive(false)
	if t.Event == "round" {
		b.nextRound()
		return
	}
	if len(foes) == 0 {
		return
	}
	enemy := foes[0]
	if t.Event == "selfDot" || t.Event == "foeDot" {
		victim, source := u, enemy
		if t.Event == "foeDot" {
			victim, source = enemy, u
		}
		if victim.hp == 0 {
			return
		}
		pct := t.HitPercent
		if pct == 0 {
			pct = 10
		}
		d := victim.maxHP * int64(pct) / 100
		name := "中毒"
		if !victim.ours {
			name = "出血"
		}
		d = b.dotAmount(victim, name, d)
		c := passiveCast{trainingBattle: b, u: source, passiveEvent: passiveEvent{kind: "tick"}}
		c.damage(victim, d)
		if !victim.ours {
			b.dispatch(passiveEvent{kind: "dot", target: victim, amount: d})
		}
		b.dispatch(passiveEvent{kind: "hp", target: u})
		return
	}
	if t.Event == "healAlly" {
		team := b.f.alive(true)
		if len(team) == 0 {
			return
		}
		target := team[0]
		for _, v := range team {
			if v.hp*target.maxHP < target.hp*v.maxHP {
				target = v
			}
		}
		old := target.hp
		c := passiveCast{trainingBattle: b, u: u}
		c.heal(target, atkOf(u), false)
		if amount := target.hp - old; amount > 0 {
			b.dispatch(passiveEvent{kind: "heal", target: target, amount: amount})
		}
		return
	}
	if t.Event == "heroCrit" {
		enemy := foes[0]
		c := passiveCast{trainingBattle: b, u: u}
		d := atkOf(u) * critRatioOf(u) / 1000
		c.damage(enemy, d)
		b.dispatch(passiveEvent{kind: "crit", target: enemy, amount: d, crit: true})
		return
	}
	if t.Event == "enemyBuff" || t.Event == "allyDebuff" || t.Event == "allySpeed" {
		c := passiveCast{trainingBattle: b, u: u, passiveEvent: passiveEvent{kind: "apply"}}
		switch t.Event {
		case "enemyBuff":
			c.mark(enemy, "木桩攻击提升", 2, 1, map[string]int64{"atk_up": 10})
		case "allyDebuff":
			for _, a := range b.f.alive(true) {
				c.dotMark(a, "中毒", u.maxHP/20, 2)
			}
		case "allySpeed":
			for _, a := range b.f.alive(true) {
				if a != u {
					c.mark(a, "木桩速度提升", 2, 1, map[string]int64{"speed_up": 10})
				}
			}
			b.dispatch(passiveEvent{kind: "allySpeed", target: u})
		}
		return
	}
	if t.Event == "enemyAct" {
		b.dispatch(passiveEvent{kind: "enemyAct", target: enemy})
		if b.countMark(enemy, "弹簧阻击", "法术反噬") > 0 {
			b.springBacklash(enemy, atkOf(u)/5)
		}
		return
	}
	if t.Event == "incoming" && b.f.book != nil {
		b.f.syncBook()
		b.plays = append(b.plays, b.f.bookPlays(b.f.book.runtime.Before(enemy.bookIndex))...)
	}
	if t.Event == "incoming" {
		b.dispatch(passiveEvent{kind: "enemyAct", target: enemy})
		if enemy.hp > 0 && u.hp > 0 {
			b.incoming(enemy, u, t.HitPercent)
			if b.f.book != nil {
				b.f.syncBook()
				b.plays = append(b.plays, b.f.bookPlays(b.f.book.runtime.After(enemy.bookIndex))...)
			}
		}
		return
	}
	var ally *fightUnit
	for _, v := range b.f.alive(true) {
		if v != u {
			ally = v
			break
		}
	}
	if t.Event == "controlSelf" {
		ally = u
	}
	if ally == nil {
		return
	}
	if t.Event == "allyHit" {
		b.incoming(enemy, ally, t.HitPercent)
		return
	}
	if t.Event == "controlSelf" || t.Event == "allyControl" {
		if ally.previewMods["ward"] == 0 && ally.previewMods["debuffWard"] == 0 {
			c := passiveCast{trainingBattle: b, u: enemy, passiveEvent: passiveEvent{kind: "control"}}
			c.status(ally, "眩晕", 1)
			b.dispatch(passiveEvent{kind: "control", target: ally})
		}
		return
	}
	d := atkOf(ally)
	crit := t.Event == "allyCrit"
	if crit {
		d = d * 3 / 2
	}
	c := passiveCast{trainingBattle: b, u: ally, passiveEvent: passiveEvent{kind: "allyAct"}}
	c.damage(enemy, d)
	b.dispatch(passiveEvent{kind: "allyAct", target: enemy, amount: d})
	if crit {
		b.dispatch(passiveEvent{kind: "crit", target: enemy, amount: d, crit: true})
	}
}
func (b *trainingBattle) incoming(enemy, t *fightUnit, percent int) {
	u := b.owner()
	if percent == 0 {
		percent = 30
	}
	base := t.maxHP * int64(percent) / 100
	d := base * atkOf(enemy) / 1000
	effectiveDef := b.defenseAgainst(t)
	if b.defenseK > 0 {
		d = d * b.defenseK / (b.defenseK + effectiveDef)
	}
	d, reflectAmt, reflectID := b.defensiveRules(enemy, t, d)
	d = d * takenPct(t) / 100 * max(0, 100-t.previewMods["physical"]) / 100
	if t.previewMods["immune"] > 0 || t.previewMods["dodge"] > 0 && b.random(0).Int63n(100) < t.previewMods["dodge"] {
		d = 0
	}
	d = b.absorb(t, d)
	if b.f.book != nil {
		d = b.f.book.runtime.Absorb(t.bookIndex, d)
	}
	if b.countMark(t, "无惧死神") > 0 {
		d = min(d, max(0, t.hp-1))
	}
	lost := min(t.hp, d)
	t.loseHP(enemy, lost)
	c := passiveCast{trainingBattle: b, u: enemy, passiveEvent: passiveEvent{kind: "attacked", target: t}}
	c.effects(enemy, t, -lost, d-lost)
	if b.f.book != nil {
		b.f.syncBook()
		b.plays = append(b.plays, b.f.bookPlays(b.f.book.runtime.NativeHit(enemy.bookIndex, t.bookIndex, false, t.hp == 0))...)
	}
	for _, m := range b.state.Marks {
		if m.Pos == t.pos && m.Mods["reflect"] > 0 && d > 0 {
			c.id = m.Source
			c.u = u
			c.damage(enemy, d*m.Mods["reflect"]*int64(m.Stacks)/100)
		}
	}
	if reflectAmt > 0 {
		c.id = reflectID
		c.u = u
		c.damage(enemy, reflectAmt)
	}
	if d > 0 {
		b.dispatch(passiveEvent{kind: "allyHit", target: t, amount: d})
		if t == u {
			b.dispatch(passiveEvent{kind: "attacked", target: enemy, amount: d})
		}
	}
	if t.hp == 0 {
		b.dispatch(passiveEvent{kind: "death", target: t})
	} else {
		b.dispatch(passiveEvent{kind: "hp", target: t})
	}
}
func validatedEvent(s string) bool {
	return slices.Contains([]string{"", "cast", "equip", "round", "incoming", "allyHit", "allyCrit", "allyAct", "allyControl", "controlSelf", "allySpeed", "allyDebuff", "enemyBuff", "enemyAct", "selfDot", "foeDot", "healAlly", "heroCrit"}, s)
}
func trainingSideDamage(report SkillReplay, enemy bool) int64 {
	var n int64
	for _, r := range report.Statistics.Rows {
		if (r.Pos >= 10) == enemy {
			n += r.Damage
		}
	}
	return n
}
func runTraining(libRun func(PreviewTraining, int64) (SkillReplay, error), t PreviewTraining) (SkillReplay, error) {
	r, err := libRun(t, 0)
	if err != nil {
		return r, err
	}
	for i := range r.Passives {
		p := &r.Passives[i]
		without, err := libRun(t, p.BID)
		if err != nil {
			return SkillReplay{}, err
		}
		p.DamageWith, p.DamageWithout = trainingSideDamage(r, true), trainingSideDamage(without, true)
		p.TakenWith, p.TakenWithout = trainingSideDamage(r, false), trainingSideDamage(without, false)
		for _, v := range r.Statistics.Rows {
			if v.Pos <= 9 {
				p.HPLossWith += v.HPLoss
			}
		}
		for _, v := range without.Statistics.Rows {
			if v.Pos <= 9 {
				p.HPLossWithout += v.HPLoss
			}
		}
		p.StatsWith, p.StatsWithout = r.CasterAfter, without.CasterAfter
		p.Triggered = len(p.Events) > 0 || p.DamageWith != p.DamageWithout || p.TakenWith != p.TakenWithout || p.StatsWith != p.StatsWithout
	}
	return r, nil
}

func (b *trainingBattle) defenseAgainst(t *fightUnit) int64 {
	u := b.owner()
	effectiveDef := defenseOf(t)
	if t == u {
		for _, id := range b.ids {
			if id/10 == 54840 && u.boundSkill(id) == nil && u.hp < u.maxHP {
				pct := 100 * (u.maxHP - u.hp) / u.maxHP
				effectiveDef = effectiveDef * (100 + pct) / 100
				b.log(id, "before", t, "临时物防 %d → %d", defenseOf(t), effectiveDef)
			}
		}
	}
	return effectiveDef
}

func (b *trainingBattle) defensiveRules(enemy, t *fightUnit, d int64) (int64, int64, int64) {
	u := b.owner()
	var reflectAmt int64
	var reflectID int64
	for _, id := range b.ids {
		if u.boundSkill(id) != nil || u.hp == 0 {
			continue
		}
		c := passiveCast{trainingBattle: b, u: u, id: id, row: skillTable[id], passiveEvent: passiveEvent{kind: "before", target: t}}
		was := d
		switch id / 10 {
		case 20340:
			if t == u && speedOf(enemy) <= speedOf(u) {
				d = d * (100 - c.pct(0)) / 100
			}
		case 52320, 53440:
			if t == u {
				band := c.num(`每降低(\d+)%`, 4)
				p := (100 - 100*u.hp/u.maxHP) / band * c.pct(-1)
				d = d * max(10, 100-p) / 100
			}
		case 53130:
			if b.countMark(t, "替死草人") > 0 && c.chance(c.prob()) {
				reflectAmt = d * c.pct(-1) / 100
				d -= reflectAmt
				reflectID = id
			}
		case 53340:
			if t == u {
				p := min(c.pct(-1), int64(b.countMark(enemy, "年糕附着", "缓伤"))*c.pct(0))
				if p > 0 {
					b.log(id, "before", u, "攻击者携带印记 · 本次闪避 +%d%%", p)
				}
				if c.chance(p) {
					d = 0
				}
			}
		case 54320:
			if t == u && b.countMark(u, "痛觉延迟") > 0 {
				dsc := trainingStatuses[54321].Text
				p := numberIn(dsc, `受到所有伤害的(\d+)%`, 50)
				saved := d * p / 100
				d -= saved
				b.state.Uses[fmt.Sprintf("%d/痛觉池", id)] += int(saved)
			}
		case 54040:
			if t == u && b.countMark(t, "镜山") > 0 {
				v := d * c.pct(0) / 100
				d -= v
				c.dotMark(t, "镜山延迟伤害", (v+1)/2, 2)
			}
		case 52620:
			if t == u && strings.Contains(c.row.Description, "单次伤害大于") && d*100 > u.hp*c.num(`单次伤害大于自身生命值的(\d+)%`, 30) {
				d = d * (100 - c.num(`最终伤害减少(\d+)%`, 0)) / 100
				c.status(enemy, "致命打击", 4)
			}
		case 51020, 54120, 55020, 76220, 76920, 78020:
			if t == u {
				capPct := c.num(`(?:上限|最大|生命值)(?:的)?%?(\d+)%?`, 0)
				if capPct == 0 {
					capPct = c.num(`不会超过最大生命值的(\d+)%`, 0)
				}
				if !strings.Contains(c.row.Description, "伤害") {
					capPct = 0
				}
				if capPct > 0 {
					d = min(d, t.maxHP*capPct/100)
				}
				if id/10 == 55020 && u.hp*100 < u.maxHP*50 && c.once("受伤前治疗", 0, 1) {
					c.heal(u, u.maxHP*c.pct(-1)/100, false)
				}
			}
		case 75540:
			if t != u {
				guard := d * c.pct(0) / 100
				d -= guard
				c.damage(u, guard*c.pct(1)/100)
			}
		}
		if d != was {
			b.log(id, "before", t, "受伤 %d → %d（%+d）", was, d, d-was)
		}
	}
	return d, reflectAmt, reflectID
}

func (b *trainingBattle) tickPainPool() {
	u := b.owner()
	for _, id := range b.ids {
		if id/10 == 54320 {
			key := fmt.Sprintf("%d/痛觉池", id)
			n := int64(b.state.Uses[key])
			if n > 0 && u.hp > 0 {
				v := max(1, n*numberIn(trainingStatuses[54321].Text, `伤害池中(\d+)%`, 30)/100)
				b.state.Uses[key] -= int(v)
				c := passiveCast{trainingBattle: b, id: id, u: u, row: skillTable[id], passiveEvent: passiveEvent{kind: "tick"}}
				c.damage(u, v)
			}
		}
	}
}
