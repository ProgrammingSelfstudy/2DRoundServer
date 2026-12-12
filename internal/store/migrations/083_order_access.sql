-- Existing checkout links must verify ownership before issuing a private page link.
ALTER TABLE pay_orders ADD COLUMN access_hash BLOB;
ALTER TABLE pay_orders ADD COLUMN access_until INTEGER NOT NULL DEFAULT 0;

CREATE TABLE pay_proof_replacements (
 id INTEGER PRIMARY KEY,
 order_no TEXT NOT NULL REFERENCES pay_orders(order_no),
 replaced_at INTEGER NOT NULL,
 old_sha256 TEXT NOT NULL,
 new_sha256 TEXT NOT NULL
);
CREATE INDEX pay_proof_replacements_order ON pay_proof_replacements(order_no,id);
