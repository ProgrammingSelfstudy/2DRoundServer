package skillbook

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
)

//go:embed config.json
var seed []byte

// Library is an immutable publication. Bindings use the game's existing skill IDs
// (and their animation resources). A skill without a binding is available to preview.
type Library struct {
	Config   *Config          `json:"config"`
	Bindings map[int64]string `json:"bindings"`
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

// Edit copies the mutable collections so an in-flight fight keeps its original revision.
func (l *Library) Edit(skill Skill, bid int64) (*Library, error) {
	if strings.TrimSpace(skill.Name) == "" {
		return nil, errors.New("请输入技能名称")
	}
	idx := slices.IndexFunc(l.Config.Skills, func(s Skill) bool { return s.ID == skill.ID })
	if idx < 0 {
		return nil, errors.New("技能不存在")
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
	out := &Library{Config: &cfg, Bindings: map[int64]string{}}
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
