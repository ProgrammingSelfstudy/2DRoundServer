package store

import (
	"database/sql"
	"encoding/json"
	"errors"
)

// Replay is one kept fight. Meta is the lineup snapshot and Data the fight script.
type Replay struct {
	ID          int64
	SrvID       string
	CombatType  int64
	CombatMap   int64
	RoundCount  int64
	Stage       int64
	ARID, BRID  int64
	Time        int64
	Likes       int64
	Shares      int64
	Plays       int64
	Public      bool
	Meta, Data  string
	IsCollected bool
}

// Each replay pool keeps its most recent fights, as well as collected or ranked recordings.
const maxReplays = 5000

// AddReplay keeps a fight and returns its id.
func (s *Store) AddReplay(r Replay) (int64, error) {
	if scoped, ok := s.db.(*transactionDB); ok {
		return addReplayTx(scoped.Tx, r)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	id, err := addReplayTx(tx, r)
	if err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func addReplayTx(tx *sql.Tx, r Replay) (int64, error) {
	id, err := insertReplay(tx, r)
	if err != nil {
		return 0, err
	}
	if err := pruneReplays(tx, false); err != nil {
		return 0, err
	}
	return id, nil
}

func insertReplay(tx *sql.Tx, r Replay) (int64, error) {
	res, err := tx.Exec(`INSERT INTO replays(srv_id,combat_type,a_rid,b_rid,time,meta,data,combat_map,round_count,stage) VALUES(?,?,?,?,?,?,?,?,?,?)`,
		r.SrvID, r.CombatType, r.ARID, r.BRID, r.Time, r.Meta, r.Data, r.CombatMap, r.RoundCount, r.Stage)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func pruneReplays(tx *sql.Tx, tower bool) error {
	pool := `combat_type<>7`
	if tower {
		pool = `combat_type=7`
	}
	_, err := tx.Exec(`DELETE FROM replays WHERE `+pool+` AND id <= (SELECT id FROM replays WHERE `+pool+` ORDER BY id DESC LIMIT 1 OFFSET ?)
		AND id NOT IN (SELECT replay_id FROM replay_collects) AND id NOT IN (SELECT replay_id FROM star_tower_replay_records)`, maxReplays)
	return err
}

const replayCols = `r.id,r.srv_id,r.combat_type,r.a_rid,r.b_rid,r.time,r.likes,r.shares,r.plays,r.public,r.meta,r.data,r.combat_map,r.round_count,r.stage,
  EXISTS(SELECT 1 FROM replay_collects c WHERE c.replay_id=r.id AND c.rid=?)`

type rowScanner interface{ Scan(...any) error }

func scanReplay(row rowScanner) (*Replay, error) {
	var r Replay
	var pub, col int64
	if err := row.Scan(&r.ID, &r.SrvID, &r.CombatType, &r.ARID, &r.BRID, &r.Time, &r.Likes, &r.Shares, &r.Plays, &pub, &r.Meta, &r.Data,
		&r.CombatMap, &r.RoundCount, &r.Stage, &col); err != nil {
		return nil, err
	}
	r.Public, r.IsCollected = pub != 0, col != 0
	return &r, nil
}

// All role IDs in this database are globally unique, including real opponents from other realms.
// A public tower record in the floor UI and a settled prediction are realm-scoped spectator
// invitations. Neither invitation publishes the recording in the global library.
const replayVisible = `(r.public=1 OR r.a_rid=v.rid OR r.b_rid=v.rid
    OR EXISTS (SELECT 1 FROM replay_viewers g WHERE g.replay_id=r.id AND g.rid=v.rid)
    OR EXISTS (SELECT 1 FROM star_tower_replay_records t WHERE t.replay_id=r.id
        AND t.srv_id=v.srv_id AND t.owner_id=0 AND t.kind IN (1,2))
    OR EXISTS (SELECT 1 FROM peak_prediction_matches m WHERE m.replay_id=r.id
        AND m.srv_id=v.srv_id AND m.winner<>0))`

// ReplayByID reads a script only when the authenticated role can view it.
func (s *Store) ReplayByID(id, rid int64) (*Replay, error) {
	r, err := scanReplay(s.db.QueryRow(`SELECT `+replayCols+` FROM replays r JOIN roles v ON v.rid=?
        WHERE r.id=? AND `+replayVisible, rid, rid, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

// GrantReplayViews records read-only invitations from a server-generated report. IDs are
// selected by the caller from a trusted scoreboard or team log, never from a client request.
func (s *Store) GrantReplayViews(rid, combat int64, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(`INSERT OR IGNORE INTO replay_viewers(replay_id,rid)
        SELECT id,? FROM replays WHERE id IN (SELECT value FROM json_each(?))
        AND combat_type=? AND public=0 AND a_rid<>? AND b_rid<>?`, rid, string(list), combat, rid, rid)
	return err
}

func (s *Store) replayList(q string, args ...any) ([]Replay, error) {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Replay
	for rows.Next() {
		r, err := scanReplay(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// ReplaysOf lists the newest replays a role fought in.
func (s *Store) ReplaysOf(rid int64, limit int) ([]Replay, error) {
	return s.replayList(`SELECT `+replayCols+` FROM replays r WHERE r.a_rid=? OR r.b_rid=? ORDER BY r.id DESC LIMIT ?`, rid, rid, rid, limit)
}

// CollectedReplays lists the replays a role collected, the newest first.
func (s *Store) CollectedReplays(rid int64) ([]Replay, error) {
	return s.replayList(`SELECT `+replayCols+` FROM replays r JOIN replay_collects c ON c.replay_id=r.id JOIN roles v ON v.rid=c.rid WHERE c.rid=? AND `+replayVisible+` ORDER BY r.id DESC`, rid, rid)
}

type ReplayFilter struct {
	CombatType, Stage  int64
	RankMin, RankMax   int64
	LevelMin, LevelMax int64
	ByLikes            bool
}

func (s *Store) PublicReplays(viewer int64, filter ReplayFilter, start, num int) ([]Replay, int, error) {
	where, args := `r.public=1`, []any{}
	if filter.CombatType != 0 {
		where += ` AND r.combat_type=?`
		args = append(args, filter.CombatType)
	}
	if filter.Stage != 0 {
		where += ` AND r.stage=?`
		args = append(args, filter.Stage)
	}
	for _, band := range []struct {
		field    string
		min, max int64
	}{{"rank", filter.RankMin, filter.RankMax}, {"lev", filter.LevelMin, filter.LevelMax}} {
		if band.min == 0 {
			continue
		}
		field := func(side string) string {
			return `json_extract(CASE WHEN json_valid(r.meta) THEN r.meta END, '$.` + side + `.` + band.field + `')`
		}
		if band.max == 0 {
			where += ` AND (` + field("a") + `>=? OR ` + field("b") + `>=?)`
			args = append(args, band.min, band.min)
		} else {
			where += ` AND (` + field("a") + ` BETWEEN ? AND ? OR ` + field("b") + ` BETWEEN ? AND ?)`
			args = append(args, band.min, band.max, band.min, band.max)
		}
	}
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM replays r WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := `r.id DESC`
	if filter.ByLikes {
		order = `r.likes DESC, r.id DESC`
	}
	list, err := s.replayList(`SELECT `+replayCols+` FROM replays r WHERE `+where+` ORDER BY `+order+` LIMIT ? OFFSET ?`, append(append([]any{viewer}, args...), num, start)...)
	return list, total, err
}

// SetReplayCollect changes only the viewer's bookmark. A stale bookmark can always
// be removed and cannot make a legacy private recording readable.
func (s *Store) SetReplayCollect(rid, id int64, on bool) (bool, error) {
	if on {
		res, err := s.db.Exec(`INSERT INTO replay_collects(rid,replay_id)
            SELECT v.rid,r.id FROM replays r JOIN roles v ON v.rid=? WHERE r.id=? AND `+replayVisible+`
            ON CONFLICT(rid,replay_id) DO UPDATE SET replay_id=excluded.replay_id`, rid, id)
		if err != nil {
			return false, err
		}
		count, err := res.RowsAffected()
		return count > 0, err
	}
	res, err := s.db.Exec(`DELETE FROM replay_collects WHERE rid=? AND replay_id=?`, rid, id)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	if err != nil || count > 0 {
		return count > 0, err
	}
	r, err := s.ReplayByID(id, rid)
	return r != nil, err
}

// ShareReplay allows either participant to publish, and any viewer to reshare an already
// public recording. Having seen a ranked or tournament report gives no publication rights.
func (s *Store) ShareReplay(rid, id int64) (bool, error) {
	res, err := s.db.Exec(`UPDATE replays SET shares=shares+1,public=1
        WHERE id=? AND ?>0 AND (public=1 OR a_rid=? OR b_rid=?)`, id, rid, rid, rid)
	if err != nil {
		return false, err
	}
	count, err := res.RowsAffected()
	return count > 0, err
}

// BumpReplay counts a like or play after the caller has authorized the viewer.
func (s *Store) BumpReplay(id, likes, plays int64) error {
	_, err := s.db.Exec(`UPDATE replays SET likes=likes+?, plays=plays+? WHERE id=?`, likes, plays, id)
	return err
}
