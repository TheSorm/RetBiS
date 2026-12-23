// A page's split of its full DPS and mana gain into the gear and the three groups the value pages measure (prebis
// -kit-values, runs/<run>/<pool>.kit.json: the gear with raid buffs, consumables and enchants each on or off, all 8
// ways). It feeds the box atop the Enchants, Raid Buffs and Consumables pages (user, 2026-12-22):
//   total, gear      DPS with all three and with none; mana likewise (manaTotal, manaGear) and use, the mana spent
//   parts            per group (buffs, consumes, enchants): dps and mana, its share, and without, what taking it alone
//                    away from the full kit costs
// A group's share is its gain averaged over the 6 orders the three can be added in (a Shapley share), so no group is
// counted before or after the others and the gear and the three shares add up to the total exactly.
const { r1 } = require("./game");
const runs = require("./runs");

const GROUPS = [["buffs", "raid_buffs"], ["consumes", "consumables"], ["enchants", "enchants"]];

function kitValues(run, pool) {
  const j = runs.json(run, `${pool}.kit.json`);
  if (!j) return null;
  const file = runs.file(run, `${pool}.kit.json`);
  // The combo with each group on or off, as a bit mask in GROUPS order.
  const at = (mask, key) => {
    const c = j.combos.find(c => GROUPS.every(([, f], i) => c[f] === !!(mask & (1 << i))));
    if (!c) throw new Error(`${file}: no combo ${mask}`);
    return c[key];
  };
  // Shapley share of group i: each set S of the others weighs |S|!(n-|S|-1)!/n!, with n = 3: 1/3, 1/6, 1/6, 1/3.
  const share = (i, key) => [0, 1, 2, 3].map(r => {
    const others = [0, 1, 2].filter(k => k !== i);
    const S = (r & 1 ? 1 << others[0] : 0) | (r & 2 ? 1 << others[1] : 0);
    const size = (r & 1) + (r >> 1 & 1);
    return (size === 1 ? 1 / 6 : 1 / 3) * (at(S | 1 << i, key) - at(S, key));
  }).reduce((a, b) => a + b, 0);
  // The shares to a tenth, as the page shows them, so that the gear and the shares add up to the total there too: the
  // tenths rounding loses or adds go to the shares rounded the furthest (largest remainder).
  const tenths = key => {
    const exact = GROUPS.map((_, i) => share(i, key));
    const out = exact.map(r1);
    let gap = Math.round((r1(at(7, key)) - r1(at(0, key)) - out.reduce((a, b) => a + b, 0)) * 10);
    const order = exact.map((x, i) => i).sort((a, b) => Math.sign(gap) * ((exact[b] - out[b]) - (exact[a] - out[a])));
    for (let n = 0; gap !== 0; n++, gap -= Math.sign(gap)) out[order[n % 3]] = r1(out[order[n % 3]] + Math.sign(gap) / 10);
    return out;
  };
  const dps = tenths("dps"), mana = tenths("mana_gain_per_s");
  return {
    total: r1(at(7, "dps")), gear: r1(at(0, "dps")), manaTotal: r1(at(7, "mana_gain_per_s")), manaGear: r1(at(0, "mana_gain_per_s")),
    use: r1(j.full_mana_use_per_s), te: j.target_error_pct,
    parts: Object.fromEntries(GROUPS.map(([k], i) => [k, { dps: dps[i], mana: mana[i], without: r1(at(7, "dps") - at(7 & ~(1 << i), "dps")) }])),
  };
}

module.exports = { kitValues };
