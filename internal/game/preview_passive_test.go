package game

import (
	"2droundserver/internal/skillbook"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func trainingCase(t *testing.T, id int64) (*skillbook.Library, int64, PreviewTraining) {
	t.Helper()
	lib, e := skillbook.Default()
	if e != nil {
		t.Fatal(e)
	}
	slot, e := FindGameSkill(id)
	if e != nil {
		t.Fatal(e)
	}
	return lib, trainingAttack(slot.Hero, slot.Star), PreviewTraining{Hero: slot.Hero, Star: slot.Star, Passives: []int64{id}, Interactive: true, TargetCount: 1}
}
func trainingAttack(hero int64, star int) int64 {
	for _, entry := range partnerTable[hero].Stars[strconv.Itoa(star)].Skills {
		if skillTable[entry[1]].Normal == 1 {
			return entry[1]
		}
	}
	for _, entry := range partnerTable[hero].Stars[strconv.Itoa(star)].Skills {
		if skillTable[entry[1]].Type == "active_skill" {
			return entry[1]
		}
	}
	return 0
}
func trainingStep(t *testing.T, l *skillbook.Library, sid int64, op PreviewTraining, event string) SkillReplay {
	t.Helper()
	op.Event = event
	r, e := PreviewGameSkill(l, sid, true, 6, 17, op)
	if e != nil {
		t.Fatal(e)
	}
	return r
}
func TestTrainingActionStacksAndForecastIsImmutable(t *testing.T) {
	l, sid, o := trainingCase(t, 220401)
	r := trainingStep(t, l, sid, o, "equip")
	if r.CasterAfter.Attack != 1000 || r.Passives[0].Triggered {
		t.Fatalf("premature %+v", r.Passives)
	}
	o.Snapshot = r.Snapshot
	r = trainingStep(t, l, sid, o, "cast")
	again := trainingStep(t, l, sid, o, "cast")
	if r.Snapshot != again.Snapshot || r.CasterAfter.Attack != 1020 || r.Statistics.TotalDamage != 1000 || r.Passives[0].DamageWith != r.Passives[0].DamageWithout {
		t.Fatalf("first hit %+v %+v", r.CasterAfter, r.Passives)
	}
	o.Snapshot = r.Snapshot
	r = trainingStep(t, l, sid, o, "cast")
	if r.Caster.Attack != 1020 || r.CasterAfter.Attack != 1040 || r.Statistics.TotalDamage != 1020 || r.Passives[0].DamageWithout != 1000 {
		t.Fatalf("next hit %+v", r.Passives)
	}
	o.Snapshot = r.Snapshot
	o.Passives = nil
	r = trainingStep(t, l, sid, o, "equip")
	if r.CasterAfter.Attack != 1000 {
		t.Fatalf("unequip %+v", r.CasterAfter)
	}
}
func TestTrainingShieldReviveAndOverkill(t *testing.T) {
	l, sid, o := trainingCase(t, 202301)
	r := trainingStep(t, l, sid, o, "equip")
	o.Snapshot = r.Snapshot
	o.HitPercent = 30
	r = trainingStep(t, l, sid, o, "incoming")
	if r.CasterAfter.HP != 4287 || r.Passives[0].TakenWithout != 1463 || r.Passives[0].TakenWith != 713 {
		t.Fatalf("shield %+v %+v", r.CasterAfter, r.Passives)
	}
	l, sid, o = trainingCase(t, 213301)
	o.HitPercent = 200
	r = trainingStep(t, l, sid, o, "incoming")
	if r.CasterAfter.HP != 1250 || r.Statistics.TotalDamage != 9756 || r.Statistics.TotalHPLoss != 5000 || r.Statistics.TotalHealing != 1250 {
		t.Fatalf("revive %+v %+v", r.CasterAfter, r.Statistics)
	}
}
func TestTrainingConditionPerTargetAndRound(t *testing.T) {
	l, sid, o := trainingCase(t, 506401)
	o.Health = map[int64]int64{10: 1}
	r := trainingStep(t, l, sid, o, "cast")
	if r.Passives[0].Triggered {
		t.Fatalf("bleed off %+v", r.Passives)
	}
	o.TargetStatus = "出血"
	r = trainingStep(t, l, sid, o, "cast")
	p := r.Passives[0]
	if !p.Triggered || p.DamageWith != 1100 || p.DamageWithout != 1000 || r.Statistics.TotalHPLoss != 1 {
		t.Fatalf("bleed on %+v %+v", p, r.Statistics)
	}
	l, sid, o = trainingCase(t, 513401)
	r = trainingStep(t, l, sid, o, "equip")
	if r.CasterAfter.Crit != 100 || r.CasterAfter.Attack != 1000 {
		t.Fatalf("full HP branch %+v", r.CasterAfter)
	}
	o.Snapshot = r.Snapshot
	o.Health = map[int64]int64{4: 1499}
	r = trainingStep(t, l, sid, o, "round")
	if r.RoundNumber != 2 || r.CasterAfter.Attack != 1100 || r.CasterAfter.Crit != 0 {
		t.Fatalf("low HP branch %+v", r.CasterAfter)
	}
}
func TestPreviewRosterPassives(t *testing.T) {
	lib, _ := skillbook.Default()
	slots := GameSkillSlots()
	seen := map[int64]bool{}
	covered := 0
	for _, s := range slots {
		if s.Kind != "passive" || seen[s.BID] {
			continue
		}
		seen[s.BID] = true
		sid := trainingAttack(s.Hero, s.Star)
		if sid == 0 {
			t.Fatalf("missing hero attack %d", s.Hero)
		}
		// Some heroes have a passive talent in their normal attack slot. Use their first active skill to test those lineups.
		o := PreviewTraining{Hero: s.Hero, Star: s.Star, Passives: []int64{s.BID}, Interactive: true, Event: "cast", TargetCount: 1}
		r, e := PreviewGameSkill(lib, sid, true, 1, 17, o)
		if e != nil || len(r.Passives) != 1 || r.CasterAfter.MaxHP <= 0 {
			t.Fatalf("%d %s %+v", s.BID, s.Name, e)
		}
		for _, row := range r.Statistics.Rows {
			if row.After < 0 || row.After > row.MaxHP {
				t.Fatalf("%d health %+v", s.BID, row)
			}
		}
		covered++
	}
	t.Log("passive ranks", covered)
}
func TestTrainingScenarioCoverage(t *testing.T) {
	if testing.Short() {
		t.SkipNow()
	}
	lib, _ := skillbook.Default()
	seen := map[int64]bool{}
	var missing []string
	for _, s := range GameSkillSlots() {
		row := skillTable[s.BID]
		if s.Kind != "passive" || len(row.PassiveStats) > 0 || seen[s.BID] {
			continue
		}
		seen[s.BID] = true
		sid := trainingAttack(s.Hero, s.Star)
		if sid == 0 {
			continue
		}
		good := false
		for _, event := range []string{"equip", "cast", "incoming", "allyAct", "allyHit", "allyCrit", "round", "allyControl", "controlSelf", "selfDot", "foeDot", "healAlly", "heroCrit", "allySpeed", "enemyAct"} {
			for _, seed := range []int64{6, 17, 1, 40, 2026, 5, 8, 13, 21, 34, 55, 89, 144} {
				for _, hp := range []int64{5000, 3000, 399, 0} {
					if hp == 0 && event != "incoming" {
						continue
					}
					o := PreviewTraining{Hero: s.Hero, Star: s.Star, Passives: []int64{s.BID}, Health: map[int64]int64{4: max(1, hp), 10: 5000, 1: 200, 2: 0}, Interactive: true, Event: event, HitPercent: 30, TargetCount: 1, TargetCareer: 2}
					switch s.BID / 10 {
					case 22440, 24440, 50640:
						o.TargetStatus = "出血"
					case 27030:
						o.TargetStatus = "迟缓"
					case 24340:
						o.TargetStatus = "弹簧阻击"
					case 53740, 21440, 54740, 55240, 15720, 54640, 55740:
						o.Health[10] = 1
					case 51240:
						o.TargetStatus = "出血"
						o.TargetCareer = 5
					case 53340:
						o.TargetStatus = "缓伤"
					case 51440, 21330, 55140, 76040, 77140, 77540:
						o.HitPercent = 200
					case 51640:
						o.Health[10] = 1
						o.TargetStatus = "空间撕裂"
					case 20840, 76400:
						o.TargetCareer = 5
					case 76300, 15340:
						o.TargetCareer = 4
					case 76200:
						o.TargetCareer = 3
					case 15040:
						o.Health[10] = 5000
					}
					// Also hit with the hero's named active(s) for skill-specific passives.
					attacks := []int64{sid}
					if event == "cast" {
						for _, sk := range partnerTable[s.Hero].Stars[strconv.Itoa(s.Star)].Skills {
							if skillTable[sk[1]].Type == "active_skill" {
								attacks = append(attacks, sk[1])
							}
						}
					}
					for _, bid := range attacks {
						setup := map[int64]string{52140: "enemyBuff", 52440: "allyDebuff", 52640: "allyDebuff", 54240: "allySpeed"}[s.BID/10]
						if setup != "" {
							initial := o
							initial.Event = setup
							if stage, e := PreviewGameSkill(lib, bid, true, 3, seed, initial); e == nil {
								o.Snapshot = stage.Snapshot
							}
						}
						r, e := PreviewGameSkill(lib, bid, true, 3, seed, o)
						if e == nil && len(r.Passives) == 1 && r.Passives[0].Triggered {
							good = true
							break
						}
					}
					if good {
						break
					}
				}
				if good {
					break
				}
			}
			if good {
				break
			}
		}
		if !good {
			missing = append(missing, strconv.FormatInt(s.BID, 10)+" "+s.Name)
		}
	}
	t.Logf("exercised conditional ranks %d", len(seen))
	slices.Sort(missing)
	if len(missing) > 0 {
		t.Errorf("missing positive scenario: %s", strings.Join(missing, ", "))
	}
}

func TestTrainingDefenseShowsTriggerAndContribution(t *testing.T) {
	l, sid, o := trainingCase(t, 762404)
	o.Attribute = "def"
	o.Bonus = 1000
	equip := trainingStep(t, l, sid, o, "equip")
	if equip.CasterAfter.Defense != 231 {
		t.Fatal(equip.CasterAfter)
	}
	o.Snapshot = equip.Snapshot
	o.HitPercent = 30
	r := trainingStep(t, l, sid, o, "incoming")
	p := r.Passives[0]
	if r.CasterAfter.Defense != 237 || r.CasterAfter.HP != 3917 || p.StatsWithout.Defense != 165 || p.TakenWithout != 1176 || p.TakenWith != 1083 || p.HPLossWithout-p.HPLossWith != 93 {
		t.Fatalf("%+v %+v", r.CasterAfter, p)
	}
	if !slices.ContainsFunc(p.Events, func(e passiveLog) bool { return strings.Contains(e.Detail, "231 → 237（+6）") }) {
		t.Fatal(p.Events)
	}
}

func TestTrainingBleedPassiveAppliesToCarriedSkillStatus(t *testing.T) {
	lib, _, options := trainingCase(t, 520401)
	const jetPistol = 520101
	// This seed makes Jet Pistol apply its 20% bleed on the first cast.
	const seed = 108401058
	options.Event = "cast"
	cast, err := PreviewGameSkill(lib, jetPistol, true, 6, seed, options)
	if err != nil {
		t.Fatal(err)
	}
	options.Snapshot = cast.Snapshot
	options.Health = map[int64]int64{10: 1}
	tick := trainingStep(t, lib, jetPistol, options, "round")
	passive := tick.Passives[0]
	if !passive.Triggered || passive.DamageWithout != 150 || passive.DamageWith != 200 || tick.Statistics.TotalHPLoss != 1 || tick.StateHealth[10] != 0 {
		t.Fatalf("bleed tick %+v, health %+v, statistics %+v", passive, tick.StateHealth, tick.Statistics)
	}
}

func TestAuthoredAndNativePassiveShareLiveDefense(t *testing.T) {
	lib, sid, o := trainingCase(t, 762404)
	row := partnerTable[o.Hero].Stars[strconv.Itoa(o.Star)]
	var second int64
	for _, sk := range row.Skills {
		if sk[1]/10 == 76220 {
			second = sk[1]
		}
	}
	if second == 0 {
		t.Fatal("missing companion passive")
	}
	lib, err := lib.Edit(*lib.Find("p_stone"), second)
	if err != nil {
		t.Fatal(err)
	}
	o.Passives = append(o.Passives, second)
	r := trainingStep(t, lib, sid, o, "equip")
	if r.CasterAfter.MaxHP != 6100 || r.CasterAfter.Defense != 23 {
		t.Fatalf("equipped %+v", r.CasterAfter)
	}
	o.Snapshot = r.Snapshot
	r = trainingStep(t, lib, sid, o, "cast")
	if r.CasterAfter.MaxHP != 6100 || r.CasterAfter.Defense != 23 {
		t.Fatalf("cast changed an opening bonus %+v", r.CasterAfter)
	}
}
