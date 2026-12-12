package game

import (
	"strings"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
)

func TestOversizeSkillPresentationPreservesBattleIntroAndHP(t *testing.T) {
	base := proto.Message{"objects": []proto.Message{{"pos": 1, "hp": 1}}, "string_ext_args": []proto.Message{{"param": "original"}}}
	opening := &skillOpening{presentation: strings.Repeat("技", proto.MaxPayload), health: map[int64][2]int64{1: {19, 20}}}
	got := withPublishedSkills(base, []fightRound{{skillOpening: opening}})
	if len(got.Arr("string_ext_args")) != 1 || got.Arr("string_ext_args")[0].Str("param") != "original" || got.Arr("objects")[0].Int("hp") != 19 {
		t.Fatalf("lost battle fields after cosmetic fallback")
	}
	if base.Arr("objects")[0].Int("hp") != 1 {
		t.Fatal("mutated shared native intro")
	}
}

func TestTooLargeReplayAndPublishedNamesReject(t *testing.T) {
	if _, err := (SkillReplay{Name: strings.Repeat("s", 2<<20)}).ResponseJSON(); err == nil {
		t.Fatal("over-budget replay accepted")
	}
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateSkillOpening(lib); err != nil {
		t.Fatalf("default configuration: %v", err)
	}
	lib.Config.Statuses[0].Name = strings.Repeat("X", proto.MaxPayload)
	if err := ValidateSkillOpening(lib); err == nil {
		t.Fatal("opening without room for battle fields")
	}
}
