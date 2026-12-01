// Package skillbook runs the fantasy skill definitions used by the game and its editor.
package skillbook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
)

type Config struct {
	Rules    Rules               `json:"rules"`
	Counters map[string][]string `json:"counters"` // element -> the elements it beats
	Statuses []Status            `json:"statuses"`
	Skills   []Skill             `json:"skills"`
	Units    []Unit              `json:"units"`
	Talents  []Talent            `json:"talents,omitempty"` // bonuses a unit may pick, up to MaxTalents
	TeamA    []Slot              `json:"teamA"`
	TeamB    []Slot              `json:"teamB"`
	Lineups  []Lineup            `json:"lineups,omitempty"` // saved opponents for the left team
	Left     Left                `json:"left,omitzero"`
}

// Rules are global on purpose: one skill cannot reorder the pipelines, or nothing could be balanced.
type Rules struct {
	MaxRounds     int      `json:"maxRounds"`
	ChainDepth    int      `json:"chainDepth"`
	DefenseK      int64    `json:"defenseK"`      // damage * K / (K + def)
	CounterBonus  int64    `json:"counterBonus"`  // permille
	MitigationCap int64    `json:"mitigationCap"` // permille
	Variance      int64    `json:"variance"`      // permille, +- around 1000
	HitCap        int64    `json:"hitCap"`        // permille of the target's max hp per hit; 0 = none
	StatLayers    []string `json:"statLayers"`
	DamageStages  []string `json:"damageStages"`
}

var (
	statNames   = []string{"hp", "atk", "def", "speed", "hit", "dodge", "crit", "critDmg", "dmgUp", "dmgDown"}
	layerNames  = []string{"flat", "percent", "passive", "status"}
	stageNames  = []string{"defense", "bonus", "counter", "crit", "mitigation", "variance", "cap"}
	eventNames  = []string{"battleStart", "roundStart", "roundEnd", "beforeAction", "afterAction", "onHit", "onCrit", "onDamaged", "onKill", "onDeath"}
	sides       = []string{"enemy", "ally", "self", "attacker", "victim"}
	areas       = []string{"", "any", "front", "middle", "back", "frontMiddle", "middleBack", "sameLane", "sameRow", "mostLane", "mostRow"}
	orders      = []string{"", "position", "random", "nearest", "lowestHP", "highestAtk", "highestSpeed", "lowestDef"}
	effectKinds = []string{"damage", "heal", "shield", "status", "dispel", "revive", "cast"}
	moveModes   = []string{"target", "lane", "center", "stay"}
)

type Mod struct {
	Stat     string `json:"stat"`
	Layer    string `json:"layer"`
	Add      int64  `json:"add,omitempty"`
	Permille int64  `json:"permille,omitempty"`
}

type Status struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Good        bool   `json:"good"`
	Rounds      int    `json:"rounds"`
	MaxStacks   int    `json:"maxStacks"`
	Dispellable bool   `json:"dispellable"`
	Control     bool   `json:"control,omitempty"` // the carrier loses its action
	DotPct      int64  `json:"dotPct,omitempty"`  // percent of the caster's attack when applied
	HotPct      int64  `json:"hotPct,omitempty"`
	Mods        []Mod  `json:"mods,omitempty"`
}

type Filter struct {
	Roles    []string `json:"roles,omitempty"`
	Elements []string `json:"elements,omitempty"`
	Status   string   `json:"status,omitempty"`
	HPBelow  int64    `json:"hpBelow,omitempty"` // permille
	HPAbove  int64    `json:"hpAbove,omitempty"`
	Dead     bool     `json:"dead,omitempty"`
}

// Take is a head count, or every candidate.
type Take int

const All Take = -1

func (t *Take) UnmarshalJSON(b []byte) error {
	if string(b) == `"all"` {
		*t = All
		return nil
	}
	var n int
	if err := json.Unmarshal(b, &n); err != nil || n < 1 || n > 9 {
		return errors.New(`take must be 1..9 or "all"`)
	}
	*t = Take(n)
	return nil
}

func (t Take) MarshalJSON() ([]byte, error) {
	if t == All {
		return []byte(`"all"`), nil
	}
	return json.Marshal(int(t))
}

// Group is drawn once per cast, in declaration order.
type Group struct {
	ID          string `json:"id"`
	Side        string `json:"side"`
	Area        string `json:"area,omitempty"`
	Order       string `json:"order,omitempty"`
	Filter      Filter `json:"filter,omitzero"`
	Take        Take   `json:"take"`
	TakePercent int    `json:"takePercent,omitempty"` // share of eligible targets, rounded up
	From        string `json:"from,omitempty"`
	Exclude     string `json:"exclude,omitempty"`
	Range       int    `json:"range,omitempty"` // real reach in cells; 0 = unlimited
}

type Effect struct {
	Kind          string `json:"kind"`
	Group         string `json:"group"`
	Pct           int64  `json:"pct,omitempty"`      // percent of the caster's attack
	TargetHP      int64  `json:"targetHP,omitempty"` // plus permille of the target's max hp
	Hits          int    `json:"hits,omitempty"`
	Chance        int    `json:"chance,omitempty"` // percent, default 100
	Status        string `json:"status,omitempty"`
	Count         int    `json:"count,omitempty"` // dispel
	Skill         string `json:"skill,omitempty"` // cast
	Bonus         int64  `json:"bonus,omitempty"` // permille against targets matching when
	When          Filter `json:"when,omitzero"`
	True          bool   `json:"true,omitempty"` // skips defense, bonuses, counter, mitigation
	IgnoreDefense bool   `json:"ignoreDefense,omitempty"`
	NoCrit        bool   `json:"noCrit,omitempty"`
	SureHit       bool   `json:"sureHit,omitempty"`
}

type Limit struct {
	PerAction int `json:"perAction,omitempty"`
	PerRound  int `json:"perRound,omitempty"`
	PerBattle int `json:"perBattle,omitempty"`
	Cooldown  int `json:"cooldown,omitempty"`
}

type Trigger struct {
	On       string `json:"on"`
	Who      string `json:"who,omitempty"` // self, ally (others), enemy, any: whose event it is
	Chance   int    `json:"chance,omitempty"`
	Self     Filter `json:"self,omitzero"` // condition on the owner
	Limit    Limit  `json:"limit,omitzero"`
	CanChain bool   `json:"canChain,omitempty"` // may react to another passive's result
}

// Move only drives the picture; it never changes who is hit.
type Move struct {
	Mode string `json:"mode"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

type Skill struct {
	ID            string          `json:"id"`
	Template      string          `json:"template,omitempty"` // source of a hero-specific rule
	Name          string          `json:"name"`
	Note          string          `json:"note,omitempty"`
	Desc          string          `json:"desc,omitempty"` // replaces the generated text shown to players
	Kind          string          `json:"kind"`           // normal, active, passive
	FirstRound    int             `json:"firstRound,omitempty"`
	Cooldown      int             `json:"cooldown,omitempty"`
	Priority      int             `json:"priority,omitempty"`
	IgnoreControl bool            `json:"ignoreControl,omitempty"`
	Mods          []Mod           `json:"mods,omitempty"`
	Trigger       *Trigger        `json:"trigger,omitempty"`
	Targets       []Group         `json:"targets,omitempty"`
	Effects       []Effect        `json:"effects,omitempty"`
	Move          map[string]Move `json:"move,omitempty"` // single, multi, all
}

type Unit struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	Role    string           `json:"role"`
	Element string           `json:"element"`
	Stats   map[string]int64 `json:"stats"`
	Mods    []Mod            `json:"mods,omitempty"`
	Skills  []string         `json:"skills"`
	Talents []string         `json:"talents,omitempty"`
}

// Left replaces units and skills for team A only, matched by id. Team B and saved opponents keep the originals.
type Left struct {
	Units  []Unit  `json:"units,omitempty"`
	Skills []Skill `json:"skills,omitempty"`
}

// Lineup is a saved opponent. The engine only checks it; a caller puts Team in TeamB to fight it.
type Lineup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Skip bool   `json:"skip,omitempty"`
	Team []Slot `json:"team"`
}

// MaxTalents is how many bonuses one unit may carry.
const MaxTalents = 3

// Talent is a pickable bonus, such as +20 speed.
type Talent struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Note string `json:"note,omitempty"`
	Mods []Mod  `json:"mods"`
}

type Slot struct {
	Unit string `json:"unit"`
	Cell int    `json:"cell"` // 1..9: 1-3 front, 4-6 middle, 7-9 back
}

// Parse rejects unknown fields and everything Validate finds.
func Parse(b []byte) (*Config, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	c := new(Config)
	if err := dec.Decode(c); err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("trailing data after the configuration")
	}
	return c, c.Validate()
}

// Validate reports every problem with its path, so the panel can list them all.
func (c *Config) Validate() error {
	var errs []error
	bad := func(path, format string, a ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", path, fmt.Sprintf(format, a...)))
	}
	rng := func(path string, v, lo, hi int64) {
		if v < lo || v > hi {
			bad(path, "must be %d..%d", lo, hi)
		}
	}
	oneOf := func(path, v string, list []string) {
		if !slices.Contains(list, v) {
			bad(path, "unknown value %q (expected %s)", v, strings.Join(list, " "))
		}
	}
	permutation := func(path string, got, want []string) {
		a, b := slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))
		if !slices.Equal(a, b) {
			bad(path, "must contain each of %s exactly once", strings.Join(want, " "))
		}
	}
	r := c.Rules
	rng("rules.maxRounds", int64(r.MaxRounds), 1, 100)
	rng("rules.chainDepth", int64(r.ChainDepth), 0, 16)
	rng("rules.defenseK", r.DefenseK, 1, 1_000_000)
	rng("rules.counterBonus", r.CounterBonus, 0, 10_000)
	rng("rules.mitigationCap", r.MitigationCap, 0, 1000)
	rng("rules.variance", r.Variance, 0, 999)
	rng("rules.hitCap", r.HitCap, 0, 1000)
	permutation("rules.statLayers", r.StatLayers, layerNames)
	permutation("rules.damageStages", r.DamageStages, stageNames)

	mods := func(path string, list []Mod) {
		for i, m := range list {
			p := fmt.Sprintf("%s[%d]", path, i)
			oneOf(p+".stat", m.Stat, statNames)
			oneOf(p+".layer", m.Layer, layerNames)
			rng(p+".permille", m.Permille, -1000, 100_000)
			rng(p+".add", m.Add, -1_000_000, 1_000_000)
		}
	}
	talents := map[string]bool{}
	for i, t := range c.Talents {
		p := fmt.Sprintf("talents[%d]", i)
		if t.ID == "" || talents[t.ID] {
			bad(p+".id", "empty or duplicate %q", t.ID)
		}
		talents[t.ID] = true
		if len(t.Mods) == 0 {
			bad(p+".mods", "needs at least one bonus")
		}
		mods(p+".mods", t.Mods)
	}
	statuses, skills, units := map[string]bool{}, map[string]Skill{}, map[string]bool{}
	for i, s := range c.Statuses {
		p := fmt.Sprintf("statuses[%d]", i)
		if s.ID == "" || statuses[s.ID] {
			bad(p+".id", "empty or duplicate %q", s.ID)
		}
		statuses[s.ID] = true
		rng(p+".rounds", int64(s.Rounds), 1, 100)
		rng(p+".maxStacks", int64(s.MaxStacks), 1, 99)
		rng(p+".dotPct", s.DotPct, 0, 10_000)
		rng(p+".hotPct", s.HotPct, 0, 10_000)
		mods(p+".mods", s.Mods)
	}
	for i, s := range c.Skills {
		if _, dup := skills[s.ID]; dup || s.ID == "" {
			bad(fmt.Sprintf("skills[%d].id", i), "empty or duplicate %q", s.ID)
		}
		skills[s.ID] = s
	}
	filter := func(path string, f Filter) {
		if f.Status != "" && !statuses[f.Status] {
			bad(path+".status", "unknown status %q", f.Status)
		}
		rng(path+".hpBelow", f.HPBelow, 0, 1000)
		rng(path+".hpAbove", f.HPAbove, 0, 1000)
	}
	checkSkill := func(p string, s Skill) {
		oneOf(p+".kind", s.Kind, []string{"normal", "active", "passive"})
		rng(p+".cooldown", int64(s.Cooldown), 0, 100)
		rng(p+".firstRound", int64(s.FirstRound), 0, 100)
		rng(p+".priority", int64(s.Priority), 0, 100)
		mods(p+".mods", s.Mods)
		if s.Kind != "passive" {
			if s.Trigger != nil || len(s.Mods) > 0 {
				bad(p, "only passives may have trigger or mods")
			}
			if len(s.Effects) == 0 {
				bad(p+".effects", "a %s skill needs an effect", s.Kind)
			}
		} else {
			if s.Cooldown+s.FirstRound+s.Priority != 0 {
				bad(p, "passives use trigger.limit, not cooldown, firstRound or priority")
			}
			if (s.Trigger == nil) != (len(s.Effects) == 0) {
				bad(p, "trigger and effects go together")
			}
			if s.Trigger == nil && len(s.Mods) == 0 {
				bad(p, "passive does nothing")
			}
		}
		if s.Kind == "normal" && s.Cooldown+s.FirstRound+s.Priority != 0 {
			bad(p, "a normal attack is always available")
		}
		event := ""
		if t := s.Trigger; t != nil {
			event = t.On
			oneOf(p+".trigger.on", t.On, eventNames)
			oneOf(p+".trigger.who", t.Who, []string{"", "self", "ally", "enemy", "any"})
			rng(p+".trigger.chance", int64(t.Chance), 0, 100)
			for _, n := range []int{t.Limit.PerAction, t.Limit.PerRound, t.Limit.PerBattle, t.Limit.Cooldown} {
				rng(p+".trigger.limit", int64(n), 0, 100)
			}
			filter(p+".trigger.self", t.Self)
		}
		hasParties := slices.Contains([]string{"onHit", "onCrit", "onDamaged", "onKill", "onDeath"}, event)
		seen, used := map[string]bool{}, map[string]bool{}
		for j, g := range s.Targets {
			gp := fmt.Sprintf("%s.targets[%d]", p, j)
			if g.ID == "" || seen[g.ID] {
				bad(gp+".id", "empty or duplicate %q", g.ID)
			}
			oneOf(gp+".side", g.Side, sides)
			oneOf(gp+".area", g.Area, areas)
			oneOf(gp+".order", g.Order, orders)
			rng(gp+".range", int64(g.Range), 0, 20)
			filter(gp+".filter", g.Filter)
			if g.Take == 0 {
				bad(gp+".take", `must be 1..9 or "all"`)
			}
			rng(gp+".takePercent", int64(g.TakePercent), 0, 100)
			if g.TakePercent != 0 && g.Take != All {
				bad(gp+".takePercent", "percentage requires take=all")
			}
			if (g.Side == "attacker" || g.Side == "victim") && !hasParties {
				bad(gp+".side", "%q needs a hit, damage, kill or death trigger", g.Side)
			}
			for _, ref := range []string{g.From, g.Exclude} {
				if ref != "" && !seen[ref] {
					bad(gp, "group %q must be declared earlier", ref)
				}
				used[ref] = true
			}
			seen[g.ID] = true
		}
		for j, e := range s.Effects {
			ep := fmt.Sprintf("%s.effects[%d]", p, j)
			oneOf(ep+".kind", e.Kind, effectKinds)
			if !seen[e.Group] {
				bad(ep+".group", "unknown group %q", e.Group)
			}
			used[e.Group] = true
			rng(ep+".pct", e.Pct, 0, 10_000)
			rng(ep+".targetHP", e.TargetHP, 0, 1000)
			rng(ep+".hits", int64(e.Hits), 0, 20)
			rng(ep+".chance", int64(e.Chance), 0, 100)
			rng(ep+".bonus", e.Bonus, -1000, 10_000)
			filter(ep+".when", e.When)
			switch e.Kind {
			case "damage", "heal", "shield", "revive":
				if e.Pct == 0 && e.TargetHP == 0 {
					bad(ep, "needs pct or targetHP")
				}
			case "status":
				if !statuses[e.Status] {
					bad(ep+".status", "unknown status %q", e.Status)
				}
			case "dispel":
				rng(ep+".count", int64(e.Count), 1, 99)
			case "cast":
				if k, ok := skills[e.Skill]; !ok || k.Kind == "passive" {
					bad(ep+".skill", "must name a normal or active skill, got %q", e.Skill)
				}
			}
		}
		for j, g := range s.Targets {
			if !used[g.ID] {
				bad(fmt.Sprintf("%s.targets[%d]", p, j), "group %q is never used", g.ID)
			}
		}
		for k, m := range s.Move {
			oneOf(p+".move", k, []string{"single", "multi", "all"})
			oneOf(p+".move."+k+".mode", m.Mode, moveModes)
			rng(p+".move."+k+".x", int64(m.X), -20, 20)
			rng(p+".move."+k+".y", int64(m.Y), -20, 20)
		}
	}
	for i, s := range c.Skills {
		checkSkill(fmt.Sprintf("skills[%d](%s)", i, s.ID), s)
	}
	checkUnit := func(p string, u Unit) {
		if len(u.Talents) > MaxTalents {
			bad(p+".talents", "at most %d, has %d", MaxTalents, len(u.Talents))
		}
		for i, id := range u.Talents {
			if !talents[id] || slices.Contains(u.Talents[:i], id) {
				bad(p+".talents", "unknown or repeated %q", id)
			}
		}
		mods(p+".mods", u.Mods)
		for k, v := range u.Stats {
			oneOf(p+".stats", k, statNames)
			rng(p+".stats."+k, v, 0, 1_000_000)
		}
		if u.Stats["hp"] < 1 {
			bad(p+".stats.hp", "must be positive")
		}
		normal := 0
		for _, id := range u.Skills {
			s, ok := skills[id]
			if !ok {
				bad(p+".skills", "unknown skill %q", id)
			}
			if s.Kind == "normal" {
				normal++
			}
		}
		if normal != 1 {
			bad(p+".skills", "needs exactly one normal attack, has %d", normal)
		}
	}
	for i, u := range c.Units {
		p := fmt.Sprintf("units[%d](%s)", i, u.ID)
		if u.ID == "" || units[u.ID] {
			bad(p+".id", "empty or duplicate %q", u.ID)
		}
		units[u.ID] = true
		checkUnit(p, u)
	}
	seenLeft := map[string]bool{}
	for i, s := range c.Left.Skills {
		p := fmt.Sprintf("left.skills[%d](%s)", i, s.ID)
		if o, ok := skills[s.ID]; !ok || seenLeft["s"+s.ID] {
			bad(p+".id", "must match one skill once, got %q", s.ID)
		} else if o.Kind != s.Kind {
			bad(p+".kind", "must stay %q like the original", o.Kind)
		}
		seenLeft["s"+s.ID] = true
		checkSkill(p, s)
	}
	for i, u := range c.Left.Units {
		p := fmt.Sprintf("left.units[%d](%s)", i, u.ID)
		if !units[u.ID] || seenLeft["u"+u.ID] {
			bad(p+".id", "must match one unit once, got %q", u.ID)
		}
		seenLeft["u"+u.ID] = true
		checkUnit(p, u)
	}
	team := func(name string, team []Slot) {
		cells := map[int]bool{}
		if len(team) == 0 || len(team) > 9 {
			bad(name, "needs 1..9 units")
		}
		for i, s := range team {
			p := fmt.Sprintf("%s[%d]", name, i)
			if !units[s.Unit] {
				bad(p+".unit", "unknown unit %q", s.Unit)
			}
			if s.Cell < 1 || s.Cell > 9 || cells[s.Cell] {
				bad(p+".cell", "must be a free cell 1..9, got %d", s.Cell)
			}
			cells[s.Cell] = true
		}
	}
	team("teamA", c.TeamA)
	team("teamB", c.TeamB)
	lineups := map[string]bool{}
	if len(c.Lineups) > 30 {
		bad("lineups", "at most 30, has %d", len(c.Lineups))
	}
	for i, l := range c.Lineups {
		p := fmt.Sprintf("lineups[%d](%s)", i, l.ID)
		if l.ID == "" || lineups[l.ID] {
			bad(p+".id", "empty or duplicate %q", l.ID)
		}
		lineups[l.ID] = true
		team(p+".team", l.Team)
	}
	return errors.Join(errs...)
}
