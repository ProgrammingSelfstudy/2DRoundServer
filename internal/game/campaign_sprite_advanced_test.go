package game

import (
	"fmt"
	"math/rand"
	"testing"
)

func spriteFixture(id int64) (*fightSim, *campaignSprite) {
	f := &fightSim{round: 1, realDamage: true, rng: rand.New(rand.NewSource(17))}
	for i := range 8 {
		ours := i < 4
		pos := int64(1 + i)
		if !ours {
			pos = int64(10 + (i-4)*2)
		}
		f.units = append(f.units, fightUnit{pos: pos, ours: ours, hp: 10000, maxHP: 30000, atk: 200 + int64(i)*10, lastCast: map[int64]int{}})
	}
	sprite := &campaignSprite{actor: fightUnit{ours: true, pos: spiritPos, atk: 100, maxHP: 1000, hp: 1000, speed: 100, skills: []int64{id}}}
	return f, sprite
}

func TestCampaignSpriteAdvancedGrades(t *testing.T) {
	count := 0
	for _, group := range []int64{2201, 2202, 2203, 2204, 2301, 2302, 2303, 2304, 2305, 2306, 2307, 2308, 2309, 2401, 2402, 2403, 2404, 2405, 2406, 2407, 2408, 2409} {
		for grade := int64(1); grade <= 5; grade++ {
			id := group*10 + grade
			t.Run(fmt.Sprint(id), func(t *testing.T) {
				f, s := spriteFixture(id)
				p := s.cast(f, 1)
				if p.Int("actor") != spiritPos || p.Int("skill_bid") != id || s.actor.lastCast[id] != 1 || len(p.Arr("effect_play")) == 0 {
					t.Fatalf("invalid play: %v", p)
				}
				var hits, heals, buffs int
				for _, e := range p.Arr("effect_play") {
					if e.Int("hp_changed") < 0 {
						hits++
					}
					if e.Int("hp_changed") > 0 {
						heals++
					}
					buffs += len(e.Arr("buff_list"))
				}
				switch group {
				case 2202, 2203:
					if hits != 3 {
						t.Fatalf("struck %d targets", hits)
					}
				case 2303, 2403, 2305, 2405, 2309, 2409:
					if hits != 4 {
						t.Fatalf("struck %d targets", hits)
					}
				case 2304, 2404:
					if hits != 5 || p.Arr("effect_play")[0].Int("target") != 16 {
						t.Fatalf("incorrect magic balls: %v", p)
					}
				case 2201:
					if heals != 1 || hits != 1 {
						t.Fatalf("hits %d heals %d", hits, heals)
					}
				case 2204, 2308:
					if heals != 3 {
						t.Fatalf("healed %d", heals)
					}
				case 2302, 2402, 2408:
					if heals != 4 {
						t.Fatalf("healed %d", heals)
					}
				case 2306, 2406, 2307, 2407:
					if buffs < 3 {
						t.Fatalf("applied %d buffs", buffs)
					}
				case 2301, 2401:
					if hits != 1 {
						t.Fatalf("damage was not triggered with fixed seed")
					}
				}
				if q := s.cast(f, 2); q != nil {
					t.Fatal("cooldown allowed a second cast")
				}
			})
			count++
		}
	}
	if count != 110 {
		t.Fatalf("checked %d grades", count)
	}
}

func TestCampaignSpriteFractionalHealingAndEffects(t *testing.T) {
	f, s := spriteFixture(22042)
	p := s.cast(f, 1)
	// Heal 35% of the spirit's 1000 maximum HP, plus 4.5% of each ally's 30000.
	for _, e := range p.Arr("effect_play") {
		if v := e.Int("hp_changed"); v != 0 && v != 1700 {
			t.Fatalf("healing = %d, want 1700", v)
		}
	}
	if got := sumPct(&f.units[0], "tenacity"); got != 7 {
		t.Fatalf("anti-crit = %d", got)
	}
	f, s = spriteFixture(24065)
	s.cast(f, 1)
	caster, foe := &f.units[0], &f.units[4]
	before := foe.hp
	f.round = 2
	f.startOfRound()
	if foe.hp != before {
		t.Fatal("delayed status dealt damage early")
	}
	f.round = 3
	f.startOfRound()
	if foe.hp != before-60 {
		t.Fatalf("delayed damage = %d", before-foe.hp)
	}
	f, s = spriteFixture(24085)
	s.cast(f, 1)
	var warded *fightUnit
	for i := range f.units {
		if f.units[i].has("sprite_control_block") != nil {
			warded = &f.units[i]
			break
		}
	}
	if warded == nil {
		t.Fatal("missing control block")
	}
	stun := supportStatus(28210, "stun", 0, 1)
	f.addBuff(caster, warded, stun)
	f.addBuff(caster, warded, stun)
	if warded.has("stun") != nil || warded.has("sprite_control_block") != nil {
		t.Fatal("ward should absorb exactly two controls")
	}
	f.addBuff(caster, warded, stun)
	if warded.has("stun") == nil {
		t.Fatal("expired ward still blocked control")
	}
}
