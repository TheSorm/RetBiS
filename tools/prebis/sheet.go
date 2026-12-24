//go:build with_db

package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/wowsims/forever/sim/core"
	"github.com/wowsims/forever/sim/core/proto"
	goproto "google.golang.org/protobuf/proto"
)

// -sheet: the -swap-from gear's character sheet and a WoWSims link to it, for the middle box of a site's gear sheet
// (user, 2026-12-22). Runs no sim. The stats are the sim's final stats (gear, talents, raid buffs and consumables), in
// the groups, rows and order the Retribution sim's Character Stats panel shows them (checked against the live sim with
// this link, 2026-12-22). The link opens the Retribution sim with the gear, the build's buffs, consumables and
// encounter, and the rotation the runs sim. It carries the real gear's hit, without the hit the search adds to reach
// the cap.

const simURL = "https://www.wowsims.com/forever/paladin/retribution/"

type sheetStat struct {
	Group   string  `json:"group"`
	Name    string  `json:"name"`
	Value   float64 `json:"value"`
	Percent bool    `json:"percent,omitempty"`
	// What a school's own spell damage adds to Spell Damage: the sim shows "521 (+40)".
	School float64 `json:"school,omitempty"`
}

type sheetOut struct {
	Stats []sheetStat `json:"stats"`
	// The gear's own hit rating and the rating at which the main hand stops missing, as the reports give them.
	GearHit float64 `json:"gear_hit"`
	HitCap  float64 `json:"hit_cap"`
	// The gear's own expertise rating and the rating at which the main hand stops being dodged (expCapFor).
	GearExp float64 `json:"gear_exp"`
	ExpCap  float64 `json:"exp_cap"`
	Link    string  `json:"link"`
}

type sheetRow struct {
	group, name string
	stat        proto.Stat
	pseudo      proto.PseudoStat // a percent; the row reads this when stat is -1
	school      proto.Stat       // a school's spell damage, added to stat's value; -1 for none
}

func statRow(group, name string, s proto.Stat) sheetRow { return sheetRow{group, name, s, 0, -1} }
func pctRow(group, name string, p proto.PseudoStat) sheetRow {
	return sheetRow{group, name, -1, p, -1}
}

var sheetRows = []sheetRow{
	statRow("Stats", "Health", proto.Stat_StatHealth),
	statRow("Stats", "Mana", proto.Stat_StatMana),
	statRow("Attributes", "Strength", proto.Stat_StatStrength),
	statRow("Attributes", "Agility", proto.Stat_StatAgility),
	statRow("Attributes", "Stamina", proto.Stat_StatStamina),
	statRow("Attributes", "Intellect", proto.Stat_StatIntellect),
	statRow("Attributes", "Spirit", proto.Stat_StatSpirit),
	statRow("Physical", "Attack Power", proto.Stat_StatAttackPower),
	pctRow("Physical", "Melee Hit", proto.PseudoStat_PseudoStatMeleeHitPercent),
	pctRow("Physical", "Melee Crit", proto.PseudoStat_PseudoStatMeleeCritPercent),
	pctRow("Physical", "Melee Haste", proto.PseudoStat_PseudoStatMeleeHastePercent),
	pctRow("Physical", "Expertise", proto.PseudoStat_PseudoStatExpertisePercent),
	statRow("Spell", "Spell Damage", proto.Stat_StatSpellDamage),
	{"Spell", "Holy Spell Damage", proto.Stat_StatSpellDamage, 0, proto.Stat_StatHolyDamage},
	pctRow("Spell", "Spell Hit", proto.PseudoStat_PseudoStatSpellHitPercent),
	pctRow("Spell", "Spell Hit Holy", proto.PseudoStat_PseudoStatSchoolHitPercentHoly),
	pctRow("Spell", "Spell Crit", proto.PseudoStat_PseudoStatSpellCritPercent),
	pctRow("Spell", "Spell Haste", proto.PseudoStat_PseudoStatSpellHastePercent),
	statRow("Spell", "Spell Piercing", proto.Stat_StatSpellPiercing),
	statRow("Spell", "MP5", proto.Stat_StatMP5),
}

func sheetValues(base *proto.IndividualSimSettings) {
	pool := strings.Split(*poolsFlag, ",")[0]
	path := filepath.Join(*swapFrom, pool+".gear.json")
	g, enchants := loadGear(path)
	log.Printf("[%s] sheet of %s", pool, describe(g))

	settings := goproto.Clone(base).(*proto.IndividualSimSettings)
	settings.Player.Equipment = equipment(g, enchants)
	settings.ApiVersion = core.GetCurrentProtoVersion()
	res := core.ComputeStats(&proto.ComputeStatsRequest{Raid: raidFor(settings, g, enchants, 0), Encounter: settings.Encounter})
	final := res.RaidStats.Parties[0].Players[0].FinalStats

	out := sheetOut{GearHit: gearHit(g, enchants), HitCap: capFor(g), GearExp: gearExp(g, enchants), ExpCap: expCapFor(g)}
	for _, r := range sheetRows {
		s := sheetStat{Group: r.group, Name: r.name}
		if r.stat < 0 {
			s.Value, s.Percent = final.PseudoStats[r.pseudo], true
		} else {
			s.Value = final.Stats[r.stat]
		}
		if r.school >= 0 {
			s.School = final.Stats[r.school]
			s.Value += s.School
		}
		out.Stats = append(out.Stats, s)
	}

	// A link's hash is the settings' binary form, zlib deflated, then standard base64 (encodeLinkHash in the UI's
	// sim_links.ts).
	bin, err := goproto.Marshal(settings)
	must(err)
	var buf bytes.Buffer
	w := zlib.NewWriter(&buf)
	_, err = w.Write(bin)
	must(err)
	must(w.Close())
	out.Link = simURL + "#" + base64.StdEncoding.EncodeToString(buf.Bytes())

	data, err := json.MarshalIndent(out, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(*outDir, pool+".sheet.json"), data, 0o644))
	log.Printf("[%s] wrote %s.sheet.json", pool, pool)
}
