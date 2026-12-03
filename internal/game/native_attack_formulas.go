package game

import (
	"iter"
	"math"
	"slices"

	"2droundserver/internal/proto"
)

// These native attacks use more than a fixed percentage of the caster's attack.
// Each four-value row follows the four grades in the client skill descriptions.
type nativeAttackFormula struct {
	split, double, recoil, soulMark                  bool
	ratioOfMissing, missingHP, ownHP, enemyAtk       int64
	executeBelow, executeCap, critBonus, stripChance int64
}

func withNativeAttackFormula(id int64, r skillRule) skillRule {
	grade := id%10 - 1
	if grade < 0 || grade > 3 {
		return r
	}
	var a nativeAttackFormula
	switch id / 10 {
	case 51630:
		r.Dmg = [...]int64{222, 268, 320, 320}[grade]
		r.How, r.Buffs = "rear", nil
		a.double, a.ratioOfMissing = true, [...]int64{100, 120, 146, 146}[grade]
		a.executeBelow, a.executeCap = [...]int64{0, 20, 30, 30}[grade], 4
	case 51930:
		r.Dmg, r.AttackCap = [...]int64{521, 626, 751, 751}[grade], 4
		a.split = true
	case 53540:
		r.Dmg, r.AttackCap = [...]int64{600, 750, 900, 900}[grade], 8
		a.split, a.recoil, a.critBonus = true, true, 1000
	case 53630:
		r.Dmg = [...]int64{98, 129, 166, 166}[grade]
		a.soulMark, a.executeBelow = true, [...]int64{15, 20, 25, 25}[grade]
	case 55530:
		r.Dmg, r.AttackCap = [...]int64{600, 800, 1000, 1350}[grade], [...]int64{3, 3, 4, 4}[grade]
		a.split, a.stripChance = true, [...]int64{0, 0, 50, 60}[grade]
	case 75930:
		r.Dmg, r.ChaseKill = [...]int64{388, 580, 788, 980}[grade], true
		a.double, a.missingHP = true, [...]int64{80, 100, 120, 140}[grade]
		a.executeBelow = [...]int64{10, 15, 20, 25}[grade]
	case 77110:
		a.ownHP, a.enemyAtk = [...]int64{6, 8, 10, 12}[grade], [...]int64{140, 160, 160, 180}[grade]
		r.Buffs = slices.Clone(r.Buffs)
		r.Buffs[0].Chance = [...]int64{20, 30, 40, 50}[grade]
	default:
		return r
	}
	r.Side = 1
	if a.split || a.soulMark {
		r.How, r.N = "all", 99
	}
	r.attack = a
	return r
}

type nativeStrike struct {
	target *fightUnit
	amount int64
	second bool
}

func nativeStrikes(u *fightUnit, targets []*fightUnit, r skillRule) iter.Seq[nativeStrike] {
	return func(yield func(nativeStrike) bool) {
		a := r.attack
		for _, t := range targets {
			if a == (nativeAttackFormula{}) {
				if !yield(nativeStrike{target: t}) {
					return
				}
				continue
			}
			amount := atkOf(u) * r.Dmg / 100
			switch {
			case a.ownHP != 0:
				amount = u.maxHP*a.ownHP/100 + atkOf(t)*a.enemyAtk/100
			case a.split:
				amount /= int64(len(targets))
			case a.double:
				missing := t.maxHP - t.hp
				amount += missing * a.missingHP / 100
				if a.ratioOfMissing > 0 {
					perMille := 1000 * missing / max(1, t.maxHP)
					amount += atkOf(u) * a.ratioOfMissing * perMille / 100000
				}
				amount += t.maxHP * r.TargetHPPct / 100
				if !yield(nativeStrike{target: t, amount: amount / 2}) || !yield(nativeStrike{target: t, amount: amount - amount/2, second: true}) {
					return
				}
				continue
			}
			if !yield(nativeStrike{target: t, amount: amount + t.maxHP*r.TargetHPPct/100}) {
				return
			}
		}
	}
}

func (a nativeAttackFormula) execution(u *fightUnit, hit nativeStrike) int64 {
	t := hit.target
	if a.executeBelow == 0 || a.double && !hit.second || t.hp*100 >= t.maxHP*a.executeBelow {
		return 0
	}
	if a.executeCap > 0 {
		return min(t.hp, min(atkOf(u)*a.executeCap, t.maxHP*a.executeBelow/100))
	}
	return t.hp
}

func (f *fightSim) nativeAttackExtras(t *fightUnit, r skillRule, entries []proto.Message) []proto.Message {
	if r.attack.stripChance > 0 && t.hp > 0 && f.rng.Int63n(100) < r.attack.stripChance {
		entries = append(entries, f.dispelStatuses(t, true, math.MaxInt)...)
	}
	return entries
}
