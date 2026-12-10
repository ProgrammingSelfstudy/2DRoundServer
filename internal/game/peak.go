package game

import (
	"encoding/json"
	"errors"
	"math/rand"
	"time"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

const peakOpenLevel = 55

func peakSeason(t time.Time) time.Time {
	t = t.In(dayZone)
	midnight := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, dayZone)
	daysSinceMonday := (int(t.Weekday()) + 6) % 7
	return midnight.AddDate(0, 0, -daysSinceMonday)
}

type peakLineup struct {
	Type     int64
	Slots    []store.FormationSlot
	Partners []store.Partner
}

type peakView struct {
	Season    int64               `json:"season"`
	End       int64               `json:"end"`
	Role      int64               `json:"role"`
	Own       *store.PeakEntrant  `json:"own"`
	Standings []store.PeakEntrant `json:"standings"`
	Recent    []store.PeakMatch   `json:"recent"`
	Rewards   []store.PeakReward  `json:"rewards"`
}

func RegisterPeak(r *gateway.Router, st *store.Store) {
	roleFor := func(s *gateway.Session) (*store.Role, error) {
		if role := s.Role(); role != nil && isH5RoleSession(s) {
			return st.RoleByID(role.RID)
		}
		return nil, nil
	}
	r.Handle(proto.H5PeakView, func(s *gateway.Session, _ proto.Message) error {
		role, err := roleFor(s)
		if err != nil {
			return err
		}
		if role == nil || role.Lev < peakOpenLevel {
			return sendCompetition(s, proto.H5PeakView, "55级开启巅峰赛", nil)
		}
		start := peakSeason(s.Now())
		season := start.Unix()
		view := peakView{Season: season, End: start.AddDate(0, 0, 7).Unix(), Role: role.RID}
		view.Own, err = st.PeakEntrant(role.SrvID, season, role.RID)
		if err != nil {
			return err
		}
		if view.Own != nil {
			view.Own.Rank, err = st.PeakRank(role.SrvID, season, view.Own)
			if err != nil {
				return err
			}
		}
		view.Standings, err = st.PeakStandings(role.SrvID, season, role.RID, role.AccountID, 40)
		if err != nil {
			return err
		}
		view.Recent, err = st.PeakRecent(role.SrvID, role.RID, 12)
		if err != nil {
			return err
		}
		view.Rewards, err = st.PeakRewards(role.SrvID, season, role.RID)
		if err != nil {
			return err
		}
		return sendCompetition(s, proto.H5PeakView, "", view)
	})
	r.Handle(proto.H5PeakAction, func(s *gateway.Session, req proto.Message) error {
		reply := func(msg string, data any) error { return sendCompetition(s, proto.H5PeakAction, msg, data) }
		role, err := roleFor(s)
		if err != nil {
			return err
		}
		if role == nil || role.Lev < peakOpenLevel {
			return reply("55级开启巅峰赛", nil)
		}
		season := peakSeason(s.Now()).Unix()
		requested := req.Int("season")
		switch req.Int("action") {
		case 1:
			if season != requested {
				return reply("赛季已更新，请刷新", nil)
			}
			return savePeakLineup(s, st, role, season)
		case 2:
			if season != requested {
				return reply("赛季已更新，请刷新", nil)
			}
			return playPeakMatch(s, st, role, season, req.Int("opponent"))
		case 3:
			reward, err := st.ClaimPeakReward(role.SrvID, season, requested, role.RID)
			if errors.Is(err, store.ErrNotFound) {
				return reply("该赛季没有可领取的奖励", nil)
			}
			if err != nil {
				return err
			}
			if err := sendAssets(s, st, role.RID); err != nil {
				return err
			}
			return reply("", reward)
		default:
			return reply("巅峰赛操作无效", nil)
		}
	})
}

func savePeakLineup(s *gateway.Session, st *store.Store, role *store.Role, season int64) error {
	if _, err := starterGrant(st, role); err != nil {
		return err
	}
	team, err := h5FormationTeamOf(st, role.RID, formArenaDefense)
	if err != nil {
		return err
	}
	if len(team.form.Slots) == 0 {
		return sendCompetition(s, proto.H5PeakAction, "竞技场防守阵容中没有可出战英雄", nil)
	}
	snapshot := peakLineup{Type: team.form.FormationType, Slots: team.form.Slots}
	for _, slot := range team.form.Slots {
		snapshot.Partners = append(snapshot.Partners, team.byID[slot.PartnerID])
	}
	bytes, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if err := st.SavePeakEntrant(role.SrvID, season, role.RID, rolePower(snapshot.Partners), string(bytes)); err != nil {
		return err
	}
	return sendCompetition(s, proto.H5PeakAction, "", nil)
}

func playPeakMatch(s *gateway.Session, st *store.Store, role *store.Role, season, opponent int64) error {
	reply := func(msg string, data any) error { return sendCompetition(s, proto.H5PeakAction, msg, data) }
	if opponent <= 0 || opponent == role.RID {
		return reply("请选择本服的其他参赛玩家", nil)
	}
	a, err := st.PeakEntrant(role.SrvID, season, role.RID)
	if err != nil {
		return err
	}
	if a == nil {
		return reply("请先报名", nil)
	}
	b, err := st.PeakEntrant(role.SrvID, season, opponent)
	if err != nil {
		return err
	}
	if b == nil || b.RoleStatus != 1 || a.AccountID == b.AccountID {
		return reply("该玩家当前无法接受挑战", nil)
	}
	previous, err := st.PeakMatch(role.SrvID, season, role.RID, opponent)
	if err != nil {
		return err
	}
	if previous != nil {
		previous.Foe = b.Name
		return reply("", previous)
	}
	foe, err := st.RoleByID(opponent)
	if err != nil {
		return err
	}
	var attack, defense peakLineup
	if err := json.Unmarshal([]byte(a.Lineup), &attack); err != nil {
		return err
	}
	if err := json.Unmarshal([]byte(b.Lineup), &defense); err != nil {
		return err
	}
	team, objects := ownFightSide(role, attack.Type, attack.Slots, partnersByID(attack.Partners))
	foes, targetObjects := sideUnits(foe.RID, foe.SrvID, defense.Slots, defense.Type, partnersByID(defense.Partners), false)
	if len(team) == 0 || len(foes) == 0 {
		return reply("参赛阵容为空，请重新报名", nil)
	}
	if err := attachSkillBook(st, team, true); err != nil {
		return err
	}
	now := s.Now()
	rounds, won, sim := playDuel(team, foes, rand.New(rand.NewSource(now.UnixNano())), maxFightRounds)
	winner := opponent
	if won {
		winner = role.RID
	}
	intro := arenaFightIntro(role.Name, foe.Name, attack.Type, defense.Type, 1, len(team), append(objects, targetObjects...))
	record, err := encodeFightReplay(combatArena,
		replaySide{RID: role.RID, SrvID: role.SrvID, Name: role.Name, Lev: int64(role.Lev), Face: int64(role.FaceID), Form: attack.Type, Power: a.Power},
		replaySide{RID: foe.RID, SrvID: role.SrvID, Name: foe.Name, Lev: int64(foe.Lev), Face: int64(foe.FaceID), Form: defense.Type, Power: b.Power},
		intro, rounds, won, now.Unix(), replayDetails{Map: fightMap, Sim: sim}, nil)
	if err != nil {
		return err
	}
	if peakSeason(s.Now()).Unix() != season {
		return reply("赛季已结束，请刷新", nil)
	}
	replay, err := st.SettlePeakMatch(role.SrvID, season, winner, a, b, record, finalTrialCombat(rounds))
	if errors.Is(err, store.ErrConflict) {
		previous, err := st.PeakMatch(role.SrvID, season, role.RID, opponent)
		if err != nil {
			return err
		}
		if previous != nil {
			previous.Foe = b.Name
			return reply("", previous)
		}
		return reply("参赛阵容已变化，请刷新后重试", nil)
	}
	if err != nil {
		return err
	}
	return reply("", store.PeakMatch{Season: season, Winner: winner, Replay: replay, At: now.Unix(), Foe: b.Name})
}
