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

	out          chan pendingWrite
	done         chan struct{}
	authOnce     sync.Once
	releaseLogin func()

	mu      sync.Mutex
	account *store.Account
	role    *store.Role
	closed  bool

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
	s.account = a
	s.mu.Unlock()
	if a != nil && s.releaseLogin != nil {
		s.authOnce.Do(s.releaseLogin)
	}
}
func (s *Session) SetRole(r *store.Role) { s.mu.Lock(); s.role = r; s.mu.Unlock() }

// LeaveRole releases the old route and records its logout before an in-place role switch.
func (s *Session) LeaveRole() {
	if role := s.Role(); role != nil {
		s.srv.Hub.Unregister(role.RID, s)
		if s.srv.OnDisconnect != nil {
			s.srv.OnDisconnect(s)
		}
		s.SetRole(nil)
	}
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

// Close reports whether this call initiated disconnection.
func (s *Session) Close() bool {
	if !s.markClosed() {
		return false
	}
	s.conn.Close()
	return true
}

func (s *Session) markClosed() bool { return s.markClosedIfAccount(nil) }

func (s *Session) markClosedIfAccount(expected *store.Account) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || (expected != nil && s.account != expected) {
		return false
	}
	s.closed = true
	close(s.done)
	return true
}

func (s *Session) Now() time.Time { return s.srv.Now() }
