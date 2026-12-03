package game

import (
	_ "embed"
	"encoding/json"
	"slices"
	"sort"

	"2droundserver/internal/proto"
)

//go:embed data/combathalo.json
var combatHaloJSON []byte

// combatHalo is a camp halo of a battle: it is on a side when the side has exactly these camps with exactly these head counts
// (client combat_halo_data.lua). Condition is formation-preview suppression, not a wire filter.
type combatHalo struct {
	ID        int64      `json:"id"`
	Condition int64      `json:"condition"`
	PosInfo   [][2]int64 `json:"pos_info"`
	Attrs     []hwAttr   `json:"attrs"`
}

var combatHalos = func() []combatHalo {
	var f struct {
		Halos []combatHalo `json:"halos"`
	}
	if err := json.Unmarshal(combatHaloJSON, &f); err != nil {
		panic("combathalo.json: " + err.Error())
	}
	return f.Halos
}()

// campHalos are the activated halo IDs sent in a battle's 20027, sorted by ID.
// Counts must exactly match each listed camp; unlisted camps do not disqualify a row.
// Do not apply battle_model.getFormIdListByCamp's formation-preview Condition filter:
// retained battle captures send every matching ID (five different camps -> 21,22,23).
// battle_scene_view decodes these wire IDs directly instead of recomputing the preview.
func campHalos(camps []int64) []int64 {
	count := map[int64]int64{}
	for _, c := range camps {
		count[c]++
	}
	have := map[int64]bool{}
	for _, h := range combatHalos {
		ok := true
		for _, p := range h.PosInfo {
			if n, found := count[p[0]]; !found || n != p[1] {
				ok = false
			}
		}
		if ok {
			have[h.ID] = true
		}
	}
	var out []int64
	for id := range have {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// haloType is how 20027's halo_list writes the halos of a side: none is 0, one is id*100, two are a*100+b, three are
// a*10000+b*100+c (captures of 2026-10-20, 10-22, 10-27: [7] 2400, [1,1] 1600, [3,3,3,3,4] 822, [1,1,2,3,3,4] 161822).
func haloType(ids []int64) int64 {
	switch len(ids) {
	case 0:
		return 0
	case 1:
		return ids[0] * 100
	case 2:
		return ids[0]*100 + ids[1]
	}
	return ids[0]*10000 + ids[1]*100 + ids[2]
}

// haloListOf is the halo_list of a battle: one entry per side, from the camps of the heroes and monsters in `objects` (object_type 2 and 3).
func haloListOf(objects []proto.Message) []proto.Message {
	camps := map[int64][]int64{}
	for _, o := range objects {
		if t := o.Int("object_type"); t == 2 || t == 3 { // heroes and monsters (a guild boss and campaign monsters have halos too)
			camps[o.Int("group")] = append(camps[o.Int("group")], o.Int("camp_type"))
		}
	}
	out := []proto.Message{}
	for _, g := range []int64{1, 2} {
		out = append(out, proto.Message{"group": g, "type": haloType(campHalos(camps[g]))})
	}
	return out
}

// fillHalo puts the halo_list into a battle intro that has none (the builders of the different fights send an empty one).
func fillHalo(intro proto.Message) {
	if l, ok := intro["halo_list"].([]proto.Message); ok && len(l) > 0 {
		return
	}
	if objs, ok := intro["objects"].([]proto.Message); ok {
		intro["halo_list"] = haloListOf(objs)
	}
}

// Apply the active formations after assembling both rosters, including hired heroes.
// Encounters with externally persisted boss HP keep their configured health pool.
func applyCombatHalos(units []fightUnit) {
	for _, side := range []bool{true, false} {
		var camps []int64
		for i := range units {
			if units[i].ours == side {
				camps = append(camps, units[i].camp)
			}
		}
		attrs := map[string]int64{}
		ids := campHalos(camps)
		for _, halo := range combatHalos {
			if !slices.Contains(ids, halo.ID) {
				continue
			}
			for _, attr := range halo.Attrs {
				attrs[attr.Key] += attr.Val
			}
		}
		if len(attrs) == 0 {
			continue
		}
		for i := range units {
			u := &units[i]
			if u.ours != side {
				continue
			}
			if !u.fixedEncounterHP && attrs["hp_max_per"] != 0 {
				u.maxHP += u.maxHP * attrs["hp_max_per"] / 1000
				u.hp += u.hp * attrs["hp_max_per"] / 1000
				if u.openingObject != nil {
					u.openingObject["hp"], u.openingObject["hp_max"] = u.hp, u.maxHP
				}
			}
			u.atk += u.atk * attrs["atk_per"] / 1000
			u.formationAtk += attrs["atk_per"]
			u.crit += attrs["crit_rate"]
			u.guild.control += attrs["hit_magic"]
			u.dodgeRate += attrs["dodge_rate"]
			u.damageResist += attrs["res"]
			u.guild.damage += attrs["dam"]
		}
	}
}
