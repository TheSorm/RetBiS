// Builds page/bisdata.json, the compact data the tier 1 page is built from, from the runs under runs/ (scripts/run_t1.sh).
const fs = require("fs");
const path = require("path");
const ROOT = path.join(__dirname, "..");
// RUNS names another folder of runs, such as one that fills a rerun's unfinished side runs with older ones.
const N = process.env.RUNS || path.join(ROOT, "runs");
const REPO = process.env.FOREVER;
if (!REPO) throw new Error("set FOREVER to a WoWSims Forever checkout");
const db = require(REPO + "/assets/database/db.json");
const tips = require(REPO + "/assets/database/tooltips.json");
const byId = new Map(db.items.map(i => [i.id, i]));
const load = p => JSON.parse(fs.readFileSync(N + "/" + p + "/raid.swap.json", "utf8"));
const MAIN = process.env.MAIN || "swap";
const j = load(MAIN);
const ench = {};
for (const e of db.enchants || []) if (!ench[e.effectId]) ench[e.effectId] = e.name.replace(/^Enchant \w+ - /, "");
// An enchant as the page links it: its item (the Arcanum or armor kit itself, else the formula that teaches it, the
// database's recipeItemIds), whose Wowhead tooltip says what the enchant does and where it comes from, else its spell
// (a trainer's enchant has no formula); and an icon. The database's spell is often only the effect's aura, with an
// empty tooltip. One effect can be several slots' enchants (Greater Agility on bracers, gloves and boots), so the
// entry for the slot's item type wins. A formula's icon is a recipe note, so enchanting's own icon stands in for it.
const SLOT_TYPE = { head: 1, neck: 2, shoulder: 3, back: 4, chest: 5, wrist: 6, hands: 7, waist: 8, legs: 9, feet: 10, finger1: 11, finger2: 11,
  trinket1: 12, trinket2: 12, main_hand: 13, off_hand: 14, ranged: 15 };
const enchInfo = (effectId, slot) => {
  const all = (db.enchants || []).filter(e => e.effectId === +effectId);
  if (!all.length) return undefined;
  const t = SLOT_TYPE[slot];
  const e = all.find(x => x.type === t) || all.find(x => (x.extraTypes || []).includes(t)) || all[0];
  const recipe = !e.icon || /^inv_misc_note|^inv_enchant_formula|^inv_scroll/.test(e.icon);
  return { it: e.itemId || e.recipeItemIds?.[0], sp: e.spellId, ic: recipe ? "trade_engraving" : e.icon.toLowerCase() };
};
const r1 = x => Math.round(x * 10) / 10;
const q = id => { const i = byId.get(id); return i ? [i.quality, (i.scalingOptions && i.scalingOptions[0] && i.scalingOptions[0].ilvl) || 0] : [0, 0]; };
const row = r => {
  const [qq, il] = q(r.id);
  const o = { n: r.item, id: r.id, h: r.hit, l: r1(r.loss), q: qq, i: il, s: r.source || "" };
  if (r.full_loss != null) o.f = r1(r.full_loss);
  if (r.worn) { o.w = 1; if (r.hit > 0 && o.f == null) o.f = 0; }
  // A set piece whose own piece switches a bonus on is measured without it (prebis -own-bonus); os is that piece count
  // and ob the loss with the bonus on.
  if (r.own_set) { o.os = r.own_set; o.ob = r1(r.set_loss); }
  if (r.unconfirmed) o.u = 1; if (r.rank14) o.k = 1; if (r.rank_only) o.c = 1;
  { const si = setOfItem(byId.get(r.id)); if (si != null) o.st = si; }
  if (r.replaces) o.r = r.replaces; if (r.bonus) o.b = r.bonus; if (r.set) o.t = r.set; if (r.slot) o.sl = r.slot;
  return o;
};
const cell = r => r ? { l: r1(r.loss), f: r.full_loss != null ? r1(r.full_loss) : null, r: r.replaces || "" } : null;

// The set bonus values: a -set-values-only run where one exists, else the ones the swap run measured.
const setVals = fs.existsSync(N + "/set_values/raid.setvalues.json") ? JSON.parse(fs.readFileSync(N + "/set_values/raid.setvalues.json", "utf8")) : (j.set_bonuses || []);
// Each bonus's text from the game files' tooltips: the set's bonus spells by piece count, one count's spells joined.
const bonusText = (id, pieces) => ((tips.sets[id] || {}).b || []).filter(([p]) => p === pieces)
  .map(([, sp]) => (tips.spells[sp]?.d || []).map(x => typeof x === "string" ? x : String(x?.n?.fx?.b ?? x?.n?.v ?? "")).join("").replace(/\s+/g, " ").trim())
  .filter(Boolean).join(" ");
// A set's pieces: the database's items of that set, else the tooltip's piece list.
const setPieces = id => { const own = db.items.filter(i => i.setId === id); return own.length ? own : (tips.sets[id]?.p || []).map(p => byId.get(p) || { id: p }); };
// How many pieces of a set a paladin can wear at once: one main-hand weapon of a type paladins use, one shield or held
// off-hand item, and every piece that is not a weapon. Off-hand weapons, daggers and fist weapons need another class.
const PALADIN_WEAPONS = new Set([1, 4, 6, 9]); // axe, mace, polearm, sword
const wearable = pieces => {
  const weapons = pieces.filter(p => p.type === 13);
  const mainHand = weapons.some(p => PALADIN_WEAPONS.has(p.weaponType) && p.handType !== 3);
  const offHand = weapons.some(p => p.weaponType === 5 || p.weaponType === 7);
  return pieces.length - weapons.length + (mainHand ? 1 : 0) + (offHand ? 1 : 0);
};
// The piece a set shows as its icon: the chest, else the weapon, the head, the legs, else the first piece.
const mainPiece = pieces => [p => p.type === 5, p => p.type === 13 && p.handType !== 3, p => p.type === 1, p => p.type === 9]
  .map(f => pieces.find(f)).find(Boolean) || pieces[0];
// Bonuses a paladin cannot reach (a dual-wield set's) are left out, and a set with none left is dropped.
const sets = setVals.filter(v => v.bonuses.length).map(v => {
  const pieces = setPieces(v.id), max = wearable(pieces);
  const bonuses = v.bonuses.filter(b => b.pieces <= max);
  const main = mainPiece(pieces);
  // The pieces as the game's set tooltip lists them, and the other versions of a piece that count as it (crafted
  // Justice pieces stand for the token ones).
  const listed = (tips.sets[v.id]?.p || pieces.map(p => p.id)).map(id => ({ id, n: byId.get(id)?.name || "" }));
  return { n: v.set, id: v.id, w: v.worn, np: listed.length || undefined, mi: main?.id, mq: main?.quality, pc: listed, pv: tips.sets[v.id]?.v,
    b: bonuses.map(b => ({ p: b.pieces, v: b.room ? r1(b.worth) : null, d: bonusText(v.id, b.pieces) || undefined })),
    // The full set: every bonus with room, summed unrounded.
    t: r1(bonuses.reduce((s, b) => s + (b.room ? b.worth : 0), 0)), cut: v.bonuses.length - bonuses.length };
}).filter(v => v.b.length);
console.log("sets", sets.length, "· bonuses out of a paladin's reach:", sets.filter(v => v.cut).map(v => v.n + " " + v.cut).join(", ") || "none");
// A set's values by its id, and by its name for a set the sim registers without one.
const setIdx = new Map();
sets.forEach((v, i) => { if (v.id) setIdx.set("i" + v.id, i); if (!setIdx.has("n" + v.n)) setIdx.set("n" + v.n, i); });
const setOfItem = it => !it || !it.setName ? undefined : setIdx.get("i" + it.setId) ?? setIdx.get("n" + it.setName);
const out = {
  best: j.best_dps, bestCap: j.ref_at_cap, hit: j.gear_hit, cap: j.cap, target: j.target_error_pct, seed: j.seed,
  bis: j.best.map(b => { const [qq, il] = q(b.id); const si = setOfItem(byId.get(b.id)); return { st: si, slot: b.slot, n: b.item, id: b.id, h: b.hit, s: b.source, e: ench[b.enchant] || (b.enchant ? "enchant " + b.enchant : ""), ee: b.enchant ? enchInfo(b.enchant, b.slot) : undefined, q: qq, i: il }; }),
  slots: {}, empty: {},
};
// Set rows (prebis -set-rows) are left out: each set piece instead carries what its set's bonuses are worth.
for (const k of Object.keys(j.slots)) out.slots[k] = j.slots[k].filter(r => !r.bonus).map(row);
// The slots of BiS's own set, rerun with each set piece measured without its own bonus.
if (fs.existsSync(N + "/swap_justice_slots/raid.swap.json")) {
  const o = load("swap_justice_slots");
  if (o.ref_at_cap !== j.ref_at_cap) throw new Error("swap_justice_slots ran against other gear: " + o.ref_at_cap + " vs " + j.ref_at_cap);
  for (const k of Object.keys(o.slots)) out.slots[k] = o.slots[k].filter(r => !r.bonus).map(row);
  console.log("own-bonus slots", Object.keys(o.slots).join(","));
}
out.sets = sets;
for (const k of Object.keys(j.empty)) out.empty[k] = r1(j.empty[k]);

// Items the search's level filter kept out, and the zone and mob-type items, join their slot lists with their
// no-zone, no-mob-type rows.
const keyOf = new Map();
const extra = [];
for (const p of ["nolevel", "zone_none", "mob_none"]) {
  if (!fs.existsSync(N + "/" + p + "/raid.swap.json")) { console.log("missing", p); continue; }
  const x = load(p);
  for (const [k, l] of Object.entries(x.slots)) for (const r of l) if (!r.worn && !r.bonus && r.loss <= j.cutoff) { keyOf.set(r.id + ":" + (r.bonus || 0), k); extra.push(r); }
}
let added = 0;
for (const r of extra) {
  const k = keyOf.get(r.id + ":" + (r.bonus || 0));
  if (!out.slots[k]) out.slots[k] = [];
  if (out.slots[k].some(x => x.id === r.id && (x.b || 0) === (r.bonus || 0))) continue;
  out.slots[k].push(row(r)); added++;
}
// A set row that only switches a bonus down past the set's top one (a sixth Justice piece shown with five) sims the
// same as the item's own row; it is left out.
for (const k of Object.keys(out.slots)) {
  const plain = new Map(out.slots[k].filter(r => !r.b).map(r => [r.id, r]));
  out.slots[k] = out.slots[k].filter(r => !r.b || !plain.has(r.id) || Math.abs(plain.get(r.id).l - r.l) >= 0.05 || plain.get(r.id).w);
}
// A slot whose BiS piece is measured without its own bonus is measured against that: every row's change is against
// the BiS piece with the bonus counted out, so the piece reads 0.0 and the bonus stands beside it like any other set's.
out.base = {};
for (const [k, l] of Object.entries(out.slots)) {
  const w = l.find(r => r.w && r.os);
  if (!w) continue;
  const sl = w.l, sf = w.f;
  out.base[k] = { n: w.n, p: w.os, l: sl, f: sf };
  for (const r of l) {
    r.l = r1(r.l - sl);
    if (r.ob != null) r.ob = r1(r.ob - sl);
    if (r.f != null) r.f = sf != null ? r1(r.f - sf) : undefined;
    if (r.w && !r.h) delete r.f;
  }
}
// Best first. A change within one sim's error bound of 0 ties with BiS, and BiS goes first among its ties.
const EB = j.target_error_pct / 100 * j.ref_at_cap;
const sortKey = r => Math.abs(r.l) <= EB ? 0 : r.l;
for (const k of Object.keys(out.slots)) out.slots[k].sort((a, b) => sortKey(a) - sortKey(b) || (b.w || 0) - (a.w || 0) || a.l - b.l);
out.hitItems = Object.entries(out.slots).flatMap(([k, l]) => l.filter(r => r.h > 0).map(r => ({ ...r, sl: k })))
  .sort((a, b) => (a.f ?? 0) - (b.f ?? 0) || a.l - b.l);
console.log("added to slot lists", added, "hit items", out.hitItems.length);

// Zone section.
const AREA = { 1: "Forest and Grassland", 2: "Mountainous", 7: "Haunted", 8: "Cavernous", 6: "Wasteland" };
const STAT = { 0: "Strength", 1: "Agility", 2: "Stamina", 3: "Intellect", 4: "healing", 5: "spell damage", 12: "Spell Piercing", 13: "Spirit", 14: "Attack Power", 17: "hit rating", 18: "crit rating", 23: "block rating", 31: "mana per 5 sec" };
const statText = st => Object.entries(st || {}).filter(([k]) => k !== "15").map(([k, v]) => `+${v} ${STAT[k] || "stat " + k}`).join(", ");
const zoneEffect = it => {
  const t = (tips.items[it.id]?.e || []).map(e => (tips.spells[e[1]]?.d || []).join(" ")).filter(s => /area/i.test(s)).join(" ");
  if (t) return t;
  const as = (it.scalingOptions[0].areaStats || []).map(a => `${statText(a.stats)} in ${AREA[a.areaType] || "area " + a.areaType} areas`).join("; ");
  return as;
};
const Z = {};
for (const [z, p] of [["hy", "zone_hyjal"], ["bd", "zone_barrow"], ["no", "zone_none"]]) if (fs.existsSync(N + "/" + p + "/raid.swap.json")) Z[z] = load(p);
const zrows = {};
for (const [z, x] of Object.entries(Z)) for (const [k, l] of Object.entries(x.slots)) for (const r of l) if (!r.worn) (zrows[r.id] ??= { id: r.id, key: k, raw: {} }).raw[z] = r;
out.zone = Object.values(zrows).map(zr => {
  const it = byId.get(zr.id); const [qq, il] = q(zr.id); const first = Object.values(zr.raw)[0];
  const o = { n: it.name, id: zr.id, q: qq, i: il, sl: zr.key, h: first.hit || 0, a: (it.areaTypes || []).map(x => AREA[x] || x).join(", "), e: zoneEffect(it), s: first.source || "" };
  if (first.unconfirmed) o.u = 1;
  for (const z of ["hy", "bd", "no"]) o[z] = cell(zr.raw[z]);
  return o;
}).sort((a, b) => Math.min(a.hy?.l ?? 999, a.bd?.l ?? 999) - Math.min(b.hy?.l ?? 999, b.bd?.l ?? 999));
// What BiS gains in each raid over no zone (it wears no zone item, so this stays 0 until it does).
out.zoneGain = Object.fromEntries(["hy", "bd"].filter(z => Z[z] && Z.no).map(z => [z, r1(Z[z].ref_at_cap - Z.no.ref_at_cap)]));
console.log("zone rows", out.zone.length);

// Mob-type and creature-family section.
const MOB = { 1: "Beast", 2: "Demon", 3: "Dragonkin", 4: "Elemental", 5: "Giant", 6: "Humanoid", 7: "Mechanical", 8: "Undead" };
const FAMILY = ["Unknown", "Naga", "Satyr", "Aquatic", "EarthElemental", "FireElemental", "MountainGiant", "Swine", "Plant", "Troll", "Orc", "Ogre",
  "Wolf", "Worgen", "Murloc", "Furbolg", "Dwarf", "Dinosaur", "Serpentine", "Elf", "Winged"];
const spaced = s => s.replace(/([a-z])([A-Z])/g, "$1 $2");
// Each item against no mob type and no family: the mob-type side run, else the main and no-level runs, which use the same target.
const noneOf = new Map();
for (const p of ["mob_none", "nolevel", MAIN]) if (fs.existsSync(N + "/" + p + "/raid.swap.json"))
  for (const l of Object.values(load(p).slots)) for (const r of l) if (!r.worn && !r.bonus && !noneOf.has(r.id)) noneOf.set(r.id, r);
const part = x => typeof x === "string" ? x : String(x?.n?.fx?.b ?? x?.n?.v ?? "");
const tipLines = it => (tips.items[it.id]?.e || []).map(e => (tips.spells[e[1]]?.d || []).map(part).join("").replace(/\s+/g, " ").trim()).filter(Boolean);
const plural = { Beast: "Beasts", Demon: "Demons", Dragonkin: "Dragonkin", Elemental: "Elementals", Giant: "Giants", Humanoid: "Humanoids", Mechanical: "Mechanical", Undead: "Undead" };
const runs = [
  ...Object.entries(MOB).map(([t, name]) => ({ p: "mob_" + name, label: name, effect: it => {
    const m = (it.scalingOptions[0].mobTypeStats || []).filter(e => e.mobTypes.includes(+t)).map(e => statText(e.stats)).join(", ");
    // Beside a stat bonus, the tooltip lines that name the type say what else the item does against it.
    const tip = tipLines(it).filter(l => new RegExp(name + "|" + plural[name], "i").test(l)).join(" ");
    return [m ? `${m} against ${name}` : "", tip].filter(Boolean).join(". ");
  } })),
  // A family item says what it does against the family in its effect, whatever word the tooltip uses for it.
  ...FAMILY.slice(1).map(f => ({ p: "family_" + f, label: spaced(f), family: 1, effect: it => tipLines(it).join(" ") })),
];
// One group per target: what BiS gains against it over BiS with no mob type or family (gain), and each item against BiS
// on that target (lt), BiS items included. vs is the same row against BiS with no target, and no the item with no target.
const refNone = load("mob_none").ref_at_cap;
out.mob = [];
out.mobGroups = [];
for (const run of runs) {
  if (!fs.existsSync(N + "/" + run.p + "/raid.swap.json")) continue;
  const x = load(run.p);
  const gain = x.ref_at_cap - refNone;
  for (const [k, l] of Object.entries(x.slots)) for (const r of l) {
    const it = byId.get(r.id); const [qq, il] = q(r.id);
    const none = r.worn ? null : noneOf.get(r.id);
    const o = { n: it.name, id: r.id, q: qq, i: il, sl: k, h: r.hit || 0, mt: run.label, e: run.effect(it), s: r.source || "",
      vs: { l: r1(refNone - r.dps), r: r.replaces || "" }, lt: r1(x.ref_at_cap - r.dps),
      no: r.worn ? { l: 0 } : none ? { l: r1(none.loss), r: none.replaces || "" } : null };
    if (run.family) o.fam = 1;
    if (r.worn) o.w = 1;
    // The bonus changes nothing in the sim when the item gains no more against its target than against none.
    if (none && Math.abs(r.loss - none.loss) < 1) o.nm = 1;
    if (r.unconfirmed) o.u = 1;
    if (r.worn || o.vs.l <= j.cutoff) out.mob.push(o);
  }
  out.mobGroups.push({ mt: run.label, ...(run.family ? { fam: 1 } : {}), gain: r1(gain) });
}
// Within a target, best first against BiS on it; a change within one sim's error of BiS ties with it, and BiS goes first.
// Targets with BiS's biggest gain first, then those with the best item; a target no item is listed for is left out.
const tieT = r => Math.abs(r.lt) <= EB ? 0 : r.lt;
out.mob.sort((a, b) => tieT(a) - tieT(b) || (b.w || 0) - (a.w || 0) || a.lt - b.lt);
const bestT = new Map();
for (const r of out.mob) if (!bestT.has(r.mt)) bestT.set(r.mt, r.lt);
out.mobGroups = out.mobGroups.filter(g => bestT.has(g.mt)).sort((a, b) => b.gain - a.gain || bestT.get(a.mt) - bestT.get(b.mt) || a.mt.localeCompare(b.mt));
console.log("mob rows", out.mob.length);

// The best set without the tier 1 (Sentinel token) pieces: its own search (-exclude), gear only.
if (fs.existsSync(N + "/no_tier1_search/report.md") && fs.existsSync(N + "/no_tier1_search/raid.gear.json")) {
  const rep = fs.readFileSync(N + "/no_tier1_search/report.md", "utf8");
  const hd = rep.match(/\(`raid`\): ([\d.]+) DPS, gear hit (\d+) of (\d+)/);
  const gearTable = rep.split("## Phase 1 raids")[1].split("List cutoff")[0];
  const rows = [...gearTable.matchAll(/^\| (\w+) \| (.+) \((\d+)\) \| (.*) \|$/gm)];
  const g = JSON.parse(fs.readFileSync(N + "/no_tier1_search/raid.gear.json", "utf8")).items;
  const bisIds = new Set(out.bis.map(b => b.id));
  out.noT1 = { dps: +hd[1], hit: +hd[2], cap: +hd[3], gear: rows.map(([, slot, n, id], i) => {
    const it = byId.get(+id); const [qq, il] = q(+id); const e = g[i] && g[i].id === +id ? g[i].enchant : undefined;
    const hit = (it.scalingOptions?.[0]?.stats?.["17"]) || 0;
    return { slot, n, id: +id, q: qq, i: il, h: hit, s: rows[i][4], e: ench[e] || (e ? "enchant " + e : ""), ee: e ? enchInfo(e, slot) : undefined, same: bisIds.has(+id) ? 1 : 0, set: it.setName || "" };
  }) };
  console.log("no T1", out.noT1.dps, out.noT1.gear.length);
}
// A shirt or tabard has no stats, so no run picks one; both sets wear these. Neither is in the database: the name,
// quality and item level are Wowhead Forever's.
const LOOKS = [{ slot: "shirt", id: 221316, n: "Premo's Poise-Demanding Uniform", i: 55 }, { slot: "tabard", id: 5976, n: "Guild Tabard", i: 1 }];
for (const g of LOOKS) {
  const o = { slot: g.slot, n: g.n, id: g.id, q: 1, i: g.i, h: 0, s: "", e: "" };
  if (!out.bis.some(b => b.slot === g.slot)) out.bis.push(o);
  if (out.noT1 && !out.noT1.gear.some(b => b.slot === g.slot)) out.noT1.gear.push({ ...o, same: 1, set: "" });
}
// An item's source with its names linked to Wowhead Forever: the bosses, zones, quests, vendors and crafts of the
// item's own sources in the database, else any zone, NPC or reputation faction of that exact name. Bracketed notes
// stay text. Returned as [text] and [text, url] runs, or nothing when no name has a link.
const WH = "https://www.wowhead.com/forever/";
const PROF = { 1: "Alchemy", 2: "Blacksmithing", 3: "Enchanting", 4: "Engineering", 5: "Herbalism", 8: "Leatherworking", 9: "Mining", 10: "Skinning", 11: "Tailoring" };
const zoneById = new Map(db.zones.map(z => [z.id, z])), npcById = new Map(db.npcs.map(n => [n.id, n]));
const zoneByName = new Map(db.zones.map(z => [z.name, z.id])), factionByName = new Map(db.factions.map(f => [f.name, f.id]));
const npcByName = new Map(); for (const n of db.npcs) if (!npcByName.has(n.name)) npcByName.set(n.name, n.id);
// The tier 1 tokens a "Sentinel token" piece is bought with, by the piece's item type. The database has no tokens;
// these are Wowhead Forever's "Corrupted <slot> of the Sentinel" items (Paladin, Rogue and Priest).
const SENTINEL_TOKEN = { 1: 279032, 3: 279029, 5: 279025, 7: 279035, 9: 279038, 10: 279041 };
function srcLinks(id, label) {
  const own = new Map();
  const tierToken = SENTINEL_TOKEN[byId.get(id)?.type];
  if (tierToken && /Sentinel token/.test(label || "")) own.set("Sentinel token", WH + "item=" + tierToken);
  for (const s of byId.get(id)?.sources || []) {
    if (s.drop?.npcId && npcById.has(s.drop.npcId)) own.set(npcById.get(s.drop.npcId).name, WH + "npc=" + s.drop.npcId);
    if (s.drop?.zoneId > 0 && zoneById.has(s.drop.zoneId)) own.set(zoneById.get(s.drop.zoneId).name, WH + "zone=" + s.drop.zoneId);
    if (s.quest?.id) own.set(s.quest.name, WH + "quest=" + s.quest.id);
    if (s.crafted?.spellId && PROF[s.crafted.profession]) own.set(PROF[s.crafted.profession], WH + "spell=" + s.crafted.spellId);
    if (s.soldBy?.npcId) own.set(s.soldBy.npcName, WH + "npc=" + s.soldBy.npcId);
  }
  const look = t => own.get(t) || (zoneByName.has(t) ? WH + "zone=" + zoneByName.get(t) : npcByName.has(t) ? WH + "npc=" + npcByName.get(t)
    : factionByName.has(t) ? WH + "faction=" + factionByName.get(t) : null);
  const runs = [];
  const text = t => { if (!t) return; const last = runs[runs.length - 1]; if (last && last.length === 1) last[0] += t; else runs.push([t]); };
  let depth = 0, buf = "";
  // A run of text between separators: linked when its name is known; a reputation keeps its standing unlinked.
  const token = () => {
    const [, lead, core, tail] = buf.match(/^(\s*)(.*?)(\s*)$/s);
    buf = "";
    let url = core && look(core), name = core, rest = "";
    const rep = !url && core.match(/^(.*) (Exalted|Revered|Honored|Friendly)$/);
    if (rep && factionByName.has(rep[1])) { url = WH + "faction=" + factionByName.get(rep[1]); name = rep[1]; rest = " " + rep[2]; }
    text(lead);
    if (url) runs.push([name, url]); else text(name);
    text(rest + tail);
  };
  const split = s => {
    for (const ch of s) {
      if (ch === "(") { if (!depth) token(); depth++; text(ch); }
      else if (ch === ")") { depth--; text(ch); }
      else if (depth) text(ch);
      else if (",;:".includes(ch)) { token(); text(ch); }
      else buf += ch;
    }
    token();
  };
  // The item's own source names first, whole, since a quest name can hold a colon or a comma ("WANTED: Otto and
  // Falconcrest"); the text between them splits at the separators.
  const names = [...own.keys()].filter(Boolean).sort((a, b) => b.length - a.length);
  let rest = label || "";
  for (;;) {
    let at = -1, hit = "";
    for (const n of names) { const i = rest.indexOf(n); if (i >= 0 && (at < 0 || i < at)) { at = i; hit = n; } }
    if (at < 0) break;
    split(rest.slice(0, at));
    runs.push([hit, own.get(hit)]);
    rest = rest.slice(at + hit.length);
  }
  split(rest);
  return runs.some(r => r.length === 2) ? runs : undefined;
}
// Sources from a newer database (prebis -sources-out, runs/sources.json) replace the ones the runs recorded, with no new
// sims: an item that gained a source is no longer unconfirmed. A Justice piece keeps "Sentinel token" beside its boss.
const SOURCES = path.join(N, "sources.json");
if (fs.existsSync(SOURCES)) {
  const now = JSON.parse(fs.readFileSync(SOURCES, "utf8"));
  const rows = [...out.bis, ...(out.noT1 ? out.noT1.gear : []), ...Object.values(out.slots).flat(), ...out.hitItems, ...out.zone, ...out.mob];
  let changed = 0;
  for (const r of rows) {
    const n = now[r.id];
    if (!n) continue;
    const label = r.id >= 280925 && r.id <= 280942 && !/Sentinel token/.test(n.label) ? n.label + "; Sentinel token" : n.label;
    if (label !== r.s) changed++;
    r.s = label;
    if (n.unconfirmed) r.u = 1; else delete r.u;
  }
  console.log("sources from", path.basename(SOURCES), "·", changed, "rows changed");
}
// A dropped item that binds on equip (dungeon, raid, open-world or world drop) can also be bought: boe marks it.
for (const r of [...out.bis, ...(out.noT1 ? out.noT1.gear : []), ...Object.values(out.slots).flat(), ...out.hitItems, ...out.zone, ...out.mob]) {
  if (byId.get(r.id)?.bindType === 2 && /^(Dungeon|Raid|Drop|World [Dd]rop)/.test(r.s || "")) r.boe = 1;
}
// Items no character can get (inputs/unobtainable.txt) are left out of every list; the runs may still have ranked them.
const gone = new Set(fs.readFileSync(path.join(ROOT, "inputs", "unobtainable.txt"), "utf8").split(/[\s,]+/).filter(Boolean).map(Number));
for (const k of Object.keys(out.slots)) out.slots[k] = out.slots[k].filter(r => !gone.has(r.id));
out.hitItems = out.hitItems.filter(r => !gone.has(r.id));
out.zone = out.zone.filter(r => !gone.has(r.id));
out.mob = out.mob.filter(r => !gone.has(r.id));
if ([...out.bis, ...(out.noT1 ? out.noT1.gear : [])].some(r => gone.has(r.id))) throw new Error("a best set wears an unobtainable item: rerun it");
console.log("left out as unobtainable", [...gone].join(","));
// Each shown item's source as one category and one link, stored once per item as [category, url]: the page shows the
// category, links it to the source that names where the item comes from, and keeps the full source for its hover text.
// A bound-on-equip drop is "BoE" wherever it drops; a reputation or vendor item bought with honor is "PvP".
const category = r => {
  const s = r.s || "";
  if (r.u || /^Source unconfirmed/.test(s)) return "Unknown";
  if (r.boe) return "BoE";
  if (/^Raid/.test(s)) return "Raid";
  if (/^Dungeon/.test(s)) return "Dungeon";
  if (/(^|; )PvP/.test(s)) return "PvP";
  if (/^Rep:/.test(s)) return "Reputation";
  if (/^Quest/.test(s)) return "Quest";
  if (/^Crafted/.test(s)) return "Crafted";
  if (/^Vendor/.test(s)) return "Vendor";
  if (/^(Drop|World [Dd]rop)/.test(s)) return "Drop";
  return "Other";
};
// The link a category opens: the first of the source's links of the kinds that category prefers, else its first link.
// A tier token comes before its boss, since the token's page names both the boss and the pieces it buys.
const LINK_ORDER = { Raid: ["item", "npc", "quest", "zone"], Dungeon: ["npc", "zone"], Drop: ["npc", "zone"], BoE: ["npc", "zone"],
  PvP: ["faction", "npc"], Reputation: ["faction", "npc"], Quest: ["quest", "npc"], Crafted: ["spell"], Vendor: ["npc"] };
const pickLink = (cat, runs) => {
  const urls = (runs || []).filter(x => x.length === 2).map(x => x[1]);
  for (const kind of LINK_ORDER[cat] || []) { const u = urls.find(u => u.startsWith(WH + kind + "=")); if (u) return u; }
  return urls[0];
};
out.srcc = {};
const cats = {};
for (const r of [...out.bis, ...(out.noT1 ? out.noT1.gear : []), ...Object.values(out.slots).flat(), ...out.zone, ...out.mob]) {
  if (r.id in out.srcc) continue;
  const c = category(r), u = pickLink(c, srcLinks(r.id, r.s));
  out.srcc[r.id] = u ? [c, u] : [c];
  cats[c] = (cats[c] || 0) + 1;
}
console.log("source categories", Object.entries(cats).map(([c, n]) => c + " " + n).join(", "),
  "· unlinked", Object.values(out.srcc).filter(x => x.length < 2).length);
fs.writeFileSync(path.join(__dirname, "bisdata.json"), JSON.stringify(out));
