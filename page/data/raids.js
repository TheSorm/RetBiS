// A page's raid bosses (prebis -boss-sets, runs/<run>/<pool>.bosses.json): what changes in each gear set against each
// boss, in the fights of inputs/<fights>:
//   te, forever  each sim's ± in percent of DPS, and the Forever version they ran on
//   raids        each raid's name, its zone on Warcraft Logs (lz) and its bosses, in the fights file's order, each { n name, np its Wowhead npc ids, ic its portrait, t creature type,
//                a the areas its place in the raid counts as,
//                f family, or ts instead of both, the { n name, t, f } of each creature of a boss with phases, d and v the fight's length and its ± in seconds, p whether the sim's own fight for it ran,
//                note, sets }; sets holds one entry per gear set, null while its run has none: { n the set's DPS in
//                the same fight with no creature type, family or zone (Exorcism still cast where the boss allows it), b its DPS against the boss as it is, d its DPS with the changes, eb the error bound, l the WoWSims link, items, cons }
//   worn         the set's own items whose bonus counts against the boss, g what that bonus is worth there
//   items, cons  the changes, most worth first: the item row, its slot (sl), g what the set loses without it, gr and gg the
//                number of its group and the group's worth where swaps need each other, o the row
//                of what it replaces, and rp, where it has no bonus here, the hit or expertise it gives back; a consumable has
//                its Wowhead path (wh) instead of the slot list's fields
const fs = require("fs");
const path = require("path");
const { execFileSync } = require("child_process");
const { db, itemBase, r1 } = require("./game");
const runs = require("./runs");

const consumable = new Map(db.consumables.map(c => [c.id, c]));
// How the site spells the families the database writes as one word.
const words = s => s && s.replace(/([a-z])([A-Z])/g, "$1 $2");
// The areas a zone counts as, by proto AreaType number, as the game's tooltips name them.
const AREAS = { 1: "Forest", 2: "Mountain", 3: "Snowy", 4: "Desert", 5: "Swamp", 6: "Wasteland", 7: "Haunted", 8: "Cavern", 9: "Volcanic", 10: "Stronghold" };
const areasOf = id => (db.zones.find(z => z.id === id)?.areaTypes || []).map(a => AREAS[a]);
const PORTRAIT = id => `https://assets.rpglogs.com/img/warcraft/bosses/${id}-icon.jpg`;

// What an item with no bonus here gives back over the one it replaces, as the page shows it: hit and expertise
// in percent (10 rating is 1%).
function givesBack(c) {
  const of = id => db.items.find(i => i.id === id)?.scalingOptions?.[0]?.stats || {};
  const more = stat => (of(c.to)[stat] || 0) - (of(c.from)[stat] || 0);
  return [more(17) > 0 ? `+${r1(more(17) / 10).toFixed(1)}% hit` : "", more(21) > 0 ? `+${r1(more(21) / 10).toFixed(1)}% expertise` : ""].filter(Boolean).join(", ") || "hit cap";
}

function change(c, isItem) {
  const row = id => isItem ? { ...itemBase(id), s: "" } : { n: consumable.get(id)?.name, id, wh: "item=" + id };
  const own = isItem && c.suffix ? { ...itemBase(c.to, c.item), s: "" } : row(c.to);
  return { ...own, sl: c.slot, g: r1(c.gain), ...(c.from ? { o: row(c.from) } : {}), ...(c.repair ? { rp: givesBack(c) } : {}), ...(c.group ? { gr: c.group, gg: r1(c.group_gain) } : {}) };
}

// The commit a run's forever.txt names, with its version: "1f6f62f5c8 (v1.0.165)".
function version(run) {
  if (!runs.has(run, "forever.txt")) return "";
  const commit = runs.read(run, "forever.txt").trim();
  try { return `${commit} (${execFileSync("git", ["-C", process.env.FOREVER, "describe", "--tags", commit], { encoding: "utf8" }).trim()})`; }
  catch (e) { return commit; }
}

function raidBosses(cfg, pool) {
  const found = cfg.runs.map(run => runs.json(run, `${pool}.bosses.json`));
  if (!found.some(Boolean)) return null;
  const fights = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "..", "inputs", cfg.fights), "utf8"));
  const worth = (a, b) => b.g - a.g;
  const setOf = (list, id) => {
    const b = list?.find(x => x.boss === id);
    return b ? { n: r1(b.none ?? b.base), b: r1(b.base), d: r1(b.dps), eb: r1(b.bound), l: b.link,
      items: (b.items || []).map(c => change(c, true)).sort(worth), cons: (b.consumables || []).map(c => change(c, false)).sort(worth),
      worn: (b.worn || []).map(c => change(c, true)).sort(worth) } : null;
  };
  return {
    te: 0.07, forever: version(cfg.runs[found.findIndex(Boolean)]), dates: fights.dates,
    raids: fights.raids.map(r => ({ n: r.name, lz: r.logs_zone, bosses: r.bosses.map(b => ({ n: b.name, np: b.npc, ic: PORTRAIT(b.icon ?? b.id), ...(b.targets ? { ts: b.targets.map(t => ({ n: t.name, t: t.mob_type, f: words(t.family) })) } : { t: b.mob_type, f: words(b.family) }),
      a: areasOf(b.room || r.zone),
      d: b.duration, v: b.variation, ...(b.preset ? { p: 1 } : {}), ...(b.note || b.room_note ? { note: [b.note, b.room_note].filter(Boolean).join("\n") } : {}), sets: found.map(l => setOf(l, b.id)) })) })),
  };
}

// Where the database names a boss's loot by something else than the boss: the chest it leaves (Forever's
// tools/database/overrides/raid_boss_drops.go), and the quests that take Onyxia's head.
const CHEST = { "Cache of the Warden": "Sonya Darkhallow", "Del'lynar's Effects": "Del'lynar Songwood" };
const HEAD_QUEST = { 7491: "Onyxia", 7496: "Onyxia" };

// Each raid item's places, by item id: [raid, boss] places in the fights file's order, boss -1 for the raid's trash. A
// raid drop that matches no boss stops the build.
function raidDrops(cfg, ids) {
  const { raids } = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "..", "inputs", cfg.fights), "utf8"));
  const itemById = new Map(db.items.map(i => [i.id, i]));
  const out = {};
  for (const id of new Set(ids)) {
    for (const s of itemById.get(id)?.sources || []) {
      const d = s.drop, quest = HEAD_QUEST[s.quest?.id];
      const raid = quest ? raids.findIndex(r => r.bosses.some(b => b.name === quest)) : raids.findIndex(r => r.zone === d?.zoneId);
      if (raid < 0) continue;
      const name = quest || CHEST[d.otherName] || d.otherName;
      const boss = raids[raid].bosses.findIndex(b => d?.npcId ? b.npc.includes(d.npcId) : b.name === name);
      if (boss < 0 && name !== "Trash") throw new Error(`item ${id}: no boss in inputs/${cfg.fights} for its drop ${JSON.stringify(s)}`);
      const places = out[id] ??= [];
      if (!places.some(p => p[0] === raid && p[1] === boss)) places.push([raid, boss]);
    }
  }
  return out;
}

module.exports = { raidBosses, raidDrops };
