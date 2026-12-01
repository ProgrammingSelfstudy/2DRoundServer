package game

import (
	"slices"
	"testing"

	"2droundserver/internal/skillbook"
)

func teamTestAction(t *testing.T, l *skillbook.Library, snapshot string, q TeamAction) SkillReplay {
	t.Helper()
	r, e := PreviewGameSkill(l, 545301, true, 6, 17, PreviewTraining{Snapshot: snapshot, Team: &q})
	if e != nil {
		t.Fatal(e)
	}
	return r
}

func TestPreviewTeamSupportPassiveUsesActualBuffRecipients(t *testing.T) {
	l, _ := skillbook.Default()
	start := teamTestAction(t, l, "", TeamAction{Action: "start", Members: []TeamSlot{{1, 10502, 5}, {4, 10501, 5}, {13, 30506, 5}}})
	r := teamTestAction(t, l, start.Snapshot, TeamAction{Action: "cast", Actor: 4, Skill: 216301})
	for _, trace := range r.Team.Traces {
		if trace.Owner != 4 || trace.Skill != 216401 {
			continue
		}
		var recipients []int64
		for _, impact := range trace.Impacts {
			if impact.On.Crit-impact.Off.Crit == 100 {
				recipients = append(recipients, impact.Pos)
			}
		}
		if slices.Equal(recipients, []int64{1, 4}) {
			return
		}
	}
	t.Fatalf("critical chance should increase on the two buff recipients: %+v", r.Team.Traces)
}

func TestPreviewTeamSpringBacklashUsesStatusSource(t *testing.T) {
	l, _ := skillbook.Default()
	start := teamTestAction(t, l, "", TeamAction{Action: "start", Members: []TeamSlot{{1, 10507, 5}, {10, 10502, 6}, {13, 10502, 6}, {15, 10502, 6}}})
	marked := teamTestAction(t, l, start.Snapshot, TeamAction{Action: "cast", Actor: 1, Skill: 243101})
	r := teamTestAction(t, l, marked.Snapshot, TeamAction{Action: "cast", Actor: 13, Skill: 151001})
	for _, trace := range r.Team.Traces {
		if trace.Owner == 1 && trace.Skill == 243401 && slices.ContainsFunc(trace.Impacts, func(impact teamImpact) bool {
			return impact.Pos == 13 && impact.DamageOff > 0 && impact.DamageOn == impact.DamageOff*110/100 && impact.LossOn > impact.LossOff
		}) {
			return
		}
	}
	t.Fatalf("the marked caster should take backlash strengthened by Bellamy: %+v", r.Team.Traces)
}

func TestPreviewTeamDeathChecksStatusBeforeClearingIt(t *testing.T) {
	l, _ := skillbook.Default()
	start := teamTestAction(t, l, "", TeamAction{Action: "start", Members: []TeamSlot{{1, 10502, 15}, {4, 50508, 5}, {13, 10502, 5}, {14, 10502, 5}}})
	marked := teamTestAction(t, l, start.Snapshot, TeamAction{Action: "cast", Actor: 4, Skill: 516101})
	first := teamTestAction(t, l, marked.Snapshot, TeamAction{Action: "cast", Actor: 13, Skill: 151001})
	second := teamTestAction(t, l, first.Snapshot, TeamAction{Action: "cast", Actor: 14, Skill: 151001})
	r := teamTestAction(t, l, second.Snapshot, TeamAction{Action: "cast", Actor: 1, Skill: 151104})
	for _, trace := range r.Team.Traces {
		if trace.Owner == 4 && trace.Skill == 516401 && slices.ContainsFunc(trace.Impacts, func(impact teamImpact) bool {
			return impact.Pos == 1 && impact.On.HP > impact.Off.HP
		}) {
			return
		}
	}
	t.Fatalf("the marked enemy's death should trigger Whitebeard's healing: %+v", r.Team.Traces)
}

func TestPreviewTeamsAttributeAllyFollowupAndDefender(t *testing.T) {
	l, _ := skillbook.Default()
	slots := []TeamSlot{{4, 70502, 5}, {1, 70514, 5}, {13, 70522, 15}, {10, 10505, 5}}
	start := teamTestAction(t, l, "", TeamAction{Action: "start", Members: slots})
	r := teamTestAction(t, l, start.Snapshot, TeamAction{Action: "cast", Actor: 4, Skill: 545001})
	t.Logf("round=%d actor=%d hit=%v", r.RoundNumber, r.Team.Actor, r.Statistics.HitPositions)
	var follow bool
	for _, trace := range r.Team.Traces {
		if trace.Owner == 1 && trace.Skill/10 == 75430 {
			for _, d := range trace.Impacts {
				if d.Pos > 9 && d.DamageOn > d.DamageOff && d.LossOn > d.LossOff {
					follow = true
					t.Logf("follow-up %d damage %d -> %d", d.Pos, d.DamageOff, d.DamageOn)
				}
			}
		}
	}
	if !follow || len(r.Statistics.HitPositions) != 1 {
		t.Fatalf("missing allied follow-up %+v, stats %+v", r.Team.Traces, r.Statistics)
	}
	for _, v := range r.Team.Members {
		if v.Pos == 13 && (v.After.HP >= v.Before.HP || v.After.Defense <= v.Before.Defense) {
			t.Fatalf("enemy did not react to follow-up %+v traces %+v", v, r.Team.Traces)
		}
	}
	again := teamTestAction(t, l, start.Snapshot, TeamAction{Action: "cast", Actor: 4, Skill: 545001})
	if r.Snapshot != again.Snapshot {
		t.Fatal("input snapshot mutated")
	}
	if _, e := PreviewGameSkill(l, 545301, true, 6, 17, PreviewTraining{Snapshot: r.Snapshot, Team: &TeamAction{Action: "cast", Actor: 4, Skill: 545001}}); e == nil {
		t.Fatal("duplicate turn")
	}
	if _, e := PreviewGameSkill(l, 545301, true, 6, 17, PreviewTraining{Snapshot: r.Snapshot, Team: &TeamAction{Action: "cast", Actor: 13, Skill: 545001}}); e == nil {
		t.Fatal("unowned skill")
	}
	enemy := teamTestAction(t, l, r.Snapshot, TeamAction{Action: "next"})
	if enemy.Team.Actor == 4 {
		t.Fatal("actor played twice")
	}
}
func TestTeamPreviewMirrorAndEnd(t *testing.T) {
	l, _ := skillbook.Default()
	slots := []TeamSlot{{4, 10505, 5}, {13, 10505, 5}}
	start := teamTestAction(t, l, "", TeamAction{Action: "start", Members: slots})
	r := teamTestAction(t, l, start.Snapshot, TeamAction{Action: "cast", Actor: 13, Skill: 220001})
	if len(r.Statistics.HitPositions) != 1 || r.Statistics.HitPositions[0] != 4 || r.Team.Members[0].After.HP >= r.Team.Members[0].Before.HP {
		t.Fatalf("enemy did not hit our hero %+v", r.Statistics)
	}
	if !slices.ContainsFunc(r.Team.Traces, func(p teamTrace) bool { return p.Owner == 13 && p.Skill/10 == 22040 }) || slices.ContainsFunc(r.Team.Traces, func(p teamTrace) bool { return p.Owner == 4 && p.Skill/10 == 22040 && len(p.Events) > 0 }) {
		t.Fatalf("mirrored passive attribution %+v", r.Team.Traces)
	}
	for i := 0; i < 46 && r.Team.Result == ""; i++ {
		r = teamTestAction(t, l, r.Snapshot, TeamAction{Action: "next"})
	}
	if r.Team.Result == "" {
		t.Fatal("battle did not end")
	}
}
func TestPiercingWilleOnlyHitsLivingTargets(t *testing.T) {
	l, _ := skillbook.Default()
	op := PreviewTraining{Hero: 70502, Star: 5, Interactive: true, Attribute: "atk", Bonus: 10, Health: map[int64]int64{10: 0, 11: 0, 12: 0}}
	r := trainingStep(t, l, 545301, op, "cast")
	if !slices.Equal(r.Statistics.HitPositions, []int64{13, 14, 15}) || r.Statistics.TotalDamage != 3201 {
		t.Fatal(r.Statistics)
	}
	op.Bonus, op.Passives = 0, []int64{545201}
	r = trainingStep(t, l, 545301, op, "cast")
	if !slices.Equal(r.Statistics.HitPositions, []int64{13, 14, 15}) || r.Statistics.TotalDamage != 3251 {
		t.Fatal("the opening round's Silent Field on one survivor must add 50", r.Statistics)
	}
}

func TestPiercingWilleUsesArmorAndTargetDebuffs(t *testing.T) {
	l, _ := skillbook.Default()
	op := PreviewTraining{Hero: 70502, Star: 5, Interactive: true, EnemyDefense: 600, TargetCount: 1}
	plain := trainingStep(t, l, 545301, op, "cast")
	op.TargetStatus = "出血"
	marked := trainingStep(t, l, 545301, op, "cast")
	if plain.Statistics.TotalDamage != 538 || marked.Statistics.TotalDamage != 588 {
		t.Fatalf("piercing with 20%% penetration and one debuff: %d / %d", plain.Statistics.TotalDamage, marked.Statistics.TotalDamage)
	}
}

func TestEnemyLuffyFollowsUpAgainstMostPopulatedRank(t *testing.T) {
	l, _ := skillbook.Default()
	members := []TeamSlot{{1, 70522, 15}, {2, 70522, 15}, {7, 70522, 15}, {10, 70544, 5}, {13, 70502, 5}}
	opening := teamTestAction(t, l, "", TeamAction{Action: "start", Members: members})
	r := teamTestAction(t, l, opening.Snapshot, TeamAction{Action: "cast", Actor: 13, Skill: 545001})
	var victims []int64
	for _, tr := range r.Team.Traces {
		if tr.Owner == 10 && tr.Skill == 777201 {
			for _, d := range tr.Impacts {
				if d.DamageOn > d.DamageOff {
					victims = append(victims, d.Pos)
				}
			}
		}
	}
	slices.Sort(victims)
	if !slices.Equal(victims, []int64{1, 2}) {
		t.Fatalf("enemy follow-up hit %v", victims)
	}
}
