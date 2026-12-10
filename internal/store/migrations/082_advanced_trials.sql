CREATE TABLE territory_trial_scores (
    srv_id TEXT NOT NULL,
    week INTEGER NOT NULL,
    rid INTEGER NOT NULL,
    score INTEGER NOT NULL CHECK (score > 0),
    reached_at INTEGER NOT NULL,
    PRIMARY KEY (srv_id, week, rid)
);
CREATE INDEX territory_trial_order ON territory_trial_scores(srv_id, week, score DESC, reached_at, rid);

-- Only the current week's legacy data is complete enough to seed the standings.
INSERT INTO territory_trial_scores(srv_id,week,rid,score,reached_at)
SELECT r.srv_id, json_extract(m.data,'$.TrialWeek'), m.rid, sum(c.value), unixepoch()
FROM module_state m JOIN roles r ON r.rid=m.rid, json_each(m.data,'$.TrialCleared') c
WHERE m.module='element' AND c.type='integer' AND c.value BETWEEN 1 AND 12
AND json_extract(m.data,'$.TrialWeek')=CAST(strftime('%Y%m%d','now','+8 hours',
    '-' || ((CAST(strftime('%w','now','+8 hours') AS INTEGER)+6)%7) || ' days') AS INTEGER)
GROUP BY r.srv_id, m.rid;

CREATE TABLE peak_prediction_matches (
    srv_id TEXT NOT NULL,
    season INTEGER NOT NULL,
    round INTEGER NOT NULL CHECK (round BETWEEN 1 AND 14),
    closes_at INTEGER NOT NULL,
    a_rid INTEGER NOT NULL,
    a_name TEXT NOT NULL,
    a_power INTEGER NOT NULL,
    a_lineup TEXT NOT NULL,
    b_rid INTEGER NOT NULL,
    b_name TEXT NOT NULL,
    b_power INTEGER NOT NULL,
    b_lineup TEXT NOT NULL,
    winner INTEGER NOT NULL DEFAULT 0 CHECK (winner IN (0, 1, 2)),
    replay_id INTEGER REFERENCES replays(id) ON DELETE SET NULL,
    PRIMARY KEY (srv_id, season, round),
    CHECK (a_rid <> b_rid)
);
CREATE INDEX peak_predictions_due ON peak_prediction_matches(srv_id, closes_at) WHERE winner=0;

CREATE TABLE peak_prediction_picks (
    srv_id TEXT NOT NULL,
    season INTEGER NOT NULL,
    round INTEGER NOT NULL,
    rid INTEGER NOT NULL REFERENCES roles(rid) ON DELETE CASCADE,
    side INTEGER NOT NULL CHECK (side IN (1, 2)),
    PRIMARY KEY (srv_id, season, round, rid),
    FOREIGN KEY (srv_id, season, round) REFERENCES peak_prediction_matches(srv_id, season, round)
);
CREATE INDEX peak_prediction_role ON peak_prediction_picks(rid, season DESC);
