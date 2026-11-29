package admin

import (
	"errors"
	"net/http"

	"2droundserver/internal/game"
	"2droundserver/internal/skillbook"
	"2droundserver/internal/store"
)

type skillChange struct {
	Revision int64           `json:"revision"`
	Skill    skillbook.Skill `json:"skill"`
	BID      int64           `json:"bid"`
	Targets  int             `json:"targets"`
	Seed     int64           `json:"seed"`
}

func (s *Server) skills(w http.ResponseWriter, r *http.Request, p *principal) {
	v, err := s.Store.SkillPublication()
	if err != nil {
		fail(w, 500, "读取技能配置失败")
		return
	}
	desc := map[string]skillbook.Description{}
	for _, skill := range v.Library.Config.Skills {
		desc[skill.ID] = v.Library.Describe(skill)
	}
	cfg, err := s.Store.ClientConfig("h5")
	if err != nil {
		fail(w, 500, "读取 H5 入口失败")
		return
	}
	writeJSON(w, 200, map[string]any{"revision": v.Revision, "skills": v.Library.Config.Skills, "units": v.Library.Config.Units, "statuses": v.Library.Config.Statuses,
		"bindings": v.Library.Bindings, "slots": game.GameSkillSlots(), "descriptions": desc, "gameURL": cfg["h5_game_url"]})
}
func (s *Server) editSkill(w http.ResponseWriter, r *http.Request, p *principal) {
	var q skillChange
	if !decode(w, r, &q) {
		return
	}
	v, err := s.Store.SkillPublication()
	if err != nil {
		fail(w, 500, "读取技能配置失败")
		return
	}
	if q.Revision != v.Revision {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	if q.BID < 0 {
		fail(w, 422, "游戏技能编号无效")
		return
	}
	if q.BID > 0 {
		if _, err := game.SkillSlot(q.BID, q.Skill.Kind); err != nil {
			fail(w, 422, err.Error())
			return
		}
	}
	lib, err := v.Library.Edit(q.Skill, q.BID)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	desc := lib.Describe(q.Skill)
	if r.Method == "PUT" {
		if r.PathValue("id") != q.Skill.ID {
			fail(w, 400, "技能 ID 不一致")
			return
		}
		rev, err := s.Store.PublishSkills(q.Revision, lib, p.Admin.Username)
		if errors.Is(err, store.ErrConflict) {
			fail(w, 409, "技能配置已更新，请重新载入后再编辑")
			return
		}
		if err != nil {
			fail(w, 500, "发布技能失败")
			return
		}
		s.audit(r, p, "skill.publish", q.Skill.ID, map[string]any{"revision": rev, "bid": q.BID})
		writeJSON(w, 200, map[string]any{"revision": rev, "description": desc})
		return
	}
	if r.URL.Path == "/api/skills/preview" {
		replay, err := game.PreviewSkill(lib, q.Skill, q.BID, q.Targets, q.Seed)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		writeJSON(w, 200, replay)
		return
	}
	writeJSON(w, 200, desc)
}
