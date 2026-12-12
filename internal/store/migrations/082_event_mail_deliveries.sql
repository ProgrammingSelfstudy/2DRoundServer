CREATE TABLE event_mail_deliveries (
    srv_id TEXT NOT NULL,
    event TEXT NOT NULL,
    season INTEGER NOT NULL,
    rid INTEGER NOT NULL,
    award TEXT NOT NULL,
    PRIMARY KEY (srv_id, event, season, rid, award)
);

CREATE TABLE event_settlements (
    srv_id TEXT NOT NULL,
    event TEXT NOT NULL,
    season INTEGER NOT NULL,
    PRIMARY KEY (srv_id, event, season)
);
