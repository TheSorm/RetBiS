//go:build with_db

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
	goproto "google.golang.org/protobuf/proto"
)

// -enchant-values: what each enchant adds to the -swap-from gear, measured the way -consumable-values measures the
// consumables (user, 2026-12-22). Every slot of the gear that an enchant can go on is a slot of the run: it is simmed
// with the gear's enchants and that slot's enchant taken off ("none"), and each enchant the slot's item takes is put on
// alone, so an enchant's value is what it adds beside the gear's other enchants.
//
// The list is every enchant the build's class and professions can use up to -phase, every version of it. Left out are
// enchants of a later phase, enchants whose stats are all defensive (defensiveIdx), and an enchant with no stats of its
// own whose sim gives the very DPS and mana of none. The gear's own enchant always shows. One effect can carry several
// database rows (Gloves - Superior Agility and Weapon - Agility share 2564), so a slot lists each effect once, under the
// row for its item's type. Enchants that need a profession are tagged with it. The tie break is the consumables'.
//
// An enchant that works against one creature type only (slayerEnchants) is simmed against that type, the weapon's none
// there too, and stays out of the tie break (user, 2026-12-30).

// The enchants that work against one creature type only, by effect. The database's rows do not say which type.
var slayerEnchants = map[int32]proto.MobType{
	249: proto.MobType_MobTypeBeast,     // Minor Beastslayer
	853: proto.MobType_MobTypeBeast,     // Lesser Beastslayer
	854: proto.MobType_MobTypeElemental, // Lesser Elemental Slayer
	912: proto.MobType_MobTypeDemon,     // Demonslaying
}

// Enchants the user left out (2026-12-22), by name part, with why. Sharpen Blade (effect 1, spell 2605) is a shaman's
// spell the database lists as an enchant.
var enchExcluded = []struct{ part, why string }{
	{"Sharpen Blade", "a shaman's spell, not an enchant (user, 2026-12-22)"},
	{"Warden's Signet", "left out by the user (2026-12-22)"},
	{"Arcane Amalgamation", "left out by the user (2026-12-22)"},
}

type enchVar struct {
	effect int32
	name   string
	wh     string // its Wowhead Forever path: the item that puts it on, else the spell that does
	icon   string
	tags   []string
	own    []float64
	inGear bool
	mob    proto.MobType // the only creature type it works against; unknown for any other
}

type enchRow struct {
	v        enchVar
	ench     map[proto.ItemSlot]int32
	sim      *buffSim
	none     *buffSim // the slot's none against the enchant's creature type; nil for any other enchant
	tie      *buffSim
	delta    []float64
	noEffect bool
	band     []enchBand
}

// One step of the haste band: haste rating added to the gear, and the slot's none and the enchant simmed there.
type enchBand struct {
	haste      float64
	none, with *buffSim
}

func (r *enchRow) best() *buffSim {
	if r.tie != nil {
		return r.tie
	}
	return r.sim
}

type enchRun struct {
	slot    proto.ItemSlot
	name    string
	none    map[proto.ItemSlot]int32
	noneSim *buffSim
	noneTie *buffSim
	rows    []*enchRow
	ties    []string
}

// The slot names the site uses: the main hand is the weapon, the rings and trinkets are numbered.
var enchSlotName = map[proto.ItemSlot]string{proto.ItemSlot_ItemSlotHead: "Head", proto.ItemSlot_ItemSlotNeck: "Neck",
	proto.ItemSlot_ItemSlotShoulder: "Shoulder", proto.ItemSlot_ItemSlotBack: "Back", proto.ItemSlot_ItemSlotChest: "Chest",
	proto.ItemSlot_ItemSlotWrist: "Wrist", proto.ItemSlot_ItemSlotHands: "Hands", proto.ItemSlot_ItemSlotWaist: "Waist",
	proto.ItemSlot_ItemSlotLegs: "Legs", proto.ItemSlot_ItemSlotFeet: "Feet", proto.ItemSlot_ItemSlotFinger1: "Ring 1",
	proto.ItemSlot_ItemSlotFinger2: "Ring 2", proto.ItemSlot_ItemSlotTrinket1: "Trinket 1", proto.ItemSlot_ItemSlotTrinket2: "Trinket 2",
	proto.ItemSlot_ItemSlotMainHand: "Weapon", proto.ItemSlot_ItemSlotOffHand: "Off hand", proto.ItemSlot_ItemSlotRanged: "Libram"}

// An enchant's Wowhead Forever page: the item that puts it on (an Arcanum, a kit), else the spell that puts it on, which
// is not always its spell_id (Crusader's spell_id 20007 is the Holy Strength aura; 20034 puts it on).
func enchLink(e *proto.UIEnchant) string {
	switch {
	case e.ItemId != 0:
		return fmt.Sprint("item=", e.ItemId)
	case len(e.ApplySpellIds) > 0:
		return fmt.Sprint("spell=", e.ApplySpellIds[0])
	}
	return fmt.Sprint("spell=", e.SpellId)
}

func cloneEnch(m map[proto.ItemSlot]int32) map[proto.ItemSlot]int32 {
	out := make(map[proto.ItemSlot]int32, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}

func enchantValues(base *proto.IndividualSimSettings, db *proto.UIDatabase) {
	start := time.Now()
	pool := strings.Split(*poolsFlag, ",")[0]
	g, gearEnch := loadGear(filepath.Join(*swapFrom, pool+".gear.json"))
	log.Printf("[%s] enchant values in %s", pool, describe(g))
	p := base.Player

	var jobs []job
	uniq := map[string]*buffSim{}
	var want func(ench map[proto.ItemSlot]int32, target float64) *buffSim
	// One sim per enchants, stop and haste rating added to the gear (haste 0 is want's).
	wantHaste := func(ench map[proto.ItemSlot]int32, target, haste float64) *buffSim {
		if haste == 0 {
			return want(ench, target)
		}
		keys := slices.Sorted(maps.Keys(ench))
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "%d:%d,", k, ench[k])
		}
		k := fmt.Sprintf("%s|%g|haste=%g", b.String(), target, haste)
		if out, ok := uniq[k]; ok {
			return out
		}
		out := &buffSim{}
		uniq[k] = out
		jobs = append(jobs, job{g: g, iters: *finalIters, out: &out.dps, done: &out.iters, reached: &out.reached, target: target,
			enchants: ench, mana: &out.mana, manaItems: true, bonusHaste: haste})
		return out
	}
	want = func(ench map[proto.ItemSlot]int32, target float64) *buffSim {
		keys := slices.Sorted(func(yield func(proto.ItemSlot) bool) {
			for k := range ench {
				if !yield(k) {
					return
				}
			}
		})
		var b strings.Builder
		for _, k := range keys {
			fmt.Fprintf(&b, "%d:%d,", k, ench[k])
		}
		k := fmt.Sprintf("%s|%g", b.String(), target)
		if out, ok := uniq[k]; ok {
			return out
		}
		out := &buffSim{}
		uniq[k] = out
		jobs = append(jobs, job{g: g, iters: *finalIters, out: &out.dps, done: &out.iters, reached: &out.reached, target: target,
			enchants: ench, mana: &out.mana, manaItems: true})
		return out
	}
	// The same against one creature type.
	wantAgainst := func(ench map[proto.ItemSlot]int32, t proto.MobType) *buffSim {
		s := goproto.Clone(base).(*proto.IndividualSimSettings)
		putAgainst(s, t)
		out := &buffSim{}
		jobs = append(jobs, job{g: g, iters: *finalIters, out: &out.dps, done: &out.iters, reached: &out.reached, settings: s,
			enchants: ench, mana: &out.mana, manaItems: true})
		return out
	}
	ref := want(gearEnch, 0)
	jobs[len(jobs)-1].manaUse = &ref.use
	empty := want(map[proto.ItemSlot]int32{}, 0)

	var left []string
	var runs []*enchRun
	for i, c := range g {
		slot := proto.ItemSlot(i)
		if c == nil {
			continue
		}
		item := *core.GetItemByID(c.id)
		seen := map[int32]bool{}
		var vars []enchVar
		for _, e := range db.Enchants {
			if seen[e.EffectId] || !core.EnchantAppliesToItem(e.EffectId, item) {
				continue
			}
			// The row for the item's own type names the effect when the effect has several (enchant 2564).
			if e.Type != item.Type && !slices.Contains(e.ExtraTypes, item.Type) && slices.ContainsFunc(db.Enchants, func(o *proto.UIEnchant) bool {
				return o.EffectId == e.EffectId && (o.Type == item.Type || slices.Contains(o.ExtraTypes, item.Type))
			}) {
				continue
			}
			seen[e.EffectId] = true
			own := make([]float64, stats.ProtoStatsLen)
			copy(own, e.GetUnitStats().GetStats())
			v := enchVar{effect: e.EffectId, name: e.Name, wh: enchLink(e), icon: e.Icon, own: own, inGear: gearEnch[slot] == e.EffectId,
				mob: slayerEnchants[e.EffectId]}
			why := ""
			if i := slices.IndexFunc(enchExcluded, func(x struct{ part, why string }) bool { return strings.Contains(e.Name, x.part) }); i >= 0 {
				why = enchExcluded[i].why
			}
			switch {
			case why != "":
			case len(e.ClassAllowlist) > 0 && !slices.Contains(e.ClassAllowlist, p.Class):
				continue
			case e.RequiredProfession != proto.Profession_ProfessionUnknown && e.RequiredProfession != p.Profession1 && e.RequiredProfession != p.Profession2:
				why = "needs " + professionName(e.RequiredProfession)
			case int(e.Phase) > *maxPhase:
				why = fmt.Sprintf("phase %d", e.Phase)
			default:
				if changes, off := statKinds(own); changes && !off && e.WeaponDamage == 0 {
					why = "defensive stats only"
				}
			}
			if e.RequiredProfession != proto.Profession_ProfessionUnknown {
				v.tags = append(v.tags, professionName(e.RequiredProfession))
			}
			if why != "" && !v.inGear {
				left = append(left, fmt.Sprintf("%s (%d, %s): %s", e.Name, e.EffectId, enchSlotName[slot], why))
				continue
			}
			if *enchIDsFlag != "" && !parseIDs(*enchIDsFlag)[e.EffectId] {
				continue
			}
			vars = append(vars, v)
		}
		if len(vars) == 0 {
			continue
		}
		sr := &enchRun{slot: slot, name: enchSlotName[slot], none: cloneEnch(gearEnch)}
		delete(sr.none, slot)
		sr.noneSim = want(sr.none, 0)
		noneStats := sheetStats(base, g, sr.none)
		for _, v := range vars {
			r := &enchRow{v: v, ench: cloneEnch(sr.none)}
			r.ench[slot] = v.effect
			st := sheetStats(base, g, r.ench)
			d := make([]float64, len(st))
			for k := range st {
				d[k] = st[k] - noneStats[k]
			}
			if nonZero(d) {
				r.delta = d
			}
			if v.mob != proto.MobType_MobTypeUnknown {
				r.none, r.sim = wantAgainst(sr.none, v.mob), wantAgainst(r.ench, v.mob)
			} else {
				r.sim = want(r.ench, 0)
			}
			sr.rows = append(sr.rows, r)
		}
		runs = append(runs, sr)
	}
	n := 0
	for _, sr := range runs {
		n += len(sr.rows)
	}
	log.Printf("[%s] enchant values: %d enchants in %d slots, %d left out, %d sims at ±%.3g%%", pool, n, len(runs), len(left), len(jobs), *targetError)
	simAll(base, gearEnch, jobs)
	eb := *targetError / 100 * ref.dps
	log.Printf("[%s] gear's enchants %.1f DPS, none %.1f DPS; error bound %.2f DPS", pool, ref.dps, empty.dps, eb)

	for _, sr := range runs {
		sr.rows = slices.DeleteFunc(sr.rows, func(r *enchRow) bool {
			if math.IsInf(r.sim.dps, -1) {
				left = append(left, fmt.Sprintf("%s (%d, %s): its sim stops with an error, see run.log", r.v.name, r.v.effect, sr.name))
				return true
			}
			if changes, _ := statKinds(r.v.own); changes || r.delta != nil {
				return false
			}
			none := sr.noneSim
			if r.none != nil {
				none = r.none
			}
			r.noEffect = r.sim.dps == none.dps && r.sim.mana == none.mana
			if r.noEffect && !r.v.inGear {
				left = append(left, fmt.Sprintf("%s (%d, %s): changes neither DPS nor mana", r.v.name, r.v.effect, sr.name))
				return true
			}
			return false
		})
	}
	runs = slices.DeleteFunc(runs, func(sr *enchRun) bool { return len(sr.rows) == 0 })
	sort.Strings(left)

	// The tie break, as the consumables': the enchants within the bound of the slot's best that no other of them is
	// known to beat, unless nothing in the slot adds more than the bound.
	jobs = nil
	for _, sr := range runs {
		if len(sr.rows) < 2 {
			continue
		}
		best := math.Inf(-1)
		for _, r := range sr.rows {
			if r.none != nil {
				continue
			}
			best = max(best, r.sim.dps)
		}
		if best-sr.noneSim.dps <= eb {
			continue
		}
		var close []*enchRow
		for _, r := range sr.rows {
			if r.none == nil && r.sim.dps >= best-eb && r.sim.dps != sr.noneSim.dps {
				close = append(close, r)
			}
		}
		dom := func(a, b *enchRow) bool {
			if a.delta == nil || b.delta == nil {
				return false
			}
			for k := range a.delta {
				if a.delta[k] < b.delta[k]-1e-9 {
					return false
				}
			}
			return true
		}
		var open []*enchRow
		for i, r := range close {
			beaten := false
			for k, o := range close {
				if o != r && dom(o, r) && !(dom(r, o) && i < k) {
					beaten = true
					break
				}
			}
			if !beaten {
				open = append(open, r)
			}
		}
		if len(open) < 2 {
			continue
		}
		sr.noneTie = want(sr.none, *buffTieError)
		for _, r := range open {
			r.tie = want(r.ench, *buffTieError)
			sr.ties = append(sr.ties, r.v.name)
		}
		log.Printf("[%s] enchant tie break %s: %s", pool, sr.name, strings.Join(sr.ties, ", "))
	}
	if len(jobs) > 0 {
		t := time.Now()
		simAll(base, gearEnch, jobs)
		log.Printf("[%s] enchant tie break: %d sims to ±%.3g%% in %s", pool, len(jobs), *buffTieError, time.Since(t).Round(time.Second))
	}

	// The haste band (-haste-band): each enchant's gain with the gear's haste moved by each offset, the enchant and the
	// slot's none simmed there to -haste-band-error (0.05%, user 2026-12-27; 0.02% took an hour a list), so the page can
	// say how much a haste enchant's value hangs on the gear's haste.
	if *hasteBand != "" {
		jobs = nil
		var offsets []float64
		for _, s := range strings.Split(*hasteBand, ",") {
			v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
			must(err)
			offsets = append(offsets, v)
		}
		for _, sr := range runs {
			for _, r := range sr.rows {
				if r.none != nil {
					continue
				}
				for _, o := range offsets {
					r.band = append(r.band, enchBand{haste: o, none: wantHaste(sr.none, *hasteBandErr, o), with: wantHaste(r.ench, *hasteBandErr, o)})
				}
			}
		}
		t := time.Now()
		simAll(base, gearEnch, jobs)
		log.Printf("[%s] enchant haste band %v: %d sims to ±%.3g%% in %s", pool, offsets, len(jobs), *hasteBandErr, time.Since(t).Round(time.Second))
	}
	writeEnchants(pool, g, ref, empty, eb, runs, left)
	log.Printf("[%s] enchant values done after %s", pool, time.Since(start).Round(time.Second))
}

type enchJSON struct {
	Name     string   `json:"name"`
	EffectID int32    `json:"effect_id"`
	Wowhead  string   `json:"wowhead"`
	Icon     string   `json:"icon,omitempty"`
	DPS      float64  `json:"dps"`
	Gain     float64  `json:"gain"`
	ErrorPct float64  `json:"error_pct"`
	Iters    int32    `json:"iterations"`
	TieBreak bool     `json:"tie_break,omitempty"`
	NoEffect bool     `json:"no_effect,omitempty"`
	InGear   bool     `json:"in_gear,omitempty"`
	Tags     []string `json:"tags,omitempty"` // the profession it needs
	// The only creature type it works against: dps and gain are against that type.
	OnlyAgainst string `json:"only_against,omitempty"`
	// Its gain with the gear's haste moved, by haste rating added (-haste-band).
	Band []enchBandJSON `json:"band,omitempty"`
}

type enchBandJSON struct {
	HasteRating float64 `json:"haste_rating"`
	Gain        float64 `json:"gain"`
}

type enchSlotJSON struct {
	Slot     string     `json:"slot"`
	Item     string     `json:"item"`
	NoneDPS  float64    `json:"none_dps"`
	TieBreak bool       `json:"tie_break,omitempty"`
	Enchants []enchJSON `json:"enchants"`
}

type enchantsJSON struct {
	HowToRead     string         `json:"how_to_read"`
	Gear          string         `json:"gear"`
	GearDPS       float64        `json:"gear_enchants_dps"`
	NoneDPS       float64        `json:"no_enchants_dps"`
	ManaUse       float64        `json:"gear_mana_use_per_s"`
	ManaGain      float64        `json:"gear_mana_gain_per_s"`
	NoneMana      float64        `json:"no_enchants_mana_gain_per_s"`
	TargetError   float64        `json:"target_error_pct"`
	TieError      float64        `json:"tie_error_pct"`
	BandError     float64        `json:"haste_band_error_pct,omitempty"` // the ± of the haste band's sims, when it ran
	ErrorBoundDPS float64        `json:"error_bound_dps"`
	Slots         []enchSlotJSON `json:"slots"`
	LeftOut       []string       `json:"left_out"`
}

func writeEnchants(pool string, g gear, ref, empty *buffSim, eb float64, runs []*enchRun, left []string) {
	out := enchantsJSON{
		HowToRead: "Each slot of the gear is simmed with the gear's enchants and that slot's enchant taken off (none_dps); each enchant its item takes " +
			"is put on alone, and gain is its DPS over none. A slot is simmed again to tie_error_pct when two or more of its enchants land within the " +
			"error bound of its best and give different stats; those rows and that slot's none_dps come from the closer sims. Mana is per second from " +
			"every source, consumables included. An enchant with only_against works against that creature type alone and is simmed against it, its " +
			"none too. left_out lists the enchants left out and why.",
		Gear: describe(g), GearDPS: ref.dps, NoneDPS: empty.dps, ManaUse: ref.use, ManaGain: ref.mana, NoneMana: empty.mana,
		TargetError: *targetError, TieError: *buffTieError, ErrorBoundDPS: eb, LeftOut: left,
	}
	if *hasteBand != "" {
		out.BandError = *hasteBandErr
	}
	tieEB := *buffTieError / 100 * ref.dps
	var md strings.Builder
	fmt.Fprintf(&md, "# Enchant values\n\nGear: %s\n\n", out.Gear)
	fmt.Fprintf(&md, "Gear's enchants: %.1f DPS. No enchants: %.1f DPS (the enchants are worth %.1f).\n\n", ref.dps, empty.dps, ref.dps-empty.dps)
	fmt.Fprintf(&md, "Every sim to ±%.3g%% (error bound %.2f DPS, shown as ~0.0); tie breaks to ±%.3g%% (bound %.2f).\n\n", *targetError, eb, *buffTieError, tieEB)
	for _, sr := range runs {
		none := sr.noneSim.dps
		if sr.noneTie != nil {
			none = sr.noneTie.dps
		}
		sj := enchSlotJSON{Slot: sr.name, Item: g[sr.slot].name, NoneDPS: none, TieBreak: sr.noneTie != nil}
		gain := func(r *enchRow) float64 {
			if r.tie != nil {
				return r.tie.dps - sr.noneTie.dps
			}
			if r.none != nil {
				return r.sim.dps - r.none.dps
			}
			return r.sim.dps - sr.noneSim.dps
		}
		rows := slices.Clone(sr.rows)
		slices.SortStableFunc(rows, func(a, b *enchRow) int { return -cmpF(gain(a), gain(b)) })
		fmt.Fprintf(&md, "## %s (%s)\n\nNone: %.1f DPS.", sr.name, sj.Item, none)
		if sr.noneTie != nil {
			fmt.Fprintf(&md, " Tie break: %s.", strings.Join(sr.ties, ", "))
		}
		md.WriteString("\n\n| Enchant | DPS | vs none | ± | Note |\n|---|---|---|---|---|\n")
		for _, r := range rows {
			b := r.best()
			bound := eb
			if r.tie != nil {
				bound = tieEB
			}
			notes := slices.Clone(r.v.tags)
			if r.tie != nil {
				notes = append(notes, "tie break")
			}
			if r.noEffect {
				notes = append(notes, "no effect")
			}
			if r.v.inGear {
				notes = append(notes, "on the gear")
			}
			only := ""
			if r.none != nil {
				only = mobName(r.v.mob)
				notes = append(notes, "only against "+only)
			}
			var band []enchBandJSON
			var steps []string
			for _, s := range r.band {
				band = append(band, enchBandJSON{HasteRating: s.haste, Gain: s.with.dps - s.none.dps})
				steps = append(steps, fmt.Sprintf("%+g haste rating %+.1f", s.haste, s.with.dps-s.none.dps))
			}
			if len(steps) > 0 {
				notes = append(notes, "haste band: "+strings.Join(steps, "; "))
			}
			fmt.Fprintf(&md, "| %s | %.2f | %s | %.3f%% | %s |\n", r.v.name, b.dps, fmtGain(gain(r), bound), b.reached, strings.Join(notes, ", "))
			sj.Enchants = append(sj.Enchants, enchJSON{Name: r.v.name, EffectID: r.v.effect, Wowhead: r.v.wh, Icon: r.v.icon, DPS: b.dps, Gain: gain(r),
				ErrorPct: b.reached, Iters: b.iters, TieBreak: r.tie != nil, NoEffect: r.noEffect, InGear: r.v.inGear, Tags: r.v.tags,
				OnlyAgainst: only, Band: band})
		}
		md.WriteString("\n")
		out.Slots = append(out.Slots, sj)
	}
	md.WriteString("## Left out\n\n")
	for _, l := range left {
		fmt.Fprintf(&md, "- %s\n", l)
	}
	data, err := json.MarshalIndent(out, "", "\t")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, pool+".enchants.json"), data, 0o644))
	must(os.WriteFile(filepath.Join(*outDir, pool+".enchants.md"), []byte(md.String()), 0o644))
	log.Printf("wrote %s", filepath.ToSlash(filepath.Join(*outDir, pool+".enchants.md")))
}
