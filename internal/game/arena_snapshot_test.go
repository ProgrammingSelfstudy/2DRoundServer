package game

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"2droundserver/internal/store"
)

func sharedArenaStores(t *testing.T) ([]*store.Store, *store.Role) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "arena.sqlite")
	var stores []*store.Store
	for range 2 {
		db, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		stores = append(stores, db)
	}
	db := stores[0]
	if err := db.EnsureServer(store.Server{SrvID: "symlf_1", Platform: "symlf", ZoneID: 1, Status: 1}); err != nil {
		t.Fatal(err)
	}
	ac, err := db.FindOrCreateAccount("symlf", "arena")
	if err != nil {
		t.Fatal(err)
	}
	role, err := db.CreateRole(ac.ID, "symlf_1", "竞技场", 0, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	return stores, role
}

func TestCrossArenaSnapshotsAcrossGateways(t *testing.T) {
	db, role := sharedArenaStores(t)
	previous := champAt(27, 12, 0, 0)
	now := previous.AddDate(0, 0, 7)
	season, _, _ := caSeason(previous)
	newSeason, _, _ := caSeason(now)
	srv, rid := role.SrvID, role.RID
	if err := db[0].SaveGlobal(srv, caModule, &caBoard{Roles: map[int64]*caRole{
		rid: {RID: rid, SrvID: srv, Season: season, Score: 1300, Fought: true},
	}}); err != nil {
		t.Fatal(err)
	}
	services := []*caSvc{{st: db[0]}, {st: db[1]}}
	for _, svc := range services {
		bindAdminGlobal(svc.st, caModule, &svc.mu, svc)
	}
	stale, err := services[0].board(srv, previous)
	if err != nil {
		t.Fatal(err)
	}
	final, err := services[1].board(srv, now)
	if err != nil || len(final.Honour) != 1 || final.Settled != newSeason {
		t.Fatalf("roll: %v %v", final, err)
	}
	before, err := db[0].RoleAssets(rid)
	if err != nil {
		t.Fatal(err)
	}
	stale.Roles[rid].Taken = []int64{3}
	err = db[0].ExchangeAndSave(rid, nil, nil, map[int64]int64{3: 25}, nil, func(tx *store.Store) error { return stale.save(tx, srv) })
	if !errors.Is(err, store.ErrGlobalChanged) {
		t.Fatalf("late reward: %v", err)
	}
	after, err := db[1].RoleAssets(rid)
	if err != nil || after[3] != before[3] {
		t.Fatalf("stale reward credited: %v %v", after, err)
	}
	if _, err = services[0].board(srv, previous); !errors.Is(err, errArenaClockBehind) {
		t.Fatalf("season moved backwards: %v", err)
	}
	type response struct {
		reason string
		err    error
	}
	replies := make(chan response, 2)
	start := make(chan struct{})
	for _, svc := range services {
		go func() {
			<-start
			reason, err := worshipArenaHonour(svc.st, role, rid, srv, now)
			replies <- response{reason, err}
		}()
	}
	close(start)
	succeeded := 0
	for range 2 {
		reply := <-replies
		if reply.err != nil {
			t.Fatal(reply.err)
		}
		if reply.reason == "" {
			succeeded++
		}
	}
	like := caCfg.pair("like_reward")
	after, err = db[1].RoleAssets(rid)
	if err != nil || succeeded != 1 || after[like[0]]-before[like[0]] != like[1] {
		t.Fatalf("worship credited %d times: %v %v", succeeded, after, err)
	}
	mails, err := db[0].MailsForRole(role)
	if err != nil || len(mails) != 1 {
		t.Fatalf("season mails: %d %v", len(mails), err)
	}
	final, err = services[0].board(srv, now)
	if err != nil || len(final.Honour) != 1 || final.Honour[0].RID != rid || final.Roles[rid].Score != caInitScore || len(final.Roles[rid].Taken) != 0 {
		t.Fatalf("final standings: %+v %v", final, err)
	}
}

func TestChampionBetSnapshotsAcrossGateways(t *testing.T) {
	db, role := sharedArenaStores(t)
	for _, module := range []string{champModule, "crosschamp"} {
		t.Run(module, func(t *testing.T) {
			a, b := &champSvc{st: db[0], module: module}, &champSvc{st: db[1], module: module}
			srv, rid := role.SrvID, role.RID
			current := &champState{Ev: &champEvent{T0: champT0.Unix(), Chips: map[int64]*champChips{rid: {Have: 100, Granted: 1, Touched: true}}, Bets: map[int64][]champBet{}}}
			if err := a.save(srv, current); err != nil {
				t.Fatal(err)
			}
			type attempt struct {
				reason string
				err    error
			}
			output := make(chan attempt, 2)
			start := make(chan struct{})
			for _, svc := range []*champSvc{a, b} {
				old, err := svc.snapshot(srv)
				if err != nil {
					t.Fatal(err)
				}
				go func() {
					<-start
					reason, err := svc.placeBet(role, old, champPhase{ev: old.Ev, round: 0, status: 2}, 1, 20)
					output <- attempt{reason, err}
				}()
			}
			close(start)
			applied, conflicts := 0, 0
			for range 2 {
				result := <-output
				switch {
				case errors.Is(result.err, store.ErrGlobalChanged):
					conflicts++
				case result.err == nil && result.reason == "":
					applied++
				default:
					t.Fatalf("bet: %+v", result)
				}
			}
			old, err := a.snapshot(srv)
			if err != nil || applied != 1 || conflicts != 1 || len(old.Ev.Bets[rid]) != 1 || old.Ev.Chips[rid].Have != 80 {
				t.Fatalf("bets or chips: %+v %v", old, err)
			}
			reason, err := a.placeBet(role, old, champPhase{ev: old.Ev, round: 0, status: 2}, 1, 20)
			if err != nil || reason != "本轮已经竞猜过了" {
				t.Fatalf("revalidated bet: %q %v", reason, err)
			}
			winner, err := b.snapshot(srv)
			if err != nil {
				t.Fatal(err)
			}
			if err = b.finish(srv, winner); err != nil {
				t.Fatal(err)
			}
			if err = a.save(srv, old); !errors.Is(err, store.ErrGlobalChanged) {
				t.Fatalf("late active event wrote over settlement: %v", err)
			}
			if err = a.finish(srv, old); err != nil {
				t.Fatal(err)
			}
			final, err := a.snapshot(srv)
			if err != nil || !final.Ev.Done || final.Ev.Chips[rid].Have != 0 || len(final.Ev.Bets[rid]) != 1 {
				t.Fatalf("final event: %+v %v", final, err)
			}
			mails, err := a.st.MailsForRole(role)
			hits := 0
			for _, mail := range mails {
				if mail.CreatedBy == module {
					hits++
				}
			}
			if err != nil || hits != 1 {
				t.Fatalf("final mails: %d %v", hits, err)
			}
		})
	}
}

func TestCrossChampionIgnoresEarlierSeason(t *testing.T) {
	db, role := sharedArenaStores(t)
	sunday := time.Date(2026, 10, 25, 12, 0, 0, 0, dayZone)
	prev, _, _ := caSeason(sunday.AddDate(0, 0, -7))
	if err := db[0].SaveGlobal(role.SrvID, caModule, &caBoard{Roles: map[int64]*caRole{role.RID: {RID: role.RID, SrvID: role.SrvID, Season: prev, Score: 1300, Fought: true}}}); err != nil {
		t.Fatal(err)
	}
	rows, err := (&champSvc{st: db[1], cross: true}).entrants(role.SrvID, sunday.Unix(), champSize)
	if err != nil || len(rows) != 0 {
		t.Fatalf("earlier standings entered: %+v %v", rows, err)
	}
}
