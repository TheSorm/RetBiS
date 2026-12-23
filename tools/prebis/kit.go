//go:build with_db

package main

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/wowsims/forever/sim/core/proto"
	goproto "google.golang.org/protobuf/proto"
)

// -kit-values: the -swap-from gear with each of the three groups the value pages measure (raid buffs, consumables,
// enchants) on or off, all 8 ways. The site splits the full DPS and mana gain into the gear and each group's share out
// of these (page/data/kit.js), the box at the top of the Raid Buffs, Consumables and Enchants pages (user, 2026-12-22).
// "Off" is what each page's own none is: no raid buffs, debuffs, party or individual buffs (the rotation still casts its
// own Judgement of the Crusader), no consumables, no enchants. Mana is manaGain's, consumables' own mana included.

type kitCombo struct {
	Buffs       bool    `json:"raid_buffs"`
	Consumables bool    `json:"consumables"`
	Enchants    bool    `json:"enchants"`
	DPS         float64 `json:"dps"`
	ManaGain    float64 `json:"mana_gain_per_s"`
	ErrorPct    float64 `json:"error_pct"`
}

func kitValues(base *proto.IndividualSimSettings) {
	pool := strings.Split(*poolsFlag, ",")[0]
	g, gearEnch := loadGear(filepath.Join(*swapFrom, pool+".gear.json"))
	log.Printf("[%s] kit values in %s", pool, describe(g))
	combos := make([]kitCombo, 8)
	sims := make([]buffSim, 8)
	var jobs []job
	for m := range 8 {
		c := kitCombo{Buffs: m&1 != 0, Consumables: m&2 != 0, Enchants: m&4 != 0}
		s := goproto.Clone(base).(*proto.IndividualSimSettings)
		if !c.Buffs {
			s.RaidBuffs, s.PartyBuffs, s.Debuffs, s.Player.Buffs = &proto.RaidBuffs{}, &proto.PartyBuffs{}, &proto.Debuffs{}, &proto.IndividualBuffs{}
		}
		if !c.Consumables {
			s.Player.Consumables = &proto.ConsumesSpec{}
		}
		ench := map[proto.ItemSlot]int32{}
		if c.Enchants {
			ench = gearEnch
		}
		combos[m] = c
		out := &sims[m]
		j := job{g: g, iters: *finalIters, out: &out.dps, done: &out.iters, reached: &out.reached, settings: s, enchants: ench,
			mana: &out.mana, manaItems: true}
		if m == 7 {
			j.manaUse = &out.use
		}
		jobs = append(jobs, j)
	}
	simAll(base, gearEnch, jobs)
	for m := range combos {
		combos[m].DPS, combos[m].ManaGain, combos[m].ErrorPct = sims[m].dps, sims[m].mana, sims[m].reached
	}
	out := struct {
		HowToRead   string     `json:"how_to_read"`
		Gear        string     `json:"gear"`
		ManaUse     float64    `json:"full_mana_use_per_s"`
		TargetError float64    `json:"target_error_pct"`
		Combos      []kitCombo `json:"combos"`
	}{
		HowToRead: "The gear with raid buffs, consumables and enchants each on or off, all 8 ways. Off is each value page's none: no raid buffs or " +
			"debuffs, no consumables, no enchants. mana_gain_per_s counts every source, consumables' own mana included; full_mana_use_per_s is " +
			"the mana spent per second with all three on.",
		Gear: describe(g), ManaUse: sims[7].use, TargetError: *targetError, Combos: combos,
	}
	data, err := json.MarshalIndent(out, "", "\t")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, pool+".kit.json"), data, 0o644))
	for _, c := range combos {
		log.Printf("[%s] buffs %-5v consumables %-5v enchants %-5v %.1f DPS, %.1f mana/s", pool, c.Buffs, c.Consumables, c.Enchants, c.DPS, c.ManaGain)
	}
	log.Printf("wrote %s", filepath.ToSlash(filepath.Join(*outDir, pool+".kit.json")))
}
