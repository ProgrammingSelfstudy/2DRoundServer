package skillbook

import "math/rand/v2"

// Runtime attaches the authored skill effects and reactions to the game's round
// scheduler. Native and preview callers supply live fighters in the same order.
type Runtime struct{ b *battle }

// SetHitBonus includes native, per-target damage passives when an authored skill is trained.
func (r *Runtime) SetHitBonus(bonus func(actor, target int, skill string, hp, maxHP int64) int64) {
	r.b.hitBonus = bonus
}

// NativeBuff identifies an existing game status removed by an authored effect.
type NativeBuff struct{ ID, BID int64 }

// NativeStatuses exposes one-hit shields and dispellable statuses held by the game.
type NativeStatuses interface {
	HealingReceived(source, target int, amount int64) int64
	CanRevive(target int) bool
	ConsumeShield(target int) *NativeBuff
	AbsorbDamage(target int, damage int64) (int64, []NativeBuff)
	BlocksPassives(target int) bool
	HasDispellable(target int, good bool) bool
	Dispel(target int, good bool, count int) []NativeBuff
}

func (r *Runtime) SetNativeStatuses(native NativeStatuses) { r.b.native = native }

// RefreshBase applies native stat changes during a cast while preserving its in-flight HP.
func (r *Runtime) RefreshBase(target int, base map[string]int64) {
	r.b.units[target].Stats = base
}

func (r *Runtime) HasDispellable(target int, good bool) bool {
	return r.b.units[target].hasDispellable(good)
}

func (r *Runtime) DispelNonControl(target int) []Event {
	t := r.b.units[target]
	for i := len(t.status) - 1; i >= 0; i-- {
		a := t.status[i]
		if !a.def.Good && !a.def.Control && a.def.Dispellable {
			r.b.drop(t, a, "dispel")
		}
	}
	return r.drain()
}

func (r *Runtime) Dispel(target int, good bool, count int) []Event {
	r.b.dispel(r.b.units[target], good, count)
	return r.drain()
}

type Combatant struct {
	Team, Cell    int
	Role, Element string
	Stats         map[string]int64
	HP            int64
	Skills        []string
}

func NewRuntime(l *Library, roster []Combatant, seed uint64) *Runtime {
	b := &battle{c: l.Config, rng: rand.New(rand.NewPCG(seed, 0x9e3779b97f4a7c15)), states: map[string]*Status{}}
	skills := map[string]*Skill{}
	for i := range l.Config.Skills {
		s := &l.Config.Skills[i]
		skills[s.ID] = s
	}
	b.skills = [2]map[string]*Skill{skills, skills}
	for i := range l.Config.Statuses {
		s := &l.Config.Statuses[i]
		b.states[s.ID] = s
	}
	for i, u := range roster {
		f := &fighter{Unit: &Unit{Stats: u.Stats, Role: u.Role, Element: u.Element}, idx: i, team: u.Team, cell: u.Cell, hp: u.HP, last: map[string]int{}, uses: map[string]*usage{}}
		for _, id := range u.Skills {
			if s := skills[id]; s != nil {
				f.skills = append(f.skills, s)
			}
		}
		if u.HP == u.Stats["hp"] {
			f.hp = b.get(f, "hp")
		}
		b.units = append(b.units, f)
	}
	b.first = b.rng.IntN(2)
	return &Runtime{b}
}
func (r *Runtime) Sync(i int, hp int64, base map[string]int64) {
	f := r.b.units[i]
	f.Stats = base
	f.hp = hp
}
func (r *Runtime) Values(i int) (int64, map[string]int64) {
	f := r.b.units[i]
	return f.hp, r.b.stats(f)
}
func (r *Runtime) Exhausted() bool { return r.b.exhausted }

func (r *Runtime) Held(i int) bool { return r.b.units[i].controlled() }
func (r *Runtime) DebuffCount(i int) int {
	n := 0
	for _, a := range r.b.units[i].status {
		if !a.def.Good && a.left > 0 {
			n++
		}
	}
	return n
}
func (r *Runtime) Useful(i int, s *Skill) bool { return r.b.useful(r.b.units[i], s) }
func (r *Runtime) drain() []Event              { e := r.b.out; r.b.out = nil; return e }
func (r *Runtime) StartRound(round int) []Event {
	b := r.b
	b.round = round
	for _, f := range b.units {
		for _, u := range f.uses {
			u.round = 0
		}
	}
	if round == 1 {
		b.fire(event{name: "battleStart"})
	} else {
		b.tickStatuses()
	}
	if !b.over() {
		b.fire(event{name: "roundStart"})
	}
	return r.drain()
}
func (r *Runtime) EndRound() []Event {
	if !r.b.over() {
		r.b.fire(event{name: "roundEnd"})
	}
	return r.drain()
}
func (r *Runtime) Before(i int) []Event {
	for _, f := range r.b.units {
		for _, u := range f.uses {
			u.action = 0
		}
	}
	r.b.fire(event{name: "beforeAction", subject: r.b.units[i]})
	return r.drain()
}
func (r *Runtime) After(i int) []Event {
	f := r.b.units[i]
	if f.hp > 0 && !r.b.over() {
		r.b.fire(event{name: "afterAction", subject: f})
	}
	return r.drain()
}
func (r *Runtime) Cast(i int, s *Skill) []Event {
	r.b.cast(r.b.units[i], s, event{}, 0)
	return r.drain()
}

// A selected passive in the editor gets the same cast handler with an example
// triggering event. Stats-only passives already apply during initialization.
func (r *Runtime) Demonstrate(i, enemy int, s *Skill) []Event {
	if len(s.Effects) == 0 {
		return nil
	}
	if s.Kind != "passive" {
		return r.Cast(i, s)
	}
	f, t := r.b.units[i], r.b.units[enemy]
	ev := event{subject: f, attacker: f, victim: t}
	if s.Trigger != nil {
		ev.name = s.Trigger.On
		if ev.name == "onDamaged" || ev.name == "onDeath" {
			ev.attacker, ev.victim = t, f
		}
	}
	r.b.cast(f, s, ev, 1)
	return r.drain()
}

// NativeHit is called once for each actual hit of an unbound game skill.
func (r *Runtime) NativeHit(actor, target int, critical, dead bool) []Event {
	b := r.b
	f, t := b.units[actor], b.units[target]
	ev := event{attacker: f, victim: t}
	fire := func(name string, subject *fighter) { ev.name, ev.subject = name, subject; b.fire(ev) }
	if dead {
		t.status = nil
		t.shield = 0
		t.trainingShields = nil
	}
	fire("onHit", f)
	if critical {
		fire("onCrit", f)
	}
	if dead {
		fire("onDeath", t)
		fire("onKill", f)
	} else {
		fire("onDamaged", t)
	}
	return r.drain()
}
func (r *Runtime) HasShield(i int) bool { return r.b.units[i].shield > 0 }

func (r *Runtime) Absorb(i int, damage int64) int64 {
	f := r.b.units[i]
	return damage - f.absorb(damage)
}
