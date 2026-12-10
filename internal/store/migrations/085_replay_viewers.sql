-- A per-role read grant from a server-owned match report, independent of library publication.
CREATE TABLE replay_viewers (
    replay_id INTEGER NOT NULL REFERENCES replays(id) ON DELETE CASCADE,
    rid INTEGER NOT NULL REFERENCES roles(rid) ON DELETE CASCADE,
    PRIMARY KEY (replay_id, rid)
);
CREATE INDEX peak_predictions_replay ON peak_prediction_matches(replay_id) WHERE replay_id IS NOT NULL;
