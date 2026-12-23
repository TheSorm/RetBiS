//go:build with_db

package main

import (
	"fmt"
	"log"
	"math"
	"slices"
	"strings"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

// What the value steps share (-buff-values, -consumable-values, -enchant-values, -kit-values): a value sim's result,
// the mana a sim's player spends and gains, the sheet stats a row changes, and the gain's text.

type buffSim struct {
	dps     float64
	iters   int32
	reached float64
	mana    float64 // mana per second (manaRate), in a mana slot's sims
	use     float64 // mana spent per second (manaUse), in the build's buffs' sim
}

// The mana per second a sim's player spent: every mana cost its spells paid.
func manaUse(res *proto.RaidSimResult, duration float64) float64 {
	var sum float64
	for _, r := range res.RaidMetrics.Parties[0].Players[0].Resources {
		if r.Type == proto.ResourceType_ResourceTypeMana && r.Gain < 0 {
			sum -= r.Gain
		}
	}
	return sum / float64(res.IterationsDone) / duration
}

// The mana per second a sim's player gained from spells and regeneration, its consumables (items) left out, so a buff
// is measured by the mana it gives, not by the potions and runes it saves.
func manaRate(res *proto.RaidSimResult, duration float64) float64 {
	var sum float64
	for _, r := range res.RaidMetrics.Parties[0].Players[0].Resources {
		if r.Type == proto.ResourceType_ResourceTypeMana && r.Gain > 0 && r.Id.GetItemId() == 0 {
			sum += r.Gain
		}
	}
	return sum / float64(res.IterationsDone) / duration
}

// The player's sheet stats under settings s: stats then pseudo-stats.
func sheetStats(s *proto.IndividualSimSettings, g gear, enchants map[proto.ItemSlot]int32) []float64 {
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: raidFor(s, g, enchants, 0), Encounter: s.Encounter, SkipRotation: true})
	if res.ErrorResult != "" {
		log.Fatalf("compute stats: %s", res.ErrorResult)
	}
	fs := res.RaidStats.Parties[0].Players[0].FinalStats
	return append(slices.Clone(fs.Stats), fs.PseudoStats...)
}

func nonZero(d []float64) bool {
	for _, x := range d {
		if math.Abs(x) > 1e-9 {
			return true
		}
	}
	return false
}

func fmtGain(v, eb float64) string {
	if math.Abs(v) <= eb {
		return "~0.0"
	}
	return fmt.Sprintf("%+.1f", v)
}

func orNone(list []string) string {
	if len(list) == 0 {
		return "nothing"
	}
	return strings.Join(list, ", ")
}

// The stats that add no damage and no mana: survival, avoidance, block, resistances and healing. Indices into a sheet
// array: the stats, then the pseudo-stats after them.
var defensiveIdx = func() map[int]bool {
	m := map[int]bool{}
	for _, s := range []stats.Stat{stats.Stamina, stats.HealingPower, stats.DefenseRating, stats.BlockRating, stats.BlockValue,
		stats.DodgeRating, stats.ParryRating, stats.Armor, stats.BonusArmor, stats.Health, stats.ArcaneResistance,
		stats.FireResistance, stats.FrostResistance, stats.NatureResistance, stats.ShadowResistance, stats.ArmorNoMods, stats.HP5} {
		m[int(s)] = true
	}
	for _, p := range []proto.PseudoStat{proto.PseudoStat_PseudoStatBlockValueMultiplier, proto.PseudoStat_PseudoStatDodgePercent,
		proto.PseudoStat_PseudoStatParryPercent, proto.PseudoStat_PseudoStatBlockPercent, proto.PseudoStat_PseudoStatBlockValuePerStrength} {
		m[stats.ProtoStatsLen+int(p)] = true
	}
	return m
}()

// Whether d changes any stat, and whether it changes one that is not defensive.
func statKinds(d []float64) (changes, offensive bool) {
	for i, x := range d {
		if math.Abs(x) < 1e-9 {
			continue
		}
		changes = true
		if !defensiveIdx[i] {
			offensive = true
		}
	}
	return
}

// The mana per second a sim's player gained from every source: spells, regeneration and its consumables.
func manaGain(res *proto.RaidSimResult, duration float64) float64 {
	var sum float64
	for _, r := range res.RaidMetrics.Parties[0].Players[0].Resources {
		if r.Type == proto.ResourceType_ResourceTypeMana && r.Gain > 0 {
			sum += r.Gain
		}
	}
	return sum / float64(res.IterationsDone) / duration
}

func cmpF(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
