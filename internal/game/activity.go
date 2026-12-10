package game

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// The activity schedule: the holiday activities of the client's action tabs (16601 the list of what is open, 16602 the
// red dots, 16603 / 16620 one activity with its aims, 16604 take an aim's reward). The operator puts activities in the
// schedule (admin API /api/activities): a window, the texts and panel the client shows and a list of aims. An aim counts
// a game event (the same labels the daily quests count, see questEvent) and its reward is taken when the count reaches
// the target. The ticker tells the online roles (16607) when the set of open activities changes.
//
// This is the common part; an activity with a protocol family of its own (the dial, the petard, ...) is a module of its
// own that asks ActivityOpen for its window.

const (
	actModule       = "activity"
	actForever      = 315360000 // the seconds left of an activity that never ends: ten years
	maxAims         = 60
	actSpeedFight   = 97002
	actVoyage       = 97003
	actPlanesGuards = 97009
	actLoginGift    = 991027
	actAdvancedDraw = 991037
	actSeerDraw     = 991038
	actStarUp       = 993014
	actRewardPeriod = 86400 // ranked activities stop accepting progress the day before rewards close
	evtAdvancedDraw = "evt_holiday_advanced_summon"
	evtSeerDraw     = "evt_holiday_seer_summon"
	evtPlanesGuard  = "evt_holiday_planes_guard"
)

// ActivityAim is one line of an activity: the aim's text, the event it counts (empty: reachable at once), the count to
// reach and the reward.
type ActivityAim struct {
	ID      int64      `json:"id"`
	Str     string     `json:"str"`
	Event   string     `json:"event"`
	Target  int64      `json:"target"`
	Rewards [][2]int64 `json:"rewards"`
}

// ActivitySpec is the JSON of an activity row: what the client's tab shows and the aims.
type ActivitySpec struct {
	Title       string        `json:"title"`
	Title2      string        `json:"title2"`
	Ico         string        `json:"ico"`
	TypeIco     int64         `json:"type_ico"`
	TopBanner   string        `json:"top_banner"`
	RuleStr     string        `json:"rule_str"`
	TimeStr     string        `json:"time_str"`
	BottomAlert string        `json:"bottom_alert"`
	AimTitle    string        `json:"aim_title"`
	RewardTitle string        `json:"reward_title"`
	ChannelBan  string        `json:"channel_ban"`
	PanelType   int64         `json:"panel_type"`    // ActionPanelTypeView of the client: 2 gift, 16 common, ...
	SortVal     int64         `json:"sort_val"`      // the order of the tabs
	CliType     int64         `json:"cli_type"`      // the main icon (MainuiConst.icon) the tab belongs to; 0 none
	CliTypeName string        `json:"cli_type_name"` // the name under that icon
	Daily       bool          `json:"daily"`         // counts and rewards start again every day
	Aims        []ActivityAim `json:"aims"`
}

// ParseActivitySpec reads and checks the spec JSON of an activity.
func ParseActivitySpec(raw string) (*ActivitySpec, error) {
	sp := &ActivitySpec{}
	dec := json.NewDecoder(strings.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(sp); err != nil {
		return nil, fmt.Errorf("spec: %v", err)
	}
	switch {
	case strings.TrimSpace(sp.Title) == "" || utf8.RuneCountInString(sp.Title) > 40:
		return nil, errors.New("spec.title is required, at most 40 characters")
	case sp.PanelType < 1 || sp.PanelType > 153:
		return nil, errors.New("spec.panel_type must be 1 to 153")
	case len(sp.Aims) > maxAims:
		return nil, fmt.Errorf("at most %d aims", maxAims)
	}
	for _, f := range []string{sp.Title2, sp.Ico, sp.TopBanner, sp.TimeStr, sp.BottomAlert, sp.AimTitle, sp.RewardTitle, sp.ChannelBan, sp.CliTypeName} {
		if utf8.RuneCountInString(f) > 200 {
			return nil, errors.New("a text of the spec is longer than 200 characters")
		}
	}
	if utf8.RuneCountInString(sp.RuleStr) > 2000 {
		return nil, errors.New("spec.rule_str is longer than 2000 characters")
	}
	seen := map[int64]bool{}
	for _, a := range sp.Aims {
		switch {
		case a.ID <= 0 || seen[a.ID]:
			return nil, fmt.Errorf("aim id %d must be positive and unique", a.ID)
		case utf8.RuneCountInString(a.Str) > 200 || utf8.RuneCountInString(a.Event) > 40:
			return nil, fmt.Errorf("aim %d: text or event too long", a.ID)
		case a.Target < 0 || a.Target > 1000000000:
			return nil, fmt.Errorf("aim %d: target out of range", a.ID)
		case len(a.Rewards) == 0 || len(a.Rewards) > 10:
			return nil, fmt.Errorf("aim %d: 1 to 10 rewards", a.ID)
		}
		seen[a.ID] = true
		for _, r := range a.Rewards {
			if !ItemKnown(r[0]) || r[1] <= 0 || r[1] > 1000000000 {
				return nil, fmt.Errorf("aim %d: unknown item %d or bad amount", a.ID, r[0])
			}
		}
	}
	return sp, nil
}

// ValidateActivity is the reason a schedule row is not acceptable, empty when it is.
func ValidateActivity(a *store.Activity) string {
	switch {
	case a.CampID <= 0 || a.BID <= 0:
		return "camp_id and bid must be positive"
	case a.Status != 0 && a.Status != 1:
		return "status must be 0 (off) or 1 (on)"
	case a.StartAt < 0 || a.EndAt < 0:
		return "times cannot be negative"
	case a.EndAt != 0 && a.EndAt <= a.StartAt:
		return "end_at must be after start_at (or 0 for no end)"
	}
	if _, err := ParseActivitySpec(a.Spec); err != nil {
		return err.Error()
	}
	return ""
}

// actEntry is an activity that is open.
type actEntry struct {
	Row  store.Activity
	Spec *ActivitySpec
}

func (e actEntry) remain(now time.Time) int64 {
	if e.Row.EndAt == 0 {
		return actForever
	}
	return max(0, e.Row.EndAt-now.Unix())
}

func (e actEntry) scoring(now time.Time) bool {
	switch e.Row.BID {
	case actSpeedFight, actVoyage, actPlanesGuards:
		return e.remain(now) > actRewardPeriod
	}
	return true
}

func (e actEntry) countsTotal() bool {
	switch e.Row.BID {
	case actSpeedFight, actVoyage, actPlanesGuards, actLoginGift, actAdvancedDraw, actSeerDraw:
		return true
	}
	return false
}

func activityScoring(st *store.Store, role *store.Role, bid int64, now time.Time) (bool, error) {
	entries, err := openActivities(st, role.SrvID, now)
	if err != nil {
		return false, err
	}
	entry, open := actEntryOf(entries, bid)
	return open && entry.scoring(now), nil
}

// openActivities is what is open on a server now, by tab order; of two activities with one bid the older row wins.
func openActivities(st *store.Store, srv string, now time.Time) ([]actEntry, error) {
	rows, err := st.ActivitiesOf(srv)
	if err != nil {
		return nil, err
	}
	var out []actEntry
	seen := map[int64]bool{}
	for _, r := range rows {
		if (r.StartAt != 0 && now.Unix() < r.StartAt) || (r.EndAt != 0 && now.Unix() >= r.EndAt) || seen[r.BID] {
			continue
		}
		sp, err := ParseActivitySpec(r.Spec)
		if err != nil {
			continue // a row the admin API would not have taken: left out rather than breaking the list
		}
		seen[r.BID] = true
		out = append(out, actEntry{Row: r, Spec: sp})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Spec.SortVal < out[j].Spec.SortVal })
	return out, nil
}

// ActivityOpen is whether the activity with camp_id is open on a server now and its window; for the modules that run an
// activity of their own.
func ActivityOpen(st *store.Store, srv string, camp int64, now time.Time) (start, end int64, open bool) {
	es, err := openActivities(st, srv, now)
	if err != nil {
		return 0, 0, false
	}
	if row := activityForCamp(es, camp); row != nil {
		return row.StartAt, row.EndAt, true
	}
	return 0, 0, false
}

func activityForCamp(entries []actEntry, camp int64) *store.Activity {
	for index := range entries {
		if row := &entries[index].Row; row.CampID == camp {
			return row
		}
	}
	return nil
}

// ---- what a role has done

type actProg struct {
	Day          int64
	LastLoginDay int64 `json:",omitempty"`
	Total        int64 `json:",omitempty"`
	RankAt       int64 `json:",omitempty"`
	Progress     map[int64]int64
	Claimed      []int64
}

type actState struct{ Camps map[int64]*actProg }

func loadAct(st *store.Store, rid int64) (*actState, error) {
	s := &actState{}
	if _, err := st.LoadState(rid, actModule, s); err != nil {
		return nil, err
	}
	if s.Camps == nil {
		s.Camps = map[int64]*actProg{}
	}
	return s, nil
}

// prog is the role's record of an activity; a daily one starts over on a new day.
func (s *actState) prog(e actEntry, now time.Time) *actProg {
	p := s.Camps[e.Row.CampID]
	day := dayKey(now)
	if p == nil || (e.Spec.Daily && p.Day != day) {
		p = &actProg{Day: day}
		s.Camps[e.Row.CampID] = p
	}
	if p.Progress == nil {
		p.Progress = map[int64]int64{}
	}
	return p
}

const (
	aimOpen    = 0
	aimReady   = 1
	aimClaimed = 2
)

func (p *actProg) status(a ActivityAim) int64 {
	switch {
	case has(p.Claimed, a.ID):
		return aimClaimed
	case a.Event == "" || p.Progress[a.ID] >= a.Target:
		return aimReady
	}
	return aimOpen
}

func (p *actProg) ready(e actEntry) int64 {
	var n int64
	for _, a := range e.Spec.Aims {
		if p.status(a) == aimReady {
			n++
		}
	}
	return n
}

func (p *actProg) total() int64 {
	// Older receipts only contain progress at each threshold.
	total := p.Total
	for _, count := range p.Progress {
		total = max(total, count)
	}
	return total
}

func activityRank(st *store.Store, realm string, bid int64, now time.Time) ([]rankEntry, error) {
	entries, err := openActivities(st, realm, now)
	if err != nil {
		return nil, err
	}
	entry, active := actEntryOf(entries, bid)
	if !active {
		return nil, nil
	}
	roles, err := st.RankRoles(realm)
	if err != nil {
		return nil, err
	}
	var ranking []rankEntry
	reached := map[int64]int64{}
	for _, role := range roles {
		state, err := loadAct(st, role.RID)
		if err != nil {
			return nil, err
		}
		p := state.prog(entry, now)
		if count := p.total(); count > 0 {
			ranking = append(ranking, rankEntry{role, count})
			reached[role.RID] = p.RankAt
		}
	}
	sort.SliceStable(ranking, func(i, j int) bool {
		a, b := ranking[i], ranking[j]
		if a.val != b.val {
			return a.val > b.val
		}
		if reached[a.role.RID] != reached[b.role.RID] {
			return reached[a.role.RID] < reached[b.role.RID]
		}
		return a.role.RID < b.role.RID
	})
	return ranking[:min(len(ranking), rankMaxLen)], nil
}

func actRewardList(rs [][2]int64) []proto.Message {
	out := []proto.Message{}
	for _, r := range rs {
		out = append(out, proto.Message{"bid": r[0], "num": r[1]})
	}
	return out
}

// detail is the 16603 message of an activity for a role.
func actDetail(e actEntry, p *actProg, now time.Time) proto.Message {
	aims := []proto.Message{}
	finish := int64(1)
	count := p.total()
	for _, a := range e.Spec.Aims {
		cur := min(p.Progress[a.ID], a.Target)
		str := a.Str
		args := []proto.Message{{"aim_args_key": 4, "aim_args_val": a.Target, "aim_args_str": ""}, {"aim_args_key": 5, "aim_args_val": cur, "aim_args_str": ""}}
		switch e.Row.BID {
		case actLoginGift, actAdvancedDraw, actSeerDraw:
			args = []proto.Message{}
		case actSpeedFight, actVoyage, actPlanesGuards:
			args[1]["aim_args_val"] = count
		case actStarUp:
			args[1]["aim_args_key"] = 6 // ActionCommonItem reads the exact-star count from key 6.
		default:
			if a.Event != "" && a.Target > 1 {
				str = fmt.Sprintf("%s (%d/%d)", a.Str, cur, a.Target)
			}
		}
		st := p.status(a)
		if st != aimClaimed {
			finish = 0
		}
		aims = append(aims, proto.Message{"aim": a.ID, "aim_str": str, "status": st, "item_list": actRewardList(a.Rewards), "aim_args": args})
	}
	if len(e.Spec.Aims) == 0 {
		finish = 0
	}
	if e.countsTotal() {
		finish = count
	}
	return proto.Message{"bid": e.Row.BID, "cli_type": e.Spec.CliType, "remain_sec": e.remain(now), "finish": finish, "aim_list": aims,
		"item_effect_list": []proto.Message{}, "args": []proto.Message{}, "client_reward": "", "rank_list": []proto.Message{}}
}

// ---- the handlers

type actSvc struct{ st *store.Store }

// RegisterActivity registers the schedule's part of the action tabs (16601-16604, 16620, 16687).
func RegisterActivity(r *gateway.Router, st *store.Store) {
	a := &actSvc{st: st}
	r.Handle(16601, a.list)
	r.Handle(16602, a.red)
	r.Handle(16603, a.one)
	r.Handle(16604, a.claim)
	r.Handle(16620, a.batch)
	r.Handle(16687, a.redOne)
	// the original tells the role how many aims of each open activity can be taken as the city comes up
	r.OnEnter(func(s *gateway.Session, _ proto.Message) error {
		if role := s.Role(); role != nil {
			if _, err := recordActivityEvent(st, role, s.Now(), evtLoaded, 1); err != nil {
				return err
			}
		}
		es, state, err := a.open(s)
		if err != nil || s.Role() == nil {
			return err
		}
		for _, e := range es {
			if err := s.Send(16606, proto.Message{"bid": e.Row.BID, "can_get_num": state.prog(e, s.Now()).ready(e)}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (a *actSvc) open(s *gateway.Session) ([]actEntry, *actState, error) {
	role := s.Role()
	if role == nil {
		return nil, nil, nil
	}
	es, err := openActivities(a.st, role.SrvID, s.Now())
	if err != nil {
		return nil, nil, err
	}
	state, err := loadAct(a.st, role.RID)
	return es, state, err
}

func (a *actSvc) list(s *gateway.Session, _ proto.Message) error {
	es, _, err := a.open(s)
	if err != nil || s.Role() == nil {
		return err
	}
	out := []proto.Message{}
	for _, e := range es {
		sp := e.Spec
		out = append(out, proto.Message{"camp_id": e.Row.CampID, "bid": e.Row.BID, "title": sp.Title, "title2": sp.Title2, "ico": sp.Ico, "type_ico": sp.TypeIco,
			"top_banner": sp.TopBanner, "rule_str": sp.RuleStr, "time_str": sp.TimeStr, "bottom_alert": sp.BottomAlert, "aim_title": sp.AimTitle,
			"panel_type": sp.PanelType, "channel_ban": sp.ChannelBan, "sort_val": sp.SortVal, "reward_title": sp.RewardTitle, "remain_sec": e.remain(s.Now()),
			"cli_type": sp.CliType, "cli_type_name": sp.CliTypeName})
	}
	return s.Send(16601, proto.Message{"holiday_list": out})
}

func (a *actSvc) red(s *gateway.Session, _ proto.Message) error {
	es, state, err := a.open(s)
	if err != nil || s.Role() == nil {
		return err
	}
	out := []proto.Message{}
	for _, e := range es {
		out = append(out, proto.Message{"bid": e.Row.BID, "can_get_num": state.prog(e, s.Now()).ready(e)})
	}
	return s.Send(16602, proto.Message{"holiday_list": out})
}

func (a *actSvc) redOne(s *gateway.Session, req proto.Message) error {
	es, state, err := a.open(s)
	if err != nil || s.Role() == nil {
		return err
	}
	code := int64(0)
	for _, e := range es {
		if e.Row.BID == req.Int("bid") && state.prog(e, s.Now()).ready(e) > 0 {
			code = 1
		}
	}
	return s.Send(16687, proto.Message{"bid": req.Int("bid"), "code": code})
}

func actEntryOf(es []actEntry, bid int64) (actEntry, bool) {
	for _, e := range es {
		if e.Row.BID == bid {
			return e, true
		}
	}
	return actEntry{}, false
}

func (a *actSvc) one(s *gateway.Session, req proto.Message) error {
	es, state, err := a.open(s)
	if err != nil || s.Role() == nil {
		return err
	}
	e, ok := actEntryOf(es, req.Int("bid"))
	if !ok {
		return s.Send(16603, proto.Message{"bid": req.Int("bid"), "cli_type": 0, "remain_sec": 0, "finish": 0, "aim_list": []proto.Message{},
			"item_effect_list": []proto.Message{}, "args": []proto.Message{}, "client_reward": "", "rank_list": []proto.Message{}})
	}
	return s.Send(16603, actDetail(e, state.prog(e, s.Now()), s.Now()))
}

func (a *actSvc) batch(s *gateway.Session, req proto.Message) error {
	es, state, err := a.open(s)
	if err != nil || s.Role() == nil {
		return err
	}
	out := []proto.Message{}
	for _, id := range req.Arr("id_list") {
		if e, ok := actEntryOf(es, id.Int("id")); ok {
			out = append(out, actDetail(e, state.prog(e, s.Now()), s.Now()))
		}
	}
	return s.Send(16620, proto.Message{"holiday_list": out})
}

func (a *actSvc) claim(s *gateway.Session, req proto.Message) error {
	role := s.Role()
	if role == nil {
		return nil
	}
	now := s.Now()
	es, err := openActivities(a.st, role.SrvID, now)
	if err != nil {
		return err
	}
	refuse := func(msg string) error { return s.Send(16604, proto.Message{"code": 0, "msg": msg}) }
	e, ok := actEntryOf(es, req.Int("bid"))
	if !ok {
		return refuse("活动已经结束")
	}
	var aim *ActivityAim
	for i := range e.Spec.Aims {
		if e.Spec.Aims[i].ID == req.Int("aim") {
			aim = &e.Spec.Aims[i]
		}
	}
	if aim == nil {
		return refuse("没有这个奖励")
	}
	ga, gi := map[int64]int64{}, map[int64]int64{}
	splitGains(toGains(aim.Rewards), 1, ga, gi)
	var p *actProg
	var refusal string
	if err := a.st.UpdateActivityState(role.RID, func(scoped *store.Store) error {
		state, err := loadAct(scoped, role.RID)
		if err != nil {
			return err
		}
		p = state.prog(e, now)
		switch p.status(*aim) {
		case aimClaimed:
			refusal = "已经领取过了"
		case aimOpen:
			refusal = "还没有达成"
		default:
			p.Claimed = append(p.Claimed, aim.ID)
			return scoped.ExchangeAndSave(role.RID, nil, nil, ga, gi, func(scoped *store.Store) error {
				return scoped.SaveState(role.RID, actModule, state)
			})
		}
		return nil
	}); err != nil {
		return err
	}
	if refusal != "" {
		return refuse(refusal)
	}
	if err := sendAssets(s, a.st, role.RID); err != nil {
		return err
	}
	if err := sendBackpack(s, a.st); err != nil {
		return err
	}
	if err := s.Send(16604, proto.Message{"code": 1, "msg": ""}); err != nil {
		return err
	}
	if err := s.Send(16603, actDetail(e, p, now)); err != nil {
		return err
	}
	return s.Send(16606, proto.Message{"bid": e.Row.BID, "can_get_num": p.ready(e)})
}

// activityEvent counts a game event for the aims that wait for it and tells the role when an aim can be taken.
func activityEvent(s *gateway.Session, st *store.Store, rid int64, label string, n int64) error {
	role := s.Role()
	if role == nil || role.RID != rid || n <= 0 {
		return nil
	}
	ready, err := recordActivityEvent(st, role, s.Now(), label, n)
	if err != nil {
		return err
	}
	return pushActivityProgress(s, ready)
}

func pushActivityProgress(s *gateway.Session, ready []proto.Message) error {
	for _, update := range ready {
		if err := s.Send(16606, update); err != nil {
			return err
		}
	}
	return nil
}

func recordActivityEvent(st *store.Store, role *store.Role, now time.Time, label string, n int64) ([]proto.Message, error) {
	es, err := openActivities(st, role.SrvID, now)
	if err != nil {
		return nil, err
	}
	var eligible []actEntry
	for _, e := range es {
		if !e.scoring(now) {
			continue
		}
		if slices.ContainsFunc(e.Spec.Aims, func(aim ActivityAim) bool { return aim.Event == label }) {
			eligible = append(eligible, e)
		}
	}
	if len(eligible) == 0 {
		return nil, nil
	}
	var ready []proto.Message
	err = st.UpdateActivityState(role.RID, func(scoped *store.Store) error {
		state, err := loadAct(scoped, role.RID)
		if err != nil {
			return err
		}
		changed := false
		for _, e := range eligible {
			p := state.prog(e, now)
			if label == evtLoaded {
				day := dayKey(now)
				if p.LastLoginDay >= day {
					continue
				}
				p.LastLoginDay = day
				changed = true
			}
			before := p.ready(e)
			if e.countsTotal() {
				p.Total = p.total() + n
				if e.Row.BID == actSpeedFight || e.Row.BID == actVoyage || e.Row.BID == actPlanesGuards {
					p.RankAt = now.UnixNano()
				}
				changed = true
			}
			for _, a := range e.Spec.Aims {
				if a.Event == label && p.Progress[a.ID] < a.Target {
					p.Progress[a.ID] = min(p.Progress[a.ID]+n, a.Target)
					changed = true
				}
			}
			if count := p.ready(e); count > before {
				ready = append(ready, proto.Message{"bid": e.Row.BID, "can_get_num": count})
			}
		}
		if changed {
			return scoped.SaveState(role.RID, actModule, state)
		}
		return nil
	})
	return ready, err
}

// ---- the ticker

type activitySnapshot struct {
	entries      []actEntry
	at           time.Time
	daysRankOpen bool
}

func readActivitySnapshot(st *store.Store, srv string, now time.Time) (activitySnapshot, error) {
	es, err := openActivities(st, srv, now)
	return activitySnapshot{entries: es, at: now}, err
}

type activityWatcher struct {
	st        *store.Store
	hub       *gateway.Hub
	previous  time.Time
	last      map[string]activitySnapshot
	returning map[int64]bool
	daysTasks map[daysRankViewer][]drTask
}

type daysRankViewer struct {
	session *gateway.Session
	rid     int64
}

func newActivityWatcher(st *store.Store, hub *gateway.Hub, now time.Time) *activityWatcher {
	return &activityWatcher{st: st, hub: hub, previous: now, last: make(map[string]activitySnapshot)}
}

func (watcher *activityWatcher) tick(current time.Time) time.Time {
	starts := make(map[string]time.Time)
	var next time.Time
	servers, err := watcher.st.ListServers()
	if err != nil {
		log.Printf("daysrank: list realms: %v", err)
	}
	for _, server := range servers {
		start := drServerStart(server)
		starts[server.SrvID] = start
		end := time.Unix(drEnd(start), 0)
		boundary := end
		if current.Before(start) {
			boundary = start
		}
		if current.Before(boundary) && (next.IsZero() || boundary.Before(next)) {
			next = boundary
		}
		if !current.Before(end) {
			if _, err := settleDaysRank(watcher.st, server.SrvID, current); err != nil {
				log.Printf("daysrank: settle %s: %v", server.SrvID, err)
			}
		}
	}
	bySrv := map[string][]*gateway.Session{}
	watcher.hub.Each(func(_ int64, session *gateway.Session) {
		if role := session.Role(); role != nil {
			bySrv[role.SrvID] = append(bySrv[role.SrvID], session)
			_ = pushGrowthIconChanges(session, role, watcher.previous, current)
		}
	})
	nextReturning := make(map[int64]bool)
	nextDaysTasks := make(map[daysRankViewer][]drTask)
	for srv, sessions := range bySrv {
		after, err := readActivitySnapshot(watcher.st, srv, current)
		if err != nil {
			continue
		}
		before, seen := watcher.last[srv]
		if !seen {
			before, err = readActivitySnapshot(watcher.st, srv, watcher.previous)
			if err != nil {
				before = after
			}
		}
		start, scheduled := starts[srv]
		after.daysRankOpen = before.daysRankOpen
		if scheduled {
			after.daysRankOpen = drOpen(start, current)
			if !seen {
				before.daysRankOpen = drOpen(start, watcher.previous)
			}
		}
		prevIcons := festivalIcons{schedule: festivalScheduleOf(before.entries), war: warIconPeriod(before.at)}
		icons := festivalIcons{schedule: festivalScheduleOf(after.entries), war: warIconPeriod(current)}
		changed := !slices.EqualFunc(before.entries, after.entries, func(left, right actEntry) bool { return left.Row == right.Row })
		for _, session := range sessions {
			role := session.Role()
			if role == nil || role.SrvID != srv {
				continue
			}
			var state *retRole
			wasReturning, known := watcher.returning[role.RID]
			if icons.schedule.returnCamp != nil || (!known && prevIcons.schedule.returnCamp != nil) {
				state, _ = loadReturnRole(watcher.st, role.RID)
			}
			prevIcons.returning = wasReturning || (!known && prevIcons.schedule.returning(state, before.at))
			icons.returning = icons.schedule.returning(state, current)
			nextReturning[role.RID] = icons.returning
			_ = pushFestivalIconChanges(session, prevIcons, icons)
			if before.daysRankOpen != after.daysRankOpen {
				_ = session.Send(10923, activityIcon(drIcon, b2i(after.daysRankOpen)))
			}
			if after.daysRankOpen && scheduled {
				viewer := daysRankViewer{session, role.RID}
				previous := watcher.daysTasks[viewer]
				nextDaysTasks[viewer] = previous
				tasks, err := daysRankTasks(watcher.st, role.RID, drEnd(start), isH5RoleSession(session))
				if err == nil {
					delta := daysRankTaskDelta(previous, tasks)
					if len(delta) == 0 || session.Send(22702, proto.Message{"feat_list": delta}) == nil {
						nextDaysTasks[viewer] = tasks
					}
				}
			}
			if changed {
				_ = session.Send(16607, proto.Message{"type": 0})
			}
		}
		watcher.last[srv] = after
	}
	watcher.previous, watcher.returning = current, nextReturning
	watcher.daysTasks = nextDaysTasks
	return next
}

// WatchActivities pushes icon changes (10923) on rollover and tells online roles (16607) to reload the schedule
// when its open rows change. It checks at intervals and at daysrank boundaries until stop is closed.
func WatchActivities(st *store.Store, hub *gateway.Hub, every time.Duration, now func() time.Time, stop <-chan struct{}) {
	watcher := newActivityWatcher(st, hub, now())
	t := time.NewTimer(0)
	defer t.Stop()
	for {
		select {
		case <-stop:
			return
		case <-t.C:
			var boundary time.Time
			gateway.Safe(nil, "activity watcher tick", func() { boundary = watcher.tick(now()) })
			delay := every
			if !boundary.IsZero() {
				delay = min(delay, boundary.Sub(now()))
			}
			t.Reset(delay)
		}
	}
}

// Register the persisted state without loading or changing gameplay data.
func init() {
	registerAdminModule(AdminModule{Key: actModule, Title: "活动个人目标/领取", Window: "16601–16620、16687", Scope: "role", New: adminState[actState]})
}
