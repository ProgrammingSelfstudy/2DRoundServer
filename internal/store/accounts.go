package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"strings"
)

type Account struct {
	SessionRevision int64  `json:"-"`
	ID              int64  `json:"id"`
	Platform        string `json:"platform"`
	Account         string `json:"account"`
	PasswordHash    string `json:"-"`
	OpenID          string `json:"open_id"`
	UnionID         string `json:"union_id"`
	Status          int    `json:"status"`
	BanReason       string `json:"ban_reason"`
	CreatedAt       int64  `json:"created_at"`
	LastLoginAt     int64  `json:"last_login_at"`
}

// PlatformH5 is the platform of the accounts the H5 client registers (it sends client=h5 to the login service). They live apart from the
// original client's accounts (platform "symlf"), so a rule meant for H5 players only can tell them by it.
const PlatformH5 = "symlf_h5"

const accountCols = `id,platform,account,password_hash,open_id,union_id,status,ban_reason,created_at,last_login_at,session_revision`

func scanAccount(sc interface{ Scan(...any) error }) (*Account, error) {
	a := &Account{}
	err := sc.Scan(&a.ID, &a.Platform, &a.Account, &a.PasswordHash, &a.OpenID, &a.UnionID, &a.Status, &a.BanReason, &a.CreatedAt, &a.LastLoginAt, &a.SessionRevision)
	return a, wrapNoRows(err)
}

func (s *Store) CreateAccount(platform, account, passHash, openID string) (*Account, error) {
	r, err := s.db.Exec(`INSERT INTO accounts(platform,account,password_hash,open_id,created_at) VALUES(?,?,?,?,?)`,
		platform, account, passHash, openID, s.unix())
	if isUnique(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	id, _ := r.LastInsertId()
	return s.AccountByID(id)
}

func (s *Store) AccountByID(id int64) (*Account, error) {
	return scanAccount(s.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id=?`, id))
}

func (s *Store) AccountByName(platform, account string) (*Account, error) {
	return scanAccount(s.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE platform=? AND account=?`, platform, account))
}

// FindOrCreateAccount provisions a passwordless account on first use.
func (s *Store) FindOrCreateAccount(platform, account string) (*Account, error) {
	a, err := s.AccountByName(platform, account)
	if err == nil {
		return a, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	a, err = s.CreateAccount(platform, account, "", "")
	if errors.Is(err, ErrConflict) { // lost a race
		return s.AccountByName(platform, account)
	}
	return a, err
}

func (s *Store) ListAccounts(q string, limit, offset int) ([]Account, int, error) {
	like := "%" + q + "%"
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM accounts WHERE account LIKE ?`, like).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+accountCols+` FROM accounts WHERE account LIKE ? ORDER BY id DESC LIMIT ? OFFSET ?`, like, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Account
	for rows.Next() {
		a, err := scanAccount(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *a)
	}
	return out, total, rows.Err()
}

func (s *Store) SetAccountStatus(id int64, status int, reason string) error {
	_, err := s.setAccountStatus(id, status, reason)
	return err
}

// BanAccount returns the committed revision so delayed kick requests only target older sessions.
func (s *Store) BanAccount(id int64, reason string) (int64, error) {
	return s.setAccountStatus(id, 0, reason)
}

func (s *Store) setAccountStatus(id int64, status int, reason string) (int64, error) {
	var revision int64
	err := s.withTransaction(func(_ *Store, tx *sql.Tx) error {
		err := tx.QueryRow(`UPDATE accounts SET status=?,ban_reason=?,
      session_revision=session_revision+CASE WHEN ?=0 THEN 1 ELSE 0 END
      WHERE id=? RETURNING session_revision`, status, reason, status, id).Scan(&revision)
		if err != nil {
			return wrapNoRows(err)
		}
		if status == 0 {
			_, err = tx.Exec(`DELETE FROM login_tokens WHERE account_id=?`, id)
		}
		return err
	})
	return revision, err
}

func (s *Store) TouchAccountLogin(id int64) error {
	_, err := s.db.Exec(`UPDATE accounts SET last_login_at=? WHERE id=?`, s.unix(), id)
	return err
}

// IssueToken creates a random login token valid for ttlSeconds.
func (s *Store) IssueToken(accountID int64, ttlSeconds int64) (string, error) {
	return s.issueToken(accountID, ttlSeconds, false)
}

// IssuePasswordlessToken checks eligibility in the insert so an account that
// has just set a password or been banned cannot receive a bootstrap token.
func (s *Store) IssuePasswordlessToken(accountID int64, ttlSeconds int64) (string, error) {
	return s.issueToken(accountID, ttlSeconds, true)
}

func (s *Store) issueToken(accountID int64, ttlSeconds int64, passwordless bool) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b[:])
	now := s.unix()

	query := `INSERT INTO login_tokens(token,account_id,expires_at) SELECT ?,id,? FROM accounts WHERE id=? AND status=1`
	if passwordless {
		query += ` AND password_hash=''`
	}
	r, err := s.db.Exec(query, tok, now+ttlSeconds, accountID)
	if err != nil {
		return "", err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		return "", ErrNotFound
	}
	return tok, nil
}

// AccountByToken returns the account for a valid, unexpired token.
func (s *Store) AccountByToken(token string) (*Account, error) {
	// Resolve both the token and its account revision in the same snapshot.
	a, err := scanAccount(s.db.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id=(SELECT account_id FROM login_tokens WHERE token=? AND expires_at>=?)`, token, s.unix()))
	if err != nil {
		return nil, err
	}
	return a, nil
}

func (s *Store) SetAccountPassword(id int64, hash string) error {
	_, err := s.db.Exec(`UPDATE accounts SET password_hash=? WHERE id=?`, hash, id)
	return err
}

// ClaimAccountPassword sets the first password of an active account and
// revokes its passwordless tokens. It returns the account with whichever
// password was set first so concurrent logins can verify their credentials.
func (s *Store) ClaimAccountPassword(id int64, hash string) (*Account, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	r, err := tx.Exec(`UPDATE accounts SET password_hash=? WHERE id=? AND status=1 AND password_hash=''`, hash, id)
	if err != nil {
		return nil, err
	}
	n, err := r.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n != 0 {
		if _, err := tx.Exec(`DELETE FROM login_tokens WHERE account_id=?`, id); err != nil {
			return nil, err
		}
	}
	acc, err := scanAccount(tx.QueryRow(`SELECT `+accountCols+` FROM accounts WHERE id=?`, id))
	if err != nil {
		return nil, err
	}
	return acc, tx.Commit()
}

func (s *Store) PruneLoginTokens() error {
	_, err := s.db.Exec(`DELETE FROM login_tokens WHERE expires_at < ?`, s.unix())
	return err
}

// SessionCurrent guards role selection and account reauthentication. Established
// sessions keep their normal lifetime even when the original login token expires.
func (s *Store) SessionCurrent(a *Account) (bool, error) {
	var current bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM accounts WHERE id=? AND session_revision=? AND status=1)`, a.ID, a.SessionRevision).Scan(&current)
	return current, err
}

// ActiveAccountRevisions returns only active accounts in a gateway's batch.
func (s *Store) ActiveAccountRevisions(ids []int64) (map[int64]int64, error) {
	current := make(map[int64]int64, len(ids))
	if len(ids) == 0 {
		return current, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	rows, err := s.db.Query(`SELECT id,session_revision FROM accounts WHERE status=1 AND id IN (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+")", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, rev int64
		if err := rows.Scan(&id, &rev); err != nil {
			return nil, err
		}
		current[id] = rev
	}
	return current, rows.Err()
}
