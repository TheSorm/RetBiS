//go:build with_db

package main

import (
	"cmp"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
)

// One item swapped into the best gear.
type swapRow struct {
	c        *candidate
	other    *candidate // the off-hand beside a one-hander
	replaces *candidate // the best gear's item it took the place of
	key      proto.ItemSlot
	slot     proto.ItemSlot // the slot it went in
	hit      float64        // hit rating the swapped-in items carry
	dps      float64        // the swapped gear, its hit held at the cap
	ref      float64        // the best gear, its hit held at the cap
	loss     float64        // ref - dps
	fullDps  float64        // for an item with hit: the swapped gear, the rest 5% under the cap and the item's hit on top
	fullRef  float64        // the best gear the same way, its own piece's hit on top
	fullRefP *float64       // where fullRef's sim puts its DPS
	expFull  bool           // the swap took the gear past the expertise cap: dps and ref are its expertise full impact
	// For a worn set piece measured without its own bonus, in a slot with a swap past the expertise cap: that loss, and
	// for a piece with hit its hit full impact, on the expertise base (each sim's DPS and its reference's).
	expBase [4]*float64
	worn    bool
	setNote string
	g       gear
	bonus   int32    // for a set piece's extra row: the piece count its set's bonus is switched on at
	ownSet  int32    // the set's piece count, when the item's own piece is what switches a bonus on (-own-bonus)
	setLoss float64  // with ownSet: the loss with the item counted as its set's piece
	places  []*place // a ring or trinket: the item in place of each worn one, legal ones only
}

// A ring or trinket in place of one of the best gear's two: the plain swap, its hit held at the cap, and for an item
// with hit its full impact on that place's base. The place the row took keeps the row's own numbers, tie break and
// own-bonus included; the other is the plain swap at the ranking's precision.
type place struct {
	slot     proto.ItemSlot
	replaces *candidate
	g        gear
	dps      float64
	ref      float64 // the best gear, its hit held at the cap
	fullDps  float64
	fullRef  float64
	fullRefP *float64
	expFull  bool
}

// The hit rating 5% of hit chance takes: the full-impact base sits this far under the cap.
const fullImpactGap = 5 * core.HitRatingPerHitPercent

// Ranks every item of the pool, and the items it ranks but never searches, by a swap into the best gear. Each swap,
// and the best gear it is measured against, runs with its gear hit held at the cap, so an item's hit plays no part:
// the hit-ignored loss, which orders every list. An item with hit also gets its full impact: the gear without the
// slot sits 5% of hit under the cap and the item's own hit goes on top, against the best gear's own piece on the same
// base. Rings and trinkets go in place of whichever worn item gives more DPS, hit ignored.
//
// A swap that takes the gear past the expertise cap is measured by its expertise full impact alone (user, 2026-12-23):
// the gear without the slot sits 5% of expertise under the expertise cap and the item's own expertise goes on top,
// against the best gear's own piece on the same base, hit held at the cap as in every swap. Its hit full impact, for
// an item with hit, sits on that expertise base too. A swap that stays at or under the cap keeps its plain number,
// since all of its expertise counts there already.
func swapRanking(run *poolRun) {
	setCapBasis(run.settings, run.enchants)
	saved := compensate
	compensate = false
	defer func() { compensate = saved }()
	best := run.best
	settings, enchants := run.settings, run.enchants
	iters := *finalIters
	atCap := func(g gear) float64 { return capFor(g) - gearHit(g, enchants) }
	underCap := func(g gear, own float64) float64 { return capFor(g) - fullImpactGap - (gearHit(g, enchants) - own) }
	expCap := expCapFor(best)
	overExp := func(g gear) bool { return gearExp(g, enchants) > expCap+0.01 }
	expBase := func(g gear, own float64) float64 { return expCap - fullImpactExpGap - (gearExp(g, enchants) - own) }
	log.Printf("[%s] expertise: the best gear has %.0f rating against a cap of %.0f", run.name, gearExp(best, enchants), expCap)

	var jobs []job
	var bestDps, refIgn float64
	jobs = append(jobs, job{g: best, iters: iters, out: &bestDps}, job{g: best, iters: iters, out: &refIgn, bonusHit: atCap(best)})

	pairOf := map[proto.ItemSlot][2]proto.ItemSlot{
		proto.ItemSlot_ItemSlotFinger1:  {proto.ItemSlot_ItemSlotFinger1, proto.ItemSlot_ItemSlotFinger2},
		proto.ItemSlot_ItemSlotTrinket1: {proto.ItemSlot_ItemSlotTrinket1, proto.ItemSlot_ItemSlotTrinket2},
	}
	keys := []proto.ItemSlot{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, proto.ItemSlot_ItemSlotFinger1, proto.ItemSlot_ItemSlotTrinket1,
		proto.ItemSlot_ItemSlotMainHand, proto.ItemSlot_ItemSlotRanged}

	if *swapSlots != "" {
		want := strings.Split(*swapSlots, ",")
		keys = slices.DeleteFunc(keys, func(k proto.ItemSlot) bool { return !slices.Contains(want, rankName(k)) })
	}

	if *setValsOnly {
		data, _ := json.MarshalIndent(setValues(run, atCap), "", "  ")
		must(os.WriteFile(filepath.Join(*outDir, run.name+".setvalues.json"), data, 0o644))
		log.Printf("[%s] wrote the set bonus values", run.name)
		return
	}

	// Each slot's candidates: the pool's screened items and the ranked-only ones that fit.
	candidatesFor := func(key proto.ItemSlot) []*candidate {
		slots := []proto.ItemSlot{key}
		if p, ok := pairOf[key]; ok {
			slots = p[:]
		}
		var out []*candidate
		seen := map[string]bool{}
		add := func(c *candidate) {
			if !seen[c.key()] {
				seen[c.key()] = true
				out = append(out, c)
			}
		}
		if *swapItems != "" {
			for _, s := range slots {
				for _, c := range run.picked {
					if slices.Contains(c.slots, s) {
						add(c)
					}
				}
			}
			return out
		}
		for _, s := range slots {
			for _, c := range run.bySlot[s] {
				add(c)
			}
			for _, c := range run.unconfirmed {
				if slices.Contains(c.slots, s) {
					add(c)
				}
			}
		}
		return out
	}

	type trial struct {
		row   *swapRow
		dps   []float64
		gs    []gear
		slots []proto.ItemSlot
	}
	var trials []*trial
	emptyDps := map[proto.ItemSlot][]float64{}
	for _, key := range keys {
		slots := []proto.ItemSlot{key}
		if p, ok := pairOf[key]; ok {
			slots = p[:]
		}
		// One-handed weapons are not ranked: Retribution wears a two-hander (user, 2026-12-23).
		cands := slices.DeleteFunc(candidatesFor(key), func(c *candidate) bool {
			return key == proto.ItemSlot_ItemSlotMainHand && !c.twoHand
		})
		// Under -swap-items a slot none of the items fits is not simmed at all, its empty slot included.
		if *swapItems != "" && len(cands) == 0 {
			continue
		}
		// The slot left empty (for a pair, either one of its two), its hit held at the cap.
		emptyDps[key] = make([]float64, len(slots))
		for i, s := range slots {
			gg := best
			gg[s] = nil
			if s == proto.ItemSlot_ItemSlotMainHand {
				gg[proto.ItemSlot_ItemSlotOffHand] = nil
			}
			jobs = append(jobs, job{g: gg, iters: iters, out: &emptyDps[key][i], bonusHit: atCap(gg)})
		}
		for _, c := range cands {
			r := &swapRow{c: c, key: key, hit: c.hit}
			t := &trial{row: r}
			for _, s := range slots {
				gg := best
				if gg[s] == c {
					r.worn, r.slot = true, s
				}
				gg[s] = c
				if s == proto.ItemSlot_ItemSlotMainHand {
					gg[proto.ItemSlot_ItemSlotOffHand] = nil
				}
				if !legal(gg) {
					continue
				}
				t.gs = append(t.gs, gg)
				t.slots = append(t.slots, s)
			}
			if r.worn {
				r.g = best
				trials = append(trials, t)
				continue
			}
			if len(t.gs) == 0 {
				continue
			}
			t.dps = make([]float64, len(t.gs))
			for i, gg := range t.gs {
				jobs = append(jobs, job{g: gg, iters: iters, out: &t.dps[i], bonusHit: atCap(gg)})
			}
			trials = append(trials, t)
		}
	}
	log.Printf("[%s] swap ranking, hit ignored: %d sims", run.name, len(jobs))
	simAll(settings, enchants, jobs)

	// The hit of the best gear's pieces in the place a swap took: the slot, and beside a main hand the off-hand.
	ownHit := func(s proto.ItemSlot) float64 {
		h := 0.0
		if best[s] != nil {
			h += best[s].hit
		}
		if s == proto.ItemSlot_ItemSlotMainHand && best[proto.ItemSlot_ItemSlotOffHand] != nil {
			h += best[proto.ItemSlot_ItemSlotOffHand].hit
		}
		return h
	}
	// The expertise of the best gear's pieces in the place a swap took.
	ownExp := func(s proto.ItemSlot) float64 {
		e := 0.0
		if best[s] != nil {
			e += best[s].exp
		}
		if s == proto.ItemSlot_ItemSlotMainHand && best[proto.ItemSlot_ItemSlotOffHand] != nil {
			e += best[proto.ItemSlot_ItemSlotOffHand].exp
		}
		return e
	}
	// Queues the hit full impact of gear g, the item in place s carrying hit h and expertise e, into out, and returns
	// where the best gear's sim it is measured against puts its DPS. That sim is shared by every place with the same
	// own hit, and past the expertise cap the same own expertise.
	fullRefs := map[string]*float64{}
	var fullJobs []job
	addFull := func(out *float64, g gear, h, e float64, s proto.ItemSlot) *float64 {
		oh := ownHit(s)
		j := job{g: g, iters: iters, out: out, bonusHit: underCap(g, h)}
		ref := job{g: best, iters: iters, bonusHit: underCap(best, oh)}
		key := fmt.Sprint(int(math.Round(oh)))
		if overExp(g) {
			oe := ownExp(s)
			j.bonusExp, ref.bonusExp = expBase(g, e), expBase(best, oe)
			key += fmt.Sprintf("/exp%d", int(math.Round(oe)))
		}
		fullJobs = append(fullJobs, j)
		if fullRefs[key] == nil {
			fullRefs[key] = new(float64)
			ref.out = fullRefs[key]
			fullJobs = append(fullJobs, ref)
		}
		return fullRefs[key]
	}
	bySlot := map[proto.ItemSlot][]*swapRow{}
	for _, t := range trials {
		r := t.row
		r.ref = refIgn
		if r.worn {
			r.dps, r.loss = refIgn, 0
		} else {
			bi := 0
			for i := range t.dps {
				if t.dps[i] > t.dps[bi] {
					bi = i
				}
			}
			r.dps, r.slot, r.g = t.dps[bi], t.slots[bi], t.gs[bi]
			r.replaces = best[r.slot]
			r.loss = r.ref - r.dps
			if _, pair := pairOf[r.key]; pair {
				for i := range t.dps {
					r.places = append(r.places, &place{slot: t.slots[i], replaces: best[t.slots[i]], g: t.gs[i], dps: t.dps[i], ref: refIgn})
				}
			}
		}
		r.setNote = setNote(r.c, r.g)
		bySlot[r.key] = append(bySlot[r.key], r)
	}
	// A set piece whose own piece switches a bonus on is measured without it, like a piece of any other set, and the
	// page adds the bonus's worth beside it: the item counted as no set, the rest of the gear as it was.
	if *ownBonusFlag {
		var ownJobs []job
		var own []*swapRow
		for _, t := range trials {
			r := t.row
			s := itemSetOf(r.c.id)
			if s == nil || !plainItem(r.c) {
				continue
			}
			n := int32(0)
			for _, x := range r.g {
				if x != nil && itemSetOf(x.id) == s {
					n++
				}
			}
			if !slices.Contains(setThresholds(s), n) {
				continue
			}
			g := r.g
			g[r.slot] = cloneAs(r.c, nil)
			r.g, r.ownSet, r.setLoss = g, n, r.loss
			ownJobs = append(ownJobs, job{g: g, iters: iters, out: &r.dps, bonusHit: atCap(g)})
			own = append(own, r)
		}
		log.Printf("[%s] swap ranking, set pieces without their own bonus: %d sims", run.name, len(ownJobs))
		simAll(settings, enchants, ownJobs)
		for _, r := range own {
			r.loss = r.ref - r.dps
		}
	}
	for _, t := range trials {
		r := t.row
		if hasFull(r) {
			r.fullRefP = addFull(&r.fullDps, r.g, r.hit, r.c.exp, r.slot)
			// A ring's or trinket's other place, on that place's own base.
			for _, p := range r.places {
				if p.slot == r.slot {
					continue
				}
				p.fullRefP = addFull(&p.fullDps, p.g, r.hit, r.c.exp, p.slot)
			}
		}
	}
	// Each set piece's extra rows, one per set bonus, around the gear its plain swap took.
	if *setRowsFlag {
		var extra []*swapRow
		for _, t := range trials {
			extra = append(extra, setBonusRows(t.row)...)
		}
		var setJobs []job
		for _, r := range extra {
			setJobs = append(setJobs, job{g: r.g, iters: iters, out: &r.dps, bonusHit: atCap(r.g)})
		}
		log.Printf("[%s] swap ranking, set bonus rows: %d sims", run.name, len(setJobs))
		simAll(settings, enchants, setJobs)
		for _, r := range extra {
			r.loss = r.ref - r.dps
			r.setNote = setNote(r.c, r.g)
			if r.hit > 0 {
				r.fullRefP = addFull(&r.fullDps, r.g, r.hit, r.c.exp, r.slot)
			}
			bySlot[r.key] = append(bySlot[r.key], r)
			trials = append(trials, &trial{row: r})
		}
	}
	log.Printf("[%s] swap ranking, full impact: %d sims", run.name, len(fullJobs))
	simAll(settings, enchants, fullJobs)
	for _, t := range trials {
		if r := t.row; hasFull(r) {
			r.fullRef = *r.fullRefP
			for _, p := range r.places {
				if p.slot != r.slot {
					p.fullRef = *p.fullRefP
				}
			}
		}
	}

	// Every swap past the expertise cap, a ring's or trinket's in each place it takes, again by its expertise full
	// impact, against the best gear on the same base: one reference sim per own piece's expertise.
	expRefs := map[int]*float64{}
	var expJobs []job
	expRef := func(s proto.ItemSlot) *float64 {
		oe := ownExp(s)
		k := int(math.Round(oe))
		if expRefs[k] == nil {
			expRefs[k] = new(float64)
			expJobs = append(expJobs, job{g: best, iters: iters, out: expRefs[k], bonusHit: atCap(best), bonusExp: expBase(best, oe)})
		}
		return expRefs[k]
	}
	// Each one's sims land in fresh floats first and are copied into the row or place once all have run.
	type expSwap struct{ dps, ref, simDps, simRef *float64 }
	var expSwaps []expSwap
	addExp := func(g gear, e float64, s proto.ItemSlot, dps, ref *float64) {
		d := new(float64)
		expJobs = append(expJobs, job{g: g, iters: iters, out: d, bonusHit: atCap(g), bonusExp: expBase(g, e)})
		expSwaps = append(expSwaps, expSwap{dps: dps, ref: ref, simDps: d, simRef: expRef(s)})
	}
	for _, t := range trials {
		r := t.row
		if r.worn {
			continue
		}
		if len(r.places) > 0 {
			for _, p := range r.places {
				if !overExp(p.g) {
					continue
				}
				p.expFull = true
				addExp(p.g, r.c.exp, p.slot, &p.dps, &p.ref)
				if p.slot == r.slot {
					r.expFull = true
					addExp(r.g, r.c.exp, r.slot, &r.dps, &r.ref)
				}
			}
		} else if overExp(r.g) {
			r.expFull = true
			addExp(r.g, r.c.exp, r.slot, &r.dps, &r.ref)
		}
	}
	// A worn set piece measured without its own bonus is the page's zero in its slot. Where a swap in that slot went past
	// the expertise cap, the piece is measured on the expertise base too, so those swaps meet a zero on their own base:
	// the set bonus a swap breaks is worth less there, with more attacks dodged.
	for _, t := range trials {
		r := t.row
		if !r.worn || r.ownSet == 0 || !slices.ContainsFunc(bySlot[r.key], func(x *swapRow) bool { return x.expFull }) {
			continue
		}
		oh, oe := ownHit(r.slot), ownExp(r.slot)
		d, fd := new(float64), new(float64)
		expJobs = append(expJobs, job{g: r.g, iters: iters, out: d, bonusHit: atCap(r.g), bonusExp: expBase(r.g, r.c.exp)},
			job{g: r.g, iters: iters, out: fd, bonusHit: underCap(r.g, r.hit), bonusExp: expBase(r.g, r.c.exp)})
		key := fmt.Sprintf("%d/exp%d", int(math.Round(oh)), int(math.Round(oe)))
		fr := fullRefs[key]
		if fr == nil {
			fr = new(float64)
			fullRefs[key] = fr
			expJobs = append(expJobs, job{g: best, iters: iters, out: fr, bonusHit: underCap(best, oh), bonusExp: expBase(best, oe)})
		}
		r.expBase = [4]*float64{d, expRef(r.slot), fd, fr}
	}
	log.Printf("[%s] swap ranking, past the expertise cap: %d sims", run.name, len(expJobs))
	simAll(settings, enchants, expJobs)
	for _, x := range expSwaps {
		*x.dps, *x.ref = *x.simDps, *x.simRef
	}
	for _, t := range trials {
		if r := t.row; r.expFull {
			r.loss = r.ref - r.dps
		}
	}

	out := &swapResults{Pool: run.name, BestDps: bestDps, RefAtCap: refIgn, Cutoff: refIgn * cutoffShare, GearHit: gearHit(best, enchants),
		Cap: capFor(best), GearExp: gearExp(best, enchants), ExpCap: expCap, Iterations: iters, TargetErrorPct: *targetError, Seed: *seed, Slots: map[string][]swapJSON{},
		Notes: map[string]string{}, Empty: map[string]float64{}}
	var hitRows []*swapRow
	for _, key := range keys {
		if len(emptyDps[key]) == 0 {
			out.Notes[rankName(key)] = "No item of this run fits the slot."
			continue
		}
		emptyBest := slices.Max(emptyDps[key])
		emptyLoss := refIgn - emptyBest
		out.Empty[rankName(key)] = emptyBest
		list := bySlot[key]
		slices.SortStableFunc(list, func(a, b *swapRow) int {
			if c := cmp.Compare(a.loss, b.loss); c != 0 {
				return c
			}
			return cmp.Compare(btoi(b.worn), btoi(a.worn))
		})
		var useful []*swapRow
		for _, r := range list {
			if r.worn || r.loss < emptyLoss-noiseDPS {
				useful = append(useful, r)
			}
		}
		if len(useful) == 0 {
			out.Notes[rankName(key)] = fmt.Sprintf("No %s does better than leaving the slot empty (%.1f DPS).", slotNoun(key), emptyBest)
			continue
		}
		// The worn item and anything that ties or beats it come first; the list then runs to the cutoff, at least five long.
		for i, r := range useful {
			if i < minListed || r.loss <= out.Cutoff {
				out.Slots[rankName(key)] = append(out.Slots[rankName(key)], toSwapJSON(r))
				if r.hit > 0 {
					hitRows = append(hitRows, r)
				}
			}
		}
	}
	slices.SortStableFunc(hitRows, func(a, b *swapRow) int { return cmp.Compare(fullLoss(a), fullLoss(b)) })
	for _, r := range hitRows {
		out.HitItems = append(out.HitItems, toSwapJSON(r))
	}
	for i, c := range best {
		if c == nil {
			continue
		}
		e := ""
		if id, ok := enchants[proto.ItemSlot(i)]; ok && core.EnchantAppliesToItem(id, *core.GetItemByID(c.id)) {
			e = fmt.Sprint(id)
		}
		out.Best = append(out.Best, bestJSON{Slot: slotNames[i], Item: c.name, ID: c.id, Hit: c.hit, Source: c.src.label,
			Set: setNote(c, best), Enchant: e})
	}
	if *setValsFlag {
		out.SetBonuses = setValues(run, atCap)
	}
	writeSwap(run, out)
}

// The full-impact loss: the best gear's own piece against the item, each on the base 5% under the cap. 0 for the worn item,
// unless it is measured without its own set bonus.
func fullLoss(r *swapRow) float64 {
	if r.worn && r.ownSet == 0 {
		return 0
	}
	return r.fullRef - r.fullDps
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

type swapJSON struct {
	Item     string   `json:"item"`
	ID       int32    `json:"id"`
	With     string   `json:"with,omitempty"`
	Slot     string   `json:"slot"`
	Replaces string   `json:"replaces,omitempty"`
	Hit      float64  `json:"hit"`
	DPS      float64  `json:"dps"`
	Ref      float64  `json:"ref"`
	Loss     float64  `json:"loss"`
	FullLoss *float64 `json:"full_loss,omitempty"` // for an item with hit: the loss with its hit counted in full, 5% under the cap
	// A worn set piece measured without its own bonus, in a slot with a swap past the expertise cap: that loss and its
	// full impact on the expertise base, the zero the page sets those swaps against.
	ExpBaseLoss     *float64 `json:"exp_base_loss,omitempty"`
	ExpBaseFullLoss *float64 `json:"exp_base_full_loss,omitempty"`
	Exp             float64  `json:"exp,omitempty"`
	ExpFull         bool     `json:"exp_full,omitempty"` // the swap went past the expertise cap: loss and full_loss count its expertise in full, 5% under that cap
	Worn            bool     `json:"worn,omitempty"`
	Set             string   `json:"set,omitempty"`
	Source          string   `json:"source"`
	Raid            bool     `json:"raid,omitempty"`
	Unconfirmed     bool     `json:"unconfirmed,omitempty"`
	Rank14          bool     `json:"rank14,omitempty"`
	RankOnly        bool     `json:"rank_only,omitempty"`
	Bonus           int32    `json:"bonus,omitempty"`    // a set piece's extra row: the piece count its set's bonus is switched on at
	OwnSet          int32    `json:"own_set,omitempty"`  // the loss is without the bonus the item's own piece switches on at this count
	SetLoss         *float64 `json:"set_loss,omitempty"` // with own_set: the loss with that bonus on
	// A ring or trinket in place of each of the best gear's two, by slot: a worn one has only its own slot.
	Places []placeJSON `json:"places,omitempty"`
}

type placeJSON struct {
	Slot     string   `json:"slot"`
	Replaces string   `json:"replaces,omitempty"`
	Loss     float64  `json:"loss"`
	FullLoss *float64 `json:"full_loss,omitempty"`
	ExpFull  bool     `json:"exp_full,omitempty"`
}

type bestJSON struct {
	Slot    string  `json:"slot"`
	Item    string  `json:"item"`
	ID      int32   `json:"id"`
	Hit     float64 `json:"hit"`
	Source  string  `json:"source"`
	Set     string  `json:"set,omitempty"`
	Enchant string  `json:"enchant,omitempty"`
}

type swapResults struct {
	Pool           string                `json:"pool"`
	BestDps        float64               `json:"best_dps"`
	RefAtCap       float64               `json:"ref_at_cap"` // the best gear with its hit held at the cap: every hit-ignored loss is against it
	TargetErrorPct float64               `json:"target_error_pct"`
	GearHit        float64               `json:"gear_hit"`
	Cap            float64               `json:"cap"`
	GearExp        float64               `json:"gear_exp"`
	ExpCap         float64               `json:"exp_cap"` // the gear expertise rating at which dodge (and parry, from the front) is gone
	Cutoff         float64               `json:"cutoff"`
	Iterations     int                   `json:"iterations"`
	Seed           int64                 `json:"seed"`
	Best           []bestJSON            `json:"best"`
	Slots          map[string][]swapJSON `json:"slots"`
	Empty          map[string]float64    `json:"empty"`
	Notes          map[string]string     `json:"notes"`
	HitItems       []swapJSON            `json:"hit_items"`
	SetBonuses     []setValue            `json:"set_bonuses,omitempty"` // what each bonus of every ranked set is worth in the best gear
}

func toSwapJSON(r *swapRow) swapJSON {
	s := swapJSON{Item: r.c.name, ID: r.c.id, Slot: rankName(r.key), Hit: r.hit, DPS: r.dps, Ref: r.ref, Loss: r.loss, Worn: r.worn,
		Set: r.setNote, Source: r.c.src.label, Raid: r.c.src.raid, Unconfirmed: r.c.src.unconfirmed, Rank14: r.c.src.rank14, RankOnly: rankOnlyIDs()[r.c.id], Bonus: r.bonus,
		Exp: r.c.exp, ExpFull: r.expFull}
	if r.other != nil {
		s.With = r.other.name
	}
	if r.ownSet > 0 {
		s.OwnSet, s.SetLoss = r.ownSet, &r.setLoss
	}
	if b := r.expBase; b[0] != nil {
		l, f := *b[1]-*b[0], *b[3]-*b[2]
		s.ExpBaseLoss = &l
		if r.hit > 0 {
			s.ExpBaseFullLoss = &f
		}
	}
	if hasFull(r) {
		f := fullLoss(r)
		s.FullLoss = &f
	}
	if r.replaces != nil && (r.key == proto.ItemSlot_ItemSlotFinger1 || r.key == proto.ItemSlot_ItemSlotTrinket1) {
		s.Replaces = r.replaces.name
	}
	if r.bonus == 0 && (r.key == proto.ItemSlot_ItemSlotFinger1 || r.key == proto.ItemSlot_ItemSlotTrinket1) {
		if r.worn {
			s.Places = []placeJSON{{Slot: slotNames[r.slot], Loss: s.Loss, FullLoss: s.FullLoss, ExpFull: s.ExpFull}}
		}
		for _, p := range r.places {
			pj := placeJSON{Slot: slotNames[p.slot], Replaces: p.replaces.name, ExpFull: p.expFull}
			if p.slot == r.slot {
				pj.Loss, pj.FullLoss = s.Loss, s.FullLoss
			} else {
				pj.Loss = p.ref - p.dps
				if hasFull(r) {
					f := p.fullRef - p.fullDps
					pj.FullLoss = &f
				}
			}
			s.Places = append(s.Places, pj)
		}
	}
	return s
}

func writeSwap(run *poolRun, out *swapResults) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Best gear and swap losses: pool `%s`\n\n", run.name)
	fmt.Fprintf(&b, "Best gear %.1f DPS (%.1f with its hit held at the cap), gear hit %.0f against a cap of %.0f. Seed %d, target error %.2f%%. "+
		"Loss: hit held at the cap. Full impact: the rest 5%% under the cap, the item's hit on top. A negative loss is a gain. "+
		"Gear expertise %.0f against a cap of %.0f: a swap past it is measured by its expertise full impact, the rest 5%% under that cap.\n\n",
		out.BestDps, out.RefAtCap, out.GearHit, out.Cap, out.Seed, out.TargetErrorPct, out.GearExp, out.ExpCap)
	b.WriteString("| Slot | Item | ID | Hit | Set | Source |\n|---|---|---|---|---|---|\n")
	for _, r := range out.Best {
		fmt.Fprintf(&b, "| %s | %s | %d | %.0f | %s | %s |\n", r.Slot, r.Item, r.ID, r.Hit, r.Set, r.Source)
	}
	fmt.Fprintf(&b, "\nList cutoff: %.1f DPS.\n\n", out.Cutoff)
	for _, key := range []string{"head", "neck", "shoulder", "back", "chest", "wrist", "hands", "waist", "legs", "feet", "rings", "trinkets", "main_hand", "ranged"} {
		if n, ok := out.Notes[key]; ok {
			fmt.Fprintf(&b, "## %s\n\n%s\n\n", key, n)
			continue
		}
		fmt.Fprintf(&b, "## %s (empty slot %.1f)\n\n| # | Item | ID | Hit | DPS | Loss | Full impact loss | Replaces | Set | Source |\n|---|---|---|---|---|---|---|---|---|---|\n", key, out.Empty[key])
		for i, r := range out.Slots[key] {
			name := r.Item
			if r.With != "" {
				name += " + " + r.With
			}
			if r.Worn {
				name = "**" + name + "**"
			}
			if r.Bonus > 0 {
				name += fmt.Sprintf(" (%d-piece bonus on)", r.Bonus)
			}
			if r.ExpFull {
				name += " (expertise full impact)"
			}
			full := ""
			if r.FullLoss != nil {
				full = fmt.Sprintf("%.1f", *r.FullLoss)
			}
			fmt.Fprintf(&b, "| %d | %s | %d | %.0f | %.1f | %.1f | %s | %s | %s | %s |\n", i+1, name, r.ID, r.Hit, r.DPS, r.Loss, full, r.Replaces, r.Set, r.Source)
		}
		b.WriteString("\n")
	}
	if len(out.SetBonuses) > 0 {
		b.WriteString("## Set bonuses: what each is worth in the best gear, hit at the cap\n\n| Set | Worn | Bonuses (pieces: DPS over the bonus below) |\n|---|---|---|\n")
		for _, v := range out.SetBonuses {
			var parts []string
			for _, x := range v.Bonuses {
				if x.Room {
					parts = append(parts, fmt.Sprintf("%d: %+.1f", x.Pieces, x.Worth))
				} else {
					parts = append(parts, fmt.Sprintf("%d: no room", x.Pieces))
				}
			}
			fmt.Fprintf(&b, "| %s | %d | %s |\n", v.Set, v.Worn, strings.Join(parts, ", "))
		}
		b.WriteString("\n")
	}
	b.WriteString("## Hit items, all slots, by full impact\n\n| # | Item | Slot | Hit | Full impact loss | Loss (hit ignored) | Source |\n|---|---|---|---|---|---|---|\n")
	for i, r := range out.HitItems {
		full := 0.0
		if r.FullLoss != nil {
			full = *r.FullLoss
		}
		fmt.Fprintf(&b, "| %d | %s | %s | %.0f | %.1f | %.1f | %s |\n", i+1, r.Item, r.Slot, r.Hit, full, r.Loss, r.Source)
	}
	must(os.WriteFile(filepath.Join(*outDir, run.name+".swap.md"), []byte(b.String()), 0o644))
	data, _ := json.MarshalIndent(out, "", "  ")
	must(os.WriteFile(filepath.Join(*outDir, run.name+".swap.json"), data, 0o644))
	log.Printf("[%s] wrote the swap ranking", run.name)
}

// Whether a row gets a full-impact number: an item with hit, and a worn set piece measured without its own bonus,
// whose full impact is what the page measures the rest of its slot against.
func hasFull(r *swapRow) bool {
	return r.hit > 0 && !r.worn || r.worn && r.ownSet > 0
}
