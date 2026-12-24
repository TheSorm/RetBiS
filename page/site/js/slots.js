// The slot windows: one per slot, each item with its DPS change against BiS (Detailed) or its tier (Simple). The weapon,
// libram, rings and trinkets come first (user, 2026-12-23), then the armour from head to feet.
const ORDER = ["main_hand", "ranged", "rings", "trinkets", "head", "neck", "shoulder", "back", "chest", "wrist", "hands", "waist", "legs", "feet"];
// What a slot window's numbers are, beside its title: against BiS with the item's own set bonus out, and for an item
// with hit, the change with the gear under the hit cap (its hit counts), then with hit held at the cap.
const SLOT_HEAD = `<span class="shead">DPS vs. BiS<small>no set bonus</small><small>non hit capped | hit capped</small></span>`;

// The DPS change. An item with hit shows its full impact, then the hit-ignored change, on one line: "+6.8 | −2.1",
// with both in its hover text. vs names what the change is against when that is not the window's BiS; then a plain
// number gets a hover text too, as does a swap past the expertise cap, to say so.
function changeNums(r, vs) {
  if (r.w) return BIS_MARK(r);
  if (r.h && r.f != null) return `<span class="schg spair" title="${esc(dpsTip(r, vs))}"><span class="sfull num${r.f < -EB ? " gain" : ""}">${sg(r.f)}</span>` +
    `<span class="ssep">|</span>${rowNum(r)}</span>`;
  return rowNum(r, vs || r.x ? dpsTip(r, vs) : "");
}

// One slot as a window. The Simple view shows each item's tier instead and lists the best tier first, each tier in
// tiers.json's order, then the untiered items in DPS order; its rows' hover texts start with the DPS change, above
// the set's bonuses. Rings' and trinkets' DPS hover texts read as their Detailed view's two changes, a line for each
// worn piece, and leave out "Replaces", since those lines name the pieces. A list that scrolls is marked, so its
// "Tier" header moves left by the scrollbar and stays over the boxes.
function renderSlot(k) {
  let rows = P.lists.slots[k] || [];
  if (!rows.length) return "";
  const simple = P.mode === "simple";
  const pair = PAIR[k] && rows.some(r => r.p);
  if (!simple && pair) return renderPair(k, rows);
  if (simple) rows = [...rows].sort(tierOrder);
  const names = pair && wornNames(k, rows);
  const changeTip = r => pair ? pairTip(k, r, names) : dpsTip(r);
  return win(SLOT_LABEL[k], rows.map(r => listRow(r, {
    ...(simple ? tierNums(r, changeTip(r)) : { top: changeNums(r) }), meta: tagsOf(r), marks: !simple || !tierOf(r),
    tip: simple ? [changeTip(r), itemTip(pair ? { ...r, r: "" } : r)].filter(Boolean).join("\n") : itemTip(r),
  })).join(""), simple && rows.length > 10 ? "scrolls" : "", simple ? `<span class="shead ttierhead">Tier</span>` : SLOT_HEAD);
}

// Rings and trinkets in the Detailed view: one list, each item with two changes, the top one in place of the upper worn
// piece and the bottom one in place of the lower (the ranking's places, r.p by slot). A worn piece reads BiS on its own
// line and has nothing on the other. A ranking run before places were recorded lists the slot as any other.
const PAIR = { rings: ["finger1", "finger2"], trinkets: ["trinket1", "trinket2"] };
// The row as it reads in place of the piece in slot s, or null when it has no change there.
function placeRow(r, s) {
  const p = r.p?.[s];
  if (!p) return null;
  const o = { ...r, l: p.l, f: p.f, x: p.x };
  if (p.te != null) o.te = p.te; else delete o.te;
  return o;
}
// The worn piece in each place, by name.
const wornNames = (k, rows) => Object.fromEntries(PAIR[k].map(s => [s, rows.find(r => r.w && r.p?.[s])?.n || "BiS"]));
// The row's DPS hover text in the Simple view: its change in place of each worn piece, a line each.
const pairTip = (k, r, names) =>
  PAIR[k].map(s => { const o = placeRow(r, s); return o ? dpsTip(o, names[s]) : ""; }).filter(Boolean).join("\n");
// A change within the error bound of 0 ties with BiS, as make_data sorts the slot lists.
const tieKey = r => r.te || Math.abs(r.l) > EB ? r.l : 0;
function renderPair(k, rows) {
  const [up, low] = PAIR[k];
  const best = r => Math.min(...PAIR[k].map(s => { const o = placeRow(r, s); return o ? tieKey(o) : Infinity; }));
  const bestL = r => Math.min(...PAIR[k].map(s => placeRow(r, s)?.l ?? Infinity));
  // Best change first, BiS first among its ties with the upper worn piece above the lower.
  const wornAt = r => !r.w ? 2 : r.p?.[up] ? 0 : 1;
  const list = [...rows].sort((a, b) => best(a) - best(b) || wornAt(a) - wornAt(b) || bestL(a) - bestL(b));
  // Each line's hover text names the worn piece it is against.
  const wornName = wornNames(k, rows);
  const line = (r, s) => { const o = placeRow(r, s); return o ? changeNums(o, wornName[s]) : ""; };
  return win(SLOT_LABEL[k], list.map(r => listRow(r, {
    top: line(r, up), below: line(r, low), meta: tagsOf(r), tip: itemTip({ ...r, r: "" }),
  })).join(""), "pairwin", SLOT_HEAD);
}

// The page's slot windows in its view, its view toggle lit, and the windows under them shown only in Detailed.
function renderSlots() {
  document.documentElement.style.setProperty("--sbw", scrollbarWidth() + "px");
  const grid = P.view.querySelector(".slotgrid.slots");
  grid.innerHTML = ORDER.map(renderSlot).join("");
  P.view.querySelector(".extras").hidden = P.mode === "simple";
  for (const b of P.view.querySelectorAll(".modes button")) b.setAttribute("aria-pressed", String(b.dataset.mode === P.mode));
  window.WH?.Tooltips?.attachTouchTooltips?.(grid);
}

// A list's scrollbar width (0 where scrollbars overlay the list), measured once on a hidden list.
let SBW;
function scrollbarWidth() {
  if (SBW != null) return SBW;
  const d = document.createElement("ul");
  d.className = "slist";
  d.style.cssText = "position: absolute; visibility: hidden; width: 100px; height: 50px; overflow-y: scroll";
  document.body.append(d);
  SBW = d.offsetWidth - d.clientWidth;
  d.remove();
  return SBW;
}
