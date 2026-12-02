package login

import (
	"net"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"time"

	"2droundserver/internal/store"
)

func bearer(r *http.Request) string {
	value, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || len(value) != 32 {
		return ""
	}
	return value
}

func (s *Server) authenticated(r *http.Request) (*store.Account, error) {
	token := bearer(r)
	if token == "" {
		return nil, store.ErrNotFound
	}
	acc, err := s.Store.AccountByToken(token)
	if err != nil {
		return nil, err
	}
	if acc.Status != 1 {
		return nil, store.ErrNotFound
	}
	return acc, nil
}

// Bound both the number of hashes running and the accounting memory used by
// a burst of unique names. The two counters share one fixed time window.
type loginAdmission struct {
	mu      sync.Mutex
	reset   time.Time
	counts  map[string]int
	running int
}

func (a *loginAdmission) enter(w http.ResponseWriter, r *http.Request, platform, user string) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	// Caddy overwrites X-Forwarded-For on the loopback-only production listener.
	if net.ParseIP(host).IsLoopback() {
		if ip := net.ParseIP(strings.TrimSpace(r.Header.Get("X-Forwarded-For"))); ip != nil {
			host = ip.String()
		}
	}
	ipKey, userKey := "ip:"+host, platform+":"+user
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if !now.Before(a.reset) {
		a.counts = make(map[string]int)
		a.reset = now.Add(time.Minute)
	}
	if a.running >= max(2, min(8, runtime.GOMAXPROCS(0))) || len(a.counts) >= 8192 || a.counts[ipKey] >= 120 || a.counts[userKey] >= 20 {
		w.Header().Set("Retry-After", "1")
		http.Error(w, "登录繁忙，请稍后再试", http.StatusTooManyRequests)
		return false
	}
	a.counts[userKey]++
	a.counts[ipKey]++
	a.running++
	return true
}

func (a *loginAdmission) leave() {
	a.mu.Lock()
	a.running--
	a.mu.Unlock()
}
