// The gear sheet: a set laid out like the character window, the left column with the weapon at its foot, the right
// column with the libram, and the middle box as tall as both with the set's DPS, stats and a link to it in the sim. A
// two-hander leaves no off hand, so the sheet has no such slot.
const SHEET_LEFT = ["head", "neck", "shoulder", "back", "chest", "shirt", "tabard", "wrist", "main_hand"];
const SHEET_RIGHT = ["hands", "waist", "legs", "feet", "finger1", "finger2", "trinket1", "trinket2", "ranged"];

// One slot in two lines: the slot with its enchant, then the item. The slot lists show the source. pcs holds the worn
// pieces of each set by set id.
function gslot(slot, g, side, pcs) {
  const label = `<span class="gslotname">${SLOT_LABEL[slot]}</span>`;
  if (!g) return `<div class="gslot ${side} none"><span class="gicon"></span><div class="ginfo"><span class="glabel">${label}</span><span class="gname">&nbsp;</span></div></div>`;
  // A set piece's Wowhead tooltip counts the set's worn pieces, so it shows which bonuses are on.
  const worn = g.sid ? pcs[g.sid] : null;
  const ench = !g.e ? "" : !g.ee ? `<span class="gench">${esc(g.e)}</span>` :
    `<a class="gench" href="${WOWHEAD}${g.ee.it ? "item=" + g.ee.it : "spell=" + g.ee.sp}" ${LINK}><img src="${iconUrl(g.ee.ic, "small")}" alt="" width="15" height="15">${esc(g.e)}</a>`;
  return `<div class="gslot ${side}">${iconLink(g, true, worn)}<div class="ginfo"><span class="glabel">${label}${ench}</span>` +
    `${nameLink(g, "gname", worn)}</div></div>`;
}

// The middle box (user, 2026-12-22): the set's DPS centred on top, labelled after the number, then the character stats in the sim's own groups,
// rows and formats (prebis -sheet), the melee hit and expertise rows with their caps, then a link that opens the set in the sim. Without
// a sheet it shows the gear's hit and cap alone.
const cstat = ([, n, v, pc, school]) => pc ? v.toFixed(2) + "%" : Math.round(v) + (school ? ` (+${Math.round(school)})` : "");
function centerBox(s) {
  // Each set shows its gap to the other one (the first set to the second), so the box keeps its layout when the toggle
  // switches sets (user, 2026-12-22).
  const other = P.sets[P.set ? 0 : 1];
  const head = `<div class="cdps"><div class="cnum"><b>${f1(s.dps)}</b><span>DPS</span></div>` +
    (other ? `<em class="num">${sg(other.dps - s.dps)} against ${esc(other.label)}</em>` : "") + `</div>`;
  if (!s.st) return head + `<div class="cstats"><div class="crow"><span>Hit / cap</span><b><span class="${s.hit >= s.cap ? "hcap" : "hunder"}">` +
    `${pct(s.hit)}</span> / ${pct(s.cap)}</b></div></div>`;
  let grp = "", rows = "";
  for (const r of s.st) {
    if (r[0] !== grp) rows += `<div class="cgrp">${esc(grp = r[0])}</div>`;
    // The melee hit that stops misses: the sheet's hit plus the gear hit rating the gear still lacks. The hit is green
    // at or over the cap and orange under it (user, 2026-12-22). Expertise shows its dodge cap the same way (user,
    // 2026-12-23). 10 rating is 1% of either.
    const capped = r[1] === "Melee Hit" ? [s.hit, s.cap] : r[1] === "Expertise" && s.expCap != null ? [s.exp, s.expCap] : null;
    const cap = capped ? `<i> / ${(r[2] + (capped[1] - capped[0]) / 10).toFixed(2)}%</i>` : "";
    const val = capped ? `<span class="${capped[0] >= capped[1] - 0.01 ? "hcap" : "hunder"}">${cstat(r)}</span>` : cstat(r);
    rows += `<div class="crow"><span>${esc(r[1])}</span><b>${val}${cap}</b></div>`;
  }
  return head + `<div class="cstats">${rows}</div>` +
    `<a class="clink" href="${s.link}" ${LINK}>Open in WoWSims<svg viewBox="0 0 16 16" width="12" height="12" aria-hidden="true">` +
    `<path d="M6 3H3v10h10v-3M9 2h5v5M14 2 7 9" fill="none" stroke="currentColor" stroke-width="1.6"/></svg></a>`;
}

// The page's sheet in its set P.set; its toggle lights that set's button.
function renderSheet() {
  const s = P.sets[P.set];
  const by = {}; for (const g of s.gear) by[g.slot] = g;
  // The worn pieces of each set, as the set lists them (pcs: the piece a crafted or vendor version counts as).
  const pcs = {};
  for (const g of s.gear) if (g.sid) (pcs[g.sid] ??= []).push(g.pcs ?? g.id);
  const center = `<div class="gcenter">${centerBox(s)}</div>`;
  const sheet = P.view.querySelector(".sheet");
  sheet.innerHTML = `<div class="gcol left">${SHEET_LEFT.map(k => gslot(k, by[k], "left", pcs)).join("")}</div>${center}` +
    `<div class="gcol right">${SHEET_RIGHT.map(k => gslot(k, by[k], "right", pcs)).join("")}</div>`;
  for (const b of P.view.querySelectorAll(".sets button")) b.setAttribute("aria-pressed", String(+b.dataset.set === P.set));
  // On touch devices Wowhead binds a tap tooltip to each link once at load; links drawn later need it again.
  window.WH?.Tooltips?.attachTouchTooltips?.(sheet);
}
