package game

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"math/rand"
	"os"
	"strings"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/skill"
	"2droundserver/internal/store"
)

func wireFighter(pos, speed int64, skills ...int64) fightUnit {
	return fightUnit{pos: pos, ours: pos <= 9, speed: speed, hp: 100000, maxHP: 100000,
		atk: 211, crit: 350, critRatio: 1750, skills: skills}
}

// encodeBattleFrame uses the server-to-client schema and normal frame header.
// Keeping the two hashes per round localizes a regression to a specific message.
func encodeBattleFrame(t testing.TB, schema *proto.Schema, cmd uint16, msg proto.Message) []byte {
	t.Helper()
	payload, err := proto.Encode(proto.DefaultOptions(), schema.Recv[cmd], msg)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := (proto.Frame{Command: cmd, Payload: payload}).Encode()
	if err != nil {
		t.Fatal(err)
	}
	return frame
}

func wireArenaSide(ours bool, bids ...int64) []fightUnit {
	heroes := map[int64]store.Partner{}
	var slots []store.FormationSlot
	for i, bid := range bids {
		id := int64(i + 1)
		heroes[id] = store.Partner{PartnerID: id, BID: bid, Star: 5, Lev: 100, BreakLev: 5}
		slots = append(slots, store.FormationSlot{Pos: id, PartnerID: id})
	}
	units, _ := sideUnits(1, "local", slots, 1, heroes, ours)
	return units
}

// Recorded on 23a9f08 before extracting damage or adding dispatch. Only after an
// intentional wire change, inspect the affected rounds, run the command below,
// and record the reason and affected skills with the golden diff:
// SKILL_GOLDEN_REASON='...' go test ./internal/game -run '^TestSkillWireGolden$' -count=1
func TestSkillWireGolden(t *testing.T) {
	schema, err := proto.LoadSchema()
	if err != nil {
		t.Fatal(err)
	}
	unit := wireFighter
	king := unit(1, 120, 770001, 770301, 770401)
	king.openingMitigation = 750102
	support := unit(2, 180, 228001, 228101)
	support.hp /= 2
	cleanser := unit(3, 175, 216001, 216301)
	cleanser.buffs = []*activeBuff{{id: 80, bid: 21502, kind: "dot", negative: true, remain: 3, casterAtk: 100, pct: 10}}
	gunner := unit(1, 150, 205001, 205101)
	gunner.guild.damage = 100
	tank := unit(11, 100, 151001, 151101, 509401)
	tank.guild = guildCombatBonus{tenacity: 40, resistPhysical: 90, resistMagic: 70}

	cases := []struct {
		name         string
		seed, combat int64
		real         bool
		team, foes   []fightUnit
	}{
		{"campaign-floor", 17, combatDrama, false, []fightUnit{unit(9, 100, 150001, 150101)}, []fightUnit{unit(18, 99, 151001)}},
		{"arena", 59, combatArena, false, wireArenaSide(true, 30506, 70501), wireArenaSide(false, 70501, 30506)},
		{"damage-support", 103, combatPrimus, true, []fightUnit{gunner, support, cleanser, unit(4, 170, 517001, 517301), unit(5, 155, 245001, 245301)},
			[]fightUnit{tank, unit(12, 140, 230001, 230301), unit(13, 121, 151001, 151101), unit(14, 109, 205001, 205101), unit(15, 75, 515001)}},
		{"initiative-king-niji", 91, combatPrimus, true, []fightUnit{king, unit(2, 20, 515001, 515101), unit(3, 170, 151001, 151101, 763401), unit(4, 125, 541001, 541101, 527201)},
			[]fightUnit{unit(11, 75, 778001, 778301, 778401), unit(12, 15, 556001, 556101), unit(13, 300, 151001, 151101, 517401)}},
	}
	sources := map[int64]bool{}
	observed := map[string]bool{}
	var results bytes.Buffer
	for _, tc := range cases {
		if len(tc.foes) == 0 || len(tc.team) == 0 {
			t.Fatal(tc.name, "empty lineup")
		}
		rng := rand.New(rand.NewSource(tc.seed))
		var rounds []fightRound
		switch tc.combat {
		case combatDrama:
			rounds, _ = buildFight(tc.team, tc.foes, rng)
		case combatArena:
			rounds, _, _ = playFight(tc.team, tc.foes, rng, maxFightRounds)
		default:
			rounds, _, _ = playFightOpts(tc.team, tc.foes, rng, maxFightRounds, tc.real)
		}
		for i, r := range rounds {
			for _, plays := range [][]proto.Message{r.start, r.plays} {
				for _, play := range plays {
					for _, effect := range play.Arr("effect_play") {
						sid := effect.Int("skill_bid_of_effect")
						sources[sid] = true
						if sid == 0 && effect.Int("hp_changed") < 0 {
							observed["DOT tick"] = true
						}
						if sid == 778301 && play.Int("skill_bid") != sid {
							observed["Niji counter"] = true
						}
						if sid == 228101 && effect.Int("hp_changed") > 0 {
							observed["heal"] = true
						}
						for _, b := range effect.Arr("buff_list") {
							switch {
							case b.Int("action_type") == 2 && b.Int("buff_bid") == 12501 && effect.Int("hp_changed") == 0:
								observed["absorbed hit"] = true
							case b.Int("action_type") == 2 && (sid == 216301 || sid == 245301):
								observed["purge"] = true
							case b.Int("action_type") == 1 && b.Int("buff_bid") == 28001:
								observed["stun"] = true
							case b.Int("action_type") == 2 && sid == 770301:
								observed["King stack removal"] = true
							}
						}
					}
				}
			}
			start := encodeBattleFrame(t, schema, 20002, roundStart(r, i, tc.combat))
			play := encodeBattleFrame(t, schema, 20004, roundPlays(r, i, tc.combat))
			fmt.Fprintf(&results, "%s %02d %x %x\n", tc.name, i+1, sha256.Sum256(start), sha256.Sum256(play))
		}
	}
	for _, id := range []int64{150101, 517301, 151101, 228101, 216301, 205101, 230301, 515101, 556101, 763401, 770301, 770401, 778301, 778401} {
		if !sources[id] {
			t.Errorf("golden battles did not exercise skill %d", id)
		}
	}
	for _, event := range []string{"DOT tick", "heal", "absorbed hit", "purge", "stun", "Niji counter", "King stack removal"} {
		if !observed[event] {
			t.Errorf("golden battles did not exercise %s", event)
		}
	}
	const path = "testdata/skill_wire.golden"
	if reason := strings.TrimSpace(os.Getenv("SKILL_GOLDEN_REASON")); reason != "" && !t.Failed() {
		t.Log("updating skill wire golden:", reason)
		if err := os.WriteFile(path, results.Bytes(), 0644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, results.Bytes()) {
		t.Fatalf("encoded 20002/20004 changed; got:\n%s", &results)
	}
}

func BenchmarkSkillWire(b *testing.B) { benchmarkSkillWire(b, false) }

func BenchmarkConfiguredSkillWire(b *testing.B) { benchmarkSkillWire(b, true) }

func benchmarkSkillWire(b *testing.B, configured bool) {
	schema, err := proto.LoadSchema()
	if err != nil {
		b.Fatal(err)
	}
	const id = 990901
	install := func(b *testing.B, count int) skill.Snapshot {
		b.Helper()
		if configured {
			return injectedSkills(b, fmt.Sprintf(`{"skillBid":%d,"kind":"normal","verified":true,"targets":[{"id":"hit","side":"enemy","order":"random","take":%d}],
			  "effects":[{"verified":true,"school":"none","kind":"damage","group":"hit","atkPct":100,"effectBid":%d}]}`, id, count, skillEffect(id)))
		}
		if _, exists := skillTable[id]; exists {
			b.Fatal("benchmark ID is in use")
		}
		skillTable[id] = skillRule{Normal: 1, Type: "active_skill", Side: 1, How: "random", N: count, Dmg: 100}
		b.Cleanup(func() { delete(skillTable, id) })
		return embeddedSkills
	}
	for _, count := range []int{1, 5} {
		b.Run(fmt.Sprintf("Cast%d", count), func(b *testing.B) {
			u := wireFighter(1, 100, id)
			u.defs = install(b, count)
			u.lastCast = map[int64]int{}
			sim := fightSim{units: []fightUnit{u}, round: 1, realDamage: true, rng: rand.New(rand.NewSource(17))}
			for pos := int64(11); pos <= 16; pos++ {
				sim.units = append(sim.units, wireFighter(pos, 80, 151001))
			}
			b.ReportAllocs()
			for b.Loop() {
				for i := 1; i < len(sim.units); i++ {
					sim.units[i].hp = sim.units[i].maxHP
				}
				play := sim.castSkill(&sim.units[0], id, 2)
				msg := roundPlays(fightRound{plays: []proto.Message{play}}, 0, combatPrimus)
				encodeBattleFrame(b, schema, 20004, msg)
			}
		})
	}
	b.Run("6v6x15", func(b *testing.B) {
		defs := install(b, 1)
		var team, foes []fightUnit
		for p := int64(1); p <= 6; p++ {
			team = append(team, wireFighter(p, 100+p, id))
			foes = append(foes, wireFighter(p+10, 100-p, id))
		}
		b.ReportAllocs()
		for b.Loop() {
			rounds, _, _ := playFightWithSkills(team, foes, rand.New(rand.NewSource(17)), 15, true, defs)
			if len(rounds) != 15 {
				b.Fatalf("only %d rounds", len(rounds))
			}
			for i, r := range rounds {
				if len(r.plays) != 12 {
					b.Fatalf("round %d has %d actions", i+1, len(r.plays))
				}
				encodeBattleFrame(b, schema, 20002, roundStart(r, i, combatPrimus))
				encodeBattleFrame(b, schema, 20004, roundPlays(r, i, combatPrimus))
			}
		}
	})
}
