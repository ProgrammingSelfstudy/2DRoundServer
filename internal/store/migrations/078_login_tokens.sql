-- Legacy username-only tokens cannot establish ownership on upgrade.
DELETE FROM login_tokens WHERE account_id IN
  (SELECT id FROM accounts WHERE platform='symlf' OR password_hash='');
CREATE INDEX login_tokens_expiry ON login_tokens(expires_at);
CREATE INDEX login_tokens_account ON login_tokens(account_id);
