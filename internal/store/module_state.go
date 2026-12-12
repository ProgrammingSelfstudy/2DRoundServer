package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// LoadState reads the JSON document a module keeps for a role into v. It reports false (and leaves v
// alone) when the role has none yet.
func (s *Store) LoadState(rid int64, module string, v any) (bool, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM module_state WHERE rid=? AND module=?`, rid, module).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(data), v)
}

// SaveState writes a module's document of a role.
func (s *Store) SaveState(rid int64, module string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO module_state(rid,module,data) VALUES(?,?,?) ON CONFLICT(rid,module) DO UPDATE SET data=excluded.data`, rid, module, string(b))
	return err
}

// LoadGlobal reads the JSON document a module keeps for a server.
func (s *Store) LoadGlobal(srvID, module string, v any) (bool, error) {
	var data string
	err := s.db.QueryRow(`SELECT data FROM global_state WHERE srv_id=? AND module=?`, srvID, module).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal([]byte(data), v)
}

// SaveGlobal writes a module's document of a server.
func (s *Store) SaveGlobal(srvID, module string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT INTO global_state(srv_id,module,data) VALUES(?,?,?) ON CONFLICT(srv_id,module) DO UPDATE SET data=excluded.data`, srvID, module, string(b))
	return err
}

// ErrGlobalChanged asks the gameplay owner to reload and revalidate its action.
var ErrGlobalChanged = errors.New("store: global state changed")

// LoadGlobalSnapshot returns the exact persisted JSON used by SaveGlobalIfCurrent.
// An empty snapshot denotes a row that has never existed.
func (s *Store) LoadGlobalSnapshot(srv, module string, dst any) (string, error) {
	raw, found, err := s.GlobalModule(srv, module)
	if err != nil || !found {
		return "", err
	}
	return string(raw), json.Unmarshal(raw, dst)
}

// SaveGlobalIfCurrent commits against the reader's snapshot, including the
// first concurrent insert. Callers may compose it with asset or mail writes.
func (s *Store) SaveGlobalIfCurrent(srv, module, before string, state any) (string, error) {
	b, err := json.Marshal(state)
	if err != nil {
		return "", err
	}
	after := string(b)
	var res sql.Result
	if before == "" {
		res, err = s.db.Exec(`INSERT INTO global_state(srv_id,module,data) VALUES(?,?,?) ON CONFLICT(srv_id,module) DO NOTHING`, srv, module, after)
	} else {
		res, err = s.db.Exec(`UPDATE global_state SET data=? WHERE srv_id=? AND module=? AND data=?`, after, srv, module, before)
	}
	if err != nil {
		return "", err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n != 1 {
		return "", ErrGlobalChanged
	}
	return after, nil
}

// LockGlobalWrite acquires SQLite's write reservation before reading the
// document in a multi-step administrative transaction, even for a missing row.
func (s *Store) LockGlobalWrite(srv, module string) error {
	_, err := s.db.Exec(`UPDATE global_state SET data=data WHERE srv_id=? AND module=?`, srv, module)
	return err
}
