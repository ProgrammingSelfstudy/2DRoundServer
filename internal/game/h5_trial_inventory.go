package game

import (
	"errors"
	"slices"
	"sort"
	"strings"
	"time"

	"2droundserver/internal/store"
)

type trialCost struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

func displayTrialCost(pairs [][2]int64) []trialCost {
	out := make([]trialCost, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, trialCost{Name: itemNames[p[0]], Count: p[1]})
	}
	return out
}

func tieredTrialSkill(family int64, tier int) string {
	for _, cost := range talent.Learn[family].Cost {
		if name := itemNames[cost[0]]; strings.HasSuffix(name, "符石") {
			grades := []string{"初级", "中级", "高级", "特级"}
			return grades[min(max(tier-1, 0), len(grades)-1)] + strings.TrimSuffix(name, "符石")
		}
	}
	return "技能 " + itoa64(family)
}

func artifactTrialSkill(id int64) string {
	for i, grade := range artTable.Skills {
		if at := slices.Index(grade, id); at >= 0 && at < len(artTable.Skills[0]) {
			return tieredTrialSkill(artTable.Skills[0][at], i+1)
		}
	}
	return "技能 " + itoa64(id)
}

func h5TrialTalents(st *store.Store, rid, selected int64) (any, error) {
	owned, err := st.PartnersOf(rid)
	if err != nil {
		return nil, err
	}
	heroes := []map[string]any{}
	var hero store.Partner
	for _, h := range owned {
		if h.Star < 6 {
			continue
		}
		heroes = append(heroes, map[string]any{"id": h.PartnerID, "name": partnerTable[h.BID].Name, "star": h.Star})
		if hero.PartnerID == 0 || h.PartnerID == selected {
			hero = h
		}
	}
	view := map[string]any{"heroes": heroes, "hero": hero.PartnerID}
	if hero.PartnerID == 0 {
		return view, nil
	}
	current := map[int64]store.Talent{}
	families := map[int64]bool{}
	for _, item := range hero.Talents {
		current[item.Pos] = item
		families[talentBase(item.SkillID)] = true
	}
	slots := []map[string]any{}
	for _, slot := range talent.Pos {
		id := current[slot.Pos].SkillID
		learned := talentUnlock(id)
		upgrade := talent.Level[id]
		name, next := "", ""
		if id != 0 {
			name = tieredTrialSkill(learned.Family, int(learned.Tier))
		}
		if upgrade.Next != 0 {
			next = tieredTrialSkill(learned.Family, int(learned.Tier)+1)
		}
		slots = append(slots, map[string]any{"pos": slot.Pos, "star": slot.Star, "open": int64(hero.Star) >= slot.Star, "skill": id,
			"name": name, "next": next, "cost": displayTrialCost(upgrade.Cost)})
	}
	options := []map[string]any{}
	keys := make([]int64, 0, len(talent.Learn))
	for id := range talent.Learn {
		keys = append(keys, id)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	for _, id := range keys {
		learn := talent.Learn[id]
		if families[id] || (len(learn.Careers) > 0 && !slices.Contains(learn.Careers, partnerTable[hero.BID].Type)) {
			continue
		}
		options = append(options, map[string]any{"id": id, "name": tieredTrialSkill(id, 1), "cost": displayTrialCost(learn.Cost)})
	}
	view["slots"], view["options"] = slots, options
	return view, nil
}

func h5TrialArtifacts(st *store.Store, rid, page int64) (any, error) {
	d, err := loadArtifacts(st, rid)
	if err != nil {
		return nil, err
	}
	const pageSize = 24
	last := max(0, (int64(len(d.Pieces))-1)/pageSize)
	page = min(max(0, page), last)
	pieces := []map[string]any{}
	skills := func(ids []int64) []string {
		names := []string{}
		for _, id := range ids {
			names = append(names, artifactTrialSkill(id))
		}
		return names
	}
	for _, a := range d.Pieces[page*pageSize : min((page+1)*pageSize, int64(len(d.Pieces)))] {
		pieces = append(pieces, map[string]any{"id": a.ID, "name": itemNames[a.Base], "hero": a.Partner,
			"skills": skills(a.Skills), "pending": skills(a.Pending), "recast": len(a.Skills) > 0 && len(artSkillCombos[a.Base]) > 0,
			"cost": displayTrialCost(pairsOf(artTable.Tiers[a.Base].RefExpend))})
	}
	formulas := []map[string]any{}
	for _, target := range []int64{10454, 10455} {
		for _, count := range []int{5, 4, 3, 2} {
			rule, ok := artTable.Compound[target][count]
			if !ok {
				continue
			}
			ids := []int64{}
			for _, p := range d.Pieces {
				if p.Pos == 0 && p.Base == rule.Materials[0] && len(p.Pending) == 0 {
					ids = append(ids, p.ID)
				}
			}
			if len(ids) >= count {
				formulas = append(formulas, map[string]any{"target": target, "name": itemNames[target], "source": itemNames[rule.Materials[0]],
					"ids": ids[:count], "chance": rule.Rate / 10, "cost": displayTrialCost(pairsOf(rule.OtherExpend))})
				break
			}
		}
	}
	return map[string]any{"pieces": pieces, "formulas": formulas, "page": page, "last": last}, nil
}

func h5TrialRedbags(st *store.Store, role *store.Role, now time.Time) (any, error) {
	guild, _, err := st.GuildOfRole(role.RID)
	if errors.Is(err, store.ErrNotFound) {
		return map[string]any{"member": false}, nil
	}
	if err != nil {
		return nil, err
	}
	book, err := loadRedbagBook(st, role.SrvID, now)
	if err != nil {
		return nil, err
	}
	daily, err := loadRedbagDay(st, role.RID, now)
	if err != nil {
		return nil, err
	}
	items, err := st.RoleItems(role.RID)
	if err != nil {
		return nil, err
	}
	bags := []map[string]any{}
	for i := len(book.Bags) - 1; i >= 0; i-- {
		bag := book.Bags[i]
		if bag.GID != guild.GID {
			continue
		}
		kind := redbagCfg[bag.Kind]
		_, left := bag.left()
		best := ""
		bestRID := bag.trialBest(now)
		for _, claim := range bag.Claims {
			if claim.RID == bestRID {
				best = claim.Name
				break
			}
		}
		bags = append(bags, map[string]any{"id": bag.ID, "sender": bag.Name, "name": kind.Name, "left": left,
			"currency": itemNames[redbagAsset(kind.Assets)], "total": bag.Val, "expires": bag.Sent + redbagLife,
			"claimed": bag.claimedBy(role.RID), "best": best})
		if len(bags) >= 50 {
			break
		}
	}
	sends := []map[string]any{}
	for index := int64(1); index <= int64(len(redbagCfg)); index++ {
		kind := redbagCfg[index]
		token, tokenName := int64(0), ""
		if len(kind.LossItem) > 0 {
			token, tokenName = items[kind.LossItem[0][0]], itemNames[kind.LossItem[0][0]]
		}
		sends = append(sends, map[string]any{"id": index, "name": kind.Name, "total": kind.Val, "currency": itemNames[redbagAsset(kind.Assets)],
			"product": 500 + index, "cents": kind.Price * 100, "token": token, "tokenName": tokenName,
			"available": max(0, kind.Limit-daily.Kind[index])})
	}
	return map[string]any{"member": true, "bags": bags, "sends": sends, "now": now.Unix(), "dailyReceived": daily.Recv}, nil
}
