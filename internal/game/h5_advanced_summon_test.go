package game

import (
	"slices"
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func TestH5AdvancedHeroOdds(t *testing.T) {
	counts := map[int64]int{}
	for i := 0; i < 2520; i++ {
		bid, next := h5Advanced.pick(11, (float64(i)+0.5)/2520)
		counts[bid]++
		hero := partnerTable[bid]
		if hero.InitStar != 5 || hero.Camp == 7 || (next == 0) != slices.Contains(h5Advanced.rareHeroes, bid) {
			t.Fatalf("invalid ordinary draw %d, next misses %d", bid, next)
		}
	}
	if len(counts) != 65 || len(h5Advanced.rareHeroes) != 18 || h5Advanced.Pity != 30 {
		t.Fatalf("pool size %d, rare %d, guarantee %d", len(counts), len(h5Advanced.rareHeroes), h5Advanced.Pity)
	}
	tierCounts := map[int]int{}
	for _, weight := range counts {
		tierCounts[weight]++
	}
	if tierCounts[63] != 26 || tierCounts[36] != 21 || tierCounts[7] != 18 {
		t.Fatalf("individual weights: %v", tierCounts)
	}
	for i, want := range h5Advanced.rareHeroes {
		bid, next := h5Advanced.pick(29, (float64(i)+0.5)/18)
		if bid != want || next != 0 {
			t.Fatalf("guarantee %d: got %d, next %d", i, bid, next)
		}
	}
}

func TestH5AdvancedGuaranteeAcrossPaymentsAndLogin(t *testing.T) {
	original := summonRand
	summonRand = func() float64 { return 0 }
	// The gateway cleanup must finish before restoring the shared random source.
	t.Cleanup(func() { summonRand = original })
	e := newDungeonEnv(t)
	c, role := enterDungeonRole(e, store.PlatformH5, "h5pool", "甲")
	state := func(want int64) {
		t.Helper()
		c.send(23200, proto.Message{})
		if n := c.recv(23200).Int("must_five_num"); n != want {
			t.Fatalf("remaining %d, want %d", n, want)
		}
	}
	draw := func(times, kind, want int64) []proto.Message {
		t.Helper()
		c.send(23201, proto.Message{"group_id": 300, "recruit_type": kind, "times": times})
		r := c.recv(23201)
		bids := r.Arr("partner_bids")
		if r.Int("must_five_num") != want || int64(len(bids)) != times ||
			len(r.Arr("partner_chips")) != 0 || int64(len(r.Arr("rewards"))) != times {
			t.Fatalf("draw size %d, expected remaining %d: %v", times, want, r)
		}
		for _, bid := range bids {
			if bid.Int("init_star") != 5 {
				t.Fatalf("expected a five-star hero: %v", bid)
			}
		}
		if push := c.recv(11001); int64(len(push.Arr("partners"))) != times {
			t.Fatalf("expected %d heroes in the roster push: %v", times, push)
		}
		c.recv(10302)
		c.recv(10500)
		if kind == summonFree {
			if free := c.recv(23202); free.Int("free_times") != 0 {
				t.Fatalf("free summon was not consumed: %v", free)
			}
		}
		return bids
	}
	state(30)
	draw(1, summonFree, 29)
	summonRefusal(c, proto.Message{"group_id": 300, "recruit_type": summonItem, "times": 10}, 12745)
	state(29)
	if err := e.st.Exchange(role.RID, nil, nil, map[int64]int64{3: 220}, nil); err != nil {
		t.Fatal(err)
	}
	draw(1, summonExchange, 28)
	if assets, err := e.st.RoleAssets(role.RID); err != nil || assets[3] != 0 || assets[22] != 5000 || assets[23] != 40 {
		t.Fatalf("summon charge and currency bonus: %v (%v)", assets, err)
	}
	e.give(c, role, map[int64]int64{summonTable[300].ItemOnce[0][0]: 35})
	draw(10, summonItem, 18)
	draw(10, summonItem, 8)
	for n := int64(7); n >= 3; n-- {
		draw(1, summonItem, n)
	}
	c.c.Close()
	c = loginDungeonRole(e, "h5pool", role)
	state(3)
	for i, b := range draw(10, summonItem, 23) {
		if slices.Contains(h5Advanced.rareHeroes, b.Int("partner_bid")) != (i == 2) {
			t.Fatalf("unexpected rarity at draw %d: %v", 28+i, b)
		}
	}
	state(23)
}
