//go:build with_db

package main

import (
	"cmp"
	"fmt"
	"log"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

var (
	// While set, every sim tops the gear's hit rating up to the gear's cap with bonus stats, so a set is judged with
	// the cap met and an item gains nothing for being the one that meets it.
	compensate bool
	// DPS per point of hit rating below the cap, measured by measureSlope.
	capSlope float64
	// The settings and enchants capFor builds its character from.
	capSettings *proto.IndividualSimSettings
	capEnchants map[proto.ItemSlot]int32
	capCache    = map[string]float64{}
	capMu       sync.Mutex
)

// The hit rating of the gear's items and enchants.
func gearHit(g gear, enchants map[proto.ItemSlot]int32) float64 {
	total := 0.0
	for _, it := range equipment(g, enchants).Items {
		if it == nil || it.Id == 0 {
			continue
		}
		item := core.NewItem(core.ItemSpec{ID: it.Id, RandomSuffix: it.RandomSuffix, Enchant: it.Enchant})
		total += core.ItemEquipmentBaseStats(item)[stats.HitRating] + core.ItemEquipmentEnchantStats(item)[stats.HitRating]
	}
	return total
}

// The gear hit rating at which the main hand's melee attacks stop missing, from the sim's own character sheet: the
// sheet's remaining miss (MeleeCritCapInfo.remaining_hit) with the gear's own hit taken away, in rating. Weapon skill
// from any source, hit from talents and buffs, and the target's level all reach it. The sheet floors total hit at
// zero, so the probe removes exactly the gear's hit and no more.
func capFor(g gear) float64 {
	var key strings.Builder
	for _, c := range g {
		if c != nil {
			fmt.Fprintf(&key, "%d:%d,", c.id, c.suffix)
		} else {
			key.WriteString("-,")
		}
	}
	capMu.Lock()
	if v, ok := capCache[key.String()]; ok {
		capMu.Unlock()
		return v
	}
	capMu.Unlock()
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: raidFor(capSettings, g, capEnchants, -gearHit(g, capEnchants)), Encounter: capSettings.Encounter})
	info := res.GetRaidStats().GetParties()[0].GetPlayers()[0].GetMeleeCritCap()
	if info == nil {
		log.Fatalf("the character sheet has no melee table for %s", describe(g))
	}
	v := info.RemainingHit * core.HitRatingPerHitPercent
	capMu.Lock()
	capCache[key.String()] = v
	capMu.Unlock()
	return v
}

// Measures the DPS each point of hit rating is worth below the cap: g simmed from 2% to 12% hit and a two-segment line
// fitted to the DPS. The fitted knee is logged beside the character sheet's cap as a check on both.
func measureSlope(run *poolRun, g gear) {
	var levels []float64
	for h := 20.0; h <= 120; h += 4 {
		levels = append(levels, h)
	}
	saved := compensate
	compensate = false
	defer func() { compensate = saved }()
	base := gearHit(g, run.enchants)
	dps := make([]float64, len(levels))
	jobs := make([]job, len(levels))
	for i, h := range levels {
		jobs[i] = job{g: g, iters: *finalIters, out: &dps[i], bonusHit: h - base}
	}
	simAll(run.settings, run.enchants, jobs)
	knee, slope := fitKnee(levels, dps)
	capSlope = slope
	log.Printf("hit: the character sheet puts the cap at %.1f gear hit rating; the DPS curve bends at %.1f; %.2f DPS per rating below it",
		capFor(g), knee, slope)
}

// The knee k and the slope below it of the continuous two-segment line a + b1*min(h, k) + b2*max(h-k, 0) that fits
// the points best, k searched in steps of half a rating point.
func fitKnee(h, d []float64) (float64, float64) {
	bestK, bestSlope, bestErr := h[0], 0.0, math.Inf(1)
	for k := h[1]; k <= h[len(h)-2]; k += 0.5 {
		var m [3][4]float64
		for i := range h {
			x := [3]float64{1, min(h[i], k), max(h[i]-k, 0)}
			for r := range 3 {
				for c := range 3 {
					m[r][c] += x[r] * x[c]
				}
				m[r][3] += x[r] * d[i]
			}
		}
		coef, ok := solve3(m)
		if !ok {
			continue
		}
		sse := 0.0
		for i := range h {
			e := coef[0] + coef[1]*min(h[i], k) + coef[2]*max(h[i]-k, 0) - d[i]
			sse += e * e
		}
		if sse < bestErr {
			bestK, bestSlope, bestErr = k, coef[1], sse
		}
	}
	return bestK, bestSlope
}

func solve3(m [3][4]float64) ([3]float64, bool) {
	for c := range 3 {
		p := c
		for r := c + 1; r < 3; r++ {
			if math.Abs(m[r][c]) > math.Abs(m[p][c]) {
				p = r
			}
		}
		if math.Abs(m[p][c]) < 1e-12 {
			return [3]float64{}, false
		}
		m[c], m[p] = m[p], m[c]
		for r := range 3 {
			if r == c {
				continue
			}
			f := m[r][c] / m[c][c]
			for k := c; k < 4; k++ {
				m[r][k] -= f * m[c][k]
			}
		}
	}
	return [3]float64{m[0][3] / m[0][0], m[1][3] / m[1][1], m[2][3] / m[2][2]}, true
}

// One way to fill a group's slots: the items it puts on, its DPS over the center gear with hit topped up to the cap,
// and the hit rating its items carry.
type option struct {
	slots map[proto.ItemSlot]*candidate
	items []*candidate // the items the rankings list it under: one, or a ring or trinket pair
	other *candidate   // the off-hand beside a one-hander
	value float64
	hit   int
	cap   float64 // the cap a main-hand option brings
	empty bool    // leaves a slot of its group empty: the baseline an item must beat to count
}

// The slots filled together: one slot, the two rings, the two trinkets, or the hands.
type group struct {
	key     proto.ItemSlot // where the rankings list the group
	weapon  bool
	options []*option
}

type plan struct {
	groups     []*group
	enchantHit int
}

type picks []*option

func (p picks) apply(g gear) gear {
	for _, o := range p {
		for slot, c := range o.slots {
			g[slot] = c
		}
	}
	return g
}

// Every group's options valued around g with hit topped up to the cap: each slot's ranked items, the main hands with
// their off-hands, and every pair of the best rings and of the best trinkets.
func buildGroups(run *poolRun, g gear) *plan {
	settings, enchants := run.settings, run.enchants
	var center float64
	simAll(settings, enchants, []job{{g: g, iters: *finalIters, out: &center}})
	p := &plan{}
	itemHit := 0.0
	for _, c := range g {
		if c != nil {
			itemHit += c.hit
		}
	}
	p.enchantHit = int(math.Round(gearHit(g, enchants) - itemHit))

	singles := []proto.ItemSlot{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, proto.ItemSlot_ItemSlotRanged}
	var emptyJobs []job
	for _, slot := range singles {
		gr := &group{key: slot}
		for _, r := range rankSlot(run, settings, enchants, g, slot, *finalIters) {
			gr.options = append(gr.options, &option{slots: map[proto.ItemSlot]*candidate{slot: r.c}, items: []*candidate{r.c},
				value: r.dps - center, hit: int(math.Round(r.c.hit))})
		}
		// The slot left empty, which every item listed for it must beat.
		empty := &option{slots: map[proto.ItemSlot]*candidate{slot: nil}, empty: true}
		gg := g
		gg[slot] = nil
		emptyJobs = append(emptyJobs, job{g: gg, iters: *finalIters, out: &empty.value})
		gr.options = append(gr.options, empty)
		p.groups = append(p.groups, gr)
	}
	simAll(settings, enchants, emptyJobs)
	for _, gr := range p.groups {
		for _, o := range gr.options {
			if o.empty {
				o.value -= center
			}
		}
	}

	mh := &group{key: proto.ItemSlot_ItemSlotMainHand, weapon: true}
	for _, r := range rankSlot(run, settings, enchants, g, proto.ItemSlot_ItemSlotMainHand, *finalIters) {
		hit := r.c.hit
		if r.other != nil {
			hit += r.other.hit
		}
		gg := g
		gg[proto.ItemSlot_ItemSlotMainHand] = r.c
		mh.options = append(mh.options, &option{
			slots: map[proto.ItemSlot]*candidate{proto.ItemSlot_ItemSlotMainHand: r.c, proto.ItemSlot_ItemSlotOffHand: r.other},
			items: []*candidate{r.c}, other: r.other, value: r.dps - center, hit: int(math.Round(hit)), cap: capFor(gg)})
	}
	p.groups = append(p.groups, mh)

	for _, pair := range [][2]proto.ItemSlot{
		{proto.ItemSlot_ItemSlotFinger1, proto.ItemSlot_ItemSlotFinger2},
		{proto.ItemSlot_ItemSlotTrinket1, proto.ItemSlot_ItemSlotTrinket2},
	} {
		p.groups = append(p.groups, pairGroup(run, g, pair, center))
	}
	return p
}

// The pairs of the best items for two like slots: the six best of either slot's ranking, up to three more that carry
// 1% hit, and the two worn now, each pair simmed in g.
func pairGroup(run *poolRun, g gear, pair [2]proto.ItemSlot, center float64) *group {
	var ranks []ranked
	for _, slot := range pair {
		ranks = append(ranks, rankSlot(run, run.settings, run.enchants, g, slot, *finalIters)...)
	}
	slices.SortStableFunc(ranks, func(a, b ranked) int { return cmp.Compare(b.dps, a.dps) })
	var pool []*candidate
	add := func(c *candidate) {
		if c != nil && !slices.Contains(pool, c) {
			pool = append(pool, c)
		}
	}
	for _, r := range ranks {
		if len(pool) < 6 {
			add(r.c)
		}
	}
	hitAdded := 0
	for _, r := range ranks {
		if r.c.hit >= 10 && !slices.Contains(pool, r.c) && hitAdded < 3 {
			add(r.c)
			hitAdded++
		}
	}
	add(g[pair[0]])
	add(g[pair[1]])

	gr := &group{key: pair[0]}
	var jobs []job
	for i, a := range pool {
		// a alone, the second slot empty: what the pair's other item must beat to count.
		lone := &option{slots: map[proto.ItemSlot]*candidate{pair[0]: a, pair[1]: nil}, items: []*candidate{a},
			hit: int(math.Round(a.hit)), empty: true}
		gr.options = append(gr.options, lone)
		gl := g
		gl[pair[0]], gl[pair[1]] = a, nil
		jobs = append(jobs, job{g: gl, iters: *finalIters, out: &lone.value})
		for _, b := range pool[i+1:] {
			if a.id == b.id || a.limitCat != 0 && a.limitCat == b.limitCat && max(1, a.limitQty) < 2 {
				continue
			}
			o := &option{slots: map[proto.ItemSlot]*candidate{pair[0]: a, pair[1]: b}, items: []*candidate{a, b},
				hit: int(math.Round(a.hit + b.hit))}
			gr.options = append(gr.options, o)
			gg := g
			gg[pair[0]], gg[pair[1]] = a, b
			jobs = append(jobs, job{g: gg, iters: *finalIters, out: &o.value})
		}
	}
	simAll(run.settings, run.enchants, jobs)
	for _, o := range gr.options {
		o.value -= center
	}
	return gr
}

// The options, one per group, of the most DPS: each option's value summed, less capSlope for each point of hit rating
// the gear falls short of its main hand's cap. allow, when set, limits which options a group may take. Under -min-set
// only picks that wear at least that many of the set's pieces count, so a state is the hit and the pieces so far.
func solve(p *plan, allow func(gi int, o *option) bool) (picks, float64) {
	const maxHit = 400
	k := minSetCount + 1 // piece counts 0 to minSetCount, the last meaning "enough"
	pieces := func(o *option) int {
		n := 0
		for _, c := range o.slots {
			if minSetCount > 0 && c != nil && c.set == minSetName {
				n++
			}
		}
		return n
	}
	neg := math.Inf(-1)
	type step struct{ opt, prev int }
	f := make([]float64, (maxHit+1)*k)
	for i := range f {
		f[i] = neg
	}
	f[0] = 0
	var weaponGroup = -1
	var steps [][]step
	var order []int
	for gi, gr := range p.groups {
		if gr.weapon {
			weaponGroup = gi
			continue
		}
		nf := make([]float64, len(f))
		st := make([]step, len(f))
		for i := range nf {
			nf[i] = neg
		}
		for s, v := range f {
			if v == neg {
				continue
			}
			h, n := s/k, s%k
			for oi, o := range gr.options {
				if allow != nil && !allow(gi, o) {
					continue
				}
				ns := min(h+o.hit, maxHit)*k + min(n+pieces(o), minSetCount)
				if v+o.value > nf[ns] {
					nf[ns] = v + o.value
					st[ns] = step{oi, s}
				}
			}
		}
		f = nf
		steps = append(steps, st)
		order = append(order, gi)
	}
	best, bestS, bestW := neg, -1, -1
	for oi, w := range p.groups[weaponGroup].options {
		if allow != nil && !allow(weaponGroup, w) {
			continue
		}
		need := w.cap - float64(w.hit+p.enchantHit)
		for s, v := range f {
			if v == neg || min(s%k+pieces(w), minSetCount) < minSetCount {
				continue
			}
			total := v + w.value - capSlope*max(0, need-float64(s/k))
			if total > best {
				best, bestS, bestW = total, s, oi
			}
		}
	}
	if bestW < 0 {
		return nil, neg
	}
	out := picks{p.groups[weaponGroup].options[bestW]}
	s := bestS
	for i := len(order) - 1; i >= 0; i-- {
		st := steps[i][s]
		out = append(out, p.groups[order[i]].options[st.opt])
		s = st.prev
	}
	return out, best
}

// How much a real sim must beat the best gear by to replace it; every sim runs the same seed, so smaller gaps are the
// paired noise of two gear sets.
const noiseDPS = 0.5

// Gear the solver proposes around a center, and its DPS in a real sim with no bonus hit.
type proposal struct {
	g     gear
	dps   float64
	label string
}

// A ranked item and the proposal that wears it.
type row struct {
	key   proto.ItemSlot
	c     *candidate
	other *candidate
	prop  int
}

// g with each pair of like slots in a fixed order, so two gears that differ only by which ring or trinket sits in which
// slot compare equal.
func canonical(g gear) gear {
	for _, pair := range [][2]proto.ItemSlot{
		{proto.ItemSlot_ItemSlotFinger1, proto.ItemSlot_ItemSlotFinger2},
		{proto.ItemSlot_ItemSlotTrinket1, proto.ItemSlot_ItemSlotTrinket2},
	} {
		a, b := g[pair[0]], g[pair[1]]
		if a != nil && b != nil && b.id < a.id {
			g[pair[0]], g[pair[1]] = b, a
		}
	}
	return g
}

// Around the gear the hit-free search found, each round values every slot's options, has the solver propose gear that
// meets the hit cap (as is, with each candidate item forced in, and with 2 to 6 pieces of each item set), and real-sims
// every proposal. The best proposal becomes the next round's center until none beats it by more than noiseDPS. The last
// round's proposals rank the items: each item's DPS is the real sim of the best gear rebuilt around it.
func refine(run *poolRun, start gear) (gear, float64, *results) {
	bestG, bestDps := canonical(start), realDps(run, []gear{start})[0]
	var props []proposal
	var rows []row
	var empties map[proto.ItemSlot]int
	for round := 1; round <= 5; round++ {
		p := buildGroups(run, bestG)
		props, rows, empties = proposals(p, bestG)
		gears := make([]gear, len(props))
		for i, pr := range props {
			gears[i] = pr.g
		}
		for i, d := range realDps(run, gears) {
			props[i].dps = d
		}
		improved := false
		for _, pr := range props {
			if pr.dps > bestDps+noiseDPS {
				bestG, bestDps, improved = pr.g, pr.dps, true
			}
		}
		log.Printf("[%s] round %d: %d proposals, best %.1f DPS at %.0f hit: %s", run.name, round, len(props), bestDps, gearHit(bestG, run.enchants), describe(bestG))
		for _, pr := range props {
			if strings.HasPrefix(pr.label, "set ") {
				log.Printf("[%s]   %s: %.1f DPS", run.name, pr.label, pr.dps)
			}
		}
		if !improved {
			break
		}
	}
	bestG, bestDps = breakTies(run, bestG, bestDps, props)
	return bestG, bestDps, rankingsFrom(rows, props, empties, bestG, bestDps)
}

// The last round's gears whose DPS is within one -target-error ± of the best, the best included, simmed again to the
// -tie-error ±: the highest wins. A tie at the search's error is most often two rings or trinkets of nearly equal
// worth. The winner keeps its DPS from the round, so the rankings compare sims of one precision.
func breakTies(run *poolRun, bestG gear, bestDps float64, props []proposal) (gear, float64) {
	if *tieError <= 0 || *targetError <= 0 {
		return bestG, bestDps
	}
	bound := *targetError / 100 * bestDps
	tied := []proposal{{g: bestG, dps: bestDps, label: "best"}}
	seen := map[gear]bool{bestG: true}
	for _, pr := range props {
		if pr.dps >= bestDps-bound && !seen[pr.g] {
			seen[pr.g] = true
			tied = append(tied, pr)
		}
	}
	if len(tied) == 1 {
		log.Printf("[%s] tie break: no gear within %.1f DPS of the best", run.name, bound)
		return bestG, bestDps
	}
	saved := compensate
	compensate = false
	defer func() { compensate = saved }()
	start := time.Now()
	dps, done, reached := make([]float64, len(tied)), make([]int32, len(tied)), make([]float64, len(tied))
	jobs := make([]job, len(tied))
	for i, t := range tied {
		jobs[i] = job{g: t.g, iters: *finalIters, out: &dps[i], target: *tieError, done: &done[i], reached: &reached[i]}
	}
	simAll(run.settings, run.enchants, jobs)
	win := 0
	for i := range tied {
		if dps[i] > dps[win] {
			win = i
		}
	}
	for i, t := range tied {
		mark := ""
		if i == win {
			mark = " (wins)"
		}
		log.Printf("[%s] tie break %s%s: %.2f DPS (±%.3f%%, %d iterations; %.1f at the search's ±): %s", run.name, t.label, mark, dps[i],
			reached[i], done[i], t.dps, swapsFrom(bestG, t.g))
	}
	log.Printf("[%s] tie break: %d gears within %.1f DPS, simmed to ±%.3f%% in %s", run.name, len(tied), bound, *tieError, time.Since(start).Round(time.Second))
	tieItemSims(run, bestG, tied[win].g)
	return tied[win].g, tied[win].dps
}

// The -tie-items gears: the tie break's winner with each item in each place of its slot, simmed as the tie break's
// gears and logged in their form, so the site reads each one's exact DPS against the piece it replaces. None of them can
// win. base is the round's best, which the logged swaps are taken from, as in the tie break's own lines.
func tieItemSims(run *poolRun, base, win gear) {
	var ids []int32
	for id := range parseIDs(*tieItems) {
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	type extra struct {
		g     gear
		label string
	}
	var extras []extra
	for _, id := range ids {
		var c *candidate
		pick := func(list []*candidate) {
			for _, x := range list {
				if x.id == id && (c == nil || x.suffix < c.suffix) {
					c = x
				}
			}
		}
		for _, list := range run.bySlot {
			pick(list)
		}
		pick(run.unconfirmed)
		if c == nil {
			log.Printf("[%s] tie break item %d: not in the pool", run.name, id)
			continue
		}
		if slices.ContainsFunc(win[:], func(w *candidate) bool { return w != nil && w.id == id }) {
			continue
		}
		for _, slot := range c.slots {
			if win[slot] == nil {
				continue
			}
			g := win
			g[slot] = c
			extras = append(extras, extra{g: g, label: "item " + nameOf(c) + " for " + nameOf(win[slot])})
		}
	}
	if len(extras) == 0 {
		return
	}
	saved := compensate
	compensate = false
	defer func() { compensate = saved }()
	start := time.Now()
	gears := make([]gear, len(extras))
	dps, done, reached := make([]float64, len(extras)), make([]int32, len(extras)), make([]float64, len(extras))
	jobs := make([]job, len(extras))
	for i, e := range extras {
		gears[i] = e.g
		jobs[i] = job{g: e.g, iters: *finalIters, out: &dps[i], target: *tieError, done: &done[i], reached: &reached[i]}
	}
	simAll(run.settings, run.enchants, jobs)
	searchDps := realDps(run, gears)
	for i, e := range extras {
		log.Printf("[%s] tie break %s: %.2f DPS (±%.3f%%, %d iterations; %.1f at the search's ±): %s", run.name, e.label, dps[i],
			reached[i], done[i], searchDps[i], swapsFrom(base, e.g))
	}
	log.Printf("[%s] tie break items: %d gears simmed to ±%.3f%% in %s", run.name, len(extras), *tieError, time.Since(start).Round(time.Second))
}

// The items g wears that base does not, by slot; "as is" for the same gear.
func swapsFrom(base, g gear) string {
	var out []string
	for slot := range g {
		if g[slot] != base[slot] {
			out = append(out, slotNames[slot]+"="+nameOf(g[slot]))
		}
	}
	if len(out) == 0 {
		return "as is"
	}
	return strings.Join(out, ", ")
}

// The lists a report shows: each slot's items that beat its empty slot, best first, cut at the DPS cutoff but never
// below five; a note for each slot where nothing beats empty; and every listed-worthy item that carries hit, pooled.
type results struct {
	slots    map[proto.ItemSlot][]ranked
	notes    map[proto.ItemSlot]string
	empty    map[proto.ItemSlot]float64 // the best real DPS with the slot (or one of a pair's slots) empty
	hitItems []ranked
	cutoff   float64
}

// The share of the best gear's DPS within which an item stays in its slot's list.
const cutoffShare = 0.10

// The fewest items a slot's list shows, cutoff or not.
const minListed = 5

// The real DPS of each gear, with no bonus hit.
func realDps(run *poolRun, gears []gear) []float64 {
	saved := compensate
	compensate = false
	defer func() { compensate = saved }()
	out := make([]float64, len(gears))
	jobs := make([]job, len(gears))
	for i, g := range gears {
		jobs[i] = job{g: g, iters: *finalIters, out: &out[i]}
	}
	simAll(run.settings, run.enchants, jobs)
	return out
}

// The solver's gear around center: unforced, with each group's items forced in one at a time, with each group left
// empty (a pair group with one of its slots empty), and with the k best pieces of each item set for k from 2 to 6.
// Identical gears are proposed once. empties maps each group to its empty proposal.
func proposals(p *plan, center gear) (props []proposal, rows []row, empties map[proto.ItemSlot]int) {
	empties = map[proto.ItemSlot]int{}
	index := map[gear]int{}
	propose := func(pk picks, label string) int {
		if pk == nil {
			return -1
		}
		g := canonical(pk.apply(center))
		if !legal(g) || !meetsMinSet(g) {
			return -1
		}
		if i, ok := index[g]; ok {
			return i
		}
		index[g] = len(props)
		props = append(props, proposal{g: g, label: label})
		return len(props) - 1
	}
	pk, _ := solve(p, nil)
	propose(pk, "solver")
	propose(picks{}, "center")

	for gi, gr := range p.groups {
		pair := gr.key == proto.ItemSlot_ItemSlotFinger1 || gr.key == proto.ItemSlot_ItemSlotTrinket1
		if fp, _ := solve(p, func(i int, x *option) bool { return i != gi || x.empty }); fp != nil {
			empties[gr.key] = propose(fp, "empty "+slotNames[gr.key])
			// The center with only this slot emptied, and for a pair each of its two slots in turn.
			slots := []proto.ItemSlot{gr.key}
			if pair {
				slots = append(slots, gr.key+1)
			}
			for _, s := range slots {
				propose(picks{&option{slots: map[proto.ItemSlot]*candidate{s: nil}}}, "center without "+slotNames[s])
			}
		}
		type forced struct {
			c, other *candidate
			pk       picks
			value    float64
		}
		var list []forced
		seen := map[*candidate]bool{}
		for _, o := range gr.options {
			for _, c := range o.items {
				if seen[c] {
					continue
				}
				seen[c] = true
				var allow func(int, *option) bool
				if !pair {
					target := o
					allow = func(i int, x *option) bool { return i != gi || x == target }
				} else {
					allow = func(i int, x *option) bool { return i != gi || slices.Contains(x.items, c) }
				}
				fp, v := solve(p, allow)
				if fp != nil {
					list = append(list, forced{c: c, other: o.other, pk: fp, value: v})
				}
			}
		}
		for _, f := range list {
			if i := propose(f.pk, "forced "+f.c.name); i >= 0 {
				rows = append(rows, row{key: gr.key, c: f.c, other: f.other, prop: i})
			}
		}
	}

	// Set bonuses do not add up slot by slot, so each set is also tried with its k best pieces forced in.
	type piece struct {
		gi  int
		opt *option
	}
	sets := map[string][]piece{}
	for gi, gr := range p.groups {
		bestBySet := map[string]*option{}
		for _, o := range gr.options {
			if o.empty || len(o.items) != 1 || o.items[0].set == "" {
				continue
			}
			if prev := bestBySet[o.items[0].set]; prev == nil || o.value > prev.value {
				bestBySet[o.items[0].set] = o
			}
		}
		for set, o := range bestBySet {
			sets[set] = append(sets[set], piece{gi, o})
		}
	}
	for set, pieces := range sets {
		slices.SortStableFunc(pieces, func(a, b piece) int { return cmp.Compare(b.opt.value, a.opt.value) })
		for k := 2; k <= min(6, len(pieces)); k++ {
			chosen := map[int]*option{}
			for _, pc := range pieces[:k] {
				chosen[pc.gi] = pc.opt
			}
			fp, _ := solve(p, func(i int, x *option) bool { o, ok := chosen[i]; return !ok || x == o })
			propose(fp, fmt.Sprintf("set %s x%d", set, k))
		}
	}
	return props, rows, empties
}

// Each group's rows as rankings, best first: an item's DPS is its proposal's real sim, its loss the gap to the best
// gear, and its swaps the other slots that proposal changes against the best gear.
func rankingsFrom(rows []row, props []proposal, empties map[proto.ItemSlot]int, best gear, bestDps float64) *results {
	out := map[proto.ItemSlot][]ranked{}
	for _, r := range rows {
		// Any proposal that wears the item is gear with it on: the item's DPS is the best of them. An item in the best
		// gear keeps the best gear, as the refinement does, unless a proposal beats it by more than the noise.
		wears := func(g gear) bool {
			return slices.Contains(g[:], r.c) && (r.other == nil || slices.Contains(g[:], r.other))
		}
		pr, margin := props[r.prop], 0.0
		if wears(best) {
			pr, margin = proposal{g: best, dps: bestDps, label: "best"}, noiseDPS
		}
		for _, other := range props {
			if other.dps > pr.dps+margin && wears(other.g) {
				pr, margin = other, 0
			}
		}
		var swaps []string
		for i := range pr.g {
			slot := proto.ItemSlot(i)
			if slot == proto.ItemSlot_ItemSlotFinger2 || slot == proto.ItemSlot_ItemSlotTrinket2 {
				continue // compared with the first slot of the pair
			}
			olds, news := []*candidate{best[i]}, []*candidate{pr.g[i]}
			if slot == proto.ItemSlot_ItemSlotFinger1 || slot == proto.ItemSlot_ItemSlotTrinket1 {
				olds, news = []*candidate{best[i], best[i+1]}, []*candidate{pr.g[i], pr.g[i+1]}
			}
			var gone, came []*candidate
			for _, o := range olds {
				if !slices.Contains(news, o) {
					gone = append(gone, o)
				}
			}
			for _, n := range news {
				if !slices.Contains(olds, n) && n != r.c && n != r.other {
					came = append(came, n)
				}
			}
			if slot == proto.ItemSlot_ItemSlotMainHand || slot == proto.ItemSlot_ItemSlotOffHand || len(came) == 0 {
				continue // the item's own change, or a slot it took over
			}
			for j, n := range came {
				old := (*candidate)(nil)
				if j < len(gone) {
					old = gone[j]
				}
				swaps = append(swaps, nameOf(old)+" -> "+nameOf(n))
			}
		}
		out[r.key] = append(out[r.key], ranked{c: r.c, other: r.other, dps: pr.dps, loss: max(0, bestDps-pr.dps), hit: r.c.hit, swaps: swaps,
			setNote: setNote(r.c, pr.g), key: r.key})
	}
	res := &results{slots: map[proto.ItemSlot][]ranked{}, notes: map[proto.ItemSlot]string{}, empty: map[proto.ItemSlot]float64{},
		cutoff: bestDps * cutoffShare}
	worn := func(r ranked) int {
		if slices.Contains(best[:], r.c) {
			return 1
		}
		return 0
	}
	for k, list := range out {
		// A proposal within the noise above the best gear is a tie with it, and the worn item heads the tie.
		slices.SortStableFunc(list, func(a, b ranked) int {
			if c := cmp.Compare(min(b.dps, bestDps), min(a.dps, bestDps)); c != 0 {
				return c
			}
			return cmp.Compare(worn(b), worn(a))
		})
		// The best real DPS of any proposal that leaves the slot, or one of a pair's slots, empty.
		floor := math.Inf(-1)
		if _, ok := empties[k]; ok {
			pair := k == proto.ItemSlot_ItemSlotFinger1 || k == proto.ItemSlot_ItemSlotTrinket1
			for _, pr := range props {
				if pr.g[k] == nil || pair && pr.g[k+1] == nil {
					floor = max(floor, pr.dps)
				}
			}
			res.empty[k] = floor
		}
		var useful []ranked
		for _, r := range list {
			if r.dps > floor+noiseDPS {
				useful = append(useful, r)
			}
		}
		if len(useful) == 0 {
			res.notes[k] = fmt.Sprintf("No %s in this pool does better than leaving the slot empty (%.1f DPS).", slotNoun(k), floor)
			continue
		}
		for _, r := range useful {
			if r.hit > 0 {
				res.hitItems = append(res.hitItems, r)
			}
		}
		for i, r := range useful {
			if i < minListed || r.loss <= res.cutoff {
				res.slots[k] = append(res.slots[k], r)
			}
		}
	}
	slices.SortStableFunc(res.hitItems, func(a, b ranked) int {
		if c := cmp.Compare(a.loss, b.loss); c != 0 {
			return c
		}
		return cmp.Compare(worn(b), worn(a))
	})
	return res
}

// What a slot holds, for the notes.
func slotNoun(k proto.ItemSlot) string {
	switch k {
	case proto.ItemSlot_ItemSlotRanged:
		return "libram"
	case proto.ItemSlot_ItemSlotFinger1:
		return "ring"
	case proto.ItemSlot_ItemSlotTrinket1:
		return "trinket"
	}
	return slotNames[k] + " item"
}

// For a set piece, how many of its set g wears, the bonuses that count reaches, and the bonus this piece completes
// (the threshold the count meets exactly), from the set's registration in the sim. Empty for an item in no set.
func setNote(c *candidate, g gear) string {
	if c.set == "" {
		return ""
	}
	n := int32(0)
	for _, x := range g {
		if x != nil && x.set == c.set {
			n++
		}
	}
	var thresholds []int32
	for _, s := range core.ItemSets() {
		if s.Name == c.set || s.AlternativeName == c.set {
			for t := range s.Bonuses {
				thresholds = append(thresholds, t)
			}
			break
		}
	}
	slices.Sort(thresholds)
	var active []string
	completes := int32(0)
	for _, t := range thresholds {
		if t <= n {
			active = append(active, fmt.Sprint(t))
		}
		if t == n {
			completes = t
		}
	}
	note := fmt.Sprintf("%d %s pieces worn", n, c.set)
	if len(active) == 0 {
		return note + ", no bonus active"
	}
	note += "; " + strings.Join(active, ", ") + "-piece bonus active"
	if completes > 0 {
		note += fmt.Sprintf("; this piece completes the %d-piece", completes)
	}
	return note
}
