// A raid buff page, and a consumable page (consumes.js) drawn the same way: what the whole default kit adds at the top,
// then one window per slot, four to a row, each buff or consumable with what it adds over none in its slot. Slots with
// one entry share a page-wide window below, sorted the same way. Slots sort by how long their buff lasts, longest first,
// then by their best entry, with the mana slots last (user, 2026-12-24); the enchant page sorts its slots as the gear
// page does (T.order).

// A buff's gain as the page shows it: ~0.0 within its sim's bound, green past it.
function buffNum(v, bound, tip = "", cls = "") {
  const text = Math.abs(v) <= bound ? "~0.0" : (v > 0 ? "+" : "−") + f1(Math.abs(v));
  return `<span class="schg num${v > bound ? " gain" : ""}${cls}"${tipAttr(tip)}>${text}</span>`;
}
// A haste enchant's gain carries how far it moves with the gear's haste (b.hx; user, 2026-12-27): "±0.6" in gray
// beside the gain, on the same line, short so the name keeps its room.
const hastePm = b => b.hx != null ? `<span class="schg num bpm">±${f1(b.hx)}</span>` : "";
const hasteTip = b => b.hx != null ? `± ${f1(b.hx)} with the gear's haste ± 1%.` : "";
// A buff's icon and name, linked to its spell or item on Wowhead Forever. A name's part in brackets (its rank, its
// set) goes on the row's second line.
const buffImg = b => ICON_OF[b.wh] ? `<img src="${iconUrl(ICON_OF[b.wh])}" alt="" width="30" height="30" loading="lazy">` : "";
const buffIcon = b => `<a class="gicon bicon" href="${WOWHEAD}${b.wh}" ${LINK} tabindex="-1" aria-hidden="true">${buffImg(b)}</a>`;
const buffName = b => b.n.replace(/ \((.+)\)$/, "");
// A count in brackets is how many a fight gets (Power Infusion (1)), a fraction a talent's points.
const buffRank = b => {
  const r = (b.n.match(/ \((.+)\)$/) || [])[1] || "";
  return r === "1" ? "once per fight" : /^\d+$/.test(r) ? `${r} per fight` : /^\d+\/\d+$/.test(r) ? `${r} talent points` : r;
};

// A consumable or enchant that works against one creature type only (b.oa) shows its DPS against that type, in pink (btarget;
// user, 2026-12-30).
const onlyType = b => b.oa === "Undead" ? b.oa : b.oa + "s";
const onlyTip = b => b.oa ? `Only against ${onlyType(b)}.` : "";

// A mana buff's mana per second over none, in blue, ~0.0 under 0.05. The unit is in the window's header, where
// "Mana/s" is blue too.
const manaNum = m => `<span class="schg num bmana">${Math.abs(m) < 0.05 ? "~0.0" : (m > 0 ? "+" : "−") + f1(Math.abs(m))}</span>`;
const MANA = '<span class="bmana">Mana/s</span>';

// What the raid buff page says where the consumable and enchant pages say otherwise (CONSUME_TEXT, ENCHANT_TEXT). group
// is the page's part of the box at the top (kitBox). Its slot windows are three rows tall and scroll (rwin, user
// 2026-12-24).
const BUFF_TEXT = {
  group: "buffs", cls: "rwin", alone: "Stand-alone buffs", inKit: "In the default raid buffs",
  name: buffName,
  meta: b => esc(buffRank(b)),
};

const drawBuffView = (view, page) => drawValueView(view, page, page.buffs, BUFF_TEXT);

// The box atop the Enchants, Raid Buffs and Consumables pages, the same on all three (user, 2026-12-22): the full DPS as
// the base (the gear alone) plus each group's share (page.kit, data/kit.js), the page's own group marked, so the four add up; then
// the mana gained the same way, beside the mana spent. A part's sign is its operator alone. Both sums are rows of one
// grid, so the mana row's numbers and signs sit under the DPS row's (user, 2026-12-22); the DPS row's labels name both
// rows' parts, and the mana row's only labels are "Mana/s" and "Mana used".
const KIT_PARTS = [["enchants", "Enchants"], ["buffs", "Raid buffs"], ["consumes", "Consumables"]];
function kitBox(page, cur) {
  const K = page.kit;
  if (!K) return "";
  const stat = (label, value, cls, tip, own = false, extra = "") => `<div class="bstat${own ? " bcur" : ""}${extra}"${tipAttr(tip)}>` +
    (label ? `<span class="blabel">${label}</span>` : "") + `<span class="bval num ${cls}">${value}</span></div>`;
  const op = c => `<span class="bop" aria-hidden="true">${c}</span>`;
  const term = (k, label, v, cls, tip) => op(v < 0 ? "−" : "+") + stat(label, f1(Math.abs(v)), v < 0 && cls === "gain" ? "loss" : cls, tip, k === cur);
  const shareTip = (label, p) => `${label}' share: what they add, averaged over every order the enchants, raid buffs and consumables could be ` +
    `added in, so the base and the three shares add up to the total. Taken away alone from everything, they cost ${f1(p.without)} DPS.`;
  return `<section class="bsum" aria-label="DPS and mana, split by source">` +
    stat("DPS", f1(K.total), "", "With the gear's enchants and the default raid buffs and consumables.") + op("=") +
    stat("Base", f1(K.gear), "", "The gear alone: no enchants, raid buffs or consumables.") +
    KIT_PARTS.map(([k, label]) => term(k, label, K.parts[k].dps, "gain", shareTip(label, K.parts[k]))).join("") +
    // The DPS row leaves the divider's and Mana used's columns empty.
    `<span class="bfill"></span><span class="bfill"></span><span class="bline"></span>` +
    stat("Mana/s", f1(K.manaTotal), "bmana", "Mana per second from every source, consumables' own mana included, with everything on.") + op("=") +
    stat("", f1(K.manaGear), "bmana", "Base: mana per second from regeneration alone, no enchants, raid buffs or consumables.") +
    KIT_PARTS.map(([k, label]) => term(k, "", K.parts[k].mana, "bmana",
      `${label}' share of the mana gained per second, averaged over every order the three could be added in.`)).join("") +
    `<span class="bgap"></span>` +
    stat("Mana used", f1(K.use), "bused", "The mana the rotation spends per second with everything on." +
      (K.use > K.manaTotal ? ` The mana Ret starts with covers the ${f1(K.use - K.manaTotal)} it gains less.` : ""), false, " buse") +
    `</section>`;
}

function drawValueView(view, page, B, T) {
  const bound = b => (b.tb ? B.tie : B.te) / 100 * B.ref;
  const dpsText = (b) => Math.abs(b.g) <= bound(b) ? "~0.0" : (b.g > 0 ? "+" : "−") + f1(Math.abs(b.g));
  // An entry's sort key: mana per second in a mana slot, else DPS. Slots with the same time sort by their best entry's.
  const key = b => b.m ?? b.g;
  // A slot's best entry against any target: one that works against a single creature type (b.oa) does not move the slot.
  const best = s => Math.max(...(s.b.some(b => !b.oa) ? s.b.filter(b => !b.oa) : s.b).map(key));
  const time = s => s.t === "permanent" ? Infinity : s.t;
  const byTime = (a, b) => !!a.mana - !!b.mana || (time(a) === time(b) ? best(b) - best(a) : time(b) - time(a));
  const sorted = [...B.slots].sort(T.order || byTime);
  const slots = sorted.filter(s => s.b.length > 1);
  const singles = sorted.filter(s => s.b.length === 1).map(s => ({ ...s.b[0], slot: s.n }));

  // A mana entry's row shows mana/s on its first line; with T.manaDps its DPS change sits under it, on the second.
  // s.sn is a note on how the slot was simmed, in every row's hover text.
  // A hand-written note takes the place of how a raid consumable was simmed (b.bs; user, 2026-12-25).
  const row = (b, vs, s) => {
    // A default entry's row is marked by its background alone (srow.worn).
    const meta = [T.meta(b), b.ne ? '<span class="btag none">no effect</span>' : ""].filter(Boolean).join(" · ");
    const tip = [b.m != null ? `Mana/s vs ${vs}: ${b.m >= 0 ? "+" : "−"}${Math.abs(b.m).toFixed(2)}` : "", onlyTip(b), `DPS ${b.oa ? "against " + onlyType(b) : "vs " + vs}: ${dpsText(b)}`,
      b.sa ? `Same effect as ${b.sa}, so the same number` : "", b.k ? T.inKit : "",
      ...(b.cv || []), b.note || b.bs || "", s?.sn || "", d60Tip(b), hasteTip(b)].filter(Boolean).join("\n");
    const both = b.m != null && T.manaDps;
    // With T.oneLine a row with nothing for its second line leaves it out and is shorter (srow.one).
    const one = T.oneLine && !meta && !both;
    return `<li class="srow${b.k ? " worn" : ""}${one ? " one" : ""}"${tipAttr(tip)}>${buffIcon(b)}<div class="sbody"><div class="sline1">` +
      `<a class="sname" href="${WOWHEAD}${b.wh}" ${LINK}>${esc(T.name(b))}</a>${b.m != null ? manaNum(b.m) : buffNum(b.g, bound(b), "", b.oa ? " btarget" : "") + hastePm(b)}</div>` +
      (one ? "" : `<div class="sline2"><span class="smeta">${meta}</span>${both ? buffNum(b.g, bound(b)) : ""}</div>`) + `</div></li>`;
  };
  const head = text => `<span class="shead">${text}</span>`;
  const manaHead = T.manaDps ? `${MANA} | DPS vs none` : `${MANA} vs none`;
  const cls = ["bwin", T.cls].filter(Boolean).join(" ");
  const windows = slots.map(s => win(esc(s.n), [...s.b].sort((a, b) => key(b) - key(a)).map(b => row(b, "none in this slot", s)).join(""), cls,
    head(s.mana ? manaHead : "DPS vs none"))).join("");
  // The entries alone in their slot: one page-wide window, its rows four to a line. A mana entry's row shows mana/s, in
  // blue like the header's "Mana/s".
  const alone = singles.length ? win(T.alone, singles.map(b => row(b, "without it")).join(""), cls + " bwide",
    head(singles.some(b => b.m != null) ? `DPS or ${MANA} vs none` : "DPS vs none")) : "";
  const ties = B.slots.some(s => s.b.some(b => b.tb));

  view.innerHTML = `<header class="page"><h1>${esc(view.dataset.title)}</h1></header>` + kitBox(page, T.group) +
    `<div class="slotswrap bwrap"><div class="bgrid">${windows}</div>${alone}</div>` +
    `<footer>Sims: WoWSims Forever ${esc((page.forever || "").replace(/^(\S+) \((.+)\)$/, "$2 ($1)"))}, 95% confidence interval ±${B.te}% of DPS ` +
    `(±${f1(B.te / 100 * B.ref)})${ties ? `, tie break rows ±${B.tie}% (±${(B.tie / 100 * B.ref).toFixed(2)})` : ""}, seed ${page.sim.seed} · ` +
    `<a href="${page.file}">data</a> · <a href="https://github.com/TheSorm/RetBis">source</a></footer>`;
}
