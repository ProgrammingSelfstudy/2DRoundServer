package game

import (
	_ "embed"
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"sync"
)

//go:embed data/skill_art.json
var skillArtJSON []byte

// Indexes correspond to the cells in the admin's two thumbnail sheets.
type SkillArtwork struct {
	Columns int      `json:"columns"`
	Heroes  []int64  `json:"heroes"`
	Icons   []string `json:"icons"`
}

type skillArtCatalog struct {
	SkillArtwork
	Defaults  map[int64]string   `json:"defaults"`
	HeroStars map[string][]int64 `json:"heroStars"`
}

var skillArt = sync.OnceValue(func() skillArtCatalog {
	var art skillArtCatalog
	if err := json.Unmarshal(skillArtJSON, &art); err != nil {
		panic(err)
	}
	return art
})

func GameSkillArtwork() SkillArtwork { return skillArt().SkillArtwork }

// SkillGradeCorrections supplies only the skill lists missing or different in the packaged H5.
func SkillGradeCorrections() map[string][]int64 { return skillArt().HeroStars }

func KnownSkillIcon(icon string) bool {
	_, ok := slices.BinarySearch(skillArt().Icons, icon)
	return ok
}

type SkillHero struct {
	BID         int64           `json:"bid"`
	Name        string          `json:"name"`
	Camp        int             `json:"camp"`
	InitialStar int             `json:"initialStar"`
	Stars       map[int][]int64 `json:"stars"`
}

// Preserve the actual slot order for each hero and star, including repeated skill IDs across stars.
var GameSkillHeroes = sync.OnceValue(func() []SkillHero {
	heroes := make([]SkillHero, 0, len(partnerTable))
	for bid, partner := range partnerTable {
		hero := SkillHero{bid, partner.Name, partner.Camp, partner.InitStar, make(map[int][]int64)}
		for grade, row := range partner.Stars {
			star, err := strconv.Atoi(grade)
			if err != nil {
				continue
			}
			ids := make([]int64, 0, len(row.Skills))
			for _, entry := range row.Skills {
				if _, ok := skillTable[entry[1]]; ok {
					ids = append(ids, entry[1])
				}
			}
			hero.Stars[star] = ids
		}
		heroes = append(heroes, hero)
	}
	sort.Slice(heroes, func(i, j int) bool { return heroes[i].BID < heroes[j].BID })
	return heroes
})
