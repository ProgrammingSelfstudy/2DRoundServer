// Package skill loads immutable battle skill definitions and resolves their targets.
package skill

import (
	"fmt"
	"io/fs"
	"iter"
	"path"
	"strings"
)

type Cast struct {
	IgnoreControl bool `json:"ignoreControl"`
	FirstRound    int  `json:"firstRound"`
	Cooldown      int  `json:"cooldown"`
	Priority      int  `json:"priority"`
}

// TargetGroup selects from living units or a previously declared group.
type TargetGroup struct {
	ID      string `json:"id" required:"true"`
	Side    string `json:"side" enum:"enemy ally self attacker victim"`
	Area    string `json:"area" enum:"any front middle back frontMiddle middleBack row column mostRow mostColumn"`
	Index   int    `json:"index"` // one-based row or column
	Anchor  string `json:"anchor" enum:"caster attacker victim"`
	Order   string `json:"order" enum:"position front random lowestHP highestAttack highestSpeed lowestDefense"`
	Filter  Filter `json:"filter"`
	Take    take   `json:"take" required:"true"`
	From    string `json:"from"`
	Exclude string `json:"exclude"`
}

type Filter struct {
	Careers []int64 `json:"careers"`
	Camps   []int64 `json:"camps"`
	HasBuff int64   `json:"hasBuff"`
	MinHP   *int64  `json:"minHPPermille"`
	MaxHP   *int64  `json:"maxHPPermille"`
}

type Buff struct {
	Bid      int64  `json:"bid" required:"true"`
	Kind     string `json:"kind" required:"true" enum:"stun dot shield atk_down atk_up dmg_up crit_up crit_dmg_up dmg_reduce speed_up speed_down regen other"`
	Pct      int64  `json:"pct"`
	Rounds   int    `json:"rounds" required:"true"`
	Base     string `json:"base" enum:"atk maxhp target_maxhp"`
	Stack    bool   `json:"stack"`
	Negative bool   `json:"negative"`
	Keep     bool   `json:"keep"`
}

const (
	Damage  = "damage"
	Heal    = "heal"
	AddBuff = "addBuff"
	Purge   = "purge"
)

// Effect and Buff contain values only. A caller may keep or change the copy it receives.
type Effect struct {
	ID        string `json:"id"`
	Kind      string `json:"kind" required:"true"`
	Group     string `json:"group" required:"true"`
	EffectBid int64  `json:"effectBid" required:"true"`
	School    string `json:"school" enum:"physical magic none"`
	AttachTo  string `json:"attachTo"`
	AtkPct    int64  `json:"atkPct"`
	Hits      int    `json:"hits"`
	Buff      Buff   `json:"buff"`
	Chance    int64  `json:"chance"` // percent per target
	Count     int    `json:"count"`
	Verified  bool   `json:"verified" required:"true"`
	Reason    string `json:"reason"`
}

type definition struct {
	SkillBid int64         `json:"skillBid" required:"true"`
	Kind     string        `json:"kind" required:"true" enum:"active normal"`
	Cast     Cast          `json:"cast"`
	Targets  []TargetGroup `json:"targets" required:"true"`
	Effects  []Effect      `json:"effects" required:"true"`
	Verified bool          `json:"verified" required:"true"`
	Reason   string        `json:"reason"`
}

// SkillDefinition never exposes its backing slices.
type SkillDefinition struct{ data *definition }

func (d SkillDefinition) SkillBid() int64 { return d.data.SkillBid }
func (d SkillDefinition) Kind() string    { return d.data.Kind }
func (d SkillDefinition) Cast() Cast      { return d.data.Cast }
func (d SkillDefinition) Effects() iter.Seq[Effect] {
	return func(yield func(Effect) bool) {
		for _, e := range d.data.Effects {
			if !yield(e) {
				return
			}
		}
	}
}

// Snapshot is a value handle to a read-only catalog. Its zero value is empty.
type Snapshot struct{ byID map[int64]SkillDefinition }

func (s Snapshot) Lookup(id int64) (SkillDefinition, bool) {
	d, ok := s.byID[id]
	return d, ok
}

// Load validates the whole directory before returning a usable snapshot.
func Load(files fs.FS, dir string) (Snapshot, error) {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return Snapshot{}, err
	}
	s := Snapshot{byID: make(map[int64]SkillDefinition)}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		name := path.Join(dir, entry.Name())
		b, err := fs.ReadFile(files, name)
		if err != nil {
			return Snapshot{}, err
		}
		d, err := Decode(b)
		if err != nil {
			return Snapshot{}, fmt.Errorf("%s: %w", name, err)
		}
		if _, exists := s.Lookup(d.SkillBid()); exists {
			return Snapshot{}, fmt.Errorf("%s: $.skillBid: duplicate %d", name, d.SkillBid())
		}
		s.byID[d.SkillBid()] = d
	}
	return s, nil
}
