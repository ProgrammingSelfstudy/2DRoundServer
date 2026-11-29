package store

import (
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"2droundserver/internal/skillbook"
)

func TestSkillPublicationAcrossAdminAndGateway(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.db")
	open := func() *Store {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		return db
	}
	admin, gateway := open(), open()
	first, err := gateway.SkillPublication()
	if err != nil {
		t.Fatal(err)
	}
	configure := func(n skillbook.Take) *skillbook.Library {
		s := *first.Library.Find("storm")
		s.Targets = slices.Clone(s.Targets)
		s.Targets[0].Take = n
		next, err := first.Library.Edit(s, 151101)
		if err != nil {
			t.Fatal(err)
		}
		return next
	}
	five, three := configure(5), configure(3)
	results := make(chan error, 2)
	go func() { _, err := admin.PublishSkills(first.Revision, five, "editor-a"); results <- err }()
	go func() { _, err := gateway.PublishSkills(first.Revision, three, "editor-b"); results <- err }()
	a, b := <-results, <-results
	if !((a == nil && errors.Is(b, ErrConflict)) || (b == nil && errors.Is(a, ErrConflict))) {
		t.Fatalf("concurrent publication: %v / %v", a, b)
	}
	locked, err := gateway.SkillPublication()
	if err != nil || locked.Revision != 1 {
		t.Fatalf("gateway revision: %v %v", locked.Revision, err)
	}
	targets := locked.Library.Find("storm").Targets[0].Take
	update := five
	if targets == 5 {
		update = three
	}
	if _, err := admin.PublishSkills(locked.Revision, update, "editor"); err != nil {
		t.Fatal(err)
	}
	latest, err := gateway.SkillPublication()
	if err != nil || latest.Revision != 2 || latest.Library.Find("storm").Targets[0].Take == targets || locked.Library.Find("storm").Targets[0].Take != targets || len(first.Library.Bindings) != 0 {
		t.Fatal("a new battle must see the update, a running battle must keep its own targets")
	}
}
