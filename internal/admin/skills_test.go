package admin

import (
	"encoding/json"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"2droundserver/internal/config"
	"2droundserver/internal/game"
	"2droundserver/internal/login"
	"2droundserver/internal/skillbook"
)

func TestSkillDraftPreviewAndPublication(t *testing.T) {
	e := newEnv(t)
	e.admin("reader", "viewer", "viewer-password")
	e.admin("editor", "operator", "editor-password")
	reader, editor := e.login("reader", "viewer-password"), e.login("editor", "editor-password")
	library := e.do(reader, "GET", "/api/skills", nil)
	var list struct {
		Skills       []skillbook.Skill
		Revision     int64
		Descriptions map[string]skillbook.Description
	}
	if library.Status != 200 || json.Unmarshal(library.Body, &list) != nil || len(list.Skills) != 76 || len(list.Descriptions) != 76 {
		t.Fatalf("skill library status %d", library.Status)
	}
	var draft skillChange
	for _, s := range list.Skills {
		if s.ID == "storm" {
			draft.Skill = s
			break
		}
	}
	draft.BID, draft.Targets, draft.Skill.Targets[0].Take = 151101, 6, 5
	preview := e.do(reader, "POST", "/api/skills/preview", draft)
	if preview.Status != 200 || len(preview.JSON()["targets"].([]any)) != 5 {
		t.Fatalf("preview: %s", preview.Body)
	}
	url := "/api/skills/storm"
	if r := e.do(reader, "PUT", url, draft); r.Status != 403 {
		t.Fatalf("viewer write: %d", r.Status)
	}
	pub, err := e.st.SkillPublication()
	if err != nil || pub.Revision != 0 || len(pub.Library.Bindings) != 0 {
		t.Fatal("preview changed the published definition")
	}
	if r := e.do(editor, "PUT", url, draft); r.Status != 200 {
		t.Fatalf("publish: %s", r.Body)
	}
	draft.Skill.Targets[0].Take = 3
	if r := e.do(editor, "PUT", url, draft); r.Status != 409 {
		t.Fatalf("stale draft: %s", r.Body)
	}
	draft.Revision = 1
	if r := e.do(editor, "PUT", url, draft); r.Status != 200 {
		t.Fatalf("second publication: %s", r.Body)
	}
	current, err := e.st.SkillPublication()
	if err != nil || current.Revision != 2 || current.Library.Find("storm").Targets[0].Take != 3 || current.Library.Binding("storm") != 151101 {
		t.Fatal("new fight cannot load the revised skill")
	}
}

func TestHeroSkillPresentationPublication(t *testing.T) {
	e := newEnv(t)
	e.admin("reader", "viewer", "viewer-password")
	e.admin("editor", "operator", "editor-password")
	reader, editor := e.login("reader", "viewer-password"), e.login("editor", "editor-password")
	var catalog struct {
		Heroes []game.SkillHero
		Art    game.SkillArtwork
		Slots  []game.GameSkillSlot
	}
	resp := e.do(reader, "GET", "/api/skills", nil)
	if resp.Status != 200 || json.Unmarshal(resp.Body, &catalog) != nil {
		t.Fatal("cannot read hero catalog")
	}
	i := slices.IndexFunc(catalog.Heroes, func(h game.SkillHero) bool { return h.BID == 10502 })
	j := slices.IndexFunc(catalog.Slots, func(s game.GameSkillSlot) bool { return s.BID == 151101 })
	if i < 0 || j < 0 || !slices.Contains(catalog.Heroes[i].Stars[5], 151101) || !slices.Contains(catalog.Heroes[i].Stars[6], 151102) ||
		catalog.Slots[j].Description == "" || catalog.Slots[j].Icon != "25010" || !slices.Contains(catalog.Art.Icons, "15010") {
		t.Fatal("missing hero grade, native description, or icon")
	}
	url := "/api/skills/slots/151101/presentation"
	change := map[string]any{"revision": 0, "icon": "15010", "description": " 五星技能说明 "}
	if r := e.do(reader, "PUT", url, change); r.Status != 403 {
		t.Fatalf("viewer write: %d", r.Status)
	}
	if r := e.do(editor, "PUT", url, map[string]any{"revision": 0, "icon": "absent"}); r.Status != 422 {
		t.Fatalf("unknown icon: %d", r.Status)
	}
	if r := e.do(editor, "PUT", url, change); r.Status != 200 {
		t.Fatalf("publish: %s", r.Body)
	}
	if r := e.do(editor, "PUT", url, change); r.Status != 409 {
		t.Fatalf("stale edit: %d", r.Status)
	}
	first, err := e.st.SkillPublication()
	want := skillbook.SkillPresentation{Icon: "15010", Description: "五星技能说明"}
	if err != nil || first.Library.Presentation[151101] != want || first.Revision != 1 || len(first.Library.Bindings) != 0 {
		t.Fatal("native skill presentation was not published independently")
	}
	draft := skillChange{Revision: 1, Skill: *first.Library.Find("storm"), BID: 151101}
	if r := e.do(editor, "PUT", "/api/skills/storm", draft); r.Status != 200 {
		t.Fatalf("bind combat rule: %s", r.Body)
	}
	public := &login.Server{Store: e.st, Cfg: config.Default(), Log: e.s.Log}
	reply := httptest.NewRecorder()
	public.Handler().ServeHTTP(reply, httptest.NewRequest("GET", "/client/skills", nil))
	var payload struct {
		Presentation map[int64]skillbook.SkillPresentation
		HeroStars    map[string][]int64
		Skills       map[int64]struct{ Name string }
	}
	if reply.Code != 200 || json.Unmarshal(reply.Body.Bytes(), &payload) != nil || payload.Presentation[151101] != want ||
		len(payload.Presentation) != 9 || payload.Presentation[545404].Description == "" || payload.Presentation[541101].Description == "" || payload.Skills[151101].Name != draft.Skill.Name || !slices.Contains(payload.HeroStars["90527_9"], 771303) {
		t.Fatal("H5 did not receive the skill rule and its grade-specific display")
	}
	if r := e.do(editor, "PUT", url, map[string]any{"revision": 2, "icon": catalog.Slots[j].Icon, "description": ""}); r.Status != 200 {
		t.Fatalf("restore defaults: %s", r.Body)
	}
	last, err := e.st.SkillPublication()
	if err != nil || last.Revision != 3 || len(last.Library.Presentation) != 0 || last.Library.Binding("storm") != 151101 || first.Library.Presentation[151101] != want {
		t.Fatal("restoring native display changed a rule or an earlier publication")
	}
}

func TestTemplateCanBeReusedWithoutChangingAnotherHero(t *testing.T) {
	e := newEnv(t)
	e.admin("editor", "operator", "editor-password")
	e.admin("reader", "viewer", "reader-password")
	editor, reader := e.login("editor", "editor-password"), e.login("reader", "reader-password")
	start, err := e.st.SkillPublication()
	if err != nil {
		t.Fatal(err)
	}
	base := *start.Library.Find("storm")
	legacy := skillChange{Skill: base, BID: 151101}
	if r := e.do(editor, "PUT", "/api/skills/storm", legacy); r.Status != 200 {
		t.Fatalf("legacy binding: %s", r.Body)
	}
	change := skillChange{Revision: 1, Template: base.ID, Skill: base, BID: 150101, Targets: 6, Seed: 17}
	change.Skill.Name = "萨博的专属技能"
	url := "/api/skills/slots/150101/rule"
	if r := e.do(reader, "POST", "/api/skills/preview", change); r.Status != 200 {
		t.Fatalf("preview: %s", r.Body)
	}
	if r := e.do(reader, "PUT", url, change); r.Status != 403 {
		t.Fatalf("viewer publish: %d", r.Status)
	}
	if r := e.do(editor, "PUT", url, change); r.Status != 200 {
		t.Fatalf("publish: %s", r.Body)
	}
	pub, err := e.st.SkillPublication()
	if err != nil {
		t.Fatal(err)
	}
	copyID := pub.Library.Bindings[150101]
	if copyID == "" || copyID == "storm" || pub.Library.Bindings[151101] != "storm" || pub.Library.Find("storm").Name != base.Name ||
		pub.Library.Find(copyID).Template != "storm" || pub.Library.Find(copyID).Name != change.Skill.Name || pub.Revision != 2 {
		t.Fatal("copy affected the source or the other hero")
	}
	if r := e.do(editor, "PUT", url, change); r.Status != 409 {
		t.Fatalf("stale publish: %d", r.Status)
	}
	change.Revision = 2
	change.Template = copyID
	if r := e.do(editor, "PUT", url, change); r.Status != 422 {
		t.Fatalf("using another copy as a template: %d", r.Status)
	}
	change.Template = base.ID
	change.Skill.Name = "再次编辑"
	if r := e.do(editor, "PUT", url, change); r.Status != 200 {
		t.Fatalf("edit existing copy: %s", r.Body)
	}
	edited, err := e.st.SkillPublication()
	if err != nil || len(edited.Library.Config.Skills) != len(pub.Library.Config.Skills) || pub.Library.Find(copyID).Name != "萨博的专属技能" {
		t.Fatal("re-edit appended another copy or mutated a published snapshot")
	}
	if r := e.do(reader, "DELETE", url, map[string]int{"revision": 3}); r.Status != 403 {
		t.Fatalf("viewer restore: %d", r.Status)
	}
	if r := e.do(editor, "DELETE", url, map[string]int{"revision": 2}); r.Status != 409 {
		t.Fatalf("stale restore: %d", r.Status)
	}
	if r := e.do(editor, "DELETE", url, map[string]int{"revision": 3}); r.Status != 200 {
		t.Fatalf("restore: %s", r.Body)
	}
	end, err := e.st.SkillPublication()
	if err != nil || end.Library.Bindings[150101] != "" || end.Library.Bindings[151101] != "storm" {
		t.Fatal("restore affected the wrong slot")
	}
}

func TestNativeSkillDraftAndPublication(t *testing.T) {
	e := newEnv(t)
	e.admin("reader", "viewer", "viewer-password")
	e.admin("editor", "operator", "editor-password")
	reader, editor := e.login("reader", "viewer-password"), e.login("editor", "editor-password")
	slot, _ := game.FindGameSkill(152101)
	n := *slot.Native
	n.Mode, n.Count, n.Percent, n.Damage = "percent", 0, 50, 75
	n.StatusChance = map[int64]int64{}
	for bid := range slot.Native.StatusChance {
		n.StatusChance[bid] = 0
	}
	change := map[string]any{"revision": 0, "tuning": n}
	url := "/api/skills/slots/152101/native"
	if r := e.do(reader, "PUT", url, change); r.Status != 403 {
		t.Fatalf("reader write: %d", r.Status)
	}
	report := e.do(reader, "POST", "/api/skills/preview", skillChange{Revision: 0, Native: true, BID: 152101, Tuning: &n, Targets: 5})
	var replay game.SkillReplay
	if report.Status != 200 || json.Unmarshal(report.Body, &replay) != nil || replay.Statistics.TotalDamage != 2250 || !slices.Equal(replay.Statistics.HitPositions, []int64{10, 11, 12}) {
		t.Fatalf("draft %d: %s", report.Status, report.Body)
	}
	for _, p := range replay.Actions.Arr("skill_plays") {
		for _, v := range p.Arr("effect_play") {
			if len(v.Arr("buff_list")) != 0 {
				t.Fatal("0% status applied")
			}
		}
	}
	bad := n
	bad.Percent = 101
	if r := e.do(editor, "PUT", url, map[string]any{"revision": 0, "tuning": bad}); r.Status != 422 {
		t.Fatalf("invalid percent: %d", r.Status)
	}
	if r := e.do(editor, "PUT", url, change); r.Status != 200 {
		t.Fatalf("publish %d: %s", r.Status, r.Body)
	}
	if r := e.do(editor, "PUT", url, change); r.Status != 409 {
		t.Fatalf("stale write: %d", r.Status)
	}
	pub, err := e.st.SkillPublication()
	if err != nil || pub.Library.Native[152101].Percent != 50 {
		t.Fatalf("published tuning: %+v, %v", pub, err)
	}
	display := game.NativePresentation(pub.Library)[152101].Description
	if !strings.Contains(display, "50%") || !strings.Contains(display, "75%") {
		t.Fatal(display)
	}
	if r := e.do(editor, "PUT", url, map[string]any{"revision": 1, "tuning": slot.Native}); r.Status != 200 {
		t.Fatalf("restore: %d", r.Status)
	}
	pub, _ = e.st.SkillPublication()
	if len(pub.Library.Native) != 0 {
		t.Fatal("restore kept stale tuning")
	}
}
