package game

import (
	_ "embed"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"time"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// exptasks.json is the client's advanced-trial task table (tools/extract_exptasks.py).
//
//go:embed data/exptasks.json
var expTasksJSON []byte

type expTaskDef struct {
	Name    string     `json:"name"`
	Desc    string     `json:"desc"`
	Hide    int        `json:"hide"`
	Lev     int        `json:"lev"`
	Type    int        `json:"type"`
	Rewards [][2]int64 `json:"rewards"`
}

var expTaskTable = func() map[int64]expTaskDef {
	var f struct {
		Tasks map[int64]expTaskDef `json:"tasks"`
	}
	if err := json.Unmarshal(expTasksJSON, &f); err != nil || len(f.Tasks) == 0 {
		panic("game: bad exptasks.json")
	}
	return f.Tasks
}()

// expTaskOpenLev is the client's experience_open_limit: the trials open at this level.
const expTaskOpenLev = 55

// expTaskGoal identifies the server record and threshold behind an available trial.
type expTaskGoal struct {
	measure string
	target  int64
}

var expTaskGoals = map[int64]expTaskGoal{
	40000: {"tower", 300}, 40010: {"tower", 600},
	41000: {"trial.pvp6", 3}, 41010: {"trial.pvp4", 3},
	42000: {"champ32", 3}, 42010: {"champ8", 2}, 42020: {"champFirst", 1},
	42100: {"weeklyPlayed", 1}, 42110: {"weekly64", 3}, 42120: {"weekly8", 2}, 42130: {"weeklyFirst", 1},
	42200: {"peakPlayed", 1}, 42210: {"peak64", 3}, 42220: {"peak8", 2}, 42230: {"peakFirst", 1},
	43000: {"trial.poison", 1500000}, 43010: {"trial.poison", 3000000},
	43110: {"trial.bleed", 1500000}, 43120: {"trial.bleed", 3000000},
	43210: {"trial.burn", 1500000}, 43220: {"trial.burn", 3000000},
	44000: {"trial.guild_boss_max", 1500000}, 44010: {"trial.guild_boss_max", 3000000}, 44020: {"trial.guild_boss_max", 5000000},
	45000: {"trial.guildWarWon", 10}, 45010: {"trial.guildWarWon", 50}, 45020: {"trial.guildWarWon", 100},
	46000: {"endless", 300}, 46010: {"endless", 450}, 46020: {"endless", 600}, 46030: {"endless", 900},
	46800: {"third", 5}, 46810: {"third", 10}, 46820: {"third", 15}, 46830: {"third", 20}, 46840: {"third", 30},
	47000: {"planes1", 3}, 47010: {"planes2", 3}, 47020: {"planes3", 3}, 47030: {"planes4", 5}, 47040: {"planes5", 5},
	48000: {"superArtifact", 10}, 48010: {"legendArtifact", 10}, 49000: {"crossRealmFriends", 10},
	50000: {"skyFloor", 40}, 50010: {"skyFloor", 70}, 50020: {"skyFloor", 90},
	50110: {"skyGuard", 500}, 50120: {"skyGuard", 2000}, 50130: {"skyGuard", 5000},
	51000: {"ladderWins", 100}, 51010: {"ladderWins", 300}, 51020: {"ladderWins", 600},
	51110: {"ladder20", 1}, 51120: {"ladderFirst", 1},
	52000: {"power", 1000000}, 52010: {"power", 2000000}, 52020: {"power", 3500000},
	53000: {"star10", 5}, 53010: {"star11", 5},
	53110: {"camp1star10", 3}, 53120: {"camp1star11", 1},
	53210: {"camp2star10", 3}, 53220: {"camp2star11", 1},
	53310: {"camp3star10", 3}, 53320: {"camp3star11", 1},
	53410: {"camp4star10", 3}, 53420: {"camp4star11", 1},
	53510: {"camp5star10", 3}, 53520: {"camp5star11", 1},
	53610: {"trial.champPerfectPick", 1},
	53620: {"trial.weeklyPerfectPick", 1}, 53630: {"trial.peakPerfectPick", 1},
	53710: {"star13", 1},
	75000: {"trial.talent1", 10}, 75010: {"trial.talent2", 10}, 75020: {"trial.talent3", 10},
	76000: {"territoryBest", 6}, 76010: {"territoryAllSix", 5},
	76110: {"territoryBest", 10}, 76120: {"territoryAllTen", 5},
	76210: {"territoryTop10", 3}, 76220: {"territoryTop3", 3},
	77000: {"eliteWins", 100}, 77010: {"eliteWins", 1000},
	77110: {"eliteTier", 7}, 77120: {"eliteTier", 10},
	77210: {"elite10", 1}, 77220: {"eliteFirst", 1},
	77310: {"trial.kingPlayed", 1},
	78000: {"trial.legendPerfect", 12}, 78010: {"trial.legendPerfect", 24}, 78020: {"trial.legendPerfect", 36},
	80000: {"crossWins", 100}, 80010: {"crossWins", 1000}, 80020: {"crossWins", 2500},
	80110: {"cross10", 1}, 80120: {"crossFirst", 1},
	90010: {"artifactSwiftness", 1}, 90020: {"artifactCombo", 1},
	90030: {"trial.friendFiveStar", 3}, 90040: {"trial.normalFiveStar", 3},
	90050: {"trial.redbagBest", 3},
	90080: {"trial.balance", 100}, 90090: {"trial.redbagDiamonds", 50001}, 90110: {"trial.paidDiamonds", 100000},
	90060: {"trial.guildDonated", 30000}, 90070: {"skyGuess", 100}, 90100: {"testRealmBoss", 5},
	100010: {"trial.teamWon", 100}, 100020: {"trial.teamLed", 100}, 100030: {"trial.teamTwo", 75},
	100040: {"trial.teamTop5", 3}, 100050: {"trial.teamFirst", 1},
	100060: {"trial.teamSweepLead", 25}, 100070: {"trial.teamSweepLast", 25},
}

func expTaskValues(st *store.Store, role *store.Role, now time.Time, h5 bool) (map[string]int64, error) {
	rid := role.RID
	if h5 {
		if err := advancePeakPredictions(st, role.SrvID, now); err != nil {
			return nil, err
		}
	}
	values, err := st.TrialCounters(rid)
	if err != nil {
		return nil, err
	}
	artifacts, err := st.ArtifactsOf(rid)
	if err != nil {
		return nil, err
	}
	ledger, err := st.RoleItems(rid)
	if err != nil {
		return nil, err
	}
	rememberArtifactTrials(artifacts)
	values["superArtifact"] = artifactAcquired(artifacts, ledger, 10454)
	values["legendArtifact"] = artifactAcquired(artifacts, ledger, 10455)
	values["artifactSwiftness"] = int64(b2i(artifacts.TrialSwiftness))
	values["artifactCombo"] = int64(b2i(artifacts.TrialCombo))
	values["crossRealmFriends"], err = st.CountCrossRealmFriends(rid, role.SrvID)
	if err != nil {
		return nil, err
	}
	if err := readRedbagTrials(st, role, now, values); err != nil {
		return nil, err
	}
	if role.Lev >= 105 {
		trial, err := readLocalTrial(st, rid)
		if err != nil {
			return nil, err
		}
		values["trial.legendPerfect"] = int64(trial.perfectChapters())
	}
	tower, err := st.StarTowerOf(rid)
	if err != nil {
		return nil, err
	}
	heroes, err := st.PartnersOf(rid)
	if err != nil {
		return nil, err
	}
	roster, err := rolePlayablePartners(st, rid, heroes, h5)
	if err != nil {
		return nil, err
	}
	var power rolePowerState
	var endless endState
	var planes pfState
	var legacyPlanes plState
	var sky advState
	var ladder ladderRole
	var champ, weekly champRole
	if _, err := st.LoadState(rid, "role_power", &power); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, endlessModule, &endless); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, pfModule, &planes); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, plModule, &legacyPlanes); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, advModule, &sky); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, ladderModule, &ladder); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, champModule, &champ); err != nil {
		return nil, err
	}
	if _, err := st.LoadState(rid, "crosschamp", &weekly); err != nil {
		return nil, err
	}
	peak, err := st.PeakTrialProgress(role.SrvID, peakSeason(now).Unix(), rid)
	if err != nil {
		return nil, err
	}
	values["tower"] = tower.MaxTower
	values["power"] = max(power.Max, rolePower(roster))
	if mode := endless.Modes["1"]; mode != nil {
		values["endless"] = mode.Max
	}
	values["third"] = max(planes.ThirdFloorClears, int64(b2i(planes.Cleared["3"])))
	for mapID := 1; mapID <= 5; mapID++ {
		key := strconv.Itoa(mapID)
		values["planes"+key] = max(legacyPlanes.FullClears[key], int64(b2i(legacyPlanes.CanReward[key])))
	}
	values["skyFloor"], values["skyGuard"], values["skyGuess"] = max(sky.HighestFloor, sky.Floor, sky.PassID), sky.TrialGuardKills, sky.TrialGuessWins
	values["ladderWins"], values["ladder20"], values["ladderFirst"] = ladder.trialWins(), rankProgress(ladder.BestFinal, 20), rankProgress(ladder.BestFinal, 1)
	values["champ32"], values["champ8"], values["champFirst"] = max(champ.TrialTop32, rankProgress(champ.Best, 32)), max(champ.TrialTop8, rankProgress(champ.Best, 8)), rankProgress(champ.Best, 1)
	values["weeklyPlayed"] = max(weekly.TrialPlayed, int64(b2i(weekly.Best > 0)))
	values["weekly64"], values["weekly8"], values["weeklyFirst"] = max(weekly.TrialTop64, rankProgress(weekly.Best, 64)),
		max(weekly.TrialTop8, rankProgress(weekly.Best, 8)), rankProgress(weekly.Best, 1)
	values["peakPlayed"], values["peak64"], values["peak8"], values["peakFirst"] = peak.Played, peak.Top64, peak.Top8, peak.First

	var limits leState
	if _, err := st.LoadState(rid, leModule, &limits); err != nil {
		return nil, err
	}
	values["testRealmBoss"] = limits.BestFullClear
	if limits.Order > leLevels {
		values["testRealmBoss"] = max(limits.Diff, limits.BestFullClear)
	}
	if role.Lev >= 90 {
		var territory elementState
		if _, err := st.LoadState(rid, elementModule, &territory); err != nil {
			return nil, err
		}
		for _, stage := range territory.Cleared {
			values["territoryBest"] = max(values["territoryBest"], stage)
		}
		values["territoryAllSix"], values["territoryAllTen"] = territory.weekTrialProgress(now)
		values["territoryTop10"], values["territoryTop3"], err = st.TerritoryTrialProgress(role.SrvID, homeWeek(now), rid)
		if err != nil {
			return nil, err
		}
	}
	if role.Lev >= 100 {
		var elite eliteRole
		if _, err := st.LoadState(rid, eliteModule, &elite); err != nil {
			return nil, err
		}
		values["eliteWins"], values["eliteTier"] = elite.Wins, elite.BestFinalLevel
		values["elite10"], values["eliteFirst"] = rankProgress(elite.BestFinalRank, 10), rankProgress(elite.BestFinalRank, 1)
	}
	if role.Lev >= 115 {
		var cross caBoard
		if _, err := st.LoadGlobal(role.SrvID, caModule, &cross); err != nil {
			return nil, err
		}
		if player := cross.Roles[rid]; player != nil {
			values["crossWins"] = max(player.TrialWins, player.Wins)
			values["cross10"], values["crossFirst"] = rankProgress(player.BestFinal, 10), rankProgress(player.BestFinal, 1)
		}
	}
	for _, h := range heroes {
		for _, learned := range h.Talents {
			unlock := talentUnlock(learned.SkillID)
			for tier := int64(1); tier <= min(unlock.Tier, 3); tier++ {
				measure := "talent" + strconv.FormatInt(tier, 10)
				key := "trialEvent." + measure + "." + unlock.Event(h.PartnerID)
				if values[key] == 0 {
					values["trial."+measure]++
					values[key] = 1
				}
			}
		}
		camp := strconv.Itoa(partnerTable[h.BID].Camp)
		for _, star := range []int{10, 11, 13} {
			key := "star" + strconv.Itoa(star)
			if h.Star >= star {
				values[key]++
				values["camp"+camp+key]++
			}
		}
	}
	return values, nil
}

func rankProgress(rank, limit int64) int64 {
	return int64(b2i(rank > 0 && rank <= limit))
}

func expTaskIDs(lev int) []int64 {
	ids := make([]int64, 0, len(expTaskTable))
	for id, t := range expTaskTable {
		if t.Lev <= lev {
			ids = append(ids, id)
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func expTaskMessage(id int64, vals map[string]int64) proto.Message {
	g := expTaskGoals[id]
	value := vals[g.measure]
	done := b2i(g.target > 0 && value >= g.target)
	return proto.Message{"id": id, "finish": done * questDone, "end_time": 0, "finish_time": 0,
		"progress": []proto.Message{{"id": 1, "finish": done, "target": 0, "target_val": g.target, "value": min(value, g.target)}}}
}

// RegisterExpTask registers the advanced trials: 25810 (the list: open ones with their progress,
// taken ones with the time they were taken), 25811 pushes changes (nothing is pushed here) and
// 25812 takes a finished one's reward.
func RegisterExpTask(r *gateway.Router, st *store.Store) {
	// the original pushes the open trials with the city (the taken ones only come with 25810)
	r.OnEnter(func(s *gateway.Session, _ proto.Message) error {
		role := s.Role()
		if role == nil || role.Lev < expTaskOpenLev {
			return nil
		}
		vals, err := expTaskValues(st, role, s.Now(), isH5RoleSession(s))
		if err != nil {
			return err
		}
		done, err := st.FeatsClaimed(role.RID)
		if err != nil {
			return err
		}
		feats := []proto.Message{}
		for _, id := range expTaskIDs(int(role.Lev)) {
			if !done[id] {
				feats = append(feats, expTaskMessage(id, vals))
			}
		}
		return s.Send(25811, proto.Message{"feat_list": feats})
	})
	r.Handle(25810, func(s *gateway.Session, _ proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		if fresh, err := st.RoleByID(role.RID); err == nil { // the level may have changed since login
			role = fresh
		}
		out := proto.Message{"feat_list": []proto.Message{}, "finish_list": []proto.Message{}}
		if role.Lev >= expTaskOpenLev {
			vals, err := expTaskValues(st, role, s.Now(), isH5RoleSession(s))
			if err != nil {
				return err
			}
			done, err := st.FeatsClaimed(role.RID)
			if err != nil {
				return err
			}
			feats, finished := []proto.Message{}, []proto.Message{}
			for _, id := range expTaskIDs(int(role.Lev)) {
				if !done[id] {
					feats = append(feats, expTaskMessage(id, vals))
					continue
				}
				at := vals["exptask_"+strconv.FormatInt(id, 10)]
				finished = append(finished, proto.Message{"id": id, "finish_time": at})
			}
			out["feat_list"], out["finish_list"] = feats, finished
		}
		return s.Send(25810, out)
	})
	r.Handle(25812, func(s *gateway.Session, req proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		if fresh, err := st.RoleByID(role.RID); err == nil { // the level may have changed since login
			role = fresh
		}
		id := req.Int("id")
		reply := func(code int, msg string, at int64) error {
			return s.Send(25812, proto.Message{"code": code, "msg": msg, "id": id, "finish_time": at})
		}
		t, ok := expTaskTable[id]
		if !ok || role.Lev < expTaskOpenLev || int(role.Lev) < t.Lev {
			return reply(0, "任务不存在", 0)
		}
		if _, supported := expTaskGoals[id]; !supported {
			return reply(0, "本服暂未开放该任务", 0)
		}
		vals, err := expTaskValues(st, role, s.Now(), isH5RoleSession(s))
		if err != nil {
			return err
		}
		if taken := vals["exptask_"+strconv.FormatInt(id, 10)]; taken != 0 {
			return reply(0, "奖励已领取", taken)
		}
		if expTaskMessage(id, vals).Int("finish") == 0 {
			return reply(0, "任务尚未完成", 0)
		}
		assets, items := map[int64]int64{}, map[int64]int64{}
		for _, g := range t.Rewards {
			splitGains([]sellGain{{g[0], g[1]}}, 1, assets, items)
		}
		now := s.Now().Unix()
		if err := st.ClaimExpFeat(role.RID, id, now, assets, items); err != nil {
			if errors.Is(err, store.ErrConflict) {
				return reply(0, "奖励已领取", 0)
			}
			return err
		}
		if err := reply(1, "领取成功", now); err != nil {
			return err
		}
		if err := sendAssets(s, st, role.RID); err != nil {
			return err
		}
		return sendBackpack(s, st)
	})
}
