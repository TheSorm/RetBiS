// Item sources: newer ones from runs/sources.json, the BoE mark, and each item's source as one category and one link.
const fs = require("fs");
const path = require("path");
const { db, byId } = require("./game");
const runs = require("./runs");

// Sources from a newer database (prebis -sources-out, runs/sources.json) replace the ones the runs recorded, with no new
// sims: an item that gained a source is no longer unconfirmed. A Justice piece keeps "Sentinel token" beside its boss.
function newerSources(rows) {
  const f = path.join(runs.DIR, "sources.json");
  if (!fs.existsSync(f)) return;
  const now = JSON.parse(fs.readFileSync(f, "utf8"));
  let changed = 0;
  for (const r of rows) {
    const n = now[r.id];
    if (!n) continue;
    const label = r.id >= 280925 && r.id <= 280942 && !/Sentinel token/.test(n.label) ? n.label + "; Sentinel token" : n.label;
    if (label !== r.s) changed++;
    r.s = label;
    if (n.unconfirmed) r.u = 1; else delete r.u;
  }
  console.log("sources from sources.json ·", changed, "rows changed");
}

// A dropped item that binds on equip (dungeon, raid, open-world or world drop) can also be bought: boe marks it.
function markBoe(rows) {
  for (const r of rows) if (byId.get(r.id)?.bindType === 2 && /^(Dungeon|Raid|Drop|World [Dd]rop)/.test(r.s || "")) r.boe = 1;
}

// An item's source with its names linked to Wowhead Forever: the bosses, zones, quests, vendors and crafts of the
// item's own sources in the database, else any zone, NPC or reputation faction of that exact name. Bracketed notes
// stay text. Returned as [text] and [text, url] runs, or nothing when no name has a link.
const WH = "https://www.wowhead.com/forever/";
const PROF = { 1: "Alchemy", 2: "Blacksmithing", 3: "Enchanting", 4: "Engineering", 5: "Herbalism", 8: "Leatherworking", 9: "Mining", 10: "Skinning", 11: "Tailoring" };
const zoneById = new Map(db.zones.map(z => [z.id, z])), npcById = new Map(db.npcs.map(n => [n.id, n]));
const zoneByName = new Map(db.zones.map(z => [z.name, z.id])), factionByName = new Map(db.factions.map(f => [f.name, f.id]));
const npcByName = new Map(); for (const n of db.npcs) if (!npcByName.has(n.name)) npcByName.set(n.name, n.id);
// The tier 1 tokens a "Sentinel token" piece is bought with, by the piece's item type. The database has no tokens;
// these are Wowhead Forever's "Corrupted <slot> of the Sentinel" items (Paladin, Rogue and Priest).
const SENTINEL_TOKEN = { 1: 279032, 3: 279029, 5: 279025, 7: 279035, 9: 279038, 10: 279041 };
function srcLinks(id, label) {
  const own = new Map();
  const tierToken = SENTINEL_TOKEN[byId.get(id)?.type];
  if (tierToken && /Sentinel token/.test(label || "")) own.set("Sentinel token", WH + "item=" + tierToken);
  for (const s of byId.get(id)?.sources || []) {
    if (s.drop?.npcId && npcById.has(s.drop.npcId)) own.set(npcById.get(s.drop.npcId).name, WH + "npc=" + s.drop.npcId);
    if (s.drop?.zoneId > 0 && zoneById.has(s.drop.zoneId)) own.set(zoneById.get(s.drop.zoneId).name, WH + "zone=" + s.drop.zoneId);
    if (s.quest?.id) own.set(s.quest.name, WH + "quest=" + s.quest.id);
    if (s.crafted?.spellId && PROF[s.crafted.profession]) own.set(PROF[s.crafted.profession], WH + "spell=" + s.crafted.spellId);
    if (s.soldBy?.npcId) own.set(s.soldBy.npcName, WH + "npc=" + s.soldBy.npcId);
  }
  const look = t => own.get(t) || (zoneByName.has(t) ? WH + "zone=" + zoneByName.get(t) : npcByName.has(t) ? WH + "npc=" + npcByName.get(t)
    : factionByName.has(t) ? WH + "faction=" + factionByName.get(t) : null);
  const out = [];
  const text = t => { if (!t) return; const last = out[out.length - 1]; if (last && last.length === 1) last[0] += t; else out.push([t]); };
  let depth = 0, buf = "";
  // A run of text between separators: linked when its name is known; a reputation keeps its standing unlinked.
  const token = () => {
    const [, lead, core, tail] = buf.match(/^(\s*)(.*?)(\s*)$/s);
    buf = "";
    let url = core && look(core), name = core, rest = "";
    const rep = !url && core.match(/^(.*) (Exalted|Revered|Honored|Friendly)$/);
    if (rep && factionByName.has(rep[1])) { url = WH + "faction=" + factionByName.get(rep[1]); name = rep[1]; rest = " " + rep[2]; }
    text(lead);
    if (url) out.push([name, url]); else text(name);
    text(rest + tail);
  };
  const split = s => {
    for (const ch of s) {
      if (ch === "(") { if (!depth) token(); depth++; text(ch); }
      else if (ch === ")") { depth--; text(ch); }
      else if (depth) text(ch);
      else if (",;:".includes(ch)) { token(); text(ch); }
      else buf += ch;
    }
    token();
  };
  // The item's own source names first, whole, since a quest name can hold a colon or a comma ("WANTED: Otto and
  // Falconcrest"); the text between them splits at the separators.
  const names = [...own.keys()].filter(Boolean).sort((a, b) => b.length - a.length);
  let rest = label || "";
  for (;;) {
    let at = -1, hit = "";
    for (const n of names) { const i = rest.indexOf(n); if (i >= 0 && (at < 0 || i < at)) { at = i; hit = n; } }
    if (at < 0) break;
    split(rest.slice(0, at));
    out.push([hit, own.get(hit)]);
    rest = rest.slice(at + hit.length);
  }
  split(rest);
  return out.some(r => r.length === 2) ? out : undefined;
}

// A source's category: a bound-on-equip drop is "BoE" wherever it drops; a reputation or vendor item bought with honor
// is "PvP".
const category = r => {
  const s = r.s || "";
  if (r.u || /^Source unconfirmed/.test(s)) return "Unknown";
  if (r.boe) return "BoE";
  if (/^Raid/.test(s)) return "Raid";
  if (/^Dungeon/.test(s)) return "Dungeon";
  if (/(^|; )PvP/.test(s)) return "PvP";
  if (/^Rep:/.test(s)) return "Reputation";
  if (/^Quest/.test(s)) return "Quest";
  if (/^Crafted/.test(s)) return "Crafted";
  if (/^Vendor/.test(s)) return "Vendor";
  if (/^(Drop|World [Dd]rop)/.test(s)) return "Drop";
  return "Other";
};
// The link a category opens: the first of the source's links of the kinds that category prefers, else its first link.
// A tier token comes before its boss, since the token's page names both the boss and the pieces it buys.
const LINK_ORDER = { Raid: ["item", "npc", "quest", "zone"], Dungeon: ["npc", "zone"], Drop: ["npc", "zone"], BoE: ["npc", "zone"],
  PvP: ["faction", "npc"], Reputation: ["faction", "npc"], Quest: ["quest", "npc"], Crafted: ["spell"], Vendor: ["npc"] };
const pickLink = (cat, links) => {
  const urls = (links || []).filter(x => x.length === 2).map(x => x[1]);
  for (const kind of LINK_ORDER[cat] || []) { const u = urls.find(u => u.startsWith(WH + kind + "=")); if (u) return u; }
  return urls[0];
};
// Each item's source as one category and one link, once per item as { id: [category, url] }: the page shows the
// category, links it to the source that names where the item comes from, and keeps the full source for its hover text.
function sourceCategories(rows) {
  const srcc = {}, count = {};
  for (const r of rows) {
    if (r.id in srcc) continue;
    const c = category(r), u = pickLink(c, srcLinks(r.id, r.s));
    srcc[r.id] = u ? [c, u] : [c];
    count[c] = (count[c] || 0) + 1;
  }
  console.log("source categories", Object.entries(count).map(([c, n]) => c + " " + n).join(", "),
    "· unlinked", Object.values(srcc).filter(x => x.length < 2).length);
  return srcc;
}

module.exports = { newerSources, markBoe, sourceCategories };
