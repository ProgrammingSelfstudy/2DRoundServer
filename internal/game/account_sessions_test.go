package game

import (
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// Independent pools and hubs model two gateway processes and the admin sharing one SQLite file.
func TestAccountBanRevokesSessionsAcrossGateways(t *testing.T) {
	path := filepath.Join(t.TempDir(), "game.sqlite")
	open := func() *store.Store {
		st, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st
	}
	admin := open()
	realm := func(name string) *env {
		st := open()
		if err := st.EnsureServer(store.Server{SrvID: name, Name: name, Platform: "symlf", Status: 1}); err != nil {
			t.Fatal(err)
		}
		schema, err := proto.LoadSchema()
		if err != nil {
			t.Fatal(err)
		}
		gw := &gateway.Server{Schema: schema, Codec: proto.DefaultOptions(), Hub: gateway.NewHub(), Router: gateway.NewRouter(), Log: log.New(io.Discard, "", 0), Idle: time.Minute}
		(&Login{Store: st, SrvID: name, Hub: gw.Hub, Log: gw.Log}).Register(gw.Router)
		return &env{t: t, st: st, gw: gw, connect: serveTestPipe(t, gw, false)}
	}
	first, second := realm("symlf_1"), realm("symlf_2")
	a, tok := first.account("session-owner")
	_, otherToken := first.account("unrelated")
	role := func(realm string) *store.Role {
		r, err := admin.CreateRole(a.ID, realm, realm, 1, 1, 0)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r1, r2 := role("symlf_1"), role("symlf_2")
	auth := func(e *env, account, token, realm string) *client {
		c := e.dial(true)
		args := loginArgs(account, token)
		args.Arr("args")[2]["val"] = realm
		c.send(1164, args)
		if m := c.recv(1164); m.Int("code") != codeOK {
			t.Fatal(m)
		}
		return c
	}
	enter := func(c *client, r *store.Role) {
		c.send(10192, proto.Message{"rid": r.RID, "srv_id": r.SrvID})
		if m := c.recv(10192); m.Int("code") != codeOK {
			t.Fatal(m)
		}
	}
	online1 := auth(first, a.Account, tok, r1.SrvID)
	enter(online1, r1)
	online2 := auth(second, a.Account, tok, r2.SrvID)
	enter(online2, r2)
	picker := auth(second, a.Account, tok, r2.SrvID)
	creator := auth(first, a.Account, tok, r1.SrvID)
	reconnector := auth(first, a.Account, tok, r1.SrvID)
	idlePicker := auth(second, a.Account, tok, r2.SrvID)
	unrelated := auth(second, "unrelated", otherToken, r2.SrvID)
	rev, err := admin.BanAccount(a.ID, "test")
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if err := admin.SetAccountStatus(a.ID, 1, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := second.st.AccountByToken(tok); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("old token survived", err)
	}
	closed := func(c *client) {
		t.Helper()
		c.c.SetReadDeadline(started.Add(3 * time.Second))
		_, err := c.br.ReadByte()
		if !errors.Is(err, io.EOF) {
			t.Fatalf("expected disconnected client: %v", err)
		}
	}
	picker.send(10192, proto.Message{"rid": r2.RID, "srv_id": r2.SrvID})
	closed(picker)
	reconnector.send(10193, proto.Message{"rid": r1.RID, "srv_id": r1.SrvID})
	closed(reconnector)
	creator.send(10191, proto.Message{"name": "unexpected", "sex": 1, "career": 1})
	closed(creator)
	if rows, err := admin.RolesByAccount(a.ID, r1.SrvID); err != nil || len(rows) != 1 {
		t.Fatalf("stale picker created role: %v %v", rows, err)
	}
	closed(online1)
	closed(online2)
	closed(idlePicker)
	t.Logf("all previous connections closed after %s", time.Since(started))
	unrelated.send(1169, nil)
	unrelated.recv(1169)
	token, err := admin.IssueToken(a.ID, 3600)
	if err != nil {
		t.Fatal(err)
	}
	fresh := auth(first, a.Account, token, r1.SrvID)
	enter(fresh, r1)
	// An immediate control request delayed until after unban cannot close this fresh session.
	if rev != 1 {
		t.Fatal("unexpected first revocation", rev)
	}
	ctl := (&MailService{Store: first.st, Hub: first.gw.Hub, Log: first.gw.Log}).AdminHandler()
	reply := httptest.NewRecorder()
	ctl.ServeHTTP(reply, httptest.NewRequest(http.MethodPost, "/kick?rid="+strconv.FormatInt(r1.RID, 10)+"&before_account_revision="+strconv.FormatInt(rev, 10), nil))
	if reply.Code != 200 || !strings.Contains(reply.Body.String(), `"kicked":false`) {
		t.Fatalf("fresh connection targeted: %s", reply.Body.String())
	}
	fresh.send(1169, nil)
	fresh.recv(1169)
	sibling, err := admin.CreateRole(a.ID, r1.SrvID, "另一角色", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	enter(fresh, sibling)
	if first.gw.Hub.Online(r1.RID) != nil || first.gw.Hub.Online(sibling.RID) == nil {
		t.Fatal("role switch retained a stale gateway route")
	}
}
