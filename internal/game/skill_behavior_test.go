package game

import (
	"math/rand"
	"slices"
	"testing"

	"2droundserver/internal/proto"
)

func skillBattle(seed int64, units ...fightUnit) *fightSim {
	for i := range units {
		units[i].lastCast = map[int64]int{}
	}
	return &fightSim{round: 1, realDamage: true, rng: rand.New(rand.NewSource(seed)), units: units}
}

func effectTargets(play proto.Message) []int64 {
	var targets []int64
	for _, e := range play.Arr("effect_play") {
		targets = append(targets, e.Int("target"))
	}
	return targets
}

// Check the skill, actor, recipient and status of each secondary effect on the wire.
func grantedBids(effects []proto.Message, sid, actor, target int64) []int64 {
	var bids []int64
	for _, e := range effects {
		if e.Int("skill_bid_of_effect") == sid && e.Int("actor") == actor && e.Int("target") == target {
			for _, b := range e.Arr("buff_list") {
				if b.Int("action_type") == 1 && b.Int("target") == target {
					bids = append(bids, b.Int("buff_bid"))
				}
			}
		}
	}
	return bids
}

func TestSkillGuildTenacity(t *testing.T) {
	for _, tc := range []struct{ tenacity, crit, delta int64 }{{1000, 0, -100}, {0, 1, -200}} {
		f := skillBattle(21, wireFighter(1, 80, 151001), wireFighter(11, 40))
		u, target := &f.units[0], &f.units[1]
		u.atk, u.crit, u.critRatio = 100, 1000, 2000
		target.guild.tenacity = tc.tenacity
		e := f.act(u, 2).Arr("effect_play")[0]
		oracle := rand.New(rand.NewSource(21))
		if tc.crit == 1 {
			oracle.Int63n(1000)
		}
		if e.Int("is_crit") != tc.crit || e.Int("hp_changed") != tc.delta || f.rng.Int63() != oracle.Int63() {
			t.Fatalf("tenacity %d: crit %d, HP delta %d", tc.tenacity, e.Int("is_crit"), e.Int("hp_changed"))
		}
	}
}

func TestSkillMaxAttackRecipients(t *testing.T) {
	f := skillBattle(7, wireFighter(1, 20, 216301), wireFighter(2, 20), wireFighter(3, 20), wireFighter(4, 20), wireFighter(11, 50))
	f.units[0].atk, f.units[1].atk, f.units[2].atk, f.units[3].atk = 20, 120, 100, 200
	f.units[2].buffs = []*activeBuff{{kind: "atk_up", pct: 150, remain: 2}}
	p := f.act(&f.units[0], 2)
	if got := effectTargets(p); !slices.Equal(got, []int64{3, 4}) || !f.units[2].hasBid(10200) || !f.units[3].hasBid(10200) {
		t.Fatalf("attack order should be 250 then 200: %v", got)
	}
}

func TestSkillFrontMiddleRecipients(t *testing.T) {
	f := skillBattle(7, wireFighter(1, 20, 253101))
	for pos := int64(11); pos <= 19; pos++ {
		f.units = append(f.units, wireFighter(pos, 50))
	}
	p := f.act(&f.units[0], 2)
	if got := effectTargets(p); !slices.Equal(got, []int64{11, 12, 13, 14, 15, 16}) {
		t.Fatalf("front and middle ranks: %v", got)
	}
}

func TestSkillAfterActionHaste(t *testing.T) {
	const sid = 990891
	withSkill(t, sid, skillRule{Type: "active_skill", Side: 2, How: "all", Buffs: []buffRule{speedRule(66021)}})
	f := skillBattle(7, wireFighter(1, 20, sid), wireFighter(2, 20, 527201), wireFighter(11, 50, 527201))
	p := f.act(&f.units[0], 2)
	if got := grantedBids(p.Arr("effect_play"), 527201, 2, 2); !slices.Equal(got, []int64{16101}) || f.units[1].stackCount(16101) != 1 || f.units[2].hasBid(16101) {
		t.Fatalf("ally haste reaction: %v", got)
	}
}

func TestSkillGoldenLionKill55410(t *testing.T) {
	for _, killed := range []bool{false, true} {
		f := skillBattle(7, wireFighter(1, 20, 554101), wireFighter(11, 50))
		if killed {
			f.units[1].hp = 1
		}
		p := f.act(&f.units[0], 2)
		es := p.Arr("effect_play")
		var want []int64
		if killed {
			want = []int64{60001}
		}
		if (es[0].Int("is_dead") != 0) != killed || !slices.Equal(grantedBids(es, 554101, 1, 1), want) || f.units[0].hasBid(60001) != killed {
			t.Fatalf("kill %v: self grants %v", killed, grantedBids(es, 554101, 1, 1))
		}
	}
}

func TestSkillYamato54020(t *testing.T) {
	// Grade one succeeds below 50. Include the last success and the first miss.
	for _, tc := range []struct {
		seed    int64
		roll    int
		trigger bool
	}{{201, 49, true}, {35, 50, false}} {
		f := skillBattle(tc.seed, wireFighter(1, 20, 151001, 540201), wireFighter(11, 50))
		f.units[0].crit = 0
		es := f.act(&f.units[0], 2).Arr("effect_play")
		oracle := rand.New(rand.NewSource(tc.seed))
		if first := oracle.Intn(100); first != tc.roll {
			t.Fatalf("seed %d rolls %d", tc.seed, first)
		}
		var want []int64
		if tc.trigger {
			want = []int64{54061}
			oracle.Int63n(100)
		}
		if !slices.Equal(grantedBids(es, 540201, 1, 1), want) || f.units[0].hasBid(54061) != tc.trigger || f.rng.Int63() != oracle.Int63() {
			t.Fatalf("Yamato roll %d, self grants %v", tc.roll, grantedBids(es, 540201, 1, 1))
		}
	}
}

func TestSkillHina77440(t *testing.T) {
	for _, tc := range []struct{ seed, cage int64 }{{5, 77511}, {2, 77521}, {1, 77531}} {
		f := skillBattle(tc.seed, wireFighter(1, 100, 774401), wireFighter(11, 90), wireFighter(12, 100), wireFighter(13, 110), wireFighter(14, 120))
		plays := f.roundSpeedPassives(nil)
		var es []proto.Message
		for _, p := range plays {
			es = append(es, p.Arr("effect_play")...)
		}
		// The third cage itself adds ten speed before the enemy comparison.
		targets := []int64{1, 11}
		if tc.cage == 77531 {
			targets = append(targets, 12)
		}
		if !slices.Equal(effectTargets(proto.Message{"effect_play": es}), targets) || !slices.Equal(grantedBids(es, 774401, 1, 1), []int64{tc.cage}) || !slices.Equal(grantedBids(es, 774401, 1, 11), []int64{77541}) ||
			!f.units[0].hasBid(tc.cage) || !f.units[1].hasBid(77541) || f.units[2].hasBid(77541) != (tc.cage == 77531) || f.units[3].hasBid(77541) || f.units[4].hasBid(77541) {
			t.Fatalf("Hina cage %d, effect targets or statuses differ: %v", tc.cage, es)
		}
	}
}

func TestSkillCat55840(t *testing.T) {
	f := skillBattle(3, wireFighter(1, 100, 151001), wireFighter(11, 50, 558401))
	u, cat := &f.units[0], &f.units[1]
	u.atk, u.crit, cat.hp, cat.maxHP = 1, 0, 12, 100
	for _, tc := range []struct {
		hp           int64
		awake, grant bool
	}{{11, false, false}, {10, true, true}, {9, true, false}} {
		p := f.act(u, 2)
		var want []int64
		if tc.grant {
			want = []int64{63031, 63040}
		}
		if got := grantedBids(p.Arr("effect_play"), 558401, 11, 11); !slices.Equal(got, want) || cat.hp != tc.hp || cat.awakened != tc.awake || cat.hasBid(63040) != tc.awake {
			t.Fatalf("Cat at %d HP, awakened %v, grants %v", cat.hp, cat.awakened, got)
		}
	}
}
