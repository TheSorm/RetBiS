//go:build with_db

package main

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// The set an item belongs to as the sim counts it: by set id where both carry one, else by name.
func itemSetOf(id int32) *core.ItemSet {
	item := core.GetItemByID(id)
	if item == nil || item.SetName == "" {
		return nil
	}
	for _, s := range core.ItemSets() {
		if item.SetID > 0 && s.ID > 0 {
			if item.SetID == s.ID {
				return s
			}
			continue
		}
		if item.SetName == s.Name || item.SetName == s.AlternativeName {
			return s
		}
	}
	return nil
}

// The piece counts at which the set's bonuses start, lowest first.
func setThresholds(s *core.ItemSet) []int32 {
	var t []int32
	for n := range s.Bonuses {
		t = append(t, n)
	}
	slices.Sort(t)
	return t
}

var (
	cloneMu   sync.Mutex
	cloneNext int32 = 990_000_000
	clones          = map[string]*candidate{}
)

// A copy of c under a new item id that counts as a piece of set s (or of no set, with s nil): the same stats, suffix,
// slots and hit, so worn in c's place it changes nothing but the set's piece count. The copy goes into the sim's item
// table, which the sims read only after every copy is made. An item with an effect of its own never gets a copy: the
// effect hangs on the original id.
func cloneAs(c *candidate, s *core.ItemSet) *candidate {
	name, id := "", int32(0)
	if s != nil {
		name, id = s.Name, s.ID
	}
	key := fmt.Sprintf("%s|%s|%d", c.key(), name, id)
	cloneMu.Lock()
	defer cloneMu.Unlock()
	if x, ok := clones[key]; ok {
		return x
	}
	it := core.GetItemByID(c.id)
	cloneNext++
	core.AddToDatabase(&proto.SimDatabase{Items: []*proto.SimItem{{
		Id: cloneNext, Name: it.Name, Type: it.Type, ArmorType: it.ArmorType, WeaponType: it.WeaponType, HandType: it.HandType,
		RangedWeaponType: it.RangedWeaponType, WeaponSpeed: it.SwingSpeed, QualityModifier: it.QualityModifier, SpellSchool: it.SpellSchool,
		PseudoStats: it.PseudoStats, Unique: it.Unique, LimitCategory: it.LimitCategory, ClassAllowlist: it.ClassAllowlist,
		ScalingOptions: it.ScalingOptions, ItemEffects: it.ItemEffects, SetName: name, SetId: id,
	}}})
	x := *c
	cloneLabel[cloneNext] = key
	x.id, x.set = cloneNext, name
	clones[key] = &x
	return &x
}

// Whether a worn item may stand in for a set piece: it carries no effect of its own, so its copy behaves the same.
func plainItem(c *candidate) bool {
	return c != nil && !c.effect && !core.HasItemEffect(c.id) && len(core.GetItemByID(c.id).ItemEffects) == 0
}

// The gear g with exactly n pieces of set s counted as worn, the item in slot keep (-1 for none) left alone: plain
// worn items in no set are counted as pieces of s, or worn pieces of s as no set. False when the gear has too few such
// items to reach n.
func withSetCount(g gear, s *core.ItemSet, n int32, keep int) (gear, bool) {
	inSet := func(x *candidate) bool { return x != nil && itemSetOf(x.id) == s }
	need := n
	for _, x := range g {
		if inSet(x) {
			need--
		}
	}
	for i := range g {
		if need == 0 {
			break
		}
		if i == keep {
			continue
		}
		switch {
		case need > 0 && g[i] != nil && g[i].set == "" && plainItem(g[i]):
			g[i] = cloneAs(g[i], s)
			need--
		case need < 0 && inSet(g[i]) && plainItem(g[i]):
			g[i] = cloneAs(g[i], nil)
			need++
		}
	}
	return g, need == 0
}

// The rows a set piece gets beyond its plain swap (-set-rows): one per piece count at which its set has a bonus, other
// than the count the swap already wears, the bonus switched on or down by withSetCount around the piece. Nothing else
// in the gear changes, so each row measures against the same best gear as every other row.
func setBonusRows(base *swapRow) []*swapRow {
	s := itemSetOf(base.c.id)
	if s == nil || base.g[base.slot] != base.c {
		return nil
	}
	var rows []*swapRow
	for _, n := range setThresholds(s) {
		g, ok := withSetCount(base.g, s, n, int(base.slot))
		if !ok {
			log.Printf("%s: no room to wear %d pieces of %s, row left out", base.c.name, n, s.Name)
			continue
		}
		if g == base.g {
			continue
		}
		r := *base
		r.g, r.bonus, r.worn = g, n, false
		rows = append(rows, &r)
	}
	return rows
}

// What each bonus of a set is worth in the best gear, hit held at the cap: the DPS with the set counted at the bonus's
// piece count, less the DPS at the count of the bonus below it (no piece of the set for the first). A swap that breaks
// a bonus must bring that much more DPS of its own.
type setValue struct {
	Set     string       `json:"set"`
	ID      int32        `json:"id,omitempty"`
	Worn    int32        `json:"worn"`     // pieces the best gear wears
	NoBonus float64      `json:"no_bonus"` // the best gear with no piece of the set counted
	Bonuses []bonusValue `json:"bonuses"`
}

type bonusValue struct {
	Pieces int32   `json:"pieces"`
	DPS    float64 `json:"dps"`
	Worth  float64 `json:"worth"` // DPS over the bonus below it
	Room   bool    `json:"room"`  // false when the best gear has too few plain items to count this many
}

// Whether the sim can build a character in g. Two set bonuses that are the same proc register one aura twice and
// panic: Lightforge Armor's 5-piece bonus is Soulforge Armor's 4-piece one, so the tier 0.5 gear can never also count five
// Lightforge pieces.
func buildable(g gear) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	capFor(g)
	return true
}

// Measures every bonus of each set the pool or the ranked-only items hold a piece of, in the best gear: plain worn items
// counted as the set's pieces, or the worn pieces as no set, so no item changes.
func setValues(run *poolRun, atCap func(gear) float64) []setValue {
	seen := map[*core.ItemSet]bool{}
	var sets []*core.ItemSet
	add := func(c *candidate) {
		if s := itemSetOf(c.id); s != nil && !seen[s] && len(s.Bonuses) > 0 {
			seen[s] = true
			sets = append(sets, s)
		}
	}
	for _, l := range run.bySlot {
		for _, c := range l {
			add(c)
		}
	}
	for _, c := range run.unconfirmed {
		add(c)
	}
	slices.SortFunc(sets, func(a, b *core.ItemSet) int { return strings.Compare(a.Name, b.Name) })
	out := make([]setValue, len(sets))
	var jobs []job
	for i, s := range sets {
		v := &out[i]
		v.Set, v.ID = s.Name, s.ID
		for _, x := range run.best {
			if x != nil && itemSetOf(x.id) == s {
				v.Worn++
			}
		}
		g0, ok := withSetCount(run.best, s, 0, -1)
		if !ok || !buildable(g0) {
			log.Printf("%s: cannot count the set out of the best gear", s.Name)
			continue
		}
		jobs = append(jobs, job{g: g0, iters: *finalIters, out: &v.NoBonus, bonusHit: atCap(g0)})
		for _, n := range setThresholds(s) {
			v.Bonuses = append(v.Bonuses, bonusValue{Pieces: n})
		}
		for j := range v.Bonuses {
			b := &v.Bonuses[j]
			g, ok := withSetCount(run.best, s, b.Pieces, -1)
			if !ok {
				log.Printf("%s: no room to count %d pieces", s.Name, b.Pieces)
				continue
			}
			if !buildable(g) {
				log.Printf("%s: %d pieces share an effect with a set the best gear wears; the sim cannot count both", s.Name, b.Pieces)
				continue
			}
			b.Room = true
			jobs = append(jobs, job{g: g, iters: *finalIters, out: &b.DPS, bonusHit: atCap(g)})
		}
	}
	log.Printf("[%s] set bonus values: %d sets, %d sims", run.name, len(sets), len(jobs))
	simAll(run.settings, run.enchants, jobs)
	for i := range out {
		prev := out[i].NoBonus
		for j := range out[i].Bonuses {
			b := &out[i].Bonuses[j]
			if !b.Room {
				continue
			}
			b.Worth = b.DPS - prev
			prev = b.DPS
		}
	}
	return out
}
