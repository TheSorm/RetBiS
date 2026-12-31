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
	"strings"
	"time"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
	"github.com/wowsims/forever/sim/siml"
	goproto "google.golang.org/protobuf/proto"
)

// -consumable-values: what each consumable adds to the -swap-from gear, measured the way -buff-values measures the raid
// buffs. Consumables only one of which counts share a slot, as Forever's consumable settings offer them
// (ui/features/settings/components/ConsumesPicker/utils.ts): one slot per field of the consumables (flask, food, the
// offensive and the mana potion, conjured, explosive, weapon oil or stone, weapon imbue), one per exclusive group
// (elixirs, scrolls, Zanza, Rum), and every other consumable alone. A Juju is offered in the elixir group of its stat
// and shares that slot, though the sim keeps no such group (R-0054). A scroll shares the slot of the elixir group of its
// stat too (user, 2026-12-22): the strongest of that stat's elixir, Juju and scroll counts, so it is measured against
// what replaces it (R-0054). An explosive with a cooldown of its own (Goblin
// Sapper Charge) is used beside the explosive, so it stands alone, and so does Dragonbreath Chili beside the food.
// Every slot is simmed with the build's consumables and that slot cleared ("none"), and each of its consumables is
// added back alone, so a consumable's value is what it adds to the build's other consumables.
//
// The list (user, 2026-12-22) is every consumable the build's class, race and professions can use that the sim gives an
// effect, every version of it. Left out are defensive potions, consumables whose stats are all defensive (defensiveIdx),
// weapon oils and imbues the main hand does not take, and a consumable with no stats of its own that changes no sheet
// stat and whose sim gives the very DPS and mana of none. Profession and world event consumables are tagged.
//
// A consumable whose stats only count in some zones (the Natural flasks, Forever ZoneStats) and that names one of the
// phase's raids is a row of its field's slot, tagged with the raids (zoneTag). It and a none of its own are simmed with
// the fight in its first raid zone. When its zone bonus is hit or expertise, both sims hold the gear's hit or expertise
// 5% under its cap (fullImpactGap, fullImpactExpGap), so the whole bonus counts (user, 2026-12-25): the best gear sits
// within the bonus of both caps.
//
// A consumable that works against one creature type only (the slaying potions, Holy Water) is simmed against that type,
// against a none of its own there (user, 2026-12-30), and is in no tie break. A slaying potion is drunk a minute before
// the pull and comes on top of the build's offensive potion (drinkBefore; user, 2026-12-29), so the slaying potions have a
// slot of their own (slayingSlot; user, 2026-12-30), whose none is the whole build.
//
// Every sim stops at -target-error. A slot is simmed again to -buff-tie-error when two or more of its consumables land
// within the error bound of the slot's best and give different stats, unless its best is within the bound of none.

type consField int

const (
	cfList consField = iota // elixir_ids or extra_ids
	cfFlask
	cfFood
	cfOffPot
	cfResPot
	cfConjured
	cfExplosive
	cfImbue
	cfWeaponImbue
	cfPrePot // drunk before the pull, beside the in-fight potions (-boss-sets)
)

var consFieldName = map[consField]string{cfFlask: "Flask", cfFood: "Food", cfOffPot: "Offensive potion", cfResPot: "Mana potion",
	cfConjured: "Conjured", cfExplosive: "Explosive", cfImbue: "Weapon oil or stone", cfWeaponImbue: "Weapon imbue", cfPrePot: "Potion before the pull"}

// The subtext of a zone row, in the user's words (2026-12-25): the raids of the phase its bonus counts in.
const zoneTag = "Hyjal Summit / Barrow Deeps"

// Dragonbreath Chili is a food the settings offer beside the food (Forever DragonbreathChili).
const dragonbreathChili = 12217

// Slots whose consumables give mana: their rows are measured in mana per second too, counting the consumables' own mana
// (manaGain), over the cap included, and get no tie break, as the raid buffs' mana slots.
var consManaSlots = map[string]bool{"Mana potion": true, "Conjured": true, "Mana Regeneration elixir": true, "Spirit elixir or scroll": true}

// The raid buffs that overwrite the elixirs and scrolls of a stat (R-0054), by the stat's group name. Their slot is
// simmed with the buff off, and the buff is one more row of it (user, 2026-12-22), so each consumable is measured
// against what the raid buff gives. Power Word: Fortitude overwrites Stamina, whose consumables are all left out.
var overwritingBuffs = map[string]buffVar{
	"Intellect": bv("Arcane Intellect", 'r', "arcane_intellect", 1),
	"Spirit":    bv("Prayer of Spirit", 'r', "prayer_of_spirit", 1),
}

// The mana potion slot is simmed without the offensive potion, both sharing the potion cooldown, and every mana potion is
// drunk on cooldown from the pull (user, 2026-12-22): the sim drinks one only when the whole of its mana fits, which in
// the build's 3-minute fight never comes beside the offensive potion. Its none differs from the build's, so the slot
// stays out of the summed slot values, as the raid buffs' Judgement of the Crusader.
const forcedPotionSlot = "Mana potion"

type consVar struct {
	id     int32
	name   string
	field  consField
	elixir bool // in a list slot: picked into elixir_ids, else extra_ids
	tags   []string
	own    []float64     // its own stats, the temporary enchant's for an oil or stone
	damage bool          // the database marks it as dealing damage
	buff   *buffVar      // the raid buff a row of an overwritten slot stands for, with id 0
	zone   *proto.UIZone // the raid its stats count in, for a zone row; nil for any other
	hitGap bool          // a zone row whose bonus is hit: its sims hold the gear's hit under the cap
	expGap bool          // a zone row whose bonus is expertise: its sims hold the gear's expertise under the cap
	mob    proto.MobType // the only creature type it works against, for a target row; unknown for any other
}

// The slaying potions' slot: their bonus lasts 5 minutes, beside the offensive potion drunk in the fight.
const slayingSlot = "Slaying potion"

// Holy Water harms the undead only, which the database does not say.
var holyWaters = []int32{13180, 22151}

// The only creature type a consumable works against, unknown when it has none.
func onlyAgainst(pc *proto.Consumable) proto.MobType {
	if slices.Contains(holyWaters, pc.Id) {
		return proto.MobType_MobTypeUndead
	}
	if len(pc.MobTypeStats) > 0 && len(pc.MobTypeStats[0].MobTypes) > 0 {
		return pc.MobTypeStats[0].MobTypes[0]
	}
	return proto.MobType_MobTypeUnknown
}

func mobName(t proto.MobType) string { return strings.TrimPrefix(t.String(), "MobType") }

// Makes every target of the fight a creature of type t.
func putAgainst(s *proto.IndividualSimSettings, t proto.MobType) {
	for _, target := range s.Encounter.Targets {
		target.MobType = t
	}
}

type consSlot struct {
	name      string
	group     string // the exclusive group's name, for a group slot
	key       string
	field     consField
	hasElixir bool
	hasScroll bool
	members   []int32 // every consumable of the slot the build could use, the left out ones too: clearing the slot clears these
	vars      []consVar
	buff      *buffVar // the raid buff that overwrites the slot's stat
	off       []int32  // the build's consumables of other slots whose stat counts with the slot's (statRivals)
}

// The stat of an elixir or scroll group whose key is the stat aura's (29, A_MOD_STAT) with its stat: "29/1" is Agility.
var groupStat = map[string]stats.Stat{"29/0": stats.Strength, "29/1": stats.Agility, "29/2": stats.Stamina, "29/3": stats.Intellect,
	"29/4": stats.Spirit}

// The stats whose elixir, scroll or Juju only the strongest counts (R-0054), with the raid buff that overwrites each.
var coverStats = []struct {
	stat stats.Stat
	name string
	buff buffVar
}{
	{stats.Strength, "Strength", buffVar{}},
	{stats.Agility, "Agility", buffVar{}},
	{stats.Stamina, "Stamina", bv("Power Word: Fortitude", 'r', "power_word_fortitude", 1)},
	{stats.Intellect, "Intellect", overwritingBuffs["Intellect"]},
	{stats.Spirit, "Spirit", overwritingBuffs["Spirit"]},
}

// What already gives the row's elixir, scroll or Juju stats in its slot's none (user, 2026-12-22: Elixir of the
// Grizzly's Strength beside Juju Power), as "Strength covered by Juju Power", or "partly covered" when the row still adds
// some. The sheet says it: a stat the row raises by less than it grants is held by something stronger. The coverer is
// the none's elixir, scroll or Juju granting most of that stat, else the raid buff that overwrites it.
func coveredStats(r *consRow, none *proto.IndividualSimSettings) []string {
	if r.v.buff != nil || r.v.own == nil {
		return nil
	}
	var out []string
	c := none.Player.GetConsumables()
	for _, cs := range coverStats {
		own := r.v.own[cs.stat]
		if own <= 0 {
			continue
		}
		got := 0.0
		if r.delta != nil {
			got = r.delta[cs.stat]
		}
		// Blessing of Kings and the like raise what does count, so a whole grant shows as at least the grant.
		if got >= own*0.95 {
			continue
		}
		by, best := "", 0.0
		if c != nil {
			for _, id := range slices.Concat(c.ElixirIds, c.ExtraIds) {
				pc := core.GetConsumableByID(id)
				counts := pc.Type == proto.ConsumableType_ConsumableTypeElixir || pc.Type == proto.ConsumableType_ConsumableTypeScroll || pc.CountsWithElixirs
				if counts && pc.Stats[cs.stat] > best {
					by, best = pc.Name, pc.Stats[cs.stat]
				}
			}
		}
		if by == "" && cs.buff.field != "" && len(inBuild(none, buffSlot{vars: []buffVar{cs.buff}})) > 0 {
			by = cs.buff.name
		}
		how := "covered"
		if got > own*0.05 {
			how = "partly covered"
		}
		if by != "" {
			how += " by " + by
		}
		out = append(out, cs.name+" "+how)
	}
	return out
}

// The build's elixirs, scrolls and Jujus outside slot s that grant its stat: only the strongest of a stat's elixir,
// scroll and Juju counts (R-0054), so beside one of them a consumable of s can add nothing (Elixir of the Mongoose's 25
// Agility beside the Agility elixirs). They are off in the slot's sims and rows of it (user, 2026-12-22), so each
// consumable of s is measured against them, as against the raid buff that overwrites the stat.
func statRivals(base *proto.IndividualSimSettings, s *consSlot) []consVar {
	stat, ok := groupStat[s.key]
	c := base.Player.GetConsumables()
	if !ok || c == nil {
		return nil
	}
	var out []consVar
	for _, id := range slices.Concat(c.ElixirIds, c.ExtraIds) {
		if slices.Contains(s.members, id) || slices.ContainsFunc(out, func(v consVar) bool { return v.id == id }) {
			continue
		}
		pc := core.GetConsumableByID(id)
		countsWithElixirs := pc.Type == proto.ConsumableType_ConsumableTypeElixir || pc.Type == proto.ConsumableType_ConsumableTypeScroll || pc.CountsWithElixirs
		if !countsWithElixirs || pc.Stats[stat] == 0 {
			continue
		}
		out = append(out, consVar{id: id, name: pc.Name, field: cfList, elixir: pc.Type == proto.ConsumableType_ConsumableTypeElixir,
			own: slices.Clone(pc.Stats[:stats.ProtoStatsLen])})
	}
	return out
}

type consRow struct {
	v        consVar
	settings *proto.IndividualSimSettings
	sim      *buffSim
	tie      *buffSim
	delta    []float64 // sheet stats over none, nil when it changes none
	covered  []string  // which of its stats something in the build already gives (coveredStats)
	noEffect bool
	// A zone row's own none: the slot's none in the row's zone, on the row's hit and expertise; nil for any other row.
	none, noneTie *buffSim
	noneSettings  *proto.IndividualSimSettings
	bonusHit      float64 // hit rating added to the gear in the row's and its none's sims
	bonusExp      float64 // expertise rating likewise
}

func (r *consRow) best() *buffSim {
	if r.tie != nil {
		return r.tie
	}
	return r.sim
}

type consRun struct {
	slot    *consSlot
	none    *proto.IndividualSimSettings
	noneSim *buffSim
	noneTie *buffSim
	rows    []*consRow
	ties    []string
}

func (s *consRun) noneBest(r *consRow) *buffSim {
	if r.none != nil {
		if r.tie != nil {
			return r.noneTie
		}
		return r.none
	}
	if r.tie != nil {
		return s.noneTie
	}
	return s.noneSim
}

// The sim a row's first sim is measured against: its own none, else the slot's.
func (s *consRun) noneOf(r *consRow) *buffSim {
	if r.none != nil {
		return r.none
	}
	return s.noneSim
}

// How a row with its own none was simmed, as its hover text says it; empty for any other row.
func (r *consRow) basis() string {
	if r.v.mob != proto.MobType_MobTypeUnknown {
		if r.v.field == cfPrePot {
			return "Drunk 1 minute before the pull, on top of the offensive potion."
		}
		return ""
	}
	if r.v.zone == nil {
		return ""
	}
	out := "Simmed in " + r.v.zone.Name
	switch {
	case r.v.hitGap:
		out += " with the gear's hit 5% under the cap"
	case r.v.expGap:
		out += " with the gear's expertise 5% under the cap"
	}
	return out + ", against none on the same basis."
}

// Puts the fight in zone z, with its area types.
func putInZone(s *proto.IndividualSimSettings, z *proto.UIZone) {
	if s.Encounter == nil {
		s.Encounter = &proto.Encounter{}
	}
	s.Encounter.ZoneId, s.Encounter.AreaTypes = z.Id, slices.Clone(z.AreaTypes)
}

func consSpec(s *proto.IndividualSimSettings) *proto.ConsumesSpec {
	if s.Player.Consumables == nil {
		s.Player.Consumables = &proto.ConsumesSpec{}
	}
	return s.Player.Consumables
}

func consPtr(c *proto.ConsumesSpec, f consField) *int32 {
	switch f {
	case cfFlask:
		return &c.FlaskId
	case cfFood:
		return &c.FoodId
	case cfOffPot:
		return &c.OffensivePotId
	case cfResPot:
		return &c.ResourcePotId
	case cfConjured:
		return &c.ConjuredId
	case cfExplosive:
		return &c.ExplosiveId
	case cfImbue:
		return &c.MhImbueId
	case cfWeaponImbue:
		return &c.MhWeaponImbueId
	}
	return nil
}

func clearConsSlot(s *proto.IndividualSimSettings, slot *consSlot) {
	c := consSpec(s)
	in := func(id int32) bool { return slices.Contains(slot.members, id) }
	c.ElixirIds = slices.DeleteFunc(c.ElixirIds, in)
	c.ExtraIds = slices.DeleteFunc(c.ExtraIds, in)
	c.Potions = slices.DeleteFunc(c.Potions, in)
	c.ConjuredItems = slices.DeleteFunc(c.ConjuredItems, in)
	if p := consPtr(c, slot.field); p != nil {
		*p = 0
	}
	if slot.buff != nil {
		clearBuff(s, *slot.buff)
	}
	off := func(id int32) bool { return slices.Contains(slot.off, id) }
	c.ElixirIds = slices.DeleteFunc(c.ElixirIds, off)
	c.ExtraIds = slices.DeleteFunc(c.ExtraIds, off)
	if slot.name == forcedPotionSlot {
		c.OffensivePotId, c.Potions = 0, nil
	}
}

func setConsVar(s *proto.IndividualSimSettings, v consVar) {
	c := consSpec(s)
	switch {
	case v.buff != nil:
		setBuff(s, *v.buff)
	case v.field == cfResPot:
		c.ResourcePotId = v.id
		// Drunk on cooldown, first in the rotation (forcedPotionSlot).
		cast := &proto.APLAction{Action: &proto.APLAction_CastSpell{CastSpell: &proto.APLActionCastSpell{
			SpellId: &proto.ActionID{RawId: &proto.ActionID_OtherId{OtherId: proto.OtherAction_OtherActionResourcePotion}}}}}
		s.Player.Rotation.PriorityList = append([]*proto.APLListItem{{Action: cast}}, s.Player.Rotation.PriorityList...)
	case v.field == cfPrePot:
		drinkBefore(s, v.id, core.GetConsumableByID(v.id).ItemEffects[0].BuffId, false)
	case v.field != cfList:
		*consPtr(c, v.field) = v.id
	case v.elixir:
		c.ElixirIds = append(c.ElixirIds, v.id)
	default:
		c.ExtraIds = append(c.ExtraIds, v.id)
	}
}

// Whether the build's consumables name id.
func consInBuild(s *proto.IndividualSimSettings, v consVar) bool {
	if v.buff != nil {
		return len(inBuild(s, buffSlot{vars: []buffVar{*v.buff}})) > 0
	}
	c := s.Player.GetConsumables()
	if c == nil {
		return false
	}
	if p := consPtr(c, v.field); p != nil && *p == v.id {
		return true
	}
	return slices.Contains(c.ElixirIds, v.id) || slices.Contains(c.ExtraIds, v.id) || slices.Contains(c.Potions, v.id) ||
		slices.Contains(c.ConjuredItems, v.id)
}

// Sorts the database's consumables into slots; left is every one left out with why, by name.
func consumableSlots(db *proto.UIDatabase, base *proto.IndividualSimSettings, g gear) (slots []*consSlot, left []string) {
	p := base.Player
	var mh core.Item
	if c := g[proto.ItemSlot_ItemSlotMainHand]; c != nil {
		mh = *core.GetItemByID(c.id)
	}
	byKey := map[string]*consSlot{}
	slotOf := func(key, name string, field consField) *consSlot {
		if s, ok := byKey[key]; ok {
			return s
		}
		s := &consSlot{name: name, key: key, field: field}
		byKey[key] = s
		return s
	}
	type pending struct {
		pc *proto.Consumable
		v  consVar
	}
	var jujus []pending
	add := func(slot *consSlot, pc *proto.Consumable, v consVar) {
		slot.members = append(slot.members, pc.Id)
		why := ""
		switch {
		case !core.HasConsumableEffect(pc.Id):
			why = "the sim gives it no effect"
		case (v.field == cfImbue || v.field == cfWeaponImbue) && !core.GetConsumableByID(pc.Id).TakesItem(proto.ItemSlot_ItemSlotMainHand, mh):
			why = "the main hand does not take it"
		case v.zone != nil:
			// Its own stats are its Stamina alone; its zone bonus is what it is for.
		default:
			if changes, off := statKinds(v.own); changes && !off && !v.damage {
				why = "defensive stats only"
			}
		}
		if why != "" {
			left = append(left, fmt.Sprintf("%s (%d): %s", pc.Name, pc.Id, why))
			return
		}
		slot.vars = append(slot.vars, v)
	}
	for _, pc := range db.Consumables {
		if len(pc.ClassAllowlist) > 0 && !slices.Contains(pc.ClassAllowlist, p.Class) ||
			len(pc.RaceAllowlist) > 0 && !slices.Contains(pc.RaceAllowlist, p.Race) ||
			pc.RequiredProfession != proto.Profession_ProfessionUnknown && pc.RequiredProfession != p.Profession1 && pc.RequiredProfession != p.Profession2 {
			continue
		}
		c := core.GetConsumableByID(pc.Id)
		own := slices.Clone(c.Stats[:stats.ProtoStatsLen])
		if c.TemporaryEnchant != nil {
			own = slices.Clone(c.TemporaryEnchant.Stats[:stats.ProtoStatsLen])
		}
		v := consVar{id: pc.Id, name: pc.Name, own: own, damage: pc.Damages, elixir: pc.Type == proto.ConsumableType_ConsumableTypeElixir,
			mob: onlyAgainst(pc)}
		if pc.RequiredProfession != proto.Profession_ProfessionUnknown {
			v.tags = append(v.tags, pc.RequiredProfession.String())
		}
		if pc.Holiday != "" {
			v.tags = append(v.tags, pc.Holiday)
		}
		if len(pc.ZoneStats) > 0 && !*raidConsFlag {
			continue
		}
		if z := raidZoneOf(db, pc); z != nil {
			v.zone = z
			v.tags = append(v.tags, zoneTag)
			for _, zs := range pc.ZoneStats {
				// The zone bonus as ratings, as an item states them.
				st := zs.GetUnitStats().GetStats()
				at := func(s stats.Stat) bool { return int(s) < len(st) && st[s] > 0 }
				v.hitGap = v.hitGap || at(stats.HitRating)
				v.expGap = v.expGap || at(stats.ExpertiseRating)
			}
		}
		alone := func() *consSlot { return slotOf(fmt.Sprint("id:", pc.Id), pc.Name, cfList) }
		switch {
		case pc.GroupKey != "":
			// A scroll group's key is its stat's elixir group's with "scroll " before it, so the two share a slot.
			s := slotOf(strings.TrimPrefix(pc.GroupKey, "scroll "), pc.GroupName, cfList)
			s.group = pc.GroupName
			s.hasElixir = s.hasElixir || pc.Type == proto.ConsumableType_ConsumableTypeElixir
			s.hasScroll = s.hasScroll || pc.Type == proto.ConsumableType_ConsumableTypeScroll
			add(s, pc, v)
		case pc.CountsWithElixirs:
			jujus = append(jujus, pending{pc, v})
		case pc.Id == dragonbreathChili || pc.Holiday != "":
			add(alone(), pc, v)
		case pc.Type == proto.ConsumableType_ConsumableTypePotion:
			switch {
			case v.mob != proto.MobType_MobTypeUnknown:
				v.field = cfPrePot
				add(slotOf(slayingSlot, slayingSlot, v.field), pc, v)
				continue
			case slices.Contains(pc.PotionClasses, proto.PotionClass_PotionClassOffensive):
				v.field = cfOffPot
			case slices.Contains(pc.PotionClasses, proto.PotionClass_PotionClassResource):
				v.field = cfResPot
			default:
				left = append(left, fmt.Sprintf("%s (%d): defensive potion", pc.Name, pc.Id))
				continue
			}
			add(slotOf(consFieldName[v.field], consFieldName[v.field], v.field), pc, v)
		case pc.Type == proto.ConsumableType_ConsumableTypeBandage:
			left = append(left, fmt.Sprintf("%s (%d): bandage", pc.Name, pc.Id))
		case pc.Type == proto.ConsumableType_ConsumableTypeExplosive && slices.ContainsFunc(pc.ItemEffects, func(e *proto.ItemEffect) bool {
			return e.GetOnUse().GetCooldownMs() > 0
		}):
			add(alone(), pc, v)
		default:
			v.field = map[proto.ConsumableType]consField{proto.ConsumableType_ConsumableTypeFlask: cfFlask, proto.ConsumableType_ConsumableTypeFood: cfFood,
				proto.ConsumableType_ConsumableTypeConjured: cfConjured, proto.ConsumableType_ConsumableTypeExplosive: cfExplosive,
				proto.ConsumableType_ConsumableTypeImbue: cfImbue, proto.ConsumableType_ConsumableTypeWeaponImbue: cfWeaponImbue}[pc.Type]
			if v.field == cfList {
				add(alone(), pc, v)
			} else {
				add(slotOf(consFieldName[v.field], consFieldName[v.field], v.field), pc, v)
			}
		}
	}
	// A Juju joins the first elixir group, by key, that grants its first stat.
	keys := slices.Sorted(maps.Keys(byKey))
	for _, j := range jujus {
		stat := slices.IndexFunc(j.v.own, func(x float64) bool { return x != 0 })
		var home *consSlot
		for _, k := range keys {
			s := byKey[k]
			if !s.hasElixir {
				continue
			}
			if stat >= 0 && slices.ContainsFunc(s.members, func(id int32) bool { return core.GetConsumableByID(id).Stats[stat] != 0 }) {
				home = s
				break
			}
		}
		if home == nil {
			home = slotOf(fmt.Sprint("id:", j.pc.Id), j.pc.Name, cfList)
		}
		add(home, j.pc, j.v)
	}
	for _, k := range slices.Sorted(maps.Keys(byKey)) {
		s := byKey[k]
		switch {
		case s.hasElixir && s.hasScroll:
			s.name = s.group + " elixir or scroll"
		case s.hasElixir:
			s.name = s.group + " elixir"
		case s.hasScroll:
			s.name = s.group + " scroll"
		}
		if len(s.vars) == 0 {
			continue
		}
		// The raid buff that overwrites the slot's stat: off in all of the slot's sims, and a row of its own.
		if b, ok := overwritingBuffs[s.group]; ok && (s.hasElixir || s.hasScroll) {
			s.buff = &b
			s.vars = append(s.vars, consVar{name: b.name, buff: &b, tags: []string{"Raid buff"}})
		}
		for _, v := range statRivals(base, s) {
			s.off = append(s.off, v.id)
			v.tags = []string{"Counts with " + strings.ToLower(s.group)}
			s.vars = append(s.vars, v)
		}
		slots = append(slots, s)
	}
	// Two consumables of one name (the healthstones) show with their ids. One consumable in two slots (a stat rival) is
	// one name.
	ids := map[string]map[int32]bool{}
	for _, s := range slots {
		for _, v := range s.vars {
			if ids[v.name] == nil {
				ids[v.name] = map[int32]bool{}
			}
			ids[v.name][v.id] = true
		}
	}
	for _, s := range slots {
		for i := range s.vars {
			if len(ids[s.vars[i].name]) > 1 {
				s.vars[i].name = fmt.Sprintf("%s (%d)", s.vars[i].name, s.vars[i].id)
			}
		}
	}
	sort.Strings(left)
	return slots, left
}

// The first of the phase's raids (raidZones) whose fights a consumable's zone stats count in, nil when none.
func raidZoneOf(db *proto.UIDatabase, pc *proto.Consumable) *proto.UIZone {
	for _, zs := range pc.ZoneStats {
		for _, id := range zs.ZoneIds {
			if !raidZones[id] {
				continue
			}
			for _, z := range db.Zones {
				if z.Id == id {
					return z
				}
			}
		}
	}
	return nil
}

func consumableValues(base *proto.IndividualSimSettings, db *proto.UIDatabase) {
	start := time.Now()
	pool := strings.Split(*poolsFlag, ",")[0]
	g, enchants := loadGear(filepath.Join(*swapFrom, pool+".gear.json"))
	log.Printf("[%s] consumable values in %s", pool, describe(g))
	slots, left := consumableSlots(db, base, g)
	if *consSlotFlag != "" {
		only := strings.Split(*consSlotFlag, ",")
		slots = slices.DeleteFunc(slots, func(s *consSlot) bool { return !slices.Contains(only, s.name) })
		if len(slots) == 0 {
			log.Fatalf("-consumable-slots %s names no slot", *consSlotFlag)
		}
	}
	if *consIDsFlag != "" {
		want := parseIDs(*consIDsFlag)
		for _, s := range slots {
			s.vars = slices.DeleteFunc(s.vars, func(v consVar) bool { return !want[v.id] })
		}
		slots = slices.DeleteFunc(slots, func(s *consSlot) bool { return len(s.vars) == 0 })
	}

	// One sim per distinct settings and stop: a stand-alone consumable's none is the build itself.
	var jobs []job
	uniq := map[string]*buffSim{}
	wantOn := func(s *proto.IndividualSimSettings, target, bonusHit, bonusExp float64) *buffSim {
		b, err := goproto.MarshalOptions{Deterministic: true}.Marshal(s)
		must(err)
		k := fmt.Sprintf("%x|%g|%g|%g", b, target, bonusHit, bonusExp)
		if out, ok := uniq[k]; ok {
			return out
		}
		out := &buffSim{}
		uniq[k] = out
		jobs = append(jobs, job{g: g, iters: *finalIters, out: &out.dps, done: &out.iters, reached: &out.reached, target: target,
			settings: s, mana: &out.mana, manaItems: true, bonusHit: bonusHit, bonusExp: bonusExp})
		return out
	}
	want := func(s *proto.IndividualSimSettings, target float64) *buffSim { return wantOn(s, target, 0, 0) }
	// The hit and expertise rating that put the gear 5% under each cap, for a zone row's sims.
	setCapBasis(base, enchants)
	hitUnder := capFor(g) - fullImpactGap - gearHit(g, enchants)
	expUnder := expCapFor(g) - fullImpactExpGap - gearExp(g, enchants)

	empty := goproto.Clone(base).(*proto.IndividualSimSettings)
	empty.Player.Consumables = &proto.ConsumesSpec{}
	ref := want(base, 0)
	jobs[len(jobs)-1].manaUse = &ref.use
	emptySim := want(empty, 0)

	var runs []*consRun
	for _, slot := range slots {
		sr := &consRun{slot: slot, none: goproto.Clone(base).(*proto.IndividualSimSettings)}
		clearConsSlot(sr.none, slot)
		sr.noneSim = want(sr.none, 0)
		noneStats := sheetStats(sr.none, g, enchants)
		for _, v := range slot.vars {
			r := &consRow{v: v, settings: goproto.Clone(sr.none).(*proto.IndividualSimSettings)}
			against, againstStats := sr.none, noneStats
			if v.zone != nil {
				r.noneSettings = goproto.Clone(sr.none).(*proto.IndividualSimSettings)
				putInZone(r.noneSettings, v.zone)
				putInZone(r.settings, v.zone)
				if v.hitGap {
					r.bonusHit = hitUnder
				}
				if v.expGap {
					r.bonusExp = expUnder
				}
				against, againstStats = r.noneSettings, sheetStats(r.noneSettings, g, enchants)
				r.none = wantOn(r.noneSettings, 0, r.bonusHit, r.bonusExp)
			}
			if v.mob != proto.MobType_MobTypeUnknown {
				r.noneSettings = goproto.Clone(sr.none).(*proto.IndividualSimSettings)
				putAgainst(r.noneSettings, v.mob)
				r.settings = goproto.Clone(r.noneSettings).(*proto.IndividualSimSettings)
				against, againstStats = r.noneSettings, sheetStats(r.noneSettings, g, enchants)
				r.none = wantOn(r.noneSettings, 0, 0, 0)
			}
			setConsVar(r.settings, v)
			st := sheetStats(r.settings, g, enchants)
			d := make([]float64, len(st))
			for i := range st {
				d[i] = st[i] - againstStats[i]
			}
			if nonZero(d) {
				r.delta = d
			}
			r.covered = coveredStats(r, against)
			r.sim = wantOn(r.settings, 0, r.bonusHit, r.bonusExp)
			sr.rows = append(sr.rows, r)
		}
		runs = append(runs, sr)
	}
	if *swapSetFlag != "" {
		runs = append(runs, swapSetRun(base, ref, want))
	}
	n := 0
	for _, s := range slots {
		n += len(s.vars)
	}
	log.Printf("[%s] consumable values: %d consumables in %d slots, %d left out, %d sims at ±%.3g%%", pool, n, len(slots), len(left), len(jobs), *targetError)
	simAll(base, enchants, jobs)
	eb := *targetError / 100 * ref.dps
	log.Printf("[%s] build's consumables %.1f DPS, none %.1f DPS; error bound %.2f DPS", pool, ref.dps, emptySim.dps, eb)
	log.Printf("[%s] zone rows: hit %+.0f rating or expertise %+.0f rating puts the gear 5%% under that cap", pool, hitUnder, expUnder)

	// Rows that change nothing: no stats of their own, no sheet stat, and the very DPS and mana of none. A consumable
	// of the build stays, marked.
	for _, sr := range runs {
		// A sim that stopped with an error (simAll logs it) has no number.
		sr.rows = slices.DeleteFunc(sr.rows, func(r *consRow) bool {
			if math.IsInf(r.sim.dps, -1) {
				left = append(left, leftLine(r.v, "its sim stops with an error, see run.log"))
				return true
			}
			return false
		})
		sr.rows = slices.DeleteFunc(sr.rows, func(r *consRow) bool {
			if changes, _ := statKinds(r.v.own); changes || r.v.damage || r.delta != nil {
				return false
			}
			r.noEffect = r.sim.dps == sr.noneOf(r).dps && r.sim.mana == sr.noneOf(r).mana
			if r.noEffect && !consInBuild(base, r.v) {
				left = append(left, leftLine(r.v, "changes neither DPS nor mana"))
				return true
			}
			return false
		})
		// A sheet stat change that is all defensive is left out too (a consumable whose own stats are zero).
		sr.rows = slices.DeleteFunc(sr.rows, func(r *consRow) bool {
			// A zone row's haste is no sheet stat.
			if changes, off := statKinds(r.delta); changes && !off && !r.v.damage && r.v.zone == nil && !consInBuild(base, r.v) {
				left = append(left, leftLine(r.v, "defensive stats only"))
				return true
			}
			return false
		})
	}
	runs = slices.DeleteFunc(runs, func(sr *consRun) bool { return len(sr.rows) == 0 })
	sort.Strings(left)

	// The tie break: per slot, the consumables within the bound of its best that no other of them is known to beat.
	jobs = nil
	for _, sr := range runs {
		if len(sr.rows) < 2 || consManaSlots[sr.slot.name] {
			continue
		}
		// Gains, not DPS: a zone row is measured against its own none.
		gain := func(r *consRow) float64 { return r.sim.dps - sr.noneOf(r).dps }
		best := math.Inf(-1)
		for _, r := range sr.rows {
			if r.v.mob == proto.MobType_MobTypeUnknown {
				best = max(best, gain(r))
			}
		}
		// Nothing in the slot adds more than one sim's error: there is no order to settle.
		if best <= eb {
			continue
		}
		var close []*consRow
		for _, r := range sr.rows {
			if gain(r) >= best-eb && gain(r) != 0 && r.v.mob == proto.MobType_MobTypeUnknown {
				close = append(close, r)
			}
		}
		dom := func(a, b *consRow) bool {
			if a.delta == nil || b.delta == nil {
				return false
			}
			for i := range a.delta {
				if a.delta[i] < b.delta[i]-1e-9 {
					return false
				}
			}
			return true
		}
		var open []*consRow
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
		for _, r := range open {
			if r.none != nil {
				r.noneTie = wantOn(r.noneSettings, *buffTieError, r.bonusHit, r.bonusExp)
			} else {
				sr.noneTie = want(sr.none, *buffTieError)
			}
			r.tie = wantOn(r.settings, *buffTieError, r.bonusHit, r.bonusExp)
			sr.ties = append(sr.ties, r.v.name)
		}
		log.Printf("[%s] consumable tie break %s: %s", pool, sr.slot.name, strings.Join(sr.ties, ", "))
	}
	if len(jobs) > 0 {
		t := time.Now()
		simAll(base, enchants, jobs)
		log.Printf("[%s] consumable tie break: %d sims to ±%.3g%% in %s", pool, len(jobs), *buffTieError, time.Since(t).Round(time.Second))
	}
	writeConsumables(pool, base, g, ref, emptySim, eb, runs, left)
	log.Printf("[%s] consumable values done after %s", pool, time.Since(start).Round(time.Second))
}

// -swap-set: the build with an item swap set, which the rotation equips (the default APL's Manual Crowd Pummeler: it
// swaps in before the pull, twists Seal of Righteousness with Seal of Fury through its Haste and swaps back), against
// the build itself. One stand-alone slot and row, named after the set's items (user, 2026-12-22). The swapped main hand
// takes -swap-imbue, else the build's own oil or stone.
func swapSetRun(base *proto.IndividualSimSettings, ref *buffSim, want func(*proto.IndividualSimSettings, float64) *buffSim) *consRun {
	f, err := siml.ReadFile(*swapSetFlag)
	must(err)
	items := f.Settings.GetPlayer().GetEquipment().GetItems()
	var names []string
	var id int32
	for _, it := range items {
		if it.GetId() == 0 {
			continue
		}
		names = append(names, core.GetItemByID(it.Id).Name)
		if id == 0 {
			id = it.Id
		}
	}
	if id == 0 {
		log.Fatalf("-swap-set %s holds no item", *swapSetFlag)
	}
	s := goproto.Clone(base).(*proto.IndividualSimSettings)
	s.Player.EnableItemSwap = true
	s.Player.ItemSwap = &proto.ItemSwap{Items: items}
	if s.Player.Consumables == nil {
		s.Player.Consumables = &proto.ConsumesSpec{}
	}
	c := s.Player.Consumables
	c.SwapMhImbueId = c.MhImbueId
	if *swapImbue != 0 {
		c.SwapMhImbueId = int32(*swapImbue)
	}
	name := strings.Join(names, ", ") + " swap"
	// damage keeps the row when its sim gives the build's very DPS: the swap set has no stats of its own to say so.
	r := &consRow{v: consVar{id: id, name: name, damage: true}, settings: s}
	r.sim = want(s, 0)
	return &consRun{slot: &consSlot{name: name, key: "swap:" + name}, none: base, noneSim: ref, rows: []*consRow{r}}
}

type consJSON struct {
	Name     string   `json:"name"`
	ID       int32    `json:"id"`
	Wowhead  string   `json:"wowhead"`
	DPS      float64  `json:"dps"`
	Gain     float64  `json:"gain"`
	ErrorPct float64  `json:"error_pct"`
	Iters    int32    `json:"iterations"`
	TieBreak bool     `json:"tie_break,omitempty"`
	NoEffect bool     `json:"no_effect,omitempty"`
	InBuild  bool     `json:"in_build,omitempty"`
	ManaPerS *float64 `json:"mana_per_s,omitempty"` // in a mana slot: the mana per second it adds over none (manaGain)
	Tags     []string `json:"tags,omitempty"`       // its profession and world event
	RaidBuff bool     `json:"raid_buff,omitempty"`  // the row is the raid buff that overwrites the slot's stat, not a consumable
	Covered  []string `json:"covered,omitempty"`    // its stats something in the build already gives (coveredStats)
	// A zone row's own none and how both were simmed (consRow.basis); gain is against that none.
	OwnNoneDPS *float64 `json:"own_none_dps,omitempty"`
	Basis      string   `json:"basis,omitempty"`
	// The only creature type it works against; its sim and own none are against that type.
	OnlyAgainst string `json:"only_against,omitempty"`
}

type consSlotJSON struct {
	Slot     string   `json:"slot"`
	NoneDPS  float64  `json:"none_dps"`
	InBuild  []string `json:"in_build"`
	TieBreak bool     `json:"tie_break,omitempty"`
	Mana     bool     `json:"mana,omitempty"`
	// The raid buff that overwrites the slot's stat, off in all of its sims (overwritingBuffs).
	BuffOff string `json:"raid_buff_off,omitempty"`
	// The build's consumables of other slots that count with the slot's stat, off in all of its sims (statRivals).
	AlsoOff []string `json:"also_off,omitempty"`
	// Simmed with another baseline than the build's (forcedPotionSlot), so not summed with the build's consumables.
	OtherBaseline bool       `json:"other_baseline,omitempty"`
	Consumables   []consJSON `json:"consumables"`
}

type consumesJSON struct {
	HowToRead     string         `json:"how_to_read"`
	Gear          string         `json:"gear"`
	BuildDPS      float64        `json:"build_consumables_dps"`
	NoneDPS       float64        `json:"no_consumables_dps"`
	ManaUse       float64        `json:"build_mana_use_per_s"`           // mana the rotation spends per second, with the build's consumables
	ManaGain      float64        `json:"build_mana_gain_per_s"`          // mana it gains per second from every source, consumables included
	NoneMana      float64        `json:"no_consumables_mana_gain_per_s"` // the same with no consumables
	TargetError   float64        `json:"target_error_pct"`
	TieError      float64        `json:"tie_error_pct"`
	ErrorBoundDPS float64        `json:"error_bound_dps"`
	Slots         []consSlotJSON `json:"slots"`
	LeftOut       []string       `json:"left_out"`
}

func writeConsumables(pool string, base *proto.IndividualSimSettings, g gear, ref, empty *buffSim, eb float64, runs []*consRun, left []string) {
	out := consumesJSON{
		HowToRead: "Each slot holds consumables only one of which counts. It is simmed with the build's consumables and that slot cleared (none_dps); " +
			"each consumable is added back alone, and gain is its DPS over none. A slot is simmed again to tie_error_pct when two or more of its " +
			"consumables land within the error bound of its best and give different stats; those rows and that slot's none_dps come from the closer " +
			"sims. In a mana slot mana_per_s is the mana per second it adds over none, its own mana included, over the cap too. A slot with " +
			"raid_buff_off is simmed with that raid buff off, since it overwrites the slot's stat, and the buff is a row of it (raid_buff). The mana " +
			"potion slot (other_baseline) is simmed with no offensive potion and each mana potion drunk on cooldown. A consumable whose stats count " +
			"only in a raid is simmed in that raid against a none of its own (own_none_dps), with the gear's hit or expertise 5% under its cap when " +
			"its bonus is hit or expertise (basis). A consumable with only_against works against that creature type alone and is simmed " +
			"against it, against a none of its own there. left_out lists the consumables left out and why.",
		Gear: describe(g), BuildDPS: ref.dps, NoneDPS: empty.dps, ManaUse: ref.use, ManaGain: ref.mana, NoneMana: empty.mana,
		TargetError: *targetError, TieError: *buffTieError, ErrorBoundDPS: eb, LeftOut: left,
	}
	tieEB := *buffTieError / 100 * ref.dps
	var md strings.Builder
	fmt.Fprintf(&md, "# Consumable values\n\nGear: %s\n\n", out.Gear)
	fmt.Fprintf(&md, "Build's consumables: %.1f DPS. No consumables: %.1f DPS (the whole kit is worth %.1f).\n\n", ref.dps, empty.dps, ref.dps-empty.dps)
	fmt.Fprintf(&md, "With the build's consumables the rotation spends %.1f mana/s and gains %.1f mana/s, consumables included; with none it gains %.1f mana/s.\n\n", ref.use, ref.mana, empty.mana)
	fmt.Fprintf(&md, "Every sim to ±%.3g%% (error bound %.2f DPS, shown as ~0.0); tie breaks to ±%.3g%% (bound %.2f).\n\n", *targetError, eb, *buffTieError, tieEB)
	for _, sr := range runs {
		var build []string
		for _, r := range sr.rows {
			if consInBuild(base, r.v) {
				build = append(build, r.v.name)
			}
		}
		mana := consManaSlots[sr.slot.name]
		sj := consSlotJSON{Slot: sr.slot.name, NoneDPS: sr.noneSim.dps, InBuild: build, TieBreak: sr.noneTie != nil, Mana: mana,
			OtherBaseline: sr.slot.name == forcedPotionSlot}
		if sr.slot.buff != nil {
			sj.BuffOff = sr.slot.buff.name
		}
		for _, id := range sr.slot.off {
			sj.AlsoOff = append(sj.AlsoOff, core.GetConsumableByID(id).Name)
		}
		if sr.noneTie != nil {
			sj.NoneDPS = sr.noneTie.dps
		}
		gain := func(r *consRow) float64 { return r.best().dps - sr.noneBest(r).dps }
		rows := slices.Clone(sr.rows)
		key := func(r *consRow) float64 {
			if mana {
				return r.sim.mana - sr.noneOf(r).mana
			}
			return gain(r)
		}
		slices.SortStableFunc(rows, func(a, b *consRow) int { return -cmpF(key(a), key(b)) })
		fmt.Fprintf(&md, "## %s\n\nNone: %.1f DPS", sr.slot.name, sj.NoneDPS)
		if mana {
			fmt.Fprintf(&md, ", %.2f mana/s", sr.noneSim.mana)
		}
		fmt.Fprintf(&md, ". In the build: %s.", orNone(build))
		if off := slices.Concat(slices.DeleteFunc([]string{sj.BuffOff}, func(s string) bool { return s == "" }), sj.AlsoOff); len(off) > 0 {
			fmt.Fprintf(&md, " %s off in every sim of the slot.", strings.Join(off, ", "))
		}
		if sj.OtherBaseline {
			md.WriteString(" No offensive potion in any sim of the slot; each mana potion drunk on cooldown.")
		}
		if sr.noneTie != nil {
			fmt.Fprintf(&md, " Tie break: %s.", strings.Join(sr.ties, ", "))
		}
		md.WriteString("\n\n| Consumable | DPS | vs none | ± | Note |\n|---|---|---|---|---|\n")
		for _, r := range rows {
			b := r.best()
			bound := eb
			if r.tie != nil {
				bound = tieEB
			}
			notes := slices.Concat(r.v.tags, r.covered)
			if r.tie != nil {
				notes = append(notes, "tie break")
			}
			if r.noEffect {
				notes = append(notes, "no effect")
			}
			in := consInBuild(base, r.v)
			if in {
				notes = append(notes, "in build")
			}
			if r.v.mob != proto.MobType_MobTypeUnknown {
				notes = append(notes, "only against "+mobName(r.v.mob))
			}
			if b := r.basis(); b != "" {
				notes = append(notes, b)
			}
			var m *float64
			if mana {
				x := r.sim.mana - sr.noneOf(r).mana
				m = &x
				notes = append(notes, fmt.Sprintf("%+.2f mana/s", x))
			}
			fmt.Fprintf(&md, "| %s | %.2f | %s | %.3f%% | %s |\n", r.v.name, b.dps, fmtGain(gain(r), bound), b.reached, strings.Join(notes, ", "))
			wh := fmt.Sprint("item=", r.v.id)
			if r.v.buff != nil {
				wh = buffLink[r.v.buff.name]
			}
			sj.Consumables = append(sj.Consumables, consJSON{Name: r.v.name, ID: r.v.id, Wowhead: wh, DPS: b.dps, Gain: gain(r),
				ErrorPct: b.reached, Iters: b.iters, TieBreak: r.tie != nil, NoEffect: r.noEffect, InBuild: in, ManaPerS: m, Tags: r.v.tags,
				RaidBuff: r.v.buff != nil, Covered: r.covered, Basis: r.basis()})
			if r.v.mob != proto.MobType_MobTypeUnknown {
				sj.Consumables[len(sj.Consumables)-1].OnlyAgainst = mobName(r.v.mob)
			}
			if r.none != nil {
				x := sr.noneBest(r).dps
				sj.Consumables[len(sj.Consumables)-1].OwnNoneDPS = &x
			}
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
	must(os.WriteFile(filepath.Join(*outDir, pool+".consumes.json"), data, 0o644))
	must(os.WriteFile(filepath.Join(*outDir, pool+".consumes.md"), []byte(md.String()), 0o644))
	log.Printf("wrote %s", filepath.ToSlash(filepath.Join(*outDir, pool+".consumes.md")))
}

// A left out consumable's line: its name, with its id unless the name already ends in it (consumableSlots).
func leftLine(v consVar, why string) string {
	if strings.HasSuffix(v.name, fmt.Sprintf("(%d)", v.id)) {
		return v.name + ": " + why
	}
	return fmt.Sprintf("%s (%d): %s", v.name, v.id, why)
}
