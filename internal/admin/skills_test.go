package admin

import (
	"encoding/json"
	"testing"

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
