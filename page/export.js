// Writes docs/retribution_t1_bis.json: the tier 1 results with plain field names, meant to be read without this repo's
// scripts. It holds the same numbers as the page, from page/bisdata.json, with the run's settings and the page's notes.
const fs = require("fs");
const path = require("path");
const N = __dirname;
const ROOT = path.join(N, "..");
const d = JSON.parse(fs.readFileSync(path.join(N, "bisdata.json"), "utf8"));
const info = JSON.parse(fs.readFileSync(path.join(ROOT, "inputs", "run_info.json"), "utf8"));
const notes = JSON.parse(fs.readFileSync(path.join(N, "notes.json"), "utf8"));

const r1 = x => Math.round(x * 10) / 10;
// One sim's 95% error bound at the target error: a change no larger than this is within the error of 0.
const EB = r1(d.target / 100 * d.bestCap);
// The page stores losses (positive = worse than BiS); here a change is signed the readable way, a gain positive.
const change = v => v == null ? null : r1(-v);
const QUALITY = ["poor", "common", "uncommon", "rare", "epic", "legendary", "artifact", "heirloom"];
const strip = s => (s || "").replace(/<[^>]+>/g, "");
const setName = st => st == null || !d.sets[st] ? null : d.sets[st].n;

const item = r => ({ item: r.n, id: r.id, wowhead: `https://www.wowhead.com/forever/item=${r.id}`, quality: QUALITY[r.q] ?? r.q,
  item_level: r.i, hit_rating: r.h || 0, source_category: d.srcc[r.id]?.[0], source_link: d.srcc[r.id]?.[1] });
const row = r => {
  const o = { ...item(r), dps_change: change(r.l) };
  if (r.f != null) o.full_impact_change = change(r.f);
  o.within_error = Math.abs(r.l) <= EB;
  if (r.w) o.bis = true;
  if (r.r) o.replaces = r.r;
  if (setName(r.st)) o.set = setName(r.st);
  if (r.t) o.set_pieces_worn = r.t;
  if (r.os) { o.measured_without_own_set_bonus = `${r.os}-piece`; if (r.ob != null) o.dps_change_with_own_set_bonus = change(r.ob); }
  if (r.u) o.source_unconfirmed = true;
  if (r.boe) o.bind_on_equip = true;
  if (r.k) o.rank14_pvp_not_in_bis = true;
  if (r.c) o.long_cooldown_not_in_bis = true;
  o.source = r.u ? "New in 1.60.1, no source yet" : (r.s || "").replace(/^Source unconfirmed: /, "");
  return o;
};
const cell = c => c ? { dps_change: change(c.l), ...(c.f != null ? { full_impact_change: change(c.f) } : {}) } : null;

const out = {
  title: "Retribution Paladin tier 1 best in slot, WoW Forever",
  settings: info,
  sim: { target_error_pct: d.target, seed: d.seed, error_bound_dps: EB },
  how_to_read: {
    dps_change: "DPS against BiS with the gear's hit held at the hit cap, so an item's own hit plays no part; positive is a gain. Every list is sorted by it.",
    full_impact_change: "For items with hit: everything else 5% under the cap and the item's own hit on top, against the BiS piece on the same base.",
    within_error: `True when the change is within one sim's 95% confidence interval (±${EB} DPS), so it reads ~0.0.`,
    set_pieces: "A set piece is measured without its own set bonus; its set's bonus values are under set_bonuses. In a slot where BiS wears a Justice piece, changes are against that piece with its 5-piece bonus counted out (justice_slots).",
    slot_worth_dps: "BiS DPS (hit at the cap) less the DPS with the slot left empty.",
    target_types: "For each mob type or creature family, what BiS gains against it over BiS with no mob type or family. Undead, Demon and Satyr include Exorcism, which the rotation casts only on them.",
    target_type_items: "Each item against BiS on its target (vs_bis_on_target; a BiS item is 0), against BiS with no target type (with_target), and with no target type itself (no_target_type).",
    zone_items: "Against BiS with no zone; BiS sims the same in both raids.",
  },
  bis: {
    dps: d.best, dps_hit_at_cap: d.bestCap, gear_hit_rating: d.hit, hit_cap_rating: d.cap,
    gear: d.bis.map(b => {
      const key = b.slot.startsWith("finger") ? "rings" : b.slot.startsWith("trinket") ? "trinkets" : b.slot;
      return { slot: b.slot, ...item(b), enchant: b.e || null, set: setName(b.st), slot_worth_dps: d.empty[key] == null ? null : r1(d.bestCap - d.empty[key]), source: b.s || null };
    }),
  },
  without_tier1: d.noT1 ? {
    description: "The best gear with every Justice piece, Sentinel token and crafted, left out: its own search over the same sources and rules.",
    dps: d.noT1.dps, dps_against_bis: r1(d.noT1.dps - d.best), gear_hit_rating: d.noT1.hit, hit_cap_rating: d.noT1.cap,
    gear: d.noT1.gear.map(g => ({ slot: g.slot, ...item(g), enchant: g.e || null, also_in_bis: !!g.same, source: g.s })),
  } : null,
  justice_slots: Object.fromEntries(Object.entries(d.base).map(([k, b]) => [k, { measured_against: `${b.n} without its ${b.p}-piece bonus`,
    bonus_cost_dps: b.l, bonus_cost_full_impact: b.f }])),
  slots: Object.fromEntries(Object.entries(d.slots).map(([k, l]) => [k, l.map(row)])),
  set_bonuses: d.sets.map(v => ({ set: v.n, id: v.id, wowhead: v.id ? `https://www.wowhead.com/forever/item-set=${v.id}` : null,
    worn_in_bis: v.w, set_pieces: v.np ?? null, full_set_dps: v.t, bonuses: v.b.map(b => ({ pieces: b.p, effect: b.d ?? null, dps: b.v, within_error: b.v != null && Math.abs(b.v) <= EB })) }))
    .sort((a, b) => (b.full_set_dps ?? 0) - (a.full_set_dps ?? 0)),
  zone_items: d.zone.map(z => ({ ...item(z), slot: z.sl, areas: z.a, effect: strip(z.e), source: z.s,
    hyjal_summit: cell(z.hy), barrow_deeps: cell(z.bd), no_zone: cell(z.no) })),
  target_types: (d.mobGroups || []).map(g => ({ against: g.mt, kind: g.fam ? "creature family" : "mob type", bis_gain_dps: g.gain })),
  target_type_items: d.mob.map(m => ({ ...item(m), ...(m.w ? { bis: true } : {}), slot: m.sl, against: m.mt, kind: m.fam ? "creature family" : "mob type",
    effect: strip(m.e), effect_not_in_sim: !!m.nm, source: m.s, vs_bis_on_target: change(m.lt), with_target: cell(m.vs), no_target_type: cell(m.no) })),
  notes: Object.entries(notes).flatMap(([section, list]) => list.map(([title, text]) => ({ section, title: strip(title), text: strip(text) }))),
};
fs.mkdirSync(path.join(ROOT, "docs"), { recursive: true });
fs.writeFileSync(path.join(ROOT, "docs", "retribution_t1_bis.json"), JSON.stringify(out, null, 1) + "\n");
console.log("exported", Object.values(out.slots).flat().length, "slot rows,", out.set_bonuses.length, "sets");
