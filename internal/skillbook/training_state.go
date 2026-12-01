package skillbook

import "encoding/json"

// Save only runtime state in the server's training snapshot. Configuration and
// stat formulas are always resolved from the current draft or publication.
type shieldShare struct {
	Source string
	Owner  int
	Size   int64
}
type savedUnit struct {
	Shares     []shieldShare
	Team, Cell int
	Shield     int64
	Status     []savedStatus
	Last       map[string]int
	Uses       map[string][4]int
}
type savedStatus struct {
	Source       string
	Owner        int
	ID           string
	Left, Stacks int
	Atk          int64
}
type savedRuntime struct {
	Round int
	Units []savedUnit
}

func (r *Runtime) TrainingState() []byte {
	s := savedRuntime{Round: r.b.round}
	for _, u := range r.b.units {
		v := savedUnit{Team: u.team, Cell: u.cell, Shield: u.shield, Shares: u.trainingShields, Last: u.last, Uses: map[string][4]int{}}
		for _, a := range u.status {
			v.Status = append(v.Status, savedStatus{Source: a.source, Owner: a.owner, ID: a.def.ID, Left: a.left, Stacks: a.stacks, Atk: a.atk})
		}
		for k, a := range u.uses {
			v.Uses[k] = [4]int{a.action, a.round, a.battle, a.last}
		}
		s.Units = append(s.Units, v)
	}
	raw, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return raw
}
func (r *Runtime) RestoreTrainingState(raw []byte) {
	var s savedRuntime
	if json.Unmarshal(raw, &s) != nil {
		return
	}
	r.b.round = s.Round
	for _, u := range r.b.units {
		for _, v := range s.Units {
			if u.team != v.Team || u.cell != v.Cell {
				continue
			}
			u.shield = v.Shield
			for _, share := range v.Shares {
				if r.keepTrainingEffect(share.Source, share.Owner) {
					u.trainingShields = append(u.trainingShields, share)
				} else {
					u.shield -= share.Size
				}
			}
			u.last = v.Last
			for _, a := range v.Status {
				if d := r.b.states[a.ID]; d != nil && r.keepTrainingEffect(a.Source, a.Owner) {
					u.status = append(u.status, &active{source: a.Source, owner: a.Owner, def: d, left: a.Left, stacks: a.Stacks, atk: a.Atk})
				}
			}
			for k, a := range v.Uses {
				u.uses[k] = &usage{a[0], a[1], a[2], a[3]}
			}
			break
		}
	}
}

func (r *Runtime) keepTrainingEffect(id string, owner int) bool {
	skill := r.b.skills[0][id]
	if skill == nil || skill.Kind != "passive" {
		return true
	}
	for i, unit := range r.b.units {
		if owner != 0 && owner != i+1 {
			continue
		}
		for _, source := range unit.skills {
			if source.ID == id {
				return true
			}
		}
	}
	return false
}
func (f *fighter) absorb(damage int64) int64 {
	used := min(damage, f.shield)
	f.shield -= used
	left := used
	for len(f.trainingShields) > 0 && left > 0 {
		s := &f.trainingShields[0]
		n := min(left, s.Size)
		s.Size -= n
		left -= n
		if s.Size == 0 {
			f.trainingShields = f.trainingShields[1:]
		}
	}
	return used
}
