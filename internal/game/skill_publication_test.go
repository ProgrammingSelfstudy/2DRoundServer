package game

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
	"2droundserver/internal/store"
)

// Count distinct HP losses and make sure the optional burn stays within the
// damaged group, even after encoding and decoding a real campaign 20004.
func checkPublishedStorm(t *testing.T, report proto.Message, n int) {
	t.Helper()
	for _, p := range report.Arr("skill_plays") {
		if p.Int("skill_bid") != 151101 {
			continue
		}
		hits, burns := map[int64]bool{}, map[int64]bool{}
		for _, e := range p.Arr("effect_play") {
			pos := e.Int("target")
			if pos < 10 || pos > 18 {
				t.Fatalf("unexpected enemy position %d", pos)
			}
			if e.Int("hp_changed") < 0 && e.Int("is_hit") == 1 {
				hits[pos] = true
			}
			if len(e.Arr("buff_list")) > 0 {
				burns[pos] = true
			}
		}
		if len(hits) != n || len(burns) != min(n, 2) {
			t.Fatalf("expected %d hit and %d burned, got %v / %v", n, min(n, 2), hits, burns)
		}
		for pos := range burns {
			if !hits[pos] {
				t.Fatalf("burned an unselected position %d", pos)
			}
		}
		return
	}
	t.Fatal("published skill absent from combat report")
}
func TestPublishedSkillTargetCountInH5Campaign(t *testing.T) {
	e := newDungeonEnv(t)
	for _, n := range []int{5, 3} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			pub, err := e.st.SkillPublication()
			if err != nil {
				t.Fatal(err)
			}
			sk := *pub.Library.Find("storm")
			sk.Targets = slices.Clone(sk.Targets)
			sk.Effects = slices.Clone(sk.Effects)
			sk.Targets[0].Take = skillbook.Take(n)
			sk.FirstRound, sk.Effects[0].SureHit = 1, true
			sk.Effects[0].Pct = 1 // Keep the targets alive for the burn.
			lib, err := pub.Library.Edit(sk, 151101)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := e.st.PublishSkills(pub.Revision, lib, "test"); err != nil {
				t.Fatal(err)
			}
			for _, available := range []int{6, 2, 0} {
				replay, err := PreviewSkill(lib, sk, 151101, available, 12345, PreviewTraining{})
				if err != nil {
					t.Fatal(err)
				}
				if len(replay.Targets) != min(n, available) || !strings.Contains(replay.Description, fmt.Sprintf("%d名", n)) {
					t.Fatalf("preview %v %s", replay.Targets, replay.Description)
				}
				if available > 0 {
					checkPublishedStorm(t, replay.Actions, min(n, available))
				}
			}
			c, role := enterDungeonRole(e, store.PlatformH5, fmt.Sprintf("authored%d", n), fmt.Sprintf("训练%d", n))
			seedH5EligibilityRoster(t, e, role.RID, store.PartnerSeed{BID: 10502, Star: 5})
			strengthenDungeonHeroes(t, e.st, role.RID)
			wave := dungeonByID[10180]
			if err := e.st.SaveDrama(store.Drama{RID: role.RID, Mode: wave.Mode, ChapterID: wave.Chapter, DunID: wave.ID, MaxDunID: wave.ID, Status: dungeonNotCleared}); err != nil {
				t.Fatal(err)
			}
			c.send(13003, proto.Message{})
			if v := c.waitFor(13003); v.Int("code") != 1 {
				t.Fatalf("cannot enter campaign: %v", v)
			}
			intro := c.waitFor(20027)
			metadata := intro.Arr("string_ext_args")
			if !slices.ContainsFunc(metadata, func(m proto.Message) bool {
				return strings.Contains(m.Str("param"), `"151101":"燎原"`)
			}) {
				t.Fatal("campaign report lost its published skill name")
			}
			foes := 0
			for _, o := range intro.Arr("objects") {
				if o.Int("group") == 2 && o.Int("hp") > 0 {
					foes++
				}
			}
			if foes != 5 {
				t.Fatalf("test wave has %d living enemies", foes)
			}
			c.send(20001, nil)
			c.waitFor(20002)
			c.send(20019, nil)
			checkPublishedStorm(t, c.waitFor(20004), n)
		})
	}
}

func TestSkillPreviewTrainingCarriesHPToDeath(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	options := PreviewTraining{TargetCount: 3, Attribute: "atk", Bonus: 100}
	first, err := PreviewGameSkill(lib, 150101, true, 6, 17, options)
	if err != nil {
		t.Fatal(err)
	}
	if first.Attribute.Before != 1000 || first.Attribute.After != 2000 || first.Statistics.TotalDamage != 10260 || first.Statistics.DamagedTargets != 3 {
		t.Fatalf("first cast: %+v", first.Statistics)
	}
	options.Health = map[int64]int64{}
	for _, row := range first.Statistics.Rows {
		options.Health[row.Pos] = row.After
		if row.Pos <= 12 && (row.Before != 5000 || row.After != 1580) {
			t.Fatalf("first target %+v", row)
		}
	}
	second, err := PreviewGameSkill(lib, 150101, true, 6, 17, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range second.Statistics.Rows {
		options.Health[row.Pos] = row.After
		if row.Pos <= 12 && (row.Before != 1580 || row.After != 0 || row.Damage != 3420 || row.HPLoss != 1580) {
			t.Fatalf("lethal target %+v", row)
		}
		if row.Pos > 12 && (row.After != 5000 || row.Selected) {
			t.Fatalf("unselected target %+v", row)
		}
	}
	if second.Statistics.TotalDamage != 10260 || second.Statistics.TotalHPLoss != 4740 {
		t.Fatalf("lethal totals: %+v", second.Statistics)
	}
	third, err := PreviewGameSkill(lib, 150101, true, 6, 17, options)
	if err != nil || !slices.Equal(third.Targets, []int64{13, 14, 15}) {
		t.Fatalf("retarget after death %v %v", third.Targets, err)
	}
	original, err := PreviewGameSkill(lib, 150101, true, 6, 17, PreviewTraining{})
	if err != nil || original.Statistics.TotalDamage != 1710 || len(original.Targets) != 1 {
		t.Fatalf("training affected original: %v %v", original.Statistics, err)
	}
	storm := *lib.Find("storm")
	old := storm.Targets[0].Take
	test, err := PreviewSkill(lib, storm, 151101, 6, 17, PreviewTraining{TargetCount: 2, Bonus: 100})
	if err != nil || len(test.Targets) != 2 || test.Statistics.DamagedTargets != 2 || lib.Find("storm").Targets[0].Take != old {
		t.Fatalf("template training: %v, %v", test.Statistics, err)
	}
}

func TestOverkillAtOneHP(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	opt := PreviewTraining{TargetCount: 1, Attribute: "atk", Bonus: 1000}
	for _, bid := range []int64{150001, 151101, 541314} {
		opt.Health = nil
		full, err := PreviewGameSkill(lib, bid, true, 1, 17, opt)
		if err != nil {
			t.Fatal(err)
		}
		opt.Health = map[int64]int64{10: 1}
		lethal, err := PreviewGameSkill(lib, bid, true, 1, 17, opt)
		if err != nil {
			t.Fatal(err)
		}
		stats := lethal.Statistics
		if stats.TotalDamage != full.Statistics.TotalDamage || stats.TotalHPLoss != 1 || stats.DamagedTargets != 1 {
			t.Fatalf("%d full %+v, low %+v", bid, full.Statistics, stats)
		}
		i := slices.IndexFunc(stats.Rows, func(row PreviewTarget) bool { return row.Pos == 10 })
		if i < 0 || stats.Rows[i].Before != 1 || stats.Rows[i].After != 0 || stats.Rows[i].DamageHits != 1 {
			t.Fatalf("%d lethal target: %+v", bid, stats.Rows)
		}
		if bid == 150001 && (stats.TotalDamage != 11000 || full.Statistics.TotalHPLoss != 5000) {
			t.Fatalf("Sabo normal attack: %+v", stats)
		}
		opt.Health[10] = 0
		empty, err := PreviewGameSkill(lib, bid, true, 1, 17, opt)
		if err != nil || empty.Statistics.TotalDamage != 0 || empty.Statistics.TotalHPLoss != 0 {
			t.Fatalf("%d already defeated: %+v %v", bid, empty.Statistics, err)
		}
	}
}

func TestPreviewStatisticsPreservesDamageAcrossHealingAndMisses(t *testing.T) {
	objects := []proto.Message{{"pos": 10, "group": 2, "hp": 100, "hp_max": 100}, {"pos": 11, "group": 2, "hp": 100, "hp_max": 100}}
	effects := []proto.Message{{"target": 10, "is_hit": 1, "hp": 65}, {"target": 10, "is_hit": 1, "hp": 35}, {"target": 10, "is_hit": 1, "hp": 100}, {"target": 11, "is_hit": 0, "hp": 0}}
	stats := previewStatistics(objects, []proto.Message{{"effect_play": effects}}, []int64{10, 11})
	if stats.TotalDamage != 65 || stats.TotalHPLoss != 65 || stats.TotalHealing != 65 || stats.DamagedTargets != 1 || stats.Rows[0].DamageHits != 2 || stats.Rows[0].After != 100 || stats.Rows[1].After != 100 || stats.Rows[1].Misses != 1 {
		t.Fatalf("stats: %+v", stats)
	}
}

func TestTrainingPassivesChangeCasterAndSubsequentHits(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	options := PreviewTraining{Hero: 30506, Star: 5, Passives: []int64{150201, 150401}, TargetCount: 2, Health: map[int64]int64{4: 4000, 10: 3501, 11: 3500}, CasterMaxHP: 5000}
	cast, err := PreviewGameSkill(lib, 150001, true, 2, 17, options)
	if err != nil {
		t.Fatal(err)
	}
	if cast.Caster.HP != 4250 || cast.Caster.MaxHP != 5250 || cast.Caster.Attack != 1150 || cast.Caster.Speed != 100 || len(cast.Passives) != 2 {
		t.Fatalf("enabled passive panel: %+v, %+v", cast.Caster, cast.Passives)
	}
	if rows := cast.Statistics.Rows; rows[0].Damage != 1322 || rows[1].Damage != 1150 {
		t.Fatalf("target HP must be strictly above 70 percent: %+v", rows)
	}
	// On a custom active the same native passive is evaluated on each hit.
	active := *lib.Find("storm")
	active.Effects = []skillbook.Effect{{Kind: "damage", Group: active.Targets[0].ID, Pct: 100, Hits: 2, SureHit: true, True: true, NoCrit: true}}
	options.TargetCount = 1
	powered, err := PreviewSkill(lib, active, 150101, 1, 17, options)
	if err != nil {
		t.Fatal(err)
	}
	options.Passives = []int64{150201}
	plain, err := PreviewSkill(lib, active, 150101, 1, 17, options)
	if err != nil || powered.Statistics.TotalDamage <= plain.Statistics.TotalDamage || powered.Statistics.Rows[0].DamageHits != 2 {
		t.Fatalf("published strike modifier: %+v / %+v, %v", powered.Statistics, plain.Statistics, err)
	}
	options.Passives = nil
	options.Health[4] = 4250
	options.CasterMaxHP = 5250
	off, err := PreviewGameSkill(lib, 150001, true, 2, 17, options)
	if err != nil || off.Caster.HP != 4000 || off.Caster.MaxHP != 5000 || off.Caster.Attack != 1000 {
		t.Fatalf("removing passive: %+v %v", off.Caster, err)
	}
	drake, err := PreviewGameSkill(lib, 226001, true, 1, 17, PreviewTraining{Hero: 10503, Star: 5, Passives: []int64{226201}})
	if err != nil || drake.Caster.Speed != 110 || drake.Caster.MaxHP != 5750 {
		t.Fatalf("Drake stats: %+v %v", drake.Caster, err)
	}
	options.Passives = []int64{226201}
	if _, err = PreviewGameSkill(lib, 150001, true, 1, 17, options); err == nil {
		t.Fatal("accepted another hero's passive")
	}
}

func TestTransformedPreviewDealsDamageAndAccountsForHPCost(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	report, err := PreviewGameSkill(lib, 541314, true, 6, 17, PreviewTraining{TargetCount: 2})
	if err != nil {
		t.Fatal(err)
	}
	if report.Statistics.TotalDamage != 8000 || !slices.Equal(report.Targets, []int64{10, 11}) {
		t.Fatalf("transformed cast: %+v", report)
	}
	cost := report.Statistics.Rows[0]
	if cost.Pos != 4 || cost.HPCost != 2000 || cost.Damage != 0 || cost.After != 3000 {
		t.Fatalf("caster cost: %+v", cost)
	}
}
