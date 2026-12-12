package store

import (
	"database/sql"
	"errors"
)

// sqlStoreDB is implemented by the pool and a transaction-scoped Store.
type sqlStoreDB interface {
	Exec(string, ...any) (sql.Result, error)
	Query(string, ...any) (*sql.Rows, error)
	QueryRow(string, ...any) *sql.Row
	Begin() (*sql.Tx, error)
	Close() error
}
type transactionDB struct{ *sql.Tx }

func (d *transactionDB) Begin() (*sql.Tx, error) {
	return nil, errors.New("store: nested transaction is unsupported")
}
func (d *transactionDB) Close() error {
	return errors.New("store: cannot close transaction-scoped store")
}

// AdminTransaction runs existing settlement persistence, mail and audit against
// one transaction. It never replaces the live Store's DB or copies its mutexes.
// The caller must already hold the owning gameplay service lock; scoped must not
// escape fn, start a goroutine or perform unrelated nested transaction operations.
func (s *Store) AdminTransaction(fn func(scoped *Store) error) error {
	return s.Transaction(fn)
}

// Transaction commits related gameplay or administration writes together. Operations
// composed inside an existing transaction use a savepoint, so callers can handle
// a rejected operation without committing any of its partial balance changes.
func (s *Store) Transaction(fn func(*Store) error) error {
	return s.withTransaction(func(scoped *Store, _ *sql.Tx) error { return fn(scoped) })
}

func (s *Store) withTransaction(fn func(scoped *Store, tx *sql.Tx) error) error {
	if scoped, ok := s.db.(*transactionDB); ok {
		if _, err := scoped.Exec("SAVEPOINT store_operation"); err != nil {
			return err
		}
		if err := fn(s, scoped.Tx); err != nil {
			_, rollbackErr := scoped.Exec("ROLLBACK TO store_operation")
			_, releaseErr := scoped.Exec("RELEASE store_operation")
			if rollbackErr != nil || releaseErr != nil {
				return errors.Join(err, rollbackErr, releaseErr)
			}
			return err
		}
		_, err := scoped.Exec("RELEASE store_operation")
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	scoped := &Store{db: &transactionDB{tx}, now: s.now}
	if err = fn(scoped, tx); err != nil {
		return err
	}
	return tx.Commit()
}
