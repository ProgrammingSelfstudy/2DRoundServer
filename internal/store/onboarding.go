package store

import (
	"database/sql"
	"errors"
)

type OnboardingPhase int

const (
	OnboardingNone OnboardingPhase = iota
	OnboardingBlack
	OnboardingIntro
	OnboardingName
	OnboardingRecruitStory
	OnboardingRecruit
	OnboardingFight
	OnboardingRewardStory
	OnboardingReward
	OnboardingDone
)

type Onboarding struct {
	Phase    OnboardingPhase
	Step     int64
	Summoned bool
}

func (s *Store) Onboarding(rid int64) (Onboarding, error) {
	var state Onboarding
	err := s.db.QueryRow(`SELECT phase,step,summoned FROM role_onboarding WHERE rid=?`, rid).
		Scan(&state.Phase, &state.Step, &state.Summoned)
	if errors.Is(err, sql.ErrNoRows) {
		return state, nil
	}
	return state, err
}

func (s *Store) AdvanceOnboarding(rid int64, from Onboarding, phase OnboardingPhase, step int64) (bool, error) {
	result, err := s.db.Exec(`UPDATE role_onboarding SET phase=?,step=? WHERE rid=? AND phase=? AND step=?`,
		phase, step, rid, from.Phase, from.Step)
	if err != nil {
		return false, err
	}
	n, err := result.RowsAffected()
	return n != 0, err
}
