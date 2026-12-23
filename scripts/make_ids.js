// Writes the item id lists the side runs swap into BiS (inputs/), from the WoWSims Forever database.
//   node scripts/make_ids.js            write them
//   node scripts/make_ids.js --check    compare with the lists in inputs/ and change nothing
const fs = require("fs");
const path = require("path");
const ROOT = path.join(__dirname, "..");
const FOREVER = process.env.FOREVER;
if (!FOREVER) throw new Error("set FOREVER to a WoWSims Forever checkout");
const db = require(FOREVER + "/assets/database/db.json");
const tips = require(FOREVER + "/assets/database/tooltips.json");
const IN = path.join(ROOT, "inputs");

// An item a Retribution paladin can wear in phase 1: green or better, not Horde-only, no other class's allowlist.
const ok = i => i.phase <= 1 && i.quality >= 2 && i.factionRestriction != 2 &&
  !(i.classAllowlist && i.classAllowlist.length && !i.classAllowlist.includes(2));
const ilvl = i => i.scalingOptions[0].ilvl || 0;

// Zone items: a bonus in one of the area types Hyjal Summit (1, 2) and The Barrow Deeps (7, 8) count as.
const zone = db.items.filter(i => ok(i) && ilvl(i) >= 40 && (i.areaTypes || []).some(a => [1, 2, 7, 8].includes(a))).map(i => i.id);

// Items the search's -min-level 50 filter keeps out (no required level, item level 40 to 54) that carry an offensive
// stat or an effect, and every libram (12) and relic slot item (16).
const nolevel = [];
for (const i of db.items) {
  if ((i.reqLvl || 0) !== 0 || i.phase > 1 || i.quality < 2 || i.factionRestriction == 2) continue;
  if (i.classAllowlist && i.classAllowlist.length && !i.classAllowlist.includes(2)) continue;
  const s = i.scalingOptions[0]; const il = s.ilvl || 0;
  if (il - 5 >= 50 || il < 40) continue;
  const st = s.stats || {};
  const off = [0, 1, 14, 17, 18, 5, 9].some(k => st[k] > 0);
  const eff = (tips.items[i.id]?.e || []).length > 0;
  if (off || eff || i.type == 12 || i.type == 16) nolevel.push(i.id);
}

// Items the -min-level 50 filter keeps out by a required level of 1 to 49 that the game files set: item level 50 and up
// (some quest rewards up to item level 62 require level 1), or 40 and up with a zone or mob-type bonus, under the
// nolevel list's stat rule. The pre-raid slot lists rank them with the nolevel list.
const lowlevel = [];
for (const i of db.items) {
  if (!i.reqLvl || i.reqLvl >= 50 || !ok(i)) continue;
  const s = i.scalingOptions[0]; const il = s.ilvl || 0;
  const bonus = (i.areaTypes || []).length > 0 || (i.mobTypes || []).length > 0 || (s.mobTypeStats || []).length > 0;
  if (il < 40 || (il < 50 && !bonus)) continue;
  const st = s.stats || {};
  const off = [0, 1, 14, 17, 18, 5, 9].some(k => st[k] > 0);
  const eff = (tips.items[i.id]?.e || []).length > 0;
  if (off || eff || bonus || i.type == 12 || i.type == 16) lowlevel.push(i.id);
}

// Mob-type items, by proto MobType number: the item-level mobTypes field and the stat bonuses' mobTypeStats.
const mob = {}; const mobAll = new Set();
for (const i of db.items) {
  const t = new Set([...(i.mobTypes || []), ...((i.scalingOptions?.[0]?.mobTypeStats) || []).flatMap(e => e.mobTypes)]);
  for (const x of t) { (mob[x] ??= []).push(i.id); mobAll.add(i.id); }
}

// Creature-family items, by proto CreatureFamily name.
const F = ["Unknown", "Naga", "Satyr", "Aquatic", "EarthElemental", "FireElemental", "MountainGiant", "Swine", "Plant", "Troll", "Orc", "Ogre",
  "Wolf", "Worgen", "Murloc", "Furbolg", "Dwarf", "Dinosaur", "Serpentine", "Elf", "Winged"];
const fam = {};
for (const i of db.items) for (const c of i.creatureFamilies || []) {
  // A family the database gained after this list: add its proto name above (page/make_data.js keeps the same list).
  if (!F[c]) throw new Error(`${i.name} (${i.id}) has creature family ${c}, which F does not name`);
  (fam[F[c]] ??= []).push(i.id);
}

const files = {
  "zone_ids.txt": zone.join(","),
  "nolevel_ids.txt": nolevel.join(","),
  "lowlevel_ids.txt": lowlevel.join(","),
  "mob_ids.json": JSON.stringify(mob),
  "mob_all_ids.txt": [...mobAll].join(","),
  "fam_ids.json": JSON.stringify(fam),
};
const check = process.argv.includes("--check");
let diff = 0;
for (const [f, text] of Object.entries(files)) {
  const p = path.join(IN, f);
  if (check) {
    const same = fs.existsSync(p) && fs.readFileSync(p, "utf8") === text;
    if (!same) diff++;
    console.log(f, same ? "same" : "DIFFERS");
  } else fs.writeFileSync(p, text);
}
if (check && diff) process.exit(1);
