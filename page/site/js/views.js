// Draws each gear page into its view (body.html, by data-page): its heading, a toggle of its sets under it, the gear
// sheet, then, when its ranking ran, the Simple / Detailed toggle, with By slot / By source beside it in Simple on a
// page with raids, the slot windows and the windows under them (hit
// items, sets, zones and mob types), which only Detailed shows. A view with no data, and every other page, says "Coming
// soon".
const toggle = (cls, label, buttons) => `<div class="seg ${cls}" role="group" aria-label="${label}">` +
  buttons.map(([key, text], i) => `<button type="button" data-${{ sets: "set", modes: "mode", by: "by" }[cls]}="${key}" aria-pressed="${!i}">${text}</button>`).join("") + "</div>";

// What the sims behind the page are: the Forever version, each sim's 95% interval, and the tie break's when its rows
// show. The tie break stops each row at its own step, so its rows' ± spans the steps they stopped at.
function footer() {
  const ties = P.lists ? Object.values(P.lists.slots).flat().filter(r => r.te).map(r => r.te) : [];
  const span = f => { const lo = f(Math.min(...ties)), hi = f(Math.max(...ties)); return lo === hi ? lo : hi + "–" + lo; };
  const tieText = ties.length ? `, tie break rows ±${span(v => v.toFixed(2))}% (±${span(v => (v / 100 * P.lists.bestCap).toFixed(2))})` : "";
  const version = (P.forever || "").replace(/^(\S+) \((.+)\)$/, "$2 ($1)");
  return `<footer>Sims: WoWSims Forever ${esc(version)}, 95% confidence interval ±${P.sim.target}% of DPS (±${f1(EB)})${tieText}, ` +
    `seed ${P.sim.seed} · <a href="${P.file}">data</a> · <a href="https://github.com/TheSorm/RetBis">source</a></footer>`;
}

// The By source view has its own address (user, 2026-12-30), the gear page's with this at its end: menu.js opens it, and
// the toggles keep the address bar on what shows, so it can be copied.
const BY_SOURCE = "/by-source";
const showAddress = view => history.replaceState(null, "", "#/" + view.dataset.view + (P.mode === "simple" && P.by === "source" ? BY_SOURCE : ""));

function drawGearView(view) {
  // The set toggle sits under the heading, left-aligned like the Simple / Detailed toggle (user, 2026-12-22).
  view.innerHTML = `<header class="page titlebar"><div class="titlehead"><h1>${esc(view.dataset.title)}</h1></div></header>` +
    `<div>${toggle("sets", "Gear set", P.sets.map((s, i) => [i, s.label]))}</div>` +
    `<section class="sheetwrap" aria-label="Gear set"><div class="sheet"></div></section>` +
    (P.lists ? `<div class="listbar">${toggle("modes", "Slot lists show", [["simple", "Simple"], ["detailed", "Detailed"]])}` +
      `${P.raids ? toggle("by", "Items listed", [["slot", "By slot"], ["source", "By source"]]) : ""}</div>` +
      `<div class="lists"><div class="slotswrap"><div class="slotlists"></div></div>` +
      `<div class="slotswrap extras"><div class="slotgrid two">${hitSection()}${setSection()}${P.zone ? zoneSection() : ""}${P.mob ? mobSection() : ""}</div></div></div>` : "") +
    footer();
  renderSheet();
  if (P.lists) renderSlots();
  view.querySelector(".sets").addEventListener("click", e => {
    const b = e.target.closest("button");
    if (b) { use(PAGES[view.dataset.page]); P.set = +b.dataset.set; renderSheet(); }
  });
  view.querySelector(".modes")?.addEventListener("click", e => {
    const b = e.target.closest("button");
    if (!b || b.dataset.mode === PAGES[view.dataset.page].mode) return;
    use(PAGES[view.dataset.page]); P.mode = b.dataset.mode; renderSlots(); showAddress(view);
  });
  view.querySelector(".by")?.addEventListener("click", e => {
    const b = e.target.closest("button");
    if (!b || b.dataset.by === PAGES[view.dataset.page].by) return;
    use(PAGES[view.dataset.page]); P.by = b.dataset.by; renderSlots(); showAddress(view);
  });
}

for (const view of document.querySelectorAll(".view")) {
  const buffPage = PAGES[view.dataset.buffs];
  if (buffPage?.buffs) { drawBuffView(view, buffPage); continue; }
  const consumePage = PAGES[view.dataset.consumes];
  if (consumePage?.consumes) { drawConsumeView(view, consumePage); continue; }
  const enchantPage = PAGES[view.dataset.enchants];
  if (enchantPage?.enchants) { drawEnchantView(view, enchantPage); continue; }
  const raidPage = PAGES[view.dataset.raids];
  if (raidPage?.raids) { drawRaidView(view, raidPage); continue; }
  const page = PAGES[view.dataset.page];
  if (!page) { view.innerHTML = `<header class="page"><h1>${esc(view.dataset.title)}</h1></header><p class="soon">Coming soon.</p>`; continue; }
  page.view = view;
  use(page);
  drawGearView(view);
}
