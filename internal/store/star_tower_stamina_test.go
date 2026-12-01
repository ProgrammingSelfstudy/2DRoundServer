package store

import (
	"errors"
	"testing"
)

func TestTowerStaminaSettlesStageAndRewardsTogether(t *testing.T) {
	s := open(t)
	rid := moduleRole(t, s).RID
	if err := s.SaveStarTower(&StarTower{RID: rid, MaxTower: 9}); err != nil {
		t.Fatal(err)
	}
	before, err := s.SpendTowerStamina(rid, 9, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Exec(`CREATE TRIGGER fail_tower_reward BEFORE INSERT ON role_items BEGIN SELECT RAISE(ABORT,'reward unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	awards := map[int64]int64{10001: 9}
	if _, first, err := s.WinTowerFloor(rid, 10, 1, 15, nil, nil, nil, awards); err == nil || first {
		t.Fatalf("incomplete settlement: %t %v", first, err)
	}
	rollback, err := s.StarTowerOf(rid)
	if err != nil || rollback.Stamina != before.Stamina || rollback.MaxTower != 9 {
		t.Fatalf("stage advanced despite rollback: %+v %v", rollback, err)
	}
	if _, err := s.db.Exec(`DROP TRIGGER fail_tower_reward`); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		first bool
		err   error
	}
	results := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			_, first, err := s.WinTowerFloor(rid, 10, 1, 15, nil, nil, nil, awards)
			results <- outcome{first, err}
		}()
	}
	a, b := <-results, <-results
	if a.err != nil || b.err != nil || a.first == b.first {
		t.Fatalf("concurrent clear: %+v %+v", a, b)
	}
	state, err := s.StarTowerOf(rid)
	if err != nil || state.Stamina != before.Stamina+15 || state.MaxTower != 10 {
		t.Fatalf("stage balance: %+v %v", state, err)
	}
	items, err := s.RoleItems(rid)
	if err != nil || items[10001] != 9 {
		t.Fatalf("duplicate first-clear items: %v %v", items, err)
	}
}

func TestTowerLastStaminaAndPurchaseDay(t *testing.T) {
	s := open(t)
	rid := moduleRole(t, s).RID
	if _, err := s.db.Exec(`INSERT INTO star_tower(rid,stamina) VALUES(?,1)`, rid); err != nil {
		t.Fatal(err)
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, err := s.SpendTowerStamina(rid, 0, nil, nil); results <- err }()
	}
	a, b := <-results, <-results
	if !(a == nil && errors.Is(b, ErrConflict) || b == nil && errors.Is(a, ErrConflict)) {
		t.Fatalf("double spend: %v %v", a, b)
	}
	if _, err := s.BuyTowerStamina(rid, 20261130, 0, nil, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BuyTowerStamina(rid, 20261129, 0, nil, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale purchase day: %v", err)
	}
	state, err := s.StarTowerOf(rid)
	if err != nil || state.Stamina != 1 || state.Bought != 1 {
		t.Fatalf("purchase balance: %+v %v", state, err)
	}
}
