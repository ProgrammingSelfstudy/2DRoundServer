package skill

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"reflect"
	"slices"
	"strings"
)

type definitionDecoder struct {
	*json.Decoder
	castTimingField string // present even if the configured value is zero
}

// The standard struct decoder accepts repeated and case-insensitive keys and
// loses the parent path of an unknown field. Walk tokens only at catalog load.
func Decode(data []byte) (SkillDefinition, error) {
	dec := &definitionDecoder{Decoder: json.NewDecoder(bytes.NewReader(data))}
	dec.UseNumber()
	d := new(definition)
	if err := readValue(dec, "$", reflect.ValueOf(d).Elem()); err != nil {
		return SkillDefinition{}, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return SkillDefinition{}, fmt.Errorf("$: trailing JSON after definition")
	}
	if err := d.validate(dec.castTimingField); err != nil {
		return SkillDefinition{}, err
	}
	return SkillDefinition{data: d}, nil
}

// take represents either one to nine units or the literal "all".
type take int

const all take = -1

func readValue(dec *definitionDecoder, path string, dst reflect.Value) error {
	if dst.Kind() == reflect.Pointer {
		dst.Set(reflect.New(dst.Type().Elem()))
		dst = dst.Elem()
	}
	token, err := dec.Token()
	if err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	switch dst.Kind() {
	case reflect.Struct:
		if token == json.Delim('{') {
			return readObject(dec, path, dst)
		}
	case reflect.Slice:
		if token == json.Delim('[') {
			for dec.More() {
				element := reflect.New(dst.Type().Elem()).Elem()
				if err := readValue(dec, fmt.Sprintf("%s[%d]", path, dst.Len()), element); err != nil {
					return err
				}
				dst.Set(reflect.Append(dst, element))
			}
			return closeJSON(dec, path)
		}
	case reflect.String:
		if s, ok := token.(string); ok {
			dst.SetString(s)
			return nil
		}
	case reflect.Bool:
		if b, ok := token.(bool); ok {
			dst.SetBool(b)
			return nil
		}
	case reflect.Int, reflect.Int64:
		if dst.Type() == reflect.TypeFor[take]() && token == "all" {
			dst.SetInt(int64(all))
			return nil
		}
		if n, ok := token.(json.Number); ok {
			if v, err := n.Int64(); err == nil && v >= 0 && !dst.OverflowInt(v) {
				dst.SetInt(v)
				return nil
			}
		}
		return fmt.Errorf("%s: invalid %s value %v", path, dst.Type(), token)
	}
	return fmt.Errorf("%s: expected %s, got %v", path, dst.Type(), token)
}

func closeJSON(dec *definitionDecoder, path string) error {
	if _, err := dec.Token(); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return nil
}

func readObject(dec *definitionDecoder, path string, dst reflect.Value) error {
	typ := dst.Type()
	fields := make(map[string]int, typ.NumField())
	for i := range typ.NumField() {
		if f := typ.Field(i); f.IsExported() {
			fields[f.Tag.Get("json")] = i
		}
	}
	seen := make(map[string]bool, len(fields))
	var unknown string
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		key := token.(string)
		child := path + "." + key
		i, ok := fields[key]
		if !ok {
			// An unsupported effect may have its own fields before "kind".
			// Keep its discriminator diagnostic independent of JSON key order.
			if typ != reflect.TypeFor[Effect]() {
				return fmt.Errorf("%s: unknown field", child)
			}
			if unknown == "" {
				unknown = child
			}
			var discarded json.RawMessage
			if err := dec.Decode(&discarded); err != nil {
				return fmt.Errorf("%s: %w", child, err)
			}
			continue
		}
		if seen[key] {
			return fmt.Errorf("%s: duplicate field", child)
		}
		seen[key] = true
		if err := readValue(dec, child, dst.Field(i)); err != nil {
			return err
		}
		if choices := typ.Field(i).Tag.Get("enum"); choices != "" && !slices.Contains(strings.Fields(choices), dst.Field(i).String()) {
			return fmt.Errorf("%s: unknown value %q (expected %s)", child, dst.Field(i).String(), choices)
		}
	}
	if err := closeJSON(dec, path); err != nil {
		return err
	}
	if e, ok := dst.Addr().Interface().(*Effect); ok && seen["kind"] {
		if _, supported := effectParameters[e.Kind]; !supported {
			return fmt.Errorf("%s.kind: unsupported effect %q", path, e.Kind)
		}
	}
	if unknown != "" {
		return fmt.Errorf("%s: unknown field", unknown)
	}
	for i := range typ.NumField() {
		f := typ.Field(i)
		if key := f.Tag.Get("json"); f.Tag.Get("required") == "true" && !seen[key] {
			return fmt.Errorf("%s.%s: missing field", path, key)
		}
	}
	if seen["verified"] && !dst.Field(fields["verified"]).Bool() && strings.TrimSpace(dst.Field(fields["reason"]).String()) == "" {
		return fmt.Errorf("%s.reason: explain verified=false", path)
	}
	switch v := dst.Addr().Interface().(type) {
	case *Cast:
		for _, k := range []string{"firstRound", "cooldown", "priority"} {
			if !seen[k] {
				continue
			}
			if dec.castTimingField == "" {
				dec.castTimingField = k
			}
			if dst.Field(fields[k]).Int() > 100 {
				return fmt.Errorf("%s.%s: expected 0..100", path, k)
			}
		}
	case *Effect:
		return v.validate(path, seen)
	case *TargetGroup:
		return v.validate(path, seen)
	}
	return nil
}

func validBid(id int64) bool { return id > 0 && id <= math.MaxUint32 }

var effectParameters = map[string]string{
	Damage: "atkPct school", Heal: "atkPct", AddBuff: "buff chance attachTo", Purge: "count chance attachTo",
}

func (e *Effect) validate(path string, seen map[string]bool) error {
	if !validBid(e.EffectBid) {
		return fmt.Errorf("%s.effectBid: expected a positive uint32", path)
	}
	if seen["id"] && strings.TrimSpace(e.ID) == "" {
		return fmt.Errorf("%s.id: empty effect ID", path)
	}
	allowed := strings.Fields(effectParameters[e.Kind])
	for _, key := range []string{"atkPct", "school", "buff", "chance", "count", "attachTo"} {
		if seen[key] && !slices.Contains(allowed, key) {
			return fmt.Errorf("%s.%s: not valid for %s", path, key, e.Kind)
		}
	}
	if !seen["hits"] {
		e.Hits = 1
	}
	if e.Hits < 1 || e.Hits > 16 {
		return fmt.Errorf("%s.hits: expected 1..16", path)
	}
	if !seen["chance"] {
		e.Chance = 100
	}
	if e.Chance > 100 {
		return fmt.Errorf("%s.chance: expected 0..100", path)
	}
	if e.Kind == Damage && !seen["school"] {
		return fmt.Errorf("%s.school: missing damage school", path)
	}
	if (e.Kind == Damage || e.Kind == Heal) && (e.AtkPct == 0 || e.AtkPct > 2000) {
		return fmt.Errorf("%s.atkPct: expected 1..2000", path)
	}
	if e.Kind == Purge && (e.Count == 0 || e.Count > 99) {
		return fmt.Errorf("%s.count: expected 1..99", path)
	}
	if seen["attachTo"] && strings.TrimSpace(e.AttachTo) == "" {
		return fmt.Errorf("%s.attachTo: empty effect ID", path)
	}
	if e.Kind == AddBuff {
		if !seen["buff"] {
			return fmt.Errorf("%s.buff: missing field", path)
		}
		if !validBid(e.Buff.Bid) {
			return fmt.Errorf("%s.buff.bid: expected a positive uint32", path)
		}
		if e.Buff.Rounds == 0 || e.Buff.Rounds > 100 {
			return fmt.Errorf("%s.buff.rounds: expected 1..100", path)
		}
		limit := int64(500)
		if e.Buff.Kind == "atk_down" || e.Buff.Kind == "speed_down" || e.Buff.Kind == "dmg_reduce" {
			limit = 100
		}
		if e.Buff.Pct > limit || e.Buff.Pct == 0 && e.Buff.Kind != "stun" && e.Buff.Kind != "shield" && e.Buff.Kind != "other" {
			return fmt.Errorf("%s.buff.pct: expected at most %d and a positive percent for numeric statuses", path, limit)
		}
		if e.Buff.Base == "maxhp" && e.Buff.Kind != "regen" || e.Buff.Base == "target_maxhp" && e.Buff.Kind != "dot" {
			return fmt.Errorf("%s.buff.base: invalid base for %s", path, e.Buff.Kind)
		}
	}
	return nil
}

func (g *TargetGroup) validate(path string, seen map[string]bool) error {
	if strings.TrimSpace(g.ID) == "" {
		return fmt.Errorf("%s.id: empty group name", path)
	}
	if g.Side == "" && g.From == "" {
		return fmt.Errorf("%s.side: a root group requires a side", path)
	}
	if g.Take != all && (g.Take < 1 || g.Take > 9) {
		return fmt.Errorf("%s.take: expected 1..9 or all", path)
	}
	if g.Side == "attacker" || g.Side == "victim" {
		return fmt.Errorf("%s.side: %s requires an event", path, g.Side)
	}
	if g.Anchor == "attacker" || g.Anchor == "victim" {
		return fmt.Errorf("%s.anchor: %s requires an event", path, g.Anchor)
	}
	axis := g.Area == "row" || g.Area == "column"
	if seen["index"] && (!axis || g.Index < 1 || g.Index > 3) {
		return fmt.Errorf("%s.index: row/column index must be 1..3", path)
	}
	if seen["anchor"] && (!axis || seen["index"]) {
		return fmt.Errorf("%s.anchor: requires row/column without index", path)
	}
	if axis && !seen["index"] && !seen["anchor"] {
		return fmt.Errorf("%s.index: row/column requires index or anchor", path)
	}
	f := g.Filter
	if f.MinHP != nil && *f.MinHP > 1000 {
		return fmt.Errorf("%s.filter.minHPPermille: expected 0..1000", path)
	}
	if f.MaxHP != nil && (*f.MaxHP > 1000 || f.MinHP != nil && *f.MaxHP < *f.MinHP) {
		return fmt.Errorf("%s.filter.maxHPPermille: invalid HP range", path)
	}
	if seen["from"] && g.From == "" {
		return fmt.Errorf("%s.from: empty group name", path)
	}
	if seen["exclude"] && g.Exclude == "" {
		return fmt.Errorf("%s.exclude: empty group name", path)
	}
	return nil
}

func (d *definition) validate(castTimingField string) error {
	if d.Kind == "normal" && castTimingField != "" {
		return fmt.Errorf("$.cast.%s: not valid for normal attacks", castTimingField)
	}
	if !validBid(d.SkillBid) {
		return fmt.Errorf("$.skillBid: expected a positive uint32")
	}
	if len(d.Targets) == 0 {
		return fmt.Errorf("$.targets: expected at least one group")
	}
	if len(d.Effects) == 0 {
		return fmt.Errorf("$.effects: expected at least one effect")
	}
	groups := make(map[string]int, len(d.Targets))
	used := make([]bool, len(d.Targets))
	for i, g := range d.Targets {
		if _, exists := groups[g.ID]; exists {
			return fmt.Errorf("$.targets[%d].id: duplicate %q", i, g.ID)
		}
		groups[g.ID] = i
	}
	// Every cycle has an edge to itself or a later declaration. Reject that
	// edge rather than topologically sorting and changing the RNG draw order.
	for i, g := range d.Targets {
		for _, ref := range []struct{ field, id string }{{"from", g.From}, {"exclude", g.Exclude}} {
			if ref.id == "" {
				continue
			}
			j, ok := groups[ref.id]
			if !ok {
				return fmt.Errorf("$.targets[%d].%s: unknown group %q", i, ref.field, ref.id)
			}
			if j >= i {
				return fmt.Errorf("$.targets[%d].%s: cyclic or forward reference to %q; declare dependencies first", i, ref.field, ref.id)
			}
			used[j] = true
		}
	}
	ids := map[string]Effect{}
	for i, e := range d.Effects {
		group, ok := groups[e.Group]
		if !ok {
			return fmt.Errorf("$.effects[%d].group: unknown group %q", i, e.Group)
		}
		used[group] = true
		if e.AttachTo != "" {
			anchor, ok := ids[e.AttachTo]
			if !ok || anchor.Kind != Damage && anchor.Kind != Heal {
				return fmt.Errorf("$.effects[%d].attachTo: expected an earlier damage or heal ID, got %q", i, e.AttachTo)
			}
			parent := e.Group
			for parent != "" && parent != anchor.Group {
				parent = d.Targets[groups[parent]].From
			}
			if parent == "" {
				return fmt.Errorf("$.effects[%d].attachTo: group %q must equal or derive from %q", i, e.Group, anchor.Group)
			}
		}
		if e.ID != "" {
			if _, duplicate := ids[e.ID]; duplicate {
				return fmt.Errorf("$.effects[%d].id: duplicate %q", i, e.ID)
			}
			ids[e.ID] = e
		}
	}
	for i, referenced := range used {
		if !referenced {
			return fmt.Errorf("$.targets[%d].id: unused group %q", i, d.Targets[i].ID)
		}
	}
	return nil
}
