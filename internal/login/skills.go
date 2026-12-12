package login

import (
	"encoding/json"
	"net/http"
	"runtime"
	"slices"
	"strconv"

	"2droundserver/internal/game"
)

// Keep CPU available for logins while public previews run their counterfactual fights.
var previewSlots = make(chan struct{}, max(1, min(4, runtime.GOMAXPROCS(0)/2)))

func (s *Server) skillPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	select {
	case previewSlots <- struct{}{}:
		defer func() { <-previewSlots }()
	default:
		w.Header().Set("Retry-After", "1")
		http.Error(w, "训练场繁忙，请稍后重试", http.StatusTooManyRequests)
		return
	}
	if r.URL.Query().Get("roster") == "1" {
		type entry struct {
			Hero  int64  `json:"hero"`
			Name  string `json:"name"`
			Stars []int  `json:"stars"`
		}
		list := make([]entry, 0)
		for _, h := range game.GameSkillHeroes() {
			e := entry{Hero: h.BID, Name: h.Name}
			for star, skills := range h.Stars {
				if len(skills) > 0 {
					e.Stars = append(e.Stars, star)
				}
			}
			if len(e.Stars) > 0 {
				slices.Sort(e.Stars)
				list = append(list, e)
			}
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(list)
		return
	}
	bid, err := strconv.ParseInt(r.URL.Query().Get("bid"), 10, 64)
	if err != nil || bid <= 0 {
		http.Error(w, "游戏技能编号无效", http.StatusBadRequest)
		return
	}
	pub, err := s.Store.SkillPublication()
	if err != nil {
		http.Error(w, "读取技能配置失败", http.StatusInternalServerError)
		return
	}
	var training game.PreviewTraining
	if raw := r.URL.Query().Get("training"); raw != "" {
		if len(raw) > 2048 || json.Unmarshal([]byte(raw), &training) != nil || training.Validate() != nil {
			http.Error(w, "训练设置无效", http.StatusBadRequest)
			return
		}
	}
	report, err := game.PreviewGameSkill(pub.Library, bid, true, max(6, training.TargetCount), 17, training)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	data, err := report.ResponseJSON()
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(data)
}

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
	json.NewEncoder(w).Encode(map[string]any{
		"revision": pub.Revision, "skills": items, "buffs": pub.Library.BuffNames(),
		"presentation": game.NativePresentation(pub.Library), "heroStars": game.SkillGradeCorrections(),
	})
}
