package store

import (
	"database/sql"
	"strconv"
)

const PeakPredictionRounds = 14

type PeakPredictionSide struct {
	RID    int64  `json:"rid"`
	Name   string `json:"name"`
	Power  int64  `json:"power"`
	Lineup string `json:"-"`
}

type PeakPredictionMatch struct {
	Season int64              `json:"season"`
	Round  int64              `json:"round"`
	Closes int64              `json:"closes"`
	A      PeakPredictionSide `json:"a"`
	B      PeakPredictionSide `json:"b"`
	Winner int64              `json:"winner"`
	Replay int64              `json:"replay"`
	Pick   int64              `json:"pick"`
}

func (s *Store) PeakPredictionRoster(realm string, season int64) ([]PeakPredictionSide, error) {
	rows, err := s.db.Query(`WITH entrants AS (
		SELECT e.rid,r.name,e.power,e.lineup,row_number() OVER (PARTITION BY r.account_id ORDER BY e.score DESC,e.power DESC,e.rid) AS n
		FROM peak_entrants e JOIN roles r ON r.rid=e.rid WHERE e.srv_id=? AND e.season=? AND r.status=1
	) SELECT rid,name,power,lineup FROM entrants WHERE n=1 ORDER BY power DESC,rid LIMIT 20`, realm, season)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sides := []PeakPredictionSide{}
	for rows.Next() {
		var side PeakPredictionSide
		if err := rows.Scan(&side.RID, &side.Name, &side.Power, &side.Lineup); err != nil {
			return nil, err
		}
		sides = append(sides, side)
	}
	return sides, rows.Err()
}

func (s *Store) SavePeakPredictionSchedule(realm string, matches []PeakPredictionMatch) error {
	return s.withTransaction(func(_ *Store, tx *sql.Tx) error {
		for _, m := range matches {
			if _, err := tx.Exec(`INSERT INTO peak_prediction_matches(srv_id,season,round,closes_at,a_rid,a_name,a_power,a_lineup,b_rid,b_name,b_power,b_lineup)
				VALUES(?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(srv_id,season,round) DO NOTHING`,
				realm, m.Season, m.Round, m.Closes, m.A.RID, m.A.Name, m.A.Power, m.A.Lineup, m.B.RID, m.B.Name, m.B.Power, m.B.Lineup); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) PeakPredictionSchedule(realm string, season, rid int64) ([]PeakPredictionMatch, error) {
	return s.peakPredictionRows(`SELECT m.season,m.round,m.closes_at,m.a_rid,m.a_name,m.a_power,'',
		m.b_rid,m.b_name,m.b_power,'',m.winner,coalesce(m.replay_id,0),coalesce(p.side,0)
		FROM peak_prediction_matches m LEFT JOIN peak_prediction_picks p
		ON p.srv_id=m.srv_id AND p.season=m.season AND p.round=m.round AND p.rid=?
		WHERE m.srv_id=? AND m.season=? ORDER BY m.round`, rid, realm, season)
}

func (s *Store) DuePeakPredictions(realm string, now int64) ([]PeakPredictionMatch, error) {
	return s.peakPredictionRows(`SELECT season,round,closes_at,a_rid,a_name,a_power,a_lineup,
		b_rid,b_name,b_power,b_lineup,winner,0,0 FROM peak_prediction_matches
		WHERE srv_id=? AND winner=0 AND closes_at<=? ORDER BY closes_at,round LIMIT 28`, realm, now)
}

func (s *Store) peakPredictionRows(query string, args ...any) ([]PeakPredictionMatch, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := []PeakPredictionMatch{}
	for rows.Next() {
		var m PeakPredictionMatch
		if err := rows.Scan(&m.Season, &m.Round, &m.Closes, &m.A.RID, &m.A.Name, &m.A.Power, &m.A.Lineup,
			&m.B.RID, &m.B.Name, &m.B.Power, &m.B.Lineup, &m.Winner, &m.Replay, &m.Pick); err != nil {
			return nil, err
		}
		matches = append(matches, m)
	}
	return matches, rows.Err()
}

func (s *Store) SavePeakPredictionPick(realm string, season, round, rid, side, now int64) error {
	if side != 1 && side != 2 {
		return ErrConflict
	}
	result, err := s.db.Exec(`INSERT INTO peak_prediction_picks(srv_id,season,round,rid,side)
		SELECT m.srv_id,m.season,m.round,?,? FROM peak_prediction_matches m
		WHERE m.srv_id=? AND m.season=? AND m.round=? AND m.winner=0 AND m.closes_at>?
		ON CONFLICT(srv_id,season,round,rid) DO UPDATE SET side=excluded.side`,
		rid, side, realm, season, round, now)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n == 0 {
		return ErrConflict
	}
	return err
}

func (s *Store) SettlePeakPrediction(realm string, match PeakPredictionMatch, winner, now int64, replay Replay) error {
	return s.withTransaction(func(_ *Store, tx *sql.Tx) error {
		res, err := tx.Exec(`UPDATE peak_prediction_matches SET winner=? WHERE srv_id=? AND season=? AND round=? AND winner=0 AND closes_at<=?`,
			winner, realm, match.Season, match.Round, now)
		if err != nil {
			return err
		}
		count, err := res.RowsAffected()
		if err != nil || count == 0 {
			return err
		}
		replayID, err := addReplayTx(tx, replay)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE peak_prediction_matches SET replay_id=? WHERE srv_id=? AND season=? AND round=?`,
			replayID, realm, match.Season, match.Round); err != nil {
			return err
		}
		// The final settlement counts only a full slate of correctly picked matches.
		rows, err := tx.Query(`SELECT p.rid FROM peak_prediction_picks p JOIN peak_prediction_matches m
			ON p.srv_id=m.srv_id AND p.season=m.season AND p.round=m.round
			WHERE p.srv_id=? AND p.season=? AND p.side=m.winner
			GROUP BY p.rid HAVING count(*)=?`, realm, match.Season, PeakPredictionRounds)
		if err != nil {
			return err
		}
		defer rows.Close()
		var perfect []int64
		for rows.Next() {
			var rid int64
			if err := rows.Scan(&rid); err != nil {
				return err
			}
			perfect = append(perfect, rid)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, rid := range perfect {
			if err := recordTrialAmount(tx, rid, "peakPerfectPick", realm+"."+strconv.FormatInt(match.Season, 10), 1); err != nil {
				return err
			}
		}
		return nil
	})
}
