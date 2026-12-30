// Joins the site's parts (site/) and its data into docs/index.html, the one file GitHub Pages serves: head.html, the
// stylesheets, body.html, then the scripts in one <script>, with the page data (bisdata.json), the item icons
// (icons_map.json) and the tiers (read_tiers.js) put into site/js/data.js.
const fs = require("fs");
const path = require("path");
const readTiers = require("./read_tiers");
const SITE = path.join(__dirname, "site");
const OUT = path.join(__dirname, "..", "docs");
const CSS = ["base", "sheet", "windows", "tiers", "buffs", "raids", "tooltip"];
// In this order: each file uses what the ones before it define.
const JS = ["data", "format", "tiers", "sheet", "windows", "slots", "sections", "buffs", "consumes", "enchants", "raids", "views", "tooltip", "menu"];

const read = f => fs.readFileSync(path.join(SITE, f), "utf8").trim();
const json = v => JSON.stringify(v).replace(/</g, "\\u003c");
const data = JSON.parse(fs.readFileSync(path.join(__dirname, "bisdata.json"), "utf8"));
const icons = JSON.parse(fs.readFileSync(path.join(__dirname, "icons_map.json"), "utf8"));
// Replaced by functions, so a "$" in the data stays as it is.
const script = JS.map(f => read(`js/${f}.js`)).join("\n\n")
  .replace("/*DATA*/null", () => json(data)).replace("/*IMAP*/null", () => json(icons)).replace("/*TIERS*/null", () => json(readTiers(data)));
new Function(script);
const out = '<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n<meta name="viewport" content="width=device-width,initial-scale=1">\n' +
  read("head.html") + "\n<style>\n" + CSS.map(f => read(`css/${f}.css`)).join("\n\n") + "\n</style>\n</head>\n<body>\n" +
  read("body.html") + "\n<script>\n" + script + "\n</script>\n</body>\n</html>\n";
fs.mkdirSync(OUT, { recursive: true });
fs.writeFileSync(path.join(OUT, "index.html"), out);
console.log("ok", (out.length / 1e6).toFixed(2) + "MB");
