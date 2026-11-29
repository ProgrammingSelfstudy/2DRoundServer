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
				replay, err := PreviewSkill(lib, sk, 151101, available, 12345)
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
