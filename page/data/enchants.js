// A page's enchant values (prebis -enchant-values, runs/<run>/<pool>.enchants.json) in the shape the raid buff and
// consumable values take (data/buffs.js, data/consumes.js), so the site draws all three the same way:
//   ref, none   DPS with the gear's enchants and with none at all
//   use, gain   the mana per second the rotation spends, and gains from every source, with the gear's enchants;
//               noneGain the mana it gains with none
//   te, tie     each sim's ± and the tie break's, in percent of DPS
//   gear        the gear the enchants were simmed in
//   slots       one per gear slot that takes an enchant: n its name, item the item in it, none its DPS with no enchant
//               there, tb whether it was tie broken, sn a note naming the item, and b its enchants, each { n name, id
//               effect id, wh Wowhead path (item=… or spell=…), ic its icon, g gain over none, d DPS, tb tie broken, ne no
//               effect, k on the gear, tags the profession it needs, note a hand-written note (page/enchant_notes.json) }
//   left        the enchants left out, each "name (effect id, slot): why"
const { r2 } = require("./game");
const runs = require("./runs");
const { readNotes } = require("./notes");

function enchantValues(run, pool) {
  const j = runs.json(run, `${pool}.enchants.json`);
  if (!j) return null;
  const notes = readNotes("enchant_notes.json", new Set(j.slots.flatMap(s => s.enchants.map(e => e.name))), "enchant");
  return {
    ref: r2(j.gear_enchants_dps), none: r2(j.no_enchants_dps), use: r2(j.gear_mana_use_per_s), gain: r2(j.gear_mana_gain_per_s),
    noneGain: r2(j.no_enchants_mana_gain_per_s), te: j.target_error_pct, tie: j.tie_error_pct, gear: j.gear,
    slots: j.slots.map(s => ({
      n: s.slot, item: s.item, none: r2(s.none_dps), tb: !!s.tie_break, sn: `On ${s.item}.`,
      b: s.enchants.map(e => ({ n: e.name, id: e.effect_id, wh: e.wowhead, ...(e.icon ? { ic: e.icon.toLowerCase() } : {}), g: r2(e.gain), d: r2(e.dps),
        tb: !!e.tie_break, ne: !!e.no_effect, k: !!e.in_gear, ...(e.tags ? { tags: e.tags } : {}), ...(notes[e.name] ? { note: notes[e.name] } : {}) })),
    })),
    left: j.left_out || [],
  };
}

module.exports = { enchantValues };
