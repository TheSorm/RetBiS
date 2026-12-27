// The zone and target sections: items whose bonus counts only in some raids' areas or against some mob types or
// creature families, each swapped into BiS where it counts (the side rankings in pages.js zones and targets).
const { byId, r1, itemBase, tipLines, statText } = require("./game");
const runs = require("./runs");

// What every zone and target row holds: the item, its slot list (sl), hit, source and the effect that counts (e).
const rowBase = (r, k, e) => {
  const o = { ...itemBase(r.id, r.item), sl: k, h: r.hit || 0, s: r.source || "", e };
  if (r.unconfirmed) o.u = 1;
  // Simmed again in 180 ± 60 s fights (runs.js withD60).
  if (r.d60) o.dn = 1;
  return o;
};
// A change against a ranking's BiS: with hit held at the cap (l), with the item's hit counted (f), and what it replaces.
// x marks a swap past the expertise cap, its expertise counted in full.
const cell = r => r ? { l: r1(r.loss), ...(r.full_loss != null ? { f: r1(r.full_loss) } : {}), ...(r.exp_full ? { x: 1 } : {}), r: r.replaces || "" } : null;

// One window per raid: what BiS gains there over no zone, and each item whose area types count there, against BiS in
// that raid (l, f, r), with its change with no zone (no), best first.
const AREA = { 1: "Forest and Grassland", 2: "Mountainous", 7: "Haunted", 8: "Cavernous", 6: "Wasteland" };
function zones(cfg, pool) {
  const none = runs.swap(cfg.none, pool);
  if (!none) return null;
  const noneOf = new Map();
  for (const [, l] of Object.entries(none.slots)) for (const r of l) if (!r.worn) noneOf.set(r.id, r);
  const raids = cfg.raids.map(z => {
    const x = runs.swap(z.run, pool);
    if (!x) return null;
    const rows = Object.entries(x.slots).flatMap(([k, l]) => l.filter(r => !r.worn && (byId.get(r.id)?.areaTypes || []).some(a => z.areas.includes(a)))
      .map(r => {
        const it = byId.get(r.id);
        const areas = it.areaTypes.map(a => AREA[a] || a).join(", ");
        const tip = tipLines(it).filter(s => /area/i.test(s)).join(" ") ||
          (it.scalingOptions[0].areaStats || []).map(a => `${statText(a.stats)} in ${AREA[a.areaType] || "area " + a.areaType} areas`).join("; ");
        return { ...rowBase(r, k, tip), a: areas, ...cell(r), no: cell(noneOf.get(r.id)) };
      }))
      .sort((a, b) => a.l - b.l);
    return { name: z.name, gain: r1(x.ref_at_cap - none.ref_at_cap), rows };
  }).filter(Boolean);
  console.log("zone rows", raids.map(z => z.name + " " + z.rows.length).join(", "));
  return { raids };
}

// One window per mob type or creature family: what BiS gains against it over BiS with no mob type or family (gain), and
// each item against BiS on that target (lt), BiS items included. vs is the same row against BiS with no target, and no
// the item's own change with no target, from the first of noneRuns that ranked it.
const MOB = { 1: "Beast", 2: "Demon", 3: "Dragonkin", 4: "Elemental", 5: "Giant", 6: "Humanoid", 7: "Mechanical", 8: "Undead" };
const PLURAL = { Beast: "Beasts", Demon: "Demons", Elemental: "Elementals", Giant: "Giants", Humanoid: "Humanoids" };
const FAMILY = ["Naga", "Satyr", "Aquatic", "EarthElemental", "FireElemental", "MountainGiant", "Swine", "Plant", "Troll", "Orc", "Ogre",
  "Wolf", "Worgen", "Murloc", "Furbolg", "Dwarf", "Dinosaur", "Serpentine", "Elf", "Winged"];
// The rotation casts Exorcism only on Undead and Demons, Satyrs among them.
const EXORCISM = new Set(["Undead", "Demon", "Satyr"]);
const TARGETS = [
  ...Object.entries(MOB).map(([t, name]) => ({ run: "mob_" + name, name, effect: it => {
    const m = (it.scalingOptions[0].mobTypeStats || []).filter(e => e.mobTypes.includes(+t)).map(e => statText(e.stats)).join(", ");
    // Beside a stat bonus, the tooltip lines that name the type say what else the item does against it.
    const tip = tipLines(it).filter(l => new RegExp(name + "|" + (PLURAL[name] || name), "i").test(l)).join(" ");
    return [m ? `${m} against ${name}` : "", tip].filter(Boolean).join(". ");
  } })),
  // A family item says what it does against the family in its effect, whatever word the tooltip uses for it.
  ...FAMILY.map(f => ({ run: "family_" + f, name: f.replace(/([a-z])([A-Z])/g, "$1 $2"), fam: 1, effect: it => tipLines(it).join(" ") })),
];
// cfg: the folder under runs/ that holds the page's target runs (dir) and the run with no target (none).
function targets(cfg, noneRuns, pool, cutoff, eb) {
  const none = runs.swap(cfg.none, pool);
  if (!none) return null;
  const noneOf = new Map();
  for (const run of noneRuns) for (const l of Object.values(runs.swap(run, pool)?.slots || {})) for (const r of l) if (!r.worn && !noneOf.has(r.id)) noneOf.set(r.id, r);
  const groups = [];
  for (const t of TARGETS) {
    const x = runs.swap(`${cfg.dir}/${t.run}`, pool);
    if (!x) continue;
    const rows = [];
    for (const [k, l] of Object.entries(x.slots)) for (const r of l) {
      const no = r.worn ? null : noneOf.get(r.id);
      // A row's own BiS (ref) is the ranking's, but for a swap past the expertise cap BiS on that swap's expertise base;
      // against BiS with no target it takes what BiS gains on the target from that.
      const ref = r.ref ?? x.ref_at_cap;
      const o = { ...rowBase(r, k, t.effect(byId.get(r.id))), lt: r1(ref - r.dps), vs: { l: r1(none.ref_at_cap - x.ref_at_cap + ref - r.dps), r: r.replaces || "" },
        no: r.worn ? { l: 0 } : no ? { l: r1(no.loss), r: no.replaces || "", ...(no.exp_full ? { x: 1 } : {}) } : null };
      if (r.worn) o.w = 1;
      if (r.exp_full) o.x = 1;
      // The bonus changes nothing in the sim when the item gains no more against its target than against none.
      if (no && Math.abs(r.loss - no.loss) < 1) o.nm = 1;
      if (r.worn || o.vs.l <= cutoff) rows.push(o);
    }
    if (!rows.length) continue;
    // Best first against BiS on the target; a change within one sim's error of BiS ties with it, and BiS goes first.
    const tie = r => Math.abs(r.lt) <= eb ? 0 : r.lt;
    rows.sort((a, b) => tie(a) - tie(b) || (b.w || 0) - (a.w || 0) || a.lt - b.lt);
    groups.push({ name: t.name, ...(t.fam ? { fam: 1 } : {}), ...(EXORCISM.has(t.name) ? { ex: 1 } : {}), gain: r1(x.ref_at_cap - none.ref_at_cap), rows });
  }
  // Targets with BiS's biggest gain first, then those with the best item.
  groups.sort((a, b) => b.gain - a.gain || a.rows[0].lt - b.rows[0].lt || a.name.localeCompare(b.name));
  console.log("target rows", groups.reduce((s, g) => s + g.rows.length, 0), "in", groups.length, "targets");
  return { groups };
}

module.exports = { zones, targets };
