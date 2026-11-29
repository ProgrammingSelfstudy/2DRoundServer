package store

import (
	"database/sql"
	"encoding/json"
	"errors"

	"2droundserver/internal/skillbook"
)

type SkillPublication struct {
	Revision int64
	Library  *skillbook.Library
}

// Admin and gateway can be separate processes. The revision is read from SQLite
// at fight setup, while the validated definitions are shared across that revision.
func (s *Store) SkillPublication() (SkillPublication, error) {
	s.skillMu.Lock()
	defer s.skillMu.Unlock()
	var revision int64
	if err := s.db.QueryRow("SELECT COALESCE(MAX(revision),0) FROM skill_publications").Scan(&revision); err != nil {
		return SkillPublication{}, err
	}
	if s.skillVersion.Library != nil && s.skillVersion.Revision == revision {
		return s.skillVersion, nil
	}
	var lib *skillbook.Library
	var err error
	if revision == 0 {
		lib, err = skillbook.Default()
	} else {
		var raw []byte
		if err = s.db.QueryRow("SELECT definition FROM skill_publications WHERE revision=?", revision).Scan(&raw); err == nil {
			lib, err = skillbook.Decode(raw)
		}
	}
	if err != nil {
		return SkillPublication{}, err
	}
	s.skillVersion = SkillPublication{revision, lib}
	return s.skillVersion, nil
}

func (s *Store) PublishSkills(base int64, lib *skillbook.Library, actor string) (int64, error) {
	raw, err := json.Marshal(lib)
	if err != nil {
		return 0, err
	}
	var rev int64
	err = s.db.QueryRow(`INSERT INTO skill_publications(revision,definition,published_by,published_at)
		SELECT ?,?,?,? WHERE COALESCE((SELECT MAX(revision) FROM skill_publications),0)=? RETURNING revision`, base+1, string(raw), actor, s.unix(), base).Scan(&rev)
	if errors.Is(err, sql.ErrNoRows) || err != nil && isUnique(err) {
		return 0, ErrConflict
	}
	return rev, err
}
