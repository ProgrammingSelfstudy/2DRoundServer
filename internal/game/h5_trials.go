package game

import (
	"errors"
	"time"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

const (
	trialForecast = iota + 1
	trialTerritory
	trialKing
	trialLegend
	trialTalents
	trialArtifacts
	trialRedbags
)

func RegisterH5Trials(r *gateway.Router, st *store.Store) {
	access := func(s *gateway.Session, kind int64) (*store.Role, string, error) {
		if !isH5RoleSession(s) {
			return nil, "请登录 H5 角色", nil
		}
		role, err := st.RoleByID(s.Role().RID)
		if err != nil {
			return nil, "", err
		}
		level := 55
		switch kind {
		case trialTerritory:
			level = 90
		case trialKing:
			level = 100
		case trialLegend:
			level = 105
		case trialRedbags:
			level = 18
		}
		if role.Lev < level {
			return nil, itoa64(int64(level)) + "级开启", nil
		}
		return role, "", nil
	}
	r.Handle(proto.H5TrialView, func(s *gateway.Session, req proto.Message) error {
		reply := func(message string, data any) error { return sendCompetition(s, proto.H5TrialView, message, data) }
		kind := req.Int("kind")
		role, msg, err := access(s, kind)
		if err != nil || role == nil {
			if err != nil {
				return err
			}
			return reply(msg, nil)
		}
		now := s.Now()
		var data any
		switch kind {
		case trialForecast:
			data, err = peakForecast(st, role, now)
		case trialTerritory:
			data, err = territoryTrialView(st, role, now)
		case trialKing, trialLegend:
			var state localTrialState
			state, err = readLocalTrial(st, role.RID)
			data = map[string]any{"state": state, "today": dayKey(now), "perfect": state.perfectChapters(), "chapters": legendChapters}
		case trialTalents:
			data, err = h5TrialTalents(st, role.RID, req.Int("argument"))
		case trialArtifacts:
			data, err = h5TrialArtifacts(st, role.RID, req.Int("argument"))
		case trialRedbags:
			data, err = h5TrialRedbags(st, role, now)
		default:
			return reply("历练入口无效", nil)
		}
		if reason, ok := PayMsg(err); ok {
			return reply(reason, nil)
		}
		if err != nil {
			return err
		}
		return reply("", data)
	})
	r.Handle(proto.H5TrialAction, func(s *gateway.Session, req proto.Message) error {
		reply := func(message string, data any) error { return sendCompetition(s, proto.H5TrialAction, message, data) }
		kind := req.Int("kind")
		role, msg, err := access(s, kind)
		if err != nil || role == nil {
			if err != nil {
				return err
			}
			return reply(msg, nil)
		}
		now := s.Now()
		switch kind {
		case trialForecast:
			season := peakSeason(now).Unix()
			if req.Int("season") != season {
				return reply("该赛季已结束", nil)
			}
			if err := st.SavePeakPredictionPick(role.SrvID, season, req.Int("target"), role.RID, req.Int("choice"), now.Unix()); err != nil {
				if errors.Is(err, store.ErrConflict) {
					return reply("该场竞猜已截止或尚未开放", nil)
				}
				return err
			}
			return reply("", nil)
		case trialKing, trialLegend:
			king, chapter := kind == trialKing, req.Int("target")
			if fightServiceOf(st).hasFight(s, role.RID) {
				return reply("请先结束当前战斗", nil)
			}
			state, err := readLocalTrial(st, role.RID)
			if err != nil {
				return err
			}
			if msg := localTrialAvailability(state, now, king, chapter); msg != "" {
				return reply(msg, nil)
			}
			out, err := playLocalTrial(st, role, now, king, chapter)
			if msg := localTrialError(err); msg != "" {
				return reply(msg, nil)
			}
			if err != nil {
				return err
			}
			return reply("", out)
		default:
			return reply("历练操作无效", nil)
		}
	})
}

func territoryTrialView(st *store.Store, role *store.Role, now time.Time) (any, error) {
	week := homeWeek(now)
	ranks, err := st.TerritoryTrialRanks(role.SrvID, week, role.RID)
	if err != nil {
		return nil, err
	}
	top10, top3, err := st.TerritoryTrialProgress(role.SrvID, week, role.RID)
	if err != nil {
		return nil, err
	}
	var state elementState
	if _, err := st.LoadState(role.RID, elementModule, &state); err != nil {
		return nil, err
	}
	state.settle(now.Unix())
	p, err := loadPrivileges(st, role.RID)
	if err != nil {
		return nil, err
	}
	if p.active(elementPrivilege, now) && state.GiftDay != dayNo(now) {
		state.Count += elementCfg.Const["challenge_free"]
	}
	bases := []map[string]any{}
	for _, base := range elementCfg.Bases {
		if base.openOn(now) {
			group := base.groupOf(now)
			stage := state.nextBoss(group)
			reqs := elementCfg.byKey[[2]int64{group, stage}].Limit
			bases = append(bases, map[string]any{"id": base.Type, "name": base.Name, "stage": stage, "requires": reqs})
		}
	}
	return map[string]any{"rankings": ranks, "role": role.RID, "top10": top10, "top3": top3, "bases": bases,
		"attempts": state.Count, "closes": peakSeason(now).AddDate(0, 0, 7).Unix()}, nil
}
