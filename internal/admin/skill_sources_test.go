package admin

import (
	"encoding/json"
	"strings"
	"testing"

	"2droundserver/internal/game"
)

func TestSkillSourcesVisibleToViewer(t *testing.T) {
	e := newEnv(t)
	e.admin("reader", "viewer", "viewer-password")
	r := e.do(e.login("reader", "viewer-password"), "GET", "/api/skills/sources", nil)
	var catalog struct{ Items []game.SkillSourceEntry }
	if r.Status != 200 || json.Unmarshal(r.Body, &catalog) != nil {
		t.Fatalf("skill sources response: %d", r.Status)
	}
	bySource := map[string]map[int64]game.SkillSourceEntry{}
	for _, entry := range catalog.Items {
		if entry.BID == 0 || entry.Name == "" || entry.Description == "" || entry.Requirement == "" || strings.Contains(entry.Description, "%d") {
			t.Fatalf("incomplete skill source entry: %+v", entry)
		}
		if bySource[entry.Source] == nil {
			bySource[entry.Source] = map[int64]game.SkillSourceEntry{}
		}
		if _, duplicate := bySource[entry.Source][entry.BID]; duplicate {
			t.Fatalf("duplicate entry for %s / %d", entry.Source, entry.BID)
		}
		bySource[entry.Source][entry.BID] = entry
	}
	for source, bid := range map[string]int64{
		"英雄天赋": 700216, "刻印": 700216, "精灵": 21011, "神器": 801001, "阵营光环": 1, "公会": 1001101, "年兽": 919101,
	} {
		if _, ok := bySource[source][bid]; !ok {
			t.Errorf("missing skill %d in %s", bid, source)
		}
	}
	if engraving := bySource["刻印"][700466]; !strings.Contains(engraving.Description, "缺少") {
		t.Fatalf("unresolved engraving reference: %+v", engraving)
	}
	missing := bySource["精灵"][23101]
	if !strings.Contains(missing.Requirement, "113010") || !strings.Contains(missing.Description, "缺少") {
		t.Fatalf("unresolved sprite reference: %+v", missing)
	}
}
