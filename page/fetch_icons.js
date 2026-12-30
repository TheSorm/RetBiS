// Fills icons_map.json (item id -> icon name) for every item the page shows, sets' icon pieces included: the database's
// icon name first, the Wowhead Forever tooltip for items the database has none for (most items new in 1.60.1). Raid
// buffs and consumables are keyed by their Wowhead path instead (spell=10614, item=13452).
const fs = require("fs");
const path = require("path");
const { byId } = require("./data/game");
const { allRows } = require("./data/rows");
const d = require("./bisdata.json");
const mapFile = path.join(__dirname, "icons_map.json");
const m = fs.existsSync(mapFile) ? JSON.parse(fs.readFileSync(mapFile, "utf8")) : {};
const pages = Object.values(d.pages);
const ids = [...new Set([...pages.flatMap(allRows).map(r => r.id), ...pages.flatMap(p => p.lists ? p.lists.sets.map(s => s.mi) : [])].filter(Boolean))];
(async () => {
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
  // The raid buffs', consumables' and enchants' icons, keyed by their Wowhead path (spell=… or item=…): an enchant's own
  // icon (ic) or an item's from the database when there is one.
  const entries = pages.flatMap(p => [p.buffs, p.consumes, p.enchants].filter(Boolean).flatMap(B => B.slots.flatMap(s => s.b)))
    .concat(pages.flatMap(p => p.raids?.raids || []).flatMap(r => r.bosses).flatMap(b => b.sets).filter(Boolean).flatMap(s => s.cons));
  const buffs = [...new Set(entries.map(b => b.wh))];
  for (const b of entries) if (!m[b.wh] && b.ic) m[b.wh] = b.ic;
  for (const wh of buffs) {
    const [kind, id] = wh.split("=");
    if (!m[wh] && kind === "item" && byId.get(+id)?.icon) m[wh] = byId.get(+id).icon.toLowerCase();
  }
  await Promise.all(buffs.filter(wh => !m[wh]).map(async wh => {
    const [kind, id] = wh.split("=");
    try {
      const r = await fetch(`https://nether.wowhead.com/forever/tooltip/${kind}/${id}?dataEnv=16`);
      const j = await r.json();
      if (j.icon) m[wh] = j.icon;
    } catch (e) { /* left without an icon */ }
  }));
  fs.writeFileSync(mapFile, JSON.stringify(m));
  console.log("items", ids.length, "with icon", ids.filter(id => m[id]).length, "· buffs", buffs.length, "with icon", buffs.filter(wh => m[wh]).length);
})();
