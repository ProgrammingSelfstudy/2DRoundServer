package skillbook

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
)

//go:embed config.json
var seed []byte

// Library is an immutable publication. Bindings use the game's existing skill IDs
// (and their animation resources). A skill without a binding is available to preview.
type Library struct {
	Config       *Config                     `json:"config"`
	Bindings     map[int64]string            `json:"bindings"`
	Native       map[int64]NativeTuning      `json:"native,omitempty"`
	Presentation map[int64]SkillPresentation `json:"presentation,omitempty"`
}

// SkillPresentation follows a game skill grade even when its combat rule is the native one.
type SkillPresentation struct {
	Icon        string `json:"icon,omitempty"`
	Description string `json:"description,omitempty"`
}

func (l *Library) WithPresentation(bid int64, p SkillPresentation) *Library {
	next := *l
	next.Presentation = maps.Clone(l.Presentation)
	if p == (SkillPresentation{}) {
		delete(next.Presentation, bid)
	} else {
		if next.Presentation == nil {
			next.Presentation = make(map[int64]SkillPresentation)
		}
		next.Presentation[bid] = p
	}
	return &next
}

func Default() (*Library, error) {
	config, err := Parse(seed)
	return &Library{Config: config, Bindings: map[int64]string{}}, err
}

func (l *Library) Find(id string) *Skill {
	for i := range l.Config.Skills {
		if l.Config.Skills[i].ID == id {
			return &l.Config.Skills[i]
		}
	}
	return nil
}

func (l *Library) Binding(id string) int64 {
	for bid, key := range l.Bindings {
		if key == id {
			return bid
		}
	}
	return 0
}

// These limits apply when editing. Older publications can still be opened and corrected.
func validateDraftSize(skill Skill) error {
	if !utf8.ValidString(skill.Name) || strings.TrimSpace(skill.Name) == "" || len(skill.Name) > 64 || strings.ContainsAny(skill.Name, "\r\n\t") {
		return errors.New("技能名称须为 1 至 64 字节的单行文字")
	}
	if len(skill.Targets) > 16 || len(skill.Effects) > 32 || len(skill.Mods) > 32 {
		return errors.New("单个技能最多支持 16 个目标组、32 个效果和 32 个属性修正")
	}
	if len(skill.Desc) > 4096 || len(skill.Note) > 4096 {
		return errors.New("技能描述或备注超过 4096 字节")
	}
	for _, group := range skill.Targets {
		if len(group.ID) > 64 {
			return errors.New("目标组名称不能超过 64 字节")
		}
	}
	return nil
}

// Edit copies the mutable collections so an in-flight fight keeps its original revision.
func (l *Library) Edit(skill Skill, bid int64) (*Library, error) {
	if err := validateDraftSize(skill); err != nil {
		return nil, err
	}
	idx := slices.IndexFunc(l.Config.Skills, func(s Skill) bool { return s.ID == skill.ID })
	if idx < 0 {
		return nil, errors.New("技能不存在")
	}
	if l.Config.Skills[idx].Template != "" || skill.Template != "" {
		return nil, errors.New("请在英雄技能详情中修改专属规则")
	}
	if other := l.Bindings[bid]; bid != 0 && other != "" && other != skill.ID {
		return nil, fmt.Errorf("游戏技能 %d 已绑定到 %s", bid, other)
	}
	cfg := *l.Config
	cfg.Skills = slices.Clone(cfg.Skills)
	cfg.Skills[idx] = skill
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	out := &Library{Config: &cfg, Bindings: map[int64]string{}, Presentation: l.Presentation, Native: l.Native}
	for b, k := range l.Bindings {
		if k != skill.ID {
			out.Bindings[b] = k
		}
	}
	if bid != 0 {
		out.Bindings[bid] = skill.ID
	}
	return out, nil
}

// EditSlot copies a template into the native skill grade. Other bindings, templates
// and any battles still using the previous publication keep their own definitions.
func (l *Library) EditSlot(bid int64, template string, skill Skill) (*Library, error) {
	source := l.Find(template)
	if bid <= 0 || source == nil || source.Template != "" || source.Kind != skill.Kind {
		return nil, errors.New("请选择同类型的技能模板")
	}
	if err := validateDraftSize(skill); err != nil {
		return nil, err
	}
	skill.ID = fmt.Sprintf("hero_slot_%d", bid)
	skill.Template = template
	cfg := *l.Config
	cfg.Skills = slices.Clone(cfg.Skills)
	idx := slices.IndexFunc(cfg.Skills, func(s Skill) bool { return s.ID == skill.ID })
	if idx < 0 {
		cfg.Skills = append(cfg.Skills, skill)
	} else {
		cfg.Skills[idx] = skill
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	out := *l
	out.Config = &cfg
	out.Bindings = maps.Clone(l.Bindings)
	if out.Bindings == nil {
		out.Bindings = make(map[int64]string)
	}
	out.Bindings[bid] = skill.ID
	return &out, nil
}

func (l *Library) RestoreSlot(bid int64) *Library {
	out := *l
	out.Bindings = maps.Clone(l.Bindings)
	delete(out.Bindings, bid)
	return &out
}

func Decode(raw []byte) (*Library, error) {
	var l Library
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	if l.Config == nil {
		return nil, errors.New("empty skill publication")
	}
	if err := l.Config.Validate(); err != nil {
		return nil, err
	}
	return &l, nil
}

// Authored statuses occupy a distinct range of presentation IDs. Both sides
// receive the corresponding names from the same publication.
func StatusBID(i int) int64 { return 900000 + int64(i) }
func (l *Library) BuffNames() map[int64][]any {
	out := map[int64][]any{}
	for i, b := range l.Config.Statuses {
		polarity := 2
		if b.Good {
			polarity = 1
		}
		out[StatusBID(i)] = []any{b.Name, polarity}
	}
	return out
}
