// The game data the page's rows are built from: the Forever checkout's item database and tooltips (FOREVER), and the
// helpers that read them.
const REPO = process.env.FOREVER;
if (!REPO) throw new Error("set FOREVER to a WoWSims Forever checkout");
const db = require(REPO + "/assets/database/db.json");
const tips = require(REPO + "/assets/database/tooltips.json");
const byId = new Map(db.items.map(i => [i.id, i]));

const r1 = x => Math.round(x * 10) / 10;
const r2 = x => Math.round(x * 100) / 100;

const suffixById = new Map(db.randomSuffixes.map(s => [s.id, s]));
// A random-suffix item's suffix, by the name the run gives it ("Masterwork Cape of the Tiger"): the id of its item bonus
// list, which Wowhead takes as bonus=. No two suffixes of one item share a name.
const suffixOf = (it, name) => it && name && name !== it.name ?
  (it.randomSuffixOptions || []).find(o => name === it.name + " " + suffixById.get(o)?.name) : undefined;
// Every row of the page starts as the item: its name, id, quality (q), item level (i) and, for a random-suffix item, its
// suffix (sx). name is the run's name for it, which carries the suffix.
const itemBase = (id, name) => {
  const it = byId.get(id);
  const o = { n: name ?? it?.name, id, q: it?.quality ?? 0, i: it?.scalingOptions?.[0]?.ilvl ?? 0 };
  const sx = suffixOf(it, name);
  if (sx) o.sx = sx;
  return o;
};
// What a random-suffix item does, as text two items match on when they are the same to the sim: its type, weapon
// damage and speed, effects and set, and its stats with the suffix's added as the sim adds them
// (core.ItemEquipmentBaseStats: each allocation times the item's random property points, rounded).
function suffixStatsKey(id, sx) {
  const it = byId.get(id), so = it.scalingOptions[0], s = suffixById.get(sx);
  const stats = { ...so.stats };
  (s.unitStats?.stats || []).forEach((a, k) => { if (a) stats[k] = (stats[k] || 0) + Math.round(a * so.randPropPoints / 10000); });
  const { id: _, name, ...suffix } = s;
  return JSON.stringify([it.type, it.weaponType, it.handType, it.weaponSpeed, so.weaponDamageMin, so.weaponDamageMax, so.reducedCasterWeaponDamage,
    it.itemEffects, it.effectStats, it.setId, Object.entries(stats).filter(([, v]) => v).sort(([a], [b]) => a - b), suffix.unitStats?.pseudoStats, suffix.equipSpells, suffix.reducedCasterDps]);
}
// Rings and trinkets share one slot list each.
const slotKey = s => s.startsWith("finger") ? "rings" : s.startsWith("trinket") ? "trinkets" : s;

// An enchant as the page shows it: its name (e) and link (ee). The link is an item that is the enchant itself (an
// Arcanum or armor kit), else the enchanting spell ("Enchant Necklace - Spell Power", the database's applySpellIds),
// and an icon. The database's spellId is often only the effect's aura (Crusader's is Holy Strength), so it is only the
// fallback. One effect can be several slots' enchants (Greater Agility on bracers, gloves and boots), so the entry for
// the slot's item type wins. A formula's icon is a recipe note, so enchanting's own icon stands in for it.
const SLOT_TYPE = { head: 1, neck: 2, shoulder: 3, back: 4, chest: 5, wrist: 6, hands: 7, waist: 8, legs: 9, feet: 10, finger1: 11, finger2: 11,
  trinket1: 12, trinket2: 12, main_hand: 13, off_hand: 14, ranged: 15 };
function enchant(effectId, slot) {
  if (!effectId) return { e: "" };
  const all = (db.enchants || []).filter(e => e.effectId === +effectId);
  if (!all.length) return { e: "enchant " + effectId };
  const t = SLOT_TYPE[slot];
  const e = all.find(x => x.type === t) || all.find(x => (x.extraTypes || []).includes(t)) || all[0];
  const recipe = !e.icon || /^inv_misc_note|^inv_enchant_formula|^inv_scroll/.test(e.icon);
  return { e: all[0].name.replace(/^Enchant \w+ - /, ""),
    ee: { it: e.itemId, sp: e.applySpellIds?.[0] || e.spellId, ic: recipe ? "trade_engraving" : e.icon.toLowerCase() } };
}

// A tooltip description's text: its parts are text, or numbers the tooltip fills in.
const descText = d => (d || []).map(x => typeof x === "string" ? x : String(x?.n?.fx?.b ?? x?.n?.v ?? "")).join("").replace(/\s+/g, " ").trim();
// The item's effect lines from its tooltip.
const tipLines = it => (tips.items[it.id]?.e || []).map(e => descText(tips.spells[e[1]]?.d)).filter(Boolean);
// Each bonus's text from the game files' tooltips: the set's bonus spells by piece count, one count's spells joined.
const bonusText = (setId, pieces) => ((tips.sets[setId] || {}).b || []).filter(([p]) => p === pieces)
  .map(([, sp]) => descText(tips.spells[sp]?.d)).filter(Boolean).join(" ");
// A set's pieces: the database's items of that set, else the tooltip's piece list.
const setPieces = id => { const own = db.items.filter(i => i.setId === id); return own.length ? own : (tips.sets[id]?.p || []).map(p => byId.get(p) || { id: p }); };
// The piece of its set an item counts as in a Wowhead pcs list: the set's tooltip lists one version of each piece, and
// the others (crafted Justice pieces, vendor Soulforge pieces) count as it.
const pcsId = id => +(tips.sets[byId.get(id)?.setId]?.v?.[id] ?? id);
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

// An item's stats as text ("+10 Strength, +5 hit rating"), its stat 15 left out.
const STAT = { 0: "Strength", 1: "Agility", 2: "Stamina", 3: "Intellect", 4: "healing", 5: "spell damage", 12: "Spell Piercing", 13: "Spirit",
  14: "Attack Power", 17: "hit rating", 18: "crit rating", 23: "block rating", 31: "mana per 5 sec" };
const statText = st => Object.entries(st || {}).filter(([k]) => k !== "15").map(([k, v]) => `+${v} ${STAT[k] || "stat " + k}`).join(", ");

module.exports = { db, tips, byId, r1, r2, itemBase, suffixStatsKey, slotKey, enchant, tipLines, bonusText, setPieces, pcsId, wearable, mainPiece, statText };
