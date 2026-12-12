-- Existing checkout links must verify ownership before issuing a private page link.
ALTER TABLE pay_orders ADD COLUMN access_hash BLOB;
ALTER TABLE pay_orders ADD COLUMN access_until INTEGER NOT NULL DEFAULT 0;

-- Keep a bounded set of devices for each account, including tokens issued before this migration.
DELETE FROM login_tokens WHERE rowid IN (
 SELECT token_row FROM (SELECT rowid AS token_row, row_number() OVER (PARTITION BY account_id ORDER BY rowid DESC) AS position FROM login_tokens) WHERE position>16
);
CREATE TRIGGER login_tokens_device_limit AFTER INSERT ON login_tokens BEGIN
 DELETE FROM login_tokens WHERE rowid IN (
  SELECT rowid FROM login_tokens WHERE account_id=NEW.account_id ORDER BY rowid DESC LIMIT -1 OFFSET 16
 );
END;

CREATE TABLE pay_proof_replacements (
 id INTEGER PRIMARY KEY,
 order_no TEXT NOT NULL REFERENCES pay_orders(order_no),
 replaced_at INTEGER NOT NULL,
 old_sha256 TEXT NOT NULL,
 new_sha256 TEXT NOT NULL
);
CREATE INDEX pay_proof_replacements_order ON pay_proof_replacements(order_no,id);
