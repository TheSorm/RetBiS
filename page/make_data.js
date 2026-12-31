// Builds page/bisdata.json, the data the site is built from, out of the runs under runs/ that pages.js names:
// { pages: { <key>: page }, srcc }, each page with
//   sets    its gear sets: label, dps, hit, cap, gear, and vs, the DPS against the first set
//   lists   its slot lists (data/lists.js), when its ranking ran
//   zone    its zone windows, mob its target windows (data/targets.js), when their side rankings ran
//   buffs   its raid buff values (data/buffs.js), when the buff run ran
//   consumes  its consumable values (data/consumes.js), when the consumable run ran
//   enchants  its enchant values (data/enchants.js), when the enchant run ran
//   kit     its DPS and mana split into the gear, raid buffs, consumables and enchants (data/kit.js), when that run ran
//   raids   its raid bosses' changes to each set (data/raids.js), when those runs ran, and drops, which boss drops each
//           slot list item
//   sim     the target error (percent) and seed of its sims; forever the Forever commit they ran on; file its
//           results file in docs/ (export.js)
// and srcc each item's source category and link (data/sources.js).
const fs = require("fs");
const path = require("path");
const PAGES = require("./pages");
const { r1 } = require("./data/game");
const runs = require("./data/runs");
const { slotLists } = require("./data/lists");
const { zones, targets } = require("./data/targets");
const { buffValues } = require("./data/buffs");
const { consumableValues } = require("./data/consumes");
const { enchantValues } = require("./data/enchants");
const { kitValues } = require("./data/kit");
const { raidBosses, raidDrops } = require("./data/raids");
const { allRows, filterRows } = require("./data/rows");
const { newerSources, markBoe, sourceCategories } = require("./data/sources");
const INPUTS = path.join(__dirname, "..", "inputs");

// A shirt or tabard has no stats, so no run picks one; every set wears these. Neither is in the database: the name,
// quality and item level are Wowhead Forever's.
const LOOKS = [{ slot: "shirt", id: 221316, n: "Premo's Poise-Demanding Uniform", i: 55 }, { slot: "tabard", id: 5976, n: "Guild Tabard", i: 1 }];

function buildPage(cfg) {
  const found = cfg.sets.map(s => { const g = runs.searchGear(s.search, cfg.pool); return g && { label: s.label, ...g }; });
  const sets = found.filter(Boolean);
  if (!sets.length) { console.log(cfg.key + ": no gear search has run"); return null; }
  for (const s of sets) for (const g of LOOKS) if (!s.gear.some(x => x.slot === g.slot)) s.gear.push({ ...g, q: 1, h: 0, s: "", e: "" });
  for (const s of sets.slice(1)) s.vs = r1(s.dps - sets[0].dps);
  console.log(cfg.key + ":", sets.map(s => `${s.label} ${s.dps}`).join(", "));

  const j = cfg.swap && runs.swap(cfg.swap, cfg.pool);
  const settings = JSON.parse(fs.readFileSync(path.join(INPUTS, cfg.export.settings), "utf8"));
  // The set the page opens on, or the first while that set's search has not run.
  const p = { sets, open: Math.max(0, sets.indexOf(found[cfg.open || 0])), forever: settings.forever_commit, file: cfg.export.file };
  if (cfg.buffs) p.buffs = buffValues(cfg.buffs, cfg.pool) || undefined;
  if (cfg.consumes) p.consumes = consumableValues(cfg.consumes, cfg.pool) || undefined;
  if (cfg.enchants) p.enchants = enchantValues(cfg.enchants, cfg.pool) || undefined;
  if (cfg.kit) p.kit = kitValues(cfg.kit, cfg.pool) || undefined;
  if (cfg.raids) p.raids = raidBosses(cfg.raids, cfg.pool) || undefined;
  if (!j) return p;
  p.sim = { target: j.target_error_pct, seed: j.seed };
  p.lists = slotLists(j, cfg.extra, runs.searchTies(cfg.sets[0].search, cfg.pool));
  if (p.raids) p.raids.drops = raidDrops(cfg.raids, Object.values(p.lists.slots).flat().map(r => r.id));
  if (cfg.zones) p.zone = zones(cfg.zones, cfg.pool) || undefined;
  if (cfg.targets) p.mob = targets(cfg.targets, [cfg.targets.none, ...(cfg.extra || []), cfg.swap], cfg.pool, j.cutoff,
    j.target_error_pct / 100 * j.ref_at_cap) || undefined;
  return p;
}

const pages = {};
for (const cfg of PAGES) { const p = buildPage(cfg); if (p) pages[cfg.key] = p; }
// A page with no ranking takes another page's sim settings: every run stops at the same target error and seed.
const anySim = Object.values(pages).find(p => p.sim)?.sim;
for (const p of Object.values(pages)) p.sim ??= anySim;

const rows = Object.values(pages).flatMap(allRows);
newerSources(rows);
markBoe(rows);
// Items no character can get (inputs/unobtainable.txt) are left out of every list; the runs may still have ranked them.
const gone = new Set(fs.readFileSync(path.join(INPUTS, "unobtainable.txt"), "utf8").split(/[\s,]+/).filter(Boolean).map(Number));
for (const p of Object.values(pages)) filterRows(p, r => !gone.has(r.id));
console.log("left out as unobtainable", [...gone].join(","));
const srcc = sourceCategories(Object.values(pages).flatMap(allRows));

fs.writeFileSync(path.join(__dirname, "bisdata.json"), JSON.stringify({ pages, srcc }));
