package game

import (
	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

const onboardingRecruitHero = 10302

type openingStory struct {
	bid   int64
	steps int64
	next  store.OnboardingPhase
}

// The last 11100 for a story uses len(act)+1. The phase order comes from the
// new-role traces in testdata/captures/original-2026-10-22 and original-2026-11-05-newrole.
var openingStories = map[store.OnboardingPhase]openingStory{
	store.OnboardingBlack:        {10008, 2, store.OnboardingIntro},
	store.OnboardingIntro:        {10010, 4, store.OnboardingName},
	store.OnboardingRecruitStory: {10012, 3, store.OnboardingRecruit},
	store.OnboardingRewardStory:  {10040, 2, store.OnboardingReward},
}

func originalOnboardingHero(bid int64) bool {
	return bid == starterMale || bid == starterFemale || bid == onboardingRecruitHero
}

func hasOriginalOnboarding(st *store.Store, rid int64) (bool, error) {
	state, err := st.Onboarding(rid)
	return state.Phase != store.OnboardingNone, err
}

func rewardGuideCheckpoint(st *store.Store, rid int64) (int64, error) {
	ids, err := st.DramaMilestonesTaken(rid)
	for _, id := range ids {
		if id == 1 {
			return 6, err
		}
	}
	return 0, err
}

func sendOriginalGuide(s *gateway.Session, id, n int64) error {
	return s.Send(11120, proto.Message{"id": id, "n": n})
}

func pushOriginalOnboarding(s *gateway.Session, st *store.Store, state store.Onboarding) error {
	if story, ok := openingStories[state.Phase]; ok {
		return s.Send(11101, proto.Message{"drama_bid": story.bid})
	}
	switch state.Phase {
	case store.OnboardingName:
		return s.Send(10342, proto.Message{})
	case store.OnboardingRecruit:
		checkpoint := int64(0)
		if state.Summoned {
			checkpoint = 5
		}
		return sendOriginalGuide(s, 10010, checkpoint)
	case store.OnboardingFight:
		return sendOriginalGuide(s, 10030, state.Step)
	case store.OnboardingReward:
		checkpoint, err := rewardGuideCheckpoint(st, s.Role().RID)
		if err != nil {
			return err
		}
		return sendOriginalGuide(s, 10040, checkpoint)
	}
	return nil
}

func advanceOriginalVictory(s *gateway.Session, st *store.Store, state store.Onboarding, maxDungeon int64) (bool, error) {
	if state.Phase != store.OnboardingFight || maxDungeon < dramaChain.First {
		return false, nil
	}
	changed, err := st.AdvanceOnboarding(s.Role().RID, state, store.OnboardingRewardStory, 0)
	if err != nil || !changed {
		return changed, err
	}
	return true, pushOriginalOnboarding(s, st, store.Onboarding{Phase: store.OnboardingRewardStory})
}

// The original chapter stops are persisted for enrolled roles. All other story
// and guide commands keep their ordinary acknowledgements.
func registerOpeningStory(r *gateway.Router, st *store.Store) {
	r.Handle(11100, func(s *gateway.Session, req proto.Message) error {
		ack := func() error { return s.Send(11100, proto.Message{}) }
		if s.Role() == nil {
			return ack()
		}
		rid := s.Role().RID
		state, err := st.Onboarding(rid)
		if err != nil {
			return err
		}
		bid := req.Int("drama_bid")
		step := req.Int("step_id")
		story, wantsStory := openingStories[state.Phase]
		terminal := true
		if state.Phase != store.OnboardingNone {
			for _, chapter := range openingStories {
				if chapter.bid == bid && step < chapter.steps {
					terminal = false
					break
				}
			}
		}
		if !wantsStory || bid != story.bid || step != state.Step+1 || step > story.steps {
			if terminal {
				return ack()
			}
			return nil
		}
		next, nextStep := state.Phase, step
		if step == story.steps {
			next, nextStep = story.next, 0
		}
		changed, err := st.AdvanceOnboarding(rid, state, next, nextStep)
		if err != nil {
			return err
		}
		if changed && next != state.Phase {
			if err := pushOriginalOnboarding(s, st, store.Onboarding{Phase: next}); err != nil {
				return err
			}
		}
		if terminal {
			return ack()
		}
		return nil
	})
}

func registerOpeningGuides(r *gateway.Router, st *store.Store) {
	r.Handle(11121, func(s *gateway.Session, req proto.Message) error {
		id, n := req.Int("id"), req.Int("n")
		ack := func() error { return s.Send(11121, proto.Message{"id": id, "n": n}) }
		if s.Role() == nil || id != 10010 || n != 5 {
			return ack()
		}
		rid := s.Role().RID
		state, err := st.Onboarding(rid)
		if err != nil {
			return err
		}
		if state.Phase != store.OnboardingRecruit || !state.Summoned {
			return ack()
		}
		if state.Step < n {
			if _, err := st.AdvanceOnboarding(rid, state, state.Phase, n); err != nil {
				return err
			}
		}
		if err := ack(); err != nil {
			return err
		}
		// The original queues the fight guide before the player confirms the summon reveal.
		return sendOriginalGuide(s, 10030, 0)
	})
	r.Handle(11122, func(s *gateway.Session, req proto.Message) error {
		ack := func() error { return s.Send(11122, proto.Message{}) }
		if s.Role() == nil {
			return ack()
		}
		rid := s.Role().RID
		state, err := st.Onboarding(rid)
		if err != nil {
			return err
		}
		skipped := req.Int("is_skip") == 1
		next, step := state.Phase, state.Step
		switch {
		case state.Phase == store.OnboardingRecruit && req.Int("id") == 10010 && (state.Summoned || skipped):
			next, step = store.OnboardingFight, 0
		case state.Phase == store.OnboardingFight && req.Int("id") == 10030 && skipped:
			step = 1
		case state.Phase == store.OnboardingReward && req.Int("id") == 10040:
			claimed, err := rewardGuideCheckpoint(st, rid)
			if err != nil {
				return err
			}
			if skipped || claimed != 0 {
				next, step = store.OnboardingDone, 0
			}
		}
		if next == state.Phase && step == state.Step {
			return ack()
		}
		changed, err := st.AdvanceOnboarding(rid, state, next, step)
		if err != nil {
			return err
		}
		if err := ack(); err != nil || !changed || state.Phase != store.OnboardingRecruit || state.Step == 5 {
			return err
		}
		return sendOriginalGuide(s, 10030, 0)
	})
}
