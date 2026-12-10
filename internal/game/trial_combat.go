package game

import (
	"strings"

	"2droundserver/internal/store"
)

const (
	balanceRound = 8
	trialPoison  = 1
	trialBleed   = 2
	trialBurn    = 3
)

func trialDamageType(r buffRule) uint8 {
	if r.Kind != "dot" {
		return 0
	}
	switch {
	case strings.Contains(r.Name, "毒"):
		return trialPoison
	case strings.Contains(r.Name, "流血") || strings.Contains(r.Name, "出血"):
		return trialBleed
	case strings.Contains(r.Name, "灼烧") || strings.Contains(r.Name, "神火"):
		return trialBurn
	}
	return 0
}

func (f *fightSim) activateBalance() {
	for i := range f.units {
		f.units[i].balance = true
	}
	f.trial[0].Balance, f.trial[1].Balance = true, true
}

func (f *fightSim) recordTrialDamage(ours bool, kind uint8, damage int64) {
	side := &f.trial[b2i(!ours)]
	switch kind {
	case trialPoison:
		side.Poison += damage
	case trialBleed:
		side.Bleed += damage
	case trialBurn:
		side.Burn += damage
	}
}

// Trial stats are attached to the last live round and are absent from decoded
// replays. Playback therefore has no effect on a role's progress.
func finalTrialCombat(rounds []fightRound) [2]store.TrialBattleSide {
	if len(rounds) > 0 && rounds[len(rounds)-1].trial != nil {
		return *rounds[len(rounds)-1].trial
	}
	return [2]store.TrialBattleSide{}
}

func (f *FightService) recordTrialResult(rid int64, rounds []fightRound) error {
	return f.Store.RecordTrialBattle(rid, finalTrialCombat(rounds)[0])
}
