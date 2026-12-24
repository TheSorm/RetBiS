// Hover texts: each title shows in Wowhead's tooltip frame (its table of corner cells) instead of the browser's own,
// up and to the right of the pointer as Wowhead places its tooltips. The title moves to data-tip on first hover so
// the browser's tooltip never shows. Over a link Wowhead draws its own tooltip for, this one stays hidden.
const tip = document.createElement("div");
tip.className = "wowhead-tooltip owntip";
tip.innerHTML = '<table><tbody><tr><td></td><th style="background-position: right top;"></th></tr>' +
  '<tr><th style="background-position: left bottom;"></th><th style="background-position: right bottom;"></th></tr></tbody></table>';
document.body.append(tip);
const tipText = tip.querySelector("td");
const WH_TIP = /wowhead\.com\/forever\/(item|spell|npc|quest|item-set|object)=/;
let tipFor = null;

const span = (cls, text) => { const s = document.createElement("span"); s.className = cls; s.textContent = text; return s; };
// Plain lines stay text; a run of tabbed lines becomes one grid, so their cells line up, with a gray bar between
// cells. A number cell sits right, and a gain above the error bound is green, as in the windows.
// The "DPS vs BiS: " line's numbers show a loss red and a gain green.
function fillTip(text) {
  tipText.replaceChildren();
  let grid = null;
  for (const line of text.split("\n")) {
    if (!line.includes(TAB)) {
      grid = null;
      const d = document.createElement("div"); tipText.append(d);
      if (!line.startsWith(DPS_LINE)) { d.textContent = line; continue; }
      for (const part of line.split(/([+−]\d+(?:\.\d+)?|\|)/)) {
        if (part) d.append(span(part === "|" ? "tbar" : part[0] === "+" ? "tgain" : part[0] === "−" ? "tloss" : "", part));
      }
      continue;
    }
    const cells = line.split(TAB);
    if (!grid) {
      grid = document.createElement("div"); grid.className = "tipgrid";
      grid.style.gridTemplateColumns = `auto repeat(${cells.length - 1}, auto auto)`;
      tipText.append(grid);
    }
    cells.forEach((c, i) => {
      if (i) grid.append(span("tsep", "|"));
      const n = /^([+−~(]?\d|n\/a$)/.test(c);
      grid.append(span((i ? "" : "tlab ") + (n ? "tnum" : "") + (/^\+\d/.test(c) && parseFloat(c.slice(1)) > EB ? " gain" : ""), c));
    });
  }
}
function placeTip(x, y) {
  const w = tip.offsetWidth, h = tip.offsetHeight, pad = 8;
  let left = x + 15, top = y - h - 15;
  if (left + w > innerWidth - pad) left = Math.max(pad, x - w - 15);
  if (top < pad) top = Math.min(y + 20, innerHeight - h - pad);
  tip.style.left = left + "px"; tip.style.top = top + "px";
}
// A justified comment that wraps fills its widest width (the td's max-width), so its lines stretch and its last line
// can be a word or two. It gets the narrowest width that keeps the same number of lines instead, so every line is
// about as full and the box fits the text. The tip is measured at the window's top left corner, since left where it last
// showed, near the right edge, it would wrap early.
function fitTip() {
  tipText.style.width = "";
  tip.style.left = tip.style.top = "0px";
  if (!tip.classList.contains("tipjust")) return;
  // The natural width rounded up, since a cell pinned at a width rounded down wraps a line.
  const h = tipText.offsetHeight;
  let lo = 120, hi = Math.ceil(tipText.getBoundingClientRect().width) + 1;
  while (hi - lo > 2) {
    const mid = (lo + hi) >> 1;
    tipText.style.width = mid + "px";
    if (tipText.offsetHeight > h) lo = mid; else hi = mid;
  }
  tipText.style.width = hi + "px";
}
function hideTip() { tipFor = null; tip.style.visibility = "hidden"; armed = null; }
// On touch a source category works as Wowhead's links do: the first tap shows its hover text, the second opens it.
let armed = null, touch = false;
document.addEventListener("pointerdown", e => { touch = e.pointerType !== "mouse"; }, true);
document.addEventListener("click", e => {
  const a = e.target.closest?.("a.scat");
  if (!a || !touch || a === armed) return;
  e.preventDefault();
  armed = a;
});
document.addEventListener("pointerover", e => {
  const el = e.target.closest?.("[title], [data-tip]");
  if (el?.hasAttribute("title")) { el.dataset.tip = el.title; el.removeAttribute("title"); }
  const link = e.target.closest?.("a[href]");
  if (!el || !el.dataset.tip || (link && WH_TIP.test(link.href) && !link.dataset.disableWowheadTooltip)) return hideTip();
  if (el !== tipFor) {
    // The tip's numbers are coloured against the error bound of the page it is on.
    const page = PAGES[el.closest(".view")?.dataset.page];
    if (page) use(page);
    tipFor = el; fillTip(el.dataset.tip); tip.classList.toggle("tipjust", el.matches(".tinfo, .tnote"));
    fitTip();
  }
  tip.style.visibility = "visible";
  moveTip(e);
});
// A tier box's tip and its comment's tip (on the "!" icon, or on a role icon that holds the comment, .tnote) open from
// the element's top right corner, so they stay put while the pointer moves over it; every other tip follows the pointer.
function moveTip(e) {
  if (!tipFor.matches(".tier, .tinfo, .tnote")) return placeTip(e.clientX, e.clientY);
  const r = tipFor.getBoundingClientRect(), inset = Math.round(r.width * 0.38);
  placeTip(r.right - inset, r.top + inset);
}
document.addEventListener("pointermove", e => { if (tipFor && e.pointerType === "mouse") moveTip(e); });
// A tap shows the text until the next tap elsewhere or a scroll; a mouse hides it on leaving the element.
document.addEventListener("pointerout", e => { if (tipFor && e.pointerType === "mouse" && !tipFor.contains(e.relatedTarget)) hideTip(); });
document.addEventListener("pointerdown", e => { if (tipFor && !tipFor.contains(e.target)) hideTip(); });
addEventListener("scroll", hideTip, { capture: true, passive: true });
