package skillbook

import (
	"cmp"
	"math/rand/v2"
	"slices"
)

type active struct {
	source string
	owner  int // training snapshot stores fighter index + 1, zero for older snapshots
	def    *Status
	left   int
	stacks int
	atk    int64 // the caster's attack when applied
}

type fighter struct {
	*Unit
	idx             int
	team            int // 0 A, 1 B
	cell            int
	hp              int64
	shield          int64
	trainingShields []shieldShare
	status          []*active
	last            map[string]int // active skill -> round of its last cast
	uses            map[string]*usage
	skills          []*Skill
	talents         []*Talent
}

type usage struct{ action, round, battle, last int }

func (f *fighter) row() int  { return (f.cell-1)/3 + 1 }
func (f *fighter) lane() int { return (f.cell-1)%3 + 1 }

func distance(a, b *fighter) int {
	d := a.lane() - b.lane()
	if d < 0 {
		d = -d
	}
	if a.team == b.team {
		r := a.row() - b.row()
		if r < 0 {
			r = -r
		}
		return r + d
	}
	return a.row() + b.row() - 1 + d
}

// Event is one line of the report. Actor and Target are fighter indexes, -1 for none.
type Event struct {
	RemovedNative []NativeBuff `json:"-"`
	Seq           int          `json:"seq"`
	Round         int          `json:"round"`
	Type          string       `json:"type"`
	RootCast      int          // enclosing cast, including its triggered effects
	Depth         int          `json:"depth"`
	Actor         int          `json:"actor"`
	Target        int          `json:"target"`
	Skill         string       `json:"skill,omitempty"`
	On            string       `json:"on,omitempty"`
	Status        string       `json:"status,omitempty"`
	Amount        int64        `json:"amount,omitempty"`
	Overkill      int64        `json:"-"`                  // damage remaining after shields and the target's last HP
	Absorbed      int64        `json:"absorbed,omitempty"` // taken by the shield, not part of amount
	HP            int64        `json:"hp"`
	Shield        int64        `json:"shield,omitempty"`
	Crit          bool         `json:"crit,omitempty"`
	Shape         string       `json:"shape,omitempty"`
	Move          *Move        `json:"move,omitempty"`
	Hits          []int        `json:"hits,omitempty"` // the fighters a cast chose
}

type event struct {
	name             string
	subject          *fighter // whose event it is
	attacker, victim *fighter
	depth            int
}

type battle struct {
	native    NativeStatuses
	hitBonus  func(actor, target int, skill string, hp, maxHP int64) int64
	c         *Config
	rng       *rand.Rand
	units     []*fighter
	skills    [2]map[string]*Skill // by team
	states    map[string]*Status
	round     int
	depth     int
	out       []Event
	events    int // cumulative, including events already drained by the replay runtime
	exhausted bool
	casts     int
	rootCast  int
	first     int // the team that wins ties this battle, by coin
}

// castBudget bounds a battle: a chain can fan out at every depth, so the depth alone is not a limit.
const castBudget = 4000
const eventBudget = 4096

func (b *battle) count(team int) (n int) {
	for _, f := range b.units {
		if f.team == team && f.hp > 0 {
			n++
		}
	}
	return
}

func (b *battle) over() bool { return b.count(0) == 0 || b.count(1) == 0 }

func (b *battle) emit(e Event) {
	if b.events >= eventBudget {
		b.exhausted = true
		return
	}
	b.events++
	e.Seq, e.Round, e.Depth, e.RootCast = len(b.out)+1, b.round, b.depth, b.rootCast
	b.out = append(b.out, e)
}

// get applies the configured layers in order: adds first, then the summed permille of the same layer.
func (b *battle) get(f *fighter, stat string) int64 {
	if stat == "crit" && f.Stats["critBlocked"] > 0 {
		return 0
	}
	v := f.Stats[stat]
	for _, layer := range b.c.Rules.StatLayers {
		var add, per int64
		sum := func(list []Mod, n int64) {
			for _, m := range list {
				if m.Stat == stat && m.Layer == layer {
					add += m.Add * n
					per += m.Permille * n
				}
			}
		}
		sum(f.Mods, 1)
		for _, s := range f.skills {
			sum(s.Mods, 1)
		}
		for _, t := range f.talents {
			sum(t.Mods, 1)
		}
		for _, s := range f.status {
			sum(s.def.Mods, int64(s.stacks))
		}
		v = (v + add) * max(0, 1000+per) / 1000
	}
	if stat == "hp" {
		return max(1, v)
	}
	return max(0, v)
}

// stats is every number of a unit with its bonuses, for the report.
func (b *battle) stats(f *fighter) map[string]int64 {
	out := map[string]int64{}
	for _, n := range statNames {
		out[n] = b.get(f, n)
	}
	return out
}

func (b *battle) healing(source int, target *fighter, amount int64) int64 {
	if b.native != nil {
		return b.native.HealingReceived(source, target.idx, amount)
	}
	return amount
}

func (b *battle) tickStatuses() {
	for _, f := range b.units {
		if f.hp <= 0 {
			continue
		}
		for _, s := range slices.Clone(f.status) {
			if s.def.DotPct > 0 && f.hp > 0 {
				b.lose(nil, f, max(1, s.atk*s.def.DotPct/100*int64(s.stacks)), Event{Type: "dot", Actor: s.owner - 1, Target: f.idx, Skill: s.source, Status: s.def.ID})
			}
		}
		for _, s := range slices.Clone(f.status) {
			if s.def.HotPct > 0 && f.hp > 0 {
				n := min(b.healing(s.owner-1, f, s.atk*s.def.HotPct/100*int64(s.stacks)), b.get(f, "hp")-f.hp)
				if n > 0 {
					f.hp += n
					b.emit(Event{Type: "hot", Actor: s.owner - 1, Target: f.idx, Skill: s.source, Status: s.def.ID, Amount: n, HP: f.hp, Shield: f.shield})
				}
			}
		}
		for _, s := range slices.Clone(f.status) {
			if s.left--; s.left <= 0 {
				b.drop(f, s, "expire")
			}
		}
	}
}

func (b *battle) drop(f *fighter, s *active, why string) {
	i := slices.Index(f.status, s)
	if i < 0 {
		return
	}
	f.status = slices.Delete(f.status, i, i+1)
	f.hp = min(f.hp, b.get(f, "hp"))
	b.emit(Event{Type: why, Actor: -1, Target: f.idx, Status: s.def.ID, HP: f.hp, Shield: f.shield})
}

func (f *fighter) hasDispellable(good bool) bool {
	return slices.ContainsFunc(f.status, func(a *active) bool { return a.def.Dispellable && a.def.Good == good })
}

func (b *battle) dispel(t *fighter, good bool, count int) int {
	removed := 0
	for i := len(t.status) - 1; i >= 0 && removed < count; i-- {
		a := t.status[i]
		if a.def.Dispellable && a.def.Good == good {
			b.drop(t, a, "dispel")
			removed++
		}
	}
	return removed
}

func (f *fighter) controlled() bool {
	return slices.ContainsFunc(f.status, func(s *active) bool { return s.def.Control })
}

// choose picks the highest-priority usable active skill (slot order on ties), else the normal attack.
// It never draws from the battle's random source.
func (b *battle) useful(f *fighter, s *Skill) bool {
	ev := event{}
	for _, e := range s.Effects {
		g := s.Targets[slices.IndexFunc(s.Targets, func(g Group) bool { return g.ID == e.Group })]
		for _, t := range b.candidates(f, g, ev, nil) {
			switch e.Kind {
			case "heal":
				if t.hp < b.get(t, "hp") && b.healing(f.idx, t, 1000) > 0 {
					return true
				}
			case "dispel":
				good := t.team != f.team
				if t.hasDispellable(good) || b.native != nil && b.native.HasDispellable(t.idx, good) {
					return true
				}
			case "status":
				d := b.states[e.Status]
				if i := slices.IndexFunc(t.status, func(a *active) bool { return a.def == d }); i < 0 || t.status[i].stacks < d.MaxStacks {
					return true
				}
			default:
				return true
			}
		}
	}
	return false
}

func (b *battle) matches(f *fighter, x Filter) bool {
	if (f.hp <= 0) != x.Dead {
		return false
	}
	if len(x.Roles) > 0 && !slices.Contains(x.Roles, f.Role) || len(x.Elements) > 0 && !slices.Contains(x.Elements, f.Element) {
		return false
	}
	if x.Status != "" && !slices.ContainsFunc(f.status, func(a *active) bool { return a.def.ID == x.Status }) {
		return false
	}
	p := f.hp * 1000
	m := b.get(f, "hp")
	return (x.HPBelow == 0 || p < x.HPBelow*m) && (x.HPAbove == 0 || p > x.HPAbove*m)
}

func (b *battle) candidates(f *fighter, g Group, ev event, groups map[string][]*fighter) []*fighter {
	var out []*fighter
	for _, t := range b.units {
		ok := false
		switch g.Side {
		case "enemy":
			ok = t.team != f.team
		case "ally":
			ok = t.team == f.team
		case "self":
			ok = t == f
		case "attacker":
			ok = t == ev.attacker
		case "victim":
			ok = t == ev.victim
		}
		if !ok || !b.matches(t, g.Filter) || g.Range > 0 && distance(f, t) > g.Range {
			continue
		}
		if groups != nil && (g.From != "" && !slices.Contains(groups[g.From], t) || g.Exclude != "" && slices.Contains(groups[g.Exclude], t)) {
			continue
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(x, y *fighter) int { return cmp.Or(cmp.Compare(x.team, y.team), cmp.Compare(x.cell, y.cell)) })
	if len(out) == 0 {
		return out
	}
	keep := func(ok func(*fighter) bool) { out = slices.DeleteFunc(out, func(t *fighter) bool { return !ok(t) }) }
	most := func(key func(*fighter) int) {
		n := [4]int{}
		for _, t := range out {
			n[key(t)]++
		}
		best := key(out[0])
		for _, t := range out {
			if n[key(t)] > n[best] {
				best = key(t)
			}
		}
		keep(func(t *fighter) bool { return key(t) == best })
	}
	switch g.Area {
	case "front":
		keep(func(t *fighter) bool { return t.row() == 1 })
	case "middle":
		keep(func(t *fighter) bool { return t.row() == 2 })
	case "back":
		keep(func(t *fighter) bool { return t.row() == 3 })
	case "frontMiddle":
		keep(func(t *fighter) bool { return t.row() < 3 })
	case "middleBack":
		keep(func(t *fighter) bool { return t.row() > 1 })
	case "sameLane":
		keep(func(t *fighter) bool { return t.lane() == f.lane() })
	case "sameRow":
		keep(func(t *fighter) bool { return t.row() == f.row() })
	case "mostLane":
		most((*fighter).lane)
	case "mostRow":
		most((*fighter).row)
	}
	return out
}

func (b *battle) pick(f *fighter, g Group, ev event, groups map[string][]*fighter) []*fighter {
	out := b.candidates(f, g, ev, groups)
	by := func(key func(*fighter) int64, desc bool) {
		slices.SortStableFunc(out, func(x, y *fighter) int {
			if desc {
				x, y = y, x
			}
			return cmp.Compare(key(x), key(y))
		})
	}
	switch g.Order {
	case "random":
		b.rng.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	case "nearest":
		by(func(t *fighter) int64 { return int64(distance(f, t)) }, false)
	case "lowestHP":
		slices.SortStableFunc(out, func(x, y *fighter) int { return cmp.Compare(x.hp*b.get(y, "hp"), y.hp*b.get(x, "hp")) })
	case "highestAtk":
		by(func(t *fighter) int64 { return b.get(t, "atk") }, true)
	case "highestSpeed":
		by(func(t *fighter) int64 { return b.get(t, "speed") }, true)
	case "lowestDef":
		by(func(t *fighter) int64 { return b.get(t, "def") }, false)
	}
	if g.TakePercent > 0 {
		out = out[:PercentCount(len(out), g.TakePercent)]
	} else if g.Take != All && len(out) > int(g.Take) {
		out = out[:g.Take]
	}
	return out
}

func (b *battle) roll(chance int) bool {
	return chance == 0 || chance >= 100 || b.rng.IntN(100) < chance
}

// cast locks every group first, then runs the effects in order. A target that dies midway is not replaced.
func (b *battle) cast(f *fighter, s *Skill, ev event, depth int) {
	if b.casts++; b.casts > castBudget || b.events >= eventBudget {
		b.exhausted = true
		return
	}
	groups := map[string][]*fighter{}
	var hits []*fighter
	shape := ""
	for _, g := range s.Targets {
		groups[g.ID] = b.pick(f, g, ev, groups)
		for _, t := range groups[g.ID] {
			if !slices.Contains(hits, t) {
				hits = append(hits, t)
			}
		}
	}
	if len(hits) == 0 {
		return
	}
	// The first effect's group decides the shape, which only selects the run-up.
	main := s.Targets[slices.IndexFunc(s.Targets, func(g Group) bool { return g.ID == s.Effects[0].Group })]
	switch n := len(groups[main.ID]); {
	case main.Take == All && (main.TakePercent == 0 || main.TakePercent == 100):
		shape = "all"
	case n > 1:
		shape = "multi"
	default:
		shape = "single"
	}
	e := Event{Type: "cast", Actor: f.idx, Target: hits[0].idx, Skill: s.ID, HP: f.hp, Shield: f.shield, Shape: shape, On: ev.name}
	if m, ok := s.Move[shape]; ok {
		e.Move = &m
	}
	for _, t := range hits {
		e.Hits = append(e.Hits, t.idx)
	}
	saved, root := b.depth, b.rootCast
	if root == 0 {
		b.rootCast = b.casts
	}
	b.depth = depth
	defer func() { b.depth, b.rootCast = saved, root }()
	b.emit(e)
	for _, x := range s.Effects {
		for _, t := range groups[x.Group] {
			if b.events >= eventBudget {
				b.exhausted = true
				return
			}
			b.apply(f, t, s, x, depth)
		}
	}
}

func (b *battle) apply(f, t *fighter, s *Skill, x Effect, depth int) {
	// A fallen caster finishes a cast it already started; a dead target only accepts revive.
	if (t.hp <= 0) != (x.Kind == "revive") || !b.roll(x.Chance) {
		return
	}
	amount := func() int64 { return b.get(f, "atk")*x.Pct/100 + b.get(t, "hp")*x.TargetHP/1000 }
	ev := Event{Actor: f.idx, Target: t.idx, Skill: s.ID}
	switch x.Kind {
	case "damage":
		for range max(1, x.Hits) {
			if b.events >= eventBudget {
				b.exhausted = true
				return
			}
			if t.hp <= 0 {
				return
			}
			b.strike(f, t, s, x, amount(), depth)
		}
	case "heal":
		n := min(b.healing(f.idx, t, amount()), b.get(t, "hp")-t.hp)
		if n > 0 {
			t.hp += n
			ev.Type, ev.Amount, ev.HP, ev.Shield = "heal", n, t.hp, t.shield
			b.emit(ev)
		}
	case "shield":
		n := amount()
		t.shield += n
		if b.hitBonus != nil {
			t.trainingShields = append(t.trainingShields, shieldShare{Source: s.ID, Owner: f.idx + 1, Size: n})
		}
		ev.Type, ev.Amount, ev.HP, ev.Shield = "shield", n, t.hp, t.shield
		b.emit(ev)
	case "revive":
		if b.native != nil && !b.native.CanRevive(t.idx) {
			return
		}
		t.hp = min(b.get(t, "hp"), max(1, amount()))
		ev.Type, ev.Amount, ev.HP = "revive", t.hp, t.hp
		b.emit(ev)
	case "status":
		d := b.states[x.Status]
		if d.Control && t.Stats["controlImmune"] != 0 || !d.Good && t.Stats["effectResist"] > 0 && b.rng.Int64N(1000) < t.Stats["effectResist"] {
			return
		}
		if i := slices.IndexFunc(t.status, func(a *active) bool { return a.def == d }); i >= 0 {
			a := t.status[i]
			a.source, a.owner = s.ID, f.idx+1
			a.stacks, a.left, a.atk = min(d.MaxStacks, a.stacks+1), d.Rounds, b.get(f, "atk")
		} else {
			t.status = append(t.status, &active{source: s.ID, owner: f.idx + 1, def: d, left: d.Rounds, stacks: 1, atk: b.get(f, "atk")})
		}
		t.hp = min(t.hp, b.get(t, "hp"))
		ev.Type, ev.Status, ev.HP, ev.Shield = "status", d.ID, t.hp, t.shield
		b.emit(ev)
	case "dispel":
		good := t.team != f.team
		left := x.Count - b.dispel(t, good, x.Count)
		if left > 0 && b.native != nil {
			ev.RemovedNative = b.native.Dispel(t.idx, good, left)
			if len(ev.RemovedNative) > 0 {
				ev.Type, ev.HP, ev.Shield = "dispel", t.hp, t.shield
				b.emit(ev)
			}
		}
	case "cast":
		if f.hp <= 0 {
			return
		}
		if depth >= b.c.Rules.ChainDepth {
			return
		}
		b.cast(f, b.skills[f.team][x.Skill], event{name: "cast"}, depth+1)
	}
}

func (b *battle) strike(f, t *fighter, s *Skill, x Effect, base int64, depth int) {
	ev := Event{Type: "damage", Actor: f.idx, Target: t.idx, Skill: s.ID}
	if !x.SureHit {
		chance := min(1000, max(0, b.get(f, "hit")-b.get(t, "dodge")))
		if b.rng.Int64N(1000) >= chance {
			ev.Type, ev.HP, ev.Shield = "miss", t.hp, t.shield
			b.emit(ev)
			return
		}
	}
	if b.native != nil {
		if shield := b.native.ConsumeShield(t.idx); shield != nil {
			ev.RemovedNative, ev.HP, ev.Shield = []NativeBuff{*shield}, t.hp, t.shield
			b.emit(ev)
			return
		}
	}
	v := base
	for _, stage := range b.c.Rules.DamageStages {
		switch stage {
		case "defense":
			if x.True || x.IgnoreDefense {
				continue
			}
			v = v * b.c.Rules.DefenseK / (b.c.Rules.DefenseK + b.get(t, "def"))
		case "bonus":
			per := int64(0)
			if !x.True {
				per = b.get(f, "dmgUp") + f.Stats["nativeDamageBonus"]
			}
			if x.Bonus != 0 && b.matches(t, x.When) {
				per += x.Bonus
			}
			v = v * max(0, 1000+per) / 1000
		case "counter":
			if x.True || !slices.Contains(b.c.Counters[f.Element], t.Element) {
				continue
			}
			v = v * (1000 + b.c.Rules.CounterBonus) / 1000
		case "crit":
			if x.NoCrit || b.rng.Int64N(1000) >= b.get(f, "crit")-t.Stats["tenacity"] {
				continue
			}
			ev.Crit = true
			v = v * max(1000, b.get(f, "critDmg")) / 1000
		case "mitigation":
			if x.True {
				continue
			}
			v = v * (1000 - min(b.c.Rules.MitigationCap, b.get(t, "dmgDown")+t.Stats["nativeDamageResist"])) / 1000
		case "variance":
			if k := b.c.Rules.Variance; k > 0 {
				v = v * (1000 - k + b.rng.Int64N(2*k+1)) / 1000
			}
		case "cap":
			if k := b.c.Rules.HitCap; k > 0 {
				v = min(v, max(1, b.get(t, "hp")*k/1000))
			}
		}
	}
	if b.hitBonus != nil {
		v = v * (100 + b.hitBonus(f.idx, t.idx, s.ID, t.hp, b.get(t, "hp"))) / 100
	}
	v = max(1, v)
	if b.native != nil {
		v, ev.RemovedNative = b.native.AbsorbDamage(t.idx, v)
	}
	b.lose(f, t, v, ev)
	at := event{attacker: f, victim: t, depth: depth}
	raise := func(name string, subject *fighter) {
		at.name, at.subject = name, subject
		b.fire(at)
	}
	dead := t.hp <= 0
	raise("onHit", f)
	if ev.Crit {
		raise("onCrit", f)
	}
	if !dead {
		raise("onDamaged", t)
	}
	if dead {
		raise("onDeath", t)
		raise("onKill", f)
	}
}

// lose takes the shield first. Damage over time has no attacker, so it cannot set off reactions, except death.
func (b *battle) lose(f, t *fighter, n int64, ev Event) {
	block := t.absorb(n)
	lost := min(t.hp, n-block)
	t.hp -= lost
	ev.Overkill = n - block - lost
	ev.Amount, ev.Absorbed, ev.HP, ev.Shield = lost, block, t.hp, t.shield
	b.emit(ev)
	if t.hp <= 0 {
		t.status, t.shield, t.trainingShields = nil, 0, nil
		b.emit(Event{Type: "death", Actor: -1, Target: t.idx})
		if f == nil {
			b.fire(event{name: "onDeath", subject: t, victim: t})
		}
	}
}

// fire runs the matching passives: units in speed order, then skill slots.
func (b *battle) fire(ev event) {
	if b.exhausted {
		return
	}
	owners := slices.Clone(b.units)
	slices.SortStableFunc(owners, func(x, y *fighter) int {
		return cmp.Or(cmp.Compare(b.get(y, "speed"), b.get(x, "speed")), cmp.Compare(x.team^b.first, y.team^b.first), cmp.Compare(x.cell, y.cell))
	})
	for _, f := range owners {
		if b.native != nil && b.native.BlocksPassives(f.idx) {
			continue
		}
		for _, s := range f.skills {
			tr := s.Trigger
			if tr == nil || tr.On != ev.name {
				continue
			}
			// The dead only speak in their own onDeath.
			if f.hp <= 0 && !(ev.name == "onDeath" && ev.subject == f) {
				continue
			}
			if ev.subject != nil {
				ok := false
				switch tr.Who {
				case "", "self":
					ok = ev.subject == f
				case "ally":
					ok = ev.subject != f && ev.subject.team == f.team
				case "enemy":
					ok = ev.subject.team != f.team
				case "any":
					ok = true
				}
				if !ok {
					continue
				}
			}
			cond := tr.Self
			cond.Dead = f.hp <= 0
			if !b.matches(f, cond) || f.hp > 0 && f.controlled() && !s.IgnoreControl {
				continue
			}
			u := f.uses[s.ID]
			if u == nil {
				u = &usage{last: -1 << 30}
				f.uses[s.ID] = u
			}
			l := tr.Limit
			if l.PerAction > 0 && u.action >= l.PerAction || l.PerRound > 0 && u.round >= l.PerRound ||
				l.PerBattle > 0 && u.battle >= l.PerBattle || l.Cooldown > 0 && b.round-u.last <= l.Cooldown {
				continue
			}
			if ev.depth > 0 && !tr.CanChain {
				continue
			}
			if ev.depth >= b.c.Rules.ChainDepth {
				continue
			}
			if !b.roll(tr.Chance) {
				continue
			}
			u.action++
			u.round++
			u.battle++
			u.last = b.round
			b.cast(f, s, ev, ev.depth+1)
		}
	}
}
