package game

import (
	"math/rand"
	"strings"
	"testing"

	"2droundserver/internal/skillbook"
)

func TestSplitRuleSlotDraftAndFight(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ id, damage, cap int64 }{
		{519301, 521, 4}, {519302, 626, 4}, {519303, 751, 4}, {519304, 751, 4},
		{555301, 600, 3}, {555302, 800, 3}, {555303, 1000, 4}, {555304, 1350, 4},
	} {
		s, err := FindGameSkill(row.id)
		if err != nil || s.Native == nil || s.Side != 1 || !s.SplitDamage || s.Native.Mode != "all" || s.Native.Damage != row.damage || s.Native.Cap != row.cap {
			t.Fatalf("split grade %d: %+v", row.id, s.Native)
		}
		replay, err := PreviewGameSkill(lib, row.id, true, 6, 17, PreviewTraining{})
		if err != nil || replay.Statistics.TotalDamage != 6*(1000*row.damage/100/6) || len(replay.Statistics.HitPositions) != 6 {
			t.Fatalf("grade %d: %+v, %v", row.id, replay.Statistics, err)
		}
		draft := *s.Native
		draft.Damage, draft.Cap = 1200, 2
		draft.Mode, draft.Count = "count", 3
		next, err := TuneNativeSkill(lib, row.id, &draft)
		if err != nil {
			t.Fatal(err)
		}
		replay, err = PreviewGameSkill(next, row.id, false, 6, 17, PreviewTraining{})
		if err != nil || replay.Statistics.TotalDamage != 6000 || len(replay.Statistics.HitPositions) != 3 {
			t.Fatalf("draft %d: %+v, %v", row.id, replay.Statistics, err)
		}
		f := supportFixture()
		u := &f.units[0]
		u.publication = next
		u.atk = 1000
		u.skills = []int64{row.id}
		f.round = 2
		for _, v := range f.alive(false) {
			v.hp, v.maxHP = 5000, 5000
		}
		p := f.act(u, 1)
		if p.Int("skill_bid") != row.id || f.units[3].hp != 3000 || f.units[4].hp != 3000 {
			t.Fatalf("published grade %d lost split or cap: %v", row.id, p)
		}
	}
}

func TestTransplantTuningStillGrantsOverflowShield(t *testing.T) {
	lib, err := skillbook.Default()
	if err != nil {
		t.Fatal(err)
	}
	for i, expected := range []int64{90, 108, 130} {
		id := 518301 + int64(i)
		s, _ := FindGameSkill(id)
		if !s.OverflowShield || s.Side != 2 || s.Native.Mode != "all" || s.Native.Heal != expected {
			t.Fatalf("grade %d: %+v", id, s)
		}
		n := *s.Native
		n.Heal = 150
		n.Mode = "count"
		n.Count = 2
		n.Order = "min_hp"
		next, err := TuneNativeSkill(lib, id, &n)
		if err != nil {
			t.Fatal(err)
		}
		f := supportFixture()
		u := &f.units[0]
		u.atk = 1000
		u.publication = next
		f.rng = rand.New(rand.NewSource(4))
		f.units[0].hp, f.units[1].hp, f.units[2].hp = 100, 500, 950
		f.castSkill(u, id, 1)
		if f.units[2].hp != 950 {
			t.Fatalf("grade %d targeted a third ally", id)
		}
		for i, want := range []int64{600, 1000} {
			b := f.units[i].has("hp_shield")
			if b == nil || b.pct != want || f.units[i].hp != 1000 {
				t.Fatalf("grade %d missing overflow %d: %+v", id, want, b)
			}
		}
	}
}

func TestLegacyNativePublicationRebasesUneditedFields(t *testing.T) {
	const id int64 = 519302
	lib, _ := skillbook.Default()
	old := *nativeDefaults(id, skillTable[id])
	old.RuleVersion = 0
	old.Mode = "count"
	old.Count = 2
	legacy := lib.WithNative(id, &old)
	view := PublishedNative(legacy)[id]
	if view.Count != 2 || view.Damage != 626 || view.Cap != 4 || view.StatusChance[25001] != 20 || legacy.Native[id].Damage != 0 {
		t.Fatalf("legacy fields %+v", view)
	}
	r := nativeSkill(legacy, id)
	if r.Side != 1 || !r.attack.split || r.N != 2 || r.Dmg != 626 {
		t.Fatalf("legacy resolution %+v", r)
	}
	s, _ := FindGameSkill(id)
	n := *s.Native
	n.Damage = 0
	n.Cap = 0
	next, err := TuneNativeSkill(lib, id, &n)
	if err != nil {
		t.Fatal(err)
	}
	r = nativeSkill(next, id)
	if r.Dmg != 0 || r.AttackCap != 0 || r.Side != 1 || !r.attack.split {
		t.Fatalf("explicit zeros overridden: %+v", r)
	}
}

func TestLegacyNativeDraftPublishAndRestore(t *testing.T) {
	const id int64 = 519301
	base, _ := skillbook.Default()
	old := *nativeDefaults(id, skillTable[id])
	old.RuleVersion = 0
	old.Mode, old.Count = "count", 2
	next, err := TuneNativeSkill(base, id, &old)
	if err != nil {
		t.Fatal(err)
	}
	if got := next.Native[id]; got.Damage != 521 || got.Cap != 4 || got.Count != 2 {
		t.Fatalf("legacy draft lost base: %+v", got)
	}
	replay, err := PreviewGameSkill(next, id, true, 6, 17, PreviewTraining{})
	if err != nil || len(replay.Statistics.HitPositions) != 2 || replay.Statistics.TotalDamage != 5210 {
		t.Fatalf("legacy publication %+v %v", replay.Statistics, err)
	}
	slot, _ := FindGameSkill(id)
	for _, reset := range []*skillbook.NativeTuning{nil, slot.Native} {
		restored, err := TuneNativeSkill(next, id, reset)
		if err != nil || len(restored.Native) != 0 || next.Native[id].Count != 2 {
			t.Fatalf("reset: %+v, %v", restored.Native, err)
		}
		replay, err := PreviewGameSkill(restored, id, true, 6, 17, PreviewTraining{})
		if err != nil || replay.Statistics.TotalDamage != 5208 || len(replay.Statistics.HitPositions) != 6 {
			t.Fatalf("reset preview: %+v %v", replay.Statistics, err)
		}
	}
	rear, _ := FindGameSkill(516301)
	if rear.Native.Order != "rear" || !strings.Contains(nativeDescription(516301, *rear.Native), "后排优先") {
		t.Fatal("native rear-first target order missing")
	}
}
