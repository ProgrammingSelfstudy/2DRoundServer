package game

import (
	"testing"
	"time"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func TestOriginalOnboardingResumesWithoutPayingTwice(t *testing.T) {
	e := newEnv(t, time.Minute)
	e.login.OriginalOnboarding = true
	a, err := e.st.FindOrCreateAccount(store.PlatformH5, "guidecheck")
	if err != nil {
		t.Fatal(err)
	}
	token, err := e.st.IssueToken(a.ID, 3600)
	if err != nil {
		t.Fatal(err)
	}
	connect := func() *client {
		c := e.dial(true)
		args := loginArgs(a.Account, token)
		for _, field := range args.Arr("args") {
			if field.Str("key") == "platform" {
				field["val"] = store.PlatformH5
			}
		}
		c.send(1164, args)
		if m := c.waitFor(1164); m.Int("code") != 1 {
			t.Fatalf("authenticate: %v", m)
		}
		return c
	}
	c := connect()
	c.send(10191, proto.Message{"name": "", "playform": store.PlatformH5})
	rid := c.waitFor(10191).Int("rid")
	enter := func(c *client) {
		c.send(10192, proto.Message{"rid": rid, "srv_id": "symlf_1"})
		if m := c.waitFor(10192); m.Int("code") != 1 {
			t.Fatalf("enter: %v", m)
		}
		c.send(10300, proto.Message{})
	}
	enter(c)
	if m := c.waitFor(10304); m.Int("play_video") != 1 || c.waitFor(11101).Int("drama_bid") != 10008 {
		t.Fatalf("original beginning: %v", m)
	}
	c.send(11025, proto.Message{})
	if m := c.waitFor(11025); len(m.Arr("partners")) != 0 {
		t.Fatalf("starter before naming: %v", m)
	}
	step := func(bid, index int64) { c.send(11100, proto.Message{"drama_bid": bid, "step_id": index}) }
	step(10008, 2) // An out-of-order terminal report cannot finish the chapter.
	c.waitFor(11100)
	state, err := e.st.Onboarding(rid)
	if err != nil || state.Phase != store.OnboardingBlack {
		t.Fatalf("premature story advance: %#v %v", state, err)
	}
	step(10008, 1)
	step(10008, 2)
	if m := c.waitFor(11101); m.Int("drama_bid") != 10010 {
		t.Fatalf("intro: %v", m)
	}
	c.waitFor(11100)
	for stepID := int64(1); stepID <= 4; stepID++ {
		step(10010, stepID)
	}
	c.waitFor(10342)
	c.waitFor(11100)
	c.send(10343, proto.Message{"name": "引导验证", "sex": 2})
	if m := c.waitFor(11001); len(m.Arr("partners")) != 1 || m.Arr("partners")[0].Int("bid") != starterFemale {
		t.Fatalf("female original starter: %v", m)
	}
	c.waitFor(10343)
	if m := c.waitFor(11101); m.Int("drama_bid") != 10012 {
		t.Fatalf("recruit story: %v", m)
	}
	for stepID := int64(1); stepID <= 3; stepID++ {
		step(10012, stepID)
	}
	if m := c.waitFor(11120); m.Int("id") != 10010 || m.Int("n") != 0 {
		t.Fatalf("recruit guide: %v", m)
	}
	c.waitFor(11100)
	draw := func(c *client) {
		c.send(23201, proto.Message{"group_id": 100, "times": 1, "recruit_type": 1})
		m := c.waitFor(23201)
		if rows := m.Arr("partner_bids"); len(rows) != 1 || rows[0].Int("partner_bid") != onboardingRecruitHero || rows[0].Int("init_star") != 3 {
			t.Fatalf("original first recruit: %v", m)
		}
	}
	checkRecruit := func(c *client) {
		c.send(11121, proto.Message{"id": 10010, "n": 5})
		c.waitFor(11121)
		if m := c.waitFor(11120); m.Int("id") != 10030 {
			t.Fatalf("first-battle guide queue: %v", m)
		}
	}
	draw(c)
	checkRecruit(c)
	c.c.Close()
	c = connect()
	enter(c)
	if m := c.waitFor(11120); m.Int("id") != 10010 || m.Int("n") != 5 {
		t.Fatalf("resume summon result: %v", m)
	}
	draw(c)
	checkRecruit(c)
	c.send(11122, proto.Message{"id": 10010})
	c.waitFor(11122)
	partners, err := e.st.PartnersOf(rid)
	if err != nil || len(partners) != 2 {
		t.Fatalf("repeated recruit changed roster: %v %v", partners, err)
	}
	c.send(11211, proto.Message{"type": 0})
	if m := c.waitFor(11211); len(m.Arr("pos_info")) != 1 || m.Arr("pos_info")[0].Int("id") != partners[0].PartnerID {
		t.Fatalf("the guide must ask the player to add the recruited hero: %v", m)
	}
	slots := []proto.Message{}
	for i, hero := range partners {
		slots = append(slots, proto.Message{"pos": i + 1, "id": hero.PartnerID})
	}
	c.send(11212, proto.Message{"type": 0, "formation_type": 1, "pos_info": slots})
	if m := c.waitFor(11212); m.Int("code") != 1 {
		t.Fatalf("original formation: %v", m)
	}
	c.send(13003, proto.Message{"is_auto": 0})
	if m := c.waitFor(13003); m.Int("code") != 1 {
		t.Fatalf("first fight: %v", m)
	}
	c.waitFor(20027)
	c.send(11122, proto.Message{"id": 10030})
	c.waitFor(11122)
	c.send(20062, proto.Message{})
	if m := c.waitFor(13016); m.Int("result") != 1 {
		t.Fatalf("first battle outcome: %v", m)
	}
	if m := c.waitFor(11101); m.Int("drama_bid") != 10040 {
		t.Fatalf("victory story: %v", m)
	}
	step(10040, 1)
	step(10040, 2)
	if m := c.waitFor(11120); m.Int("id") != 10040 || m.Int("n") != 0 {
		t.Fatalf("reward guide: %v", m)
	}
	c.waitFor(11100)
	c.send(11122, proto.Message{"id": 10040})
	c.waitFor(11122)
	state, err = e.st.Onboarding(rid)
	if err != nil || state.Phase != store.OnboardingReward {
		t.Fatalf("finished before claiming: %#v %v", state, err)
	}
	claim := func(want int64) {
		c.send(13009, proto.Message{"id": 1})
		if m := c.waitFor(13009); m.Int("code") != want {
			t.Fatalf("first milestone: %v", m)
		}
	}
	claim(1)
	claim(0)
	c.c.Close()
	c = connect()
	enter(c)
	if m := c.waitFor(11120); m.Int("id") != 10040 || m.Int("n") != 6 {
		t.Fatalf("resume reward confirmation: %v", m)
	}
	c.send(11122, proto.Message{"id": 10040})
	c.waitFor(11122)
	state, err = e.st.Onboarding(rid)
	role, roleErr := e.st.RoleByID(rid)
	if err != nil || state.Phase != store.OnboardingDone || roleErr != nil || role.Lev != 124 {
		t.Fatalf("onboarding resulted in %#v, role %#v, errors %v %v", state, role, err, roleErr)
	}
}
