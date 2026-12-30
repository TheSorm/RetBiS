// The raid pages, one per raid (user, 2026-12-29): a toggle of the page's gear sets, then one card per boss, with its
// portrait, its fight and only what changes in the set against it: items, then consumables (user, 2026-12-29).
const minutes = s => `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;

const slotName = r => SLOT_LABEL[r.sl].replace(/^(Ring|Trinket)s$/, "$1");

// The raid pages have no hover texts of their own, only Wowhead's on the items (user, 2026-12-29).
const consLink = (r, cls) => `<a class="${cls}" href="${WOWHEAD}${r.wh}" ${LINK}>${esc(r.n)}</a>`;
// A row: the name and value, then its source, its slot and what it replaces.
const raidRow = (r, value, last, cls = "") => {
  const item = !r.wh;
  const small = [item ? srcCat(r, false) : "", item ? slotName(r) : r.sl === "Potion before the pull" ? "Used 1 min before the pull" : esc(r.sl), last].filter(Boolean).join(" · ");
  return `<li class="srow${cls}">${item ? iconLink(r) : buffIcon(r)}<div class="sbody"><div class="sline1">${item ? nameLink(r) : consLink(r, "sname")}` +
    `${value}</div><div class="sline2"><span class="smeta">${small}</span></div></div></li>`;
};
const gainNum = g => `<span class="schg num gain">+${f1(g)}</span>`;
// What a row replaces stays gray: a quality class would take Wowhead's colour, which its stylesheet forces.
// A swap. In a group its value is the group's, so its place holds what it gives back, if it is there for hit or expertise.
const bossRow = r => raidRow(r, !r.gr ? gainNum(r.g) : r.rp ? `<span class="schg sback">${esc(r.rp)}</span>` : "",
  r.o ? "Replaces " + (r.wh ? consLink(r.o, "srep") : `<a class="srep" ${itemLink(r.o)}>${esc(r.o.n)}</a>`) : "");
// An item the set already wears that is worth more here (user, 2026-12-29): gold like the BiS rows of the other pages.
const wornRow = r => raidRow(r, gainNum(r.g), "", " worn");

const rowsOf = s => [...s.items, ...s.cons];

// The changes, most worth first. Swaps that need each other stand under one number: each alone counts what they share
// again, so their own numbers add up to more than they give (user, 2026-12-29).
function swapRows(s) {
  const groups = Object.values(Object.groupBy(rowsOf(s), (r, i) => r.gr ? "g" + r.gr : "r" + i)).map(rs => ({ rs, g: rs[0].gr ? rs[0].gg : rs[0].g }));
  return groups.sort((a, b) => b.g - a.g).map(({ rs, g }) => rs[0].gr
    ? `<li class="sgroup"><div class="sgrouphead"><span>Swap group</span><span class="num gain">+${f1(g)}</span></div>` +
      `<ul>${rs.map(bossRow).join("")}</ul></li>`
    : bossRow(rs[0])).join("");
}

// The boss's name, linked to its Wowhead page; a pair links each name to its own.
const bossName = b => (b.np.length > 1 ? b.n.split(" and ") : [b.n])
  .map((n, i) => `<a href="${WOWHEAD}npc=${b.np[i]}" ${LINK} data-disable-wowhead-tooltip="true">${esc(n)}</a>`).join(" and ");

function bossCard(b, i) {
  const s = b.sets[i];
  const type = t => t.f ? `${t.t} (${t.f})` : t.t;
  const fight = [(b.ts || [b]).map(type).join(" + "), `${minutes(b.d)} ± ${b.v} s`, b.p ? "Fight preset" : ""].filter(Boolean).join(" · ");
  // The + is against the same fight with no creature type or zone but with Exorcism where the boss allows it, so what the set already wears against the boss
  // counts too, with or without swaps (user, 2026-12-29).
  const gain = s ? s.d - s.n : 0;
  const signed = v => Math.abs(v) <= s.eb ? "~0.0" : (v > 0 ? "+" : "−") + f1(Math.abs(v));
  const total = s ? `<div class="btotal"><b class="num">${f1(s.d)}</b><span class="num${gain > s.eb ? " gain" : ""}">${signed(gain)}</span></div>` : "";
  const rows = s ? swapRows(s) + s.worn.map(wornRow).join("") : "";
  return `<section class="bosscard"><div class="bosshead"><img src="${b.ic}" alt="" width="48" height="48" loading="lazy" referrerpolicy="no-referrer">` +
    `<div class="bossname"><h3>${bossName(b)}</h3><span>${esc(fight)}</span><span class="bossareas">${esc(b.a.join(" · "))}</span></div>${total}</div>` +
    (rows ? `<ul class="slist">${rows}</ul>` : `<p class="bossnone">${s ? "No Boss specific upgrades" : "Not simmed yet."}</p>`) +
    (s ? `<a class="bosslink" href="${s.l}" ${LINK}>Open in WoWSims</a>` : "") + `</section>`;
}

// The box on top of a raid's page: where the fight lengths come from and what the fights hold (user, 2026-12-29).
// A boss with its own fight in the sim or with phases is named on its raid's page only.
const PRESET_NOTE = {
  "Sylvestris Dusksong": "Sylvestris alone at first, then Stormwraith alone from 25% of the fight, then both together from 46% on, with you on Stormwraith. The WoWSims link has Stormwraith only.",
  Umbrinoth: "WoWSims fight preset with his waves of adds.",
  Onyxia: "WoWSims fight preset of her first ground phase, no adds and no air phase.",
};
const raidInfo = (R, raid) => `<div class="raidinfo">` +
  `<p><b>Default:</b> One target, no adds, no movement phase. Fight length is the 75th percentile kill time from ` +
  `<a href="https://forever.warcraftlogs.com/zone/statistics/${raid.lz}/?metric=speed&amp;sample=7" ${LINK}>Warcraft Logs</a>.</p>` +
  raid.bosses.filter(b => PRESET_NOTE[b.n]).map(b => `<p><b>${esc(b.n)}:</b> ${PRESET_NOTE[b.n]}</p>`).join("") + `</div>`;

// A raid's page. The page's raids share one toggle state, so a set picked in one raid stays picked in the others.
function drawRaidView(view, page) {
  const R = page.raids, raid = R.raids.find(r => r.n === view.dataset.raid);
  page.raidSet ??= page.open || 0;
  view.innerHTML = `<header class="page"><h1>${esc(view.dataset.title)}</h1></header>` + raidInfo(R, raid) +
    `<div>${toggle("sets", "Gear set", page.sets.map((s, i) => [i, s.label]))}</div><div class="slotswrap"><div class="bossgrid"></div></div>` +
    `<footer>Sims: WoWSims Forever ${esc(R.forever.replace(/^(\S+) \((.+)\)$/, "$2 ($1)"))}, 95% confidence interval ±${R.te}% of DPS, seed ${page.sim.seed}. ` +
    `<a href="${page.file}">data</a> · <a href="https://github.com/TheSorm/RetBis">source</a></footer>`;
  const grid = view.querySelector(".bossgrid");
  const render = () => {
    grid.innerHTML = raid.bosses.map(b => bossCard(b, page.raidSet)).join("");
    for (const b of view.querySelectorAll(".sets button")) b.setAttribute("aria-pressed", String(+b.dataset.set === page.raidSet));
    // Links drawn after the page loaded need Wowhead's tap tooltip bound again (sheet.js).
    window.WH?.Tooltips?.attachTouchTooltips?.(grid);
  };
  (page.raidViews ??= []).push(render);
  view.querySelector(".sets").addEventListener("click", e => {
    const b = e.target.closest("button");
    if (b) { page.raidSet = +b.dataset.set; for (const draw of page.raidViews) draw(); }
  });
  render();
}
