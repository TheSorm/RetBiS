//go:build with_db

package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wowsims/forever/sim/core/proto"
	goproto "google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// -buff-values: what each raid buff and debuff adds to the -swap-from gear. Buffs that only one of can count share a
// slot, as the sim's buff categories put them (camp structures bid in the slot of the raid buff with their stats;
// Flametongue Totem does nothing under Windfury Totem). Every slot is measured against the build's buffs with that
// slot cleared ("none"), and each of its buffs is added back alone, so a buff's value is what it adds in a raid that
// has every other buff. Buffs that cannot add damage (resistances, stamina, Devotion Aura, Judgement of Light) and the
// ones the spec's settings hide are left out, and so is Innervate (user, 2026-12-22): the sim's raid druid casts it only
// on a character at 1,000 mana or less (Forever driveInnervates), which Ret never reaches.
//
// Every sim stops at -target-error. A slot is simmed again to -buff-tie-error when two or more of its buffs land within
// the error bound of the slot's best and give different stats: a buff whose sheet stats are at least another's in every
// stat, or a higher rank of the same buff, is known to be the stronger without a closer sim.

// One buff: a field of RaidBuffs (r), PartyBuffs (p), IndividualBuffs (i) or Debuffs (d), set to val (1 for a bool).
type buffVar struct {
	name  string
	scope byte
	field string
	val   int32
	// With no field: the rotation's Judgement of the Crusader, val its strength; noLibram sims it with the libram slot
	// empty, so without Libram of Fervor's bonus.
	noLibram bool
}

type buffSlot struct {
	name string
	vars []buffVar
}

func bv(name string, scope byte, field string, val int32) buffVar {
	return buffVar{name: name, scope: scope, field: field, val: val}
}

// The ranks the books from Ahn'Qiraj teach (Greater Blessing of Might and Wisdom, Strength of Earth and Grace of Air
// Totem, Manual of Battle Shout VII, under which also Battlegear of Wrath's 3-pc counts) are left out: those books are
// not in the game yet (user, 2026-12-22). Each buff is its trainer's top rank, the field's value 1.
var buffSlots = []buffSlot{
	{"Attack power (blessing)", []buffVar{
		bv("Greater Blessing of Might", 'i', "greater_blessing_of_might", 1),
		bv("Lodestone", 'r', "camp_lodestone", 1)}},
	{"Strength", []buffVar{
		bv("Strength of Earth Totem", 'r', "strength_of_earth_totem", 1),
		bv("Sharpening Wheel", 'r', "camp_sharpening_wheel", 1)}},
	{"Attack power (shout)", []buffVar{
		bv("Battle Shout", 'r', "battle_shout", 1),
		bv("Furious Howl", 'r', "furious_howl", 1)}},
	{"Crit", []buffVar{
		bv("Leader of the Pack", 'r', "leader_of_the_pack", 1),
		bv("Moonkin Aura", 'r', "moonkin_aura", 1),
		bv("Camp Chair", 'r', "camp_chair", 1)}},
	{"Agility", []buffVar{bv("Grace of Air Totem", 'r', "grace_of_air_totem", 1)}},
	{"Weapon totem", []buffVar{
		bv("Windfury Totem", 'r', "windfury_totem", 1),
		bv("Flametongue Totem", 'r', "flametongue_totem", 1)}},
	{"All stats", []buffVar{
		bv("Mark of the Wild", 'r', "mark_of_the_wild", 1),
		bv("Enchanted Lute", 'r', "camp_enchanted_lute", 1)}},
	{"Stat percent", []buffVar{
		bv("Greater Blessing of Kings", 'i', "greater_blessing_of_kings", 1),
		bv("Fish Bowl", 'r', "camp_fish_bowl", 1)}},
	{"Intellect", []buffVar{
		bv("Arcane Intellect", 'r', "arcane_intellect", 1),
		bv("Incense Candle", 'r', "camp_incense_candle", 1)}},
	{"Spirit", []buffVar{
		bv("Prayer of Spirit", 'r', "prayer_of_spirit", 1),
		bv("Faction Banner", 'r', "camp_faction_banner", 1)}},
	{"Mana regen (blessing)", []buffVar{
		bv("Greater Blessing of Wisdom", 'i', "greater_blessing_of_wisdom", 1),
		bv("Mana Well", 'r', "camp_mana_well", 1)}},
	{"Mana Spring Totem", []buffVar{
		bv("Mana Spring Totem", 'p', "mana_spring_totem", int32(proto.TristateEffect_TristateEffectRegular)),
		bv("Mana Spring Totem (improved)", 'p', "mana_spring_totem", int32(proto.TristateEffect_TristateEffectImproved))}},
	{"Headmaster's Charge", []buffVar{bv("Headmaster's Charge", 'p', "headmasters_charge", 1)}},
	{"Dark Inspiration", []buffVar{bv("Dark Inspiration (5/5)", 'p', "dark_inspiration", 5)}},
	{"Mana Tide Totem", []buffVar{bv("Mana Tide Totem (1)", 'p', "mana_tide_totems", 1)}},
	{"Power Infusion", []buffVar{bv("Power Infusion (1)", 'i', "power_infusions", 1)}},
	{"Trueshot Aura", []buffVar{bv("Trueshot Aura", 'r', "trueshot_aura", 1)}},
	{"Darkspear", []buffVar{bv("Darkspear", 'p', "darkspear", 1)}},
	{"Judgement of the Crusader", []buffVar{
		{name: "Judgement of the Crusader (Libram of Fervor)", scope: 'd', val: 2},
		{name: "Judgement of the Crusader", scope: 'd', val: 1, noLibram: true}}},
	{"Judgement of Wisdom", []buffVar{bv("Judgement of Wisdom", 'd', "judgement_of_wisdom", 1)}},
	{"Hunter's Mark", []buffVar{bv("Hunter's Mark", 'd', "hunters_mark", 1)}},
	{"Curse of Elements", []buffVar{bv("Curse of Elements", 'd', "curse_of_elements", 1)}},
	{"Minor armor reduction", []buffVar{
		bv("Curse of Recklessness", 'd', "curse_of_recklessness", 1),
		bv("Faerie Fire", 'd', "faerie_fire", 1),
		bv("Dust Cloud", 'd', "dust_cloud", 1),
		bv("Armor Shatter", 'd', "armor_shatter", 1),
		bv("Puncture Armor (Bashguuder)", 'd', "puncture_armor", 1),
		bv("Puncture Armor (Rivenspike)", 'd', "puncture_armor", 2),
		bv("Puncture Armor (Vibroblade)", 'd', "puncture_armor", 3)}},
	{"Major armor reduction", []buffVar{
		bv("Sunder Armor", 'd', "sunder_armor", 1),
		bv("Expose Armor", 'd', "expose_armor", 1)}},
	{"Gift of Arthas", []buffVar{bv("Gift of Arthas", 'd', "gift_of_arthas", 1)}},
}

// Each buff's Wowhead Forever page, for the site: the spell a player casts (a totem's or camp structure's summon, the
// rank's own spell), or the item that gives the buff. The ids are the buff manifest's (Forever
// tools/database/buffmanifest); Battle Shout's Rank 7 is 25289.
var buffLink = map[string]string{
	"Greater Blessing of Might":    "spell=25782",
	"Lodestone":                    "spell=1307254",
	"Strength of Earth Totem":      "spell=10442",
	"Sharpening Wheel":             "spell=1307392",
	"Battle Shout":                 "spell=11551",
	"Furious Howl":                 "spell=24597",
	"Leader of the Pack":           "spell=17007",
	"Moonkin Aura":                 "spell=24858",
	"Camp Chair":                   "spell=1307229",
	"Grace of Air Totem":           "spell=10627",
	"Windfury Totem":               "spell=10614",
	"Flametongue Totem":            "spell=16387",
	"Mark of the Wild":             "spell=9885",
	"Enchanted Lute":               "spell=1307234",
	"Greater Blessing of Kings":    "spell=25898",
	"Fish Bowl":                    "spell=1307245",
	"Arcane Intellect":             "spell=10157",
	"Incense Candle":               "spell=1307251",
	"Prayer of Spirit":             "spell=27681",
	"Faction Banner":               "spell=1307239",
	"Greater Blessing of Wisdom":   "spell=25894",
	"Mana Well":                    "spell=1307259",
	"Mana Spring Totem":            "spell=10497",
	"Mana Spring Totem (improved)": "spell=10497",
	"Headmaster's Charge":          "item=13937",
	"Dark Inspiration (5/5)":       "spell=1326168",
	"Mana Tide Totem (1)":          "spell=1325256",
	"Power Infusion (1)":           "spell=10060",
	"Trueshot Aura":                "spell=20906",
	"Darkspear":                    "item=12802",
	"Judgement of the Crusader (Libram of Fervor)": "spell=20308",
	"Judgement of the Crusader":                    "spell=20308",
	"Judgement of Wisdom":                          "spell=20357",
	"Hunter's Mark":                                "spell=14325",
	"Curse of Elements":                            "spell=1311680",
	"Curse of Recklessness":                        "spell=11717",
	"Faerie Fire":                                  "spell=9907",
	"Dust Cloud":                                   "spell=1265911",
	"Armor Shatter":                                "spell=16928",
	"Puncture Armor (Bashguuder)":                  "item=13204",
	"Puncture Armor (Rivenspike)":                  "item=13286",
	"Puncture Armor (Vibroblade)":                  "item=9485",
	"Sunder Armor":                                 "spell=11597",
	"Expose Armor":                                 "spell=11198",
	"Gift of Arthas":                               "spell=11374",
}

// The rotation casts Judgement of the Crusader itself while its "Has assigned judgement" variable is true, and only the
// strongest copy counts, so a raid copy beside it adds nothing. The slot shows the rotation's own judgement, with and
// without Libram of Fervor, against the rotation not casting it and no copy on the target (user, 2026-12-22): that
// stands for what the judgement is worth whoever casts it. The slot's baseline is another rotation, so it stays out of
// the summed slot values (otherBaselineSlots).
const assignedJudgementVar = "Has assigned judgement"

var otherBaselineSlots = map[string]bool{"Judgement of the Crusader": true}

// Slots whose buffs give mana: their buffs are measured in mana per second too, and get no tie break, since their DPS
// is not what sets them apart.
var manaSlots = map[string]bool{"Mana regen (blessing)": true, "Mana Spring Totem": true, "Spirit": true, "Dark Inspiration": true,
	"Mana Tide Totem": true, "Judgement of Wisdom": true}

// Sets the rotation's variable name to the constant val; a rotation without it stops the run.
func setAPLVar(s *proto.IndividualSimSettings, name, val string) {
	for _, v := range s.Player.Rotation.GetValueVariables() {
		if v.Name == name {
			v.Value = &proto.APLValue{Value: &proto.APLValue_Const{Const: &proto.APLValueConst{Val: val}}}
			return
		}
	}
	log.Fatalf("the rotation has no variable %q", name)
}

// Buffs that give the same effect at full stacks show one number (user, 2026-12-22): the first's, the one on the target
// from the pull. Sunder Armor and Expose Armor each take 2250 armor (450 per stack or combo point, five of each), and
// the sim ramps the raid's Sunder Armor over its first five global cooldowns (Forever driveSunderArmor), which alone
// sets them apart. Curse of Recklessness, Faerie Fire and Dust Cloud each take 505. A group needs no tie break.
var sameEffect = [][]string{{"Expose Armor", "Sunder Armor"}, {"Curse of Recklessness", "Faerie Fire", "Dust Cloud"}}

// The buff whose sim gives name's number: the first of name's sameEffect group, else name.
func sameAs(name string) string {
	for _, g := range sameEffect {
		if slices.Contains(g, name) {
			return g[0]
		}
	}
	return name
}

// Fields whose value is a choice, not a rank: a higher one is not a stronger buff.
var choiceFields = map[string]bool{"puncture_armor": true}

func buffMsg(s *proto.IndividualSimSettings, scope byte) protoreflect.Message {
	switch scope {
	case 'r':
		if s.RaidBuffs == nil {
			s.RaidBuffs = &proto.RaidBuffs{}
		}
		return s.RaidBuffs.ProtoReflect()
	case 'p':
		if s.PartyBuffs == nil {
			s.PartyBuffs = &proto.PartyBuffs{}
		}
		return s.PartyBuffs.ProtoReflect()
	case 'i':
		if s.Player.Buffs == nil {
			s.Player.Buffs = &proto.IndividualBuffs{}
		}
		return s.Player.Buffs.ProtoReflect()
	case 'd':
		if s.Debuffs == nil {
			s.Debuffs = &proto.Debuffs{}
		}
		return s.Debuffs.ProtoReflect()
	}
	log.Fatalf("unknown buff scope %c", scope)
	return nil
}

func buffField(m protoreflect.Message, name string) protoreflect.FieldDescriptor {
	fd := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if fd == nil {
		log.Fatalf("%s has no field %s", m.Descriptor().Name(), name)
	}
	return fd
}

// A buff with no field is the rotation's own Judgement of the Crusader: the rotation casts it again.
func setBuff(s *proto.IndividualSimSettings, v buffVar) {
	if v.field == "" {
		setAPLVar(s, assignedJudgementVar, "true")
		return
	}
	m := buffMsg(s, v.scope)
	fd := buffField(m, v.field)
	switch fd.Kind() {
	case protoreflect.BoolKind:
		m.Set(fd, protoreflect.ValueOfBool(v.val != 0))
	case protoreflect.Int32Kind:
		m.Set(fd, protoreflect.ValueOfInt32(v.val))
	case protoreflect.EnumKind:
		m.Set(fd, protoreflect.ValueOfEnum(protoreflect.EnumNumber(v.val)))
	default:
		log.Fatalf("buff field %s: kind %s", v.field, fd.Kind())
	}
}

func clearBuff(s *proto.IndividualSimSettings, v buffVar) {
	if v.field == "" {
		setAPLVar(s, assignedJudgementVar, "false")
		return
	}
	m := buffMsg(s, v.scope)
	m.Clear(buffField(m, v.field))
}

// What the build's buffs hold in a slot's fields, as "name" list for the report.
func inBuild(s *proto.IndividualSimSettings, slot buffSlot) []string {
	var out []string
	for _, v := range slot.vars {
		// The rotation's Judgement of the Crusader: the build casts it with Libram of Fervor worn (user, 2026-12-22).
		if v.field == "" {
			if !v.noLibram {
				out = append(out, v.name)
			}
			continue
		}
		m := buffMsg(s, v.scope)
		fd := buffField(m, v.field)
		val := m.Get(fd)
		var n int64
		switch fd.Kind() {
		case protoreflect.BoolKind:
			if val.Bool() {
				n = 1
			}
		case protoreflect.Int32Kind:
			n = val.Int()
		case protoreflect.EnumKind:
			n = int64(val.Enum())
		}
		if n == int64(v.val) {
			out = append(out, v.name)
		}
	}
	return out
}

type buffRow struct {
	v        buffVar
	settings *proto.IndividualSimSettings
	sim      buffSim
	tie      *buffSim // the -buff-tie-error sim, if the slot was simmed again
	delta    []float64
	noEffect bool
}

type slotRun struct {
	slot     buffSlot
	none     *proto.IndividualSimSettings
	noneSim  buffSim
	noneTie  *buffSim
	rows     []*buffRow
	tieNames []string
}

func (r *buffRow) best() buffSim {
	if r.tie != nil {
		return *r.tie
	}
	return r.sim
}

func (s *slotRun) noneBest() buffSim {
	if s.noneTie != nil {
		return *s.noneTie
	}
	return s.noneSim
}

// a is known to be at least as strong as b: a higher rank of the same buff, or sheet stats at least b's in every stat
// with stats of its own (a buff that changes no sheet stat works through something else, a proc or the target).
func dominates(a, b *buffRow) bool {
	if sameAs(a.v.name) == sameAs(b.v.name) {
		return true
	}
	if a.v.field == b.v.field && a.v.scope == b.v.scope && !choiceFields[a.v.field] {
		return a.v.val >= b.v.val
	}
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

func buffValues(base *proto.IndividualSimSettings) {
	start := time.Now()
	for _, s := range buffSlots {
		for _, v := range s.vars {
			if buffLink[v.name] == "" {
				log.Fatalf("buff %q has no Wowhead link in buffLink", v.name)
			}
		}
	}
	pool := strings.Split(*poolsFlag, ",")[0]
	g, enchants := loadGear(filepath.Join(*swapFrom, pool+".gear.json"))
	log.Printf("[%s] buff values in %s", pool, describe(g))

	newJob := func(s *proto.IndividualSimSettings, out *buffSim, target float64) job {
		return job{g: g, iters: *finalIters, out: &out.dps, done: &out.iters, reached: &out.reached, target: target, settings: s}
	}
	manaJob := func(s *proto.IndividualSimSettings, out *buffSim) job {
		j := newJob(s, out, 0)
		j.mana = &out.mana
		return j
	}

	var ref, empty buffSim
	emptySettings := goproto.Clone(base).(*proto.IndividualSimSettings)
	emptySettings.RaidBuffs, emptySettings.PartyBuffs, emptySettings.Debuffs = &proto.RaidBuffs{}, &proto.PartyBuffs{}, &proto.Debuffs{}
	emptySettings.Player.Buffs = &proto.IndividualBuffs{}
	// The build's buffs' sim also says how much mana the rotation spends and gains.
	refJob := manaJob(base, &ref)
	refJob.manaUse = &ref.use
	jobs := []job{refJob, manaJob(emptySettings, &empty)}

	var slots []*slotRun
	for _, slot := range buffSlots {
		sr := &slotRun{slot: slot, none: goproto.Clone(base).(*proto.IndividualSimSettings)}
		for _, v := range slot.vars {
			clearBuff(sr.none, v)
		}
		add := func(s *proto.IndividualSimSettings, out *buffSim, v buffVar) {
			j := newJob(s, out, 0)
			if manaSlots[slot.name] {
				j = manaJob(s, out)
			}
			if v.noLibram {
				j.g[proto.ItemSlot_ItemSlotRanged] = nil
			}
			jobs = append(jobs, j)
		}
		add(sr.none, &sr.noneSim, buffVar{})
		noneStats := sheetStats(sr.none, g, enchants)
		for _, v := range slot.vars {
			r := &buffRow{v: v, settings: goproto.Clone(sr.none).(*proto.IndividualSimSettings)}
			setBuff(r.settings, v)
			st := sheetStats(r.settings, g, enchants)
			d := make([]float64, len(st))
			for i := range st {
				d[i] = st[i] - noneStats[i]
			}
			if nonZero(d) {
				r.delta = d
			}
			sr.rows = append(sr.rows, r)
			add(r.settings, &r.sim, v)
		}
		slots = append(slots, sr)
	}
	log.Printf("[%s] buff values: %d slots, %d sims at ±%.3g%%", pool, len(slots), len(jobs), *targetError)
	simAll(base, enchants, jobs)
	eb := *targetError / 100 * ref.dps
	log.Printf("[%s] build's buffs %.1f DPS, no buffs %.1f DPS; error bound %.2f DPS", pool, ref.dps, empty.dps, eb)

	// The tie break: per slot, the buffs within the bound of its best that no other of them is known to beat.
	var tieJobs []job
	for _, sr := range slots {
		for _, r := range sr.rows {
			r.noEffect = r.sim.dps == sr.noneSim.dps
		}
		if len(sr.rows) < 2 || manaSlots[sr.slot.name] {
			continue
		}
		best := math.Inf(-1)
		for _, r := range sr.rows {
			best = max(best, r.sim.dps)
		}
		var close []*buffRow
		for _, r := range sr.rows {
			if r.sim.dps >= best-eb && !r.noEffect {
				close = append(close, r)
			}
		}
		var open []*buffRow
		for _, r := range close {
			beaten := false
			for _, o := range close {
				if o != r && dominates(o, r) && !(dominates(r, o) && slices.Index(close, r) < slices.Index(close, o)) {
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
		sr.noneTie = &buffSim{}
		tieJobs = append(tieJobs, newJob(sr.none, sr.noneTie, *buffTieError))
		for _, r := range open {
			r.tie = &buffSim{}
			sr.tieNames = append(sr.tieNames, r.v.name)
			tieJobs = append(tieJobs, newJob(r.settings, r.tie, *buffTieError))
		}
		log.Printf("[%s] buff tie break %s: %s", pool, sr.slot.name, strings.Join(sr.tieNames, ", "))
	}
	if len(tieJobs) > 0 {
		t := time.Now()
		simAll(base, enchants, tieJobs)
		log.Printf("[%s] buff tie break: %d sims to ±%.3g%% in %s", pool, len(tieJobs), *buffTieError, time.Since(t).Round(time.Second))
	}
	writeBuffs(pool, base, ref, empty, eb, slots)
	log.Printf("[%s] buff values done after %s", pool, time.Since(start).Round(time.Second))
}

type buffJSON struct {
	Name     string  `json:"name"`
	Wowhead  string  `json:"wowhead"`
	DPS      float64 `json:"dps"`
	Gain     float64 `json:"gain"`
	ErrorPct float64 `json:"error_pct"`
	Iters    int32   `json:"iterations"`
	TieBreak bool    `json:"tie_break,omitempty"`
	NoEffect bool    `json:"no_effect,omitempty"`
	InBuild  bool    `json:"in_build,omitempty"`
	// In a mana slot: the mana per second the buff adds over none (manaRate).
	ManaPerS *float64 `json:"mana_per_s,omitempty"`
	// The buff of the same effect whose sim gives this one's number (sameEffect).
	SameAs string `json:"same_as,omitempty"`
}

type buffSlotJSON struct {
	Slot     string   `json:"slot"`
	NoneDPS  float64  `json:"none_dps"`
	InBuild  []string `json:"in_build"`
	TieBreak bool     `json:"tie_break,omitempty"`
	Mana     bool     `json:"mana,omitempty"`
	// Simmed with another rotation (otherBaselineSlots), so not summed with the build's buffs.
	OtherBaseline bool       `json:"other_baseline,omitempty"`
	Buffs         []buffJSON `json:"buffs"`
}

type buffsJSON struct {
	HowToRead     string         `json:"how_to_read"`
	Gear          string         `json:"gear"`
	BuildDPS      float64        `json:"build_buffs_dps"`
	NoBuffsDPS    float64        `json:"no_buffs_dps"`
	ManaUse       float64        `json:"build_mana_use_per_s"`     // mana the rotation spends per second, with the build's buffs
	ManaGain      float64        `json:"build_mana_gain_per_s"`    // mana it gains per second from spells and regeneration, consumables left out
	NoBuffsMana   float64        `json:"no_buffs_mana_gain_per_s"` // the same with no buffs at all
	TargetError   float64        `json:"target_error_pct"`
	TieError      float64        `json:"tie_error_pct"`
	ErrorBoundDPS float64        `json:"error_bound_dps"`
	Slots         []buffSlotJSON `json:"slots"`
}

func writeBuffs(pool string, base *proto.IndividualSimSettings, ref, empty buffSim, eb float64, slots []*slotRun) {
	out := buffsJSON{
		HowToRead: "Each slot is simmed with the build's buffs and that slot cleared (none_dps); each buff is added back alone. gain is the buff's DPS " +
			"over none. A slot is simmed again to tie_error_pct when two or more of its buffs land within the error bound of its best and give different " +
			"stats; those rows and that slot's none_dps come from the closer sims. no_effect: the sim gave the very DPS of none, so the buff changed nothing.",
		Gear: describe(func() gear {
			g, _ := loadGear(filepath.Join(*swapFrom, pool+".gear.json"))
			return g
		}()),
		BuildDPS: ref.dps, NoBuffsDPS: empty.dps, ManaUse: ref.use, ManaGain: ref.mana, NoBuffsMana: empty.mana, TargetError: *targetError, TieError: *buffTieError, ErrorBoundDPS: eb,
	}
	tieEB := *buffTieError / 100 * ref.dps
	var md strings.Builder
	fmt.Fprintf(&md, "# Raid buff values\n\nGear: %s\n\n", out.Gear)
	fmt.Fprintf(&md, "Build's buffs: %.1f DPS. No buffs at all: %.1f DPS (the whole kit is worth %.1f).\n\n", ref.dps, empty.dps, ref.dps-empty.dps)
	fmt.Fprintf(&md, "With the build's buffs the rotation spends %.1f mana/s and gains %.1f mana/s from spells and regeneration (consumables left out); with no buffs it gains %.1f mana/s.\n\n", ref.use, ref.mana, empty.mana)
	fmt.Fprintf(&md, "Every sim to ±%.3g%% (error bound %.2f DPS, shown as ~0.0); tie breaks to ±%.3g%% (bound %.2f).\n\n", *targetError, eb, *buffTieError, tieEB)

	type flat struct {
		slot, name string
		gain       float64
		bound      float64
	}
	var all []flat
	var bestSum float64
	for _, sr := range slots {
		build := inBuild(base, sr.slot)
		sj := buffSlotJSON{Slot: sr.slot.name, NoneDPS: sr.noneBest().dps, InBuild: build, TieBreak: sr.noneTie != nil,
			Mana: manaSlots[sr.slot.name], OtherBaseline: otherBaselineSlots[sr.slot.name]}
		// The row whose sim gives r's number (sameEffect).
		src := func(r *buffRow) *buffRow {
			for _, o := range sr.rows {
				if o.v.name == sameAs(r.v.name) {
					return o
				}
			}
			return r
		}
		gainOf := func(r *buffRow) float64 { s := src(r); return s.best().dps - gainBase(sr, s) }
		rows := slices.Clone(sr.rows)
		slices.SortStableFunc(rows, func(a, b *buffRow) int {
			ga, gb := gainOf(a), gainOf(b)
			if ga != gb {
				if ga > gb {
					return -1
				}
				return 1
			}
			return 0
		})
		fmt.Fprintf(&md, "## %s\n\nNone: %.1f DPS", sr.slot.name, sj.NoneDPS)
		if sj.Mana {
			fmt.Fprintf(&md, ", %.2f mana/s", sr.noneSim.mana)
		}
		if sj.OtherBaseline {
			md.WriteString(" (the rotation not casting it)")
		}
		fmt.Fprintf(&md, ". In the build: %s.", orNone(build))
		if sr.noneTie != nil {
			fmt.Fprintf(&md, " Tie break: %s.", strings.Join(sr.tieNames, ", "))
		}
		fmt.Fprintf(&md, "\n\n| Buff | DPS | vs none | ± | Note |\n|---|---|---|---|---|\n")
		slotBest := math.Inf(-1)
		for _, r := range rows {
			s := src(r)
			b := s.best()
			gain := gainOf(r)
			bound := eb
			if s.tie != nil {
				bound = tieEB
			}
			var notes []string
			if s.tie != nil {
				notes = append(notes, "tie break")
			}
			if s != r {
				notes = append(notes, "same effect as "+s.v.name+", its number")
			}
			if r.noEffect {
				notes = append(notes, "no effect")
			}
			if slices.Contains(build, r.v.name) {
				notes = append(notes, "in build")
			}
			var mana *float64
			if sj.Mana {
				m := r.sim.mana - sr.noneSim.mana
				mana = &m
				notes = append(notes, fmt.Sprintf("%+.2f mana/s", m))
			}
			fmt.Fprintf(&md, "| %s | %.2f | %s | %.3f%% | %s |\n", r.v.name, b.dps, fmtGain(gain, bound), b.reached, strings.Join(notes, ", "))
			same := ""
			if s != r {
				same = s.v.name
			}
			sj.Buffs = append(sj.Buffs, buffJSON{Name: r.v.name, Wowhead: buffLink[r.v.name], DPS: b.dps, Gain: gain, ErrorPct: b.reached, Iters: b.iters,
				TieBreak: s.tie != nil, NoEffect: r.noEffect, InBuild: slices.Contains(build, r.v.name), ManaPerS: mana, SameAs: same})
			all = append(all, flat{sr.slot.name, r.v.name, gain, bound})
			slotBest = max(slotBest, gain)
		}
		// A slot measured with another rotation has another baseline, so it is not summed with the build's buffs.
		if !sj.OtherBaseline {
			bestSum += max(0, slotBest)
		}
		md.WriteString("\n")
		out.Slots = append(out.Slots, sj)
	}
	slices.SortStableFunc(all, func(a, b flat) int {
		if a.gain > b.gain {
			return -1
		}
		if a.gain < b.gain {
			return 1
		}
		return 0
	})
	fmt.Fprintf(&md, "## Every buff\n\nThe best buff of each slot adds %.1f in sum, against %.1f for the whole kit.\n\n| Buff | Slot | vs none |\n|---|---|---|\n", bestSum, ref.dps-empty.dps)
	for _, f := range all {
		fmt.Fprintf(&md, "| %s | %s | %s |\n", f.name, f.slot, fmtGain(f.gain, f.bound))
	}
	data, err := json.MarshalIndent(out, "", "\t")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, pool+".buffs.json"), data, 0o644))
	must(os.WriteFile(filepath.Join(*outDir, pool+".buffs.md"), []byte(md.String()), 0o644))
	log.Printf("wrote %s", filepath.ToSlash(filepath.Join(*outDir, pool+".buffs.md")))
}

// A row's none: the slot's tie-break none when the row was simmed again, so both sides have the same ±.
func gainBase(sr *slotRun, r *buffRow) float64 {
	if r.tie != nil {
		return sr.noneTie.dps
	}
	return sr.noneSim.dps
}
