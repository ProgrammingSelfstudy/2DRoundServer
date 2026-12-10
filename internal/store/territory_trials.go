package store

type TerritoryTrialRank struct {
	RID   int64  `json:"rid"`
	Name  string `json:"name"`
	Rank  int64  `json:"rank"`
	Score int64  `json:"score"`
}

func (s *Store) SaveTerritoryTrialScore(realm string, week, rid, score, reached int64) error {
	_, err := s.db.Exec(`INSERT INTO territory_trial_scores(srv_id,week,rid,score,reached_at) VALUES(?,?,?,?,?)
		ON CONFLICT(srv_id,week,rid) DO UPDATE SET score=excluded.score,reached_at=excluded.reached_at
		WHERE excluded.score>territory_trial_scores.score`, realm, week, rid, score, reached)
	return err
}

func (s *Store) TerritoryTrialRanks(realm string, week, rid int64) ([]TerritoryTrialRank, error) {
	rows, err := s.db.Query(`WITH ranked AS (
		SELECT rid,score,row_number() OVER (ORDER BY score DESC,reached_at,rid) AS place
		FROM territory_trial_scores WHERE srv_id=? AND week=?
	) SELECT p.rid,coalesce(r.name,'已注销角色'),p.place,p.score FROM ranked p
		LEFT JOIN roles r ON r.rid=p.rid WHERE p.place<=20 OR p.rid=? ORDER BY p.place`, realm, week, rid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TerritoryTrialRank{}
	for rows.Next() {
		var rank TerritoryTrialRank
		if err := rows.Scan(&rank.RID, &rank.Name, &rank.Rank, &rank.Score); err != nil {
			return nil, err
		}
		out = append(out, rank)
	}
	return out, rows.Err()
}

func (s *Store) TerritoryTrialProgress(realm string, before, rid int64) (top10, top3 int64, err error) {
	err = s.db.QueryRow(`WITH ranked AS (
		SELECT rid,row_number() OVER (PARTITION BY week ORDER BY score DESC,reached_at,rid) AS place
		FROM territory_trial_scores WHERE srv_id=? AND week<?
	) SELECT count(*) FILTER (WHERE place<=10), count(*) FILTER (WHERE place<=3)
		FROM ranked WHERE rid=?`, realm, before, rid).Scan(&top10, &top3)
	return
}
