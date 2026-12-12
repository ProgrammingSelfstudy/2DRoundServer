package gateway

import (
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// ErrClose can be returned by a handler to end the connection cleanly.
var ErrClose = errors.New("gateway: close connection")

// Session is one client connection. Handlers get it with the decoded request.
type Session struct {
	srv    *Server
	conn   net.Conn
	Remote string
	// Connected is when the connection was accepted.
	Connected time.Time
	// 13407 identifies an offer only by slot. The read loop remembers which shelf this connection saw.
	TreasureShopView struct{ RID, Expires, Refreshes int64 }
	// WebPackage and PackageVersion are owned by the connection read loop.
	WebPackage     bool
	PackageVersion string
	LoginToken     string

	out          chan pendingWrite
	done         chan struct{}
	authOnce     sync.Once
	releaseLogin func()

	mu            sync.Mutex
	account       *store.Account
	role          *store.Role
	closed        bool
	disconnecting bool
	authAt        time.Time

	// 1197 bookkeeping, owned by the read loop
	pending *signature
}

type signature struct {
	sign      string
	idx, time int64
	code      int64
}

func (s *Session) Account() *store.Account { s.mu.Lock(); defer s.mu.Unlock(); return s.account }
func (s *Session) Role() *store.Role       { s.mu.Lock(); defer s.mu.Unlock(); return s.role }

func (s *Session) SetAccount(a *store.Account) {
	s.mu.Lock()
	if s.closed || s.disconnecting {
		s.mu.Unlock()
		return
	}
	old := s.account
	s.account = a
	selecting := s.role == nil && !s.closed && a != nil
	if selecting && s.authAt.IsZero() {
		s.authAt = time.Now()
	}
	var previous *Session
	if !s.closed {
		// Bind while holding the session lock so a later close cannot leave a stale selector.
		previous = s.srv.Hub.bindAccount(s, old, a, selecting)
	}
	s.mu.Unlock()
	if previous != nil && previous != s {
		previous.Close()
	}
}
func (s *Session) SetRole(r *store.Role) {
	s.mu.Lock()
	s.role = r
	if r != nil && s.account != nil {
		s.srv.Hub.endSelection(s.account.ID, s)
	}
	s.mu.Unlock()
	if r != nil && s.releaseLogin != nil {
		s.authOnce.Do(s.releaseLogin)
	}
}

func (s *Session) readDeadline(login time.Time, idle time.Duration) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.role != nil {
		return time.Now().Add(idle)
	}
	if !s.authAt.IsZero() {
		return s.authAt.Add(idle)
	}
	return login
}

// LeaveRole runs the same logout bookkeeping when a connected player selects another role.
func (s *Session) LeaveRole() {
	role := s.Role()
	if role == nil {
		return
	}
	s.srv.Hub.Unregister(role.RID, s)
	if s.srv.OnDisconnect != nil {
		s.srv.OnDisconnect(s)
	}
	s.SetRole(nil)
}

type pendingWrite struct {
	frame  []byte
	result chan error
}

// Send waits for delivery. Broadcasts use Queue so a slow peer cannot hold up other recipients.
func (s *Session) Send(cmd uint16, msg proto.Message) error {
	return s.sendFrame(cmd, msg, true)
}

func (s *Session) Queue(cmd uint16, msg proto.Message) error {
	return s.sendFrame(cmd, msg, false)
}

func (s *Session) sendFrame(cmd uint16, msg proto.Message, wait bool) error {
	fields, ok := s.srv.Schema.Recv[cmd]
	if !ok {
		return fmt.Errorf("gateway: no receive schema for command %d", cmd)
	}
	if filter := s.srv.Router.sendFilters[cmd]; filter != nil {
		msg = filter(s, msg)
		if msg == nil {
			return nil
		}
	}
	payload, err := proto.Encode(s.srv.Codec, fields, msg)
	if err != nil {
		return fmt.Errorf("gateway: encode %d: %w", cmd, err)
	}
	b, err := proto.Frame{Command: cmd, Payload: payload}.Encode()
	if err != nil {
		return err
	}
	if s.srv.Verbose {
		s.srv.Log.Printf("gw %s -> cmd %d (%d bytes)", s.Remote, cmd, len(payload))
	}
	request := pendingWrite{frame: b}
	if wait {
		request.result = make(chan error, 1)
	}
	select {
	case <-s.done:
		return ErrClose
	case s.out <- request:
	default:
		if s.markClosed() {
			go s.conn.Close()
		}
		return ErrClose
	}
	if !wait {
		return nil
	}
	select {
	case err := <-request.result:
		return err
	case <-s.done:
		return ErrClose
	}
}

func (s *Session) writeLoop() {
	for {
		select {
		case <-s.done:
			return
		case w := <-s.out:
			s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			_, err := s.conn.Write(w.frame)
			if w.result != nil {
				w.result <- err
			}
			if err != nil {
				s.Close()
				return
			}
		}
	}
}

// DisconnectWithNotice gives the writer a bounded opportunity to deliver the native 10310 notification.
func (s *Session) DisconnectWithNotice(message string) {
	deadline := time.AfterFunc(300*time.Millisecond, s.Close)
	defer deadline.Stop()
	s.Send(10310, proto.Message{"is_show": 1, "msg": message})
	s.Close()
}

// Close closes the connection; the read loop then returns.
func (s *Session) Close() {
	if s.markClosed() {
		s.conn.Close()
	}
}

func (s *Session) markClosed() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return false
	}
	s.closed = true
	close(s.done)
	return true
}

func (s *Session) Now() time.Time { return s.srv.Now() }
