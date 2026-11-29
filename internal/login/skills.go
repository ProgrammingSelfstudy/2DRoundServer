package login

import (
	"encoding/json"
	"net/http"
)

func (s *Server) skillDescriptions(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	pub, err := s.Store.SkillPublication()
	if err != nil {
		http.Error(w, "skill configuration unavailable", 500)
		return
	}
	type entry struct {
		Name        string `json:"name"`
		Description string `json:"description"`
		First       int    `json:"first"`
		Cooldown    int    `json:"cooldown"`
	}
	items := map[int64]entry{}
	for bid, id := range pub.Library.Bindings {
		if sk := pub.Library.Find(id); sk != nil {
			items[bid] = entry{sk.Name, pub.Library.Describe(*sk).Text, sk.FirstRound, sk.Cooldown}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(map[string]any{"revision": pub.Revision, "skills": items, "buffs": pub.Library.BuffNames()})
}
