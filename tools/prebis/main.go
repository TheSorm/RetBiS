//go:build with_db

// Finds the best gear outside raids for a spec, per slot, by sim. It builds item pools from the database's item
// sources, screens each slot's items by EP, then sims every screened item in its slot with the rest of the gear held,
// slot after slot, until a pass changes nothing. Every sim runs the same seed, so two rows differ by the item alone.
//
//	go run -tags=with_db ./tools/prebis -out prebis_out
package main

import (
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"maps"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/wowsims/forever/assets/database"
	"github.com/wowsims/forever/sim"
	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/rounds"
	"github.com/wowsims/forever/sim/core/stats"
	"github.com/wowsims/forever/sim/siml"
	"google.golang.org/protobuf/encoding/protojson"
	goproto "google.golang.org/protobuf/proto"
)

var (
	specDir      = flag.String("spec", "ui/specs/paladin/retribution", "the spec's folder under ui/specs")
	buildName    = flag.String("build", "unsealed_wrath", "the preset build under <spec>/builds")
	buildFile    = flag.String("build-file", "", "a build SIML file anywhere, by absolute path, in place of -build: its sections replace the spec defaults' as a preset build's do")
	aplName      = flag.String("apl", "default", "the rotation under <spec>/apls")
	quickIters   = flag.Int("quick-iterations", 400, "iterations per sim in a slot's first cut, which every candidate runs")
	keepQuick    = flag.Int("keep", 10, "candidates per slot past the first cut")
	iterations   = flag.Int("iterations", 2000, "iterations per sim while searching, past the first cut")
	finalIters   = flag.Int("final-iterations", 10000, "iterations per sim in the ranking pass, past the first cut")
	seed         = flag.Int64("seed", 4242, "the seed every sim runs")
	screenTop    = flag.Int("screen", 30, "items per slot kept by EP before simming")
	maxPhase     = flag.Int("phase", 1, "the latest content phase an item may come from")
	minLevel     = flag.Int("min-level", 50, "the lowest required level an item may have")
	outDir       = flag.String("out", "prebis_out", "the folder the report and gear sets are written to")
	curveGear    = flag.String("hit-curve", "", "an EquipmentSpec JSON: sim it with bonus hit from -4% to +6% and stop")
	mobTypeFlag  = flag.String("mob-type", "none", "the target's mob type: none, or Beast, Demon, Dragonkin, Elemental, Giant, Humanoid, Mechanical, Undead")
	familyFlag   = flag.String("creature-family", "none", "the target's creature family: none, or Naga, Satyr, Aquatic, EarthElemental, ..., Dwarf, Dinosaur, Serpentine, Elf (proto CreatureFamily)")
	capOnly      = flag.Bool("cap-only", false, "with -hit-curve, print the gear's hit and its cap and stop")
	sourcesOut   = flag.String("sources-out", "", "write every item's source (where it drops, as the reports label it) to this JSON file and stop; runs no sim")
	baselineOnly = flag.Bool("baseline", false, "sim the build's own gear at the final iterations and stop")
	numTargets   = flag.Int("targets", 1, "how many targets the encounter has, each a copy of the spec defaults' first target")
	durationFlag = flag.Int("duration", 0, "the fight length in seconds; 0 keeps the spec defaults'")
	durVarFlag   = flag.Float64("duration-variation", -1, "the fight length's ± in seconds; below 0 keeps the spec defaults'")
	poolsFlag    = flag.String("pools", "all,open", "the pools to run: all (every source outside raids), open (no rep, PvP or profession-locked items), raid (all plus the phase's raids)")
	excludeFlag  = flag.String("exclude", "284716", "item ids no pool may hold, comma-separated (Band of the Better Half by default)")
	swapRank     = flag.Bool("swap", false, "after a pool's search, rank every item by a plain swap into its best gear, the swapped item's hit taken from the rest")
	swapFrom     = flag.String("swap-from", "", "a folder with each pool's <pool>.gear.json: run only the -swap ranking around that gear")
	swapSlots    = flag.String("swap-slots", "", "with -swap, rank only these slots, comma-separated as the swap report names them (main_hand, rings, ...)")
	swapItems    = flag.String("swap-items", "", "with -swap, rank only these item ids, comma-separated; they need not pass the EP screen")
	targetError  = flag.Float64("target-error", rounds.DefaultTargetErrorPct, "the final sims' stop: their DPS 95% ± at most this percent of the mean (the UI's default), capped at 100,000 iterations; 0 runs -final-iterations")
	rankOnlyFlag = flag.String("rank-only", "", "item ids the -swap ranking ranks but no search holds, comma-separated (an on-use item with an hour's cooldown, say)")
	zoneFlag     = flag.String("zone", "", "the zone the fight is in, by id, with its area types; none for no zone; empty keeps the spec defaults'")
	rank14Flag   = flag.Bool("rank14", false, "rank rank-14 PvP items in the -swap ranking; no search ever holds them")
	setRowsFlag  = flag.Bool("set-rows", false, "in the -swap ranking, give each set piece a row per set bonus, the bonus switched on by marking other worn pieces as the set's")
	setValsFlag  = flag.Bool("set-values", true, "in the -swap ranking, measure what each bonus of every ranked set is worth in the best gear")
	ownBonusFlag = flag.Bool("own-bonus", true, "in the -swap ranking, measure a set piece whose own piece switches a bonus on without that bonus, worn or not")
	searchUnconf = flag.Bool("search-unconfirmed", false, "let the raid pool's search hold the source-unconfirmed items, as raid items still labelled unconfirmed")
	tieError     = flag.Float64("tie-error", 0.01, "the tie break: every gear the search's last round finds within -target-error of the best is simmed again to this 95% ± (percent of the mean); 0 skips it")
	tieMaxIters  = flag.Int("tie-max-iterations", 2000000, "the most iterations a tie-break sim runs")
	tieItems     = flag.String("tie-items", "", "item ids the tie break also sims, comma-separated: the winning gear with each one in each place of its slot, to the -tie-error ±, for exact numbers against the piece it replaces; these gears never win (a -rank-only item may be one)")
	refineFrom   = flag.String("refine-from", "", "a folder with each pool's <pool>.gear.json: skip the slot passes and refine from that gear, tie break included, then write the search's report")
	setValsOnly  = flag.Bool("set-values-only", false, "with -swap-from, measure only the set bonus values (<pool>.setvalues.json) and skip the swaps")
	minSetFlag   = flag.String("min-set", "", "name:count, e.g. \"Soulforge Armor:4\": every gear the search holds wears at least count pieces of that item set")
	minItemsFlag = flag.String("min-items", "", "ids:count, e.g. \"278315,278297,278613:2\": every gear the search holds wears at least count of these items; in place of -min-set, whose rule it shares")
	buffValsFlag = flag.Bool("buff-values", false, "with -swap-from, measure every raid buff and debuff slot in that gear (<pool>.buffs.json and .md) and stop")
	buffTieError = flag.Float64("buff-tie-error", 0.02, "with -buff-values, the ± (percent of the mean) a slot's close buffs of different stats are simmed again to")
	consValsFlag = flag.Bool("consumable-values", false, "with -swap-from, measure every consumable slot in that gear (<pool>.consumes.json and .md) and stop; -buff-tie-error is its tie break's ±")
	swapSetFlag  = flag.String("swap-set", "", "with -consumable-values, a .gear.siml by absolute path: the build with it as the item swap set is one more stand-alone row, against the build")
	raidConsFlag = flag.Bool("raid-consumables", false, "with -consumable-values, also the consumables whose stats count only in one of the phase's raids (raidZones), each simmed in that raid")
	consSlotFlag = flag.String("consumable-slots", "", "with -consumable-values, only these slots by name, comma separated (a side run whose rows are merged by hand); empty measures every slot")
	consIDsFlag  = flag.String("consumable-ids", "", "with -consumable-values, only these consumables by item id within the slots, comma separated (a side run whose rows the page merges); empty measures every one")
	enchIDsFlag  = flag.String("enchant-ids", "", "with -enchant-values, only these enchants by effect id, comma separated (a side run whose rows the page merges); empty measures every one")
	hasteBand    = flag.String("haste-band", "", "with -enchant-values, haste rating added to the gear, comma separated (\"-10,-5,0,5,10\"): each enchant and its slot's none are simmed again at each to -haste-band-error, and band holds the enchant's gain at each")
	hasteBandErr = flag.Float64("haste-band-error", 0.05, "with -haste-band, the ± (percent of the mean) its sims run to")
	swapImbue    = flag.Int("swap-imbue", 0, "with -swap-set, the oil or stone item id on the swapped main hand; 0 takes the build's own")
	enchValsFlag = flag.Bool("enchant-values", false, "with -swap-from, measure every enchant each slot of that gear takes (<pool>.enchants.json and .md) and stop; -buff-tie-error is its tie break's ±")
	sheetFlag    = flag.Bool("sheet", false, "with -swap-from, write that gear's character sheet (the sim's final stats) and a WoWSims link to it (<pool>.sheet.json) and stop; runs no sim")
	kitValsFlag  = flag.Bool("kit-values", false, "with -swap-from, sim that gear with raid buffs, consumables and enchants each on or off, all 8 ways (<pool>.kit.json), and stop")
)

// The -min-set rule, parsed in main: the item set's name and how many of its pieces every searched gear wears. Under
// -min-items the "set" is that list of items instead (minSetItems), and minSetName names it for the logs.
var (
	minSetName  string
	minSetCount int
	minSetItems map[int32]bool
)

// Whether c counts toward -min-set or -min-items.
func inMinSet(c *candidate) bool {
	if c == nil {
		return false
	}
	if minSetItems != nil {
		return minSetItems[c.id]
	}
	return minSetName != "" && c.set == minSetName
}

// How many pieces of the -min-set item set g wears.
func minSetPieces(g gear) int {
	n := 0
	for _, c := range g {
		if inMinSet(c) {
			n++
		}
	}
	return n
}

// Whether g meets -min-set; always true without it.
func meetsMinSet(g gear) bool { return minSetCount == 0 || minSetPieces(g) >= minSetCount }

// Set during the slot passes, where rankSlot drops any item that takes the gear under -min-set. The refinement ranks
// every item, since its solver keeps the set's count itself.
var slotPasses bool

// The raids, by zone id (Player.RAID_IDS in ui/sim/player/player.ts), with Hyjal Summit and The Barrow Deeps from patch
// 1.60.1.
var raidZones = map[int32]bool{2717: true, 2159: true, 2677: true, 1977: true, 3429: true, 3428: true, 3456: true, 16076: true, 3478: true,
	16597: true, 16871: true}

// Patch 1.60.1 raid rewards the database and Wowhead list no source for. The Justice pieces come from the Sentinel
// tokens (Onyxia, Kathris the Haunted, The Wild King, Tracker Stillwind). Thaloruun is named for The Wild King, and the
// other three share its id run with the Wild King's Cloak of Wild Majesty and Darkened Apotheosis Signet.
var raidRewards = map[int32]string{
	278488: "Raid: Hyjal Summit, The Wild King (by name; no source recorded)",
	280209: "Raid: Hyjal Summit, likely The Wild King (no source recorded)",
	280211: "Raid: Hyjal Summit, likely The Wild King (no source recorded)",
	280212: "Raid: Hyjal Summit, likely The Wild King (no source recorded)",
}

// The first day the item list holds patch 1.60.1's raid items. An item first seen from then on with no source is
// ranked as "source unconfirmed" and kept out of every pool's search.
const raidPatchFirstSeen = "2026-12-10"

// Rank 14 PvP rewards, which no pool holds.
var rank14Prefixes = []string{"Premier Grand Marshal's", "Grand Marshal's"}

// Vendors whose wares cost battleground marks, honor or Blood Moon coins, though the database tags not all of them PvP.
var pvpVendors = map[string]string{
	"Illiyana Moonblaze":      "Warsong Gulch vendor",
	"Kelm Hargunth":           "Warsong Gulch vendor",
	"Gaelden Hammersmith":     "Alterac Valley vendor",
	"Thanthaldis Snowgleam":   "Alterac Valley vendor",
	"Jekyll Flandring":        "Alterac Valley vendor",
	"Grunnda Wolfheart":       "Alterac Valley vendor",
	"Samuel Hawke":            "Arathi Basin vendor",
	"Rutherford Twing":        "Arathi Basin vendor",
	"Sergeant Ba'sha":         "honor vendor",
	"Master Sergeant Biggins": "honor vendor",
	"Officer Areyn":           "honor vendor",
	"Pix Xizzix":              "Blood Moon vendor",
}

// Quests whose rewards need a raid boss's head or a raid's breath, or Alterac Valley standing.
var raidQuests = map[string]bool{"For All To See": true, "Celebrating Good Times": true, "Victory for the Alliance": true,
	"Victory for the Horde": true, "The Forging of Quel'Serrar": true}
var pvpQuests = map[string]bool{"Earned Reverence": true, "Legendary Heroes": true, "The Eye of Command": true,
	"The Legend of Korrak": true, "Korrak the Bloodrager": true, "Hero of the Stormpike": true, "Hero of the Frostwolf": true}

// The Unsealed Wrath EP weights (ui/specs/paladin/retribution/presets.ts), used only to screen items before simming.
var epWeights = map[stats.Stat]float64{
	stats.Strength: 2.4, stats.Agility: 2.23, stats.Intellect: 2.06, stats.SpellDamage: 2.36, stats.HolyDamage: 1.95,
	stats.AttackPower: 1, stats.HitRating: 6.83, stats.CritRating: 3.08, stats.HasteRating: 22.87,
	stats.ArmorPenetration: 0.24, stats.ExpertiseRating: 5.1, stats.MP5: 0.23,
}

const mhDpsWeight = 13.85

var slotNames = []string{"head", "neck", "shoulder", "back", "chest", "wrist", "hands", "waist", "legs", "feet",
	"finger1", "finger2", "trinket1", "trinket2", "main_hand", "off_hand", "ranged"}

type source struct {
	open        bool   // obtainable with no reputation, PvP or profession lock
	all         bool   // obtainable outside raids at all
	raid        bool   // a reward of the phase's raids
	unconfirmed bool   // new with the raids, but neither the database nor Wowhead lists a source: ranked, searched only with -search-unconfirmed
	rank14      bool   // a rank-14 PvP reward, ranked with -rank14, never searched
	label       string // where it comes from, for the report
	reason      string // why the open pool leaves it out
}

type candidate struct {
	id, suffix  int32
	name        string
	src         source
	ep          float64
	effect      bool
	set         string
	twoHand     bool
	slots       []proto.ItemSlot
	unique      bool
	itemType    proto.ItemType
	weaponDps   float64
	weaponSpeed float64
	weaponType  proto.WeaponType
	hit         float64 // hit rating on the item
	exp         float64 // expertise rating on the item
	limitCat    int32   // the equip limit category, 0 for none
	limitQty    int32   // how many of limitCat may be worn
}

func (c *candidate) key() string { return fmt.Sprintf("%d:%d", c.id, c.suffix) }

type gear [17]*candidate

type poolRun struct {
	name     string
	title    string
	bySlot   map[proto.ItemSlot][]*candidate
	best     gear
	bestDps  float64
	rankings map[proto.ItemSlot][]ranked
	baseline float64
	bestHit  float64
	res      *results
	settings *proto.IndividualSimSettings
	enchants map[proto.ItemSlot]int32
	// Items new with the raids that no source is known for: ranked by -swap, never searched.
	unconfirmed []*candidate
	// The -swap-items picks of the pool, unscreened: with them -swap ranks nothing else.
	picked []*candidate
}

type ranked struct {
	c       *candidate
	other   *candidate // the off-hand a one-hander was simmed with
	dps     float64
	loss    float64 // DPS below the best gear with this item worn and the hit cap met by the other slots
	hit     float64
	swaps   []string       // the other slots the solver changed to wear this item, "Old -> New"
	setNote string         // for a set piece, the pieces worn and the bonuses active
	key     proto.ItemSlot // the slot the rankings list it under
}

func main() {
	flag.Parse()
	log.SetFlags(log.Ltime)
	if *minSetFlag != "" {
		i := strings.LastIndex(*minSetFlag, ":")
		n, err := strconv.Atoi((*minSetFlag)[i+1:])
		if i <= 0 || err != nil || n < 1 {
			log.Fatalf("-min-set %q: want name:count", *minSetFlag)
		}
		minSetName, minSetCount = (*minSetFlag)[:i], n
	}
	if *minItemsFlag != "" {
		i := strings.LastIndex(*minItemsFlag, ":")
		n, err := strconv.Atoi((*minItemsFlag)[i+1:])
		if *minSetFlag != "" || i <= 0 || err != nil || n < 1 {
			log.Fatalf("-min-items %q: want ids:count, and no -min-set", *minItemsFlag)
		}
		minSetItems = map[int32]bool{}
		for _, s := range strings.Split((*minItemsFlag)[:i], ",") {
			id, err := strconv.Atoi(strings.TrimSpace(s))
			if err != nil {
				log.Fatalf("-min-items: %q is not an item id", s)
			}
			minSetItems[int32(id)] = true
		}
		minSetName, minSetCount = "the -min-items list", n
	}
	sim.RegisterAll()

	settings := loadSettings()
	db := database.Load()
	enchants := baselineEnchants(settings.Player.Equipment)
	capSettings, capEnchants = settings, enchants
	if *curveGear != "" {
		hitCurve(settings)
		return
	}
	if *sourcesOut != "" {
		writeSources(db, settings.Player)
		return
	}
	if *baselineOnly {
		var dps float64
		var g gear
		for i, it := range settings.Player.Equipment.GetItems() {
			if it != nil && it.Id != 0 {
				g[i] = &candidate{id: it.Id, suffix: it.RandomSuffix, name: fmt.Sprint(it.Id)}
			}
		}
		simAll(settings, enchants, []job{{g: g, iters: *finalIters, out: &dps}})
		fmt.Printf("preset gear: %.1f DPS at %d iterations, seed %d\n", dps, *finalIters, *seed)
		return
	}
	if *bossSets != "" {
		if *swapFrom == "" {
			log.Fatal("-boss-sets needs -swap-from")
		}
		must(os.MkdirAll(*outDir, 0o755))
		openCache()
		bossValues(settings, db)
		return
	}
	setZone(settings, db)
	if *buffValsFlag {
		if *swapFrom == "" {
			log.Fatal("-buff-values needs -swap-from")
		}
		must(os.MkdirAll(*outDir, 0o755))
		openCache()
		buffValues(settings)
		return
	}
	if *consValsFlag {
		if *swapFrom == "" {
			log.Fatal("-consumable-values needs -swap-from")
		}
		must(os.MkdirAll(*outDir, 0o755))
		openCache()
		consumableValues(settings, db)
		return
	}
	if *enchValsFlag {
		if *swapFrom == "" {
			log.Fatal("-enchant-values needs -swap-from")
		}
		must(os.MkdirAll(*outDir, 0o755))
		openCache()
		enchantValues(settings, db)
		return
	}
	if *sheetFlag {
		if *swapFrom == "" {
			log.Fatal("-sheet needs -swap-from")
		}
		must(os.MkdirAll(*outDir, 0o755))
		sheetValues(settings)
		return
	}
	if *kitValsFlag {
		if *swapFrom == "" {
			log.Fatal("-kit-values needs -swap-from")
		}
		must(os.MkdirAll(*outDir, 0o755))
		openCache()
		kitValues(settings)
		return
	}
	cands := buildCandidates(db, settings.Player)
	rankOnly := rankOnlyIDs()

	if err := os.MkdirAll(*outDir, 0o755); err != nil {
		log.Fatal(err)
	}
	openCache()
	var runs []*poolRun
	for _, name := range strings.Split(*poolsFlag, ",") {
		poolSettings, poolEnchants := settings, enchants
		setCapBasis(poolSettings, poolEnchants)
		run := &poolRun{name: name, bySlot: map[proto.ItemSlot][]*candidate{}, settings: poolSettings, enchants: poolEnchants}
		switch name {
		case "all":
			run.title = "Every source outside raids"
		case "open":
			run.title = "Farmable: no reputation, PvP, profession-locked or world-drop items"
		case "raid":
			run.title = fmt.Sprintf("Phase %d raids and every source outside them", *maxPhase)
		default:
			log.Fatalf("unknown pool %q", name)
		}
		for _, c := range cands {
			if c.src.unconfirmed && !*searchUnconf || c.src.rank14 || rankOnly[c.id] {
				run.unconfirmed = append(run.unconfirmed, c)
				continue
			}
			if name == "all" && !c.src.all || name == "open" && !c.src.open || name == "raid" && !c.src.all && !c.src.raid {
				continue
			}
			for _, slot := range c.slots {
				run.bySlot[slot] = append(run.bySlot[slot], c)
			}
		}
		raidItems := map[string]bool{}
		for _, list := range run.bySlot {
			for _, c := range list {
				if c.src.raid {
					raidItems[c.key()] = true
				}
			}
		}
		log.Printf("[%s] %d raid items in the pool; %d items ranked as source unconfirmed", name, len(raidItems), len(run.unconfirmed))
		if *swapItems != "" {
			want := pickedIDs()
			seen := map[string]bool{}
			for _, list := range append(slices.Collect(maps.Values(run.bySlot)), run.unconfirmed) {
				for _, c := range list {
					if want[c.id] && !seen[c.key()] {
						seen[c.key()] = true
						run.picked = append(run.picked, c)
					}
				}
			}
			log.Printf("[%s] -swap-items: %d of %d ids are in the pool", name, len(run.picked), len(want))
		}
		screen(run)
		if *swapFrom != "" {
			// Rank swaps into gear an earlier search found, without searching again.
			run.best = pooledGear(run, *swapFrom)
			swapRanking(run)
			continue
		}
		if *refineFrom != "" {
			// Refine an earlier search's gear again, skipping the slot passes.
			g := pooledGear(run, *refineFrom)
			compensate = true
			if capSlope == 0 {
				measureSlope(run, g)
			}
			refineInto(run, g, time.Now())
		} else {
			optimize(run, poolSettings, poolEnchants)
		}
		runs = append(runs, run)
		writeGear(run, poolEnchants)
		if *swapRank {
			swapRanking(run)
		}
	}
	if *swapFrom != "" {
		return
	}
	writeReport(runs, settings)
}

// The build's settings over the spec's defaults, with the APL as the rotation.
func loadSettings() *proto.IndividualSimSettings {
	defaults, err := siml.ReadFile(filepath.Join(*specDir, "defaults.siml"))
	if err != nil {
		log.Fatal(err)
	}
	path := filepath.Join(*specDir, "builds", *buildName+".siml")
	if *buildFile != "" {
		path = *buildFile
	}
	build, err := siml.ReadFile(path)
	if err != nil {
		log.Fatal(err)
	}
	settings := goproto.Clone(defaults.Settings).(*proto.IndividualSimSettings)
	siml.LoadBuild(settings, build.Settings)
	settings.Player.Rotation = core.GetAplRotation(filepath.Join(*specDir, "apls"), *aplName).Rotation
	// A target of one mob type (the spec defaults' raid target is mechanical) lifts every item with a bonus against it,
	// so gear is ranked against a target with none unless -mob-type names one.
	mobType, ok := proto.MobType_value["MobType"+*mobTypeFlag]
	if !ok && *mobTypeFlag != "none" {
		log.Fatalf("unknown -mob-type %q", *mobTypeFlag)
	}
	enc := settings.GetEncounter()
	if *numTargets > 1 {
		first := enc.Targets[0]
		enc.Targets = []*proto.Target{first}
		for range *numTargets - 1 {
			enc.Targets = append(enc.Targets, goproto.Clone(first).(*proto.Target))
		}
	}
	if *durationFlag > 0 {
		enc.Duration = float64(*durationFlag)
	}
	if *durVarFlag >= 0 {
		enc.DurationVariation = *durVarFlag
	}
	// A creature family (Dwarf, Orc, Naga, ...) is what items like Hand of Justice count against. With no -mob-type the
	// sim takes the family's own mob type for every versus check.
	family, ok := proto.CreatureFamily_value["CreatureFamily"+*familyFlag]
	if !ok && *familyFlag != "none" {
		log.Fatalf("unknown -creature-family %q", *familyFlag)
	}
	for _, t := range enc.GetTargets() {
		t.MobType = proto.MobType(mobType)
		t.CreatureFamily = proto.CreatureFamily(family)
	}
	return settings
}

// The -rank-only ids: ranked beside the source-unconfirmed items, never searched.
func rankOnlyIDs() map[int32]bool { return parseIDs(*rankOnlyFlag) }

func parseIDs(list string) map[int32]bool {
	want := map[int32]bool{}
	if list == "" {
		return want
	}
	for _, s := range strings.Split(list, ",") {
		id, err := strconv.Atoi(strings.TrimSpace(s))
		must(err)
		want[int32(id)] = true
	}
	return want
}

// The -swap-items ids. They pass the level filter, since a quest reward with a zone bonus often has no required level.
func pickedIDs() map[int32]bool { return parseIDs(*swapItems) }

// Puts the fight in the -zone zone, with the area types the database gives it, or in none.
func setZone(settings *proto.IndividualSimSettings, db *proto.UIDatabase) {
	enc := settings.GetEncounter()
	switch *zoneFlag {
	case "":
		return
	case "none":
		enc.AreaTypes, enc.ZoneId = nil, 0
		log.Printf("zone: none")
		return
	}
	id, err := strconv.Atoi(*zoneFlag)
	must(err)
	for _, z := range db.Zones {
		if z.Id == int32(id) {
			enc.AreaTypes, enc.ZoneId = slices.Clone(z.AreaTypes), z.Id
			log.Printf("zone: %s, areas %v", z.Name, z.AreaTypes)
			return
		}
	}
	log.Fatalf("no zone %d in the database", id)
}

func baselineEnchants(eq *proto.EquipmentSpec) map[proto.ItemSlot]int32 {
	out := map[proto.ItemSlot]int32{}
	for i, it := range eq.GetItems() {
		if it != nil && it.Enchant != 0 {
			out[proto.ItemSlot(i)] = it.Enchant
		}
	}
	return out
}

func professionName(p proto.Profession) string { return strings.TrimPrefix(p.String(), "Profession") }

// Where an item comes from, and whether each pool may hold it.
func classify(it *proto.UIItem, db *proto.UIDatabase, player *proto.Player, npcZone map[int32]int32, zoneName map[int32]string, factionName map[int32]string) (source, bool) {
	if it.FactionRestriction == proto.UIItem_FACTION_RESTRICTION_HORDE_ONLY || excluded[it.Id] {
		return source{}, false
	}
	for _, p := range rank14Prefixes {
		if strings.HasPrefix(it.Name, p) {
			if !*rank14Flag {
				return source{}, false
			}
			return source{rank14: true, label: "PvP: rank 14"}, true
		}
	}
	if len(it.Sources) == 0 {
		switch {
		case it.Id >= 280925 && it.Id <= 280942:
			return source{raid: true, label: "Raid: Sentinel token (Justice)"}, true
		case raidRewards[it.Id] != "":
			return source{raid: true, label: raidRewards[it.Id]}, true
		case firstSeen[it.Id] >= raidPatchFirstSeen:
			return source{unconfirmed: true, raid: *searchUnconf, label: "Source unconfirmed: new in patch 1.60.1, no source in the database or on Wowhead"}, true
		}
	}
	raid := false
	var labels []string
	add := func(s string) {
		if !slices.Contains(labels, s) {
			labels = append(labels, s)
		}
	}
	nonRaid, alliance := false, len(it.Sources) == 0
	locked := ""
	pvp := false
	// Farmable: a dungeon drop, a quest, a craft, a vendor or a named open-world mob, which a player can go and get
	// again. A world drop off any mob and a Darkmoon deck, built from world-drop cards, are not.
	farm := false
	for _, s := range it.Sources {
		switch src := s.Source.(type) {
		case *proto.UIItemSource_Drop:
			zone := src.Drop.ZoneId
			if zone == 0 {
				zone = npcZone[src.Drop.NpcId]
			}
			if src.Drop.Difficulty == proto.DungeonDifficulty_DifficultyRaid || raidZones[zone] {
				if name := npcName[src.Drop.NpcId]; name != "" {
					add("Raid: " + zoneName[zone] + ", " + name)
				} else {
					add("Raid: " + zoneName[zone])
				}
				raid, alliance = true, true
				continue
			}
			nonRaid, alliance = true, true
			if src.Drop.Difficulty == proto.DungeonDifficulty_DifficultyDungeon || src.Drop.NpcId != 0 {
				farm = true
			}
			switch {
			case zoneName[zone] != "":
				if src.Drop.Difficulty == proto.DungeonDifficulty_DifficultyDungeon {
					add("Dungeon: " + zoneName[zone])
				} else {
					add("Drop: " + zoneName[zone])
				}
			case src.Drop.OtherName != "":
				add(src.Drop.OtherName)
			default:
				add("World drop")
			}
		case *proto.UIItemSource_Quest:
			if raidQuests[src.Quest.Name] {
				add("Raid quest: " + src.Quest.Name)
				raid, alliance = true, true
				continue
			}
			if pvpQuests[src.Quest.Name] {
				pvp = true
			}
			if !strings.HasPrefix(src.Quest.Name, "Darkmoon ") {
				farm = true
			}
			nonRaid = true
			if src.Quest.Faction != proto.Faction_Horde {
				alliance = true
			}
			add("Quest: " + src.Quest.Name)
		case *proto.UIItemSource_Crafted:
			nonRaid, alliance, farm = true, true, true
			add("Crafted: " + professionName(src.Crafted.Profession))
		case *proto.UIItemSource_SoldBy:
			nonRaid, farm = true, true
			if src.SoldBy.Faction != proto.Faction_Horde {
				alliance = true
			}
			if why, ok := pvpVendors[src.SoldBy.NpcName]; ok {
				pvp = true
				add("Vendor: " + src.SoldBy.NpcName + " (" + why + ")")
			} else {
				add("Vendor: " + src.SoldBy.NpcName)
			}
		case *proto.UIItemSource_Rep:
			nonRaid = true
			if src.Rep.FactionId != proto.Faction_Horde {
				alliance = true
			}
			level := strings.TrimPrefix(src.Rep.RepLevel.String(), "RepLevel")
			locked = "reputation"
			add("Rep: " + factionName[src.Rep.RepFactionId] + " " + level)
		case *proto.UIItemSource_Pvp:
			pvp = true
		}
	}
	if len(it.Sources) == 0 {
		nonRaid = true
		add("World drop / no source data")
	}
	if !alliance {
		return source{}, false
	}
	if !nonRaid {
		if raid {
			return source{raid: true, label: strings.Join(labels, "; ")}, true
		}
		return source{}, false
	}
	if pvp {
		locked = "PvP"
		add("PvP")
	}
	// The database records the profession, not where the recipe comes from: Onyxia Scale recipes need a raid's scales,
	// and the Timbermaw and Argent Dawn ones are reputation rewards.
	if hasCraft(it) {
		switch {
		case strings.HasPrefix(it.Name, "Onyxia Scale"):
			return source{}, false
		case strings.Contains(it.Name, "Timbermaw"):
			locked = "reputation"
			add("recipe: Timbermaw Hold reputation")
		case strings.Contains(it.Name, "of the Dawn"):
			locked = "reputation"
			add("recipe: Argent Dawn reputation")
		}
	}
	src := source{all: true, label: strings.Join(labels, "; ")}
	if prof := it.RequiredProfession; prof != proto.Profession_ProfessionUnknown {
		if prof != player.Profession1 && prof != player.Profession2 {
			return source{}, false
		}
		if locked == "" {
			locked = "needs " + professionName(prof)
		}
		src.label += " (requires " + professionName(prof) + ")"
	}
	if locked == "" && !farm {
		locked = "world drop"
	}
	src.open, src.reason = locked == "", locked
	return src, true
}

func hasCraft(it *proto.UIItem) bool {
	return slices.ContainsFunc(it.Sources, func(s *proto.UIItemSource) bool { return s.GetCrafted() != nil })
}

var paladinWeapons = []proto.WeaponType{proto.WeaponType_WeaponTypeAxe, proto.WeaponType_WeaponTypeMace,
	proto.WeaponType_WeaponTypeSword, proto.WeaponType_WeaponTypePolearm, proto.WeaponType_WeaponTypeShield,
	proto.WeaponType_WeaponTypeOffHand}

// Lookups classify reads beside its arguments: NPC names, the day each item was first seen (YYYY-MM-DD) and the
// -exclude ids.
var (
	npcName   = map[int32]string{}
	firstSeen = map[int32]string{}
	excluded  = map[int32]bool{}
)

func loadLookups(db *proto.UIDatabase) {
	for _, n := range db.Npcs {
		npcName[n.Id] = n.Name
	}
	data, err := os.ReadFile("assets/database/item_first_seen.json")
	must(err)
	var seen []struct {
		ID        int32 `json:"id"`
		FirstSeen int64 `json:"firstSeen"`
	}
	must(json.Unmarshal(data, &seen))
	for _, s := range seen {
		firstSeen[s.ID] = time.Unix(s.FirstSeen, 0).UTC().Format("2006-01-02")
	}
	for _, f := range strings.Split(*excludeFlag, ",") {
		var id int32
		if _, err := fmt.Sscan(strings.TrimSpace(f), &id); err == nil {
			excluded[id] = true
		}
	}
}

// The database lookups classify reads: each NPC's zone, and zone and faction names.
func sourceLookups(db *proto.UIDatabase) (npcZone map[int32]int32, zoneName, factionName map[int32]string) {
	loadLookups(db)
	npcZone, zoneName, factionName = map[int32]int32{}, map[int32]string{}, map[int32]string{}
	for _, n := range db.Npcs {
		npcZone[n.Id] = n.ZoneId
	}
	for _, z := range db.Zones {
		zoneName[z.Id] = z.Name
	}
	for _, f := range db.Factions {
		factionName[f.Id] = f.Name
	}
	return
}

// Writes every item's source as classify sees it to -sources-out, so a page can take new drop locations from a newer
// database without new sims.
func writeSources(db *proto.UIDatabase, player *proto.Player) {
	npcZone, zoneName, factionName := sourceLookups(db)
	type sourceJSON struct {
		Label       string `json:"label"`
		Raid        bool   `json:"raid,omitempty"`
		Unconfirmed bool   `json:"unconfirmed,omitempty"`
		Rank14      bool   `json:"rank14,omitempty"`
	}
	out := map[int32]sourceJSON{}
	for _, it := range db.Items {
		if src, ok := classify(it, db, player, npcZone, zoneName, factionName); ok {
			out[it.Id] = sourceJSON{Label: src.label, Raid: src.raid, Unconfirmed: src.unconfirmed, Rank14: src.rank14}
		}
	}
	data, err := json.MarshalIndent(out, "", " ")
	must(err)
	must(os.WriteFile(*sourcesOut, data, 0o644))
	log.Printf("wrote %d item sources to %s", len(out), *sourcesOut)
}

func buildCandidates(db *proto.UIDatabase, player *proto.Player) []*candidate {
	npcZone, zoneName, factionName := sourceLookups(db)
	var out []*candidate
	for _, it := range db.Items {
		if it.Phase > int32(*maxPhase) || it.Quality < proto.ItemQuality_ItemQualityUncommon {
			continue
		}
		if (reqLevel(it) < *minLevel || reqLevel(it) > 60) && !pickedIDs()[it.Id] {
			continue
		}
		if len(it.ClassAllowlist) > 0 && !slices.Contains(it.ClassAllowlist, proto.Class_ClassPaladin) {
			continue
		}
		switch it.Type {
		case proto.ItemType_ItemTypeWeapon:
			if !slices.Contains(paladinWeapons, it.WeaponType) {
				continue
			}
		case proto.ItemType_ItemTypeRanged:
			if it.RangedWeaponType != proto.RangedWeaponType_RangedWeaponTypeLibram {
				continue
			}
		case proto.ItemType_ItemTypeUnknown:
			continue
		}
		src, ok := classify(it, db, player, npcZone, zoneName, factionName)
		if !ok {
			continue
		}
		item := core.GetItemByID(it.Id)
		if item == nil {
			continue
		}
		slots := core.EligibleSlotsForItem(item)
		if len(slots) == 0 {
			continue
		}
		suffixes := it.RandomSuffixOptions
		if len(suffixes) == 0 {
			suffixes = []int32{0}
		}
		var best []*candidate
		for _, suffix := range suffixes {
			c := &candidate{id: it.Id, suffix: suffix, src: src, effect: len(it.ItemEffects) > 0, set: it.SetName,
				twoHand: it.HandType == proto.HandType_HandTypeTwoHand, slots: slots, unique: it.Unique || it.LimitCategory != 0,
				itemType: it.Type, limitCat: it.LimitCategory, limitQty: it.LimitQuantity}
			full := core.NewItem(core.ItemSpec{ID: it.Id, RandomSuffix: suffix})
			c.name = it.Name
			if suffix != 0 {
				c.name += " " + full.RandomSuffix.Name
			}
			c.ep = ep(full, slots)
			c.hit = core.ItemEquipmentBaseStats(full)[stats.HitRating]
			c.exp = core.ItemEquipmentBaseStats(full)[stats.ExpertiseRating]
			c.weaponType = it.WeaponType
			if full.SwingSpeed > 0 {
				c.weaponSpeed = full.SwingSpeed
				c.weaponDps = (full.WeaponDamageMin + full.WeaponDamageMax) / 2 / full.SwingSpeed
			}
			best = append(best, c)
		}
		// A random-suffix item keeps its three best suffixes by EP.
		slices.SortFunc(best, func(a, b *candidate) int { return cmp.Compare(b.ep, a.ep) })
		out = append(out, best[:min(3, len(best))]...)
	}
	return out
}

func reqLevel(it *proto.UIItem) int {
	if it.ReqLvl != 0 {
		return int(it.ReqLvl)
	}
	ilvl := it.Ilvl
	if so, ok := it.ScalingOptions[0]; ok && so.Ilvl != 0 {
		ilvl = so.Ilvl
	}
	if ilvl >= 60 {
		return 60
	}
	return int(max(1, ilvl-5))
}

func ep(item core.Item, slots []proto.ItemSlot) float64 {
	s := core.ItemEquipmentBaseStats(item)
	total := 0.0
	for stat, w := range epWeights {
		total += s[stat] * w
	}
	if slices.Contains(slots, proto.ItemSlot_ItemSlotMainHand) && item.SwingSpeed > 0 {
		total += (item.WeaponDamageMin + item.WeaponDamageMax) / 2 / item.SwingSpeed * mhDpsWeight
	}
	return total
}

// Keeps each slot's best items by EP, every item with an effect EP cannot see, and every set piece.
func screen(run *poolRun) {
	for slot, list := range run.bySlot {
		slices.SortFunc(list, func(a, b *candidate) int { return cmp.Compare(b.ep, a.ep) })
		var kept []*candidate
		seen := map[string]bool{}
		keep := func(c *candidate) {
			if !seen[c.key()] {
				seen[c.key()] = true
				kept = append(kept, c)
			}
		}
		top := *screenTop
		if slot == proto.ItemSlot_ItemSlotMainHand {
			top *= 2 // two-handers and one-handers
		}
		for i, c := range list {
			if i < top {
				keep(c)
			}
		}
		cutoff := 0.0
		if len(list) > 0 {
			cutoff = list[0].ep * 0.4
		}
		for _, c := range list {
			if (c.effect || c.set != "") && c.ep >= cutoff {
				keep(c)
			}
			// Trinkets and weapons are often worth their effect alone.
			if c.effect && (slot == proto.ItemSlot_ItemSlotTrinket1 || slot == proto.ItemSlot_ItemSlotTrinket2 || slot == proto.ItemSlot_ItemSlotMainHand) {
				keep(c)
			}
		}
		run.bySlot[slot] = kept
	}
}

// The hit rating a job's sim adds to its gear: its own, and with compensate whatever takes the gear to its cap.
func jobBonusHit(j job, enchants map[proto.ItemSlot]int32) float64 {
	bonusHit := j.bonusHit
	if compensate {
		bonusHit += max(0, capFor(j.g)-gearHit(j.g, enchants))
	}
	return bonusHit
}

// The request for the settings with gear g.
func request(settings *proto.IndividualSimSettings, j job, enchants map[proto.ItemSlot]int32) *proto.RaidSimRequest {
	bonusHit := jobBonusHit(j, enchants)
	raid := raidFor(settings, j.g, enchants, bonusHit)
	addBonusExp(raid, j.bonusExp)
	addBonusHaste(raid, j.bonusHaste)
	return &proto.RaidSimRequest{Raid: raid, Encounter: settings.Encounter, Type: proto.SimType_SimTypeIndividual,
		SimOptions: simOptions(j)}
}

// A final sim stops at the -target-error ±, as the UI's default does, and a tie-break sim at the job's own target, up
// to -tie-max-iterations; the quick cuts keep their iteration counts.
func simOptions(j job) *proto.SimOptions {
	opts := &proto.SimOptions{Iterations: int32(j.iters), RandomSeed: *seed}
	switch {
	case j.target > 0:
		opts.Precision = &proto.SimPrecision{TargetErrorPct: j.target, Metric: proto.PrecisionMetric_PrecisionMetricDps,
			MaxIterationMultiplier: int32(max(1, *tieMaxIters/rounds.FloorIterations))}
	case *targetError > 0 && j.iters >= *finalIters:
		opts.Precision = &proto.SimPrecision{TargetErrorPct: *targetError, Metric: proto.PrecisionMetric_PrecisionMetricDps,
			MaxIterationMultiplier: 100}
	}
	return opts
}

// The raid the individual sim sends: the player in gear g with bonusHit hit rating added, alone in the first of five
// parties, with the settings' buffs and debuffs.
func raidFor(settings *proto.IndividualSimSettings, g gear, enchants map[proto.ItemSlot]int32, bonusHit float64) *proto.Raid {
	player := goproto.Clone(settings.Player).(*proto.Player)
	player.Equipment = equipment(g, enchants)
	if bonusHit != 0 {
		bonus := make([]float64, stats.ProtoStatsLen)
		bonus[stats.HitRating] = bonusHit
		player.BonusStats = &proto.UnitStats{Stats: bonus}
	}
	orEmpty := func(m goproto.Message) goproto.Message {
		if m.ProtoReflect().IsValid() {
			return m
		}
		return m.ProtoReflect().Type().New().Interface()
	}
	raid := core.SinglePlayerRaidProto(player, orEmpty(settings.PartyBuffs).(*proto.PartyBuffs),
		orEmpty(settings.RaidBuffs).(*proto.RaidBuffs), orEmpty(settings.Debuffs).(*proto.Debuffs))
	for len(raid.Parties) < 5 {
		raid.Parties = append(raid.Parties, &proto.Party{})
	}
	return raid
}

func equipment(g gear, enchants map[proto.ItemSlot]int32) *proto.EquipmentSpec {
	eq := &proto.EquipmentSpec{Items: make([]*proto.ItemSpec, 17)}
	for i, c := range g {
		if c == nil {
			eq.Items[i] = &proto.ItemSpec{}
			continue
		}
		spec := &proto.ItemSpec{Id: c.id, RandomSuffix: c.suffix}
		if e, ok := enchants[proto.ItemSlot(i)]; ok {
			item := core.GetItemByID(c.id)
			if core.EnchantAppliesToItem(e, *item) {
				spec.Enchant = e
			}
		}
		eq.Items[i] = spec
	}
	return eq
}

type job struct {
	g        gear
	iters    int
	out      *float64
	bonusHit float64 // hit rating added to the gear
	bonusExp float64 // expertise rating added to the gear (an expertise full-impact sim); 0 for any other sim
	// haste rating added to the gear (an -enchant-values -haste-band sim); 0 for any other sim
	bonusHaste float64
	target     float64 // a tie-break sim's 95% ± in percent of the mean; 0 for the usual stop
	// Where a tie-break sim reports the iterations it ran and the ± it reached; nil for any other sim.
	done    *int32
	reached *float64
	// The settings this sim runs instead of simAll's, for a sim with other buffs (-buff-values); nil for simAll's.
	settings *proto.IndividualSimSettings
	// Where a sim that measures mana (-buff-values) puts the player's mana per second (manaRate); nil for any other.
	mana *float64
	// Where it puts the mana per second the player spends (manaUse); nil when not asked for.
	manaUse *float64
	// mana counts the consumables' mana too (manaGain, -consumable-values), not manaRate's.
	manaItems bool
	// The enchants this sim runs instead of simAll's, for a sim with other enchants (-enchant-values); nil for simAll's.
	enchants map[proto.ItemSlot]int32
}

var simCount int64
var simMu sync.Mutex

func simAll(settings *proto.IndividualSimSettings, enchants map[proto.ItemSlot]int32, jobs []job) {
	ch := make(chan job)
	var wg sync.WaitGroup
	for range runtime.NumCPU() {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range ch {
				settings, enchants := settings, enchants
				if j.settings != nil {
					settings = j.settings
				}
				if j.enchants != nil {
					enchants = j.enchants
				}
				key := cacheKey(settings, j, enchants, jobBonusHit(j, enchants))
				// A cached sim from before mana was kept runs again when this one needs its mana.
				if c, ok := cached(key); ok && (j.mana == nil || c.Mana != nil) && (j.manaUse == nil || c.ManaUse != nil) {
					*j.out = c.DPS
					if j.done != nil {
						*j.done, *j.reached = c.Iters, c.Reached
					}
					if j.mana != nil {
						*j.mana = *c.Mana
					}
					if j.manaUse != nil {
						*j.manaUse = *c.ManaUse
					}
					continue
				}
				res := core.RunRaidSim(request(settings, j, enchants))
				if res.Error != nil {
					*j.out = math.Inf(-1)
					log.Printf("sim error for %s: %s", describe(j.g), res.Error.Message)
					continue
				}
				*j.out = res.RaidMetrics.Dps.Avg
				if j.done != nil {
					*j.done, *j.reached = res.IterationsDone, res.ErrorPct
				}
				c := cachedSim{Key: key, DPS: *j.out, Iters: res.IterationsDone, Reached: res.ErrorPct}
				if j.mana != nil {
					rate := manaRate
					if j.manaItems {
						rate = manaGain
					}
					m := rate(res, settings.Encounter.Duration)
					*j.mana, c.Mana = m, &m
				}
				if j.manaUse != nil {
					u := manaUse(res, settings.Encounter.Duration)
					*j.manaUse, c.ManaUse = u, &u
				}
				storeSim(c)
				simMu.Lock()
				simCount++
				simMu.Unlock()
			}
		}()
	}
	for _, j := range jobs {
		ch <- j
	}
	close(ch)
	wg.Wait()
}

func describe(g gear) string {
	var parts []string
	for i, c := range g {
		if c != nil {
			parts = append(parts, slotNames[i]+"="+c.name)
		}
	}
	return strings.Join(parts, ", ")
}

// Whether c may go in slot beside the rest of g: a unique item once, a two-hander with an empty off hand.
func fits(g gear, slot proto.ItemSlot, c *candidate) bool {
	if c == nil {
		return true
	}
	sameCat := int32(1)
	for i, o := range g {
		if proto.ItemSlot(i) == slot || o == nil {
			continue
		}
		if o.id == c.id && (c.unique || c.itemType == proto.ItemType_ItemTypeTrinket) {
			return false
		}
		if c.limitCat != 0 && o.limitCat == c.limitCat {
			sameCat++
		}
	}
	return c.limitCat == 0 || sameCat <= max(1, c.limitQty)
}

// Whether every item in g fits beside the others: the solver fills slots apart, so its gear can break a limit.
func legal(g gear) bool {
	for i, c := range g {
		if !fits(g, proto.ItemSlot(i), c) {
			return false
		}
	}
	return true
}

// The best item for each slot, slot after slot, until a pass changes nothing; then every slot ranked once more at the
// final iterations around the best gear.
func optimize(run *poolRun, settings *proto.IndividualSimSettings, enchants map[proto.ItemSlot]int32) {
	start := time.Now()
	// Start from the preset gear where the pool holds it, else the slot's best item by EP.
	baseEq := settings.Player.Equipment.GetItems()
	var g gear
	for slot := proto.ItemSlot(0); slot < 17; slot++ {
		list := run.bySlot[slot]
		if int(slot) < len(baseEq) && baseEq[slot] != nil {
			for _, c := range list {
				if c.id == baseEq[slot].Id && (c.suffix == baseEq[slot].RandomSuffix || baseEq[slot].RandomSuffix == 0) && fits(g, slot, c) {
					g[slot] = c
					break
				}
			}
		}
		if g[slot] == nil && slot != proto.ItemSlot_ItemSlotOffHand {
			for _, c := range list {
				if fits(g, slot, c) && (slot != proto.ItemSlot_ItemSlotMainHand || c.twoHand) {
					g[slot] = c
					break
				}
			}
		}
	}
	if g[proto.ItemSlot_ItemSlotMainHand] != nil && g[proto.ItemSlot_ItemSlotMainHand].twoHand {
		g[proto.ItemSlot_ItemSlotOffHand] = nil
	}
	// Under -min-set the start gear wears the whole set, its best piece by EP per slot; the passes may shed the extra.
	if !meetsMinSet(g) {
		for slot, list := range run.bySlot {
			for _, c := range list {
				if inMinSet(c) && (!inMinSet(g[slot]) || c.ep > g[slot].ep) {
					g[slot] = c
				}
			}
		}
		if !meetsMinSet(g) {
			log.Fatalf("[%s] the pool holds only %d pieces of %s", run.name, minSetPieces(g), minSetName)
		}
	}
	compensate = true
	if capSlope == 0 {
		measureSlope(run, g)
	}
	var cur float64
	simAll(settings, enchants, []job{{g: g, iters: *iterations, out: &cur}})
	log.Printf("[%s] start %.1f DPS: %s", run.name, cur, describe(g))

	slotPasses = true
	for pass := 1; pass <= 6; pass++ {
		changed := false
		for slot := proto.ItemSlot(0); slot < 17; slot++ {
			if slot == proto.ItemSlot_ItemSlotOffHand {
				continue // ranked with the one-handers
			}
			ranks := rankSlot(run, settings, enchants, g, slot, *iterations)
			if len(ranks) == 0 {
				continue
			}
			top := ranks[0]
			if top.dps > cur+0.05 && (top.c != g[slot] || top.other != g[proto.ItemSlot_ItemSlotOffHand] && slot == proto.ItemSlot_ItemSlotMainHand) {
				log.Printf("[%s] pass %d %s: %s -> %s (%.1f -> %.1f)", run.name, pass, slotNames[slot], nameOf(g[slot]), nameOf(top.c), cur, top.dps)
				g[slot] = top.c
				if slot == proto.ItemSlot_ItemSlotMainHand {
					g[proto.ItemSlot_ItemSlotOffHand] = top.other
				}
				cur = top.dps
				changed = true
			}
		}
		if trySets(run, settings, enchants, &g, &cur) {
			changed = true
		}
		if !changed {
			break
		}
	}
	slotPasses = false

	// The search above ran with hit topped up to the cap, so no item won for the hit it carries.
	refineInto(run, g, start)
}

// Each slot's options valued around g, the solver's gear that meets the cap, and real sims (no bonus hit) decide; the
// result becomes the run's best gear and rankings.
func refineInto(run *poolRun, g gear, start time.Time) {
	enchants := run.enchants
	best, bestDps, res := refine(run, g)
	run.rankings, run.res = res.slots, res
	run.best, run.bestDps = best, bestDps
	run.bestHit = gearHit(best, enchants)
	log.Printf("[%s] best %.1f DPS (hit %.0f, cap %.0f) after %s: %s", run.name, bestDps, run.bestHit, capFor(best), time.Since(start).Round(time.Second), describe(best))
}

func nameOf(c *candidate) string {
	if c == nil {
		return "(empty)"
	}
	return c.name
}

// Every candidate for slot simmed in g, best first. A one-hander is simmed with the slot's best off-hand.
func rankSlot(run *poolRun, settings *proto.IndividualSimSettings, enchants map[proto.ItemSlot]int32, g gear, slot proto.ItemSlot, iters int) []ranked {
	list := run.bySlot[slot]
	var offHand *candidate
	if slot == proto.ItemSlot_ItemSlotMainHand {
		offHand = bestOffHand(run, settings, enchants, g, min(iters, *iterations))
	}
	results := make([]ranked, 0, len(list))
	var jobs []job
	for _, c := range list {
		if !fits(g, slot, c) {
			continue
		}
		if slot == proto.ItemSlot_ItemSlotMainHand && !c.twoHand && offHand == nil {
			continue
		}
		if gg := g; slotPasses {
			if gg[slot] = c; !meetsMinSet(gg) {
				continue
			}
		}
		results = append(results, ranked{c: c})
	}
	for i := range results {
		gg := g
		gg[slot] = results[i].c
		if slot == proto.ItemSlot_ItemSlotMainHand {
			if results[i].c.twoHand {
				gg[proto.ItemSlot_ItemSlotOffHand] = nil
			} else {
				gg[proto.ItemSlot_ItemSlotOffHand] = offHand
				results[i].other = offHand
			}
		}
		jobs = append(jobs, job{g: gg, iters: iters, out: &results[i].dps})
	}
	// Every candidate runs a short sim; the best few, and the item worn now, run the full one.
	if iters > *quickIters && len(results) > *keepQuick {
		for i := range jobs {
			jobs[i].iters = *quickIters
		}
		simAll(settings, enchants, jobs)
		sort.SliceStable(results, func(a, b int) bool { return results[a].dps > results[b].dps })
		kept := append([]ranked(nil), results[:*keepQuick]...)
		// The three best items carrying 1% hit or more stay too: one may be the cheapest way to the hit cap.
		hitKept := 0
		// Under -min-set the set's pieces stay as well, so the solver can move the set between slots.
		for _, r := range results[*keepQuick:] {
			if r.c == g[slot] || r.c.hit >= 10 && hitKept < 3 {
				if r.c != g[slot] {
					hitKept++
				}
				kept = append(kept, r)
			} else if minSetCount > 0 && inMinSet(r.c) {
				kept = append(kept, r)
			}
		}
		results = kept
		jobs = jobs[:0]
		for i := range results {
			gg := g
			gg[slot] = results[i].c
			if slot == proto.ItemSlot_ItemSlotMainHand {
				gg[proto.ItemSlot_ItemSlotOffHand] = results[i].other
			}
			jobs = append(jobs, job{g: gg, iters: iters, out: &results[i].dps})
		}
	}
	simAll(settings, enchants, jobs)
	sort.SliceStable(results, func(a, b int) bool { return results[a].dps > results[b].dps })
	return results
}

// The best off-hand beside the best one-hander by EP, or nil when the pool holds neither.
func bestOffHand(run *poolRun, settings *proto.IndividualSimSettings, enchants map[proto.ItemSlot]int32, g gear, iters int) *candidate {
	var oneHand *candidate
	if mh := g[proto.ItemSlot_ItemSlotMainHand]; mh != nil && !mh.twoHand {
		oneHand = mh
	}
	if oneHand == nil {
		for _, c := range run.bySlot[proto.ItemSlot_ItemSlotMainHand] {
			if !c.twoHand {
				oneHand = c
				break
			}
		}
	}
	if oneHand == nil {
		return nil
	}
	var list []ranked
	for _, c := range run.bySlot[proto.ItemSlot_ItemSlotOffHand] {
		if c.id != oneHand.id || !c.unique {
			list = append(list, ranked{c: c})
		}
	}
	var jobs []job
	for i := range list {
		gg := g
		gg[proto.ItemSlot_ItemSlotMainHand] = oneHand
		gg[proto.ItemSlot_ItemSlotOffHand] = list[i].c
		jobs = append(jobs, job{g: gg, iters: iters, out: &list[i].dps})
	}
	simAll(settings, enchants, jobs)
	sort.SliceStable(list, func(a, b int) bool { return list[a].dps > list[b].dps })
	if len(list) == 0 {
		return nil
	}
	return list[0].c
}

// Tries each item set the pool holds two or more pieces of, worn whole (its best piece by EP per slot); keeps one that
// beats the current gear.
func trySets(run *poolRun, settings *proto.IndividualSimSettings, enchants map[proto.ItemSlot]int32, g *gear, cur *float64) bool {
	sets := map[string]map[proto.ItemSlot]*candidate{}
	for slot, list := range run.bySlot {
		for _, c := range list {
			if c.set == "" {
				continue
			}
			if sets[c.set] == nil {
				sets[c.set] = map[proto.ItemSlot]*candidate{}
			}
			if prev := sets[c.set][slot]; prev == nil || c.ep > prev.ep {
				sets[c.set][slot] = c
			}
		}
	}
	type trial struct {
		name string
		g    gear
		dps  float64
	}
	var trials []*trial
	for name, pieces := range sets {
		// A ring or trinket set piece sits in the first of its two slots only.
		delete(pieces, proto.ItemSlot_ItemSlotFinger2)
		delete(pieces, proto.ItemSlot_ItemSlotTrinket2)
		if len(pieces) < 2 {
			continue
		}
		gg := *g
		already := 0
		for slot, c := range pieces {
			if gg[slot] == c {
				already++
			}
			gg[slot] = c
			if slot == proto.ItemSlot_ItemSlotMainHand && c.twoHand {
				gg[proto.ItemSlot_ItemSlotOffHand] = nil
			}
		}
		if already == len(pieces) || !meetsMinSet(gg) {
			continue
		}
		trials = append(trials, &trial{name: name, g: gg})
	}
	var jobs []job
	for _, t := range trials {
		jobs = append(jobs, job{g: t.g, iters: *iterations, out: &t.dps})
	}
	simAll(settings, enchants, jobs)
	var best *trial
	for _, t := range trials {
		if t.dps > *cur+0.05 && (best == nil || t.dps > best.dps) {
			best = t
		}
	}
	if best == nil {
		return false
	}
	log.Printf("[%s] set %s: %.1f -> %.1f", run.name, best.name, *cur, best.dps)
	*g, *cur = best.g, best.dps
	return true
}

func writeGear(run *poolRun, enchants map[proto.ItemSlot]int32) {
	eq := equipment(run.best, enchants)
	data, err := protojson.MarshalOptions{Multiline: true}.Marshal(eq)
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(*outDir, run.name+".gear.json"), data, 0o644); err != nil {
		log.Fatal(err)
	}
}

type reportRow struct {
	Rank   int      `json:"rank"`
	Item   string   `json:"item"`
	ID     int32    `json:"id"`
	Suffix int32    `json:"suffix,omitempty"`
	With   string   `json:"with,omitempty"`
	DPS    float64  `json:"dps"`
	Delta  float64  `json:"delta"`
	Hit    float64  `json:"hit"`
	Swaps  []string `json:"swaps,omitempty"`
	Set    string   `json:"set,omitempty"` // for a set piece, the pieces worn and the bonuses active
	Slot   string   `json:"slot,omitempty"`
	Source string   `json:"source"`
	Locked string   `json:"locked,omitempty"`
}

// A pool's notes beside its rankings: the cutoff, each slot's empty-slot DPS, the slots where nothing beats empty,
// and the items that carry hit, all slots pooled.
type poolExtras struct {
	Cutoff   float64            `json:"cutoff"`
	Empty    map[string]float64 `json:"empty"`
	Notes    map[string]string  `json:"notes"`
	HitItems []reportRow        `json:"hit_items"`
}

func toRow(rank int, r ranked) reportRow {
	with := ""
	if r.other != nil {
		with = r.other.name
	}
	return reportRow{Rank: rank, Item: r.c.name, ID: r.c.id, Suffix: r.c.suffix, With: with, DPS: r.dps, Delta: -r.loss,
		Hit: r.hit, Swaps: r.swaps, Set: r.setNote, Slot: rankName(r.key), Source: r.c.src.label, Locked: r.c.src.reason}
}

// The name the rankings use for a slot: rings and trinkets are ranked per item, across both of their slots.
func rankName(slot proto.ItemSlot) string {
	switch slot {
	case proto.ItemSlot_ItemSlotFinger1:
		return "rings"
	case proto.ItemSlot_ItemSlotTrinket1:
		return "trinkets"
	}
	return slotNames[slot]
}

// The build the report names: -build, or the -build-file's name alone, since its path is local.
func buildLabel() string {
	if *buildFile != "" {
		return filepath.Base(*buildFile)
	}
	return *buildName
}

func writeReport(runs []*poolRun, settings *proto.IndividualSimSettings) {
	var b strings.Builder
	fmt.Fprintf(&b, "# Pre-raid gear: %s, build %s, APL %s\n\n", *specDir, buildLabel(), *aplName)
	fmt.Fprintf(&b, "Phase <= %d, required level %d-60, Alliance (%s). Search at %d iterations, ranking at %d, seed %d; %d sims.\n\n",
		*maxPhase, *minLevel, settings.Player.Race, *iterations, *finalIters, *seed, simCount)
	fmt.Fprintf(&b, "Each gear set's hit cap comes from the sim's character sheet (%.0f hit rating per 1%%); below it, hit is worth %.2f DPS per rating. "+
		"A row's loss is the DPS lost with that item worn and the hit cap met by the other slots as cheaply as they can.\n\n", core.HitRatingPerHitPercent, capSlope)
	fmt.Fprintf(&b, "Encounter: %d target(s), %.0f s. ", len(settings.GetEncounter().GetTargets()), settings.GetEncounter().GetDuration())
	fmt.Fprintf(&b, "Target: level %d, mob type %s. Each slot lists the items that beat leaving it empty by more than %.1f DPS, "+
		"every one within %.0f%% of the best gear's DPS, and never fewer than %d.\n\n",
		settings.GetEncounter().GetTargets()[0].GetLevel(), *mobTypeFlag, noiseDPS, cutoffShare*100, minListed)
	all := map[string]map[string][]reportRow{}
	extras := map[string]poolExtras{}
	for _, run := range runs {
		setCapBasis(run.settings, run.enchants)
		fmt.Fprintf(&b, "## %s (`%s`): %.1f DPS, gear hit %.0f of %.0f\n\n", run.title, run.name, run.bestDps, run.bestHit, capFor(run.best))
		fmt.Fprintf(&b, "| Slot | Best | Source |\n|---|---|---|\n")
		for i, c := range run.best {
			if c != nil {
				fmt.Fprintf(&b, "| %s | %s (%d) | %s |\n", slotNames[i], c.name, c.id, c.src.label)
			}
		}
		fmt.Fprintf(&b, "\nList cutoff: %.1f DPS below the best gear.\n\n", run.res.cutoff)
		all[run.name] = map[string][]reportRow{}
		ex := poolExtras{Cutoff: run.res.cutoff, Empty: map[string]float64{}, Notes: map[string]string{}}
		for slot := proto.ItemSlot(0); slot < 17; slot++ {
			if d, ok := run.res.empty[slot]; ok {
				ex.Empty[rankName(slot)] = d
			}
			if note, ok := run.res.notes[slot]; ok {
				ex.Notes[rankName(slot)] = note
				fmt.Fprintf(&b, "### %s\n\n%s\n\n", rankName(slot), note)
				continue
			}
			ranks := run.rankings[slot]
			if len(ranks) == 0 {
				continue
			}
			fmt.Fprintf(&b, "### %s\n\n| # | Item | ID | Hit | DPS | Loss | Set | Also changes | Source |\n|---|---|---|---|---|---|---|---|---|\n", rankName(slot))
			var rows []reportRow
			for i, r := range ranks {
				row := toRow(i+1, r)
				rows = append(rows, row)
				name := r.c.name
				if row.With != "" {
					name += " + " + row.With
				}
				fmt.Fprintf(&b, "| %d | %s | %d | %.0f | %.1f | %.1f | %s | %s | %s |\n", i+1, name, r.c.id, r.hit, row.DPS, r.loss,
					r.setNote, strings.Join(r.swaps, "; "), r.c.src.label)
			}
			all[run.name][rankName(slot)] = rows
			b.WriteString("\n")
		}
		fmt.Fprintf(&b, "### Hit items, all slots\n\n| # | Item | Slot | Hit | DPS | Loss | Source |\n|---|---|---|---|---|---|---|\n")
		for i, r := range run.res.hitItems {
			row := toRow(i+1, r)
			ex.HitItems = append(ex.HitItems, row)
			fmt.Fprintf(&b, "| %d | %s | %s | %.0f | %.1f | %.1f | %s |\n", i+1, r.c.name, row.Slot, r.hit, row.DPS, r.loss, r.c.src.label)
		}
		b.WriteString("\n")
		extras[run.name] = ex
	}
	if err := os.WriteFile(filepath.Join(*outDir, "report.md"), []byte(b.String()), 0o644); err != nil {
		log.Fatal(err)
	}
	for name, v := range map[string]any{"rankings.json": all, "extras.json": extras} {
		data, _ := json.MarshalIndent(v, "", "  ")
		if err := os.WriteFile(filepath.Join(*outDir, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	log.Printf("wrote %s", *outDir)
}

// The gear in the -hit-curve file simmed with bonus hit rating added and taken away, beside the hit its items give.
func hitCurve(settings *proto.IndividualSimSettings) {
	data, err := os.ReadFile(*curveGear)
	if err != nil {
		log.Fatal(err)
	}
	eq := &proto.EquipmentSpec{}
	if err := protojson.Unmarshal(data, eq); err != nil {
		log.Fatal(err)
	}
	settings.Player.Equipment = eq
	enchants := baselineEnchants(eq)
	var g gear
	gearHit := 0.0
	for i, it := range eq.GetItems() {
		if it == nil || it.Id == 0 {
			continue
		}
		g[i] = &candidate{id: it.Id, suffix: it.RandomSuffix, name: fmt.Sprint(it.Id)}
		item := core.NewItem(core.ItemSpec{ID: it.Id, RandomSuffix: it.RandomSuffix, Enchant: it.Enchant})
		gearHit += core.ItemEquipmentBaseStats(item)[stats.HitRating] + core.ItemEquipmentEnchantStats(item)[stats.HitRating]
	}
	fmt.Printf("hit rating from gear and enchants: %.0f (%.1f%%); the character sheet's cap: %.1f\n", gearHit, gearHit/10, capFor(g))
	if *capOnly {
		return
	}
	offsets := []float64{-40, -30, -20, -10, 0, 10, 20, 30, 40, 60}
	dps := make([]float64, len(offsets))
	for i, off := range offsets {
		s := goproto.Clone(settings).(*proto.IndividualSimSettings)
		bonus := make([]float64, stats.ProtoStatsLen)
		bonus[stats.HitRating] = off
		s.Player.BonusStats = &proto.UnitStats{Stats: bonus}
		simAll(s, enchants, []job{{g: g, iters: *finalIters, out: &dps[i]}})
	}
	for i, off := range offsets {
		step := ""
		if i > 0 {
			step = fmt.Sprintf("  %+.1f DPS per 1%% hit", (dps[i]-dps[i-1])/(off-offsets[i-1])*10)
		}
		fmt.Printf("bonus hit %+4.0f (gear total %4.1f%%): %.1f DPS%s\n", off, (gearHit+off)/10, dps[i], step)
	}
}

// Points capFor at a pool's settings and enchants, which consumables with hit would move.
func setCapBasis(settings *proto.IndividualSimSettings, enchants map[proto.ItemSlot]int32) {
	capMu.Lock()
	defer capMu.Unlock()
	capSettings, capEnchants, capCache = settings, enchants, map[string]float64{}
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

// A gear file (EquipmentSpec JSON) as gear and its enchants by slot.
func loadGear(path string) (gear, map[proto.ItemSlot]int32) {
	data, err := os.ReadFile(path)
	must(err)
	eq := &proto.EquipmentSpec{}
	must(protojson.Unmarshal(data, eq))
	var g gear
	enchants := map[proto.ItemSlot]int32{}
	for i, it := range eq.Items {
		if it == nil || it.Id == 0 {
			continue
		}
		item := core.GetItemByID(it.Id)
		g[i] = &candidate{id: it.Id, suffix: it.RandomSuffix, name: item.Name}
		if it.Enchant != 0 {
			enchants[proto.ItemSlot(i)] = it.Enchant
		}
	}
	return g, enchants
}

// The run's <pool>.gear.json in dir, each item as the pool's own candidate; an item the pool lacks stops the run.
func pooledGear(run *poolRun, dir string) gear {
	g, _ := loadGear(filepath.Join(dir, run.name+".gear.json"))
	for i, c := range g {
		if c == nil {
			continue
		}
		found := false
		for _, list := range run.bySlot {
			for _, pc := range list {
				if pc.id == c.id && pc.suffix == c.suffix {
					g[i], found = pc, true
				}
			}
		}
		if !found {
			log.Fatalf("%s is not in the %s pool", c.name, run.name)
		}
	}
	return g
}
