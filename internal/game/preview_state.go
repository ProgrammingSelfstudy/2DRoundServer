package game

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"sync"
	"time"
)

// A forecast reads an immutable snapshot. Playing the forecast adopts its successor.
// The cache holds training fights only and is deliberately independent of player data.
type trainingState struct {
	Team              []TeamSlot              `json:",omitempty"`
	Participants      map[int64]*teamProgress `json:",omitempty"`
	MaxByPos          map[int64]int64
	Hero              int64
	Star, Round, Step int
	Enabled           []int64
	Marks             []trainingMark
	Uses              map[string]int
	Health            map[int64]int64
	MaxHP             int64
	Native            []trainingBuff
	Book              []byte
}
type trainingMark struct {
	Owner            int64 `json:",omitempty"`
	Source, Pos      int64
	Name             string
	Stacks, Cap, End int
	Mods             map[string]int64
	Shield, Tick     int64
	Base, Polarity   string
	Keep             bool
}
type trainingBuff struct {
	Pos, Caster, Bid, ID, Pct, Atk, HP, Flat int64
	Kind, Base                               string
	Remain, First                            int
	Negative, Keep                           bool
}
type storedTraining struct {
	raw  []byte
	last time.Time
}

var trainingCache = struct {
	sync.Mutex
	m map[string]storedTraining
}{m: make(map[string]storedTraining)}

func getTraining(key string) (trainingState, error) {
	if key == "" {
		return trainingState{Round: 1, Uses: map[string]int{}}, nil
	}
	trainingCache.Lock()
	x, ok := trainingCache.m[key]
	if ok {
		x.last = time.Now()
		trainingCache.m[key] = x
	}
	trainingCache.Unlock()
	if !ok {
		return trainingState{}, fmt.Errorf("训练战场已过期，请重置战场")
	}
	var s trainingState
	err := json.Unmarshal(x.raw, &s)
	return s, err
}
func saveTraining(s trainingState) string {
	raw, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	hash := sha256.Sum256(raw)
	key := hex.EncodeToString(hash[:16])
	trainingCache.Lock()
	defer trainingCache.Unlock()
	if len(trainingCache.m) >= 2048 {
		oldest := time.Now()
		drop := ""
		for k, v := range trainingCache.m {
			if v.last.Before(oldest) {
				oldest = v.last
				drop = k
			}
		}
		delete(trainingCache.m, drop)
	}
	trainingCache.m[key] = storedTraining{raw, time.Now()}
	return key
}
func (s *trainingState) prune(ids []int64) {
	s.Marks = slices.DeleteFunc(s.Marks, func(m trainingMark) bool { return m.Source != 0 && !slices.Contains(ids, m.Source) })
	for key := range s.Uses {
		var id int64
		if _, err := fmt.Sscanf(key, "%d/", &id); err == nil && !slices.Contains(ids, id) {
			delete(s.Uses, key)
		}
	}
}
