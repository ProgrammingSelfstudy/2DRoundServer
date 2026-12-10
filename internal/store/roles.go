package store

import (
	"errors"
	"fmt"
)

type Role struct {
	RID         int64  `json:"rid"`
	AccountID   int64  `json:"account_id"`
	SrvID       string `json:"srv_id"`
	Name        string `json:"name"`
	Lev         int    `json:"lev"`
	Sex         int    `json:"sex"`
	Career      int    `json:"career"`
	FaceID      int    `json:"face_id"`
	Status      int    `json:"status"` // 1 normal, 0 banned
	CreatedAt   int64  `json:"created_at"`
	LastLoginAt int64  `json:"last_login_at"`
	Renamed     int    `json:"renamed"` // 1 once 10343 has been used
	// LastLogoutAt is when the role last disconnected (0 = never, or still online).
	LastLogoutAt int64 `json:"last_logout_at"`
	// VIPLev is the VIP level, 0 = none. Nothing raises it but the admin page.
	VIPLev int `json:"vip_lev"`
}

const roleCols = `rid,account_id,srv_id,name,lev,sex,career,face_id,status,created_at,last_login_at,renamed,last_logout_at,vip_lev`
const renameRoleSQL = `UPDATE roles SET name=?, sex=CASE WHEN renamed=0 THEN ? ELSE sex END, renamed=1 WHERE rid=?`

var (
	ErrRoleNameTaken = errors.New("store: role name taken")
	ErrRenameChanged = errors.New("store: role rename state changed")
)

// DefaultFaceID is the face (avatar) of a role that never chose one. The original
// server gives a new role the first hero's bid, 10401 (the 10301 of a new role in
// capture original-2026-10-22), and the client shows the head of that hero; with
// face_id 0 it draws an empty circle in chat, the friend list and the rankings.
// Only the male starter's number was seen; no female role was captured.
const DefaultFaceID = 10401

// SetRoleFace sets the face (head) the role shows.
func (s *Store) SetRoleFace(rid int64, face int) error {
	_, err := s.db.Exec(`UPDATE roles SET face_id=? WHERE rid=?`, face, rid)
	return err
}

// faceOrDefault is what is sent for a stored face_id.
func faceOrDefault(face int) int {
	if face == 0 {
		return DefaultFaceID
	}
	return face
}

func scanRole(sc interface{ Scan(...any) error }) (*Role, error) {
	var r Role
	err := sc.Scan(&r.RID, &r.AccountID, &r.SrvID, &r.Name, &r.Lev, &r.Sex, &r.Career, &r.FaceID, &r.Status, &r.CreatedAt, &r.LastLoginAt, &r.Renamed, &r.LastLogoutAt, &r.VIPLev)
	r.FaceID = faceOrDefault(r.FaceID)
	return &r, wrapNoRows(err)
}

// CreateRole returns ErrConflict when the name is already used on that server.
func (s *Store) CreateRole(accountID int64, srvID, name string, sex, career, faceID int) (*Role, error) {
	res, err := s.db.Exec(`INSERT INTO roles(account_id,srv_id,name,sex,career,face_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		accountID, srvID, name, sex, career, faceID, s.unix())
	if isUnique(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.RoleByID(id)
}

func (s *Store) RoleByID(rid int64) (*Role, error) {
	return scanRole(s.db.QueryRow(`SELECT `+roleCols+` FROM roles WHERE rid=?`, rid))
}

func (s *Store) RolesByAccount(accountID int64, srvID string) ([]Role, error) {
	rows, err := s.db.Query(`SELECT `+roleCols+` FROM roles WHERE account_id=? AND srv_id=? ORDER BY rid`, accountID, srvID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		r, err := scanRole(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// RenameRole sets a new name and, on the first rename only, the sex (the client
// tells the player the sex cannot be changed afterwards). It returns ErrConflict
// when the name is taken on that server and ErrNotFound for an unknown role.
func (s *Store) RenameRole(rid int64, name string, sex int) (*Role, error) {
	res, err := s.db.Exec(renameRoleSQL, name, sex, rid)
	if isUnique(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrNotFound
	}
	return s.RoleByID(rid)
}

// RenameRoleWithCost uses the observed rename state and commits the name and payment together.
// ErrConflict means the balance was insufficient. A duplicate name or stale request spends nothing.
func (s *Store) RenameRoleWithCost(rid int64, name string, sex, renamed int, cost map[int64]int64) (*Role, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.Exec(renameRoleSQL+` AND renamed=? AND (renamed=0 OR name<>?)`, name, sex, rid, renamed, name)
	if isUnique(err) {
		return nil, ErrRoleNameTaken
	}
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrRenameChanged
	}
	if len(cost) > 0 {
		if err := spendTx(tx, rid, cost, nil); err != nil {
			return nil, err
		}
	}
	role, err := scanRole(tx.QueryRow(`SELECT `+roleCols+` FROM roles WHERE rid=?`, rid))
	if err != nil {
		return nil, err
	}
	return role, tx.Commit()
}

func (s *Store) TouchRoleLogin(rid int64) error {
	_, err := s.db.Exec(`UPDATE roles SET last_login_at=? WHERE rid=?`, s.unix(), rid)
	return err
}

func (s *Store) TouchRoleLogout(rid int64) error {
	_, err := s.db.Exec(`UPDATE roles SET last_logout_at=? WHERE rid=?`, s.unix(), rid)
	return err
}

// SetRoleLevel sets a role's level (the caller checks the range). ErrNotFound for an unknown role.
func (s *Store) SetRoleLevel(rid int64, lev int) error {
	r, err := s.db.Exec(`UPDATE roles SET lev=? WHERE rid=?`, lev, rid)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetRoleVIP sets a role's VIP level (the caller checks the range). ErrNotFound for an unknown role.
// SetRoleCreatedAt moves the creation time of a role; the tests of gifts that go by the age of a role use it.
func (s *Store) SetRoleCreatedAt(rid, at int64) error {
	_, err := s.db.Exec(`UPDATE roles SET created_at=? WHERE rid=?`, at, rid)
	return err
}

func (s *Store) SetRoleVIP(rid int64, vip int) error {
	r, err := s.db.Exec(`UPDATE roles SET vip_lev=? WHERE rid=?`, vip, rid)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetRoleStatus(rid int64, status int) error {
	r, err := s.db.Exec(`UPDATE roles SET status=? WHERE rid=?`, status, rid)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListRoles(q string, limit, offset int) ([]Role, int, error) {
	like := "%" + q + "%"
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM roles WHERE name LIKE ?`, like).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(`SELECT `+roleCols+` FROM roles WHERE name LIKE ? ORDER BY rid DESC LIMIT ? OFFSET ?`, like, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []Role
	for rows.Next() {
		r, err := scanRole(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *r)
	}
	return out, total, rows.Err()
}

// CreateRoleAutoName creates a role whose name is prefix+rid, for clients that
// create the role first and ask the player for a name afterwards. The row is
// inserted under a temporary unique name and renamed in the same transaction.
func (s *Store) CreateRoleAutoName(accountID int64, srvID, prefix string, sex, career, faceID int) (*Role, error) {
	return s.createRoleAutoName(accountID, srvID, prefix, sex, career, faceID, false)
}

func (s *Store) CreateOnboardingRole(accountID int64, srvID, prefix string, sex, career, faceID int) (*Role, error) {
	return s.createRoleAutoName(accountID, srvID, prefix, sex, career, faceID, true)
}

func (s *Store) createRoleAutoName(accountID int64, srvID, prefix string, sex, career, faceID int, onboarding bool) (*Role, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	tmp := fmt.Sprintf("\x00tmp-%d-%d", accountID, s.now().UnixNano())
	res, err := tx.Exec(`INSERT INTO roles(account_id,srv_id,name,sex,career,face_id,created_at) VALUES(?,?,?,?,?,?,?)`,
		accountID, srvID, tmp, sex, career, faceID, s.unix())
	if err != nil {
		return nil, err
	}
	rid, _ := res.LastInsertId()
	name := fmt.Sprintf("%s%d", prefix, rid)
	for i := 0; ; i++ { // a player may already have taken this exact name
		cand := name
		if i > 0 {
			cand = fmt.Sprintf("%s_%d", name, i)
		}
		if _, err = tx.Exec(`UPDATE roles SET name=? WHERE rid=?`, cand, rid); err == nil {
			break
		}
		if !isUnique(err) || i > 20 {
			return nil, err
		}
	}
	if onboarding {
		if _, err := tx.Exec(`INSERT INTO role_onboarding(rid,phase) VALUES(?,?)`, rid, OnboardingBlack); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return s.RoleByID(rid)
}

// MarkStaleSessionsOffline sets the logout time of the realm's roles that logged in
// after its last recorded logout: those are sessions that ended without the gateway
// seeing it (it was killed or crashed). Their real end is not known; now is the
// latest it can have been. It returns how many roles were fixed.
func (s *Store) MarkStaleSessionsOffline(realm string) (int64, error) {
	res, err := s.db.Exec(`UPDATE roles SET last_logout_at=? WHERE srv_id=? AND last_login_at > last_logout_at`, s.unix(), realm)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
