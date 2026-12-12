package store

// DeliverEventMail records delivery and inserts a claimable mail in the same
// transaction. Mailbox deletion does not remove the event's delivery receipt.
func (s *Store) DeliverEventMail(m Mail, season, rid int64, award string) error {
	return s.Transaction(func(tx *Store) error {
		result, err := tx.db.Exec(`INSERT INTO event_mail_deliveries(srv_id,event,season,rid,award)
			VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, m.SrvID, m.CreatedBy, season, rid, award)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		_, err = tx.CreateMail(m, []int64{rid})
		return err
	})
}

// SettleEventOnce acquires the event's write receipt before reading or changing
// standings. Independent gateway and administrator processes serialize on the
// database key. A failed settlement rolls back its receipt along with the awards.
func (s *Store) SettleEventOnce(srv, event string, season int64, settle func(*Store) error) (bool, error) {
	applied := false
	err := s.Transaction(func(tx *Store) error {
		res, err := tx.db.Exec(`INSERT INTO event_settlements(srv_id,event,season) VALUES(?,?,?) ON CONFLICT DO NOTHING`, srv, event, season)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err != nil || n == 0 {
			return err
		}
		if err := settle(tx); err != nil {
			return err
		}
		applied = true
		return nil
	})
	return applied && err == nil, err
}
