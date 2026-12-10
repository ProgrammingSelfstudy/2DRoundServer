package store

import (
	"database/sql"
	"errors"
)

type PeakEntrant struct {
	RID        int64  `json:"rid"`
	Name       string `json:"name"`
	Rank       int64  `json:"rank"`
	Power      int64  `json:"power"`
	Score      int64  `json:"score"`
	Wins       int64  `json:"wins"`
	Matches    int64  `json:"matches"`
	Available  bool   `json:"available"`
	Lineup     string `json:"-"`
	AccountID  int64  `json:"-"`
	RoleStatus int    `json:"-"`
}

type PeakMatch struct {
	Season int64  `json:"season"`
	Winner int64  `json:"winner"`
	Replay int64  `json:"replay"`
	At     int64  `json:"at"`
	Foe    string `json:"opponent"`
}

func (s *Store) SavePeakEntrant(realm string, season, rid, power int64, lineup string) error {
	_, err := s.db.Exec(`INSERT INTO peak_entrants(srv_id,season,rid,lineup,power) VALUES(?,?,?,?,?)
		ON CONFLICT(srv_id,season,rid) DO UPDATE SET lineup=excluded.lineup,power=excluded.power`, realm, season, rid, lineup, power)
	return err
}

func (s *Store) PeakEntrant(realm string, season, rid int64) (*PeakEntrant, error) {
	var e PeakEntrant
	err := s.db.QueryRow(`SELECT e.rid,r.name,e.power,e.score,e.wins,e.matches,e.lineup,r.account_id,r.status
		FROM peak_entrants e JOIN roles r ON e.rid=r.rid WHERE e.srv_id=? AND e.season=? AND e.rid=?`,
		realm, season, rid).Scan(&e.RID, &e.Name, &e.Power, &e.Score, &e.Wins, &e.Matches, &e.Lineup, &e.AccountID, &e.RoleStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &e, err
}

func (s *Store) PeakStandings(realm string, season, rid, account int64, limit int) ([]PeakEntrant, error) {
	rows, err := s.db.Query(`SELECT e.rid,r.name,row_number() OVER (ORDER BY e.score DESC,e.wins DESC,e.rid),
		e.power,e.score,e.wins,e.matches,
		r.account_id<>? AND r.status=1 AND NOT EXISTS (
			SELECT 1 FROM peak_matches m WHERE m.srv_id=e.srv_id AND m.season=e.season
			AND m.first_rid=min(?,e.rid) AND m.second_rid=max(?,e.rid)
		)
		FROM peak_entrants e JOIN roles r ON e.rid=r.rid WHERE e.srv_id=? AND e.season=?
		ORDER BY e.score DESC,e.wins DESC,e.rid LIMIT ?`, account, rid, rid, realm, season, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ranks := make([]PeakEntrant, 0, limit)
	for rows.Next() {
		var e PeakEntrant
		if err := rows.Scan(&e.RID, &e.Name, &e.Rank, &e.Power, &e.Score, &e.Wins, &e.Matches, &e.Available); err != nil {
			return nil, err
		}
		ranks = append(ranks, e)
	}
	return ranks, rows.Err()
}

func (s *Store) PeakRank(realm string, season int64, player *PeakEntrant) (int64, error) {
	var rank int64
	err := s.db.QueryRow(`SELECT 1+count(*) FROM peak_entrants
		WHERE srv_id=? AND season=? AND (score>? OR (score=? AND (wins>? OR (wins=? AND rid<?))))`,
		realm, season, player.Score, player.Score, player.Wins, player.Wins, player.RID).Scan(&rank)
	return rank, err
}

func (s *Store) PeakMatch(realm string, season, rid, foe int64) (*PeakMatch, error) {
	var m PeakMatch
	err := s.db.QueryRow(`SELECT season,winner,coalesce(replay_id,0),created_at FROM peak_matches
		WHERE srv_id=? AND season=? AND first_rid=? AND second_rid=?`,
		realm, season, min(rid, foe), max(rid, foe)).Scan(&m.Season, &m.Winner, &m.Replay, &m.At)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return &m, err
}

func (s *Store) PeakRecent(realm string, rid int64, limit int) ([]PeakMatch, error) {
	rows, err := s.db.Query(`SELECT m.season,m.winner,coalesce(m.replay_id,0),m.created_at,coalesce(r.name,'已注销角色')
		FROM peak_matches m LEFT JOIN roles r ON r.rid=CASE WHEN m.first_rid=? THEN m.second_rid ELSE m.first_rid END
		WHERE m.srv_id=? AND (m.first_rid=? OR m.second_rid=?) ORDER BY m.created_at DESC,m.replay_id DESC LIMIT ?`,
		rid, realm, rid, rid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	matches := make([]PeakMatch, 0, limit)
	for rows.Next() {
		var m PeakMatch
		if err := rows.Scan(&m.Season, &m.Winner, &m.Replay, &m.At, &m.Foe); err != nil {
			return nil, err
		}
		matches = append(matches, m)
	}
	return matches, rows.Err()
}

// SettlePeakMatch records one match per pair. Both saved lineups must still
// match the ones used for combat, and the replay and two standings commit together.
func (s *Store) SettlePeakMatch(realm string, season, winner int64, a, b *PeakEntrant, replay Replay, stats ...[2]TrialBattleSide) (int64, error) {
	if a.RID == b.RID || (winner != a.RID && winner != b.RID) {
		return 0, ErrConflict
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	first, second := min(a.RID, b.RID), max(a.RID, b.RID)
	if _, err := tx.Exec(`INSERT INTO peak_matches(srv_id,season,first_rid,second_rid,winner,created_at) VALUES(?,?,?,?,?,?)`,
		realm, season, first, second, winner, replay.Time); err != nil {
		if isUnique(err) {
			return 0, ErrConflict
		}
		return 0, err
	}
	for _, e := range []*PeakEntrant{a, b} {
		var win, points int64 = 0, 1
		if e.RID == winner {
			win, points = 1, 3
		}
		updated, err := tx.Exec(`UPDATE peak_entrants SET matches=matches+1,wins=wins+?,score=score+?
			WHERE srv_id=? AND season=? AND rid=? AND lineup=?
			AND EXISTS (SELECT 1 FROM roles WHERE rid=? AND status=1)`,
			win, points, realm, season, e.RID, e.Lineup, e.RID)
		if err != nil {
			return 0, err
		}
		if count, err := updated.RowsAffected(); err != nil {
			return 0, err
		} else if count != 1 {
			return 0, ErrConflict
		}
	}
	winnerEntry, loserEntry := a, b
	if winner == b.RID {
		winnerEntry, loserEntry = b, a
	}
	if err := recordUnderdogWin(tx, winner, winnerEntry.Power, loserEntry.Power, replay.RoundCount); err != nil {
		return 0, err
	}
	for _, sides := range stats {
		if err := recordTrialBattle(tx, a.RID, sides[0]); err != nil {
			return 0, err
		}
		if err := recordTrialBattle(tx, b.RID, sides[1]); err != nil {
			return 0, err
		}
	}
	id, err := addReplayTx(tx, replay)
	if err != nil {
		return 0, err
	}
	if _, err := tx.Exec(`UPDATE peak_matches SET replay_id=?
		WHERE srv_id=? AND season=? AND first_rid=? AND second_rid=?`, id, realm, season, first, second); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

const completedPeakRanks = `WITH ranked AS (
	SELECT season,rid,claimed,row_number() OVER (PARTITION BY season ORDER BY score DESC,wins DESC,rid) AS place
	FROM peak_entrants WHERE srv_id=? AND season<? AND matches>0
) `

type PeakReward struct {
	Season int64 `json:"season"`
	Rank   int64 `json:"rank"`
	Gold   int64 `json:"gold"`
}

func peakRewardGold(rank int64) int64 {
	switch {
	case rank == 1:
		return 30000
	case rank <= 3:
		return 20000
	case rank <= 10:
		return 15000
	default:
		return 10000
	}
}

func (s *Store) PeakRewards(realm string, current, rid int64) ([]PeakReward, error) {
	rows, err := s.db.Query(completedPeakRanks+`SELECT season,place FROM ranked WHERE rid=? AND claimed=0 ORDER BY season DESC LIMIT 12`,
		realm, current, rid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	rewards := make([]PeakReward, 0)
	for rows.Next() {
		var p PeakReward
		if err := rows.Scan(&p.Season, &p.Rank); err != nil {
			return nil, err
		}
		p.Gold = peakRewardGold(p.Rank)
		rewards = append(rewards, p)
	}
	return rewards, rows.Err()
}

func (s *Store) ClaimPeakReward(realm string, current, season, rid int64) (PeakReward, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return PeakReward{}, err
	}
	defer tx.Rollback()
	reward := PeakReward{Season: season}
	err = tx.QueryRow(completedPeakRanks+`SELECT place,claimed FROM ranked WHERE rid=? AND season=?`,
		realm, current, rid, season).Scan(&reward.Rank, &reward.Gold)
	if errors.Is(err, sql.ErrNoRows) {
		return PeakReward{}, ErrNotFound
	}
	if err != nil {
		return PeakReward{}, err
	}
	if reward.Gold > 0 {
		return reward, nil
	}
	reward.Gold = peakRewardGold(reward.Rank)
	if _, err := tx.Exec(`UPDATE peak_entrants SET claimed=? WHERE srv_id=? AND season=? AND rid=?`, reward.Gold, realm, season, rid); err != nil {
		return PeakReward{}, err
	}
	if err := creditTx(tx, rid, map[int64]int64{1: reward.Gold}, nil); err != nil {
		return PeakReward{}, err
	}
	return reward, tx.Commit()
}

type PeakTrials struct{ Played, Top64, Top8, First int64 }

func (s *Store) PeakTrialProgress(realm string, current, rid int64) (PeakTrials, error) {
	var p PeakTrials
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM peak_entrants WHERE srv_id=? AND rid=? AND matches>0)`,
		realm, rid).Scan(&p.Played)
	if err != nil {
		return p, err
	}
	err = s.db.QueryRow(completedPeakRanks+`SELECT count(CASE WHEN place<=64 THEN 1 END),
		count(CASE WHEN place<=8 THEN 1 END),count(CASE WHEN place=1 THEN 1 END) FROM ranked WHERE rid=?`,
		realm, current, rid).Scan(&p.Top64, &p.Top8, &p.First)
	return p, err
}
