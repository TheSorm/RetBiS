// A page's raid buff values (prebis -buff-values, runs/<run>/<pool>.buffs.json) as the site shows them:
//   ref, none   DPS with the build's buffs and with no buffs at all
//   use, gain   the mana per second the rotation spends, and gains from spells and regeneration (consumables left
//               out), with the build's buffs; noneGain the mana it gains with no buffs
//   te, tie     each sim's ± and the tie break's, in percent of DPS
//   gear        the gear the buffs were simmed in
//   slots       one per buff slot: n its name, t how long its buff lasts (page/slot_times.json), none its DPS with the slot cleared, tb whether it was tie broken, mana
//               whether its buffs give mana, ob whether it was simmed with another rotation (so not summed with the
//               default buffs), and b its buffs, each { n name, wh Wowhead path (spell=… or item=…), g gain over none,
//               d DPS, tb tie broken, ne no effect, k in the build's buffs, m mana per second over none (mana slots),
//               sa the buff of the same effect whose number it shows, note a hand-written note (page/buff_notes.json) }
const { r2 } = require("./game");
const runs = require("./runs");
const { readNotes, readSlotTimes } = require("./notes");

function buffValues(run, pool) {
  const j = runs.json(run, `${pool}.buffs.json`);
  if (!j) return null;
  const notes = readNotes("buff_notes.json", new Set(j.slots.flatMap(s => s.buffs.map(b => b.name))), "buff");
  const times = readSlotTimes("buffs", j.slots.map(s => s.slot));
  return {
    ref: r2(j.build_buffs_dps), none: r2(j.no_buffs_dps), use: r2(j.build_mana_use_per_s), gain: r2(j.build_mana_gain_per_s),
    noneGain: r2(j.no_buffs_mana_gain_per_s), te: j.target_error_pct, tie: j.tie_error_pct, gear: j.gear,
    slots: j.slots.map(s => ({
      n: s.slot, t: times[s.slot], none: r2(s.none_dps), tb: !!s.tie_break, ...(s.mana ? { mana: true } : {}), ...(s.other_baseline ? { ob: true } : {}),
      b: s.buffs.map(b => ({ n: b.name, wh: b.wowhead, g: r2(b.gain), d: r2(b.dps), tb: !!b.tie_break, ne: !!b.no_effect, k: !!b.in_build,
        ...(b.mana_per_s != null ? { m: r2(b.mana_per_s) } : {}), ...(b.same_as ? { sa: b.same_as } : {}),
        ...(notes[b.name] ? { note: notes[b.name] } : {}) })),
    })),
  };
}

module.exports = { buffValues };
