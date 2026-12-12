package game

import (
	"encoding/json"
	"fmt"
	"maps"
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
	BID            int64                   `json:"bid"`
	Name           string                  `json:"name"`
	Kind           string                  `json:"kind"`
	Hero           int64                   `json:"hero"`
	Star           int                     `json:"star"`
	HeroName       string                  `json:"heroName"`
	Icon           string                  `json:"icon"`
	Description    string                  `json:"description"`
	First          int                     `json:"first"`
	Cooldown       int                     `json:"cooldown"`
	Side           int                     `json:"side"`
	StatusNames    map[int64]string        `json:"statusNames,omitempty"`
	SplitDamage    bool                    `json:"splitDamage,omitempty"`
	OverflowShield bool                    `json:"overflowShield,omitempty"`
	Native         *skillbook.NativeTuning `json:"native,omitempty"`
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
				rule = resolvedNative(bid)
				defaults := nativeDefaults(bid, rule)
				var names map[int64]string
				if defaults != nil && len(defaults.StatusChance) != 0 {
					names = make(map[int64]string)
					for _, b := range rule.Buffs {
						if _, ok := defaults.StatusChance[b.Bid]; ok {
							names[b.Bid] = b.Name
						}
					}
				}
				icon := skillArt().Defaults[bid]
				if kind == "normal" && !KnownSkillIcon(icon) {
					icon = "20000" // shared normal-attack artwork in the packaged atlas
				}
				byID[bid] = GameSkillSlot{BID: bid, Name: rule.Name, Kind: kind, Hero: hero, Star: n, HeroName: info.Name,
					Icon: icon, Description: rule.Description, First: max(1, rule.FireCD), Cooldown: rule.CD, Side: rule.Side, Native: defaults, SplitDamage: rule.attack.split, OverflowShield: supportHeals[bid].overflow, StatusNames: names}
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
	slot, err := FindGameSkill(bid)
	if err == nil && slot.Kind != kind {
		return slot, fmt.Errorf("请选择同类型的游戏技能槽")
	}
	return slot, err
}

func FindGameSkill(bid int64) (GameSkillSlot, error) {
	list := GameSkillSlots()
	i := sort.Search(len(list), func(i int) bool { return list[i].BID >= bid })
	if i == len(list) || list[i].BID != bid {
		return GameSkillSlot{}, fmt.Errorf("找不到游戏技能 %d", bid)
	}
	return list[i], nil
}

func attachSkillBook(db *store.Store, team []fightUnit, enabled bool) error {
	if len(team) == 0 {
		return nil
	}
	v, err := db.SkillPublication()
	if err != nil {
		return err
	}
	if enabled && (len(v.Library.Bindings) > 0 || len(v.Library.Native) > 0) {
		team[0].publication = v.Library
	} else if len(v.Library.Native) > 0 {
		// Legacy clients also use native effect IDs. They cannot render authored skills.
		team[0].publication = &skillbook.Library{Native: v.Library.Native}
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
	byPos     map[int64]int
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
	a := &authoredFight{library: lib, ids: map[string]int64{}, byBID: map[int64]*skillbook.Skill{}, instances: map[[2]int64]int64{}, byPos: make(map[int64]int, len(f.units))}
	for bid, id := range lib.Bindings {
		a.ids[id] = bid
		a.byBID[bid] = lib.Find(id)
	}
	var roster []skillbook.Combatant
	for i := range f.units {
		u := &f.units[i]
		a.baseHP = append(a.baseHP, u.maxHP)
		u.bookIndex = i
		a.byPos[u.pos] = i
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
		if u.formationCell != 0 {
			cell = u.formationCell
		}
		cell = max(1, min(9, cell))
		role := map[int64]string{2: "mage", 3: "fighter", 4: "tank", 5: "support"}[u.career]
		if role == "" {
			role = "fighter"
		}
		element := map[int64]string{1: "tide", 2: "ember", 3: "moss"}[u.camp]
		roster = append(roster, skillbook.Combatant{Team: side, Cell: cell, Role: role, Element: element, Stats: a.base(u), HP: u.hp, Skills: skills})
	}
	var runtimeSeed uint64
	if f.preview != nil {
		runtimeSeed = uint64(f.preview.seed + int64(f.preview.state.Step)*15485863)
	} else {
		runtimeSeed = f.rng.Uint64()
	}
	a.runtime = skillbook.NewRuntime(lib, roster, runtimeSeed)
	f.book = a
	a.runtime.SetNativeStatuses(f)
	f.pullBook()
}

func (f *fightSim) ConsumeShield(target int) *skillbook.NativeBuff {
	t := &f.units[target]
	shield := t.has("shield")
	if shield == nil {
		return nil
	}
	t.dropBuff(shield)
	shield.remain = 0
	f.book.runtime.RefreshBase(target, f.book.base(t))
	return &skillbook.NativeBuff{ID: shield.id, BID: shield.bid}
}

func (f *fightSim) HasDispellable(target int, good bool) bool {
	return f.units[target].dispellableBuff(good) != nil
}

func (f *fightSim) Dispel(target int, good bool, count int) []skillbook.NativeBuff {
	t := &f.units[target]
	var removed []skillbook.NativeBuff
	for _, b := range t.dispelNative(good, count) {
		removed = append(removed, skillbook.NativeBuff{ID: b.id, BID: b.bid})
	}
	if len(removed) > 0 {
		f.book.runtime.RefreshBase(target, f.book.base(t))
	}
	return removed
}

// The opening carries the same names and initial health used to compute this
// battle. A saved replay keeps these when an operator publishes a later edit.
type skillOpening struct {
	presentation string
	health       map[int64][2]int64
}

// ValidateSkillOpening reserves at least three quarters of the wire frame for
// the native battle intro. Use the largest published hero grade on all ten
// formation slots, even if some skill names would actually be shared.
func ValidateSkillOpening(lib *skillbook.Library) error {
	nameBytes := make(map[int64]int, len(lib.Bindings))
	for bid, id := range lib.Bindings {
		if sk := lib.Find(id); sk != nil {
			encoded, err := json.Marshal(sk.Name)
			if err != nil {
				return err
			}
			nameBytes[bid] = len(strconv.FormatInt(bid, 10)) + len(encoded) + 4
		}
	}
	var largest int
	for _, hero := range GameSkillHeroes() {
		for _, grade := range hero.Stars {
			n := 0
			for _, bid := range grade {
				n += nameBytes[bid]
			}
			largest = max(largest, n)
		}
	}
	buffs, err := json.Marshal(lib.BuffNames())
	if err != nil {
		return err
	}
	if 10*largest+len(buffs)+64 > proto.MaxPayload/4 {
		return fmt.Errorf("技能名称和状态信息超出战斗首帧预算")
	}
	return nil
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
			if s := u.boundSkill(bid); s != nil && len(s.Name) <= 64 {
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
	// Metadata is cosmetic and optional for older clients. A large existing
	// encounter must still start with its original stats and gameplay fields.
	schema, err := proto.LoadSchema()
	if err == nil {
		wire, encodeErr := proto.Encode(proto.DefaultOptions(), schema.Recv[20027], out)
		if encodeErr != nil || len(wire) > proto.MaxPayload {
			out["string_ext_args"] = intro.Arr("string_ext_args")
		}
	}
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
	stats := map[string]int64{"hp": a.baseHP[u.bookIndex], "atk": atkOf(u), "def": defenseOf(u), "speed": speedOf(u), "hit": 1000, "crit": critOf(u), "critDmg": max(1000, critRatioOf(u)), "dmgUp": max(0, (dealtPct(u)-100)*10), "dmgDown": max(0, (100-takenPct(u))*10)}
	stats["hit"] += u.hitBonus()
	if u.critBlocked() {
		stats["critBlocked"] = 1
	}
	stats["dodge"] = u.dodgeRate
	stats["nativeDamageBonus"] = u.guild.damage
	stats["nativeDamageResist"] = u.damageResist
	stats["tenacity"] = u.guild.tenacity + 10*sumPct(u, "tenacity")
	stats["effectResist"] = u.effectResist
	if familySkill(u, 91920) != 0 {
		stats["controlImmune"] = 1
	}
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
			if f.preview != nil && f.preview.arena != nil && e.Actor >= 0 {
				f.preview.arena.authoredCast(&f.units[e.Actor], sid, e.On)
			} else if f.preview != nil && e.Actor >= 0 && slices.Contains(f.preview.ids, sid) {
				f.preview.log(sid, "apply", &f.units[e.Actor], "配置被动触发 · %s", e.On)
			}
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
		knownActor := e.Actor >= 0 && e.Actor < len(f.units)
		if knownActor {
			caster = &f.units[e.Actor]
		}
		if (e.Type == "dot" || e.Type == "hot") && p != nil && (p.Int("actor") != caster.pos || root != f.book.ids[e.Skill]) {
			flush()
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
			if knownActor && caster.ours != t.ours {
				caster.damage += e.Amount
			}
		case "heal", "hot", "revive":
			delta = e.Amount
			if knownActor {
				caster.healing += e.Amount
			}
		case "status", "dispel", "expire":
			entries = f.book.buff(f, t, e)
		case "shield", "miss":
		default:
			continue
		}
		for _, b := range e.RemovedNative {
			entries = append(entries, buffEntry(2, &activeBuff{id: b.ID, bid: b.BID}, t.pos, f.round))
		}
		if p == nil {
			root = f.book.ids[e.Skill]
			p = proto.Message{"actor": caster.pos, "skill_bid": root}
		}
		if len(entries) > 0 && e.Type != "damage" {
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
		if f.trainingPreview && e.Overkill > 0 {
			out["overkill"] = e.Overkill
		}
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

func (f *fightSim) authoredReactions(actor *fightUnit, play proto.Message) []proto.Message {
	f.syncBook()
	var extra []proto.Message
	for _, effect := range play.Arr("effect_play") {
		if effect.Int("hp_changed") >= 0 || effect.Int("is_hit") == 0 || effect.Int("hp_cost") != 0 {
			continue
		}
		target, ok := f.book.byPos[effect.Int("target")]
		if !ok {
			continue
		}
		// A reflected hit or counter can have a different caster from the root action.
		source := actor.bookIndex
		if _, present := effect["actor"]; present {
			source, ok = f.book.byPos[effect.Int("actor")]
			if !ok {
				continue
			}
		}
		events := f.book.runtime.NativeHit(source, target, effect.Int("is_crit") != 0, effect.Int("is_dead") != 0)
		extra = append(extra, f.bookPlays(events)...)
	}
	return extra
}
