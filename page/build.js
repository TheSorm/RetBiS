// Joins head, body and data into docs/index.html, the page GitHub Pages serves.
const fs = require("fs");
const path = require("path");
const N = __dirname;
const OUT = path.join(N, "..", "docs");
const head = fs.readFileSync(N + "/head.html", "utf8");
let body = fs.readFileSync(N + "/body.html", "utf8");
const d = fs.readFileSync(N + "/bisdata.json", "utf8").replace(/</g, "\\u003c");
// Item icons load from Wowhead's image host by the icon name page/fetch_icons.js recorded for each item.
const imap = JSON.parse(fs.readFileSync(N + "/icons_map.json", "utf8"));
const icons = {};
for (const n of new Set(Object.values(imap))) icons[n] = `https://wow.zamimg.com/images/wow/icons/medium/${n}.jpg`;
// Hand-set tiers (inputs/tiers.json), one section per BiS list, by item id: { list: { id: [tier, comment, hit, at,
// role] } }, hit 1 for an item marked as a hit item, at the entry's place in its list, which orders items within a
// tier, and role "tank" or "caster" for an item to pass to that role first, else "". An item is named as that list's
// slot lists show it, or by id where two share a name. A tier is any text. A name the list doesn't show, an empty
// tier, a hit, tank or caster that isn't true or false, an item both tank and caster, or a list the site doesn't
// know stops the build.
// A list whose page has no data yet (pre-bis) is kept unchecked and not shown.
const LISTS = { "t1-bis": Object.values(JSON.parse(fs.readFileSync(N + "/bisdata.json", "utf8")).slots).flat(), "pre-bis": null };
const tiers = {};
for (const [list, entries] of Object.entries(JSON.parse(fs.readFileSync(path.join(N, "..", "inputs", "tiers.json"), "utf8")).lists)) {
  if (!(list in LISTS)) throw new Error(`inputs/tiers.json: no BiS list "${list}"; the lists are ${Object.keys(LISTS).join(", ")}`);
  const shown = LISTS[list];
  if (!shown) { if (entries.length) console.log(`tiers ${list}: ${entries.length}, not checked or shown until its page has data`); continue; }
  tiers[list] = {};
  for (const [at, t] of entries.entries()) {
    const where = `inputs/tiers.json: ${list}: ${t.item || t.id}:`;
    if (typeof t.tier !== "string" || !t.tier.trim()) throw new Error(`${where} no tier`);
    for (const k of ["hit", "tank", "caster"]) if (t[k] != null && typeof t[k] !== "boolean") throw new Error(`${where} ${k} must be true or false`);
    if (t.tank && t.caster) throw new Error(`${where} tank and caster are both true; pick one`);
    const ids = [...new Set(shown.filter(r => t.id ? r.id === t.id : r.n === t.item).map(r => r.id))];
    if (!ids.length) throw new Error(`${where} no slot list shows this item`);
    if (ids.length > 1) throw new Error(`${where} several items have this name (${ids.join(", ")}); add "id"`);
    tiers[list][ids[0]] = [t.tier.trim(), t.comment || "", t.hit ? 1 : 0, at, t.tank ? "tank" : t.caster ? "caster" : ""];
  }
  console.log(`tiers ${list}: ${Object.keys(tiers[list]).length}`);
}
// Replaced by functions, so a "$" in a comment stays as it is.
body = body.replace("/*DATA*/null", () => d).replace("/*ICONS*/null", () => JSON.stringify(icons)).replace("/*IMAP*/null", () => JSON.stringify(imap))
  .replace("/*TIERS*/null", () => JSON.stringify(tiers).replace(/</g, "\\u003c"));
new Function(body.match(/<script>([\s\S]*)<\/script>/)[1]);
const out = '<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n<meta name="viewport" content="width=device-width,initial-scale=1">\n' +
  head + "\n</head>\n<body>\n" + body + "\n</body>\n</html>\n";
fs.mkdirSync(OUT, { recursive: true });
fs.writeFileSync(OUT + "/index.html", out);
console.log("ok", (out.length / 1e6).toFixed(2) + "MB");
