package game

import (
	_ "embed"
	"encoding/json"
	"fmt"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

const h5MinHeroStar = 5

func h5HeroEligible(bid int64, star int) bool {
	_, known := partnerTable[bid]
	return known && star >= h5MinHeroStar
}

func visiblePartner(p store.Partner, h5 bool) bool {
	if h5 {
		return h5HeroEligible(p.BID, p.Star)
	}
	_, known := partnerTable[p.BID]
	return known
}

func playablePartners(heroes []store.Partner, h5 bool) []store.Partner {
	if h5 {
		return visiblePartners(heroes, true)
	}
	return heroes
}

func rolePlayablePartners(st *store.Store, rid int64, heroes []store.Partner, h5 bool) ([]store.Partner, error) {
	if !h5 {
		return heroes, nil
	}
	original, err := hasOriginalOnboarding(st, rid)
	if err != nil {
		return nil, err
	}
	if !original {
		return visiblePartners(heroes, true), nil
	}
	out := make([]store.Partner, 0, len(heroes))
	for _, p := range heroes {
		if h5HeroEligible(p.BID, p.Star) || originalOnboardingHero(p.BID) {
			out = append(out, p)
		}
	}
	return out, nil
}

func sessionOriginalHero(s *gateway.Session, st *store.Store, bid int64) bool {
	if !originalOnboardingHero(bid) || s.Role() == nil {
		return false
	}
	original, _ := hasOriginalOnboarding(st, s.Role().RID)
	return original
}

func visibleSessionPartner(s *gateway.Session, st *store.Store, p store.Partner) bool {
	return visiblePartner(p, isH5RoleSession(s)) || sessionOriginalHero(s, st, p.BID)
}

// The list handlers filter their query results. Apply the same star floor to
// roster pushes, including changes sent by summons, resonance and admin grants.
func registerH5RosterPushFilters(r *gateway.Router, st *store.Store) {
	r.FilterSend(11001, func(s *gateway.Session, msg proto.Message) proto.Message {
		if !isH5RoleSession(s) {
			return msg
		}
		partners := msg.Arr("partners")
		visible := make([]proto.Message, 0, len(partners))
		for _, p := range partners {
			if h5HeroEligible(p.Int("bid"), int(p.Int("star"))) || sessionOriginalHero(s, st, p.Int("bid")) {
				visible = append(visible, p)
			}
		}
		if len(visible) == 0 {
			return nil
		}
		return proto.Message{"partners": visible}
	})
	r.FilterSend(11002, func(s *gateway.Session, msg proto.Message) proto.Message {
		if isH5RoleSession(s) && !h5HeroEligible(msg.Int("bid"), int(msg.Int("star"))) && !sessionOriginalHero(s, st, msg.Int("bid")) {
			return nil
		}
		return msg
	})
}

// The non-empty limits in the recovered data_partner_brach are minimum stars.
// The grouped rows apply to every career for the listed break ID and stage.
//
//go:embed data/h5_partner_break_limits.json
var h5BreakLimitsJSON []byte

var h5BreakLimits = func() map[int]map[int]int {
	var limits map[int]map[int]int
	if err := json.Unmarshal(h5BreakLimitsJSON, &limits); err != nil || len(limits) == 0 {
		panic("game: bad h5_partner_break_limits.json")
	}
	return limits
}()

func breakDenial(p store.Partner, next brachStep, h5 bool) string {
	if !next.Limit {
		return ""
	}
	if minStar := h5BreakLimits[partnerTable[p.BID].BreakID][p.BreakLev+1]; h5 && minStar > 0 {
		if p.Star < minStar {
			return fmt.Sprintf("英雄达到%d星后可进阶", minStar)
		}
		return ""
	}
	return "该突破暂未开放"
}

// In H5 the roster starts at five stars. A named five-star material whose
// base starts below five becomes one same-camp five-star slot. It can still
// be filled by an existing promoted copy of that base or a matching soul.
func h5StarRecipe(row starInfo) starInfo {
	specific := make([][3]int64, 0, len(row.Fodder))
	camps := append([][3]int64(nil), row.CampFodder...)
	for _, f := range row.Fodder {
		base, ok := partnerTable[f[0]]
		if f[1] == h5MinHeroStar && ok && base.InitStar < h5MinHeroStar {
			camps = append(camps, [3]int64{int64(base.Camp), f[1], f[2]})
		} else {
			specific = append(specific, f)
		}
	}
	row.Fodder, row.CampFodder = specific, camps
	return row
}
