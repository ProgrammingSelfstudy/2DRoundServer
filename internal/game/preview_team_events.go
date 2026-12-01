package game

import (
	"2droundserver/internal/proto"
	"strings"
)

// Nested counters may hit the original caster. A passive cannot re-enter itself
// while its effects are still resolving, including on a team of identical heroes.
func (a *teamArena) fire(c passiveCast) {
	k := teamSource{c.u.pos, c.id}
	if a.firing[k] || len(a.firing) >= 8 || len(a.plays) > 90 {
		return
	}
	a.firing[k] = true
	defer delete(a.firing, k)
	c.handle()
}
func (b *trainingBattle) randomSeed(id int64) int64 {
	seed := b.seed + id*10739 + int64(b.state.Step)*15485863
	if b.arena != nil {
		seed += b.owner().pos * 49999
	}
	return seed
}
func (a *teamArena) emit(e passiveEvent, match func(*teamMember) bool) {
	for _, m := range a.members {
		if match == nil || match(m) {
			a.as(m, func() { a.dispatchOwner(e) })
		}
	}
}
func (a *teamArena) broadcast(e passiveEvent) bool {
	switch e.kind {
	case "round", "end", "hp":
		for _, m := range a.members {
			e.target = m.u
			a.as(m, func() { a.dispatchOwner(e) })
		}
	case "death":
		a.emit(e, nil)
	case "dot":
		a.emit(e, func(m *teamMember) bool { return m.u.ours != e.target.ours })
	case "control":
		a.emit(e, func(m *teamMember) bool { return m.u.ours == e.target.ours })
	default:
		return false
	}
	return true
}
func (a *teamArena) hitReactions(actor, t *fightUnit, damage, sid int64, crit bool) {
	e := passiveEvent{target: t, kind: "allyHit", skill: sid, amount: damage, crit: crit}
	a.emit(e, func(m *teamMember) bool { return m.u.ours == t.ours })
	e.kind = "attacked"
	e.target = actor
	a.as(a.byPos[t.pos], func() { a.dispatchOwner(e) })
}

type teamReflection struct{ owner, skill, target, amount int64 }

func (a *teamArena) defend(actor, target *fightUnit, r skillRule, d int64, trueSlash bool) int64 {
	for _, m := range a.members {
		if trueSlash || m.u.ours != target.ours || m.u.hp <= 0 {
			continue
		}
		a.as(m, func() {
			var reflected, id int64
			d, reflected, id = a.defensiveRules(actor, target, d)
			if reflected > 0 {
				a.reflected = append(a.reflected, teamReflection{m.u.pos, id, actor.pos, reflected})
			}
		})
	}
	mod := "physical"
	if strings.Contains(r.Description, "法术") || strings.Contains(r.Description, "魔法") {
		mod = "magic"
	}
	if !trueSlash {
		d = d * max(0, 100-target.previewMods[mod]) / 100
	}
	if target.previewMods["immune"] > 0 {
		return 0
	}
	if target.previewMods["dodge"] > 0 && a.f.rng.Int63n(100) < target.previewMods["dodge"] {
		a.as(a.byPos[target.pos], func() { a.dispatchOwner(passiveEvent{kind: "dodge", target: actor}) })
		return 0
	}
	if a.countMark(target, "无惧死神") > 0 {
		d = min(d, max(0, target.hp-1))
	}
	for _, m := range a.state.Marks {
		if m.Pos == target.pos && m.Mods["reflect"] > 0 && d > 0 {
			a.reflected = append(a.reflected, teamReflection{m.Owner, m.Source, actor.pos, d * m.Mods["reflect"] * int64(m.Stacks) / 100})
		}
	}
	return d
}
func (a *teamArena) reflect() {
	pending := a.reflected
	a.reflected = nil
	for _, r := range pending {
		a.as(a.byPos[r.owner], func() {
			c := passiveCast{trainingBattle: a.trainingBattle, id: r.skill, row: skillTable[r.skill], u: a.owner(), passiveEvent: passiveEvent{kind: "attacked"}}
			c.damage(a.unit(r.target), r.amount)
		})
	}
}
func (a *teamArena) observe(plays []proto.Message) {
	// The skillbook can return other actors' reactions within the root action.
	for _, p := range plays {
		for _, e := range p.Arr("effect_play") {
			who := e.Int("actor")
			if who == 0 {
				who = p.Int("actor")
			}
			source := a.byPos[who]
			target := a.unit(e.Int("target"))
			if source == nil || target == nil || e.Int("hp_cost") != 0 || e.Int("hp_cap") != 0 {
				continue
			}
			sid := e.Int("skill_bid_of_effect")
			if sid == 0 {
				sid = p.Int("skill_bid")
			}
			ev := passiveEvent{target: target, skill: sid, crit: e.Int("is_crit") != 0, normal: skillTable[sid].Normal == 1}
			a.as(source, func() {
				if e.Int("is_hit") == 0 {
					a.as(a.byPos[target.pos], func() { a.dispatchOwner(passiveEvent{kind: "dodge", target: source.u}) })
					return
				}
				delta := e.Int("hp_changed")
				if target.ours == source.u.ours {
					a.reinforceEncouragement(sid, target)
					if delta > 0 {
						ev.kind = "heal"
						ev.amount = delta
						a.dispatchOwner(ev)
					}
				}
				if delta < 0 && target.ours != source.u.ours {
					ev.amount = -delta + e.Int("overkill")
					a.castTargets[target.pos] = true
					ev.kind = "hit"
					a.dispatchOwner(ev)
					if ev.crit {
						ev.kind = "crit"
						a.emit(ev, func(m *teamMember) bool { return m.u.ours == source.u.ours })
					}
					a.hitReactions(source.u, target, ev.amount, sid, ev.crit)
				}
				for _, entry := range e.Arr("buff_list") {
					if entry.Int("action_type") != 1 {
						continue
					}
					bid := entry.Int("buff_bid")
					for _, br := range skillTable[sid].Buffs {
						if br.Bid != bid {
							continue
						}
						if br.Kind == "stun" {
							a.dispatch(passiveEvent{kind: "control", target: target, skill: sid})
						}
						break
					}
				}
				if e.Int("is_dead") != 0 && target.hp == 0 {
					a.dispatch(passiveEvent{kind: "death", target: target, skill: sid})
				}
			})
		}
	}
}
func (a *teamArena) addBookEvents(plays []proto.Message) {
	a.plays = append(a.plays, plays...)
	a.observe(plays)
}

func (a *teamArena) applySpellBacklash(caster *fightUnit, skill int64) {
	rule := skillTable[skill]
	if rule.Dmg == 0 || !(strings.Contains(rule.Description, "魔法伤害") || strings.Contains(rule.Description, "法术伤害")) {
		return
	}
	for _, mark := range caster.buffs {
		status := trainingStatuses[mark.bid]
		if mark.remain <= 0 || mark.caster == nil || status.Name != "法术反噬" {
			continue
		}
		pct := numberIn(status.Text, `攻击力\*(\d+)%`, 0)
		a.as(a.byPos[mark.caster.pos], func() { a.springBacklash(caster, mark.casterAtk*pct/100) })
		return
	}
}

func (a *teamArena) castMember(m *teamMember, id int64) bool {
	u := m.u
	f := a.f
	if u.hp <= 0 {
		return false
	}
	s := u.boundSkill(id)
	held := u.previewMods["held"] > 0 || u.has("stun") != nil || f.book != nil && f.book.runtime.Held(u.bookIndex)
	if held && (s == nil || !s.IgnoreControl) {
		return false
	}
	a.current = id
	a.castTargets = map[int64]bool{}
	preSpeed := map[int64]int64{}
	for _, p := range a.members {
		preSpeed[p.u.pos] = speedOf(p.u)
	}
	a.dispatchOwner(passiveEvent{kind: "beforeAct", target: u, skill: id})
	if f.book != nil {
		f.syncBook()
		a.addBookEvents(f.bookPlays(f.book.runtime.Before(u.bookIndex)))
	}
	if u.hp <= 0 {
		return false
	}
	var root []proto.Message
	if s != nil {
		f.syncBook()
		root = f.bookPlays(f.book.runtime.Cast(u.bookIndex, s))
	} else {
		sid, rule := a.attackRule(id, u.nativeSkill(id), 0)
		var p proto.Message
		if sid/10 == 53930 {
			p = a.odenAttack(sid, rule)
		} else if isPreviewAsura(sid) {
			p = previewAsura(f, sid, 0)
		} else {
			p = f.castNativeSkill(u, sid, rule, len(a.plays)+1, f.alive(!u.ours), f.alive(u.ours), false)
		}
		if p != nil {
			root = []proto.Message{p}
		}
	}
	if len(root) == 0 {
		return false
	}
	u.lastCast[id] = a.state.Round
	for len(root) > 0 {
		a.plays = append(a.plays, root...)
		var amount int64
		for _, p := range root {
			for _, e := range p.Arr("effect_play") {
				if e.Int("hp_cost") == 0 && e.Int("hp_changed") < 0 && a.unit(e.Int("target")).ours != u.ours {
					amount += -e.Int("hp_changed") + e.Int("overkill")
				}
			}
		}
		if s == nil && f.book != nil {
			for _, p := range root {
				extra := f.authoredReactions(u, p)
				a.addBookEvents(extra)
			}
		}
		a.observe(root)
		a.reflect()
		a.applySpellBacklash(u, root[0].Int("skill_bid"))
		a.dispatchOwner(passiveEvent{kind: "after", target: u, skill: id, normal: skillTable[id].Normal == 1, amount: amount})
		attacking := amount > 0 || skillTable[id].Side == 1 && skillTable[id].Dmg > 0
		if attacking {
			a.emit(passiveEvent{kind: "allyAct", target: u, skill: id, amount: amount}, func(p *teamMember) bool { return p.u != u && p.u.ours == u.ours })
		}
		a.emit(passiveEvent{kind: "enemyAct", target: u, skill: id, amount: amount}, func(p *teamMember) bool { return p.u.ours != u.ours })
		next := f.nextPursuit(u, root[0], len(a.plays)+1)
		if next == nil {
			break
		}
		root = []proto.Message{next}
	}
	if f.book != nil {
		f.syncBook()
		a.addBookEvents(f.bookPlays(f.book.runtime.After(u.bookIndex)))
	}
	for _, p := range a.members {
		for _, other := range a.members {
			if p != other && other.u.ours == p.u.ours && speedOf(other.u) > preSpeed[other.u.pos] {
				a.as(p, func() { a.dispatchOwner(passiveEvent{kind: "allySpeed", target: other.u}) })
				break
			}
		}
	}
	return true
}
