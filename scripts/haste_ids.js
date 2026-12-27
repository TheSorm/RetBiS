// The ids the haste step (scripts/run.sh haste) sims again in 180 ± 60 s fights: weapons and every item, enchant and
// consumable that changes the player's speed. In ± 5 s fights the swing timer's place against the 8 s cooldowns at
// the fight's end moves their value by up to 4 DPS (user, 2026-12-27).
//   node scripts/haste_ids.js items                      item ids with haste: rating, or an equip, use or proc aura
//   node scripts/haste_ids.js enchants                   enchant effect ids with haste
//   node scripts/haste_ids.js consumables                consumable item ids with haste, and the Manual Crowd Pummeler
//   node scripts/haste_ids.js rows <list> <step>...      the weapons and haste items those rankings rank, and the BiS
//                                                        piece of each slot they are in; nothing when there are none
const fs = require("fs");
const path = require("path");
const FOREVER = process.env.FOREVER;
if (!FOREVER) throw new Error("set FOREVER to a WoWSims Forever checkout");
const ROOT = path.join(__dirname, "..");

// Spells with an aura that speeds the player up: melee, ranged or cast speed. A slow has negative base points; a zone
// bonus (the Natural flasks) has none in the spell.
const SPEED = /Aura: dbcenums\.(A_MOD_ATTACKSPEED|A_MOD_MELEE_HASTE_3|A_MOD_MELEE_RANGED_HASTE_2|A_MOD_CASTING_SPEED_NOT_STACK|A_MOD_RANGED_HASTE)\b/;
const speedSpells = new Set();
for (const line of fs.readFileSync(path.join(FOREVER, "sim/core/spelldata/spells_auto_gen.go"), "utf8").split("\n")) {
  const id = line.match(/SpellID: (\d+),/);
  if (!id || !SPEED.test(line)) continue;
  const bp = line.match(/BasePoints: (-?\d+)/);
  if (!bp || +bp[1] > 0) speedSpells.add(+id[1]);
}
const db = JSON.parse(fs.readFileSync(path.join(FOREVER, "assets/database/db.json"), "utf8"));
const HASTE_RATING = 19, PSEUDO = [20, 21, 22];
const buffs = x => (x.itemEffects || []).map(e => e.buffId);

const items = () => db.items.filter(i => i.scalingOptions?.[0]?.stats?.[HASTE_RATING] > 0 || buffs(i).some(b => speedSpells.has(b))).map(i => i.id);
const enchants = () => db.enchants.filter(e => PSEUDO.some(k => e.unitStats?.pseudoStats?.[k] > 0) || e.unitStats?.stats?.[HASTE_RATING] > 0 ||
  [e.spellId, ...(e.applySpellIds || [])].some(s => speedSpells.has(s))).map(e => e.effectId);
// The Manual Crowd Pummeler is the consumable page's swap row (prebis -swap-set).
const MCP = 9449;
const consumables = () => [...db.consumables.filter(c => [...(c.effectIds || []), ...buffs(c)].some(s => speedSpells.has(s))).map(c => c.id), MCP];

function rows(list, steps) {
  const pool = fs.readFileSync(path.join(ROOT, "scripts/lists", list + ".sh"), "utf8").match(/^POOL=(\w+)/m)[1];
  const haste = new Set(items());
  const ids = new Set();
  for (const step of steps) {
    const f = path.join(ROOT, "runs", list, step, pool + ".swap.json");
    if (!fs.existsSync(f)) continue;
    for (const [k, l] of Object.entries(JSON.parse(fs.readFileSync(f, "utf8")).slots)) {
      const hits = l.filter(r => !r.worn && (k === "main_hand" || haste.has(r.id)));
      if (!hits.length) continue;
      for (const r of hits) ids.add(r.id);
      // The slot's BiS piece, so the run measures it too: a set piece's own bonus moves every row of its slot.
      for (const r of l) if (r.worn) ids.add(r.id);
    }
  }
  return [...ids];
}

const [kind, ...args] = process.argv.slice(2);
const out = { items, enchants, consumables, rows: () => rows(args[0], args.slice(1)) }[kind];
if (!out) throw new Error("kind: items, enchants, consumables or rows");
process.stdout.write(out().join(","));
