package gateway

import (
	"sync"

	"2droundserver/internal/store"
)

// Hub tracks which role is online on which session, so a second login of the
// same role can kick the first and the admin side can push to online players.
type Hub struct {
	mu        sync.Mutex
	byRole    map[int64]*Session
	selecting map[int64]*Session
	accounts  map[int64]map[*Session]struct{}
}

func NewHub() *Hub {
	return &Hub{byRole: map[int64]*Session{}, selecting: map[int64]*Session{}, accounts: map[int64]map[*Session]struct{}{}}
}

func (h *Hub) removeAccountLocked(account int64, s *Session) {
	delete(h.accounts[account], s)
	if len(h.accounts[account]) == 0 {
		delete(h.accounts, account)
	}
	if h.selecting[account] == s {
		delete(h.selecting, account)
	}
}

func (h *Hub) unregisterAccount(account int64, s *Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.removeAccountLocked(account, s)
}

// Track all authenticated sessions so a ban also reaches clients between roles.
func (h *Hub) bindAccount(s *Session, old *store.Account, account *store.Account, selecting bool) *Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	if old != nil {
		h.removeAccountLocked(old.ID, s)
	}
	if account == nil {
		return nil
	}
	if h.accounts[account.ID] == nil {
		h.accounts[account.ID] = make(map[*Session]struct{})
	}
	h.accounts[account.ID][s] = struct{}{}
	if !selecting {
		return nil
	}
	previous := h.selecting[account.ID]
	h.selecting[account.ID] = s
	return previous
}
func (h *Hub) endSelection(account int64, s *Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.selecting[account] == s {
		delete(h.selecting, account)
	}
}

func (h *Hub) KickAccount(account int64) int {
	h.mu.Lock()
	sessions := make([]*Session, 0, len(h.accounts[account]))
	for s := range h.accounts[account] {
		sessions = append(sessions, s)
	}
	h.mu.Unlock()
	kicked := 0
	for _, s := range sessions {
		s.mu.Lock()
		belongs := !s.closed && !s.disconnecting && s.account != nil && s.account.ID == account
		if belongs {
			s.disconnecting = true
		}
		s.mu.Unlock()
		if belongs {
			s.DisconnectWithNotice("账号已被封禁或被管理员下线")
			kicked++
		}
	}
	return kicked
}

// Register binds rid to s and returns the session it replaced (if any).
func (h *Hub) Register(rid int64, s *Session) (previous *Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	previous = h.byRole[rid]
	h.byRole[rid] = s
	if previous == s {
		return nil
	}
	return previous
}

// Unregister removes s, but only if it is still the registered session for rid.
func (h *Hub) Unregister(rid int64, s *Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.byRole[rid] == s {
		delete(h.byRole, rid)
	}
}

func (h *Hub) Online(rid int64) *Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.byRole[rid]
}

func (h *Hub) Count() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.byRole)
}

// Each calls fn for every online session (fn must not call back into the Hub).
func (h *Hub) Each(fn func(rid int64, s *Session)) {
	h.mu.Lock()
	snap := make(map[int64]*Session, len(h.byRole))
	for k, v := range h.byRole {
		snap[k] = v
	}
	h.mu.Unlock()
	for k, v := range snap {
		fn(k, v)
	}
}
