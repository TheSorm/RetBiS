//go:build with_db

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	_ "github.com/wowsims/forever/sim/encounters" // The bosses' own fights.
	"google.golang.org/protobuf/encoding/protojson"
	goproto "google.golang.org/protobuf/proto"
)

// -boss-sets: small changes to a finished set for each raid boss (user, 2026-12-29). Around the -swap-from gear, in each
// boss's fight from the -boss-sets file (its creature type, family, raid zone and kill time, or the sim's own fight
// where it has one), it takes in the items with a bonus against that boss or in that raid, and the consumables with one,
// as long as each adds more than the error bound. An ordinary item comes in only to give back hit or expertise such an
// item cost (user). Nothing keeps a set bonus: a piece goes when the sim says so (user).
//
// One round: every such item and consumable is screened with the hit and expertise it costs given back, first in few
// iterations, then the best in more and more, so a swap worth a few DPS is not lost in a short sim's noise. The best of those are simmed as they are and beside each repair item, and the best
// of these to -boss-error. The best one is taken if it beats the set by more than the bound; then the next round starts
// from it, without the items the first cut put far behind. Two such items of one set are also tried together, since their
// bonus needs both. After every boss has run, each boss also tries the changes the others ended with (a swap that pays
// only beside another is easily missed) and goes on from the best of them. At the end every change is
// taken back alone, which gives its own worth, and goes if that is within the bound.
//
// A slaying potion is drunk a minute before the pull and comes on top of the in-fight potions (user, 2026-12-29): its
// bonus lasts 5 minutes but it holds the other potions back for only 2. In a fight that outlasts it, it is drunk again,
// unless the fights file has mana_potions: then it is drunk before the pull only, and every potion in the fight, the
// unchanged set's too, is a mana potion (Umbrinoth, whose long fight drains the mana; user, 2026-12-29).
//
// A boss with targets in the fights file is fought in its phases, one creature after the other or several at once
// (phases.go), and an item counts as the boss's if it has a bonus against any of them.
//
// -boss-keep takes the changes of an earlier result instead of searching, and sims them and their worth again. One within
// the bound still goes. With or without it, the bosses left out by -boss-names keep their earlier result.
//
// Each boss also gets the set's DPS in the same fight with no creature type, family or zone, so what the set already
// wears against the boss counts in its gain there (against an Undead or a Demon that fight keeps Exorcism, exorcismFight), and each item it keeps that has a bonus against the boss gets how much
// that bonus is worth there (user, 2026-12-29).
var (
	bossSets     = flag.String("boss-sets", "", "with -swap-from, a fights file (inputs/boss_fights.json): find each boss's changes to that gear (<pool>.bosses.json) and stop")
	bossNames    = flag.String("boss-names", "", "with -boss-sets, only these bosses by id, comma-separated")
	bossFixes    = flag.String("boss-fixes", "", "with -boss-sets, a <pool>.swap.json whose hit and expertise items may repair the cap")
	bossKeepFrom = flag.String("boss-keep", "", "with -boss-sets, an earlier <pool>.bosses.json: sim its changes again without a search")
	bossError    = flag.Float64("boss-error", 0.07, "with -boss-sets, the ± (percent of the mean) a change is decided at")
)

const (
	bossCutIters    = 400  // ±0.5%
	bossScreenIters = 2000 // ±0.2%
	bossCloseIters  = 5000 // ±0.14%
	// How many changes go on, of those that cost no hit or expertise and again of those that do: with it given back a
	// change that costs some looks better than any repair may make it, and would crowd out the small sure ones.
	bossCutKeep   = 12
	bossCloseKeep = 5     // to bossCloseIters, after the screen and again after the repairs
	bossKeep      = 3     // tried as they are and beside the repairs
	bossFinals    = 3     // to -boss-error
	bossRepairs   = 10    // repair items tried beside a change
	bossFar       = 0.985 // an item under this share of the set's DPS in the first cut is not tried again
	bossRounds    = 8
)

type bossFight struct {
	ID          int          `json:"id"`
	Name        string       `json:"name"`
	MobType     string       `json:"mob_type"`
	Family      string       `json:"family"`
	Duration    float64      `json:"duration"`
	Variation   float64      `json:"variation"`
	Preset      string       `json:"preset"`
	ManaPotions bool         `json:"mana_potions"` // one slaying potion before the pull, then mana potions only
	Room        int32        `json:"room"`         // the place in the raid the boss stands in, with areas of its own; 0 is the raid itself
	Targets     []bossTarget `json:"targets"`      // the creatures of a boss with phases (phases.go), instead of mob_type and family
}

type bossFile struct {
	Raids []struct {
		Name   string      `json:"name"`
		Zone   int32       `json:"zone"`
		Bosses []bossFight `json:"bosses"`
	} `json:"raids"`
}

// A gear with the consumables changed from the build's.
type bossState struct {
	g    gear
	cons map[consField]int32
}

func (s bossState) with(slot proto.ItemSlot, c *candidate) bossState {
	s.g[slot] = c
	return s
}

func (s bossState) drink(f consField, id int32) bossState {
	s.cons = maps.Clone(s.cons)
	if s.cons == nil {
		s.cons = map[consField]int32{}
	}
	s.cons[f] = id
	return s
}

type bossChange struct {
	Slot   string  `json:"slot"`
	From   int32   `json:"from,omitempty"`
	To     int32   `json:"to"`
	Suffix int32   `json:"suffix,omitempty"`
	Item   string  `json:"item"`
	Gain   float64 `json:"gain"`             // what the set loses without this change alone
	Repair bool    `json:"repair,omitempty"` // no bonus here: it gives back hit or expertise
	// Changes that need each other share a group number, and their gain is what the set loses without all of them.
	Group     int     `json:"group,omitempty"`
	GroupGain float64 `json:"group_gain,omitempty"`

	undo func(bossState) bossState // the state with this change taken back
}

type bossResult struct {
	Boss        int          `json:"boss"`
	Name        string       `json:"name"`
	None        float64      `json:"none"` // the set as it is, in the fight with no type, family or zone
	Base        float64      `json:"base"`
	DPS         float64      `json:"dps"`
	Bound       float64      `json:"bound"`
	Items       []bossChange `json:"items"`
	Consumables []bossChange `json:"consumables"`
	Worn        []bossChange `json:"worn"` // items kept from the set that are worth more here; gain is how much more
	Hit         float64      `json:"hit"`
	HitCap      float64      `json:"hit_cap"`
	Link        string       `json:"link"`
}

// The boss's fight: its preset's targets, or the spec defaults' target as the boss's creature type.
func fightSettings(base *proto.IndividualSimSettings, db *proto.UIDatabase, zone *proto.UIZone, f bossFight) *proto.IndividualSimSettings {
	s := goproto.Clone(base).(*proto.IndividualSimSettings)
	enc := s.Encounter
	enc.Duration, enc.DurationVariation = f.Duration, f.Variation
	putInZone(s, zone)
	if f.Preset != "" {
		i := slices.IndexFunc(db.Encounters, func(e *proto.PresetEncounter) bool { return e.Path == f.Preset })
		if i < 0 {
			log.Fatalf("%s: the database has no fight %q", f.Name, f.Preset)
		}
		enc.Targets = nil
		for _, t := range db.Encounters[i].Targets {
			enc.Targets = append(enc.Targets, goproto.Clone(t.Target).(*proto.Target))
		}
		return s
	}
	if len(f.Targets) > 0 {
		enc.Targets = phaseTargets(enc.Targets[0], f)
		judgeAgain(s)
		return s
	}
	for _, t := range enc.Targets {
		t.MobType, t.CreatureFamily = mobType(f.Name, f.MobType), creatureFamily(f.Name, f.Family)
	}
	return s
}

// The fight with no creature type, family or zone.
func plainFight(fight *proto.IndividualSimSettings) *proto.IndividualSimSettings {
	return fightWithout(fight, true, true, true)
}

// The plain fight a boss's gain is measured from. The rotation casts Exorcism on Undead and Demons alone, so against one
// of them the plain fight's targets are whichever of the two no item in g has a bonus against: Exorcism is in it, and only
// the gear and consumables make the gain (user, 2026-12-29).
func exorcismFight(fight *proto.IndividualSimSettings, db *proto.UIDatabase, boss []proto.MobType, g gear) *proto.IndividualSimSettings {
	s := plainFight(fight)
	types := []proto.MobType{proto.MobType_MobTypeUndead, proto.MobType_MobTypeDemon}
	if !slices.ContainsFunc(types, func(t proto.MobType) bool { return slices.Contains(boss, t) }) {
		return s
	}
	for _, t := range types {
		worn := slices.ContainsFunc(db.Items, func(it *proto.UIItem) bool {
			return slices.ContainsFunc(g[:], func(c *candidate) bool { return c != nil && c.id == it.Id }) && hasTypeBonus(it, t)
		})
		if worn {
			continue
		}
		for _, target := range s.Encounter.Targets {
			target.MobType = t
		}
		return s
	}
	log.Fatal("the set has a bonus against both Undead and Demons, so no plain fight has Exorcism alone")
	return nil
}

// Whether the item has a bonus against the creature type.
func hasTypeBonus(it *proto.UIItem, t proto.MobType) bool {
	if slices.Contains(it.MobTypes, t) {
		return true
	}
	for _, o := range it.ScalingOptions {
		for _, m := range o.MobTypeStats {
			if slices.Contains(m.MobTypes, t) {
				return true
			}
		}
	}
	return false
}

// The fight without the creature type, the family or the zone.
func fightWithout(fight *proto.IndividualSimSettings, mobType, family, zone bool) *proto.IndividualSimSettings {
	s := goproto.Clone(fight).(*proto.IndividualSimSettings)
	if zone {
		s.Encounter.AreaTypes, s.Encounter.ZoneId = nil, 0
	}
	for _, t := range s.Encounter.Targets {
		if mobType {
			t.MobType = proto.MobType_MobTypeUnknown
		}
		if family {
			t.CreatureFamily = proto.CreatureFamily_CreatureFamilyUnknown
		}
	}
	return s
}

func mobType(boss, name string) proto.MobType {
	v, ok := proto.MobType_value["MobType"+name]
	if !ok {
		log.Fatalf("%s: unknown mob type %q", boss, name)
	}
	return proto.MobType(v)
}

func creatureFamily(boss, name string) proto.CreatureFamily {
	if name == "" {
		return proto.CreatureFamily_CreatureFamilyUnknown
	}
	v, ok := proto.CreatureFamily_value["CreatureFamily"+name]
	if !ok {
		log.Fatalf("%s: unknown creature family %q", boss, name)
	}
	return proto.CreatureFamily(v)
}

// The creature types and families of all the boss's targets.
func bossTypes(f bossFight) (types []proto.MobType, families []proto.CreatureFamily) {
	targets := f.Targets
	if len(targets) == 0 {
		targets = []bossTarget{{MobType: f.MobType, Family: f.Family}}
	}
	for _, t := range targets {
		types = append(types, mobType(f.Name, t.MobType))
		if t.Family != "" {
			families = append(families, creatureFamily(f.Name, t.Family))
		}
	}
	return types, families
}

// Whether the item has a bonus against one of the boss's targets or in its raid.
func bossItem(it *proto.UIItem, zone *proto.UIZone, f bossFight) bool {
	types, families := bossTypes(f)
	return slices.ContainsFunc(types, func(t proto.MobType) bool { return hasTypeBonus(it, t) }) ||
		slices.ContainsFunc(families, func(c proto.CreatureFamily) bool { return slices.Contains(it.CreatureFamilies, c) }) ||
		slices.ContainsFunc(it.AreaTypes, func(a proto.AreaType) bool { return slices.Contains(zone.AreaTypes, a) })
}

// The consumables with a bonus against the boss or in its raid, by field. The holy waters hurt Undead alone.
func bossConsumables(db *proto.UIDatabase, zone *proto.UIZone, f bossFight) map[consField][]*proto.Consumable {
	out := map[consField][]*proto.Consumable{}
	types, _ := bossTypes(f)
	for _, c := range db.Consumables {
		match := false
		for _, m := range c.MobTypeStats {
			match = match || slices.ContainsFunc(types, func(t proto.MobType) bool { return slices.Contains(m.MobTypes, t) })
		}
		for _, z := range c.ZoneStats {
			match = match || slices.Contains(z.ZoneIds, zone.Id)
		}
		if slices.Contains(types, proto.MobType_MobTypeUndead) && (c.Id == 13180 || c.Id == 22151) {
			match = true
		}
		if !match {
			continue
		}
		switch c.Type {
		case proto.ConsumableType_ConsumableTypePotion:
			out[cfPrePot] = append(out[cfPrePot], c)
		case proto.ConsumableType_ConsumableTypeFlask:
			out[cfFlask] = append(out[cfFlask], c)
		case proto.ConsumableType_ConsumableTypeExplosive:
			out[cfExplosive] = append(out[cfExplosive], c)
		default:
			log.Printf("%s: %s (%d) has a bonus here, but its kind of consumable is not tried", f.Name, c.Name, c.Id)
		}
	}
	return out
}

// The hit and expertise items of a swap ranking, best first by their full impact where it has one.
func repairIDs(path string) []int32 {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	must(err)
	var file struct {
		Slots map[string][]struct {
			ID       int32    `json:"id"`
			Hit      float64  `json:"hit"`
			Exp      float64  `json:"exp"`
			Loss     float64  `json:"loss"`
			FullLoss *float64 `json:"full_loss"`
			Worn     bool     `json:"worn"`
		} `json:"slots"`
	}
	must(json.Unmarshal(data, &file))
	type row struct {
		id   int32
		loss float64
	}
	var rows []row
	for slot, list := range file.Slots {
		if slot == "main_hand" {
			continue
		}
		for _, r := range list {
			if r.Hit <= 0 && r.Exp <= 0 {
				continue
			}
			loss := r.Loss
			if r.FullLoss != nil {
				loss = *r.FullLoss
			}
			rows = append(rows, row{r.ID, loss})
		}
	}
	slices.SortFunc(rows, func(a, b row) int {
		if c := cmpF(a.loss, b.loss); c != 0 {
			return c
		}
		return int(a.id - b.id)
	})
	var ids []int32
	for _, r := range rows {
		if !slices.Contains(ids, r.id) && len(ids) < 3*bossRepairs {
			ids = append(ids, r.id)
		}
	}
	return ids
}

type bossRun struct {
	fight    *proto.IndividualSimSettings
	enchants map[proto.ItemSlot]int32
	special  map[int32]bool
	specials []*candidate
	repairs  []*candidate
	cons     map[consField][]*proto.Consumable
	mixed    map[string]*proto.IndividualSimSettings
	once     bool // the slaying potion is drunk before the pull only
	keep     bool // start from the -boss-keep changes instead of searching
}

func (r *bossRun) settings(cons map[consField]int32) *proto.IndividualSimSettings {
	key := fmt.Sprint(cons)
	if s, ok := r.mixed[key]; ok {
		return s
	}
	s := goproto.Clone(r.fight).(*proto.IndividualSimSettings)
	for f, id := range cons {
		if f == cfPrePot {
			drinkBefore(s, id, r.potionAura(id), r.once)
			continue
		}
		*consPtr(consSpec(s), f) = id
	}
	r.mixed[key] = s
	return s
}

// The spell whose aura a potion of the boss's gives.
func (r *bossRun) potionAura(id int32) int32 {
	i := slices.IndexFunc(r.cons[cfPrePot], func(c *proto.Consumable) bool { return c.Id == id })
	return r.cons[cfPrePot][i].ItemEffects[0].BuffId
}

// How long before the pull a slaying potion is drunk (user, 2026-12-29).
const prePotAt = "-60s"

// Drinks the potion before the pull, and unless once again whenever its aura is gone. It is not the offensive potion, so the
// rotation's cooldowns keep drinking that one.
func drinkBefore(s *proto.IndividualSimSettings, id, aura int32, once bool) {
	c := consSpec(s)
	c.Potions = append(c.Potions, id)
	cast := fmt.Sprintf(`"castSpell":{"spellId":{"itemId":%d}}`, id)
	pre, again := &proto.APLPrepullAction{}, &proto.APLListItem{}
	must(protojson.Unmarshal([]byte(fmt.Sprintf(`{"action":{%s},"doAtValue":{"const":{"val":%q}}}`, cast, prePotAt)), pre))
	must(protojson.Unmarshal([]byte(fmt.Sprintf(`{"action":{"condition":{"auraIsInactive":{"auraId":{"spellId":%d}}},%s}}`, aura, cast)), again))
	rot := s.Player.Rotation
	rot.PrepullActions = append([]*proto.APLPrepullAction{pre}, rot.PrepullActions...)
	if !once {
		rot.PriorityList = append([]*proto.APLListItem{again}, rot.PriorityList...)
	}
}

// The states' DPS in iters iterations, or to the target ± when that is over 0. giveBack adds the hit and expertise each
// state has less than it, up to the caps.
func (r *bossRun) sim(states []bossState, iters int, target float64, giveBack *bossState) []float64 {
	dps := make([]float64, len(states))
	jobs := make([]job, len(states))
	for i, s := range states {
		j := job{g: s.g, iters: iters, target: target, out: &dps[i], settings: r.settings(s.cons)}
		if giveBack != nil {
			j.bonusHit, j.bonusExp = r.lost(giveBack.g, s.g)
		}
		jobs[i] = j
	}
	simAll(r.fight, r.enchants, jobs)
	return dps
}

// The useful hit and expertise rating g has less than from.
func (r *bossRun) lost(from, g gear) (hit, exp float64) {
	useful := func(have func(gear, map[proto.ItemSlot]int32) float64, limit func(gear) float64) float64 {
		return max(0, min(have(from, r.enchants), limit(g))-have(g, r.enchants))
	}
	return useful(gearHit, capFor), useful(gearExp, expCapFor)
}

func (r *bossRun) changes(cur bossState, items []*candidate) []bossState {
	var out []bossState
	for _, c := range items {
		for _, slot := range c.slots {
			if slot == proto.ItemSlot_ItemSlotOffHand || slot == proto.ItemSlot_ItemSlotMainHand && !c.twoHand {
				continue
			}
			if old := cur.g[slot]; old != nil && old.key() == c.key() {
				continue
			}
			if next := cur.with(slot, c); legal(next.g) {
				out = append(out, next)
			}
		}
	}
	return out
}

// The n states of the most DPS above floor.
func bestStates(states []bossState, dps []float64, n int, floor float64) []bossState {
	order := make([]int, len(states))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return cmpF(dps[b], dps[a]) })
	var out []bossState
	for _, i := range order {
		if len(out) < n && dps[i] > floor {
			out = append(out, states[i])
		}
	}
	return out
}

// The changes of two items of one set at once.
func (r *bossRun) pairs(cur bossState, items []*candidate) []bossState {
	var out []bossState
	for i, a := range items {
		for _, b := range items[i+1:] {
			if a.set == "" || a.set != b.set || a.id == b.id {
				continue
			}
			for _, one := range r.changes(cur, []*candidate{a}) {
				for _, two := range r.changes(one, []*candidate{b}) {
					if differs(cur.g, two.g) == 2 {
						out = append(out, two)
					}
				}
			}
		}
	}
	return out
}

// Whether a state found for another boss holds to the rules here: one change at least has a bonus here, and the others
// were repairs there.
func (r *bossRun) fits(base, s bossState, there *bossRun) bool {
	special := false
	for i, c := range s.g {
		if c == nil || base.g[i] != nil && base.g[i].key() == c.key() {
			continue
		}
		if r.special[c.id] {
			special = true
		} else if there.special[c.id] {
			return false
		}
	}
	return special
}

// Goes on from cur, whose DPS is curDps, until no change adds more than the bound.
func (r *bossRun) optimize(cur bossState, curDps, bound float64) (bossState, float64) {
	specials := r.specials
	for range bossRounds {
		tries := append(r.changes(cur, specials), r.pairs(cur, specials)...)
		for _, f := range slices.Sorted(maps.Keys(r.cons)) {
			for _, c := range r.cons[f] {
				if cur.cons[f] != c.Id {
					tries = append(tries, cur.drink(f, c.Id))
				}
			}
		}
		cut := r.sim(tries, bossCutIters, 0, &cur)
		if len(specials) == len(r.specials) {
			near := map[string]bool{}
			for i, s := range tries {
				for slot, c := range s.g {
					if c != nil && cut[i] >= curDps*bossFar && (cur.g[slot] == nil || cur.g[slot].key() != c.key()) {
						near[c.key()] = true
					}
				}
			}
			specials = slices.DeleteFunc(slices.Clone(specials), func(c *candidate) bool { return !near[c.key()] })
		}
		screened := r.bestOfBoth(cur, tries, cut, bossCutKeep, curDps*0.993)
		closer := r.bestOfBoth(cur, screened, r.sim(screened, bossScreenIters, 0, &cur), bossCloseKeep, curDps*0.996)
		for _, s := range tries {
			if fmt.Sprint(s.cons) != fmt.Sprint(cur.cons) && !holds(closer, s) && holds(screened, s) {
				closer = append(closer, s)
			}
		}
		kept := r.bestOfBoth(cur, closer, r.sim(closer, bossCloseIters, 0, &cur), bossKeep, curDps*0.998)
		var full []bossState
		for _, s := range kept {
			full = append(full, s)
			if hit, exp := r.lost(cur.g, s.g); hit < 1 && exp < 1 {
				continue
			}
			tried := 0
			for _, c := range r.repairs {
				if tried == bossRepairs {
					break
				}
				used := false
				for _, fixed := range r.changes(s, []*candidate{c}) {
					// It repairs the change, so it does not take its slot back or lose as much itself.
					h0, e0 := r.lost(cur.g, s.g)
					h1, e1 := r.lost(cur.g, fixed.g)
					if differs(cur.g, fixed.g) <= differs(cur.g, s.g) || h1+e1 >= h0+e0 {
						continue
					}
					full, used = append(full, fixed), true
				}
				if used {
					tried++
				}
			}
		}
		if len(full) == 0 {
			break
		}
		full = r.bestOfBoth(cur, full, r.sim(full, bossScreenIters, 0, nil), bossCloseKeep, curDps*0.996)
		finals := r.bestOfBoth(cur, full, r.sim(full, bossCloseIters, 0, nil), bossFinals, curDps*0.998)
		if len(finals) == 0 {
			break
		}
		dps := r.sim(finals, bossScreenIters, *bossError, nil)
		best := 0
		for i := range dps {
			if dps[i] > dps[best] {
				best = i
			}
		}
		if dps[best]-curDps <= bound {
			break
		}
		cur, curDps = finals[best], dps[best]
	}
	return cur, curDps
}

// The n best states above floor that cost none of cur's useful hit and expertise, and the n best that do.
func (r *bossRun) bestOfBoth(cur bossState, states []bossState, dps []float64, n int, floor float64) []bossState {
	var out []bossState
	for _, costs := range []bool{false, true} {
		var some []bossState
		var of []float64
		for i, s := range states {
			if hit, exp := r.lost(cur.g, s.g); (hit >= 1 || exp >= 1) == costs {
				some, of = append(some, s), append(of, dps[i])
			}
		}
		out = append(out, bestStates(some, of, n, floor)...)
	}
	return out
}

func holds(states []bossState, s bossState) bool {
	return slices.ContainsFunc(states, func(o bossState) bool {
		return differs(o.g, s.g) == 0 && fmt.Sprint(o.cons) == fmt.Sprint(s.cons)
	})
}

func differs(a, b gear) int {
	n := 0
	for i := range a {
		if (a[i] == nil) != (b[i] == nil) || a[i] != nil && a[i].key() != b[i].key() {
			n++
		}
	}
	return n
}

// Groups the changes that need each other, two of a set or an item and the hit another gives back for it (user,
// 2026-12-29): taking both back costs something else than each alone adds up to. False with the state without a group
// worth no more than the bound.
func (r *bossRun) group(cur bossState, curDps, bound float64, changes []bossChange) (bossState, bool) {
	type pair struct{ a, b int }
	var pairs []pair
	var without []bossState
	for a := range changes {
		for b := a + 1; b < len(changes); b++ {
			pairs = append(pairs, pair{a, b})
			without = append(without, changes[b].undo(changes[a].undo(cur)))
		}
	}
	group := make([]int, len(changes))
	for i := range group {
		group[i] = i
	}
	for i, dps := range r.sim(without, bossScreenIters, *bossError, nil) {
		a, b := pairs[i].a, pairs[i].b
		if math.Abs(curDps-dps-changes[a].Gain-changes[b].Gain) <= 2*bound {
			continue
		}
		from, to := group[b], group[a]
		for j := range group {
			if group[j] == from {
				group[j] = to
			}
		}
	}
	n := 0
	for g := range changes {
		back, members := cur, []int{}
		for i := range changes {
			if group[i] == g {
				back, members = changes[i].undo(back), append(members, i)
			}
		}
		if len(members) < 2 {
			continue
		}
		dps := r.sim([]bossState{back}, bossScreenIters, *bossError, nil)[0]
		if curDps-dps <= bound {
			return back, false
		}
		n++
		for _, i := range members {
			changes[i].Group, changes[i].GroupGain = n, curDps-dps
		}
	}
	return cur, true
}

// Takes each change back alone for its worth, and drops the least one while it is within the bound. Then it groups the
// changes that need each other.
func (r *bossRun) settle(base, cur bossState, curDps, bound float64, db *proto.UIDatabase) (bossState, float64, []bossChange, []bossChange) {
	for {
		var without []bossState
		var changes []bossChange
		itemCount := 0
		for i, c := range cur.g {
			slot := proto.ItemSlot(i)
			old := base.g[i]
			if c == nil || old != nil && old.key() == c.key() {
				continue
			}
			undo := func(s bossState) bossState {
				if back := s.with(slot, old); legal(back.g) {
					return back
				}
				// The old item sits in the pair's other slot, so this slot is judged empty.
				return s.with(slot, nil)
			}
			without = append(without, undo(cur))
			ch := bossChange{Slot: rankName(slot), To: c.id, Suffix: c.suffix, Item: c.name, Repair: !r.special[c.id], undo: undo}
			if old != nil {
				ch.From = old.id
			}
			changes = append(changes, ch)
			itemCount++
		}
		for _, f := range slices.Sorted(maps.Keys(cur.cons)) {
			undo := func(s bossState) bossState {
				s.cons = maps.Clone(s.cons)
				delete(s.cons, f)
				return s
			}
			without = append(without, undo(cur))
			ch := bossChange{Slot: consFieldName[f], To: cur.cons[f], undo: undo}
			if p := consPtr(consSpec(r.fight), f); p != nil {
				ch.From = *p
			}
			for _, c := range db.Consumables {
				if c.Id == ch.To {
					ch.Item = c.Name
				}
			}
			changes = append(changes, ch)
		}
		if len(changes) == 0 {
			return cur, curDps, nil, nil
		}
		dps := r.sim(without, bossScreenIters, *bossError, nil)
		least := 0
		for i := range changes {
			changes[i].Gain = curDps - dps[i]
			if changes[i].Gain < changes[least].Gain {
				least = i
			}
		}
		if changes[least].Gain > bound {
			back, ok := r.group(cur, curDps, bound, changes)
			if ok {
				return cur, curDps, changes[:itemCount], changes[itemCount:]
			}
			cur, curDps = back, r.sim([]bossState{back}, bossScreenIters, *bossError, nil)[0]
			continue
		}
		cur, curDps = without[least], dps[least]
	}
}

// The set's own items in cur whose bonus counts against the boss: what the item adds here less what it adds in the same
// fight without the type, family or zone its bonus asks for, each against its slot left empty, or for the weapon against
// other, a two-hander with no bonus here. The rest of the fight stays, so another item's bonus or a spell the type opens
// (Exorcism) does not count for it. Four sims make the number, so one within twice a sim's ± is left out.
func (r *bossRun) worn(base, cur bossState, curDps float64, other *candidate, db *proto.UIDatabase) []bossChange {
	var out []bossChange
	for i, c := range cur.g {
		if c == nil || !r.special[c.id] || base.g[i] == nil || base.g[i].key() != c.key() {
			continue
		}
		it := db.Items[slices.IndexFunc(db.Items, func(it *proto.UIItem) bool { return it.Id == c.id })]
		mobType := len(it.MobTypes) > 0 || slices.ContainsFunc(slices.Collect(maps.Values(it.ScalingOptions)), func(o *proto.ScalingItemProperties) bool { return len(o.MobTypeStats) > 0 })
		plain := fightWithout(r.settings(cur.cons), mobType, len(it.CreatureFamilies) > 0, len(it.AreaTypes) > 0)
		slot := proto.ItemSlot(i)
		without := cur.with(slot, nil)
		if slot == proto.ItemSlot_ItemSlotMainHand {
			without = cur.with(slot, other)
		}
		var hereLess, plainFull, plainLess float64
		simAll(r.fight, r.enchants, []job{
			{g: without.g, iters: bossScreenIters, target: *bossError, out: &hereLess, settings: r.settings(cur.cons)},
			{g: cur.g, iters: bossScreenIters, target: *bossError, out: &plainFull, settings: plain},
			{g: without.g, iters: bossScreenIters, target: *bossError, out: &plainLess, settings: plain},
		})
		if more := (curDps - hereLess) - (plainFull - plainLess); more > 2**bossError/100*curDps {
			out = append(out, bossChange{Slot: rankName(slot), To: c.id, Suffix: c.suffix, Item: c.name, Gain: more})
		}
	}
	return out
}

// A link that opens the settings with gear g in the live sim, as -sheet writes it. The live sim does not know a boss's
// phases (phases.go) and would keep every target up all fight, so the link holds only the last, which the raid ends on.
func simLink(s *proto.IndividualSimSettings, g gear, enchants map[proto.ItemSlot]int32) string {
	s = goproto.Clone(s).(*proto.IndividualSimSettings)
	if ts := s.Encounter.Targets; len(ts) > 1 && slices.ContainsFunc(ts, func(t *proto.Target) bool { return phased[t.Id] }) {
		s.Encounter.Targets = ts[len(ts)-1:]
		s.Encounter.Targets[0].TargetInputs = nil
	}
	s.Player.Equipment = equipment(g, enchants)
	s.ApiVersion = core.GetCurrentProtoVersion()
	bin, err := goproto.Marshal(s)
	must(err)
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, err = w.Write(bin)
	must(err)
	must(w.Close())
	return simURL + "#" + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func bossValues(base *proto.IndividualSimSettings, db *proto.UIDatabase) {
	data, err := os.ReadFile(*bossSets)
	must(err)
	var file bossFile
	must(json.Unmarshal(data, &file))
	registerPhases(file)
	only := parseIDs(*bossNames)
	pool := strings.Split(*poolsFlag, ",")[0]

	zones := map[int32]*proto.UIZone{}
	for _, z := range db.Zones {
		zones[z.Id] = z
	}
	place := func(raid int32, f bossFight) *proto.UIZone {
		id := raid
		if f.Room != 0 {
			id = f.Room
		}
		if zones[id] == nil {
			log.Fatalf("%s: no zone %d in the database", f.Name, id)
		}
		return zones[id]
	}
	// Every item any boss may want passes the level filter, as the -swap-items do.
	repairs := repairIDs(*bossFixes)
	want := map[int32]bool{}
	for _, id := range repairs {
		want[id] = true
	}
	for _, raid := range file.Raids {
		for _, f := range raid.Bosses {
			for _, it := range db.Items {
				if bossItem(it, place(raid.Zone, f), f) {
					want[it.Id] = true
				}
			}
		}
	}
	var ids []string
	for _, id := range slices.Sorted(maps.Keys(want)) {
		ids = append(ids, fmt.Sprint(id))
	}
	*swapItems = strings.Join(ids, ",")

	rankOnly := rankOnlyIDs()
	byKey, byID := map[string]*candidate{}, map[int32][]*candidate{}
	for _, c := range buildCandidates(db, base.Player) {
		if c.src.unconfirmed && !*searchUnconf || c.src.rank14 || rankOnly[c.id] || !c.src.all && !c.src.raid {
			continue
		}
		byKey[c.key()] = c
		byID[c.id] = append(byID[c.id], c)
	}
	g, enchants := loadGear(filepath.Join(*swapFrom, pool+".gear.json"))
	for i, c := range g {
		if c != nil {
			if g[i] = byKey[c.key()]; g[i] == nil {
				log.Fatalf("%s is not in the %s pool", c.name, pool)
			}
		}
	}
	log.Printf("[%s] around %s", pool, describe(g))
	start := bossState{g: g}

	type found struct {
		f               bossFight
		r               *bossRun
		cur             bossState
		none, base, dps float64
		bound           float64
		res             bossResult
	}
	var all []*found
	var kept []bossResult
	if *bossKeepFrom != "" {
		data, err := os.ReadFile(*bossKeepFrom)
		must(err)
		must(json.Unmarshal(data, &kept))
	} else if len(only) > 0 {
		// A search of some bosses leaves the others' earlier results in the file.
		if data, err := os.ReadFile(filepath.Join(*outDir, pool+".bosses.json")); err == nil {
			must(json.Unmarshal(data, &kept))
		}
	}
	// The start with the changes kept has for the boss.
	keptState := func(id int) bossState {
		i := slices.IndexFunc(kept, func(k bossResult) bool { return k.Boss == id })
		if i < 0 {
			log.Fatalf("-boss-keep has no boss %d", id)
		}
		s := start
		for _, ch := range kept[i].Items {
			slot := -1
			for j := range s.g {
				if rankName(proto.ItemSlot(j)) == ch.Slot {
					slot = j
				}
			}
			c := byKey[fmt.Sprintf("%d:%d", ch.To, ch.Suffix)]
			if slot < 0 || c == nil {
				log.Fatalf("-boss-keep: no %s in %s", ch.Item, ch.Slot)
			}
			s = s.with(proto.ItemSlot(slot), c)
		}
		for _, ch := range kept[i].Consumables {
			for f, name := range consFieldName {
				if name == ch.Slot {
					s = s.drink(f, ch.To)
				}
			}
		}
		return s
	}
	// Settles b, and writes every boss so far.
	settle := func(b *found) {
		cur, dps, items, cons := b.r.settle(start, b.cur, b.dps, b.bound, db)
		b.cur, b.dps = cur, dps
		b.res = bossResult{Boss: b.f.ID, Name: b.f.Name, None: b.none, Base: b.base, DPS: dps, Bound: b.bound, Items: items, Consumables: cons,
			Hit: gearHit(cur.g, enchants), HitCap: capFor(cur.g), Link: simLink(b.r.settings(cur.cons), cur.g, enchants)}
		// The two-hander of the highest item level with no bonus against this boss.
		var other *candidate
		var level int32
		for _, it := range db.Items {
			if b.r.special[it.Id] || len(byID[it.Id]) == 0 || !byID[it.Id][0].twoHand {
				continue
			}
			if l := it.ScalingOptions[0].Ilvl; l > level {
				other, level = byID[it.Id][0], l
			}
		}
		b.res.Worn = b.r.worn(start, cur, dps, other, db)
		var said []string
		for _, c := range append(slices.Clone(items), cons...) {
			if c.Group > 0 {
				said = append(said, fmt.Sprintf("%s (group %d, %+.1f together)", c.Item, c.Group, c.GroupGain))
				continue
			}
			said = append(said, fmt.Sprintf("%s %+.1f", c.Item, c.Gain))
		}
		for _, c := range b.res.Worn {
			said = append(said, fmt.Sprintf("worn %s %+.1f", c.Item, c.Gain))
		}
		log.Printf("%s: %.1f with no type or zone, %.1f -> %.1f DPS with %s", b.f.Name, b.none, b.base, dps, orNone(said))
		out := slices.Clone(kept)
		for _, x := range all {
			if i := slices.IndexFunc(out, func(k bossResult) bool { return k.Boss == x.f.ID }); i >= 0 {
				out[i] = x.res
			} else {
				out = append(out, x.res)
			}
		}
		data, err := json.MarshalIndent(out, "", "  ")
		must(err)
		must(os.WriteFile(filepath.Join(*outDir, pool+".bosses.json"), data, 0o644))
	}
	for _, raid := range file.Raids {
		for _, f := range raid.Bosses {
			if len(only) > 0 && !only[int32(f.ID)] {
				continue
			}
			zone := place(raid.Zone, f)
			r := &bossRun{fight: fightSettings(base, db, zone, f), enchants: enchants, special: map[int32]bool{},
				cons: bossConsumables(db, zone, f), mixed: map[string]*proto.IndividualSimSettings{},
				once: f.ManaPotions, keep: *bossKeepFrom != ""}
			if f.ManaPotions {
				consSpec(r.fight).OffensivePotId = 0
			}
			setCapBasis(r.fight, enchants)
			for _, it := range db.Items {
				if bossItem(it, zone, f) && len(byID[it.Id]) > 0 {
					r.special[it.Id] = true
					r.specials = append(r.specials, byID[it.Id]...)
				}
			}
			for _, id := range repairs {
				if !r.special[id] {
					r.repairs = append(r.repairs, byID[id]...)
				}
			}
			base := r.sim([]bossState{start}, bossScreenIters, *bossError, nil)[0]
			types, _ := bossTypes(f)
			var none float64
			simAll(r.fight, enchants, []job{{g: g, iters: bossScreenIters, target: *bossError, out: &none, settings: exorcismFight(r.fight, db, types, g)}})
			b := &found{f: f, r: r, none: none, base: base, bound: base * *targetError / 100}
			if r.keep {
				b.cur = keptState(f.ID)
				b.dps = r.sim([]bossState{b.cur}, bossScreenIters, *bossError, nil)[0]
			} else {
				b.cur, b.dps = r.optimize(start, base, b.bound)
			}
			all = append(all, b)
			settle(b)
		}
	}
	if *bossKeepFrom != "" {
		log.Printf("[%s] done", pool)
		return
	}
	log.Printf("[%s] trying each boss's changes on the others", pool)
	for i, b := range all {
		var tries []bossState
		seen := map[string]bool{describe(b.cur.g): true}
		for _, o := range all {
			if s := (bossState{g: o.cur.g, cons: b.cur.cons}); !seen[describe(s.g)] && b.r.fits(start, s, o.r) {
				seen[describe(s.g)] = true
				tries = append(tries, s)
			}
		}
		setCapBasis(b.r.fight, enchants)
		dps := b.r.sim(tries, bossScreenIters, *bossError, nil)
		cur, best := b.cur, b.dps+b.bound
		for j, s := range tries {
			if dps[j] > best {
				cur, best = s, dps[j]
			}
		}
		if best == b.dps+b.bound {
			continue
		}
		b.cur, b.dps = b.r.optimize(cur, best, b.bound)
		log.Printf("%s takes changes from another boss (%d of %d)", b.f.Name, i+1, len(all))
		settle(b)
	}
	log.Printf("[%s] done", pool)
}
