package game

import (
	_ "embed"
	"encoding/json"
	"errors"
	"math/rand"
	"sort"
	"time"

	"2droundserver/internal/gateway"
	"2droundserver/internal/proto"
	"2droundserver/internal/store"
)

// summon.json is the client's hero summon table (tools/extract_summon.py): per
// group the costs, the bonus per summon and the pool (hero base id and its
// chance in percent, as the client displays it).
//
//go:embed data/summon.json
var summonJSON []byte

type summonGroup struct {
	Name               string
	DrawList           []int64
	ItemOnce, ItemFive [][2]int64 // the group's summon item for 1 / 10 draws
	ExtOnce, ExtFive   [][2]int64 // its second item
	ExchOnce, ExchFive [][2]int64 // the currency price for 1 / 10 draws
	GainOnce, GainFive [][2]int64 // the currency bought along with a priced summon
	HeroGain           [][2]int64 // paid back per draw (summon points)
	Pool               [][2]float64
}

var summonTable = func() map[int64]*summonGroup {
	var f struct {
		Groups map[int64]struct {
			Name     string       `json:"name"`
			DrawList []int64      `json:"draw_list"`
			ItemOnce [][2]int64   `json:"item_once"`
			ItemFive [][2]int64   `json:"item_five"`
			ExtOnce  [][2]int64   `json:"ext_item_once"`
			ExtFive  [][2]int64   `json:"ext_item_five"`
			ExchOnce [][2]int64   `json:"exchange_once"`
			ExchFive [][2]int64   `json:"exchange_five"`
			GainOnce [][2]int64   `json:"exchange_once_gain"`
			GainFive [][2]int64   `json:"exchange_five_gain"`
			HeroGain [][2]int64   `json:"recruit_hero_gain"`
			Pool     [][2]float64 `json:"pool"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(summonJSON, &f); err != nil || len(f.Groups) == 0 {
		panic("game: bad summon.json")
	}
	out := map[int64]*summonGroup{}
	for id, g := range f.Groups {
		out[id] = &summonGroup{g.Name, g.DrawList, g.ItemOnce, g.ItemFive, g.ExtOnce, g.ExtFive, g.ExchOnce, g.ExchFive, g.GainOnce, g.GainFive, g.HeroGain, g.Pool}
	}
	return out
}()

// Summon kinds in 23201's recruit_type (from the client's calls).
const (
	summonFree     = 1
	summonExchange = 3 // pay the group's currency price, which also buys a currency bonus
	summonItem     = 4 // the group's summon item
	summonExtItem  = 5 // the group's second item, or the points of the points group
)

// In the 23201 answer, `flag` says which config the result window reads: 0 is the
// normal summon table (RecruitData). The holiday summons use 1-3.

// freeSummonGroups are the groups with a daily free single draw: the original server's
// 23200 (captured 2026-10-21) offers one in the basic (100) and the advanced (300) summon,
// none in the friendship summon (200).
var freeSummonGroups = map[int64]bool{100: true, 300: true}

// freeResetHour is the hour of the China-time day at which the free draws come back: the
// original sends free_cd_end = 05:00 of the next day after a free draw.
const freeResetHour = 5

// summonDay is the free-draw day a moment belongs to (YYYYMMDD, days turn at freeResetHour).
func summonDay(t time.Time) int64 { return dayKey(t.Add(-freeResetHour * time.Hour)) }

// nextFreeReset is the moment the free draws come back next.
func nextFreeReset(t time.Time) time.Time {
	return dayStart(t.Add(-freeResetHour*time.Hour)).AddDate(0, 0, 1).Add(freeResetHour * time.Hour)
}

// summonRand is the random source of a draw (a test replaces it).
var summonRand = rand.Float64

// pickHero draws one hero base id from the pool by its chances.
func pickHero(g *summonGroup, r float64) int64 {
	return pickWeightedHero(g.Pool, r)
}

func pickWeightedHero(pool [][2]float64, roll float64) int64 {
	total := 0.0
	for _, entry := range pool {
		total += entry[1]
	}
	slot := roll * total
	for _, entry := range pool {
		if slot < entry[1] {
			return int64(entry[0])
		}
		slot -= entry[1]
	}
	return int64(pool[len(pool)-1][0])
}

// summonCost works out what a summon of `times` draws with this payment kind
// costs, what it pays back besides the heroes, and why it cannot go ahead.
func summonCost(g *summonGroup, times, kind int64) (spend, gain []sellGain, msg string) {
	ten := times > 1
	conv := func(l [][2]int64) (out []sellGain) {
		for _, e := range l {
			out = append(out, sellGain{e[0], e[1]})
		}
		return
	}
	pick := func(once, five [][2]int64) []sellGain {
		if ten {
			return conv(five)
		}
		return conv(once)
	}
	switch kind {
	case summonItem:
		spend = pick(g.ItemOnce, g.ItemFive)
	case summonExtItem:
		spend = pick(g.ExtOnce, g.ExtFive)
		if len(spend) == 0 { // the points group has only an exchange price
			spend = pick(g.ExchOnce, g.ExchFive)
		}
	case summonExchange:
		spend = pick(g.ExchOnce, g.ExchFive)
		gain = pick(g.GainOnce, g.GainFive)
	}
	if len(spend) == 0 {
		return nil, nil, "该召唤方式暂不可用"
	}
	return spend, gain, ""
}

// RegisterSummon registers the hero summon: 23200 (state), 23201 (summon) and
// 23202 (state of one group).
func RegisterSummon(r *gateway.Router, st *store.Store) {
	kv := func(key, val int64) proto.Message { return proto.Message{"key": key, "val": val, "str_val": ""} }
	// freeLeft says whether the group's free summon is still there today.
	freeLeft := func(now time.Time, rid, group int64) (bool, error) {
		if !freeSummonGroups[group] {
			return false, nil
		}
		used, err := st.FreeSummonUsed(rid, group, summonDay(now))
		return !used, err
	}
	// freeState supplies the cooldown after today's free single has been used.
	freeState := func(now time.Time, group int64, free bool) proto.Message {
		if free || !freeSummonGroups[group] {
			return proto.Message{"group_id": group, "free_cd_end": 0, "free_times": b2i(free)}
		}
		return proto.Message{"group_id": group, "free_cd_end": nextFreeReset(now).Unix(), "free_times": 0}
	}
	state := func(now time.Time, rid int64, groups []int64) ([]proto.Message, error) {
		out := []proto.Message{}
		for _, id := range groups {
			free, err := freeLeft(now, rid, id)
			if err != nil {
				return nil, err
			}
			// one entry per draw size the group offers; kv key 4 = free summons left (only the
			// single draw can be free), key 5 = when that free draw returns after it was used.
			cooldown := freeState(now, id, free).Int("free_cd_end")
			draws := []proto.Message{}
			if g, ok := summonTable[id]; ok {
				sizes := append([]int64(nil), g.DrawList...)
				sort.Slice(sizes, func(i, j int) bool { return sizes[i] > sizes[j] }) // the original lists 10 before 1
				for _, t := range sizes {
					left, end := int64(0), int64(0)
					if t == 1 {
						left, end = int64(b2i(free)), cooldown
					}
					draws = append(draws, proto.Message{"times": t, "kv_list": []proto.Message{kv(4, left), kv(5, end)}})
				}
			}
			out = append(out, proto.Message{"group_id": id, "draw_list": draws})
		}
		return out, nil
	}
	groupIDs := func() []int64 { return []int64{100, 200, 300, 400} }

	r.Handle(23200, func(s *gateway.Session, _ proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		list, err := state(s.Now(), role.RID, groupIDs())
		if err != nil {
			return err
		}
		remaining := 0
		if isH5RoleSession(s) {
			misses, err := st.AdvancedSummonMisses(role.RID)
			if err != nil {
				return err
			}
			remaining = h5Advanced.remaining(misses)
		}
		return s.Send(23200, proto.Message{"recruit_list": list, "is_share": 0, "is_day_share": 0, "must_five_num": remaining})
	})
	r.Handle(23202, func(s *gateway.Session, req proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		id := req.Int("group_id")
		now := s.Now()
		free, err := freeLeft(now, role.RID, id)
		if err != nil {
			return err
		}
		return s.Send(23202, freeState(now, id, free))
	})
	r.Handle(23201, func(s *gateway.Session, req proto.Message) error {
		role := s.Role()
		if role == nil {
			return nil
		}
		gid, times, kind := req.Int("group_id"), req.Int("times"), req.Int("recruit_type")
		// 23201 opens the result window. H5 uses separate notices for capacity and payment failures.
		h5 := isH5RoleSession(s)
		g, ok := summonTable[gid]
		allowed := false
		if ok {
			for _, t := range g.DrawList {
				allowed = allowed || t == times
			}
		}
		if !allowed {
			return nil
		}
		tutorial := false
		if gid == 100 && times == 1 && kind == summonFree {
			opening, err := st.Onboarding(role.RID)
			if err != nil {
				return err
			}
			tutorial = opening.Phase == store.OnboardingRecruit
			if tutorial && opening.Summoned {
				return s.Send(23201, tutorialDraw().message(gid, times, 0))
			}
		}
		buys, err := st.HeroSlotBuys(role.RID)
		if err != nil {
			return err
		}
		res := store.SummonResult{SpendAssets: map[int64]int64{}, SpendItems: map[int64]int64{}, GainAssets: map[int64]int64{}, Capacity: heroSlotCapacity(buys), Onboarding: tutorial}
		now := s.Now()
		if kind == summonFree {
			free, err := freeLeft(now, role.RID, gid)
			if err != nil {
				return err
			}
			if !free || times != 1 {
				return nil
			}
			res.FreeGroup, res.FreeDay = gid, summonDay(now)
		} else {
			spend, gain, msg := summonCost(g, times, kind)
			if msg != "" {
				return nil
			}
			splitGains(spend, 1, res.SpendAssets, res.SpendItems)
			splitGains(gain, 1, res.GainAssets, map[int64]int64{})
		}
		for _, h := range g.HeroGain { // points for every draw, paid with 10302 and not listed
			res.GainAssets[h[0]] += h[1] * times
		}
		var ready []proto.Message
		if gid == 300 {
			res.SaveProgress = func(scoped *store.Store) error {
				updates, err := recordActivityEvent(scoped, role, now, evtAdvancedDraw, times)
				ready = updates
				return err
			}
		}
		var draws summonDrawResults
		if tutorial {
			draws = tutorialDraw()
			res.Seeds = []store.PartnerSeed{{BID: onboardingRecruitHero, Star: partnerTable[onboardingRecruitHero].InitStar}}
		} else if h5 && gid == 300 {
			res.AdvancedDraw = func(misses int) ([]store.PartnerSeed, map[int64]int64, int, error) {
				return h5Advanced.draw(misses, times, &draws)
			}
		} else {
			for i := int64(0); i < times; i++ {
				if !draws.addHero(&res, h5, pickHero(g, summonRand()), 0) {
					return s.Send(12741, proto.Message{"msg": summonRewardUnavailable})
				}
			}
		}
		if gid == 100 || gid == 200 {
			var fiveStars int64
			for _, seed := range res.Seeds {
				if seed.Star == 5 {
					fiveStars++
				}
			}
			if fiveStars > 0 {
				measure := "normalFiveStar"
				if gid == 200 {
					measure = "friendFiveStar"
				}
				res.SaveProgress = func(scoped *store.Store) error {
					return scoped.AddTrialProgress(role.RID, measure, fiveStars)
				}
			}
		}
		heroes, err := st.Summon(role.RID, res)
		if err != nil {
			if tutorial && errors.Is(err, store.ErrConflict) {
				opening, readErr := st.Onboarding(role.RID)
				if readErr != nil {
					return readErr
				}
				if opening.Summoned {
					return s.Send(23201, draws.message(gid, times, 0))
				}
			}
			if errors.Is(err, errSummonRewardUnavailable) {
				return s.Send(12741, proto.Message{"msg": summonRewardUnavailable})
			}
			if errors.Is(err, store.ErrHeroCapacity) {
				if h5 {
					return s.Send(12741, proto.Message{"msg": "英雄背包已满, 不能召唤英雄"})
				}
				return nil
			}
			if !errors.Is(err, store.ErrConflict) {
				return err
			}
			if !h5 || kind == summonFree {
				return nil
			}
			// The failed spend has rolled back, so read the current ticket balance for the notice.
			if len(res.SpendItems) > 0 {
				items, err := st.RoleItems(role.RID)
				if err != nil {
					return err
				}
				for bid, need := range res.SpendItems {
					if count := items[bid]; count < need {
						return s.Send(12745, proto.Message{"bid": bid, "need_num": need, "num": count})
					}
				}
			}
			return s.Send(12741, proto.Message{"msg": "召唤所需资源不足"})
		}
		if err := s.Send(23201, draws.message(gid, times, 0)); err != nil {
			return err
		}
		if err := sendSummonedPartners(s, h5, heroes); err != nil {
			return err
		}
		if err := pushActivityProgress(s, ready); err != nil {
			return err
		}
		if err := questEvent(s, st, role.RID, evtRecruit, times); err != nil {
			return err
		}
		if err := sendAssets(s, st, role.RID); err != nil {
			return err
		}
		if err := sendBackpack(s, st); err != nil {
			return err
		}
		if kind == summonFree { // the original follows a free draw with the group's new free state
			return s.Send(23202, freeState(now, gid, false))
		}
		return nil
	})
}

const summonRewardUnavailable = "该召唤奖励暂不可用"

var errSummonRewardUnavailable = errors.New(summonRewardUnavailable)

var summonHeroShards = func() map[int64]sellGain {
	byHero := make(map[int64]sellGain)
	for itemID, recipe := range backpackActions.HeroShards {
		hero, known := partnerTable[recipe.BID]
		if known && recipe.Star == hero.InitStar && recipe.Star < h5MinHeroStar && recipe.Need > 0 && ItemKnown(itemID) {
			byHero[recipe.BID] = sellGain{itemID, recipe.Need}
		}
	}
	return byHero
}()

type summonDrawResults struct {
	rewards, bids, chips []proto.Message
	remaining            int
}

func tutorialDraw() summonDrawResults {
	return summonDrawResults{
		bids:      []proto.Message{{"partner_bid": onboardingRecruitHero, "init_star": partnerTable[onboardingRecruitHero].InitStar}},
		rewards:   []proto.Message{{"base_id": 24201, "num": 1}},
		remaining: 10,
	}
}

func (draws *summonDrawResults) addHero(result *store.SummonResult, h5 bool, bid, fallbackCard int64) bool {
	star := partnerTable[bid].InitStar
	if h5 && !h5HeroEligible(bid, star) {
		shards, ok := summonHeroShards[bid]
		if !ok {
			return false
		}
		if result.GainItems == nil {
			result.GainItems = make(map[int64]int64)
		}
		result.GainItems[shards.ID] += shards.Amount
		draws.rewards = append(draws.rewards, proto.Message{"base_id": shards.ID, "num": shards.Amount})
		draws.chips = append(draws.chips, proto.Message{"partner_bid": bid, "chip_bid": shards.ID, "chip_num": shards.Amount})
		return true
	}
	result.Seeds = append(result.Seeds, store.PartnerSeed{BID: bid, Star: star})
	draws.bids = append(draws.bids, proto.Message{"partner_bid": bid, "init_star": star})
	if card, ok := heroCardItem(bid, star); ok {
		draws.rewards = append(draws.rewards, proto.Message{"base_id": card, "num": 1})
	} else if fallbackCard != 0 {
		draws.rewards = append(draws.rewards, proto.Message{"base_id": fallbackCard, "num": 1})
	}
	return true
}

func (draws summonDrawResults) message(group, times, flag int64) proto.Message {
	return proto.Message{"group_id": group, "times": times, "flag": flag, "rewards": nonNil(draws.rewards),
		"partner_bids": nonNil(draws.bids), "partner_chips": nonNil(draws.chips), "must_five_num": draws.remaining}
}

func summonRosterFull(owned, grants, buys int) bool {
	return grants > 0 && owned+grants > heroSlotCapacity(buys)
}

func sendSummonedPartners(s *gateway.Session, h5 bool, heroes []store.Partner) error {
	if h5 && len(heroes) == 0 {
		return nil
	}
	msgs := make([]proto.Message, 0, len(heroes))
	for _, hero := range heroes {
		msgs = append(msgs, partnerMessage(hero))
	}
	return s.Send(11001, proto.Message{"partners": msgs})
}

func nonNil(l []proto.Message) []proto.Message {
	if l == nil {
		return []proto.Message{}
	}
	return l
}

// heroCardItem is the item that stands for a drawn hero in the result page: the client's
// hero cards 24000-28999 by camp (24 water to 28 dark), initial star and number in the
// camp's list: (23+camp)*1000 + (star-1)*100 + (bid%100 - 1). It matched all 12 draws of
// the original server's capture; a hero whose card is not in the item table has none.
func heroCardItem(bid int64, star int) (int64, bool) {
	p, ok := partnerTable[bid]
	if !ok || p.Camp < 1 || p.Camp > 5 || star < 1 || bid%100 < 1 {
		return 0, false
	}
	card := int64(23+p.Camp)*1000 + int64(star-1)*100 + bid%100 - 1
	return card, ItemKnown(card)
}
