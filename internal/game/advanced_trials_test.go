package game

import (
	"encoding/json"
	"errors"
	"math/rand"
	"testing"
	"time"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func trialRequirement(t *testing.T, c *client, id int64) proto.Message {
	t.Helper()
	c.send(25810, proto.Message{})
	for _, task := range c.waitFor(25810).Arr("feat_list") {
		if task.Int("id") == id {
			progress := task.Arr("progress")
			if len(progress) == 1 {
				return progress[0]
			}
		}
	}
	t.Fatalf("no progress for advanced trial %d", id)
	return nil
}

func TestAllAdvancedTrialsHaveRequirements(t *testing.T) {
	for id := range expTaskTable {
		if goal := expTaskGoals[id]; goal.measure == "" || goal.target <= 0 {
			t.Fatalf("trial %d is inactive: %+v", id, goal)
		}
	}
}

func TestH5LocalChallengesCommitReplayProgressAndRewards(t *testing.T) {
	e := newEnv(t, time.Minute)
	e.setNow(time.Date(2026, 12, 7, 11, 0, 0, 0, dayZone))
	c, role := enterH5Guild(e, "local-trial", "闯关玩家")
	if err := e.st.SetRoleLevel(role.RID, 105); err != nil {
		t.Fatal(err)
	}
	if _, err := starterGrant(e.st, role); err != nil {
		t.Fatal(err)
	}
	heroes, err := e.st.Summon(role.RID, store.SummonResult{Seeds: []store.PartnerSeed{
		{BID: 20501, Star: 13}, {BID: 30506, Star: 13}, {BID: 10505, Star: 13}, {BID: 70532, Star: 13}, {BID: 90527, Star: 13},
	}})
	if err != nil || len(heroes) != 5 {
		t.Fatalf("endgame roster: %+v, %v", heroes, err)
	}
	form := store.Formation{Type: formDrama, FormationType: 1}
	for i, hero := range heroes {
		if err := e.st.UpgradePartner(role.RID, hero.PartnerID, hero.Lev, hero.BreakLev, 300, 6, nil, nil); err != nil {
			t.Fatal(err)
		}
		form.Slots = append(form.Slots, store.FormationSlot{Pos: int64(i + 1), PartnerID: hero.PartnerID})
	}
	if err := e.st.SaveFormation(role.RID, form); err != nil {
		t.Fatal(err)
	}
	c.send(proto.H5TrialAction, proto.Message{"kind": trialLegend, "target": 2})
	if r := c.waitFor(proto.H5TrialAction); r.Int("code") != 0 {
		t.Fatalf("chapter two opened before chapter one: %v", r)
	}
	r := readCompetition[localTrialResult](t, c, proto.H5TrialAction, proto.Message{"kind": trialKing})
	if r.Replay < 1 || r.Foe == "" {
		t.Fatalf("King match did not settle: %+v", r)
	}
	c.send(proto.H5TrialAction, proto.Message{"kind": trialKing})
	if retry := c.waitFor(proto.H5TrialAction); retry.Int("code") != 0 {
		t.Fatalf("played twice on the same day: %v", retry)
	}
	for chapter := 1; chapter <= legendChapters; chapter++ {
		r := readCompetition[localTrialResult](t, c, proto.H5TrialAction, proto.Message{"kind": trialLegend, "target": chapter})
		if !r.Perfect || r.Replay <= 0 {
			t.Fatalf("a fully levelled team must be able to perfect chapter %d: %+v", chapter, r)
		}
	}
	for _, id := range []int64{77310, 78000, 78010, 78020} {
		if progress := trialRequirement(t, c, id); progress.Int("value") != progress.Int("target_val") {
			t.Fatalf("trial %d progress: %v", id, progress)
		}
		c.send(25812, proto.Message{"id": id})
		if reply := c.waitFor(25812); reply.Int("code") != 1 {
			t.Fatalf("trial %d claim: %v", id, reply)
		}
	}
	trials, err := e.st.TrialCounters(role.RID)
	if err != nil || trials["trial.kingPlayed"] != 1 {
		t.Fatalf("daily King match counted more than once: %v %v", trials, err)
	}
}

func TestH5PeakForecastClosesAndCreditsAllFourteenActualOutcomes(t *testing.T) {
	e := newEnv(t, time.Minute)
	now := time.Date(2026, 12, 13, 19, 0, 0, 0, dayZone)
	e.setNow(now)
	c, a := enterH5Guild(e, "forecast-a", "竞猜甲")
	other, b := enterH5Guild(e, "forecast-b", "竞猜乙")
	for _, role := range []*store.Role{a, b} {
		if err := e.st.SetRoleLevel(role.RID, 55); err != nil {
			t.Fatal(err)
		}
	}
	season := peakSeason(now).Unix()
	for _, cl := range []*client{c, other} {
		readCompetition[struct{}](t, cl, proto.H5PeakAction, proto.Message{"action": 1, "season": season})
	}
	view := readCompetition[peakPredictionView](t, c, proto.H5TrialView, proto.Message{"kind": trialForecast})
	if len(view.Matches) != store.PeakPredictionRounds {
		t.Fatalf("peak prediction slate: %+v", view)
	}
	pending, err := e.st.DuePeakPredictions(a.SrvID, view.First+60*60*2)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range pending {
		var left, right peakLineup
		if err := json.Unmarshal([]byte(m.A.Lineup), &left); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(m.B.Lineup), &right); err != nil {
			t.Fatal(err)
		}
		atk, _ := sideUnits(m.A.RID, a.SrvID, left.Slots, left.Type, partnersByID(left.Partners), true)
		def, _ := sideUnits(m.B.RID, a.SrvID, right.Slots, right.Type, partnersByID(right.Partners), false)
		seed := m.Season*131 + m.Round*997 + m.A.RID*17 + m.B.RID
		_, won, _ := playDuel(atk, def, rand.New(rand.NewSource(seed)), maxFightRounds)
		choice := 2 - int64(b2i(won))
		req := proto.Message{"kind": trialForecast, "season": season, "target": m.Round, "choice": choice}
		readCompetition[struct{}](t, c, proto.H5TrialAction, req)
		if m.Round > 1 {
			readCompetition[struct{}](t, other, proto.H5TrialAction, req)
		}
	}
	locked := readCompetition[peakPredictionView](t, c, proto.H5TrialView, proto.Message{"kind": trialForecast})
	for _, m := range locked.Matches {
		if m.Winner != 0 || m.Replay != 0 || m.Pick == 0 {
			t.Fatalf("the answer leaked before the deadline: %+v", m)
		}
	}
	e.setNow(time.Unix(view.Matches[len(view.Matches)-1].Closes, 0))
	c.send(proto.H5TrialAction, proto.Message{"kind": trialForecast, "season": season, "target": 14, "choice": 1})
	if reply := c.waitFor(proto.H5TrialAction); reply.Int("code") != 0 {
		t.Fatalf("accepted a pick after deadline: %v", reply)
	}
	if trial := trialRequirement(t, c, 53630); trial.Int("value") != 1 {
		t.Fatalf("all picks correct: %v", trial)
	}
	if trial := trialRequirement(t, other, 53630); trial.Int("value") != 0 {
		t.Fatalf("a missing match counts as perfect: %v", trial)
	}
	settled := readCompetition[peakPredictionView](t, c, proto.H5TrialView, proto.Message{"kind": trialForecast})
	for _, m := range settled.Matches {
		if m.Winner != m.Pick || m.Replay <= 0 {
			t.Fatalf("settled result or replay missing: %+v", m)
		}
	}
}

func TestTrialDamageUsesActualHPAndBattleMaximum(t *testing.T) {
	e := newEnv(t, time.Minute)
	_, role := enterH5Guild(e, "trial-dots", "战斗历练")
	hit := fightUnit{ours: true, hp: 100, maxHP: 100}
	victim := fightUnit{hp: 100, maxHP: 100}
	f := fightSim{units: []fightUnit{hit, victim}, duel: true, round: balanceRound, rng: rand.New(rand.NewSource(1))}
	f.activateBalance()
	for _, buff := range []buffRule{
		{Bid: 21502, Kind: "dot", Name: "中毒", Pct: 45, Base: "flat", Rounds: 2, Chance: 100},
		{Bid: 21301, Kind: "dot", Name: "流血", Pct: 30, Base: "flat", Rounds: 2, Chance: 100},
		{Bid: 21001, Kind: "dot", Name: "灼烧", Pct: 60, Base: "flat", Rounds: 2, Chance: 100},
	} {
		f.addBuff(&f.units[0], &f.units[1], buff)
	}
	f.startOfRound()
	if f.trial[0] != (store.TrialBattleSide{Poison: 45, Bleed: 30, Burn: 25, Balance: true}) {
		t.Fatalf("damage stats must clamp overkill: %+v", f.trial)
	}
	if got := f.units[0].effectiveHealing(100); got != 70 {
		t.Fatalf("balance mode does not change healing: %d", got)
	}
	if err := e.st.RecordTrialBattle(role.RID, f.trial[0]); err != nil {
		t.Fatal(err)
	}
	if err := e.st.RecordTrialBattle(role.RID, store.TrialBattleSide{Poison: 20}); err != nil {
		t.Fatal(err)
	}
	trials, err := e.st.TrialCounters(role.RID)
	if err != nil || trials["trial.poison"] != 45 || trials["trial.bleed"] != 30 || trials["trial.burn"] != 25 || trials["trial.balance"] != 1 {
		t.Fatalf("per-battle records: %v (%v)", trials, err)
	}
}

func TestTrialPayCreditsOnlyConfirmedDiamondsAndNoDuplicate(t *testing.T) {
	e := newEnv(t, time.Minute)
	c, role := enterH5Guild(e, "trial-pay", "充值历练")
	if err := e.st.SetRoleLevel(role.RID, 55); err != nil {
		t.Fatal(err)
	}
	order, err := e.st.CreatePayOrder(store.PayOrder{RID: role.RID, SrvID: role.SrvID, ChargeID: 1, AmountCents: 100})
	if err != nil {
		t.Fatal(err)
	}
	if progress := trialRequirement(t, c, 90110); progress.Int("value") != 0 {
		t.Fatalf("pending order counted: %v", progress)
	}
	if _, err := e.st.ConfirmPayOrder(order.OrderNo, "fixture", "", 0, map[int64]int64{3: 100000}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.ConfirmPayOrder(order.OrderNo, "fixture", "", 0, map[int64]int64{3: 100000}, nil); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("payment confirmation repeat: %v", err)
	}
	if progress := trialRequirement(t, c, 90110); progress.Int("value") != 100000 || progress.Int("finish") != 1 {
		t.Fatalf("payment trial: %v", progress)
	}
	trials, _ := e.st.TrialCounters(role.RID)
	if trials["trial.paidDiamonds"] != 100000 {
		t.Fatalf("duplicate credit: %v", trials)
	}
}

func TestAdvancedTrialsUseLiveTalentArtifactAndFriendData(t *testing.T) {
	e := newEnv(t, time.Minute)
	c, role := enterH5Guild(e, "trial-inventory", "战技天赋")
	if err := e.st.SetRoleLevel(role.RID, 55); err != nil {
		t.Fatal(err)
	}
	heroes, err := e.st.Summon(role.RID, store.SummonResult{Seeds: []store.PartnerSeed{{BID: 20501, Star: 6}}})
	if err != nil || len(heroes) != 1 {
		t.Fatalf("hero: %v %v", heroes, err)
	}
	pid := heroes[0].PartnerID
	items := map[int64]int64{10454: 10, 10455: 10}
	assets := map[int64]int64{}
	const skill = 700061
	splitGains(gains(talent.Learn[skill].Cost), 1, assets, items)
	second := talent.Level[skill]
	splitGains(gains(second.Cost), 1, assets, items)
	splitGains(gains(talent.Level[second.Next].Cost), 1, assets, items)
	if err := e.st.Exchange(role.RID, nil, nil, assets, items); err != nil {
		t.Fatal(err)
	}
	c.send(11096, proto.Message{"partner_id": pid, "pos": 1, "skill_id": 700061})
	if r := c.waitFor(11096); r.Int("result") != 1 {
		t.Fatalf("learned: %v", r)
	}
	for i := 0; i < 2; i++ {
		c.send(11097, proto.Message{"partner_id": pid, "pos": 1})
		if r := c.waitFor(11097); r.Int("result") != 1 {
			t.Fatalf("upgraded: %v", r)
		}
	}
	art, err := loadArtifacts(e.st, role.RID)
	if err != nil || len(art.Pieces) < 2 {
		t.Fatalf("artifact inventory: %+v, %v", art, err)
	}
	art.Pieces[0].Pending, art.Pieces[1].Pending = []int64{700075, 700305}, []int64{750202, 750002}
	if err := e.st.SaveArtifacts(role.RID, art); err != nil {
		t.Fatal(err)
	}
	ids := []proto.Message{}
	for _, a := range art.Pieces[:2] {
		c.send(11034, proto.Message{"artifact_id": a.ID, "type": 1})
		if r := c.waitFor(11034); r.Int("result") != 1 {
			t.Fatalf("save artifact: %v", r)
		}
		ids = append(ids, proto.Message{"id": a.ID})
	}
	c.send(11035, proto.Message{"artifact_id": ids})
	if r := c.waitFor(11035); r.Int("result") != 1 {
		t.Fatalf("decompose artifact: %v", r)
	}
	for id, want := range map[int64]int64{48000: 10, 48010: 10, 75000: 1, 75010: 1, 75020: 1, 90010: 1, 90020: 1} {
		if p := trialRequirement(t, c, id); p.Int("value") != want {
			t.Fatalf("trial %d advanced to %v, want %d", id, p, want)
		}
	}
	account, err := e.st.CreateAccount(store.PlatformH5, "trial-friend-remote", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.EnsureServer(store.Server{SrvID: "symlf_2", Name: "测试二区", Status: 1}); err != nil {
		t.Fatal(err)
	}
	remote, err := e.st.CreateRole(account.ID, "symlf_2", "跨服友人", 0, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	c.send(13314, proto.Message{"name": remote.Name})
	ranks := c.waitFor(13314).Arr("role_list")
	if len(ranks) != 1 || ranks[0].Int("rid") != remote.RID || ranks[0].Str("srv_id") != remote.SrvID {
		t.Fatalf("shared-realm player missing from search: %v", ranks)
	}
	if err := e.st.RequestFriend(remote.RID, role.RID); err != nil {
		t.Fatal(err)
	}
	if p := trialRequirement(t, c, 49000); p.Int("value") != 0 {
		t.Fatalf("unaccepted cross-realm friend counted: %v", p)
	}
	c.send(13305, proto.Message{"rid": remote.RID, "srv_id": remote.SrvID, "agreed": 1})
	if reply := c.waitFor(13305); reply.Int("code") != 1 {
		t.Fatalf("accepted cross-realm friend: %v", reply)
	}
	if p := trialRequirement(t, c, 49000); p.Int("value") != 1 {
		t.Fatalf("accepted friend progress: %v", p)
	}
	c.send(13307, proto.Message{"rid": remote.RID, "srv_id": remote.SrvID})
	if r := c.waitFor(13307); r.Int("code") != 1 {
		t.Fatalf("remove cross-realm friend: %v", r)
	}
	if p := trialRequirement(t, c, 49000); p.Int("value") != 0 {
		t.Fatalf("removed friend still counts: %v", p)
	}
}

func TestAdvancedTerritoryProgressUsesFinishedWeeksAndStableRank(t *testing.T) {
	e := newEnv(t, time.Minute)
	monday := time.Date(2026, 12, 7, 0, 0, 0, 0, dayZone)
	e.setNow(monday.Add(5 * time.Minute))
	c, role := enterH5Guild(e, "trial-territory", "领地挑战")
	if err := e.st.SetRoleLevel(role.RID, 90); err != nil {
		t.Fatal(err)
	}
	for i := 0; i <= 3; i++ {
		at := monday.AddDate(0, 0, -7*i)
		for j := int64(1); j <= 3; j++ {
			if err := e.st.SaveTerritoryTrialScore(role.SrvID, homeWeek(at), role.RID+100+j, 20, at.Unix()+j); err != nil {
				t.Fatal(err)
			}
		}
		score := int64(20)
		if i%2 == 1 {
			score = 21
		}
		if err := e.st.SaveTerritoryTrialScore(role.SrvID, homeWeek(at), role.RID, score, at.Unix()+10); err != nil {
			t.Fatal(err)
		}
	}
	for id, want := range map[int64]int64{76210: 3, 76220: 2} {
		if p := trialRequirement(t, c, id); p.Int("value") != want {
			t.Fatalf("finished ranking %d: %v", id, p)
		}
	}
}

func TestGuildTrialCountsActualSentAmountAndFinalBest(t *testing.T) {
	e := newEnv(t, 100*time.Hour)
	now := time.Date(2026, 12, 7, 11, 0, 0, 0, dayZone)
	e.setNow(now)
	a, ra := enterH5Guild(e, "trial-red-sender", "发放红包")
	b, rb := enterH5Guild(e, "trial-red-claim", "领取红包")
	for _, role := range []*store.Role{ra, rb} {
		if err := e.st.SetRoleLevel(role.RID, 55); err != nil {
			t.Fatal(err)
		}
	}
	guild, err := e.st.CreateGuild(store.Guild{SrvID: ra.SrvID, Name: "红包测试", LeaderRID: ra.RID}, now.Unix(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.JoinGuild(guild, rb.RID, now.Unix(), 30); err != nil {
		t.Fatal(err)
	}
	if err := e.st.Exchange(ra.RID, nil, nil, nil, map[int64]int64{10801: 2}); err != nil {
		t.Fatal(err)
	}
	send := proto.Message{"type": 2, "num": 1, "loss_type": 1}
	a.send(13535, send)
	if r := a.waitFor(13535); r.Int("code") != 1 {
		t.Fatalf("send diamond red bag: %v", r)
	}
	rows := b.waitFor(13534).Arr("list")
	b.send(13536, proto.Message{"id": rows[0].Int("id")})
	if r := b.waitFor(13536); r.Int("code") != 1 {
		t.Fatalf("read someone else's bag: %v", r)
	}
	if p := trialRequirement(t, a, 90090); p.Int("value") != 500 || p.Int("target_val") != 50001 {
		t.Fatalf("sent diamonds: %v", p)
	}
	if p := trialRequirement(t, b, 90050); p.Int("value") != 0 {
		t.Fatalf("best luck before settlement: %v", p)
	}
	e.setNow(now.Add(8 * 24 * time.Hour))
	if p := trialRequirement(t, b, 90050); p.Int("value") != 1 {
		t.Fatalf("expired bag should settle from its saved claims: %v", p)
	}
	a.send(13535, send)
	if r := a.waitFor(13535); r.Int("code") != 1 {
		t.Fatalf("send after pruning: %v", r)
	}
	if p := trialRequirement(t, b, 90050); p.Int("value") != 1 {
		t.Fatalf("pruning must keep the award and never count it twice: %v", p)
	}
}

func TestWeeklyThirdPlaceIsTwelfthPredictableMatch(t *testing.T) {
	e := newDungeonEnv(t)
	sunday := champAt(25, 12, 0, 0)
	e.setNow(sunday.Add(time.Second))
	c, role := e.champRole("weekly-forecast", "周赛竞猜")
	if err := e.st.SetRoleLevel(role.RID, 120); err != nil {
		t.Fatal(err)
	}
	board := &caBoard{Roles: map[int64]*caRole{
		role.RID: {RID: role.RID, SrvID: role.SrvID, Name: role.Name, Lev: 120, Score: 1500, Fought: true, Season: 1},
	}}
	if err := e.st.SaveGlobal(role.SrvID, caModule, board); err != nil {
		t.Fatal(err)
	}
	svc := &champSvc{st: e.st, cross: true}
	for i := 0; i < weeklyChampRounds; i++ {
		_, guess, _, _ := champTimes(sunday.Unix(), i)
		e.setNow(time.Unix(guess, 0))
		c.send(26203, proto.Message{})
		msg := c.waitFor(26203)
		if msg.Int("ret") != 0 || msg.Int("replay_id") != 0 || msg.Str("a_name") == "" || msg.Str("b_name") == "" {
			t.Fatalf("weekly match %d must accept a pick without exposing the result: %v", i+1, msg)
		}
		var state champState
		if _, err := e.st.LoadGlobal(role.SrvID, "crosschamp", &state); err != nil {
			t.Fatal(err)
		}
		ev := state.Ev
		j := ev.Guess[i]
		match := ev.Rounds[i][j]
		a, b := ev.Entries[match.A], ev.Entries[match.B]
		svc.refresh(&a)
		svc.refresh(&b)
		as, af, ap, err := a.fighters(e.st)
		if err != nil {
			t.Fatal(err)
		}
		bs, bf, bp, err := b.fighters(e.st)
		if err != nil {
			t.Fatal(err)
		}
		left, _ := sideUnits(a.RID, a.SrvID, as, af, ap, true)
		right, _ := sideUnits(b.RID, b.SrvID, bs, bf, bp, false)
		seed := ev.T0*131 + int64(i)*997 + int64(j)
		_, won, _ := playDuel(left, right, rand.New(rand.NewSource(seed)), maxFightRounds)
		c.send(26204, proto.Message{"bet_type": 2 - b2i(won), "bet_val": 1})
		if ack := c.waitFor(26204); ack.Int("code") != 1 {
			t.Fatalf("weekly prediction %d: %v", i+1, ack)
		}
		if i == weeklyChampRounds-1 && (msg.Int("step") != champStep4 || msg.Int("round") != 3 || match.Pos != 9) {
			t.Fatalf("the third-place match is absent: %v %+v", msg, match)
		}
	}
	e.setNow(sunday.Add(time.Duration(champOffsets[weeklyChampRounds]+1) * time.Second))
	c.send(26203, proto.Message{})
	bronze := c.waitFor(26203)
	if bronze.Int("replay_id") == 0 || bronze.Int("ret") == 0 {
		t.Fatalf("the bronze match did not settle: %v", bronze)
	}
	if p := trialRequirement(t, c, 53620); p.Int("value") != 1 {
		t.Fatalf("twelve correct picks did not complete the trial: %v", p)
	}
}
