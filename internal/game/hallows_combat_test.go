package game

import (
	"math/rand"
	"strconv"
	"testing"
	"time"

	"2droundserver/internal/store"
)

// Counts only primary damage packets; each secondary effect has its own client effect ID.
func TestHallowCombatAllSixtyGrades(t *testing.T) {
	for id := int64(1); id <= 5; id++ {
		for lev := int64(1); lev <= 12; lev++ {
			owned := &hwOne{ID: id, Step: 12, SkillLev: lev, Refine: 1}
			b := newBattleHallow(owned)
			r := hallowsCfg.Combat[b.skill]
			f := &fightSim{round: 3, rng: rand.New(alwaysProc{})}
			for p := int64(1); p <= 5; p++ {
				f.units = append(f.units, fightUnit{pos: p, ours: true, maxHP: 1000000, hp: 500000, atk: 5000, def: 1000})
				f.units = append(f.units, fightUnit{pos: p + 10, maxHP: 1000000, hp: 1000000, atk: 5000, def: 1000})
			}
			play := f.hallowPlay(b, 2)
			primary, secondary, extra := 0, 0, 0
			for _, e := range play.Arr("effect_play") {
				switch e.Int("effect_bid") {
				case r.Effects[0]:
					primary++
					if e.Int("hp_changed") != -(r.Damage + hallowsCfg.Refine[id-1][0].AddDps) {
						t.Fatalf("skill %d wrong true damage %v", b.skill, e)
					}
				case r.Effects[1]:
					secondary++
					if id == 3 && e.Int("hp_changed") != 1000000*r.Rates[0]/1000 {
						t.Fatalf("wrong recovery %d %v", b.skill, e)
					}
				default:
					if len(r.Effects) != 3 || e.Int("effect_bid") != r.Effects[2] {
						t.Fatalf("unexpected effect for %d", b.skill)
					}
					extra++
				}
			}
			wantSecond := r.Targets
			if id == 3 || id == 5 {
				wantSecond = 2
			}
			wantExtra := 0
			if lev >= 10 {
				wantExtra = 2
			}
			if primary != r.Targets || secondary != wantSecond || extra != wantExtra || play.Int("actor") != 31 || b.source.damage != int64(primary)*(r.Damage+b.refine) {
				t.Fatalf("skill %d effects %d/%d/%d damage %d", b.skill, primary, secondary, extra, b.source.damage)
			}
		}
	}
}

func TestHallowSelectionCadenceAndCharge(t *testing.T) {
	e := newEnv(t, time.Hour)
	_, role := e.enter("hallowcast", "神技")
	err := e.st.SaveState(role.RID, hallowsModule, hwState{Hallows: map[string]*hwOne{"1": {ID: 1, Step: 12, SkillLev: 1}, "3": {ID: 3, Step: 12, SkillLev: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []int64{0, 1, 3, 5} {
		c, err := campaignTrainingOf(e.st, role.RID, store.Formation{Type: formDrama, HallowsID: id}, 0)
		if err != nil {
			t.Fatal(err)
		}
		b := newBattleHallow(c.hallow)
		if id == 0 || id == 5 {
			if b != nil {
				t.Fatal("unowned/empty selection", id)
			}
			continue
		}
		u := fightUnit{pos: 1, ours: true, hp: 100000000, maxHP: 100000000, atk: 1000, hallow: b}
		c.applyHallow(&u)
		if id == 1 && (u.atk != 1100 || u.hitBonus() != 100) || id == 3 && (u.guild.tenacity != 100 || u.hallowCure != 100 || u.healReceived != 100) {
			t.Fatalf("wrong team training for %d: %+v", id, u)
		}
		o := b.object(c.hallow)
		if o.Int("object_type") != 4 || o.Int("pos") != 31 || o.Arr("skills")[0].Int("skill_bid") != b.skill {
			t.Fatalf("hallow object %v", o)
		}
		rs, _, _ := playFightOpts([]fightUnit{u}, []fightUnit{{pos: 11, hp: 100000000, maxHP: 100000000, atk: 1}}, rand.New(rand.NewSource(4)), 6, true)
		if len(rs) != 6 {
			t.Fatal("simulated rounds", len(rs))
		}
		for n, r := range rs {
			count := 0
			for _, p := range r.plays {
				if p.Int("actor") == 31 {
					count++
				}
			}
			if (n+1)%3 == 0 && count != 1 || (n+1)%3 != 0 && count != 0 || roundStart(r, n, combatDrama).Arr("hallows_list")[0].Int("val") != int64(n%3+1) {
				t.Fatalf("round %d casts %d", n+1, count)
			}
		}
	}
}

func TestHallowAllFifteenTeamUnlocks(t *testing.T) {
	e := newEnv(t, time.Hour)
	_, role := e.enter("hallowstats", "神器")
	for id := int64(1); id <= 5; id++ {
		previous := map[string]int64{}
		for _, row := range hallowsCfg.SkillAttr[id-1] {
			err := e.st.SaveState(role.RID, hallowsModule, hwState{Hallows: map[string]*hwOne{strconv.FormatInt(id, 10): {ID: id, Step: row.Level, SkillLev: 1}}})
			if err != nil {
				t.Fatal(err)
			}
			c, err := campaignTrainingOf(e.st, role.RID, store.Formation{Type: formDrama, HallowsID: id}, 0)
			if err != nil {
				t.Fatal(err)
			}
			u := fightUnit{atk: 1000, def: 1000, baseSpeed: 1000}
			c.applyHallow(&u)
			u.addTraining(c.forHero(store.Partner{}))
			got := map[string]int64{"atk_per": u.atk - 1000, "def_per": u.def - 1000, "hit_rate": u.hitBonus(), "speed": u.speed - 1000, "res": u.damageResist, "tenacity": u.guild.tenacity, "cure": u.hallowCure, "be_cure": u.healReceived, "dodge_rate": u.dodgeRate, "crit_rate": u.crit, "crit_ratio": u.critRatio}
			for _, v := range row.Attr {
				previous[v.Key] += v.Val
			}
			for k, v := range got {
				if previous[k] != v {
					t.Fatalf("hallow %d step %d got %s=%d expected %d", id, row.Level, k, v, previous[k])
				}
			}
		}
	}
}
