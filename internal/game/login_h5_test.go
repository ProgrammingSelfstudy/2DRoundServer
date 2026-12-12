package game

import (
	"testing"

	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

func TestEnteredSessionRejectsAccountSwitch(t *testing.T) {
	for _, test := range []struct{ name, platform, otherPlatform string }{
		{"H5 to native", store.PlatformH5, "symlf"},
		{"native to H5", "symlf", store.PlatformH5},
		{"H5 to other H5", store.PlatformH5, store.PlatformH5},
	} {
		t.Run(test.name, func(t *testing.T) {
			env := newDungeonEnv(t)
			client, role := enterDungeonRole(env, test.platform, "original", "Original")
			client.settle()
			session := env.gw.Hub.Online(role.RID)
			other, err := env.st.FindOrCreateAccount(test.otherPlatform, "other")
			if err != nil {
				t.Fatal(err)
			}
			token, err := env.st.IssueToken(other.ID, 3600)
			if err != nil {
				t.Fatal(err)
			}
			client.send(1164, loginArgs(other.Account, token))
			if reply := client.recv(1164); reply.Int("code") != codeFail || reply.Str("msg") == "" || len(reply.Arr("roles")) != 0 {
				t.Fatalf("account switch did not fail normally: %v", reply)
			}
			if session == nil || env.gw.Hub.Online(role.RID) != session || session.Account().ID != role.AccountID || session.Role().RID != role.RID {
				t.Fatal("rejected login changed the entered session")
			}
			freshToken, err := env.st.IssueToken(role.AccountID, 3600)
			if err != nil {
				t.Fatal(err)
			}
			client.send(1164, loginArgs("original", freshToken))
			reply := client.recv(1164)
			roles := reply.Arr("roles")
			if reply.Int("code") != codeOK || len(roles) != 1 || roles[0].Int("rid") != role.RID || roles[0].Int("is_online") != 1 {
				t.Fatalf("same-account re-login lost the entered role: %v", reply)
			}
		})
	}
}

func TestH5GameplayChecksEnteredRoleOwnership(t *testing.T) {
	env := newDungeonEnv(t)
	client, role := enterDungeonRole(env, "symlf", "native", "Native")
	client.settle()
	other, err := env.st.FindOrCreateAccount(store.PlatformH5, "other")
	if err != nil {
		t.Fatal(err)
	}
	session := env.gw.Hub.Online(role.RID)
	session.SetAccount(other)
	client.send(11000, nil)
	heroes := client.recv(11000).Arr("partners")
	if len(heroes) != 1 || heroes[0].Int("bid") != starterMale || heroes[0].Int("star") >= h5MinHeroStar {
		t.Fatalf("an unrelated H5 account activated H5 roster filtering: %v", heroes)
	}
}

func TestSelectionRechecksBanRoleAndWebVersion(t *testing.T) {
	e := newDungeonEnv(t)
	acc, err := e.st.CreateAccount(store.PlatformH5, "version-owner", "", "")
	if err != nil {
		t.Fatal(err)
	}
	role, err := e.st.CreateRole(acc.ID, e.login.SrvID, "角色一", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	role2, err := e.st.CreateRole(acc.ID, e.login.SrvID, "角色二", 1, 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	token, err := e.st.IssueToken(acc.ID, 3600)
	if err != nil {
		t.Fatal(err)
	}
	c := e.dial(true)
	req := loginArgs(acc.Account, token)
	if err = e.st.SetClientConfig("h5", "min_version", "1.2"); err != nil {
		t.Fatal(err)
	}
	c.send(1164, req)
	if r := c.recv(1164); r.Int("code") == codeOK {
		t.Fatal("versionless H5 passed")
	}
	req["args"] = append(req.Arr("args"), proto.Message{"key": "package_version", "val": "1.2"})
	c.send(1164, req)
	if r := c.recv(1164); r.Int("code") != codeOK {
		t.Fatalf("current H5: %v", r)
	}
	enter := func(rid int64) int64 {
		c.send(10192, proto.Message{"rid": rid, "srv_id": role.SrvID})
		return c.recv(10192).Int("code")
	}
	if err = e.st.SetClientConfig("h5", "min_version", "1.3"); err != nil {
		t.Fatal(err)
	}
	if enter(role.RID) == codeOK {
		t.Fatal("version changed before role selection")
	}
	if err = e.st.SetClientConfig("h5", "min_version", "1.2"); err != nil {
		t.Fatal(err)
	}
	if enter(role.RID) != codeOK || enter(role2.RID) != codeOK || e.gw.Hub.Online(role.RID) != nil || e.gw.Hub.Online(role2.RID) == nil {
		t.Fatal("role switch left stale session mapping")
	}
	// The independent DB check also protects selection when the control notification was not delivered.
	c2 := e.dial(true)
	c2.send(1164, req)
	if c2.recv(1164).Int("code") != codeOK {
		t.Fatal("selector login failed")
	}
	if err = e.st.SetAccountStatus(acc.ID, 0, "test"); err != nil {
		t.Fatal(err)
	}
	c2.send(10191, proto.Message{"name": "封禁新角", "sex": 1, "career": 1, "srv_id": role.SrvID})
	if c2.recv(10191).Int("code") == codeOK {
		t.Fatal("banned selector created a role")
	}
	c2.send(10192, proto.Message{"rid": role.RID, "srv_id": role.SrvID})
	if c2.recv(10192).Int("code") == codeOK {
		t.Fatal("banned selector entered")
	}
	if n := e.gw.Hub.KickAccount(acc.ID); n != 2 {
		t.Fatalf("disconnected %d sessions, want active player and selector", n)
	}
}
