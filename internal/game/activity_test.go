package game

import (
	"encoding/json"
	"testing"
	"time"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

var actNow = time.Date(2026, 10, 27, 12, 0, 0, 0, dayZone)

func actSpecJSON(t *testing.T, daily bool) string {
	b, err := json.Marshal(ActivitySpec{Title: "累计召唤", PanelType: 2, SortVal: 1, CliType: 0, Daily: daily, TimeStr: "活动期间",
		Aims: []ActivityAim{
			{ID: 1, Str: "召唤 3 次", Event: evtRecruit, Target: 3, Rewards: [][2]int64{{3, 100}}},
			{ID: 2, Str: "登录奖励", Rewards: [][2]int64{{10408, 2}}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (e *env) addActivity(t *testing.T, a store.Activity) *store.Activity {
	t.Helper()
	if msg := ValidateActivity(&a); msg != "" {
		t.Fatalf("validate: %s", msg)
	}
	row, err := e.st.CreateActivity(a)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func TestActivityWindowAndList(t *testing.T) {
	e := newEnv(t, 100*time.Hour)
	e.setNow(actNow)
	c, role := e.enter("ac1", "活动人")
	c.send(16601, proto.Message{})
	if r := c.waitFor(16601); len(r.Arr("holiday_list")) != 0 {
		t.Fatalf("an empty schedule: %v", r)
	}
	soon := e.addActivity(t, store.Activity{SrvID: role.SrvID, CampID: 7001, BID: 91001, Status: 1, StartAt: actNow.Unix() + 3600, EndAt: actNow.Unix() + 7200, Spec: actSpecJSON(t, false)})
	e.addActivity(t, store.Activity{SrvID: "other_1", CampID: 7002, BID: 91002, Status: 1, Spec: actSpecJSON(t, false)})
	e.addActivity(t, store.Activity{CampID: 7003, BID: 91003, Status: 0, Spec: actSpecJSON(t, false)})
	e.addActivity(t, store.Activity{CampID: 7004, BID: 91004, Status: 1, EndAt: actNow.Unix() - 1, Spec: actSpecJSON(t, false)})
	all := e.addActivity(t, store.Activity{CampID: 7005, BID: 91005, Status: 1, Spec: actSpecJSON(t, false)})
	c.send(16601, proto.Message{})
	r := c.waitFor(16601)
	l := r.Arr("holiday_list")
	if len(l) != 1 || l[0].Int("bid") != all.BID || l[0].Int("camp_id") != 7005 || l[0].Int("panel_type") != 2 || l[0].Str("title") != "累计召唤" || l[0].Int("remain_sec") != actForever {
		t.Fatalf("list: %v", r)
	}
	if _, _, open := ActivityOpen(e.st, role.SrvID, 7001, actNow); open {
		t.Fatal("an activity before its window is open")
	}
	e.setNow(actNow.Add(90 * time.Minute))
	c.send(16601, proto.Message{})
	l = c.waitFor(16601).Arr("holiday_list")
	if len(l) != 2 {
		t.Fatalf("list inside the window: %v", l)
	}
	for _, x := range l {
		if x.Int("bid") == soon.BID && x.Int("remain_sec") != 1800 {
			t.Fatalf("remain: %v", x)
		}
	}
	if start, end, open := ActivityOpen(e.st, role.SrvID, 7001, actNow.Add(90*time.Minute)); !open || start != soon.StartAt || end != soon.EndAt {
		t.Fatalf("ActivityOpen: %d %d %v", start, end, open)
	}
}

func TestActivityAimsAndClaim(t *testing.T) {
	e := newEnv(t, 100*time.Hour)
	e.setNow(actNow)
	c, role := e.enter("ac2", "领奖人")
	a := e.addActivity(t, store.Activity{CampID: 7010, BID: 91010, Status: 1, Spec: actSpecJSON(t, false)})
	c.send(16603, proto.Message{"bid": a.BID})
	d := c.waitFor(16603)
	aims := d.Arr("aim_list")
	if len(aims) != 2 || aims[0].Int("status") != 0 || aims[1].Int("status") != 1 || len(aims[0].Arr("item_list")) != 1 {
		t.Fatalf("detail: %v", d)
	}
	c.send(16602, proto.Message{})
	if r := c.waitFor(16602).Arr("holiday_list"); len(r) != 1 || r[0].Int("can_get_num") != 1 {
		t.Fatalf("red: %v", r)
	}
	c.send(16604, proto.Message{"bid": a.BID, "aim": 1})
	if r := c.waitFor(16604); r.Int("code") != 0 {
		t.Fatalf("claimed before the count: %v", r)
	}
	c.send(16604, proto.Message{"bid": a.BID, "aim": 2})
	if r := c.waitFor(16604); r.Int("code") != 1 {
		t.Fatalf("claim: %v", r)
	}
	if r := c.waitFor(16603); r.Arr("aim_list")[1].Int("status") != 2 {
		t.Fatalf("detail after the claim: %v", r)
	}
	if r := c.waitFor(16606); r.Int("bid") != a.BID || r.Int("can_get_num") != 0 {
		t.Fatalf("red after the claim: %v", r)
	}
	c.send(16604, proto.Message{"bid": a.BID, "aim": 2})
	if r := c.waitFor(16604); r.Int("code") != 0 {
		t.Fatalf("claimed twice: %v", r)
	}
	if items, _ := e.st.RoleItems(role.RID); items[10408] != 2 {
		t.Fatalf("items %v", items)
	}

	// a real summon feeds the count of aim 1
	if err := e.st.Exchange(role.RID, map[int64]int64{}, map[int64]int64{}, map[int64]int64{}, map[int64]int64{10408: 10}); err != nil {
		t.Fatal(err)
	}
	c.send(23231, proto.Message{"times": 1, "recruit_type": eliteScrollType})
	c.waitFor(23230) // the page comes last of the draw's frames
	st := actState{}
	if _, err := e.st.LoadState(role.RID, actModule, &st); err != nil {
		t.Fatal(err)
	}
	if got := st.Camps[7010].Progress[1]; got != 1 {
		t.Fatalf("the draw was not counted: %+v", st.Camps[7010])
	}
}

func TestActivityEventDrivesProgress(t *testing.T) {
	e := newEnv(t, 100*time.Hour)
	e.setNow(actNow)
	c, role := e.enter("ac3", "累计人")
	a := e.addActivity(t, store.Activity{CampID: 7020, BID: 91020, Status: 1, Spec: actSpecJSON(t, true)})
	feed := func(n int64) {
		sess := e.gw.Hub.Online(role.RID)
		if sess == nil {
			t.Fatal("not online")
		}
		if err := activityEvent(sess, e.st, role.RID, evtRecruit, n); err != nil {
			t.Fatal(err)
		}
	}
	feed(2)
	c.send(16603, proto.Message{"bid": a.BID})
	d := c.waitFor(16603)
	if got := d.Arr("aim_list")[0]; got.Int("status") != 0 || got.Str("aim_str") != "召唤 3 次 (2/3)" {
		t.Fatalf("progress: %v", got)
	}
	feed(5)
	if r := c.waitFor(16606); r.Int("bid") != a.BID || r.Int("can_get_num") != 2 {
		t.Fatalf("push when an aim is ready: %v", r)
	}
	c.send(16604, proto.Message{"bid": a.BID, "aim": 1})
	if r := c.waitFor(16604); r.Int("code") != 1 {
		t.Fatalf("claim: %v", r)
	}
	// a daily activity starts over on the next day
	e.setNow(actNow.Add(24 * time.Hour))
	c.send(16603, proto.Message{"bid": a.BID})
	for {
		d = c.waitFor(16603)
		if len(d.Arr("aim_list")) == 2 && d.Arr("aim_list")[0].Int("status") == 0 {
			break
		}
	}
	if d.Arr("aim_list")[1].Int("status") != 1 {
		t.Fatalf("the next day: %v", d)
	}
	c.send(16687, proto.Message{"bid": a.BID})
	if r := c.waitFor(16687); r.Int("code") != 1 {
		t.Fatalf("16687: %v", r)
	}
	c.send(16620, proto.Message{"id_list": []proto.Message{{"id": a.BID}, {"id": 1234}}})
	if r := c.waitFor(16620); len(r.Arr("holiday_list")) != 1 {
		t.Fatalf("16620: %v", r)
	}
}

func TestActivityWatchTellsAboutChanges(t *testing.T) {
	e := newEnv(t, 100*time.Hour)
	e.setNow(actNow)
	c, role := e.enter("ac4", "监听人")
	stop := make(chan struct{})
	defer close(stop)
	go WatchActivities(e.st, e.gw.Hub, 20*time.Millisecond, func() time.Time { return time.Unix(0, e.clk.Load()) }, stop)
	time.Sleep(100 * time.Millisecond) // a first look at the empty schedule
	e.addActivity(t, store.Activity{SrvID: role.SrvID, CampID: 7030, BID: 91030, Status: 1, Spec: actSpecJSON(t, false)})
	if r := c.waitFor(16607); r.Int("type") != 0 {
		t.Fatalf("16607: %v", r)
	}
}

func TestActivityLoginGiftCountsOncePerChinaDay(t *testing.T) {
	e := newEnv(t, time.Minute)
	now := time.Date(2026, 10, 27, 23, 58, 0, 0, dayZone)
	e.setNow(now)
	spec, err := json.Marshal(ActivitySpec{Title: "五一签到", CliType: 15, PanelType: 16, Aims: []ActivityAim{
		{ID: 1, Str: "累计登陆1天", Event: evtLoaded, Target: 1, Rewards: [][2]int64{{10450, 500}, {10408, 2}}},
		{ID: 2, Str: "累计登陆2天", Event: evtLoaded, Target: 2, Rewards: [][2]int64{{10450, 500}, {10408, 2}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e.addActivity(t, store.Activity{BID: actLoginGift, CampID: 17122, Status: 1, StartAt: now.Add(-time.Hour).Unix(),
		EndAt: now.Add(7 * 24 * time.Hour).Unix(), Spec: string(spec)})
	c, role := e.enter("active-login", "签到人")
	loadCity := func(want int64) {
		c.send(10300, nil)
		if red := c.waitFor(16606); red.Int("bid") != actLoginGift || red.Int("can_get_num") != want {
			t.Fatalf("activity on city entry: %v", red)
		}
	}
	read := func(days, first, second int64) {
		c.send(16603, proto.Message{"bid": actLoginGift})
		got := c.waitFor(16603)
		aims := got.Arr("aim_list")
		if got.Int("finish") != days || len(aims) != 2 || aims[0].Int("status") != first || aims[1].Int("status") != second || len(aims[0].Arr("aim_args")) != 0 {
			t.Fatalf("sign-in detail: %v", got)
		}
	}
	loadCity(1)
	read(1, aimReady, aimOpen)
	c.send(16604, proto.Message{"bid": actLoginGift, "aim": 1})
	if r := c.waitFor(16604); r.Int("code") != 1 {
		t.Fatalf("claim: %v", r)
	}
	c.waitFor(16603)
	c.waitFor(16606)
	loadCity(0)
	read(1, aimClaimed, aimOpen)
	e.setNow(now.Add(3 * time.Minute))
	c, _ = e.dialSameRole("active-login", role)
	loadCity(1)
	read(2, aimClaimed, aimReady)
	c.send(16604, proto.Message{"bid": actLoginGift, "aim": 1})
	if r := c.waitFor(16604); r.Int("code") != 0 {
		t.Fatalf("claim replay: %v", r)
	}
	if items, err := e.st.RoleItems(role.RID); err != nil || items[10450] != 500 || items[10408] != 2 {
		t.Fatalf("claim durable: %v, %v", items, err)
	}
}

func TestActivityQuickBattleAndRewardPeriod(t *testing.T) {
	e := newEnv(t, time.Minute)
	now := actNow
	e.setNow(now)
	c, role := e.enter("active-quick", "速战人")
	atDungeon(t, e, role.RID, 10030, false)
	spec, err := json.Marshal(ActivitySpec{Title: "速战达人", CliType: 13, PanelType: 16, Aims: []ActivityAim{
		{ID: 1, Str: "快速作战1次", Event: questFastCombat, Target: 1, Rewards: [][2]int64{{26902, 5}, {37001, 1}, {22, 50000}}},
		{ID: 2, Str: "快速作战4次", Event: questFastCombat, Target: 4, Rewards: [][2]int64{{26902, 5}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e.addActivity(t, store.Activity{SrvID: role.SrvID, BID: actSpeedFight, CampID: 49868, Status: 1, EndAt: now.Add(48 * time.Hour).Unix(), Spec: string(spec)})
	quickState := func(free, holiday int64) {
		c.send(13006, nil)
		if r := c.waitFor(13006); r.Int("fast_combat_free_num") != free || r.Int("is_holiday") != holiday {
			t.Fatalf("quick state: %v", r)
		}
	}
	quickState(2, 1)
	c.send(13004, nil)
	if r := c.waitFor(13004); r.Int("code") != 1 {
		t.Fatalf("quick result: %v", r)
	}
	if r := c.waitFor(16606); r.Int("bid") != actSpeedFight || r.Int("can_get_num") != 1 {
		t.Fatalf("quick progress: %v", r)
	}
	quickState(1, 1)
	e.setNow(now.Add(25 * time.Hour))
	quickState(1, 0)
	c.send(13004, nil)
	if r := c.waitFor(13004); r.Int("code") != 1 {
		t.Fatalf("normal quick battle during reward period: %v", r)
	}
	c.send(16603, proto.Message{"bid": actSpeedFight})
	if r := c.waitFor(16603); r.Int("finish") != 1 || r.Arr("aim_list")[1].Arr("aim_args")[1].Int("aim_args_val") != 1 {
		t.Fatalf("reward period updated progress: %v", r)
	}
	c.send(16604, proto.Message{"bid": actSpeedFight, "aim": 1})
	if r := c.waitFor(16604); r.Int("code") != 1 {
		t.Fatalf("reward period denied a completed aim: %v", r)
	}
	if items, err := e.st.RoleItems(role.RID); err != nil || items[26902] != 5 {
		t.Fatalf("quick reward: %v, %v", items, err)
	}
}

func TestActivitySummonsCountOnlyTheOriginalPools(t *testing.T) {
	e := newEnv(t, time.Minute)
	c, role := e.enter("summon-activities", "招募人")
	for _, row := range []struct {
		bid, camp, goal int64
		title, event    string
	}{
		{actAdvancedDraw, 18736, 50, "召唤豪礼", evtAdvancedDraw},
		{actSeerDraw, 18738, 10, "伟大豪礼", evtSeerDraw},
	} {
		spec, err := json.Marshal(ActivitySpec{Title: row.title, CliType: 15, PanelType: 16, Aims: []ActivityAim{
			{ID: row.goal, Str: row.title, Event: row.event, Target: row.goal, Rewards: [][2]int64{{14001, 1}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		e.addActivity(t, store.Activity{SrvID: role.SrvID, BID: row.bid, CampID: row.camp, Status: 1, Spec: string(spec)})
	}
	read := func(bid, progress, status int64) {
		c.send(16603, proto.Message{"bid": bid})
		info := c.waitFor(16603)
		if info.Int("bid") != bid || info.Int("finish") != progress || info.Arr("aim_list")[0].Int("status") != status ||
			len(info.Arr("aim_list")[0].Arr("aim_args")) != 0 {
			t.Fatalf("activity detail: %v", info)
		}
	}
	claim := func(bid, aim int64) {
		c.send(16604, proto.Message{"bid": bid, "aim": aim})
		if reply := c.waitFor(16604); reply.Int("code") != 1 {
			t.Fatalf("activity claim: %v", reply)
		}
		c.waitFor(16603)
		c.waitFor(16606)
	}
	c.send(23201, proto.Message{"group_id": 100, "recruit_type": summonFree, "times": 1})
	c.waitFor(23201)
	read(actAdvancedDraw, 0, aimOpen)
	read(actSeerDraw, 0, aimOpen)

	if err := e.st.Exchange(role.RID, nil, nil, nil, map[int64]int64{10403: 50, 14001: 10}); err != nil {
		t.Fatal(err)
	}
	for draw := 0; draw < 5; draw++ {
		c.send(23201, proto.Message{"group_id": 300, "recruit_type": summonItem, "times": 10})
		c.waitFor(23201)
	}
	read(actAdvancedDraw, 50, aimReady)
	read(actSeerDraw, 0, aimOpen)
	claim(actAdvancedDraw, 50)
	c.send(23201, proto.Message{"group_id": 300, "recruit_type": summonFree, "times": 1})
	c.waitFor(23201)
	read(actAdvancedDraw, 51, aimClaimed)

	for draw := 0; draw < 10; draw++ {
		c.send(23213, proto.Message{"group_id": 1000})
		c.waitFor(23213)
	}
	read(actSeerDraw, 10, aimReady)
	read(actAdvancedDraw, 51, aimClaimed)
	claim(actSeerDraw, 10)
	if items, err := e.st.RoleItems(role.RID); err != nil || items[10403] != 0 || items[14001] != 2 {
		t.Fatalf("summon costs and rewards: %v, %v", items, err)
	}
}

func TestActivityPlanesGuardVictoryCreditsMedalsAndProgress(t *testing.T) {
	e, c, role := pfEnv(t)
	spec, err := json.Marshal(ActivitySpec{Title: "位面谜踪", CliType: 13, PanelType: 16, Aims: []ActivityAim{
		{ID: 1, Str: "守卫战斗胜利1次", Event: evtPlanesGuard, Target: 1, Rewards: [][2]int64{{25900, 5}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e.addActivity(t, store.Activity{SrvID: role.SrvID, BID: actPlanesGuards, CampID: 49848, Status: 1, Spec: string(spec)})
	board := e.pfState(t, role)
	hero, err := e.st.PartnerByID(role.RID, board.Heroes[0].PID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.UpgradePartner(role.RID, hero.PartnerID, hero.Lev, hero.BreakLev, 180, hero.BreakLev, nil, nil); err != nil {
		t.Fatal(err)
	}
	guard := board.tile(2, 2)
	guard.Evt, guard.Power = pfEvtID(1, 1, 2, 1), 1
	if err := e.st.SaveState(role.RID, pfModule, board); err != nil {
		t.Fatal(err)
	}
	request := proto.Message{"line": 2, "index": 2, "action": 1, "ext_list": []proto.Message{
		{"type": pfExtFormation, "val1": 1}, {"type": pfExtOwnHero, "val1": 1, "val2": hero.PartnerID},
	}}
	c.send(28600, request)
	if got := c.waitFor(28600); got.Int("code") != 1 {
		t.Fatalf("guard fight: %v", got)
	}
	c.waitFor(20027)
	c.send(20062, nil)
	c.waitFor(20062)
	if result := c.waitFor(28608); result.Int("result") != 1 || result.Arr("award_list")[0].Int("bid") != pfMedal ||
		result.Arr("award_list")[0].Int("num") != 110 {
		t.Fatalf("guard win and medal bonus: %v", result)
	}
	c.send(16603, proto.Message{"bid": actPlanesGuards})
	if info := c.waitFor(16603); info.Int("finish") != 1 || info.Arr("aim_list")[0].Int("status") != aimReady {
		t.Fatalf("guard progress: %v", info)
	}
	c.send(16604, proto.Message{"bid": actPlanesGuards, "aim": 1})
	if got := c.waitFor(16604); got.Int("code") != 1 {
		t.Fatalf("guard reward: %v", got)
	}
	if assets, err := e.st.RoleAssets(role.RID); err != nil || assets[pfMedal] != 110 {
		t.Fatalf("medal ledger: %v, %v", assets, err)
	}
}

func TestActivityStarAwardsRequireEachExactAscension(t *testing.T) {
	e := newEnv(t, time.Minute)
	role, connect := newGrowthRole(e, store.PlatformH5)
	c := connect()
	spec, err := json.Marshal(ActivitySpec{Title: "升星有礼", CliType: 15, PanelType: 16, Aims: []ActivityAim{
		{ID: 1, Str: "合成一个英雄到9星", Event: "evt_holiday_star_9", Target: 1, Rewards: [][2]int64{{40112, 1}}},
		{ID: 2, Str: "合成一个英雄到10星", Event: "evt_holiday_star_10", Target: 1, Rewards: [][2]int64{{10454, 1}}},
		{ID: 3, Str: "合成一个英雄到13星", Event: "evt_holiday_star_13", Target: 1, Rewards: [][2]int64{{40115, 1}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	e.addActivity(t, store.Activity{SrvID: role.SrvID, BID: actStarUp, CampID: 18779, Status: 1, Spec: string(spec)})
	const bid = 30501
	seeds := []store.PartnerSeed{{BID: bid, Star: 8}, {BID: bid, Star: 12}}
	for n := 0; n < 7; n++ {
		seeds = append(seeds, store.PartnerSeed{BID: bid, Star: 5})
	}
	if granted, err := e.st.GrantStarterPartners(role.RID, seeds); err != nil || !granted {
		t.Fatalf("star roster: %v, %v", granted, err)
	}
	heroes, err := e.st.PartnersOf(role.RID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.st.Exchange(role.RID, nil, nil, nil, map[int64]int64{10001: 34000, 10090: 15, 90503: 2, 90603: 3, 90900: 1, 91000: 1}); err != nil {
		t.Fatal(err)
	}
	soul := func(id, count int64) proto.Message { return proto.Message{"item_id": id, "num": count} }
	claim := func(aim int64) {
		c.send(16604, proto.Message{"bid": actStarUp, "aim": aim})
		if got := c.waitFor(16604); got.Int("code") != 1 {
			t.Fatalf("star reward %d: %v", aim, got)
		}
		c.waitFor(16603)
		c.waitFor(16606)
	}
	for _, upgrade := range []struct {
		aim      int64
		target   store.Partner
		material []store.Partner
		souls    []proto.Message
	}{
		{3, heroes[1], heroes[2:6], []proto.Message{soul(90603, 1), soul(91000, 1)}},
		{1, heroes[0], heroes[6:7], []proto.Message{soul(90503, 2), soul(90603, 1)}},
		{2, heroes[0], heroes[7:9], []proto.Message{soul(90603, 1), soul(90900, 1)}},
	} {
		matter := []proto.Message{}
		for _, partner := range upgrade.material {
			matter = append(matter, proto.Message{"partner_id": partner.PartnerID})
		}
		c.send(11005, proto.Message{"partner_id": upgrade.target.PartnerID, "expend1": matter, "item_expend": upgrade.souls})
		if result := c.waitFor(11005); result.Int("result") != 1 {
			t.Fatalf("ascension for aim %d: %v", upgrade.aim, result)
		}
		c.send(16603, proto.Message{"bid": actStarUp})
		if got := c.waitFor(16603).Arr("aim_list")[upgrade.aim-1]; got.Int("status") != aimReady || got.Arr("aim_args")[1].Int("aim_args_key") != 6 {
			t.Fatalf("star milestone %d: %v", upgrade.aim, got)
		}
		if upgrade.aim == 3 {
			c.send(16604, proto.Message{"bid": actStarUp, "aim": 1})
			if got := c.waitFor(16604); got.Int("code") != 0 {
				t.Fatalf("13-star upgrade satisfied an unrelated threshold: %v", got)
			}
		}
		claim(upgrade.aim)
	}
	if bag, err := e.st.RoleItems(role.RID); err != nil || bag[40112] != 1 || bag[10454] != 1 || bag[40115] != 1 {
		t.Fatalf("star rewards: %v, %v", bag, err)
	}
}

func TestActivityRankShowsLiveCountsAndEmptyRewardTiers(t *testing.T) {
	e := newEnv(t, time.Minute)
	e.setNow(actNow)
	c, first := e.enter("rank-activities-a", "先到的人")
	_, second := e.enter("rank-activities-b", "后到的人")
	for _, board := range []struct {
		bid, kind int64
		event     string
	}{
		{actSpeedFight, rankSpeed, questFastCombat},
		{actVoyage, rankVoyage, activityVoyage},
		{actPlanesGuards, rankPFGuards, evtPlanesGuard},
	} {
		spec, err := json.Marshal(ActivitySpec{Title: "排行榜", PanelType: 16, CliType: 13, Aims: []ActivityAim{
			{ID: 1, Str: "完成一场", Event: board.event, Target: 1, Rewards: [][2]int64{{37001, 1}}},
		}})
		if err != nil {
			t.Fatal(err)
		}
		e.addActivity(t, store.Activity{BID: board.bid, CampID: board.bid, Status: 1, Spec: string(spec)})
		record := func(role *store.Role, when time.Time, n int64) {
			t.Helper()
			if _, err := recordActivityEvent(e.st, role, when, board.event, n); err != nil {
				t.Fatal(err)
			}
		}
		read := func(leader *store.Role, own, points int64) {
			t.Helper()
			c.send(12900, proto.Message{"type": board.kind, "start": 1, "num": 10})
			got := c.waitFor(12900)
			if rows := got.Arr("rank_list"); got.Int("type") != board.kind || len(rows) != 2 ||
				rows[0].Int("rid") != leader.RID || rows[0].Int("val1") != points || got.Int("my_idx") != own || got.Int("my_val1") != 3 {
				t.Fatalf("rank %d: %v", board.kind, got)
			}
		}
		record(first, actNow.Add(-time.Minute), 3)
		record(second, actNow.Add(-time.Second), 3)
		read(first, 1, 3)
		record(second, actNow, 1)
		read(second, 2, 4)
		c.send(16650, proto.Message{"bid": board.bid})
		if got := c.waitFor(16650); got.Int("rank") != 2 || len(got.Arr("rank_award")) != 0 {
			t.Fatalf("original preview protocol with local place: %v", got)
		}
	}
}
