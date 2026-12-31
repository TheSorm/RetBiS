// The windows every list is drawn in: a header and a list of rows, a fixed number of rows tall and scrolled for the rest.
const win = (title, rows, cls = "", head = "") =>
  `<section class="swin ${cls}"><div class="swin-head"><h3>${title}</h3>${head}</div><ul class="slist">${rows}</ul></section>`;
// One two-line row of a window: the icon, the name and a number on the right, then small text with a second number.
// side sits at the row's right edge, past both lines: the Simple view's tier box. A first-set item's row is gold; a
// second-set item's row is silver unless it is in the first set too. The second set's mark sits at the second line's
// right, before any number there; an item in both sets reads the first set's mark on top of it (user, 2026-12-23).
// source false leaves the source category out.
// The Simple view's slot lists pass marks false for an item with a tier: its row shows its tier box and background
// alone, as the first set's mark already did there (user, 2026-12-23).
function listRow(r, { top = "", below = "", side = "", meta = [], tip = "", marks = true, source = true }) {
  const alt = inAlt(r);
  if (alt && marks && r.w) { top ||= BIS_MARK(r); below = ALT_MARK(); }
  else if (alt && marks) below = ALT_MARK() + below;
  const small = [...meta, source ? srcCat(r) : ""].filter(Boolean).join(" · ");
  return `<li class="srow${r.w ? " worn" : alt ? " alt" : ""}"${tipAttr(tip)}>${iconLink(r)}` +
    `<div class="sbody"><div class="sline1">${nameLink(r)}${top}</div><div class="sline2"><span class="smeta">${small}</span>${below}</div></div>${side}</li>`;
}
// A three-column window: item, a middle column, DPS. The item cell is the icon, the name and a small line under it.
const twin = (title, cols, cls, rows) =>
  `<section class="swin ${cls}"><div class="swin-head"><h3>${title}</h3></div>` +
  `<div class="thead">${cols.map(c => `<span>${c}</span>`).join("")}</div><ul class="slist">${rows}</ul></section>`;
const trow = (cls, tip, cells) => `<li class="trow ${cls}"${tipAttr(tip)}>${cells.join("")}</li>`;
const itemCell = (icon, name, small) => `<div class="tcell titem">${icon}<div class="sbody">${name}<div class="smeta">${small}</div></div></div>`;
// The DPS cell: a number, and a second one under it.
const dpsCell = (top, below = "") => `<div class="tcell tdps">${top}${below ? `<div class="tsub">${below}</div>` : ""}</div>`;
// A window of small windows (zones, targets): half the page wide, as tall as its neighbours.
const nestWin = (title, wins) => `<section class="swin big mobs"><div class="swin-head"><h3>${title}</h3></div><div class="mobgrid">${wins}</div></section>`;
