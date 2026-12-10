package gateway

import (
	"time"

	"2droundserver/internal/store"
)

// Check idle connections too, including accounts still at the character picker.
// Each tick reads active accounts by primary key in batches, independently of
// command traffic. Snapshot locks are released before any database or socket I/O.
func (s *Server) watchAccountSessions(stop <-chan struct{}, st *store.Store) {
	defer s.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			s.checkAccountSessions(st)
		}
	}
}

func (s *Server) checkAccountSessions(st *store.Store) {
	type bound struct {
		session *Session
		account *store.Account
	}
	accounts := map[int64][]bound{}
	var ids []int64
	s.mu.Lock()
	for session := range s.conns {
		a := session.Account()
		if a == nil {
			continue
		}
		if _, ok := accounts[a.ID]; !ok {
			ids = append(ids, a.ID)
		}
		accounts[a.ID] = append(accounts[a.ID], bound{session, a})
	}
	s.mu.Unlock()
	for len(ids) > 0 {
		n := min(len(ids), 256)
		batch := ids[:n]
		current, err := st.ActiveAccountRevisions(batch)
		if err != nil {
			s.Log.Printf("gw account session check failed, closing affected sessions: %v", err)
		}
		for _, id := range batch {
			rev, active := current[id]
			for _, b := range accounts[id] {
				if err != nil || !active || rev != b.account.SessionRevision {
					if b.session.markClosedIfAccount(b.account) {
						go b.session.conn.Close()
					}
				}
			}
		}
		ids = ids[n:]
	}
}
