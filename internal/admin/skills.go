package admin

import (
	"errors"
	"net/http"
	"runtime"
	"slices"
	"strings"

	"2droundserver/internal/game"
	"2droundserver/internal/skillbook"
	"2droundserver/internal/store"
)

type skillChange struct {
	Passives []struct {
		BID      int64            `json:"bid"`
		Template string           `json:"template"`
		Skill    *skillbook.Skill `json:"skill"`
	} `json:"passiveDrafts,omitempty"`
	Training game.PreviewTraining    `json:"training,omitempty"`
	Native   bool                    `json:"native,omitempty"`
	Tuning   *skillbook.NativeTuning `json:"tuning,omitempty"`
	Revision int64                   `json:"revision"`
	Template string                  `json:"template,omitempty"`
	Skill    skillbook.Skill         `json:"skill"`
	BID      int64                   `json:"bid"`
	Targets  int                     `json:"targets"`
	Seed     int64                   `json:"seed"`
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
		"bindings": v.Library.Bindings, "slots": game.GameSkillSlots(), "descriptions": desc, "gameURL": cfg["h5_game_url"], "frameOrigin": h5FrameOrigin(cfg["h5_game_url"]),
		"heroes": game.GameSkillHeroes(), "art": game.GameSkillArtwork(), "presentation": v.Library.Presentation,
		"native": game.PublishedNative(v.Library), "nativeDescriptions": game.NativeDescriptions(v.Library)})
}

func (s *Server) skillSources(w http.ResponseWriter, r *http.Request, p *principal) {
	writeJSON(w, 200, map[string]any{"items": game.SkillSourceCatalog()})
}

func (s *Server) setNativeSkill(w http.ResponseWriter, r *http.Request, p *principal) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var q struct {
		Revision int64                   `json:"revision"`
		Tuning   *skillbook.NativeTuning `json:"tuning"`
	}
	if !decode(w, r, &q) {
		return
	}
	if q.Tuning == nil {
		fail(w, 422, "请填写技能主效果配置")
		return
	}
	v, err := s.Store.SkillPublication()
	if err != nil {
		internalErr(w, s, err)
		return
	}
	if q.Revision != v.Revision {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	next, err := game.TuneNativeSkill(v.Library, id, q.Tuning)
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	rev, err := s.Store.PublishSkills(q.Revision, next, p.Admin.Username)
	if errors.Is(err, store.ErrConflict) {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	if err != nil {
		internalErr(w, s, err)
		return
	}
	s.audit(r, p, "skill.native", r.PathValue("id"), map[string]any{"revision": rev, "tuning": q.Tuning})
	writeJSON(w, 200, map[string]any{"revision": rev, "native": game.PublishedNative(next), "nativeDescriptions": game.NativeDescriptions(next)})
}

func (s *Server) setSkillPresentation(w http.ResponseWriter, r *http.Request, p *principal) {
	bid, ok := pathID(w, r)
	if !ok {
		return
	}
	slot, err := game.FindGameSkill(bid)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	var change struct {
		Revision int64 `json:"revision"`
		skillbook.SkillPresentation
	}
	if !decode(w, r, &change) {
		return
	}
	display := change.SkillPresentation
	display.Description = strings.TrimSpace(display.Description)
	if display.Icon == slot.Icon {
		display.Icon = ""
	}
	if display.Icon != "" && !game.KnownSkillIcon(display.Icon) {
		fail(w, 422, "请选择图标库中已有的技能图标")
		return
	}
	current, err := s.Store.SkillPublication()
	if err != nil {
		internalErr(w, s, err)
		return
	}
	if current.Revision != change.Revision {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	next := current.Library.WithPresentation(bid, display)
	revision, err := s.Store.PublishSkills(change.Revision, next, p.Admin.Username)
	if errors.Is(err, store.ErrConflict) {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	if err != nil {
		internalErr(w, s, err)
		return
	}
	s.audit(r, p, "skill.presentation", r.PathValue("id"), map[string]any{"revision": revision})
	writeJSON(w, 200, map[string]any{"revision": revision, "presentation": display})
}

func writeSkillReplay(w http.ResponseWriter, replay game.SkillReplay) {
	data, err := replay.ResponseJSON()
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(data)
}

var skillPreviewSlots = make(chan struct{}, max(1, min(4, runtime.GOMAXPROCS(0)/2)))

func (s *Server) editSkill(w http.ResponseWriter, r *http.Request, p *principal) {
	if r.URL.Path == "/api/skills/preview" {
		select {
		case skillPreviewSlots <- struct{}{}:
			defer func() { <-skillPreviewSlots }()
		default:
			w.Header().Set("Retry-After", "1")
			fail(w, http.StatusTooManyRequests, "训练场繁忙，请稍后重试")
			return
		}
	}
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
	base := v.Library
	for _, draft := range q.Passives {
		if r.URL.Path != "/api/skills/preview" || len(q.Passives) > 10 || !slices.Contains(q.Training.Passives, draft.BID) {
			fail(w, 422, "被动草稿须属于本次训练")
			return
		}
		if _, err := game.SkillSlot(draft.BID, "passive"); err != nil {
			fail(w, 422, err.Error())
			return
		}
		if draft.Skill == nil {
			base = base.RestoreSlot(draft.BID)
			continue
		}
		if draft.Skill.Kind != "passive" {
			fail(w, 422, "请选择被动技能模板")
			return
		}
		base, err = base.EditSlot(draft.BID, draft.Template, *draft.Skill)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
	}
	if q.Native {
		if r.URL.Path != "/api/skills/preview" || q.Template != "" {
			fail(w, 400, "原有规则仅用于技能预览")
			return
		}
		if q.Tuning != nil {
			base, err = game.TuneNativeSkill(base.RestoreSlot(q.BID), q.BID, q.Tuning)
			if err != nil {
				fail(w, 422, err.Error())
				return
			}
		}
		report, err := game.PreviewGameSkill(base, q.BID, false, q.Targets, q.Seed, q.Training)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		writeSkillReplay(w, report)
		return
	}
	if q.BID > 0 {
		if _, err := game.SkillSlot(q.BID, q.Skill.Kind); err != nil {
			fail(w, 422, err.Error())
			return
		}
	}
	slotRoute := r.Pattern == "PUT /api/skills/slots/{id}/rule"
	if r.Method == "PUT" && slotRoute != (q.Template != "") {
		fail(w, 400, "模板或技能槽不匹配")
		return
	}
	if slotRoute {
		id, ok := pathID(w, r)
		if !ok {
			return
		}
		if id != q.BID {
			fail(w, 400, "游戏技能编号不一致")
			return
		}
	}
	var lib *skillbook.Library
	if q.Template != "" {
		lib, err = base.EditSlot(q.BID, q.Template, q.Skill)
		if err == nil {
			q.Skill = *lib.Find(lib.Bindings[q.BID])
		}
	} else {
		lib, err = base.Edit(q.Skill, q.BID)
	}
	if err != nil {
		fail(w, 422, err.Error())
		return
	}
	desc := lib.Describe(q.Skill)
	if r.Method == "PUT" {
		if !slotRoute && r.PathValue("id") != q.Skill.ID {
			fail(w, 400, "技能 ID 不一致")
			return
		}
		if err := game.ValidateSkillOpening(lib); err != nil {
			fail(w, 422, err.Error())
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
		writeJSON(w, 200, map[string]any{"revision": rev, "description": desc, "skill": q.Skill})
		return
	}
	if r.URL.Path == "/api/skills/preview" {
		replay, err := game.PreviewSkill(lib, q.Skill, q.BID, q.Targets, q.Seed, q.Training)
		if err != nil {
			fail(w, 422, err.Error())
			return
		}
		writeSkillReplay(w, replay)
		return
	}
	writeJSON(w, 200, desc)
}

func (s *Server) restoreSkillRule(w http.ResponseWriter, r *http.Request, p *principal) {
	bid, ok := pathID(w, r)
	if !ok {
		return
	}
	var change struct {
		Revision int64 `json:"revision"`
	}
	if !decode(w, r, &change) {
		return
	}
	current, err := s.Store.SkillPublication()
	if err != nil {
		internalErr(w, s, err)
		return
	}
	if current.Revision != change.Revision {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	if current.Library.Bindings[bid] == "" {
		fail(w, 422, "该技能已在使用原有规则")
		return
	}
	rev, err := s.Store.PublishSkills(change.Revision, current.Library.RestoreSlot(bid), p.Admin.Username)
	if errors.Is(err, store.ErrConflict) {
		fail(w, 409, "技能配置已更新，请重新载入后再编辑")
		return
	}
	if err != nil {
		internalErr(w, s, err)
		return
	}
	s.audit(r, p, "skill.restore", r.PathValue("id"), map[string]any{"revision": rev})
	writeJSON(w, 200, map[string]any{"revision": rev})
}
