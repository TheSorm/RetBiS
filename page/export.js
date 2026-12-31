// Writes each page's results file in docs/ (pages.js export): its numbers with plain field names, meant to be read
// without this repo's scripts. It holds the same numbers as the page, from page/bisdata.json, with the run's settings
// and the page's notes. Every file has the same shape; how_to_read in it says what each field is.
const fs = require("fs");
const path = require("path");
const PAGES = require("./pages");
const ROOT = path.join(__dirname, "..");
const d = JSON.parse(fs.readFileSync(path.join(__dirname, "bisdata.json"), "utf8"));

const r1 = x => Math.round(x * 10) / 10;
// The page stores losses (positive = worse than BiS, the first set); here a change is signed the readable way, a gain
// positive.
const change = v => v == null ? null : r1(-v);
const QUALITY = ["poor", "common", "uncommon", "rare", "epic", "legendary", "artifact", "heirloom"];
const strip = s => (s || "").replace(/<[^>]+>/g, "");
const slotKey = s => s.startsWith("finger") ? "rings" : s.startsWith("trinket") ? "trinkets" : s;
const source = r => r.u ? "New in 1.60.1, no source yet" : (r.s || "").replace(/^Source unconfirmed: /, "") || null;
// A random-suffix item links with its suffix (bonus=), so Wowhead shows the stats the sim used.
const wowhead = r => `https://www.wowhead.com/forever/item=${r.id}${r.sx ? "?bonus=" + r.sx : ""}`;
const item = r => ({ item: r.n, id: r.id, ...(r.sx ? { random_suffix_bonus_id: r.sx } : {}), wowhead: wowhead(r), quality: QUALITY[r.q] ?? r.q,
  item_level: r.i, hit_rating: r.h || 0, source_category: d.srcc[r.id]?.[0], source_link: d.srcc[r.id]?.[1], ...fight(r) });
// Weapons and haste rows are simmed in 180 ± 60 s fights, the rest in the spec's 180 ± 5 s (user, 2026-12-27).
const fight = r => r.dn ? { fight: "180 ± 60 s" } : {};
// A change against BiS: hit held at the cap, and with the item's hit counted.
const cell = c => c ? { dps_change: change(c.l), ...(c.f != null ? { full_impact_change: change(c.f) } : {}), ...(c.r ? { replaces: c.r } : {}) } : null;
const setBonuses = (sets, eb) => sets.map(v => ({ set: v.n, id: v.id, wowhead: v.id ? `https://www.wowhead.com/forever/item-set=${v.id}` : null,
  worn_in_bis: v.w, set_pieces: v.np ?? null, full_set_dps: v.t,
  bonuses: v.b.map(b => ({ pieces: b.p, effect: b.d ?? null, dps: b.v, within_error: b.v != null && Math.abs(b.v) <= eb,
    ...(b.sa ? { dps_from: b.sa } : {}) })) }))
  .sort((a, b) => (b.full_set_dps ?? 0) - (a.full_set_dps ?? 0));

// A slot list row. A row with the gear search's tie-break number (te) keeps its change to 0.01, against the BiS
// piece it was simmed beside (tv), and is within that sim's error.
function listRow(r, L, eb) {
  const o = { ...item(r), dps_change: r.te ? Math.round(-r.l * 100) / 100 : change(r.l) };
  if (r.f != null) o.full_impact_change = change(r.f);
  o.within_error = Math.abs(r.l) <= (r.te ? r.te / 100 * L.bestCap : eb);
  if (r.te) { o.tie_break_error_pct = r.te; o.tie_break_against = r.tv; }
  if (r.w) o.bis = true;
  if (r.r) o.replaces = r.r;
  if (L.sets[r.st]) o.set = L.sets[r.st].n;
  if (r.t) o.set_pieces_worn = r.t;
  if (r.os) { o.measured_without_own_set_bonus = `${r.os}-piece`; if (r.ob != null) o.dps_change_with_own_set_bonus = change(r.ob); }
  if (r.u) o.source_unconfirmed = true;
  if (r.boe) o.bind_on_equip = true;
  if (r.k) o.rank14_pvp_not_in_bis = true;
  if (r.c) o.long_cooldown_not_in_bis = true;
  o.source = source(r);
  if (r.same) o.same_stats = r.same.map(s => ({ item: s.n, id: s.id, random_suffix_bonus_id: s.sx, wowhead: wowhead(s), source: source(s) }));
  return o;
}

// The raid buff values: the whole kit, then each slot's buffs against none in that slot, best first.
function raidBuffs(B) {
  const bound = b => (b.tb ? B.tie : B.te) / 100 * B.ref;
  return {
    how_to_read: "Simmed in the first set's gear. Each slot holds buffs only one of which counts; it is simmed with every default raid buff and debuff " +
      "and that slot cleared (none_dps), and each buff is added back alone: gain_dps is the buff's DPS over none. A slot is simmed again to " +
      `tie_break_error_pct (${B.tie}%) when two or more of its buffs land within one sim's error of its best and give different stats; ` +
      "within_error marks a gain within its sim's 95% interval (it reads ~0.0). no_effect: the sim gave exactly the DPS of none. " +
      "In a mana slot (mana: true) mana_per_s is the mana per second the buff adds over none, from spells and regeneration, consumables left out; " +
      "the page shows it instead of DPS. Judgement of the Crusader (other_baseline) is the rotation's own judgement, with and without Libram of " +
      "Fervor, against no Judgement of the Crusader at all; it stands for its worth whoever casts it. mana_used_per_s is the mana the rotation spends per second with the " +
      "default buffs, mana_gained_per_s what spells and regeneration give back (consumables left out), mana_gained_no_buffs_per_s the same with no buffs.",
    default_buffs_dps: B.ref, no_buffs_dps: B.none, raid_buffs_add_dps: r1(B.ref - B.none),
    mana_used_per_s: r1(B.use), mana_gained_per_s: r1(B.gain), mana_gained_no_buffs_per_s: r1(B.noneGain),
    target_error_pct: B.te, tie_break_error_pct: B.tie,
    slots: B.slots.map(s => ({ slot: s.n, none_dps: s.none, ...(s.tb ? { tie_break: true } : {}), ...(s.mana ? { mana: true } : {}),
      ...(s.ob ? { other_baseline: true } : {}),
      buffs: [...s.b].sort((a, c) => (c.m ?? c.g) - (a.m ?? a.g)).map(b => ({ buff: b.n, wowhead: `https://www.wowhead.com/forever/${b.wh}`, gain_dps: r1(b.g),
        ...(b.m != null ? { mana_per_s: Math.round(b.m * 100) / 100 } : {}),
        within_error: Math.abs(b.g) <= bound(b), ...(b.k ? { in_default_buffs: true } : {}), ...(b.tb ? { tie_break: true } : {}),
        ...(b.ne ? { no_effect: true } : {}), ...(b.note ? { note: b.note } : {}) })) })),
  };
}

// The consumable values, laid out like the raid buff values.
function consumables(B) {
  const bound = b => (b.tb ? B.tie : B.te) / 100 * B.ref;
  return {
    how_to_read: "Simmed in the first set's gear with the default raid buffs. Each slot holds consumables only one of which counts; it is simmed with " +
      "every default consumable and that slot cleared (none_dps), and each consumable is added back alone: gain_dps is its DPS over none. A slot " +
      `is simmed again to tie_break_error_pct (${B.tie}%) when two or more of its consumables land within one sim's error of its best and give ` +
      "different stats; within_error marks a gain within its sim's 95% interval (it reads ~0.0). no_effect: the sim gave exactly the DPS and mana of " +
      "none. In a mana slot (mana: true) mana_per_s is the mana per second the consumable adds over none, its own mana included, over the cap too; " +
      "the page shows it above the DPS change. simmed_as says how a slot was simmed when not like the rest: with the raid buff that overwrites its " +
      "stat off (that buff is a row of it, tagged Raid buff), or, for the mana potions (other_baseline, not in consumables_add_dps), with no " +
      "offensive potion and each mana potion drunk on cooldown. tags names the profession or world event a consumable needs, or marks a raid buff. " +
      "covered names the stats of an elixir, scroll or Juju that the default consumables or raid buffs already give, and by what; only the strongest of each counts. " +
      "A consumable whose stats count only in a raid (tagged with the raids) is simmed in that raid against a none of its own, with the gear's hit or " +
      "expertise 5% under its cap when its bonus is hit or expertise; its simmed_as says so. " +
      "mana_used_per_s is the mana the rotation spends per second with " +
      "the default consumables, mana_gained_per_s what it gains from every source, mana_gained_no_consumables_per_s the same with none. left_out " +
      "lists the consumables left out (defensive, no effect in the sim, or not taken by the weapon) and why.",
    default_consumables_dps: B.ref, no_consumables_dps: B.none, consumables_add_dps: r1(B.ref - B.none),
    mana_used_per_s: r1(B.use), mana_gained_per_s: r1(B.gain), mana_gained_no_consumables_per_s: r1(B.noneGain),
    target_error_pct: B.te, tie_break_error_pct: B.tie,
    slots: B.slots.map(s => ({ slot: s.n, none_dps: s.none, ...(s.tb ? { tie_break: true } : {}), ...(s.mana ? { mana: true } : {}),
      ...(s.ob ? { other_baseline: true } : {}), ...(s.sn ? { simmed_as: s.sn } : {}),
      consumables: [...s.b].sort((a, c) => (c.m ?? c.g) - (a.m ?? a.g)).map(b => ({ consumable: b.n, id: b.id,
        wowhead: `https://www.wowhead.com/forever/${b.wh}`, gain_dps: r1(b.g), ...(b.m != null ? { mana_per_s: Math.round(b.m * 100) / 100 } : {}),
        within_error: Math.abs(b.g) <= bound(b), ...(b.k ? { in_default_consumables: true } : {}), ...(b.tb ? { tie_break: true } : {}),
        ...(b.ne ? { no_effect: true } : {}), ...(b.tags ? { tags: b.tags } : {}), ...(b.cv ? { covered: b.cv } : {}),
        ...(b.oa ? { only_against: b.oa } : {}), ...(b.bs ? { simmed_as: b.bs } : {}), ...fight(b), ...(b.note ? { note: b.note } : {}) })) })),
    left_out: B.left,
  };
}

// The enchant values, laid out like the consumable values.
function enchants(B) {
  const bound = b => (b.tb ? B.tie : B.te) / 100 * B.ref;
  return {
    how_to_read: "Simmed in the first set's gear with the default consumables and raid buffs. Each slot is simmed with the gear's enchants and that " +
      "slot's enchant taken off (none_dps); each enchant the slot's item takes is put on alone: gain_dps is its DPS over none. A slot is simmed " +
      `again to tie_break_error_pct (${B.tie}%) when two or more of its enchants land within one sim's error of its best and give different ` +
      "stats; within_error marks a gain within its sim's 95% interval (it reads ~0.0). no_effect: the sim gave exactly the DPS and mana of none. " +
      "tags names the profession an enchant needs. fight marks the haste enchants, simmed in 180 ± 60 s fights; their haste_spread_dps is the " +
      `most their gain moves when the gear's haste moves by up to 1%, simmed to ±${B.be}%. Haste enchants with the same stats (same_number_as) ` +
      "share one gain, the mean of theirs, and the larger haste_spread_dps. An enchant with only_against works against that creature type " +
      "alone, and its gain is against it. left_out lists the enchants left out (a later phase, " +
      "a profession the build lacks, defensive, or no effect in the sim) and why.",
    gear_enchants_dps: B.ref, no_enchants_dps: B.none, enchants_add_dps: r1(B.ref - B.none),
    mana_used_per_s: r1(B.use), mana_gained_per_s: r1(B.gain), mana_gained_no_enchants_per_s: r1(B.noneGain),
    target_error_pct: B.te, tie_break_error_pct: B.tie,
    slots: B.slots.map(s => ({ slot: s.n, item: s.item, none_dps: s.none, ...(s.tb ? { tie_break: true } : {}),
      enchants: [...s.b].sort((a, c) => c.g - a.g).map(b => ({ enchant: b.n, effect_id: b.id,
        wowhead: `https://www.wowhead.com/forever/${b.wh}`, gain_dps: r1(b.g), within_error: Math.abs(b.g) <= bound(b),
        ...(b.k ? { on_the_gear: true } : {}), ...(b.tb ? { tie_break: true } : {}), ...(b.ne ? { no_effect: true } : {}),
        ...(b.tags ? { tags: b.tags } : {}), ...(b.oa ? { only_against: b.oa } : {}), ...fight(b), ...(b.hx != null ? { haste_spread_dps: b.hx } : {}),
        ...(b.sh ? { same_number_as: b.sh } : {}),
        ...(b.note ? { note: b.note } : {}) })) })),
    left_out: B.left,
  };
}

// The raid bosses: each set's changes against each boss.
function raids(R, labels) {
  const row = (r, isItem) => ({ ...(isItem ? { ...item(r), slot: r.sl, source: source(r) } : { consumable: r.n, id: r.id, wowhead: `https://www.wowhead.com/forever/${r.wh}`, slot: r.sl }),
    gain_dps: r.g, ...(r.gr ? { group: r.gr, group_gain_dps: r.gg } : {}), ...(r.o ? { replaces: r.o.n, replaces_id: r.o.id } : {}), ...(r.rp ? { gives_back: r.rp } : {}) });
  return {
    how_to_read: "Small changes to each set for one raid boss, simmed in that boss's fight: its creature type and family, its raid, and the 75th percentile " +
      `kill time on Warcraft Logs (${R.dates}), or the sim's own fight for it where fight_preset is true. Only items and consumables with a bonus against that boss ` +
      "or in that raid were tried, and ordinary items to give back hit or expertise. plain_dps is the set in the same fight with no creature type, family or zone (against Undead and Demon bosses it still casts Exorcism), set_dps the set as it is against the boss, " +
      "dps with the changes, and gain_against_boss dps - plain_dps, which counts what the set already wears against the boss; " +
      "gain_dps is what the changed set loses without that change alone, so the gains need not add up to dps - set_dps; swaps that need each other share a group, and group_gain_dps is what the set loses without all of it. Changes within 0.1% of DPS are left out. already_worn lists " +
      "the set's own items with a bonus against the boss: more_dps_here is what that bonus is worth there.",
    forever_commit: R.forever, target_error_pct: R.te,
    raids: R.raids.map(r => ({ raid: r.n, bosses: r.bosses.map(b => ({ boss: b.n, ...(b.ts ? { targets: b.ts.map(t => ({ name: t.n, creature_type: t.t, ...(t.f ? { creature_family: t.f } : {}) })) } : { creature_type: b.t, ...(b.f ? { creature_family: b.f } : {}) }),
      areas: b.a,
      fight_seconds: b.d, fight_variation_seconds: b.v, fight_preset: !!b.p, ...(b.note ? { note: b.note } : {}),
      sets: Object.fromEntries(b.sets.map((s, i) => [labels[i], s && { plain_dps: s.n, set_dps: s.b, dps: s.d, gain_against_boss: r1(s.d - s.n), items: s.items.map(x => row(x, true)),
        consumables: s.cons.map(x => row(x, false)),
        already_worn: s.worn.map(x => ({ ...item(x), slot: x.sl, source: source(x), more_dps_here: x.g })), wowsims_link: s.l }])) })) })),
  };
}

function exportPage(cfg, p) {
  const first = p.sets[0], L = p.lists;
  const eb = r1(p.sim.target / 100 * (L ? L.bestCap : first.dps));
  const firstIds = new Set(first.gear.map(g => g.id));
  const notesFile = cfg.export.notes && path.join(__dirname, cfg.export.notes);
  const notes = notesFile ? JSON.parse(fs.readFileSync(notesFile, "utf8")) : {};
  const out = {
    title: cfg.export.title,
    settings: JSON.parse(fs.readFileSync(path.join(ROOT, "inputs", cfg.export.settings), "utf8")),
    sim: { target_error_pct: p.sim.target, seed: p.sim.seed, error_bound_dps: eb },
    how_to_read: {
      bis: `BiS is the first set, ${first.label}. Every list measures against it.`,
      sets: `The page's gear sets, ${p.sets.map(s => s.label).join(" and ")}, each the best gear of its own search. dps_against_bis is a set's DPS against BiS; also_in_bis marks its items BiS wears too. character_stats are the sim's final stats in that gear with the build's raid buffs and consumables, as the sim's Character Stats panel shows them; wowsims_link opens the sim with that gear, buffs, consumables, encounter and rotation.`,
      slot_worth_dps: "BiS DPS (hit at the cap) less the DPS with the slot left empty.",
      fight: "Weapons and items, enchants and consumables with haste are simmed in 180 ± 60 s fights, which average out where the swing timer falls against the 8 s cooldowns as the fight ends; everything else in the spec's 180 ± 5 s. Their rows say so.",
      ...(L ? {
        lists: "Every item swapped alone into BiS, by slot, best first.",
        dps_change: "DPS against BiS with the gear's hit held at the hit cap, so an item's own hit plays no part; positive is a gain. Every list is sorted by it.",
        full_impact_change: "For items with hit: everything else 5% under the cap and the item's own hit on top, against the BiS piece on the same base.",
        within_error: `True when the change is within one sim's 95% confidence interval (±${eb} DPS), so it reads ~0.0.`,
        tie_break_error_pct: "From the gear search's tie break: the item and the BiS piece in tie_break_against were simmed to this ± (percent of DPS) in gears that differ only in them; dps_change is the gap, to 0.01.",
        same_stats: "Random-suffix items with the same stats, type and effects as the row's item, so the same DPS: the list shows them once. random_suffix_bonus_id is the suffix, which Wowhead takes as bonus=.",
        set_pieces: "A set piece is measured without its own set bonus; its set's bonus values are under set_bonuses. In a slot under own_set_bonus_slots, the BiS piece completes a bonus, and changes there are against that piece with the bonus counted out.",
      } : {}),
      ...(p.zone ? { zones: "Each raid's items against BiS there (BiS sims the same in both raids while it wears no zone item); no_zone is the item against BiS with no zone." } : {}),
      ...(p.mob ? {
        targets: "For each mob type or creature family, what BiS gains against it over BiS with no mob type or family (bis_gain_dps; includes_exorcism where the rotation also casts Exorcism), and each item against BiS on that target (vs_bis_on_target; a BiS item is 0), against BiS with no target type (with_target), and with no target type itself (no_target_type).",
      } : {}),
    },
    sets: p.sets.map((s, i) => ({ name: s.label, dps: s.dps, ...(i ? { dps_against_bis: s.vs } : {}), gear_hit_rating: s.hit, hit_cap_rating: s.cap,
      ...(s.expCap != null ? { gear_expertise_rating: r1(s.exp), expertise_cap_rating: r1(s.expCap) } : {}),
      gear: s.gear.map(g => ({ slot: g.slot, ...item(g), enchant: g.e || null, set: g.set || null,
        ...(i ? { also_in_bis: firstIds.has(g.id) } : { slot_worth_dps: L?.empty[slotKey(g.slot)] == null ? null : r1(L.bestCap - L.empty[slotKey(g.slot)]) }),
        source: source(g) })),
      ...(s.st ? { character_stats: Object.fromEntries(s.st.map(([, n, v, pc]) => [n + (pc ? " %" : ""), pc ? +v.toFixed(2) : r1(v)])),
        wowsims_link: s.link } : {}) })),
    lists: L ? {
      against: first.label, dps_hit_at_cap: L.bestCap,
      own_set_bonus_slots: Object.fromEntries(Object.entries(L.base).map(([k, b]) => [k, { measured_against: `${b.n} without its ${b.p}-piece bonus`,
        bonus_cost_dps: b.l, bonus_cost_full_impact: b.f }])),
      slots: Object.fromEntries(Object.entries(L.slots).map(([k, l]) => [k, l.map(r => listRow(r, L, eb))])),
      set_bonuses: setBonuses(L.sets, eb),
    } : null,
    zones: p.zone ? p.zone.raids.map(z => ({ raid: z.name, bis_gain_dps: z.gain, items: z.rows.map(r => ({ ...item(r), slot: r.sl, areas: r.a,
      effect: strip(r.e), source: source(r), ...cell(r), no_zone: cell(r.no) })) })) : null,
    targets: p.mob ? p.mob.groups.map(g => ({ against: g.name, kind: g.fam ? "creature family" : "mob type", bis_gain_dps: g.gain,
      ...(g.ex ? { includes_exorcism: true } : {}),
      items: g.rows.map(m => ({ ...item(m), ...(m.w ? { bis: true } : {}), slot: m.sl, effect: strip(m.e), effect_not_in_sim: !!m.nm,
        source: source(m), vs_bis_on_target: change(m.lt), with_target: cell(m.vs), no_target_type: cell(m.no) })) })) : null,
    raid_buffs: p.buffs ? raidBuffs(p.buffs) : null,
    consumables: p.consumes ? consumables(p.consumes) : null,
    enchants: p.enchants ? enchants(p.enchants) : null,
    ...(p.raids ? { raid_bosses: raids(p.raids, p.sets.map(s => s.label)) } : {}),
    dps_split: p.kit ? {
      how_to_read: "The first set's DPS and mana gain split into the gear alone (no raid buffs, consumables or enchants) and each group's share: its " +
        "gain averaged over every order the three could be added in, rounded so the parts add up to the total. without_dps is what taking the " +
        "group alone away from everything costs. Mana counts every source, consumables' own mana included.",
      total_dps: p.kit.total, gear_dps: p.kit.gear, total_mana_gain_per_s: p.kit.manaTotal, gear_mana_gain_per_s: p.kit.manaGear,
      mana_used_per_s: p.kit.use,
      parts: Object.fromEntries(Object.entries(p.kit.parts).map(([k, v]) => [{ buffs: "raid_buffs", consumes: "consumables", enchants: "enchants" }[k],
        { dps: v.dps, mana_gain_per_s: v.mana, without_dps: v.without }])),
    } : null,
    notes: Object.entries(notes).flatMap(([section, list]) => list.map(([title, text]) => ({ section, title: strip(title), text: strip(text) }))),
  };
  fs.writeFileSync(path.join(ROOT, "docs", cfg.export.file), JSON.stringify(out, null, 1) + "\n");
  console.log("exported", cfg.export.file + ":", p.sets.map(s => `${s.label} ${s.dps}`).join(", "),
    L ? `· ${Object.values(out.lists.slots).flat().length} slot rows, ${out.lists.set_bonuses.length} sets` : "");
}

fs.mkdirSync(path.join(ROOT, "docs"), { recursive: true });
for (const cfg of PAGES) if (d.pages[cfg.key]) exportPage(cfg, d.pages[cfg.key]);
