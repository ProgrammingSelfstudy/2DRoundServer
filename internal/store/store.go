// Package store is the SQLite persistence layer. SQL is kept portable
// (no SQLite-only features beyond INTEGER PRIMARY KEY AUTOINCREMENT) so the
// schema can move to PostgreSQL/MySQL later.
package store

import (
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

var (
	ErrNotFound = errors.New("store: not found")
	ErrConflict = errors.New("store: conflict")
)

type Store struct {
	backupMu     sync.Mutex // serialize in-process backup and retention
	skillMu      sync.Mutex
	skillVersion SkillPublication
	db           sqlStoreDB
	now          func() time.Time
	chargeLocks  [64]sync.Mutex // bounded per-Store stripes, shared by confirms and admin resets
	chatLocks    [64]sync.Mutex // serialize offline delivery per recipient

	cmdMu sync.Mutex // guards cmds, the command counts not yet written (analytics.go)
	cmds  map[cmdKey]int64
}

// LockRoleCharge serializes payment hooks and admin charge resets for a role in
// the owning admin process. The order status must be re-read after locking.
// SQL status/CAS checks remain necessary; this is not a cross-process lock.
func (s *Store) LockRoleCharge(rid int64) func() {
	mu := &s.chargeLocks[uint64(rid)%uint64(len(s.chargeLocks))]
	mu.Lock()
	return mu.Unlock
}

// Open opens (creating if needed) the database at path and applies migrations.
func Open(path string) (*Store, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		// SQLite derives sidecar permissions from the main database. Set the mode
		// before SQLite opens it and repair sidecars from older installations.
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, err
		}
		modeErr := f.Chmod(0o600)
		closeErr := f.Close()
		if err := errors.Join(modeErr, closeErr); err != nil {
			return nil, err
		}
		for _, suffix := range []string{"-wal", "-shm", "-journal"} {
			if err := os.Chmod(path+suffix, 0o600); err != nil && !os.IsNotExist(err) {
				return nil, err
			}
		}
	}
	dsn := path + "?_txlock=immediate&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	if path == ":memory:" {
		dsn = "file::memory:?cache=shared&_pragma=foreign_keys(1)"
	}
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if path == ":memory:" {
		db.SetMaxOpenConns(1)
	} else {
		db.SetMaxOpenConns(4)
	}
	s := &Store{db: db, now: time.Now}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) unix() int64 { return s.now().Unix() }

func (s *Store) migrate() error {
	if _, err := s.db.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (name TEXT PRIMARY KEY, applied_at INTEGER NOT NULL)`); err != nil {
		return err
	}
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	for _, n := range names {
		var x int
		err := s.db.QueryRow(`SELECT 1 FROM schema_migrations WHERE name=?`, n).Scan(&x)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		body, err := migrationFS.ReadFile("migrations/" + n)
		if err != nil {
			return err
		}
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		// Login, gateway and admin can start together. Only the process that
		// inserts the marker executes the SQL. A failure rolls both back.
		marker, err := tx.Exec(`INSERT INTO schema_migrations(name, applied_at) VALUES(?,?) ON CONFLICT(name) DO NOTHING`, n, s.unix())
		if err != nil {
			tx.Rollback()
			return err
		}
		claimed, err := marker.RowsAffected()
		if err == nil && claimed != 0 {
			_, err = tx.Exec(string(body))
		}
		if err != nil {
			tx.Rollback()
			return fmt.Errorf("migration %s: %w", n, err)
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func isUnique(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "UNIQUE constraint failed") || strings.Contains(err.Error(), "constraint failed: UNIQUE"))
}

func isForeignKey(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}

func wrapNoRows(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func wrapIsNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }
