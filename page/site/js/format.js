// Text and markup shared by every part of a page: numbers, links, icons and the hover texts' lines.
const SLOT_LABEL = { head: "Head", neck: "Neck", shoulder: "Shoulder", back: "Back", chest: "Chest", shirt: "Shirt", tabard: "Tabard",
  wrist: "Wrist", hands: "Hands", waist: "Waist", legs: "Legs", feet: "Feet", finger1: "Ring", finger2: "Ring", rings: "Rings",
  trinket1: "Trinket", trinket2: "Trinket", trinkets: "Trinkets", main_hand: "Weapon", ranged: "Libram" };
// One item's slot: a list's "Rings" as "Ring".
const slotName = k => SLOT_LABEL[k].replace(/^(Ring|Trinket)s$/, "$1");
const esc = s => String(s).replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
const tipAttr = tip => tip ? ` title="${esc(tip)}"` : "";
const f1 = x => (Math.round(x * 10) / 10).toFixed(1);

// Numbers. The data stores losses, so a loss reads −x and a gain +x; a change within the error bound reads ~0.0.
const nil = v => Math.abs(v) <= EB;
const sg = v => nil(v) ? "~0.0" : v > 0 ? "−" + f1(v) : "+" + f1(-v);
// A gain stored as a gain (a set bonus, BiS's gain on a target).
const plus = v => nil(v) ? "~0.0" : (v > 0 ? "+" : "−") + f1(Math.abs(v));
// A row with a number from the gear search's tie break (te, its ± in percent) reads that number exactly, to 0.01, so the
// items the tie break set apart show their order; every other change within the error bound reads ~0.0.
const sgRow = r => !r.te ? sg(r.l) : r.l === 0 ? "0.00" : (r.l > 0 ? "−" : "+") + Math.abs(r.l).toFixed(2);
const gainRow = r => r.l < -(r.te ? r.te / 100 * P.lists.bestCap : EB);
// Hit as a percent: 10 hit rating is 1% (core.HitRatingPerHitPercent).
const pct = rating => f1(rating / 10) + "%";
const bonusNum = b => b.v == null ? "n/a" : plus(b.v);
// A change as a window shows it: green when it is a gain past the error bound. plainNum is never green.
const num = (v, tip = "") => `<span class="schg num${v < -EB ? " gain" : ""}"${tipAttr(tip)}>${sg(v)}</span>`;
const plainNum = (v, tip = "") => `<span class="schg num"${tipAttr(tip)}>${sg(v)}</span>`;
const rowNum = (r, tip = "") => `<span class="schg num${gainRow(r) ? " gain" : ""}"${tipAttr(tip)}>${sgRow(r)}</span>`;
// What a page calls its first set's items and its second set's (user, 2026-12-23: "T1 BiS" and "Alt BiS"). A page
// here marks its second set's items in its windows too, in silver (inAlt, listRow); any other page calls its first
// set's items "BiS" and marks no second set. Both marks sit at the row's right.
const BIS_NAMES = { "t1-bis": ["T1 BiS", "Alt BiS"] };
const bisWord = r => (BIS_NAMES[P.key]?.[0] || "BiS") + (r.h ? " hit" : "");
const BIS_MARK = r => `<span class="schg bis">${bisWord(r)}</span>`;
// Whether a row's item is in the page's second set. The sets' gear carries no suffix, so a random-suffix item matches
// by its id.
function inAlt(r) {
  if (!BIS_NAMES[P.key]?.[1] || !P.sets[1]) return false;
  P.altIds ??= new Set(P.sets[1].gear.map(g => g.id));
  return P.altIds.has(r.id);
}
const ALT_MARK = () => `<span class="schg salt">${BIS_NAMES[P.key][1]}</span>`;

// Links. Every item, set and source opens on Wowhead Forever.
const WOWHEAD = "https://www.wowhead.com/forever/";
// Wowhead's tooltips.js pins its tooltip at the right edge of a link that is not display: inline, so a name link
// stretched across its row put it far from the name; cursor mode makes it follow the pointer instead.
const LINK = 'target="_blank" rel="noopener" data-tooltip-mode="cursor"';
const iconUrl = (name, size = "medium") => `https://wow.zamimg.com/images/wow/icons/${size}/${name}.jpg`;
// An item's link: a random-suffix item opens with its suffix (bonus=, the suffix's item bonus list), so Wowhead's page
// and tooltip show the stats the sim used. pcs lists the worn pieces of a set piece's set, so the tooltip lights the
// bonuses that are on.
function itemLink(r, pcs) {
  const params = [r.sx ? "bonus=" + r.sx : "", pcs?.length ? "pcs=" + pcs.join(":") : ""].filter(Boolean).join("&amp;");
  return `href="${WOWHEAD}item=${r.id}${r.sx ? "?bonus=" + r.sx : ""}"${params ? ` data-wowhead="${params}"` : ""} ${LINK}`;
}
// An item's icon framed in its quality's colour and linked to the item. The gear sheet's icons are big and load at
// once, the windows' small and lazily.
function iconLink(r, big = false, pcs) {
  const size = big ? 40 : 30;
  const img = ICON_OF[r.id] ? `<img src="${iconUrl(ICON_OF[r.id])}" alt="" width="${size}" height="${size}"${big ? "" : ' loading="lazy"'}>` : "";
  return `<a class="gicon q${r.q}" ${itemLink(r, pcs)} tabindex="-1" aria-hidden="true">${img}</a>`;
}
const nameLink = (r, cls = "sname", pcs) => `<a class="${cls} q${r.q}" ${itemLink(r, pcs)}>${esc(r.n)}</a>`;
// A set links to its Wowhead Forever page by set id; Wowhead fixes up the name in the path.
const setLink = v => v.id ? `<a href="${WOWHEAD}item-set=${v.id}/${v.n.toLowerCase().replace(/[']/g, "").replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "")}" ${LINK}>${esc(v.n)}</a>` : esc(v.n);
// An item's source as its category (Raid, Quest, Reputation, Vendor, BoE, …; D.srcc, per item), linked to the boss,
// token, quest, faction, vendor or craft it names. The hover text is the full source. Wowhead's own tooltip stays off
// the link, since an NPC's says less than the source does. An item with no known source shows none. The title stays
// even when empty, so the row's own hover text does not show over the category; hover false leaves it out (the raid pages).
function srcCat(r, hover = true) {
  const [c, u] = D.srcc[r.id] || ["Other"];
  if (c === "Unknown") return "";
  const tip = esc([r.s || "", c === "BoE" ? "Binds when equipped: tradeable, so it can be bought" : ""].filter(Boolean).join("\n"));
  const title = hover ? ` title="${tip}"` : "";
  return u ? `<a class="scat" href="${u}" ${LINK} data-disable-wowhead-tooltip="true"${title}>${c}</a>` : `<span class="scat"${title}>${c}</span>`;
}

// Hover texts (tooltip.js draws them). A line with tabs between its cells shows as a table row, the cells split by gray
// bars. Every DPS change's hover text is one line in this form, "DPS vs <what>: ", then a hit item's change with hit
// held at the cap and with its hit counted, else the one number; a BiS item shows its BiS mark. A swap past the
// expertise cap (x) says its number counts its expertise in full. fillTip colours the numbers.
const TAB = "\t";
const DPS_LINE = "DPS vs ";
const EXP_FULL = "Expertise Not Capped";
const dpsTip = (r, vs = "BiS") => r.w ? bisWord(r) : `${DPS_LINE}${vs}: ` + (r.h && r.f != null
  ? `${sgRow(r)} (Hit Capped${r.x ? ", " + EXP_FULL : ""}) | ${sg(r.f)} (Not Capped${r.x ? ", " + EXP_FULL : ""})`
  : sgRow(r) + (r.x ? ` (${EXP_FULL})` : ""));
// The item's set in a hover text: its name, then each bonus and what it is worth.
function setTip(r) {
  const v = r.st == null ? null : P.lists.sets[r.st];
  if (!v) return [];
  return [v.n, ["Bonus", ...v.b.map(b => b.p)].join(TAB), ["DPS", ...v.b.map(bonusNum)].join(TAB)];
}
// A row simmed again in 180 ± 60 s fights (dn: weapons and haste) says so in its hover text, and nowhere else (user,
// 2026-12-27).
const D60_NOTE = "Simmed at 180 ± 60 s.";
const d60Tip = r => r.dn ? D60_NOTE : "";
// A row's hover text: its set, what it replaces, and, for a random-suffix row, the names of the items with the same
// stats it stands for (same).
const itemTip = r => [...setTip(r), r.r ? `Replaces ${r.r}` : "", ...(r.same || []).map(s => s.n), d60Tip(r)].filter(Boolean).join("\n");
// An effect the sim lacks makes an item's number low.
const tagsOf = r => r.nm ? ['<span class="stag">bonus not in sim</span>'] : [];
