//go:build with_db

package main

import (
	"log"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	"github.com/wowsims/forever/sim/core/stats"
)

// The expertise rating 5% of expertise takes: an expertise full-impact base sits this far under the expertise cap, so
// neither the item's expertise nor the best gear's own piece's reaches it.
const fullImpactExpGap = 5 * core.ExpertiseRatingPerExpertisePercent

// The expertise rating of the gear's items and enchants.
func gearExp(g gear, enchants map[proto.ItemSlot]int32) float64 {
	total := 0.0
	for _, it := range equipment(g, enchants).Items {
		if it == nil || it.Id == 0 {
			continue
		}
		item := core.NewItem(core.ItemSpec{ID: it.Id, RandomSuffix: it.RandomSuffix, Enchant: it.Enchant})
		total += core.ItemEquipmentBaseStats(item)[stats.ExpertiseRating] + core.ItemEquipmentEnchantStats(item)[stats.ExpertiseRating]
	}
	return total
}

// The gear expertise rating at which the main hand's melee attacks stop being dodged (and parried, from the front), from
// the sim's own character sheet: the sheet's remaining dodge and parry (MeleeCritCapInfo.remaining_expertise) with the
// gear's own expertise taken away, in rating. Expertise from talents, buffs and consumables and the target's level all
// reach it.
func expCapFor(g gear) float64 {
	raid := raidFor(capSettings, g, capEnchants, 0)
	addBonusExp(raid, -gearExp(g, capEnchants))
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: raid, Encounter: capSettings.Encounter})
	info := res.GetRaidStats().GetParties()[0].GetPlayers()[0].GetMeleeCritCap()
	if info == nil {
		log.Fatalf("the character sheet has no melee table for %s", describe(g))
	}
	return info.RemainingExpertise * core.ExpertiseRatingPerExpertisePercent
}

// Adds exp expertise rating to the raid's player's bonus stats.
func addBonusExp(raid *proto.Raid, exp float64) { addBonusRating(raid, stats.ExpertiseRating, exp) }

// Adds haste haste rating to the raid's player's bonus stats (-haste-band).
func addBonusHaste(raid *proto.Raid, haste float64) { addBonusRating(raid, stats.HasteRating, haste) }

func addBonusRating(raid *proto.Raid, stat stats.Stat, v float64) {
	if v == 0 {
		return
	}
	player := raid.Parties[0].Players[0]
	if player.BonusStats == nil {
		player.BonusStats = &proto.UnitStats{}
	}
	for len(player.BonusStats.Stats) < stats.ProtoStatsLen {
		player.BonusStats.Stats = append(player.BonusStats.Stats, 0)
	}
	player.BonusStats.Stats[stat] += v
}
