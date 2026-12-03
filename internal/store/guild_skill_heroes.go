package store

import "encoding/json"

type GuildDuelLevel struct {
	Attrs map[int]int
	Skill int
}

// attachGuildSkills loads the ordinary skill levels for H5 roles. A server-wide
// roster uses the same single query. Learned skills stay with the role.
func (s *Store) attachGuildSkills(rosters map[int64][]Partner, filter string, arg any) error {
	rows, err := s.db.Query(`SELECT gs.rid,gs.career,gs.done*6+json_array_length(gs.active)
		FROM guild_skill_pve gs JOIN roles r ON r.rid=gs.rid JOIN accounts a ON a.id=r.account_id
		WHERE a.platform=? AND `+filter, PlatformH5, arg)
	if err != nil {
		return err
	}
	defer rows.Close()
	levels := make(map[int64]map[int]int)
	for rows.Next() {
		var rid int64
		var career, level int
		if err := rows.Scan(&rid, &career, &level); err != nil {
			return err
		}
		if levels[rid] == nil {
			levels[rid] = make(map[int]int)
		}
		levels[rid][career] = level
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	duels, err := s.db.Query(`SELECT gs.rid,gs.career,gs.attrs,gs.skill_lev FROM guild_skill_pvp gs
		JOIN roles r ON r.rid=gs.rid WHERE `+filter, arg)
	if err != nil {
		return err
	}
	defer duels.Close()
	duelLevels := make(map[int64]map[int]GuildDuelLevel)
	for duels.Next() {
		var rid int64
		var career int
		var raw string
		var level GuildDuelLevel
		if err := duels.Scan(&rid, &career, &raw, &level.Skill); err != nil {
			return err
		}
		if err := json.Unmarshal([]byte(raw), &level.Attrs); err != nil {
			return err
		}
		if duelLevels[rid] == nil {
			duelLevels[rid] = make(map[int]GuildDuelLevel)
		}
		duelLevels[rid][career] = level
	}
	for rid, heroes := range rosters {
		for i := range heroes {
			heroes[i].GuildSkillLevels = levels[rid]
			heroes[i].GuildDuelLevels = duelLevels[rid]
		}
	}
	return duels.Err()
}
