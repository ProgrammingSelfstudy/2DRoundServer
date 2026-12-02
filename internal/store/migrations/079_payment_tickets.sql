CREATE TABLE payment_tickets (
 ticket TEXT PRIMARY KEY,
 account_id INTEGER NOT NULL REFERENCES accounts(id),
 rid INTEGER NOT NULL REFERENCES roles(rid),
 product INTEGER NOT NULL,
 money INTEGER NOT NULL,
 expires_at INTEGER NOT NULL
);
CREATE INDEX payment_tickets_expiry ON payment_tickets(expires_at);
CREATE INDEX payment_tickets_owner ON payment_tickets(account_id);
CREATE INDEX pay_orders_pending_role ON pay_orders(rid) WHERE status=0;
