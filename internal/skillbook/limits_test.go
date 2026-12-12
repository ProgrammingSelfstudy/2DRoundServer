package skillbook

import (
	"strings"
	"testing"
)

func TestDraftLimitsApplyToBothEditors(t *testing.T) {
	lib, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	base := lib.Config.Skills[0]
	for _, change := range []func(*Skill){
		func(s *Skill) { s.Name = strings.Repeat("技", 22) },
		func(s *Skill) { s.Name = "one\ntwo" },
		func(s *Skill) { s.Targets = make([]Group, 17) },
		func(s *Skill) { s.Effects = make([]Effect, 33) },
	} {
		draft := base
		change(&draft)
		if _, err := lib.Edit(draft, 0); err == nil {
			t.Fatal("unbounded template accepted")
		}
		if _, err := lib.EditSlot(50, base.ID, draft); err == nil {
			t.Fatal("unbounded hero slot accepted")
		}
	}
}

func TestDrainingReplayDoesNotResetEventLimit(t *testing.T) {
	r := Runtime{b: &battle{}}
	for range eventBudget {
		r.b.emit(Event{})
		if len(r.drain()) != 1 {
			t.Fatal("event lost within budget")
		}
	}
	r.b.emit(Event{})
	if !r.Exhausted() || len(r.drain()) != 0 {
		t.Fatal("event budget reset on drain")
	}
}
