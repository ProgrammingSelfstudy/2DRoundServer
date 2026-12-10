package game

import (
	"encoding/json"
	"log"
	"math/rand"
	"sync"
	"time"

	"2droundserver/internal/store"
)

type peakPredictionView struct {
	Season   int64                       `json:"season"`
	Opens    int64                       `json:"opens"`
	First    int64                       `json:"first"`
	Next     int64                       `json:"next"`
	Now      int64                       `json:"now"`
	Matches  []store.PeakPredictionMatch `json:"matches"`
	Previous []store.PeakPredictionMatch `json:"previous"`
}

// Sunday evening, one match closes every five minutes starting at 20:05 China time.
func peakPredictionTimes(season time.Time) (open time.Time, first time.Time) {
	sunday := season.AddDate(0, 0, 6)
	return sunday.Add(19 * time.Hour), sunday.Add(20*time.Hour + 5*time.Minute)
}

func peakForecast(st *store.Store, role *store.Role, now time.Time) (peakPredictionView, error) {
	week := peakSeason(now)
	opens, first := peakPredictionTimes(week)
	next, _ := peakPredictionTimes(week.AddDate(0, 0, 7))
	view := peakPredictionView{Season: week.Unix(), Opens: opens.Unix(), First: first.Unix(), Next: next.Unix(), Now: now.Unix()}
	if err := advancePeakPredictions(st, role.SrvID, now); err != nil {
		return view, err
	}
	var err error
	view.Matches, err = st.PeakPredictionSchedule(role.SrvID, view.Season, role.RID)
	if err != nil {
		return view, err
	}
	if len(view.Matches) == 0 && !now.Before(opens) && now.Before(first) {
		if err := schedulePeakPredictions(st, role.SrvID, view.Season, first.Unix()); err != nil {
			return view, err
		}
		view.Matches, err = st.PeakPredictionSchedule(role.SrvID, view.Season, role.RID)
		if err != nil {
			return view, err
		}
	}
	view.Previous, err = st.PeakPredictionSchedule(role.SrvID, week.AddDate(0, 0, -7).Unix(), role.RID)
	return view, err
}

// RunPeakPredictions creates scheduled rounds even while no players have the
// panel open, and catches up completed rounds after a gateway restart.
func RunPeakPredictions(st *store.Store, realm string, logger *log.Logger, stop <-chan struct{}) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		now := time.Now()
		week := peakSeason(now)
		open, first := peakPredictionTimes(week)
		if !now.Before(open) && now.Before(first) {
			existing, err := st.PeakPredictionSchedule(realm, week.Unix(), 0)
			if err == nil && len(existing) == 0 {
				err = schedulePeakPredictions(st, realm, week.Unix(), first.Unix())
			}
			if err != nil {
				logger.Printf("peak predictions schedule: %v", err)
			}
		}
		if err := advancePeakPredictions(st, realm, now); err != nil {
			logger.Printf("peak predictions settlement: %v", err)
		}
		select {
		case <-stop:
			return
		case <-tick.C:
		}
	}
}

func schedulePeakPredictions(st *store.Store, realm string, season, first int64) error {
	players, err := st.PeakPredictionRoster(realm, season)
	if err != nil || len(players) < 2 {
		return err
	}
	var pairs [][2]store.PeakPredictionSide
	for i, a := range players {
		for _, b := range players[i+1:] {
			pairs = append(pairs, [2]store.PeakPredictionSide{a, b})
		}
	}
	random := rand.New(rand.NewSource(season))
	random.Shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
	matches := make([]store.PeakPredictionMatch, store.PeakPredictionRounds)
	for i := range matches {
		pair := pairs[i%len(pairs)]
		if (i/len(pairs)+i%len(pairs))%2 != 0 {
			pair[0], pair[1] = pair[1], pair[0]
		}
		matches[i] = store.PeakPredictionMatch{Season: season, Round: int64(i + 1), Closes: first + int64(300*i), A: pair[0], B: pair[1]}
	}
	return st.SavePeakPredictionSchedule(realm, matches)
}

// Concurrent clients can observe the same deadline. Only the store commits a
// result, in the same transaction as the replay and the eligible perfect picks.
var peakPredictionMu sync.Mutex

func advancePeakPredictions(st *store.Store, realm string, now time.Time) error {
	peakPredictionMu.Lock()
	defer peakPredictionMu.Unlock()
	due, err := st.DuePeakPredictions(realm, now.Unix())
	if err != nil {
		return err
	}
	for _, match := range due {
		var a, b peakLineup
		if err := json.Unmarshal([]byte(match.A.Lineup), &a); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(match.B.Lineup), &b); err != nil {
			return err
		}
		team, objects := sideUnits(match.A.RID, realm, a.Slots, a.Type, partnersByID(a.Partners), true)
		foes, opposing := sideUnits(match.B.RID, realm, b.Slots, b.Type, partnersByID(b.Partners), false)
		seed := match.Season*131 + match.Round*997 + match.A.RID*17 + match.B.RID
		rounds, won, sim := playDuel(team, foes, rand.New(rand.NewSource(seed)), maxFightRounds)
		intro := arenaFightIntro(match.A.Name, match.B.Name, a.Type, b.Type, 1, len(team), append(objects, opposing...))
		record, err := encodeFightReplay(combatArena,
			replaySide{RID: match.A.RID, SrvID: realm, Name: match.A.Name, Form: a.Type, Power: match.A.Power},
			replaySide{RID: match.B.RID, SrvID: realm, Name: match.B.Name, Form: b.Type, Power: match.B.Power},
			intro, rounds, won, match.Closes, replayDetails{Map: fightMap, Sim: sim}, nil)
		if err != nil {
			return err
		}
		if err := st.SettlePeakPrediction(realm, match, 2-int64(b2i(won)), now.Unix(), record); err != nil {
			return err
		}
	}
	return nil
}
