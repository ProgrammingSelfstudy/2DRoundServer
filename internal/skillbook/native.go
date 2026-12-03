package skillbook

import "maps"

// NativeTuning adjusts the main effect of one game skill grade. Its original
// effect IDs, statuses, animations, passives and cooldown still belong to the game.
type NativeTuning struct {
	RuleVersion  int             `json:"ruleVersion,omitempty"`
	Mode         string          `json:"mode"` // all, count, percent
	Order        string          `json:"order"`
	Count        int             `json:"count"`
	Percent      int             `json:"percent"`
	Damage       int64           `json:"damage"` // percent of caster attack
	Heal         int64           `json:"heal"`
	TargetHP     int64           `json:"targetHP"` // additional percent of target maximum HP
	Cost         int64           `json:"cost"`     // percent of caster maximum HP, per cast
	Cap          int64           `json:"cap"`      // multiple of caster attack
	Chase        bool            `json:"chase"`
	StatusChance map[int64]int64 `json:"statusChance,omitempty"`
}

func PercentCount(eligible, percent int) int { return (eligible*percent + 99) / 100 }

func (l *Library) WithNative(bid int64, tuning *NativeTuning) *Library {
	next := *l
	next.Native = maps.Clone(l.Native)
	if tuning == nil {
		delete(next.Native, bid)
	} else {
		if next.Native == nil {
			next.Native = make(map[int64]NativeTuning)
		}
		saved := *tuning
		saved.StatusChance = maps.Clone(tuning.StatusChance)
		next.Native[bid] = saved
	}
	return &next
}
