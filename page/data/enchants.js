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
//               effect, k on the gear, tags the profession it needs, dn simmed in 180 ± 60 s fights, hx how far its gain
//               moves with the gear's haste (hasteSpread), sh the haste enchants of the same stats it shares its number
//               with (shareSameHaste), oa the only creature type it works against, whose g is against that type
//               (user, 2026-12-30), note a hand-written note (page/enchant_notes.json) }
//   left        the enchants left out, each "name (effect id, slot): why"
const { db, r2 } = require("./game");
const runs = require("./runs");
const { readNotes } = require("./notes");

// A haste enchant's ± on the page (user, 2026-12-27): the most its gain moves when the gear's haste moves by up to 1%
// (prebis -haste-band, simmed to -haste-band-error), from its gain in the same band with the gear's own haste.
function hasteSpread(band) {
  const at = band?.find(s => s.haste_rating === 0);
  return at ? r2(Math.max(...band.map(s => Math.abs(s.gain - at.gain)))) : undefined;
}

// Haste enchants whose stats in the database are the very same (Minor Haste and Arcanum of Rapidity, 1% melee, ranged
// and spell haste) share one number (user, 2026-12-27): their gains differ only by which 1% step of the gear's haste
// each row measures (an Arcanum taken off, Minor Haste put on top) and by noise. Each takes the mean of their gains, one
// per enchant, and the larger ±; sh names the others, for the results file only (the page says nothing, user
// 2026-12-27). Weapon Counterweight's 3% melee haste is its own.
const statsKey = id => {
  const u = db.enchants.find(e => e.effectId === id)?.unitStats || {};
  return [u.stats || [], u.pseudoStats || []].map(a => a.map((v, i) => v ? `${i}:${v}` : "").filter(Boolean).join(",")).join("|");
};
function shareSameHaste(slots) {
  const groups = new Map();
  for (const b of slots.flatMap(s => s.b)) if (b.dn && b.hx != null) groups.set(statsKey(b.id), [...(groups.get(statsKey(b.id)) || []), b]);
  for (const rows of groups.values()) {
    const ids = [...new Set(rows.map(b => b.id))];
    if (ids.length < 2) continue;
    const g = r2(ids.reduce((s, id) => s + rows.find(b => b.id === id).g, 0) / ids.length);
    const hx = Math.max(...rows.map(b => b.hx));
    for (const b of rows) {
      Object.assign(b, { d: r2(b.d - b.g + g), g, hx, sh: [...new Set(rows.filter(o => o.id !== b.id).map(o => o.n))].join(" and ") });
    }
    console.log("haste enchants sharing one number:", ids.join(", "), "gain", g, "±", hx);
  }
  return slots;
}

function enchantValues(run, pool) {
  // The haste enchants from their rerun in 180 ± 60 s fights (scripts/run.sh haste).
  const j = runs.withTargets(runs.valuesD60(runs.json(run, `${pool}.enchants.json`), [run + "_d60"], pool, "enchants.json", "enchants", "effect_id"),
    run, pool, "enchants.json", "enchants", "effect_id");
  if (!j) return null;
  const notes = readNotes("enchant_notes.json", new Set(j.slots.flatMap(s => s.enchants.map(e => e.name))), "enchant");
  // The ± (percent) the haste band's sims ran to.
  const be = runs.json(run + "_d60", `${pool}.enchants.json`)?.haste_band_error_pct;
  return {
    ref: r2(j.gear_enchants_dps), none: r2(j.no_enchants_dps), use: r2(j.gear_mana_use_per_s), gain: r2(j.gear_mana_gain_per_s),
    noneGain: r2(j.no_enchants_mana_gain_per_s), te: j.target_error_pct, tie: j.tie_error_pct, ...(be ? { be } : {}), gear: j.gear,
    slots: shareSameHaste(j.slots.map(s => ({
      n: s.slot, item: s.item, none: r2(s.none_dps), tb: !!s.tie_break, sn: `On ${s.item}.`,
      b: s.enchants.map(e => ({ n: e.name, id: e.effect_id, wh: e.wowhead, ...(e.icon ? { ic: e.icon.toLowerCase() } : {}), g: r2(e.gain), d: r2(e.dps),
        tb: !!e.tie_break, ne: !!e.no_effect, k: !!e.in_gear, ...(e.tags ? { tags: e.tags } : {}), ...(e.only_against ? { oa: e.only_against } : {}), ...(e.d60 ? { dn: 1 } : {}),
        ...(hasteSpread(e.band) != null ? { hx: hasteSpread(e.band) } : {}),
        ...(notes[e.name] ? { note: notes[e.name] } : {}) })),
    }))),
    left: j.left_out || [],
  };
}

module.exports = { enchantValues };
