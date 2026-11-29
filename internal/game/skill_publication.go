package game

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand"
	"slices"
	"sort"
	"strconv"
	"sync"

	"2droundserver/internal/proto"
	"2droundserver/internal/skillbook"
	"2droundserver/internal/store"
)

// GameSkillSlot identifies an existing skill grade and its real hero animation.
type GameSkillSlot struct {
	BID      int64  `json:"bid"`
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Hero     int64  `json:"hero"`
	Star     int    `json:"star"`
	HeroName string `json:"heroName"`
}

// Hero and skill tables are read-only after startup.
var GameSkillSlots = sync.OnceValue(func() []GameSkillSlot {
	byID := map[int64]GameSkillSlot{}
	for hero, info := range partnerTable {
		for grade, star := range info.Stars {
			n, err := strconv.Atoi(grade)
			if err != nil {
				continue
			}
			for _, entry := range star.Skills {
				bid := entry[1]
				rule, ok := skillTable[bid]
				if !ok {
					continue
				}
				old, ok := byID[bid]
				if ok && (old.Hero < hero || old.Hero == hero && old.Star <= n) {
					continue
				}
				kind := "passive"
				if rule.Normal == 1 {
					kind = "normal"
				} else if rule.Type == "active_skill" {
					kind = "active"
				}
				byID[bid] = GameSkillSlot{bid, rule.Name, kind, hero, n, info.Name}
			}
		}
	}
	list := make([]GameSkillSlot, 0, len(byID))
	for _, slot := range byID {
		list = append(list, slot)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].BID < list[j].BID })
	return list
})

func SkillSlot(bid int64, kind string) (GameSkillSlot, error) {
	list := GameSkillSlots()
	i := sort.Search(len(list), func(i int) bool { return list[i].BID >= bid })
	if i == len(list) || list[i].BID != bid {
		return GameSkillSlot{}, fmt.Errorf("找不到游戏技能 %d", bid)
	}
	if list[i].Kind != kind {
		return list[i], fmt.Errorf("请选择同类型的游戏技能槽")
	}
	return list[i], nil
}

func attachSkillBook(db *store.Store, team []fightUnit, enabled bool) error {
	if !enabled || len(team) == 0 {
		return nil
	}
	v, err := db.SkillPublication()
	if err != nil {
		return err
	}
	if len(v.Library.Bindings) > 0 {
		team[0].publication = v.Library
	}
	return nil
}

type authoredFight struct {
	library   *skillbook.Library
	runtime   *skillbook.Runtime
	ids       map[string]int64
	byBID     map[int64]*skillbook.Skill
	baseHP    []int64
	instances map[[2]int64]int64
}

func (f *fightSim) useSkillBook(lib *skillbook.Library) {
	if lib == nil || len(lib.Bindings) == 0 {
		return
	}
	active := false
	for i := range f.units {
		for _, sid := range f.units[i].skills {
			if lib.Bindings[sid] != "" {
				active = true
				break
			}
		}
	}
	if !active {
		return
	}
	a := &authoredFight{library: lib, ids: map[string]int64{}, byBID: map[int64]*skillbook.Skill{}, instances: map[[2]int64]int64{}}
	for bid, id := range lib.Bindings {
		a.ids[id] = bid
		a.byBID[bid] = lib.Find(id)
	}
	var roster []skillbook.Combatant
	for i := range f.units {
		u := &f.units[i]
		a.baseHP = append(a.baseHP, u.maxHP)
		u.bookIndex = i
		u.book = a
		var skills []string
		for _, bid := range u.skills {
			if id := lib.Bindings[bid]; id != "" {
				skills = append(skills, id)
			}
		}
		cell, side := int(u.pos), 0
		if !u.ours {
			side = 1
			cell -= 9
		}
		cell = max(1, min(9, cell))
		role := map[int64]string{2: "mage", 3: "fighter", 4: "tank", 5: "support"}[u.career]
		if role == "" {
			role = "fighter"
		}
		roster = append(roster, skillbook.Combatant{Team: side, Cell: cell, Role: role, Stats: a.base(u), HP: u.hp, Skills: skills})
	}
	a.runtime = skillbook.NewRuntime(lib, roster, f.rng.Uint64())
	f.book = a
	f.pullBook()
}

// The opening carries the same names and initial health used to compute this
// battle. A saved replay keeps these when an operator publishes a later edit.
type skillOpening struct {
	presentation string
	health       map[int64][2]int64
}

func (f *fightSim) skillOpening() *skillOpening {
	if f.book == nil {
		return nil
	}
	names := make(map[int64]string)
	hp := make(map[int64][2]int64)
	for _, u := range f.units {
		hp[u.pos] = [2]int64{u.hp, u.maxHP}
		for _, bid := range u.skills {
			if s := u.boundSkill(bid); s != nil {
				names[bid] = s.Name
			}
		}
	}
	raw, err := json.Marshal(struct {
		Names map[int64]string `json:"names"`
		Buffs map[int64][]any  `json:"buffs"`
	}{names, f.book.library.BuffNames()})
	if err != nil {
		panic(err)
	} // maps contain only scalar Go values
	return &skillOpening{presentation: "2dround.skills:" + string(raw), health: hp}
}

func withPublishedSkills(intro proto.Message, rounds []fightRound) proto.Message {
	if len(rounds) == 0 || rounds[0].skillOpening == nil {
		return intro
	}
	opening := rounds[0].skillOpening
	out := maps.Clone(intro)
	out["string_ext_args"] = append(slices.Clone(intro.Arr("string_ext_args")), proto.Message{"param": opening.presentation})
	objects := slices.Clone(intro.Arr("objects"))
	for i, o := range objects {
		if hp, ok := opening.health[o.Int("pos")]; ok {
			objects[i] = maps.Clone(o)
			objects[i]["hp"], objects[i]["hp_max"] = hp[0], hp[1]
		}
	}
	out["objects"] = objects
	return out
}

func (u *fightUnit) boundSkill(sid int64) *skillbook.Skill {
	if u.book == nil {
		return nil
	}
	return u.book.byBID[sid]
}
func (a *authoredFight) base(u *fightUnit) map[string]int64 {
	old := u.bookStats
	u.bookStats = nil
	stats := map[string]int64{"hp": a.baseHP[u.bookIndex], "atk": atkOf(u), "def": u.def, "speed": speedOf(u), "hit": 1000, "crit": critOf(u), "critDmg": max(1000, critRatioOf(u)), "dmgUp": max(0, (dealtPct(u)-100)*10), "dmgDown": max(0, (100-takenPct(u))*10)}
	u.bookStats = old
	return stats
}
func (f *fightSim) syncBook() {
	if f.book == nil {
		return
	}
	for i := range f.units {
		u := &f.units[i]
		f.book.runtime.Sync(i, u.hp, f.book.base(u))
	}
}
func (f *fightSim) pullBook() {
	for i := range f.units {
		u := &f.units[i]
		hp, stats := f.book.runtime.Values(i)
		u.bookStats = stats
		u.hp = min(hp, stats["hp"])
		u.maxHP = stats["hp"]
	}
}
func (a *authoredFight) buff(f *fightSim, target *fightUnit, e skillbook.Event) []proto.Message {
	for i, s := range a.library.Config.Statuses {
		if s.ID != e.Status {
			continue
		}
		bid := skillbook.StatusBID(i)
		key := [2]int64{target.pos, bid}
		id := a.instances[key]
		action := int64(1)
		remain := s.Rounds
		if e.Type == "dispel" || e.Type == "expire" {
			action = 2
			remain = 0
			delete(a.instances, key)
		} else if id == 0 {
			f.nextBuff++
			id = f.nextBuff
			a.instances[key] = id
		}
		return []proto.Message{buffEntry(action, &activeBuff{id: id, bid: bid, remain: remain}, target.pos, f.round+remain)}
	}
	return nil
}

// Each root cast is one native action. Secondary effects retain their own actor,
// target and HP in emission order, including effects fired by a counter or a DOT.
func (f *fightSim) bookPlays(events []skillbook.Event) []proto.Message {
	if f.book == nil {
		return nil
	}
	var plays []proto.Message
	var p proto.Message
	var effects []proto.Message
	flush := func() {
		if len(effects) > 0 {
			p["effect_play"] = effects
			p["target"] = effects[0].Int("target")
			plays = append(plays, p)
		}
		effects = nil
		p = nil
	}
	var root int64
	var cast int
	for _, e := range events {
		if cast != e.RootCast {
			flush()
			cast = e.RootCast
		}
		if e.Type == "cast" {
			sid := f.book.ids[e.Skill]
			if p == nil {
				root = sid
				p = proto.Message{"actor": f.units[e.Actor].pos, "skill_bid": sid}
			}
			continue
		}
		if e.Target < 0 || e.Target >= len(f.units) {
			continue
		}
		t := &f.units[e.Target]
		caster := t
		if e.Actor >= 0 {
			caster = &f.units[e.Actor]
		}
		if e.Type == "death" {
			continue
		}
		var delta int64
		var entries []proto.Message
		switch e.Type {
		case "damage", "dot":
			delta = -e.Amount
			t.taken += e.Amount
			if e.Actor >= 0 && caster.ours != t.ours {
				caster.damage += e.Amount
			}
		case "heal", "hot", "revive":
			delta = e.Amount
			if e.Actor >= 0 {
				caster.healing += e.Amount
			}
		case "status", "dispel", "expire":
			entries = f.book.buff(f, t, e)
		case "shield", "miss":
		default:
			continue
		}
		if p == nil {
			root = f.book.ids[e.Skill]
			p = proto.Message{"actor": caster.pos, "skill_bid": root}
		}
		if len(entries) > 0 {
			merged := false
			for i := len(effects) - 1; i >= 0; i-- {
				previous := effects[i]
				if previous.Int("target") == t.pos {
					if previous.Int("hp") == e.HP {
						previous["buff_list"] = append(previous.Arr("buff_list"), entries...)
						merged = true
					}
					break
				}
			}
			if merged {
				continue
			}
		}
		sid := f.book.ids[e.Skill]
		if sid == 0 {
			sid = root
		}
		out := speedEffect(caster, t, sid, entries)
		out["order"] = len(effects) + 1
		out["hp"] = e.HP
		out["hp_changed"] = delta
		out["is_dead"] = b2i(e.HP == 0)
		out["is_hit"] = b2i(e.Type != "miss")
		out["is_crit"] = b2i(e.Crit)
		effects = append(effects, out)
	}
	flush()
	f.pullBook()
	return plays
}
func appendBookPlays(dst []proto.Message, extra []proto.Message) []proto.Message {
	for _, p := range extra {
		p["order"] = len(dst) + 2
		dst = append(dst, p)
	}
	return dst
}

type SkillReplay struct {
	Opening     proto.Message   `json:"opening"`
	Round       proto.Message   `json:"round"`
	Actions     proto.Message   `json:"actions"`
	Map         int             `json:"map"`
	Targets     []int64         `json:"targets"`
	SID         int64           `json:"sid"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Buffs       map[int64][]any `json:"buffs"`
}

func PreviewSkill(lib *skillbook.Library, s skillbook.Skill, bid int64, count int, seed int64) (SkillReplay, error) {
	if count < 0 || count > 9 {
		return SkillReplay{}, fmt.Errorf("目标数量须为 0 至 9")
	}
	slot := GameSkillSlot{BID: 151101, Hero: 10502, Star: 5}
	if bid != 0 {
		var err error
		slot, err = SkillSlot(bid, s.Kind)
		if err != nil {
			return SkillReplay{}, err
		}
	} else if s.Kind == "normal" {
		slot.BID = 151001
	}
	temp := *lib
	temp.Bindings = map[int64]string{slot.BID: s.ID}
	f := &fightSim{rng: rand.New(rand.NewSource(seed)), round: 1, realDamage: true}
	var objects []proto.Message
	add := func(pos int64, friend bool, hero int64, star int, sids []int64, hp int64) {
		group, typ := 2, 3
		if friend {
			group = 1
		}
		if len(sids) > 0 {
			typ = 2
		}
		career := int64(partnerTable[hero].Type)
		f.units = append(f.units, fightUnit{pos: pos, hp: hp, maxHP: 100000, atk: 1000, def: 15, speed: 100, ours: friend, career: career, skills: sids, lastCast: map[int64]int{}})
		objects = append(objects, proto.Message{"group": group, "pos": pos, "object_type": typ, "object_bid": hero, "star": star, "lev": 50, "hp": hp, "hp_max": 100000, "object_name": "训练木桩", "extra_data": []proto.Message{}})
	}
	add(4, true, slot.Hero, slot.Star, []int64{slot.BID}, 100000)
	ally, revive := false, false
	for _, g := range s.Targets {
		if g.Side == "ally" {
			ally = true
		}
		if g.Filter.Dead {
			revive = true
		}
	}
	for i := 0; i < count; i++ {
		add(int64(i+10), false, 101011, 1, nil, 100000)
	}
	if ally {
		// The caster occupies one of the nine allied cells. A dead-only group excludes the caster.
		remaining := count - 1
		if revive {
			remaining = count
		}
		for i := 1; remaining > 0 && i <= 9; i++ {
			if i == 4 {
				continue
			}
			hp := int64(70000)
			if revive {
				hp = 0
			}
			add(int64(i), true, 101011, 1, nil, hp)
			remaining--
		}
	}
	f.useSkillBook(&temp)
	for i := range f.units {
		objects[i]["hp"], objects[i]["hp_max"] = f.units[i].hp, f.units[i].maxHP
	}
	targets := []int64{}
	var plays []proto.Message
	if count > 0 || !slices.ContainsFunc(s.Targets, func(g skillbook.Group) bool { return g.Side == "enemy" || g.Side == "attacker" || g.Side == "victim" }) {
		enemy := 0
		if count > 0 {
			enemy = 1
		}
		events := f.book.runtime.Demonstrate(0, enemy, &s)
		plays = appendBookPlays(nil, f.bookPlays(events))
		for _, e := range events {
			if e.Type == "cast" {
				for _, idx := range e.Hits {
					targets = append(targets, f.units[idx].pos)
				}
				break
			}
		}
	}
	r := fightRound{plays: plays}
	return SkillReplay{Opening: proto.Message{"combat_type": combatDrama, "objects": objects}, Round: roundStart(r, 0, combatDrama), Actions: roundPlays(r, 0, combatDrama), Map: 10008, Targets: targets, SID: slot.BID, Name: s.Name, Description: lib.Describe(s).Text, Buffs: lib.BuffNames()}, nil
}

func (f *fightSim) authoredReactions(actor *fightUnit, play proto.Message) []proto.Message {
	f.syncBook()
	var extra []proto.Message
	for _, effect := range play.Arr("effect_play") {
		if effect.Int("hp_changed") >= 0 || effect.Int("is_hit") == 0 {
			continue
		}
		for i := range f.units {
			if f.units[i].pos == effect.Int("target") {
				events := f.book.runtime.NativeHit(actor.bookIndex, i, effect.Int("is_crit") != 0, effect.Int("is_dead") != 0)
				extra = append(extra, f.bookPlays(events)...)
				break
			}
		}
	}
	return extra
}
