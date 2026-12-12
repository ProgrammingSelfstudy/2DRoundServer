package skill

import (
	"fmt"
	"math/rand"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

const group = `{"id":"all","side":"enemy","order":"position","take":"all"}`
const hit = `{"id":"hit","verified":true,"school":"none","kind":"damage","group":"all","effectBid":101,"atkPct":100}`

func document(groups, effects string) string {
	return `{"skillBid":99,"kind":"active","verified":true,"targets":[` + groups + `],"effects":[` + effects + `]}`
}

func TestStrictDefinition(t *testing.T) {
	valid := document(group, hit)
	for _, tc := range []struct{ name, replace, with, path string }{
		{"top-level typo", `"skillBid"`, `"SkillBid"`, "$.SkillBid"},
		{"unknown nested key", `"take"`, `"filter":{"typo":3},"take"`, "$.targets[0].filter.typo"},
		{"unknown kind", "active", "triggered", "$.kind"},
		{"non-positive id", "99", "0", "$.skillBid"},
		{"uint32 overflow", "99", "4294967296", "$.skillBid"},
		{"required targets", `"targets":[` + group + `],`, "", "$.targets"},
		{"empty groups", group, "", "$.targets"},
		{"empty effects", hit, "", "$.effects"},
		{"unordered groups", "[" + group + "]", "{}", "$.targets"},
		{"unknown side", "enemy", "foe", "$.targets[0].side"},
		{"root without side", `"side":"enemy",`, "", "$.targets[0].side"},
		{"unknown order", "position", "fast-ish", "$.targets[0].order"},
		{"unknown area", `"take"`, `"area":"next","take"`, "$.targets[0].area"},
		{"unknown anchor", `"take"`, `"anchor":"nearest","take"`, "$.targets[0].anchor"},
		{"missing column anchor", `"take"`, `"area":"column","take"`, "$.targets[0].index"},
		{"zero column", `"take"`, `"area":"column","index":0,"take"`, "$.targets[0].index"},
		{"double row selector", `"take"`, `"area":"row","index":1,"anchor":"caster","take"`, "$.targets[0].anchor"},
		{"missing take", `,"take":"all"`, "", "$.targets[0].take"},
		{"negative take", `"take":"all"`, `"take":-1`, "$.targets[0].take"},
		{"fractional take", `"take":"all"`, `"take":2.5`, "$.targets[0].take"},
		{"unknown take", `"take":"all"`, `"take":"ALL"`, "$.targets[0].take"},
		{"negative filter", `"take"`, `"filter":{"camps":[1,-1]},"take"`, "$.targets[0].filter.camps[1]"},
		{"invalid health range", `"take"`, `"filter":{"minHPPermille":100,"maxHPPermille":99},"take"`, "$.targets[0].filter.maxHPPermille"},
		{"unknown group", `"group":"all"`, `"group":"some"`, "$.effects[0].group"},
		{"unknown parent", `"take"`, `"from":"later","take"`, "$.targets[0].from"},
		{"self exclude", `"take"`, `"exclude":"all","take"`, "$.targets[0].exclude"},
		{"mixed cycle", group, `{"id":"all","side":"enemy","from":"other","take":1},{"id":"other","side":"enemy","exclude":"all","take":1}`, "$.targets[0].from"},
		{"forward reference", group, `{"id":"first","side":"enemy","exclude":"all","take":1},` + group, "$.targets[0].exclude"},
		{"duplicate group", group, group + "," + group, "$.targets[1].id"},
		{"duplicate effect", hit, hit + "," + hit, "$.effects[1].id"},
		{"duplicate field", "101", `101,"effectBid":10`, "$.effects[0].effectBid"},
		{"missing effectBid", `"effectBid":101,`, "", "$.effects[0].effectBid"},
		{"negative effectBid", `"effectBid":101`, `"effectBid":-1`, "$.effects[0].effectBid"},
		{"undefined school", `"school":"none"`, `"school":"fire"`, "$.effects[0].school"},
		{"unsupported kind last", hit, `{"exclude":["aid"],"verified":false,"kind":"stealBuff"}`, "$.effects[0].kind: unsupported"},
		{"typo on damage", `"atkPct":100`, `"atcPct":100`, "$.effects[0].atcPct"},
		{"unused parameter", `"atkPct"`, `"count":0,"atkPct"`, "$.effects[0].count"},
		{"zero hits", `"atkPct"`, `"hits":0,"atkPct"`, "$.effects[0].hits"},
		{"negative attack pct", "100", "-5", "$.effects[0].atkPct"},
		{"null", `"atkPct":100`, `"atkPct":null`, "$.effects[0].atkPct"},
		{"bad cooldown", `"targets"`, `"cast":{"cooldown":-1},"targets"`, "$.cast.cooldown"},
		{"invalid chance", hit, `{"verified":true,"kind":"purge","effectBid":1,"group":"all","count":1,"chance":101}`, "$.effects[0].chance"},
		{"missing buff", hit, `{"verified":true,"kind":"addBuff","effectBid":1,"group":"all"}`, "$.effects[0].buff"},
		{"unknown buff kind", hit, `{"verified":true,"kind":"addBuff","effectBid":1,"group":"all","buff":{"bid":1,"rounds":2,"kind":"sleepy"}}`, "$.effects[0].buff.kind"},
		{"unverified without reason", `"verified":true`, `"verified":false`, "$.reason"},
		{"trailing document", valid, valid + "{}", "$: trailing"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := strings.Replace(valid, tc.replace, tc.with, 1)
			if _, err := Decode([]byte(data)); err == nil || !strings.Contains(err.Error(), tc.path) {
				t.Fatalf("want error at %s, got %v", tc.path, err)
			}
		})
	}
	for _, kind := range []string{"stealBuff", "revive", "shield", "shareDamage", "aid", "extraCast", "madeUp"} {
		t.Run(kind, func(t *testing.T) {
			_, err := Decode([]byte(strings.Replace(valid, "damage", kind, 1)))
			if err == nil || !strings.Contains(err.Error(), "$.effects[0].kind: unsupported") {
				t.Fatalf("unsupported %s: %v", kind, err)
			}
		})
	}
}

func TestSnapshot(t *testing.T) {
	data := []byte(document(group, hit))
	files := fstest.MapFS{"99.json": {Data: data}}
	s, err := Load(files, ".")
	if err != nil {
		t.Fatal(err)
	}
	files["copy.json"] = &fstest.MapFile{Data: data}
	if other, err := Load(files, "."); len(other.byID) != 0 || err == nil || !strings.Contains(err.Error(), "copy.json: $.skillBid") {
		t.Fatalf("duplicate ID: snapshot=%v error=%v", other, err)
	}
	clear(data)
	copyOfDef, _ := s.Lookup(99)
	copyOfDef = SkillDefinition{}
	if copyOfDef.data != nil {
		t.Fatal("definition handle did not reset")
	}
	d, found := s.Lookup(99)
	_, unexpected := s.Lookup(5)
	if !found || d.Kind() != "active" || unexpected {
		t.Fatalf("wrong snapshot after changing source: %v", s)
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 10 {
				e := slices.Collect(d.Effects())[0]
				if e.AtkPct != 100 || e.Hits != 1 {
					t.Errorf("effect changed: %+v", e)
				}
				e.AtkPct = 1
				v := View{Caster: 2, Units: []Unit{{Pos: 11, HP: 1, MaxHP: 1}}}
				positions := d.Select(v, rand.New(rand.NewSource(1)))["all"]
				if !slices.Equal(positions, []int64{11}) {
					t.Errorf("unexpected positions %v", positions)
				}
				positions[0] = 19
			}
		})
	}
	wg.Wait()
}

func TestSkillDefinitionLimitsAndContext(t *testing.T) {
	valid := document(group, hit)
	for _, tc := range []struct{ old, new, path string }{
		{`"verified":true,`, "", "$.verified"},
		{hit, strings.Replace(hit, `"verified":true,`, "", 1), "$.effects[0].verified"},
		{hit, strings.Replace(hit, `"verified":true`, `"verified":false,"reason":"  "`, 1), "$.effects[0].reason"},
		{`"school":"none",`, "", "$.effects[0].school"},
		{`"take":"all"`, `"take":0`, "$.targets[0].take"},
		{`"take":"all"`, `"take":10`, "$.targets[0].take"},
		{group, group + `,{"id":"unused","side":"ally","take":1}`, "$.targets[1].id"},
		{`"side":"enemy"`, `"side":"attacker"`, "$.targets[0].side"},
		{`"side":"enemy"`, `"side":"victim"`, "$.targets[0].side"},
		{`"side":"enemy"`, `"side":"enemy","area":"row","anchor":"attacker"`, "$.targets[0].anchor"},
		{`"side":"enemy"`, `"side":"enemy","area":"column","anchor":"victim"`, "$.targets[0].anchor"},
		{`"atkPct":100`, `"atkPct":2001`, "$.effects[0].atkPct"},
		{`"atkPct":100`, `"atkPct":1,"hits":17`, "$.effects[0].hits"},
		{hit, `{"verified":true,"kind":"purge","group":"all","count":100,"effectBid":1}`, "$.effects[0].count"},
	} {
		for _, kind := range []string{"active", "normal"} {
			t.Run(kind+"/"+tc.path+"/"+tc.new, func(t *testing.T) {
				body := strings.Replace(strings.Replace(valid, tc.old, tc.new, 1), `"kind":"active"`, `"kind":"`+kind+`"`, 1)
				if _, err := Decode([]byte(body)); err == nil || !strings.HasPrefix(err.Error(), tc.path+":") {
					t.Fatalf("want %s: got %v", tc.path, err)
				}
			})
		}
	}
	for _, field := range []string{"cooldown", "firstRound", "priority"} {
		for _, tc := range []struct {
			kind  string
			value int
			ok    bool
		}{{"active", 100, true}, {"active", 101, false}, {"normal", 0, false}, {"normal", 1, false}} {
			body := strings.Replace(valid, `"kind":"active"`, fmt.Sprintf(`"kind":%q,"cast":{%q:%d}`, tc.kind, field, tc.value), 1)
			if _, err := Decode([]byte(body)); (err == nil) != tc.ok || err != nil && !strings.HasPrefix(err.Error(), "$.cast."+field+":") {
				t.Fatalf("%s: %v", body, err)
			}
		}
	}
	for _, school := range []string{"physical", "magic", "none"} {
		body := strings.Replace(strings.Replace(valid, `"none"`, fmt.Sprintf("%q", school), 1), `"atkPct":100`, `"hits":16,"atkPct":2000`, 1)
		if _, err := Decode([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	for _, kind := range strings.Fields("atk_up atk_down dmg_up crit_up crit_dmg_up dmg_reduce speed_up speed_down dot regen stun shield other") {
		ceiling := 500
		if kind == "atk_down" || kind == "speed_down" || kind == "dmg_reduce" {
			ceiling = 100
		}
		optional := kind == "stun" || kind == "shield" || kind == "other"
		for _, tc := range []struct {
			pct    string
			rounds int
			ok     bool
			path   string
		}{
			{"", 100, optional, "pct"}, {`,"pct":0`, 1, optional, "pct"}, {`,"pct":1`, 1, true, ""}, {`,"pct":100`, 100, true, ""}, {fmt.Sprintf(`,"pct":%d`, ceiling), 1, true, ""}, {fmt.Sprintf(`,"pct":%d`, ceiling+1), 1, false, "pct"}, {`,"pct":10`, 101, false, "rounds"},
		} {
			e := fmt.Sprintf(`{"kind":"addBuff","verified":false,"reason":"test rule","group":"all","effectBid":1,"buff":{"bid":1,"kind":%q,"rounds":%d%s}}`, kind, tc.rounds, tc.pct)
			_, err := Decode([]byte(document(group, e)))
			if (err == nil) != tc.ok || err != nil && !strings.HasPrefix(err.Error(), "$.effects[0].buff."+tc.path+":") {
				t.Fatalf("%s: %v", e, err)
			}
		}
	}
}

func TestSkillAttachToValidation(t *testing.T) {
	const purge = `{"id":"clean","verified":true,"kind":"purge","effectBid":1,"group":"all","count":99,"attachTo":"hit"}`
	const child = `,{"id":"part","from":"all","take":2},{"id":"one","from":"part","take":1}`
	const other = `,{"id":"other","side":"enemy","exclude":"all","take":1}`
	sub := func(e, from, to string) string { return strings.Replace(e, from, to, 1) }
	for _, tc := range []struct{ name, groups, effects, path string }{
		{"same", group, hit + "," + purge, ""},
		{"transitive subset", group + child, hit + "," + sub(purge, `"group":"all"`, `"group":"one"`), ""},
		{"heal anchor", group, sub(sub(hit, `"damage"`, `"heal"`), `"school":"none",`, "") + "," + purge, ""},
		{"later", group, purge + "," + hit, "$.effects[0].attachTo"},
		{"missing", group, hit + "," + sub(purge, `"attachTo":"hit"`, `"attachTo":"absent"`), "$.effects[1].attachTo"},
		{"empty", group, hit + "," + sub(purge, `"attachTo":"hit"`, `"attachTo":""`), "$.effects[1].attachTo"},
		{"unrelated", group + other, hit + "," + sub(purge, `"group":"all"`, `"group":"other"`), "$.effects[1].attachTo"},
		{"child to parent", group + child, sub(hit, `"group":"all"`, `"group":"one"`) + "," + purge, "$.effects[1].attachTo"},
		{"status as anchor", group, sub(purge, `,"attachTo":"hit"`, "") + "," + sub(purge, `"attachTo":"hit"`, `"attachTo":"clean"`), "$.effects[1].attachTo"},
		{"damage attaches", group, sub(hit, `"atkPct"`, `"attachTo":"hit","atkPct"`), "$.effects[0].attachTo"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode([]byte(document(tc.groups, tc.effects)))
			if tc.path == "" && err != nil || tc.path != "" && (err == nil || !strings.HasPrefix(err.Error(), tc.path+":")) {
				t.Fatalf("want %q, got %v", tc.path, err)
			}
		})
	}
}
