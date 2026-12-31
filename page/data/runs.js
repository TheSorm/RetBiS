// Reading the runs under runs/ (RUNS names another folder): any of a run's JSON files, a ranking's <pool>.swap.json,
// and a gear search's best gear and tie break. A run is named by its folder under runs/, <page key>/<step>.
const fs = require("fs");
const path = require("path");
const { byId, itemBase, slotKey, enchant, pcsId } = require("./game");

const DIR = process.env.RUNS || path.join(__dirname, "..", "..", "runs");
const file = (run, name) => path.join(DIR, run, name);
const has = (run, name) => fs.existsSync(file(run, name));
const read = (run, name) => fs.readFileSync(file(run, name), "utf8");
// One of a run's JSON files: null when the run is missing.
const json = (run, name) => has(run, name) ? JSON.parse(read(run, name)) : null;
// A ranking (prebis -swap-from), with its weapon and haste rows from the haste step's rerun in 180 ± 60 s fights
// (withD60): null when the run is missing.
const swap = (run, pool) => withD60(json(run, pool + ".swap.json"), run, pool);

// The haste step (scripts/run.sh haste) sims a run's weapons and haste items again in 180 ± 60 s fights, into
// <step>_d60 beside it (user, 2026-12-27). The swap, lowlevel, zone_none and mob_none rankings run in the same fight,
// so they share swap_d60.
const SHARED = new Set(["swap", "lowlevel", "zone_none", "mob_none"]);
const d60Run = run => { const [key, step] = run.split("/"); return SHARED.has(step) ? `${key}/swap_d60` : `${run}_d60`; };
// Each row the rerun holds takes the place of the same item's row (d60 marks it). A slot whose BiS piece is measured
// without its own set bonus moves its rows by that piece's loss (lists.js), so a rerun row keeps its distance from
// the rerun's piece. dps is set so that ref - dps, the change the target windows show, is the rerun's.
function withD60(j, run, pool) {
  const x = j && json(d60Run(run), pool + ".swap.json");
  if (!x) return j;
  let n = 0;
  for (const [k, l60] of Object.entries(x.slots)) {
    const l = j.slots[k];
    if (!l) continue;
    const w = l.find(r => r.worn), w60 = l60.find(r => r.worn);
    const shift = w && w60 ? w.loss - w60.loss : 0;
    const fullShift = w && w60 ? (w.full_loss ?? w.loss) - (w60.full_loss ?? w60.loss) : 0;
    for (const r60 of l60) {
      if (r60.worn) continue;
      const i = l.findIndex(r => r.id === r60.id && r.item === r60.item);
      if (i < 0) continue;
      const r = l[i];
      const o = { ...r60, d60: true, loss: r60.loss + shift, dps: (r.ref ?? j.ref_at_cap) - ((r60.ref ?? x.ref_at_cap) - r60.dps) };
      if (r.ref != null) o.ref = r.ref; else delete o.ref;
      if (o.full_loss != null) o.full_loss += fullShift;
      if (o.set_loss != null) o.set_loss += shift;
      l[i] = o;
      n++;
    }
  }
  console.log(`${run}: ${n} rows from ${d60Run(run)}`);
  return j;
}

// A value run's (prebis -enchant-values, -consumable-values) haste rows from its reruns in 180 ± 60 s fights, the
// haste step's <step>_d60 runs (names): each takes the place of the same row in its slot (d60 marks it). key names a
// slot's rows, id the field that names a row.
function valuesD60(j, names, pool, file, key, id) {
  if (!j) return j;
  for (const name of names) {
    const x = json(name, `${pool}.${file}`);
    if (!x) continue;
    let n = 0;
    for (const s60 of x.slots) {
      const s = j.slots.find(s => s.slot === s60.slot);
      if (!s) continue;
      for (const e60 of s60[key]) {
        const e = s[key].find(e => e[id] === e60[id]);
        if (!e) continue;
        Object.assign(e, { dps: e.dps - e.gain + e60.gain, gain: e60.gain, error_pct: e60.error_pct, iterations: e60.iterations,
          tie_break: e60.tie_break, no_effect: e60.no_effect, d60: true });
        if (e60.mana_per_s != null) e.mana_per_s = e60.mana_per_s;
        if (e60.band) e.band = e60.band;
        n++;
      }
    }
    console.log(`${name}: ${n} rows`);
  }
  return j;
}

// A search's best gear: the DPS, hit and cap from the pool's heading in report.md, each slot's item and source from the
// table under it, and the enchants from <pool>.gear.json. null when the run is missing.
function searchGear(run, pool) {
  if (!has(run, "report.md") || !has(run, pool + ".gear.json")) return null;
  const rep = read(run, "report.md");
  const hd = rep.match(new RegExp("^## .*\\(`" + pool + "`\\): ([\\d.]+) DPS, gear hit (\\d+) of (\\d+)$", "m"));
  const table = rep.slice(hd.index).split("List cutoff")[0];
  const enchants = JSON.parse(read(run, pool + ".gear.json")).items;
  const gear = [...table.matchAll(/^\| (\w+) \| (.+) \((\d+)\) \| (.*) \|$/gm)].map(([, slot, n, id, s]) => {
    const it = byId.get(+id);
    const g = { slot, ...itemBase(+id, n), h: it?.scalingOptions?.[0]?.stats?.["17"] || 0, s,
      ...enchant(enchants.find(x => x && x.id === +id)?.enchant, slot) };
    if (it?.setId) { g.sid = it.setId; g.set = it.setName; if (pcsId(+id) !== +id) g.pcs = pcsId(+id); }
    return g;
  });
  return { dps: +hd[1], hit: +hd[2], cap: +hd[3], gear, ...sheet(run, pool) };
}

// The gear's character sheet and WoWSims link (prebis -sheet, the run scripts' sheets step), for the sheet's middle box:
// st is each stat row, [group, name, value, percent, school spell damage], exp and expCap the gear's expertise rating and
// its cap; nothing when the step has not run.
function sheet(run, pool) {
  if (!has(run, pool + ".sheet.json")) return {};
  const s = JSON.parse(read(run, pool + ".sheet.json"));
  return { st: s.stats.map(x => [x.group, x.name, x.value, x.percent ? 1 : 0, x.school || 0]), link: s.link,
    ...(s.exp_cap != null ? { exp: s.gear_exp, expCap: s.exp_cap } : {}) };
}

// The gear search's tie break, from its run.log: each gear it simmed again to -tie-error, the winner the best gear. Two
// of those gears that differ in one item only, one of them wearing the best gear's piece there, set that item against
// the piece at the tie break's ±: { key: its slot list, n: the item, vs: the piece, l: the loss, te: the ± in percent,
// place: the piece's slot for a ring or trinket }. A pair whose other wearer is the best gear itself wins over one that
// differs from it elsewhere (Amulet of the Darkmoon against Mark of Fordring, beside another trinket).
function searchTies(run, pool) {
  if (!has(run, "run.log")) return [];
  const gearOf = s => s === "as is" ? {} : Object.fromEntries(s.split(", ").map(x => [x.slice(0, x.indexOf("=")), x.slice(x.indexOf("=") + 1)]));
  const tag = "[" + pool + "] ";
  let base = null, gears = [];
  for (const line of read(run, "run.log").split(/\r?\n/)) {
    const t = line.includes(tag) ? line.slice(line.indexOf(tag) + tag.length) : "";
    let m = t.match(/^round \d+: \d+ proposals, best [\d.]+ DPS at \d+ hit: (.*)$/);
    if (m) { base = gearOf(m[1]); gears = []; continue; }
    m = t.match(/^tie break (.+?)( \(wins\))?: ([\d.]+) DPS \(±([\d.]+)%, \d+ iterations; [\d.]+ at the search's ±\): (.*)$/);
    if (m && base) gears.push({ wins: !!m[2], dps: +m[3], te: +m[4], g: { ...base, ...gearOf(m[5]) } });
  }
  const best = gears.find(x => x.wins);
  if (!best) return [];
  const items = (x, k) => Object.entries(x.g).filter(([s]) => slotKey(s) === k).map(([, n]) => n).sort();
  const keys = [...new Set(Object.keys(best.g).map(slotKey))];
  const ties = new Map();
  for (const A of gears) for (const B of gears) {
    if (A === B) continue;
    const diff = keys.filter(k => items(A, k).join("|") !== items(B, k).join("|"));
    if (diff.length !== 1) continue;
    const k = diff[0], a = items(A, k), b = items(B, k);
    const onlyA = a.filter(n => !b.includes(n)), onlyB = b.filter(n => !a.includes(n));
    if (onlyA.length !== 1 || onlyB.length !== 1 || !items(best, k).includes(onlyA[0]) || items(best, k).includes(onlyB[0])) continue;
    const place = k === "rings" || k === "trinkets" ? Object.keys(best.g).find(s => best.g[s] === onlyA[0]) : undefined;
    const id = k + "|" + onlyB[0] + "|" + place;
    if (ties.has(id) && ties.get(id).exact) continue;
    ties.set(id, { key: k, n: onlyB[0], vs: onlyA[0], l: A.dps - B.dps, te: Math.max(A.te, B.te), place, exact: A === best });
  }
  console.log("search tie break of", run + ":", [...ties.values()].map(t => `${t.n} ${(-t.l).toFixed(2)} against ${t.vs}`).join(", ") || "none");
  return [...ties.values()];
}

// The consumables or enchants that work against one creature type only, from the <run>_target run (scripts/run.sh), which
// sims each against its type: they take the place of the same rows, and a slot the run lacks (the slaying potions') joins it.
function withTargets(j, run, pool, file, key, id) {
  const t = j && json(run + "_target", `${pool}.${file}`);
  if (!t) return j;
  for (const s of t.slots) {
    const rows = s[key].filter(e => e.only_against);
    for (const x of j.slots) x[key] = x[key].filter(e => !rows.some(r => r[id] === e[id]));
    // A left out entry reads "name (id): why" or "name (id, slot): why".
    j.left_out = (j.left_out || []).filter(l => !rows.some(r => l.startsWith(`${r.name} (${r[id]}`)));
    const slot = j.slots.find(x => x.slot === s.slot);
    if (slot) slot[key].push(...rows); else j.slots.push({ ...s, [key]: rows });
  }
  return j;
}

module.exports = { DIR, file, has, read, json, swap, valuesD60, withTargets, searchGear, searchTies };
