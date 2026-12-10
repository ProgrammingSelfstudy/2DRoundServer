package store

import (
	"database/sql"
	"strconv"
)

// AddCounter adds n to a cumulative counter and returns its new value.
func (s *Store) AddCounter(rid int64, key string, n int64) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO counters(rid,key,val) VALUES(?,?,?) ON CONFLICT(rid,key) DO UPDATE SET val=val+excluded.val`, rid, key, n); err != nil {
		return 0, err
	}
	var v int64
	if err := tx.QueryRow(`SELECT val FROM counters WHERE rid=? AND key=?`, rid, key).Scan(&v); err != nil {
		return 0, err
	}
	return v, tx.Commit()
}

// Counter reads a counter (0 when never counted).
func (s *Store) Counter(rid int64, key string) (int64, error) {
	var v int64
	err := s.db.QueryRow(`SELECT val FROM counters WHERE rid=? AND key=?`, rid, key).Scan(&v)
	if wrapIsNoRows(err) {
		return 0, nil
	}
	return v, err
}

func (s *Store) TrialCounters(rid int64) (map[string]int64, error) {
	rows, err := s.db.Query(`SELECT key,val FROM counters WHERE rid=? AND (key GLOB 'trial.*' OR key GLOB 'exptask_*' OR key GLOB 'trialEvent.talent[123].*')`, rid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var key string
		var value int64
		if err := rows.Scan(&key, &value); err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, rows.Err()
}

func recordUnderdogWin(tx *sql.Tx, rid, power, opponentPower, rounds int64) error {
	if power <= 0 || power >= opponentPower || rounds < 1 || rounds > 6 {
		return nil
	}
	_, err := tx.Exec(`INSERT INTO counters(rid,key,val) VALUES(?, 'trial.pvp6',1),(?, 'trial.pvp4',?)
		ON CONFLICT(rid,key) DO UPDATE SET val=val+excluded.val`, rid, rid, b2i(rounds <= 4))
	return err
}

func addTrialProgress(tx *sql.Tx, rid int64, measure string, amount int64) error {
	_, err := tx.Exec(`INSERT INTO counters(rid,key,val) VALUES(?,?,?) ON CONFLICT(rid,key) DO UPDATE SET val=val+excluded.val`,
		rid, "trial."+measure, amount)
	return err
}

func (s *Store) AddTrialProgress(rid int64, measure string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	return s.withTransaction(func(_ *Store, tx *sql.Tx) error {
		return addTrialProgress(tx, rid, measure, amount)
	})
}

// RecordTrialEvent credits a completed match or season once for the given goal.
// The gameplay key is kept separately from the progress queried by the client.
func (s *Store) RecordTrialEvent(rid int64, measure, event string) error {
	return s.RecordTrialAmount(rid, measure, event, 1)
}

func (s *Store) RecordTrialAmount(rid int64, measure, event string, amount int64) error {
	if amount <= 0 {
		return nil
	}
	return s.withTransaction(func(_ *Store, tx *sql.Tx) error {
		return recordTrialAmount(tx, rid, measure, event, amount)
	})
}

func recordTrialAmount(tx *sql.Tx, rid int64, measure, event string, amount int64) error {
	res, err := tx.Exec(`INSERT INTO counters(rid,key,val) VALUES(?,?,1) ON CONFLICT(rid,key) DO NOTHING`,
		rid, "trialEvent."+measure+"."+event)
	if err != nil {
		return err
	}
	wrote, err := res.RowsAffected()
	if err != nil || wrote == 0 {
		return err
	}
	return addTrialProgress(tx, rid, measure, amount)
}

// TrialBattleSide carries the actual damage for a single completed battle.
type TrialBattleSide struct {
	Poison, Bleed, Burn int64
	Balance             bool
}

func (x TrialBattleSide) empty() bool { return x == TrialBattleSide{} }

func recordTrialBattle(tx *sql.Tx, rid int64, x TrialBattleSide) error {
	if rid <= 0 || x.empty() {
		return nil
	}
	for _, meter := range []struct {
		name  string
		value int64
	}{{"poison", x.Poison}, {"bleed", x.Bleed}, {"burn", x.Burn}} {
		if meter.value <= 0 {
			continue
		}
		if _, err := tx.Exec(`INSERT INTO counters(rid,key,val) VALUES(?,?,?)
			ON CONFLICT(rid,key) DO UPDATE SET val=max(val,excluded.val)`, rid, "trial."+meter.name, meter.value); err != nil {
			return err
		}
	}
	if x.Balance {
		return addTrialProgress(tx, rid, "balance", 1)
	}
	return nil
}

func (s *Store) RecordTrialBattle(rid int64, x TrialBattleSide) error {
	if rid <= 0 || x.empty() {
		return nil
	}
	return s.withTransaction(func(_ *Store, tx *sql.Tx) error {
		return recordTrialBattle(tx, rid, x)
	})
}

// FeatsClaimed lists the achievement ids whose reward the role took.
func (s *Store) FeatsClaimed(rid int64) (map[int64]bool, error) {
	rows, err := s.db.Query(`SELECT id FROM feats_claimed WHERE rid=?`, rid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// ClaimFeat marks an achievement taken and pays it, in one transaction. ErrConflict,
// changing nothing, when it was taken before.
func (s *Store) ClaimFeat(rid, id int64, assets, items map[int64]int64) error {
	return s.claimFeat(rid, id, 0, assets, items)
}

// ClaimExpFeat commits the time, reward and claim marker together.
func (s *Store) ClaimExpFeat(rid, id, at int64, assets, items map[int64]int64) error {
	return s.claimFeat(rid, id, at, assets, items)
}

func (s *Store) claimFeat(rid, id, at int64, assets, items map[int64]int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO feats_claimed(rid,id) VALUES(?,?)`, rid, id); err != nil {
		if isUnique(err) {
			return ErrConflict
		}
		return err
	}
	if err := creditTx(tx, rid, assets, items); err != nil {
		return err
	}
	if at > 0 {
		if _, err := tx.Exec(`INSERT INTO counters(rid,key,val) VALUES(?,?,?)
			ON CONFLICT(rid,key) DO UPDATE SET val=excluded.val`,
			rid, "exptask_"+strconv.FormatInt(id, 10), at); err != nil {
			return err
		}
	}
	return tx.Commit()
}
