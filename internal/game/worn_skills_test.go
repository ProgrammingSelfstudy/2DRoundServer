package game

import (
	"math/rand"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// A reproducible successful roll also tests triggered skills that have a small activation chance.
type alwaysProc struct{}

func (alwaysProc) Seed(int64)   {}
func (alwaysProc) Int63() int64 { return 17179870000 }

func TestWornSkillsUseBestSavedGrade(t *testing.T) {
	p := store.Partner{PartnerID: 1, BID: starterH5, Lev: 10, Star: 5}
	before := partnerMessage(p)
	p.Talents = []store.Talent{{SkillID: 700001}, {SkillID: 700206}}
	p.Artifacts = []store.ArtPiece{{Skills: []int64{700003, 700051}, Pending: []int64{700006, 700056}}}
	after := partnerMessage(p)
	want := wornRules[700003].Attrs["atk"]
	if after.Int("atk")-before.Int("atk") != want || after.Int("crit_rate")-before.Int("crit_rate") != 50 {
		t.Fatalf("saved attributes before %v after %v", before, after)
	}
	team, _ := sideUnits(1, "local", []store.FormationSlot{{Pos: 1, PartnerID: 1}}, 1, map[int64]store.Partner{1: p}, true)
	hero := &team[0]
	if hero.worn.groups[70020] != 700206 || hero.worn.groups[70000] != 700003 || hero.worn.attrs["dam_s"] != wornRules[700003].Attrs["dam_s"] {
		t.Fatalf("equipped groups %+v", hero.worn)
	}
	sim := &fightSim{round: 1, rng: rand.New(alwaysProc{})}
	spell := skillRule{Description: "魔法伤害"}
	if got := sim.trainingDamage(hero, &fightUnit{}, spell, 1000, false); got != 1000+hero.worn.attrs["dam_s"] {
		t.Fatalf("spell damage %d", got)
	}
	if got := sim.trainingDamage(hero, &fightUnit{}, skillRule{Description: "物理伤害"}, 1000, false); got != 1000 {
		t.Fatalf("physical damage %d", got)
	}
}

func TestGuildDuelAllAttributeLevels(t *testing.T) {
	for _, career := range gskillCareers {
		for _, id := range gskillAttrIDs(career) {
			for lev := 0; lev <= 40; lev++ {
				u := fightUnit{hp: 1000, maxHP: 1000, atk: 1000, career: int64(career), openingObject: proto.Message{"hp": 1000, "hp_max": 1000}, duelTraining: guildDuelTraining{pending: store.GuildDuelLevel{Attrs: map[int]int{id: lev}}}}
				_, _, ordinary := playFightOpts([]fightUnit{u}, nil, rand.New(alwaysProc{}), 0, true)
				_, _, duel := playDuel([]fightUnit{u}, nil, rand.New(alwaysProc{}), 0)
				got := func(h fightUnit) int64 {
					switch id {
					case 10001, 20001:
						return h.duelTraining.damageTo(4)
					case 10002, 20002:
						return h.duelTraining.damageTo(5)
					case 30001, 40001:
						return h.duelTraining.resistFrom(3)
					case 30002, 40002:
						return h.duelTraining.resistFrom(2)
					case 10003, 20003:
						return h.atk - 1000
					case 10004:
						return h.critRatio
					case 20004:
						return h.crit
					case 30003, 40003:
						return h.maxHP - 1000
					case 30004:
						return h.guild.tenacity
					case 40004:
						return h.duelTraining.heal
					}
					return -1
				}
				want := int64(lev * 5)
				if id == 20004 || id == 30004 {
					want = int64(lev * 3)
				}
				if base, actual := got(ordinary.units[0]), got(duel.units[0]); base != 0 || actual != want {
					t.Fatalf("career %d attribute %d level %d got PvE %d PvP %d want %d", career, id, lev, base, actual, want)
				}
				if u.openingObject.Int("hp_max") != duel.units[0].maxHP || u.openingObject.Int("hp") != duel.units[0].hp {
					t.Fatalf("opening HP disagrees for %d at %d", id, lev)
				}
			}
		}
	}
}

func TestGuildDuelAllSkillGrades(t *testing.T) {
	for _, row := range gskillCfg.PvpSkills {
		if row.Lev == 0 {
			continue
		}
		sim := &fightSim{round: 1, rng: rand.New(alwaysProc{}), units: []fightUnit{
			{pos: 1, hp: 1000, maxHP: 1000, atk: 1000, ours: true, career: int64(row.Career), duelTraining: guildDuelTraining{pending: store.GuildDuelLevel{Skill: row.Lev}}},
			{pos: 2, hp: 100, maxHP: 1000, atk: 2000, ours: true},
			{pos: 11, hp: 1000, maxHP: 1000, atk: 100},
		}}
		u, ally, target := &sim.units[0], &sim.units[1], &sim.units[2]
		u.enableGuildDuel()
		r := wornRules[row.SkillID]
		switch r.Group {
		case 10011:
			if damage := sim.guildCriticalDamage(u, 1000); damage != r.Rates[1] || sim.guildCriticalDamage(u, 1000) != 1000 {
				t.Fatalf("proc/cooldown %d damage %d", row.SkillID, damage)
			}
		case 10012:
			if sim.guildHit(u, target) == nil {
				t.Fatalf("missing backlash %d", row.SkillID)
			}
			sim.guildAfterCast(target, skillRule{Side: 1, Dmg: 100}, nil)
			if target.hp != 1000-r.Rates[1] {
				t.Fatalf("backlash %d HP %d", row.SkillID, target.hp)
			}
		case 10013, 10014:
			e := sim.guildAfterCast(u, skillRule{}, nil)
			if len(e) != 1 || e[0].Int("target") != ally.pos || len(sim.guildAfterCast(u, skillRule{}, nil)) != 0 {
				t.Fatalf("support target/cooldown %d, %+v", row.SkillID, e)
			}
			if r.Group == 10013 {
				b := ally.has("hp_shield")
				if b == nil || b.pct != r.Rates[2] || !b.keep {
					t.Fatalf("shield %d %+v", row.SkillID, b)
				}
			}
			if r.Group == 10014 && dealtPct(ally) != 100+r.Rates[0]/10 {
				t.Fatalf("damage buff %d", row.SkillID)
			}
		default:
			t.Fatalf("unhandled guild skill %d", row.SkillID)
		}
	}
}
