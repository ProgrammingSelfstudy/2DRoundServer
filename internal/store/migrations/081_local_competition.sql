CREATE TABLE peer_market_listings (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    srv_id TEXT NOT NULL,
    seller INTEGER NOT NULL REFERENCES roles(rid) ON DELETE CASCADE,
    item_id INTEGER NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    remaining INTEGER NOT NULL CHECK (remaining >= 0 AND remaining <= quantity),
    price INTEGER NOT NULL CHECK (price > 0),
    status INTEGER NOT NULL CHECK (status IN (1, 2, 3)),
    created_at INTEGER NOT NULL
);
CREATE INDEX peer_market_book ON peer_market_listings(srv_id, status, id DESC);
CREATE INDEX peer_market_seller ON peer_market_listings(seller, status, id DESC);

CREATE TABLE peer_market_requests (
    rid INTEGER NOT NULL REFERENCES roles(rid) ON DELETE CASCADE,
    request_id TEXT NOT NULL,
    action INTEGER NOT NULL,
    subject INTEGER NOT NULL,
    quantity INTEGER NOT NULL,
    price INTEGER NOT NULL,
    listing_id INTEGER NOT NULL,
    PRIMARY KEY (rid, request_id)
);

CREATE TABLE peak_entrants (
    srv_id TEXT NOT NULL,
    season INTEGER NOT NULL,
    rid INTEGER NOT NULL REFERENCES roles(rid) ON DELETE CASCADE,
    lineup TEXT NOT NULL,
    power INTEGER NOT NULL,
    score INTEGER NOT NULL DEFAULT 0,
    wins INTEGER NOT NULL DEFAULT 0,
    matches INTEGER NOT NULL DEFAULT 0,
    claimed INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (srv_id, season, rid)
);
CREATE INDEX peak_standings ON peak_entrants(srv_id, season, score DESC, wins DESC, rid);
CREATE INDEX peak_history ON peak_entrants(rid, srv_id, season DESC);

CREATE TABLE peak_matches (
    srv_id TEXT NOT NULL,
    season INTEGER NOT NULL,
    first_rid INTEGER NOT NULL,
    second_rid INTEGER NOT NULL,
    winner INTEGER NOT NULL,
    replay_id INTEGER REFERENCES replays(id) ON DELETE SET NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (srv_id, season, first_rid, second_rid),
    CHECK (first_rid < second_rid)
);
CREATE INDEX peak_matches_first ON peak_matches(srv_id, first_rid, created_at DESC);
CREATE INDEX peak_matches_second ON peak_matches(srv_id, second_rid, created_at DESC);
