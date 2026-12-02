package admin

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"2droundserver/internal/store"
)

const (
	maxFailures = 5
	lockout     = 15 * time.Minute
	minPassword = 8
)

var reAdminName = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// The two queues are ordered by expiry. An incomplete attempt can be evicted
// under pressure without unlocking an account which is serving its lockout.
const maxLoginAttempts = 10000

type loginLimiter struct {
	mu              sync.Mutex
	now             func() time.Time
	entries         map[[32]byte]*list.Element
	pending, locked list.List
}

type attempt struct {
	key     [32]byte
	fails   int
	expires time.Time
}

func newLoginLimiter(now func() time.Time) *loginLimiter {
	return &loginLimiter{now: now, entries: make(map[[32]byte]*list.Element)}
}

func attemptKey(user, ip string) [32]byte {
	return sha256.Sum256([]byte(strings.ToLower(user) + "|" + ip))
}

func (l *loginLimiter) remove(q *list.List, el *list.Element) {
	delete(l.entries, el.Value.(*attempt).key)
	q.Remove(el)
}

func (l *loginLimiter) expire(now time.Time) {
	for _, q := range []*list.List{&l.pending, &l.locked} {
		for el := q.Front(); el != nil; el = q.Front() {
			if el.Value.(*attempt).expires.After(now) {
				break
			}
			l.remove(q, el)
		}
	}
}

func (l *loginLimiter) blocked(user, ip string) (bool, time.Duration) {
	key := attemptKey(user, ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.expire(now)
	if el := l.entries[key]; el != nil {
		a := el.Value.(*attempt)
		if a.fails >= maxFailures {
			return true, a.expires.Sub(now)
		}
	} else if l.locked.Len() == maxLoginAttempts {
		return true, l.locked.Front().Value.(*attempt).expires.Sub(now)
	}
	return false, 0
}

func (l *loginLimiter) fail(user, ip string) {
	key := attemptKey(user, ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.expire(now)
	el := l.entries[key]
	if el == nil {
		if len(l.entries) == maxLoginAttempts {
			if l.pending.Len() == 0 {
				return
			}
			l.remove(&l.pending, l.pending.Front())
		}
		el = l.pending.PushBack(&attempt{key: key})
		l.entries[key] = el
	}
	a := el.Value.(*attempt)
	if a.fails >= maxFailures {
		return
	}
	a.fails++
	a.expires = now.Add(lockout)
	if a.fails == maxFailures {
		l.pending.Remove(el)
		l.entries[key] = l.locked.PushBack(a)
	} else {
		l.pending.MoveToBack(el)
	}
}

func (l *loginLimiter) reset(user, ip string) {
	key := attemptKey(user, ip)
	l.mu.Lock()
	defer l.mu.Unlock()
	if el := l.entries[key]; el != nil {
		if el.Value.(*attempt).fails >= maxFailures {
			l.remove(&l.locked, el)
		} else {
			l.remove(&l.pending, el)
		}
	}
}

// dummyHash is compared against when the username is unknown, so that response
// time does not reveal which usernames exist.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not a real password"), bcrypt.DefaultCost)

// stamp ties a token to the current password: changing the password changes the
// stamp, which invalidates every token issued before.
func stamp(hash string) string {
	sum := sha256.Sum256([]byte(hash))
	return hex.EncodeToString(sum[:8])
}

type claims struct {
	PV string `json:"pv"`
	jwt.RegisteredClaims
}

func (s *Server) issue(a *store.Admin) (string, time.Time, error) {
	exp := s.Now().Add(s.TTL)
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		PV: stamp(a.PasswordHash),
		RegisteredClaims: jwt.RegisteredClaims{
			Subject: strconv.FormatInt(a.ID, 10), IssuedAt: jwt.NewNumericDate(s.Now()), ExpiresAt: jwt.NewNumericDate(exp),
		},
	})
	str, err := t.SignedString(s.Secret)
	return str, exp, err
}

// authenticate checks the bearer token and loads the admin from the database, so a
// disabled admin, a changed role or a changed password takes effect on the next request.
func (s *Server) authenticate(w http.ResponseWriter, r *http.Request) (*principal, bool) {
	h := r.Header.Get("Authorization")
	tok, ok := strings.CutPrefix(h, "Bearer ")
	if !ok || tok == "" {
		fail(w, http.StatusUnauthorized, "login required")
		return nil, false
	}
	var c claims
	_, err := jwt.ParseWithClaims(tok, &c, func(*jwt.Token) (any, error) { return s.Secret, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.Now))
	if err != nil {
		fail(w, http.StatusUnauthorized, "invalid or expired token")
		return nil, false
	}
	id, err := strconv.ParseInt(c.Subject, 10, 64)
	if err != nil {
		fail(w, http.StatusUnauthorized, "invalid token")
		return nil, false
	}
	a, err := s.Store.AdminByID(id)
	if err != nil || a.Status != 1 || c.PV != stamp(a.PasswordHash) {
		fail(w, http.StatusUnauthorized, "invalid or expired token")
		return nil, false
	}
	return &principal{Admin: a}, true
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if !decode(w, r, &req) {
		return
	}
	ip := clientIP(r)
	if blocked, wait := s.limiter.blocked(req.Username, ip); blocked {
		w.Header().Set("Retry-After", strconv.Itoa(int(wait.Seconds())+1))
		fail(w, http.StatusTooManyRequests, "too many failed attempts, try again later")
		return
	}
	a, err := s.Store.AdminByUsername(req.Username)
	hash := string(dummyHash)
	if err == nil {
		hash = a.PasswordHash
	} else if !errors.Is(err, store.ErrNotFound) {
		internalErr(w, s, err)
		return
	}
	pwOK := bcrypt.CompareHashAndPassword([]byte(hash), []byte(req.Password)) == nil
	if err != nil || !pwOK || a.Status != 1 {
		s.limiter.fail(req.Username, ip)
		fail(w, http.StatusUnauthorized, "wrong username or password") // the same text for every cause
		return
	}
	s.limiter.reset(req.Username, ip)
	tok, exp, err := s.issue(a)
	if err != nil {
		internalErr(w, s, err)
		return
	}
	s.Store.TouchAdminLogin(a.ID)
	p := &principal{Admin: a}
	s.audit(r, p, "admin.login", a.Username, nil)
	writeJSON(w, 200, map[string]any{"token": tok, "expires_at": exp.Unix(), "admin": a})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request, p *principal) {
	writeJSON(w, 200, p.Admin)
}

func validPassword(pw string) bool { return len(pw) >= minPassword && len(pw) <= 72 } // 72: bcrypt's limit

func (s *Server) changeOwnPassword(w http.ResponseWriter, r *http.Request, p *principal) {
	var req struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if !decode(w, r, &req) {
		return
	}
	if bcrypt.CompareHashAndPassword([]byte(p.Admin.PasswordHash), []byte(req.Old)) != nil {
		fail(w, http.StatusForbidden, "the current password is wrong")
		return
	}
	if !validPassword(req.New) {
		fail(w, http.StatusUnprocessableEntity, "the new password must be 8 to 72 characters")
		return
	}
	h, err := bcrypt.GenerateFromPassword([]byte(req.New), bcrypt.DefaultCost)
	if err != nil {
		internalErr(w, s, err)
		return
	}
	if err := s.Store.SetAdminPassword(p.Admin.ID, string(h)); err != nil {
		internalErr(w, s, err)
		return
	}
	s.audit(r, p, "admin.password.change", p.Admin.Username, nil)
	writeJSON(w, 200, map[string]bool{"ok": true}) // every earlier token is now invalid; log in again
}
