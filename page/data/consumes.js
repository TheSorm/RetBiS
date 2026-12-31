// A page's consumable values (prebis -consumable-values, runs/<run>/<pool>.consumes.json) in the shape the raid buff
// values take (data/buffs.js), so the site draws both the same way:
//   ref, none   DPS with the build's consumables and with none at all
//   use, gain   the mana per second the rotation spends, and gains from every source, consumables included, with the
//               build's consumables; noneGain the mana it gains with none
//   te, tie     each sim's ± and the tie break's, in percent of DPS
//   gear        the gear the consumables were simmed in
//   slots       one per consumable slot: n its name, t how long its buff lasts (page/slot_times.json), none its DPS with the slot cleared, tb whether it was tie broken,
//               mana whether its consumables give mana, ob whether it has its own baseline (the mana potions, so not
//               summed with the default consumables), sn a note on how it was simmed, and b its consumables (a raid buff
//               that overwrites the slot's stat among them), each { n name, id item id, wh Wowhead
//               path (item=…), g gain over none, d DPS, tb tie broken, ne no effect, k in the build's consumables, m mana
//               per second over none (mana slots), tags its profession and world event, cv which of its stats the
//               build already gives and by what ("Strength covered by Juju Power"), bs how a raid consumable was
//               simmed (its raid, the gear under the hit or expertise cap), oa the only creature type it works against, whose
//               g is against that type (the slaying potions, Holy Water; user, 2026-12-30), note a hand-written note
//               (page/consumable_notes.json) }
//   left        the consumables left out, each "name (id): why"
const fs = require("fs");
const path = require("path");
const { r2 } = require("./game");
const runs = require("./runs");
const { readNotes, readSlotTimes } = require("./notes");

// How a slot was simmed, when not like the rest: with the raid buff and the default consumables of other slots that
// overwrite its stat off, or the mana potions' own baseline.
const slotNote = s => {
  const off = [s.raid_buff_off, ...(s.also_off || [])].filter(Boolean);
  if (off.length) return `${off.join(" and ")} ${off.length > 1 ? "are" : "is"} off in this slot's sims, so each consumable is measured against ${off.length > 1 ? "them" : "it"}.`;
  return s.other_baseline ? "No offensive potion in this slot's sims, and each mana potion is drunk on cooldown; its mana counts in full, over the cap too." : "";
};

// Every consumable name any consumable run wrote: a note's name must be one of them, and a page shows the notes of its own.
const allConsumableNames = () => new Set(fs.readdirSync(runs.DIR, { recursive: true }).filter(f => f.endsWith(".consumes.json"))
  .flatMap(f => JSON.parse(fs.readFileSync(path.join(runs.DIR, f), "utf8")).slots.flatMap(s => s.consumables.map(c => c.name))));

// The consumables that work against one creature type only, from the consumes_target run (scripts/run.sh), which sims
// each against its type: they take the place of the same rows, and a slot the run lacks (the slaying potions') joins it.
function withTargets(j, run, pool) {
  const t = j && runs.json(run + "_target", `${pool}.consumes.json`);
  if (!t) return j;
  for (const s of t.slots) {
    const rows = s.consumables.filter(c => c.only_against);
    for (const x of j.slots) x.consumables = x.consumables.filter(c => !rows.some(r => r.id === c.id));
    const slot = j.slots.find(x => x.slot === s.slot);
    if (slot) slot.consumables.push(...rows); else j.slots.push({ ...s, consumables: rows });
  }
  return j;
}

function consumableValues(run, pool) {
  // The haste consumables from their reruns in 180 ± 60 s fights (scripts/run.sh haste and haste_raid).
  const j = withTargets(runs.valuesD60(runs.json(run, `${pool}.consumes.json`), [run + "_d60", run.replace(/consumes$/, "consumes_raid_d60")], pool,
    "consumes.json", "consumables", "id"), run, pool);
  if (!j) return null;
  const notes = readNotes("consumable_notes.json", allConsumableNames(), "consumable");
  const times = readSlotTimes("consumes", j.slots.map(s => s.slot));
  return {
    ref: r2(j.build_consumables_dps), none: r2(j.no_consumables_dps), use: r2(j.build_mana_use_per_s), gain: r2(j.build_mana_gain_per_s),
    noneGain: r2(j.no_consumables_mana_gain_per_s), te: j.target_error_pct, tie: j.tie_error_pct, gear: j.gear,
    slots: j.slots.map(s => ({
      n: s.slot, t: times[s.slot], none: r2(s.none_dps), tb: !!s.tie_break, ...(s.mana ? { mana: true } : {}), ...(s.other_baseline ? { ob: true } : {}),
      ...(slotNote(s) ? { sn: slotNote(s) } : {}),
      b: s.consumables.map(c => ({ n: c.name, id: c.id, wh: c.wowhead, g: r2(c.gain), d: r2(c.dps), tb: !!c.tie_break, ne: !!c.no_effect, k: !!c.in_build,
        ...(c.mana_per_s != null ? { m: r2(c.mana_per_s) } : {}), ...(c.tags ? { tags: c.tags } : {}), ...(c.covered ? { cv: c.covered } : {}), ...(c.raid_buff ? { rb: true } : {}),
        ...(c.basis ? { bs: c.basis } : {}), ...(c.only_against ? { oa: c.only_against } : {}), ...(c.d60 ? { dn: 1 } : {}),
        ...(notes[c.name] ? { note: notes[c.name] } : {}) })),
    })),
    left: j.left_out || [],
  };
}

module.exports = { consumableValues };
