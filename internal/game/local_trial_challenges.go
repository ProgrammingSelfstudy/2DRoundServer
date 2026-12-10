package game

import (
	"errors"
	"fmt"
	"time"

	"2droundserver/internal/proto"

	"2droundserver/internal/store"
)

const (
	localTrialModule = "local_trials"
	legendChapters   = 36
)

type localTrialResult struct {
	Replay  int64  `json:"replay"`
	Foe     string `json:"foe"`
	Won     bool   `json:"won"`
	Perfect bool   `json:"perfect"`
}

type localTrialState struct {
	KingDay           int64            `json:"kingDay"`
	KingWins          int64            `json:"kingWins"`
	KingLast          localTrialResult `json:"kingLast"`
	LegendCleared     int64            `json:"legendCleared"`
	LegendStars       uint64           `json:"legendStars"`
	LegendLast        localTrialResult `json:"legendLast"`
	LegendLastChapter int64            `json:"legendLastChapter"`
}

func readLocalTrial(st *store.Store, rid int64) (localTrialState, error) {
	var state localTrialState
	_, err := st.LoadState(rid, localTrialModule, &state)
	return state, err
}

func (d localTrialState) perfectChapters() int {
	for i := 0; i < legendChapters; i++ {
		if d.LegendStars&(uint64(1)<<i) == 0 {
			return i
		}
	}
	return legendChapters
}

// The local ladder adds a guard every nine chapters, with independent stat curves.
func trialGuards(chapter int64, king bool) ([]fightUnit, []proto.Message) {
	count := min(5, 2+(chapter-1)/9)
	if king {
		count = 3
	}
	units := make([]fightUnit, 0, count)
	objects := make([]proto.Message, 0, count)
	for i := int64(0); i < count; i++ {
		lev := 35 + chapter*3
		m := monsterDef{Bid: 101011, Name: "守关斥候", Camp: 1 + i, Career: 1, Lev: lev}
		if i == 0 {
			m.Name = "守关先锋"
		}
		unit, obj := monsterOf(m, int(i))
		unit.hp = (260 + 35*chapter) * lev
		unit.maxHP = unit.hp
		unit.atk = (45 + 5*chapter) * lev / 10
		unit.def = lev * (3 + chapter/8)
		unit.baseSpeed = 85 + chapter*2 + i*5
		obj["hp"], obj["hp_max"] = unit.hp, unit.hp
		units = append(units, unit)
		objects = append(objects, obj)
	}
	return units, objects
}

func playLocalTrial(st *store.Store, role *store.Role, now time.Time, king bool, chapter int64) (localTrialResult, error) {
	fights := fightServiceOf(st)
	formKind := int64(formDrama)
	if king {
		formKind = formArenaDefense
	}
	team, objects, form, err := fights.teamSideFor(role, formKind, true)
	if err != nil {
		return localTrialResult{}, err
	}
	if len(team) == 0 {
		return localTrialResult{}, errNoHeroes
	}
	if king {
		chapter = 12
	}
	foes, targets := trialGuards(chapter, king)
	rival := replaySide{Name: fmt.Sprintf("传奇挑战 · 第 %d 章", chapter), SrvID: role.SrvID, Form: 1}
	if king {
		rival.Name = "王座守卫"
		candidates, err := st.H5ArenaTrialTop(role.SrvID, 100, 12)
		if err != nil {
			return localTrialResult{}, err
		}
		for _, candidate := range candidates {
			other, err := st.RoleByID(candidate.RID)
			if err != nil {
				return localTrialResult{}, err
			}
			if other.AccountID == role.AccountID {
				continue
			}
			lineup, err := h5FormationTeamOf(st, other.RID, formArenaDefense)
			if err != nil {
				return localTrialResult{}, err
			}
			units, entries := sideUnits(other.RID, other.SrvID, lineup.form.Slots, lineup.form.FormationType, lineup.byID, false)
			if len(units) == 0 {
				continue
			}
			foes, targets = units, entries
			rival.RID, rival.Name, rival.Lev, rival.Face, rival.Form = other.RID, other.Name, int64(other.Lev), int64(other.FaceID), lineup.form.FormationType
			_, rival.Power = describeArenaLineup(lineup.form.Slots, lineup.byID)
			break
		}
	}
	intro := arenaFightIntro(role.Name, rival.Name, form.FormationType, rival.Form, 1, len(team), append(objects, targets...))
	rounds, won, sim := simulateFight(team, foes, newRng(), maxFightRounds, true, king)
	out := localTrialResult{Foe: rival.Name, Won: won, Perfect: !king && won && len(sim.alive(true)) == len(team)}
	replay, err := encodeFightReplay(combatArena,
		replaySide{RID: role.RID, SrvID: role.SrvID, Name: role.Name, Lev: int64(role.Lev), Face: int64(role.FaceID), Form: form.FormationType},
		rival, intro, rounds, won, now.Unix(), replayDetails{Map: fightMap, Stage: chapter, Sim: sim}, nil)
	if err != nil {
		return out, err
	}
	err = st.AdminTransaction(func(tx *store.Store) error {
		state, err := readLocalTrial(tx, role.RID)
		if err != nil {
			return err
		}
		if king && state.KingDay == dayKey(now) {
			return store.ErrConflict
		}
		if !king && (chapter < 1 || chapter > legendChapters || chapter > state.LegendCleared+1) {
			return store.ErrConflict
		}
		out.Replay, err = tx.AddReplay(replay)
		if err != nil {
			return err
		}
		sides := finalTrialCombat(rounds)
		if err := tx.RecordTrialBattle(role.RID, sides[0]); err != nil {
			return err
		}
		if king {
			state.KingDay, state.KingLast = dayKey(now), out
			state.KingWins += int64(b2i(won))
			if err := tx.RecordTrialEvent(role.RID, "kingPlayed", itoa64(state.KingDay)); err != nil {
				return err
			}
		} else {
			state.LegendLast, state.LegendLastChapter = out, chapter
			if won {
				state.LegendCleared = max(state.LegendCleared, chapter)
			}
			if out.Perfect {
				state.LegendStars |= uint64(1) << (chapter - 1)
			}
		}
		return tx.SaveState(role.RID, localTrialModule, state)
	})
	if err != nil {
		return localTrialResult{}, err
	}
	return out, nil
}

func localTrialAvailability(state localTrialState, now time.Time, king bool, chapter int64) string {
	switch {
	case king && state.KingDay == dayKey(now):
		return "今天已完成王者赛"
	case !king && (chapter < 1 || chapter > legendChapters || chapter > state.LegendCleared+1):
		return "请先通过前面的章节"
	}
	return ""
}

func localTrialError(err error) string {
	switch {
	case errors.Is(err, store.ErrConflict):
		return "挑战状态已更新，请刷新"
	case errors.Is(err, errNoHeroes):
		return "请先设置出战阵容"
	}
	return ""
}

func init() {
	registerAdminModule(AdminModule{Key: localTrialModule, Title: "H5 王者赛与传奇挑战", Window: "60726–60727", Scope: "role", New: adminState[localTrialState]})
}
