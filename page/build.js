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
body = body.replace("/*DATA*/null", d).replace("/*ICONS*/null", JSON.stringify(icons)).replace("/*IMAP*/null", JSON.stringify(imap));
new Function(body.match(/<script>([\s\S]*)<\/script>/)[1]);
const out = '<!doctype html>\n<html lang="en">\n<head>\n<meta charset="utf-8">\n<meta name="viewport" content="width=device-width,initial-scale=1">\n' +
  head + "\n</head>\n<body>\n" + body + "\n</body>\n</html>\n";
fs.mkdirSync(OUT, { recursive: true });
fs.writeFileSync(OUT + "/index.html", out);
console.log("ok", (out.length / 1e6).toFixed(2) + "MB");
