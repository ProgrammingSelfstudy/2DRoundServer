package store

import (
	"crypto/rand"
	"errors"
)

var ErrPaymentAuthorization = errors.New("payment authorization invalid or expired")

func (s *Store) IssuePaymentTicket(account, rid, product, money int64) (string, error) {
	token := rand.Text()
	now := s.unix()
	err := s.AdminTransaction(func(tx *Store) error {
		if _, err := tx.db.Exec(`DELETE FROM payment_tickets WHERE expires_at<=?`, now); err != nil {
			return err
		}
		result, err := tx.db.Exec(`INSERT INTO payment_tickets(ticket,account_id,rid,product,money,expires_at)
			SELECT ?,a.id,r.rid,?,?,? FROM accounts a JOIN roles r ON r.account_id=a.id
			WHERE r.rid=? AND a.id=? AND a.status=1 AND r.status=1
			AND (SELECT COUNT(*) FROM payment_tickets WHERE account_id=a.id)<16`, token, product, money, now+120, rid, account)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil {
			return err
		} else if n != 1 {
			return ErrPaymentAuthorization
		}
		return nil
	})
	return token, err
}

const validPaymentTicket = `ticket=? AND rid=? AND product=? AND money=? AND expires_at>?
	AND EXISTS (SELECT 1 FROM roles r JOIN accounts a ON a.id=r.account_id WHERE r.rid=payment_tickets.rid AND a.id=payment_tickets.account_id AND a.status=1 AND r.status=1)`

// CheckPaymentTicket rejects invalid requests before the gateway online-status lookup.
func (s *Store) CheckPaymentTicket(token string, rid, product, money int64) error {
	var found bool
	err := s.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM payment_tickets WHERE `+validPaymentTicket+`)`, token, rid, product, money, s.unix()).Scan(&found)
	if err == nil && !found {
		return ErrPaymentAuthorization
	}
	return err
}

func (s *Store) ConsumePaymentTicket(token string, rid, product, money int64) error {
	result, err := s.db.Exec(`DELETE FROM payment_tickets WHERE `+validPaymentTicket, token, rid, product, money, s.unix())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return ErrPaymentAuthorization
	}
	return err
}
