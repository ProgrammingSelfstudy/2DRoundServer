package store

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const (
	PayWaiting   = 0
	PayDone      = 1
	PayCancelled = 2
)

// PayOrder is a top-up a player asked for.
type PayOrder struct {
	ID          int64  `json:"id"`
	OrderNo     string `json:"order_no"`
	RID         int64  `json:"rid"`
	SrvID       string `json:"srv_id"`
	ChargeID    int64  `json:"charge_id"`
	AmountCents int64  `json:"amount_cents"`
	Status      int    `json:"status"`
	CreatedAt   int64  `json:"created_at"`
	PaidAt      int64  `json:"paid_at"`
	Operator    string `json:"operator"`
	Note        string `json:"note"`
	ProofAt     int64  `json:"proof_at"`
	OfferID     int64  `json:"offer_id,omitempty"`
}

const payCols = `id,order_no,rid,srv_id,charge_id,amount_cents,status,created_at,paid_at,operator,note,proof_at,offer_id`

func scanPay(sc interface{ Scan(...any) error }) (*PayOrder, error) {
	var o PayOrder
	err := sc.Scan(&o.ID, &o.OrderNo, &o.RID, &o.SrvID, &o.ChargeID, &o.AmountCents, &o.Status, &o.CreatedAt, &o.PaidAt, &o.Operator, &o.Note, &o.ProofAt, &o.OfferID)
	return &o, wrapNoRows(err)
}

var ErrPendingOrderLimit = errors.New("too many orders wait for payment")

// CreatePayOrder opens an order without applying a pending quota (e.g. an immediate debit).
func (s *Store) CreatePayOrder(o PayOrder) (*PayOrder, error) {
	return s.CreatePayOrderWithLimit(o, 0)
}

// CreatePayOrderWithLimit checks the pending quota and reserves its slot in the same write.
func (s *Store) CreatePayOrderWithLimit(o PayOrder, limit int) (*PayOrder, error) {
	o.CreatedAt = s.unix()
	res, err := s.db.Exec(`INSERT INTO pay_orders(order_no,rid,srv_id,charge_id,amount_cents,status,created_at,offer_id)
		SELECT ?,?,?,?,?,0,?,? WHERE ?=0 OR (SELECT COUNT(*) FROM pay_orders WHERE rid=? AND status=0) < ?`,
		o.OrderNo, o.RID, o.SrvID, o.ChargeID, o.AmountCents, o.CreatedAt, o.OfferID, limit, o.RID, limit)
	if isUnique(err) {
		return nil, ErrConflict
	}
	if err != nil {
		return nil, err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if count == 0 {
		return nil, ErrPendingOrderLimit
	}
	o.ID, err = res.LastInsertId()
	o.Status = PayWaiting
	return &o, err
}

const orderAccessTTL = 24 * 60 * 60

// RenewOrderAccess issues a new capability after the owner has independently authenticated.
func (s *Store) RenewOrderAccess(no string, owner int64) (string, error) {
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(secret[:])
	digest := sha256.Sum256([]byte(token))
	result, err := s.db.Exec(`UPDATE pay_orders SET access_hash=?, access_until=? WHERE order_no=?
 AND EXISTS (SELECT 1 FROM roles r JOIN accounts a ON a.id=r.account_id WHERE r.rid=pay_orders.rid AND a.id=? AND a.status=1 AND r.status=1)`, digest[:], s.unix()+orderAccessTTL, no, owner)
	if err != nil {
		return "", err
	}
	if n, err := result.RowsAffected(); err != nil {
		return "", err
	} else if n != 1 {
		return "", ErrNotFound
	}
	return token, nil
}

// ProofOrderNumber derives the upstream order number from the original checkout grant.
func ProofOrderNumber(grant string) string {
	digest := sha256.Sum256([]byte(grant))
	return "P" + base64.RawURLEncoding.EncodeToString(digest[:])
}

func (s *Store) OrderAccess(no, token string) (*PayOrder, error) {
	if no == "" || token == "" || len(token) > 128 {
		return nil, ErrNotFound
	}
	digest := sha256.Sum256([]byte(token))
	// Orders created by the upstream checkout encode the SHA-256 digest in their
	// order number. A recovered order uses its replacement hash exclusively.
	legacyNo := ""
	if len(token) == 43 {
		legacyNo = ProofOrderNumber(token)
	}
	now := s.unix()
	return scanPay(s.db.QueryRow(`SELECT `+payCols+` FROM pay_orders WHERE order_no=?
 AND ((access_hash=? AND access_until>?) OR (access_hash IS NULL AND order_no=? AND created_at>?))
 AND EXISTS (SELECT 1 FROM roles r JOIN accounts a ON a.id=r.account_id WHERE r.rid=pay_orders.rid AND a.status=1 AND r.status=1)`, no, digest[:], now, legacyNo, now-orderAccessTTL))
}

func (s *Store) PayOfferStatus(rid, offerID int64) (int, error) {
	var status int
	err := s.db.QueryRow(`SELECT status FROM pay_orders WHERE rid=? AND offer_id=? AND offer_id<>0 AND status IN (0,1)`, rid, offerID).Scan(&status)
	return status, wrapNoRows(err)
}

func (s *Store) AssignPayOffer(no string, offerID int64) error {
	res, err := s.db.Exec(`UPDATE pay_orders SET offer_id=? WHERE order_no=? AND status=0 AND offer_id=0`, offerID, no)
	if isUnique(err) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	if count, _ := res.RowsAffected(); count == 0 {
		return ErrConflict
	}
	return nil
}

func (s *Store) PayOrderByNo(no string) (*PayOrder, error) {
	return scanPay(s.db.QueryRow(`SELECT `+payCols+` FROM pay_orders WHERE order_no=?`, no))
}

// PayOrders lists orders newest first; status -1 = all.
func (s *Store) PayOrders(status, limit int) ([]PayOrder, error) {
	var args []any
	where := ""
	if status >= 0 {
		where = ` WHERE status=?`
		args = append(args, status)
	}
	return s.payOrders(where, args, limit, 0)
}

// RolePayOrders shares the existing pay scanner/query, filtering before paging
// so another role's recent orders cannot hide this role's older orders.
func (s *Store) RolePayOrders(rid int64, limit, offset int) ([]PayOrder, int, error) {
	var total int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pay_orders WHERE rid=?`, rid).Scan(&total); err != nil {
		return nil, 0, err
	}
	items, err := s.payOrders(` WHERE rid=?`, []any{rid}, limit, offset)
	return items, total, err
}

func (s *Store) payOrders(where string, args []any, limit, offset int) ([]PayOrder, error) {
	q := `SELECT ` + payCols + ` FROM pay_orders` + where + ` ORDER BY id DESC LIMIT ? OFFSET ?`
	args = append(args, limit, offset)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PayOrder
	for rows.Next() {
		o, err := scanPay(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *o)
	}
	return out, rows.Err()
}

// PendingPayOrders counts a role's orders that wait for payment.
func (s *Store) PendingPayOrders(rid int64) (n int64, err error) {
	err = s.db.QueryRow(`SELECT COUNT(*) FROM pay_orders WHERE rid=? AND status=0`, rid).Scan(&n)
	return
}

// CancelPayOrder closes a waiting order; ErrConflict when it is not waiting any more.
func (s *Store) CancelPayOrder(no, operator, note string) error {
	res, err := s.db.Exec(`UPDATE pay_orders SET status=2,operator=?,note=? WHERE order_no=? AND status=0`, operator, note, no)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrConflict
	}
	return nil
}

// RoleCharge is what a role has paid.
type RoleCharge struct {
	RID        int64            `json:"rid"`
	TotalCents int64            `json:"total_cents"`
	VIPExp     int64            `json:"vip_exp"`
	Bought     map[string]int64 `json:"bought"` // charge id -> how often
	FirstAt    int64            `json:"first_at"`
	LastAt     int64            `json:"last_at"`
}

func (s *Store) RoleCharge(rid int64) (*RoleCharge, error) {
	c := &RoleCharge{RID: rid, Bought: map[string]int64{}}
	var bought string
	err := s.db.QueryRow(`SELECT total_cents,vip_exp,bought,first_at,last_at FROM role_charge WHERE rid=?`, rid).Scan(&c.TotalCents, &c.VIPExp, &bought, &c.FirstAt, &c.LastAt)
	if errors.Is(err, sql.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(bought), &c.Bought); err != nil {
		return nil, err
	}
	if c.Bought == nil {
		c.Bought = map[string]int64{}
	}
	return c, nil
}

// ConfirmPayOrder marks a waiting order paid, credits what it delivers and adds it to the role's totals, in one
// transaction. ErrConflict, changing nothing, when the order is not waiting (it was confirmed or cancelled already).
func (s *Store) ConfirmPayOrder(no, operator, note string, vipExp int64, gainAssets, gainItems map[int64]int64) (*PayOrder, error) {
	if scoped, ok := s.db.(*transactionDB); ok {
		return s.confirmPayOrder(scoped.Tx, no, operator, note, vipExp, gainAssets, gainItems)
	}
	var order *PayOrder
	err := s.withTransaction(func(scoped *Store, tx *sql.Tx) error {
		var err error
		order, err = scoped.confirmPayOrder(tx, no, operator, note, vipExp, gainAssets, gainItems)
		return err
	})
	if err != nil {
		return nil, err
	}
	return order, nil
}

func (s *Store) confirmPayOrder(tx *sql.Tx, no, operator, note string, vipExp int64, gainAssets, gainItems map[int64]int64) (*PayOrder, error) {
	o, err := scanPay(tx.QueryRow(`SELECT `+payCols+` FROM pay_orders WHERE order_no=?`, no))
	if err != nil {
		return nil, err
	}
	now := s.unix()
	res, err := tx.Exec(`UPDATE pay_orders SET status=1,paid_at=?,operator=?,note=? WHERE order_no=? AND status=0`, now, operator, note, no)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrConflict
	}
	if err := creditTx(tx, o.RID, gainAssets, gainItems); err != nil {
		return nil, err
	}
	if o.AmountCents > 0 && gainAssets[3] > 0 {
		if err := addTrialProgress(tx, o.RID, "paidDiamonds", gainAssets[3]); err != nil {
			return nil, err
		}
	}
	c := &RoleCharge{Bought: map[string]int64{}}
	var bought string
	switch err := tx.QueryRow(`SELECT total_cents,vip_exp,bought,first_at FROM role_charge WHERE rid=?`, o.RID).Scan(&c.TotalCents, &c.VIPExp, &bought, &c.FirstAt); {
	case errors.Is(err, sql.ErrNoRows):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal([]byte(bought), &c.Bought); err != nil {
			return nil, err
		}
	}
	if c.FirstAt == 0 {
		c.FirstAt = now
	}
	c.TotalCents += o.AmountCents
	c.VIPExp += vipExp
	c.Bought[itoa(o.ChargeID)]++
	b, _ := json.Marshal(c.Bought)
	if _, err := tx.Exec(`INSERT INTO role_charge(rid,total_cents,vip_exp,bought,first_at,last_at) VALUES(?,?,?,?,?,?)
		ON CONFLICT(rid) DO UPDATE SET total_cents=excluded.total_cents,vip_exp=excluded.vip_exp,bought=excluded.bought,first_at=excluded.first_at,last_at=excluded.last_at`,
		o.RID, c.TotalCents, c.VIPExp, string(b), c.FirstAt, now); err != nil {
		return nil, err
	}
	o.Status, o.PaidAt, o.Operator, o.Note = PayDone, now, operator, note
	return o, nil
}

// PayConfig reads the payment page settings.
func (s *Store) PayConfig() (map[string]string, error) {
	rows, err := s.db.Query(`SELECT key,value FROM pay_config`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return nil, err
		}
		out[k] = v
	}
	return out, rows.Err()
}

// SetPayConfig writes one setting; an empty value removes it.
func (s *Store) SetPayConfig(key, value string) error {
	if value == "" {
		_, err := s.db.Exec(`DELETE FROM pay_config WHERE key=?`, key)
		return err
	}
	_, err := s.db.Exec(`INSERT INTO pay_config(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, value)
	return err
}

func itoa(n int64) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// PayProofAccess contains the order grant or the independently authenticated owner's ID.
type PayProofAccess struct {
	Grant   string
	OwnerID int64
}

// SetPayProof authorizes the order and records a waiting order's screenshot in one transaction.
func (s *Store) SetPayProof(no string, auth PayProofAccess, mime string, data []byte) error {
	return s.AdminTransaction(func(tx *Store) error {
		var o *PayOrder
		var err error
		if auth.Grant != "" {
			o, err = tx.OrderAccess(no, auth.Grant)
		} else {
			o, err = scanPay(tx.db.QueryRow(`SELECT `+payCols+` FROM pay_orders WHERE order_no=?
 AND EXISTS (SELECT 1 FROM roles r JOIN accounts a ON a.id=r.account_id
 WHERE r.rid=pay_orders.rid AND a.id=? AND a.status=1 AND r.status=1)`, no, auth.OwnerID))
		}
		if errors.Is(err, ErrNotFound) {
			return ErrPaymentAuthorization
		}
		if err != nil {
			return err
		}
		if o.Status != PayWaiting {
			return ErrConflict
		}
		if o.ProofAt != 0 {
			var old []byte
			if err := tx.db.QueryRow(`SELECT data FROM pay_proofs WHERE order_no=?`, no).Scan(&old); err != nil {
				return err
			}
			before, after := sha256.Sum256(old), sha256.Sum256(data)
			if before != after {
				if _, err := tx.db.Exec(`INSERT INTO pay_proof_replacements(order_no,replaced_at,old_sha256,new_sha256) VALUES(?,?,?,?)`, no, s.unix(), hex.EncodeToString(before[:]), hex.EncodeToString(after[:])); err != nil {
					return err
				}
				if _, err := tx.db.Exec(`DELETE FROM pay_proof_replacements WHERE id IN (SELECT id FROM pay_proof_replacements WHERE order_no=? ORDER BY id DESC LIMIT -1 OFFSET 8)`, no); err != nil {
					return err
				}
			}
		}
		if _, err = tx.db.Exec(`INSERT INTO pay_proofs(order_no,mime,data) VALUES(?,?,?) ON CONFLICT(order_no) DO UPDATE SET mime=excluded.mime,data=excluded.data`, no, mime, data); err != nil {
			return err
		}
		_, err = tx.db.Exec(`UPDATE pay_orders SET proof_at=? WHERE order_no=?`, s.unix(), no)
		return err
	})
}

// PayProof returns the screenshot of an order; ErrNotFound when none was uploaded.
func (s *Store) PayProof(no string) (mime string, data []byte, err error) {
	err = s.db.QueryRow(`SELECT mime,data FROM pay_proofs WHERE order_no=?`, no).Scan(&mime, &data)
	return mime, data, wrapNoRows(err)
}

type PayProofReplacement struct {
	ReplacedAt int64  `json:"replaced_at"`
	OldSHA256  string `json:"old_sha256"`
	NewSHA256  string `json:"new_sha256"`
}

func (s *Store) PayProofReplacements(no string) ([]PayProofReplacement, error) {
	rows, err := s.db.Query(`SELECT replaced_at,old_sha256,new_sha256 FROM pay_proof_replacements WHERE order_no=? ORDER BY id DESC LIMIT 8`, no)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	history := make([]PayProofReplacement, 0)
	for rows.Next() {
		var item PayProofReplacement
		if err := rows.Scan(&item.ReplacedAt, &item.OldSHA256, &item.NewSHA256); err != nil {
			return nil, err
		}
		history = append(history, item)
	}
	return history, rows.Err()
}
