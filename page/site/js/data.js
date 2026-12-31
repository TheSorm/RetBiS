// The data build.js fills in: the page data (make_data.js), each item's icon name (fetch_icons.js) and the hand-set
// tiers by page key (inputs/tiers.json; build.js has their format).
const D = /*DATA*/null;
const ICON_OF = /*IMAP*/null;
const TIERS = /*TIERS*/null;

// Each gear page by key: its data (make_data.js), one sim's 95% error bound on it (eb), its tiers, the set its sheet
// shows (first the one pages.js opens it on) and its slot lists' view. The lists open on the Simple view, or on Detailed
// while the page has no tiers. by is how the
// Simple view groups its items: "slot" or "source".
const PAGES = {};
for (const [key, p] of Object.entries(D.pages)) {
  const tiers = TIERS[key] || {};
  PAGES[key] = { key, ...p, eb: p.sim.target / 100 * (p.lists ? p.lists.bestCap : p.sets[0].dps), tiers,
    set: p.open || 0, mode: Object.keys(tiers).length ? "simple" : "detailed", by: "slot" };
}
// The page being drawn, and its error bound: a change or bonus no larger than EB is within the error of 0. Everything
// that draws a page's parts reads these; use() switches both.
let P = null, EB = 0;
const use = page => { P = page; EB = page.eb; };
