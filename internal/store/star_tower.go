package store

import (
	"database/sql"
	"errors"
)

// StarTower is a role's progress in the star tower.
type StarTower struct{ RID, MaxTower, ClearedAt, Day, Used, Bought, Stamina int64 }

const TowerStartingStamina = 60

// StarTowerOf reads it (the zero state for a role that never climbed).
func (s *Store) StarTowerOf(rid int64) (*StarTower, error) {
	t := &StarTower{RID: rid, Stamina: TowerStartingStamina}
	err := s.db.QueryRow(`SELECT max_tower,cleared_at,day,used,bought,stamina FROM star_tower WHERE rid=?`, rid).Scan(&t.MaxTower, &t.ClearedAt, &t.Day, &t.Used, &t.Bought, &t.Stamina)
	if errors.Is(err, sql.ErrNoRows) {
		return t, nil
	}
	return t, err
}

// SaveStarTower imports progress without replacing the separately settled stamina balance.
func (s *Store) SaveStarTower(t *StarTower) error {
	_, err := s.db.Exec(`INSERT INTO star_tower(rid,max_tower,cleared_at,day,used,bought) VALUES(?,?,?,?,?,?)
		ON CONFLICT(rid) DO UPDATE SET max_tower=excluded.max_tower,cleared_at=excluded.cleared_at,day=excluded.day,used=excluded.used,bought=excluded.bought`,
		t.RID, t.MaxTower, t.ClearedAt, t.Day, t.Used, t.Bought)
	return err
}

// SpendTowerStamina charges a playable floor at fight start. When sweeping, the
// caller also settles the loot inside this transaction and requires a cleared floor.
func (s *Store) SpendTowerStamina(rid, requiredClears int64, assets, items map[int64]int64) (*StarTower, error) {
	var state *StarTower
	err := s.withTransaction(func(scoped *Store, tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO star_tower(rid) VALUES(?) ON CONFLICT(rid) DO NOTHING`, rid); err != nil {
			return err
		}
		result, err := tx.Exec(`UPDATE star_tower SET stamina=stamina-1 WHERE rid=? AND stamina>=1 AND max_tower>=?`, rid, requiredClears)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return ErrConflict
		}
		if err := creditTx(tx, rid, assets, items); err != nil {
			return err
		}
		state, err = scoped.StarTowerOf(rid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return state, nil
}

// WinTowerFloor only grants the first-clear loot and stage stamina to the
// transaction that actually advanced the highest cleared floor.
func (s *Store) WinTowerFloor(rid, floor, at, bonus int64, assets, items, firstAssets, firstItems map[int64]int64) (*StarTower, bool, error) {
	var state *StarTower
	var first bool
	err := s.withTransaction(func(scoped *Store, tx *sql.Tx) error {
		result, err := tx.Exec(`UPDATE star_tower SET max_tower=?,cleared_at=?,stamina=stamina+? WHERE rid=? AND max_tower=?`, floor, at, bonus, rid, floor-1)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		first = n == 1
		if first {
			if err := creditTx(tx, rid, firstAssets, firstItems); err != nil {
				return err
			}
		}
		if err := creditTx(tx, rid, assets, items); err != nil {
			return err
		}
		state, err = scoped.StarTowerOf(rid)
		return err
	})
	if err != nil {
		return nil, false, err
	}
	return state, first, nil
}

// BuyTowerStamina checks the quoted purchase index while debiting the diamonds.
func (s *Store) BuyTowerStamina(rid, day, expected int64, assets, items map[int64]int64) (*StarTower, error) {
	var state *StarTower
	err := s.withTransaction(func(scoped *Store, tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO star_tower(rid) VALUES(?) ON CONFLICT(rid) DO NOTHING`, rid); err != nil {
			return err
		}
		result, err := tx.Exec(`UPDATE star_tower SET stamina=stamina+1,day=?,bought=? WHERE rid=? AND day<=? AND (CASE WHEN day=? THEN bought ELSE 0 END)=?`, day, expected+1, rid, day, day, expected)
		if err != nil {
			return err
		}
		if n, _ := result.RowsAffected(); n == 0 {
			return ErrConflict
		}
		if err := spendTx(tx, rid, assets, items); err != nil {
			return err
		}
		state, err = scoped.StarTowerOf(rid)
		return err
	})
	if err != nil {
		return nil, err
	}
	return state, nil
}

// TowerRow is a role and its highest floor.
type TowerRow struct{ RID, Tower int64 }

// TowerTop lists the roles of a server that climbed furthest, the earlier to arrive first among equals.
func (s *Store) TowerTop(srvID string, limit int) ([]TowerRow, error) {
	rows, err := s.db.Query(`SELECT t.rid,t.max_tower FROM star_tower t JOIN roles r ON r.rid=t.rid WHERE r.srv_id=? AND t.max_tower>0
		ORDER BY t.max_tower DESC, t.cleared_at, t.rid LIMIT ?`, srvID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TowerRow
	for rows.Next() {
		var r TowerRow
		if err := rows.Scan(&r.RID, &r.Tower); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TowerClaimed lists the milestone rewards a role took.
func (s *Store) TowerClaimed(rid int64) (map[int64]bool, error) {
	rows, err := s.db.Query(`SELECT id FROM star_tower_claims WHERE rid=?`, rid)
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

// ClaimTowerMilestone pays a milestone once together with marking it. ErrConflict when it was taken already.
func (s *Store) ClaimTowerMilestone(rid, id int64, gainAssets, gainItems map[int64]int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`INSERT OR IGNORE INTO star_tower_claims(rid,id) VALUES(?,?)`, rid, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	if err := creditTx(tx, rid, gainAssets, gainItems); err != nil {
		return err
	}
	return tx.Commit()
}
