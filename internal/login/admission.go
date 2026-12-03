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
type loginFailure struct {
	fails   int
	until   time.Time
	touched time.Time
}

type loginAdmission struct {
	mu       sync.Mutex
	reset    time.Time
	counts   map[string]int
	failures map[string]*loginFailure
	running  int
}

func requestClientHost(r *http.Request) string {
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
	return host
}

func (a *loginAdmission) enter(w http.ResponseWriter, r *http.Request, platform, user string) bool {
	host := requestClientHost(r)
	ipKey, userKey := "ip:"+host, platform+":"+user
	failKey := userKey + "|" + host
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if !now.Before(a.reset) {
		a.counts = make(map[string]int)
		a.reset = now.Add(time.Minute)
	}
	if f := a.failures[failKey]; f != nil {
		if f.fails >= 10 && now.Before(f.until) {
			w.Header().Set("Retry-After", "60")
			http.Error(w, "密码错误次数过多，请稍后再试", http.StatusTooManyRequests)
			return false
		}
		if !now.Before(f.until) {
			delete(a.failures, failKey)
		}
	}
	if len(a.counts) >= 8192 {
		for k, c := range a.counts {
			if c <= 1 {
				delete(a.counts, k)
				if len(a.counts) < 6144 {
					break
				}
			}
		}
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

func (a *loginAdmission) recordFailure(r *http.Request, platform, user string) {
	key := platform + ":" + user + "|" + requestClientHost(r)
	a.mu.Lock()
	defer a.mu.Unlock()
	now := time.Now()
	if a.failures == nil {
		a.failures = make(map[string]*loginFailure)
	}
	if len(a.failures) >= 8192 && a.failures[key] == nil {
		for k, f := range a.failures {
			if !now.Before(f.until) || f.fails < 10 {
				delete(a.failures, k)
				if len(a.failures) < 6144 {
					break
				}
			}
		}
		if len(a.failures) >= 8192 {
			return
		}
	}
	f := a.failures[key]
	if f == nil {
		f = &loginFailure{}
		a.failures[key] = f
	}
	f.fails++
	f.touched = now
	f.until = now.Add(15 * time.Minute)
}

func (a *loginAdmission) clearFailures(r *http.Request, platform, user string) {
	key := platform + ":" + user + "|" + requestClientHost(r)
	a.mu.Lock()
	delete(a.failures, key)
	a.mu.Unlock()
}

func (a *loginAdmission) leave() {
	a.mu.Lock()
	a.running--
	a.mu.Unlock()
}
