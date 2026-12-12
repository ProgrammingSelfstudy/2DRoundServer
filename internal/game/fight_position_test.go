package game

import (
	"slices"
	"testing"

	"2droundserver/internal/store"
)

func positionTestLineup() ([]store.FormationSlot, map[int64]store.Partner) {
	var slots []store.FormationSlot
	heroes := map[int64]store.Partner{}
	for i := int64(1); i <= formMaxPos; i++ {
		slots = append(slots, store.FormationSlot{Pos: i, PartnerID: i})
		heroes[i] = store.Partner{PartnerID: i, BID: starterMale, Lev: 1, Star: 4}
	}
	return slots, heroes
}

func TestFightPositionsAllFormations(t *testing.T) {
	slots, heroes := positionTestLineup()
	covered := map[int64]bool{}
	for form := int64(1); form <= formTypes; form++ {
		occupied := map[int64]bool{31: true, 32: true, 41: true, 42: true}
		for _, group := range []int64{1, 2} {
			units, objects := sideUnits(1, "local", slots, form, heroes, group == 1)
			if len(units) != len(slots) || len(objects) != len(slots) {
				t.Fatalf("form %d group %d: %d units, %d objects", form, group, len(units), len(objects))
			}
			for i, cell := range formCells[form] {
				want := cell
				if group == 2 {
					want += 9 // original 20027 places enemy heroes and monsters on 10–18
				}
				pos := units[i].pos
				if pos != want || objects[i].Int("pos") != want || objects[i].Int("group") != group || occupied[pos] {
					t.Fatalf("form %d group %d slot %d: unit %d, object %d/%d, occupied %t, want %d",
						form, group, i+1, pos, objects[i].Int("group"), objects[i].Int("pos"), occupied[pos], want)
				}
				occupied[pos], covered[pos] = true, true
			}
		}
	}
	columns := [...]int64{2, 2, 2, 1, 1, 1, 0, 0, 0, 3, 3, 3, 4, 4, 4, 5, 5, 5}
	for i, wantColumn := range columns {
		pos := int64(i + 1)
		cell, ours := sideCell(pos)
		if !covered[pos] || battlePosition(cell, ours) != pos || battleColumn(pos) != wantColumn {
			t.Errorf("position %d: covered %t, cell %d, ours %t, column %d (want %d)", pos, covered[pos], cell, ours, battleColumn(pos), wantColumn)
		}
	}
	for _, pos := range []int64{0, 19, 31, 32, 41, 42} {
		if cell, _ := sideCell(pos); cell != 0 || battlePosition(pos, true) != 0 || battlePosition(pos, false) != 0 {
			t.Errorf("non-grid position %d returned cell %d", pos, cell)
		}
	}
}

func TestFightPositionsIgnoreOccupiedSlot(t *testing.T) {
	slots, heroes := positionTestLineup()
	slots[1].Pos = slots[0].Pos
	for _, ours := range []bool{true, false} {
		units, objects := sideUnits(1, "local", slots[:3], 1, heroes, ours)
		if len(units) != 2 || len(objects) != 2 || units[0].pos == units[1].pos ||
			objects[0].Int("object_id") != slots[0].PartnerID || objects[1].Int("object_id") != slots[2].PartnerID {
			t.Fatalf("colliding slots: ours %t, units %v, objects %v", ours, units, objects)
		}
	}
}

func TestPlanesOwnedAndHiredHeroesShareGrid(t *testing.T) {
	e := newDungeonEnv(t)
	_, role := e.enter("grid", "位面")
	if _, err := starterGrant(e.st, role); err != nil {
		t.Fatal(err)
	}
	heroes, err := e.st.PartnersOf(role.RID)
	if err != nil || len(heroes) == 0 {
		t.Fatalf("missing roster: %v", err)
	}
	own := heroes[0]
	roster := []pfHero{{PID: own.PartnerID, BID: own.BID, HP: 85},
		{Flag: 1, PID: pfHireBase, BID: starterH5, Lev: 1, Star: 5, HP: 60}}
	slots := []pfSlot{{Pos: 1, ID: own.PartnerID}, {Pos: 1, ID: pfHireBase, Flag: 1}}
	fight := func() (*planesFightPlan, string, error) {
		return planesFightWithGuards(e.st, fightServiceOf(e.st), role, roster, slots, 1, 100, "守卫", nil, combatPlanes, heroes[:1], false)
	}
	if plan, msg, err := fight(); err != nil || plan != nil || msg != "出战位置重复" {
		t.Fatalf("overlapping heroes: plan %v, message %q, error %v", plan, msg, err)
	}
	slots[1].Pos = 6
	plan, msg, err := fight()
	if err != nil || msg != "" || plan == nil {
		t.Fatalf("distinct cells: %q, %v", msg, err)
	}
	// Own and hired HP comes from the local grid. The copied guard is on the right.
	percent := map[int64]int64{9: 85, 2: 60, 18: 100}
	for _, obj := range plan.intro.Arr("objects") {
		if obj.Int("object_type") == 2 {
			pos := obj.Int("pos")
			if per, ok := percent[pos]; !ok || obj.Int("hp") != obj.Int("hp_max")*per/100 {
				t.Fatalf("wrong hero or health at %d: %v", pos, obj)
			}
			delete(percent, pos)
		}
	}
	if len(percent) != 0 {
		t.Fatalf("missing positions: %v", percent)
	}
}

func TestFightMonsterAndHookFormationCells(t *testing.T) {
	// Sparse group slots in formation 3, followed by a legacy slot-less monster.
	wave := dungeonUnit{Formation: 3, Monsters: []monsterDef{{Slot: 6}, {Slot: 1}, {}}}
	hook := hookWave(wave)
	for i, want := range []struct{ battle, hook int64 }{{18, 9}, {10, 1}, {15, 6}} {
		if pos := wave.posOf(i); pos != want.battle || hook[i].Int("pos") != want.hook {
			t.Fatalf("monster %d: battle %d, hook %d, want %+v", i, pos, hook[i].Int("pos"), want)
		}
	}
}

func TestFightFrontMiddleBothGrids(t *testing.T) {
	for _, first := range []int64{1, 10} {
		var foes []*fightUnit
		for pos := first; pos < first+9; pos++ {
			foes = append(foes, &fightUnit{pos: pos, ours: first == 1})
		}
		f := &fightSim{}
		targets := f.targetsOf(&fightUnit{ours: first != 1}, skillRule{Side: 1, How: "front_middle"}, foes, nil)
		var got []int64
		for _, target := range targets {
			got = append(got, target.pos)
		}
		want := []int64{first, first + 1, first + 2, first + 3, first + 4, first + 5}
		if !slices.Equal(got, want) {
			t.Errorf("front and middle rows: got %v, want %v", got, want)
		}
	}
}

func TestFightSpeedTiesAtEnemyColumnEdges(t *testing.T) {
	slots, heroes := positionTestLineup()
	foes, _ := sideUnits(2, "local", slots, 2, heroes, false)
	// Formation 2 starts on cells 1, 3 (front) and 4 (middle).
	a, b, c := &foes[0], &foes[1], &foes[2]
	a.power, b.power, c.power = 100, 200, 300
	if !actsBefore(b, a) || actsBefore(a, b) {
		t.Errorf("same speed and front column: stronger hero at %d should precede %d", b.pos, a.pos)
	}
	if !actsBefore(b, c) || actsBefore(c, b) {
		t.Errorf("same speed: front hero at %d should precede stronger middle hero at %d", b.pos, c.pos)
	}
	a.power = b.power
	if actsBefore(a, b) || actsBefore(b, a) {
		t.Error("equal speed, column and power should preserve the stable input order")
	}
}
