package store

import (
	"database/sql"
	"path/filepath"
	"testing"
)

func TestReplayMigrationBackfillsOnlyKnownDetails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer legacy.Close()
	schema, err := migrationFS.ReadFile("migrations/046_replays.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(string(schema)); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE schema_migrations(name TEXT PRIMARY KEY, applied_at INTEGER NOT NULL);
		INSERT INTO schema_migrations VALUES('046_replays.sql', 1);`); err != nil {
		t.Fatal(err)
	}
	for _, script := range []string{`{"rounds":[{}, {}, {}]}`, `{"combat":3}`, `broken JSON`} {
		if _, err := legacy.Exec(`INSERT INTO replays(srv_id,combat_type,a_rid,b_rid,time,meta,data) VALUES('test_1',3,1,2,1,'{}',?)`, script); err != nil {
			t.Fatal(err)
		}
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}
	for attempt := 0; attempt < 2; attempt++ {
		st, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		for idx, rounds := range []int64{3, 0, 0} {
			replay, err := scanReplay(st.db.QueryRow(`SELECT `+replayCols+` FROM replays r WHERE r.id=?`, 1, idx+1))
			if err != nil || replay == nil || replay.RoundCount != rounds || replay.CombatMap != 0 || replay.Stage != 0 {
				st.Close()
				t.Fatalf("legacy replay %d: %+v, %v", idx+1, replay, err)
			}
		}
		st.Close()
	}
}

func TestReplayViewerAndPublicationRights(t *testing.T) {
	s := open(t)
	for _, realm := range []string{"one", "two"} {
		if err := s.EnsureServer(srv(realm)); err != nil {
			t.Fatal(err)
		}
	}
	role := func(name, realm string) int64 {
		t.Helper()
		acc, err := s.FindOrCreateAccount(PlatformH5, name)
		if err != nil {
			t.Fatal(err)
		}
		r, err := s.CreateRole(acc.ID, realm, name, 1, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		return r.RID
	}
	author, opponent := role("author", "one"), role("opponent", "two")
	local, other := role("local", "one"), role("other", "two")
	fight := Replay{SrvID: "one", CombatType: 2, ARID: author, BRID: opponent}
	id, err := s.AddReplay(fight)
	if err != nil {
		t.Fatal(err)
	}
	canRead := func(id, rid int64, want bool) {
		t.Helper()
		r, err := s.ReplayByID(id, rid)
		if err != nil || (r != nil) != want {
			t.Fatalf("replay %d viewer %d: visible=%v, want %v: %v", id, rid, r != nil, want, err)
		}
	}
	canShare := func(id, rid int64, want bool) {
		t.Helper()
		ok, err := s.ShareReplay(rid, id)
		if err != nil || ok != want {
			t.Fatalf("share %d viewer %d: %v, want %v: %v", id, rid, ok, want, err)
		}
	}
	canRead(id, author, true)
	canRead(id, opponent, true)
	canRead(id, local, false)
	// A bookmark from an older database does not confer an invitation.
	if _, err := s.db.Exec(`INSERT INTO replay_collects(rid,replay_id) VALUES(?,?)`, local, id); err != nil {
		t.Fatal(err)
	}
	if list, err := s.CollectedReplays(local); err != nil || len(list) != 0 {
		t.Fatalf("legacy bookmarks: %v %v", list, err)
	}
	if ok, err := s.SetReplayCollect(local, id, true); err != nil || ok {
		t.Fatalf("unexpected private collection: %v %v", ok, err)
	}
	if ok, err := s.SetReplayCollect(local, id, false); err != nil || !ok {
		t.Fatalf("remove stale bookmark: %v %v", ok, err)
	}
	if err := s.GrantReplayViews(local, 10, []int64{id}); err != nil {
		t.Fatal(err)
	}
	canRead(id, local, false)
	if err := s.GrantReplayViews(local, 2, []int64{id, id}); err != nil {
		t.Fatal(err)
	}
	canRead(id, local, true)
	canRead(id, other, false)
	if ok, err := s.SetReplayCollect(local, id, true); err != nil || !ok {
		t.Fatalf("invited collection: %v %v", ok, err)
	}
	if list, err := s.CollectedReplays(local); err != nil || len(list) != 1 {
		t.Fatalf("invited bookmarks: %v %v", list, err)
	}
	canShare(id, local, false)
	canShare(id, other, false)
	if _, n, err := s.PublicReplays(local, ReplayFilter{}, 0, 10); err != nil || n != 0 {
		t.Fatalf("private invitation in library: %d %v", n, err)
	}
	canShare(id, opponent, true)
	canRead(id, other, true)
	canShare(id, other, true)
	r, err := s.ReplayByID(id, other)
	if err != nil || r == nil || r.Shares != 2 {
		t.Fatalf("public reshare count: %+v %v", r, err)
	}

	tower := Replay{SrvID: "one", CombatType: 7, ARID: author}
	private, err := s.AddTowerReplay(tower, 1, 200, 100, false)
	if err != nil {
		t.Fatal(err)
	}
	record, err := s.AddTowerReplay(tower, 1, 200, 100, true)
	if err != nil {
		t.Fatal(err)
	}
	canRead(private, local, false)
	canRead(record, local, true)
	canRead(record, other, false)
	canShare(record, local, false)

	prediction, err := s.AddReplay(fight)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.db.Exec(`INSERT INTO peak_prediction_matches(srv_id,season,round,closes_at,a_rid,a_name,a_power,a_lineup,b_rid,b_name,b_power,b_lineup,winner,replay_id) VALUES('one',1,1,1,?,'a',1,'{}',?,'b',1,'{}',0,?)`, author, opponent, prediction); err != nil {
		t.Fatal(err)
	}
	canRead(prediction, local, false)
	if _, err = s.db.Exec(`UPDATE peak_prediction_matches SET winner=1 WHERE replay_id=?`, prediction); err != nil {
		t.Fatal(err)
	}
	canRead(prediction, local, true)
	canRead(prediction, other, false)
	canShare(prediction, local, false)
}
