// Reads the hand-set tiers (inputs/tiers.json, the user's file: read only) for build.js, one section per page key in
// pages.js, by row key (rowKey: the item id, with the suffix of a random-suffix item): { key: { rowKey: [tier, comment,
// hit, at, role, marks, exp] } }. hit is 1 for an item marked as a hit item and exp 1 for one marked as an expertise
// item, at the entry's place in its list, which orders
// items within a tier, role "tank", "caster", "healer" or "melee" (melee and hunters) for an item to pass to that role first, else
// "", and marks the item's
// MARKS that are true, which show in place of the comment icon. An item is named as that page's slot lists show it,
// suffix included, or by id (a number or numeric text) where two share a name. A tier is any text.
// A name the lists don't show, an id that isn't one, an empty tier, a FLAGS entry that isn't true or false, an item with
// more than one role, or a page key the site doesn't know stops the build. A page with no slot lists yet keeps its tiers unchecked
// and not shown.
const fs = require("fs");
const path = require("path");
const PAGES = require("./pages");
// The same key as site/js/tiers.js rowKey: one item can show with several suffixes.
const rowKey = r => r.sx ? `${r.id}:${r.sx}` : String(r.id);
const MARKS = ["not_worth", "expensive", "budget", "ret"];
const ROLES = ["tank", "caster", "healer", "melee"];
const FLAGS = ["hit", "exp", ...ROLES, ...MARKS];

module.exports = function readTiers(data) {
  const known = PAGES.map(p => p.key);
  const tiers = {};
  for (const [key, entries] of Object.entries(JSON.parse(fs.readFileSync(path.join(__dirname, "..", "inputs", "tiers.json"), "utf8")).lists)) {
    if (!known.includes(key)) throw new Error(`inputs/tiers.json: no BiS list "${key}"; the lists are ${known.join(", ")}`);
    const lists = data.pages[key]?.lists;
    if (!lists) { if (entries.length) console.log(`tiers ${key}: ${entries.length}, not checked or shown until its page has slot lists`); continue; }
    const shown = Object.values(lists.slots).flat();
    tiers[key] = {};
    for (const [at, t] of entries.entries()) {
      const where = `inputs/tiers.json: ${key}: ${t.item || t.id}:`;
      if (typeof t.tier !== "string" || !t.tier.trim()) throw new Error(`${where} no tier`);
      for (const k of FLAGS) if (t[k] != null && typeof t[k] !== "boolean") throw new Error(`${where} ${k} must be true or false`);
      const roles = ROLES.filter(k => t[k]);
      if (roles.length > 1) throw new Error(`${where} ${roles.join(" and ")} are set; pick one role`);
      // The id may be written as a number or as text ("19578"); the lists hold numbers.
      const id = t.id == null ? null : Number(t.id);
      if (id !== null && !(Number.isInteger(id) && id > 0)) throw new Error(`${where} id must be an item id, like 19578`);
      // A row also answers to the items it stands for (lists.js same: random-suffix items with the same stats).
      const hits = shown.filter(r => [r, ...(r.same || [])].some(x => id ? x.id === id : x.n === t.item));
      const keys = [...new Set(hits.map(rowKey))];
      if (!keys.length) throw new Error(`${where} no slot list shows this item`);
      if (keys.length > 1) throw new Error(t.id ? `${where} this item shows with several suffixes (${hits.map(r => r.n).join(", ")}); name it in full`
        : `${where} several items have this name (${keys.join(", ")}); add "id"`);
      tiers[key][keys[0]] = [t.tier.trim(), t.comment || "", t.hit ? 1 : 0, at, roles[0] || "",
        MARKS.filter(k => t[k]), t.exp ? 1 : 0];
    }
    console.log(`tiers ${key}: ${Object.keys(tiers[key]).length}`);
  }
  return tiers;
};
