package game

import (
	"fmt"
	"math/rand"
	"testing"
)

func TestRemainingWornGrades(t *testing.T) {
	var count int
	for id, w := range wornRules {
		switch w.Group {
		case 70023, 70031, 70100, 70101, 70102, 70106, 75000, 75020:
		default:
			continue
		}
		count++
		t.Run(fmt.Sprint(id), func(t *testing.T) {
			f := supportFixture()
			f.rng = rand.New(alwaysProc{})
			f.duel = true
			u, v := &f.units[0], &f.units[3]
			u.worn.groups = map[int64]int64{w.Group: id}
			u.hp, u.maxHP, u.atk = 1000, 1000, 100
			u.speed = 1000
			v.maxHP, v.hp = 10000, 8000
			switch w.Group {
			case 70023:
				u.hp = 0
				f.wornHit(v, u, 100, nil)
				if u.hp != 1 || id == 700236 && u.has("atk_up") == nil {
					t.Fatal("lethal-hit survival")
				}
			case 70031:
				v.def = 600
				f.castSkill(u, 150001, 1)
				want := int64(100) * 1200 / (600 + 600*(1000-w.Rates[0])/1000)
				if got := 8000 - v.hp; got != want {
					t.Fatalf("penetration damage %d, want %d", got, want)
				}
			case 70100:
				f.addBuff(v, v, supportStatus(12501, "shield", 0, 1))
				f.castSkill(u, 150001, 1)
				want := (100 * (1000 + w.Rates[0]) / 1000) * w.Rates[1] / 1000
				if got := 8000 - v.hp; got != want || v.has("shield") != nil {
					t.Fatalf("piercing a one-hit shield: damage %d want %d", got, want)
				}
			case 70101:
				f.addBuff(v, u, supportStatus(33002, "stun", 0, 2))
				f.act(u, 1)
				f.act(u, 2)
				f.purge(u, 99)
				f.act(u, 3)
				if got := 8000 - v.hp; got != 100*(1000+w.Rates[0])/1000 || u.chargeBonus != 0 {
					t.Fatalf("charged damage %d", got)
				}
			case 70102:
				u.camp, f.units[1].camp, f.units[2].camp = 1, 1, 1
				f.startTrainingRound(nil)
				f.addBuff(v, u, supportStatus(23001, "speed_down", 10, 2))
				if u.has("speed_down") != nil || speedOf(u) != 1000+w.Rates[1] {
					t.Fatalf("agility speed %d", speedOf(u))
				}
			case 70106:
				f.castSkill(u, 246301, 1)
				if b := u.has("control_resist"); b == nil || b.remain != 3 {
					t.Fatalf("extended buff %+v", b)
				}
				f.round = 2
				f.castSkill(u, 246301, 1)
				if b := u.has("control_resist"); b.remain != 2 {
					t.Fatalf("extension cooldown %+v", b)
				}
			case 75000, 75020:
				sid := int64(150001)
				if w.Group == 75020 {
					for _, slot := range GameSkillSlots() {
						r := skillTable[slot.BID]
						if slot.Kind == "normal" && physicalSkill(r) && r.Dmg == 100 {
							sid = slot.BID
							break
						}
					}
				}
				u.skills = []int64{sid}
				p := f.act(u, 1)
				initial := 8000 - v.hp
				before := v.hp
				extra := f.nextPursuit(u, p, 2)
				if extra == nil || before-v.hp != initial*w.Rates[1]/1000 || f.nextPursuit(u, extra, 3) != nil {
					t.Fatalf("secondary cast %v / first damage %d / second %d", extra, initial, before-v.hp)
				}
			}
		})
	}
	if count != 32 {
		t.Fatalf("tested %d grades, expected 32", count)
	}
}

func TestSuperTalentAdditionalEffects(t *testing.T) {
	f := supportFixture()
	f.rng = rand.New(alwaysProc{})
	u, v := &f.units[0], &f.units[3]
	u.worn.groups = map[int64]int64{70021: 700216, 70045: 700456}
	for range 2 {
		f.addBuff(v, u, supportStatus(33002, "stun", 0, 2))
	}
	if u.hp != 550 {
		t.Fatalf("control recovery %d", u.hp)
	}
	u.hp = u.maxHP - 10
	if n := f.lifeSteal(u, u.nativeSkill(150001), 2000); n != 10 {
		t.Fatalf("life steal %d", n)
	}
	if b := u.has("hp_shield"); b == nil || b.pct != atkOf(u)*2 || b.remain != 2 {
		t.Fatalf("capped shield %+v", b)
	}
}
