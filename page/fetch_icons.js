// Fills icons_map.json (item id -> icon name) for every item the page shows: the database's icon name first, the
// Wowhead Forever tooltip for items the database has none for (most items new in 1.60.1).
const fs = require("fs");
const path = require("path");
const S = __dirname;
if (!process.env.FOREVER) throw new Error("set FOREVER to a WoWSims Forever checkout");
const db = require(process.env.FOREVER + "/assets/database/db.json");
const d = require(path.join(S, "bisdata.json"));
const mapFile = path.join(S, "icons_map.json");
const m = fs.existsSync(mapFile) ? JSON.parse(fs.readFileSync(mapFile, "utf8")) : {};
const ids = [...new Set([...d.bis.map(b => b.id), ...Object.values(d.slots).flat().map(r => r.id), ...d.hitItems.map(r => r.id),
  ...d.zone.map(r => r.id), ...d.mob.filter(r => r.id).map(r => r.id), ...(d.noT1 ? d.noT1.gear.map(g => g.id) : []), ...d.sets.map(s => s.mi).filter(Boolean)])];
(async () => {
  const byId = new Map(db.items.map(i => [i.id, i]));
  for (const id of ids) if (!m[id] && byId.get(id)?.icon) m[id] = byId.get(id).icon.toLowerCase();
  const miss = ids.filter(id => !m[id]);
  for (let i = 0; i < miss.length; i += 8) {
    await Promise.all(miss.slice(i, i + 8).map(async id => {
      try {
        const r = await fetch(`https://nether.wowhead.com/forever/tooltip/item/${id}?lvl=60&dataEnv=16`);
        const j = await r.json();
        if (j.icon) m[id] = j.icon;
      } catch (e) { /* left without an icon */ }
    }));
  }
  fs.writeFileSync(mapFile, JSON.stringify(m));
  console.log("items", ids.length, "with icon", ids.filter(id => m[id]).length);
})();
