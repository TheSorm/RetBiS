// A page's slot lists from its ranking (prebis -swap-from): each slot's items best first, what each set's bonuses are
// worth, and the items with hit.
const { byId, tips, r1, r2, itemBase, suffixStatsKey, bonusText, setPieces, wearable, mainPiece } = require("./game");
const runs = require("./runs");

// A ranking's set bonus values. Bonuses a paladin cannot reach (a dual-wield set's) are left out, and a set with none
// left is dropped. Each set: name (n), id, pieces worn (w), the pieces as its tooltip lists them (pc, np), its icon's
// piece (mi, mq), each bonus (b: pieces p, worth v or null with no room, text d, sa when v is another set's) and the
// full set's worth (t).
function setValues(values) {
  const sets = values.filter(v => v.bonuses.length).map(v => {
    const pieces = setPieces(v.id), max = wearable(pieces);
    const bonuses = v.bonuses.filter(b => b.pieces <= max);
    const main = mainPiece(pieces);
    return { n: v.set, id: v.id, w: v.worn, np: (tips.sets[v.id]?.p || pieces).length || undefined, mi: main?.id, mq: main?.quality,
      b: bonuses.map(b => ({ p: b.pieces, v: b.room ? b.worth : null, d: bonusText(v.id, b.pieces) || undefined })),
      cut: v.bonuses.length - bonuses.length };
  }).filter(v => v.b.length);
  // A bonus the sim cannot count beside a worn set with the same bonus (Lightforge Armor's 5-piece is Soulforge
  // Armor's 4-piece) takes the number that set's bonus has, a worn set's first, and sa names it.
  const spells = (id, p) => ((tips.sets[id] || {}).b || []).filter(([n]) => n === p).map(([, sp]) => sp).sort().join(",");
  const measured = new Map();
  for (const v of [...sets].sort((a, b) => b.w - a.w)) for (const b of v.b) {
    const k = spells(v.id, b.p);
    if (b.v != null && k && !measured.has(k)) measured.set(k, { v: b.v, sa: `${v.n} (${b.p})` });
  }
  const copied = [];
  for (const v of sets) for (const b of v.b) {
    const m = b.v == null && measured.get(spells(v.id, b.p));
    if (m) { b.v = m.v; b.sa = m.sa; copied.push(`${v.n} (${b.p}) from ${m.sa}`); }
  }
  for (const v of sets) {
    v.t = r1(v.b.reduce((s, b) => s + (b.v ?? 0), 0));
    for (const b of v.b) if (b.v != null) b.v = r1(b.v);
  }
  console.log("sets", sets.length, "· bonuses out of a paladin's reach:", sets.filter(v => v.cut).map(v => v.n + " " + v.cut).join(", ") || "none");
  console.log("bonuses with another set's number:", copied.join(", ") || "none");
  return sets.map(({ cut, ...v }) => v);
}

// One ranking row: the item, its hit (h), its change hit held at the cap (l) and with its hit counted (f), its source
// (s), and st, the index of its set in sets. x marks a swap past the expertise cap, whose l and f count its expertise in
// full (prebis exp_full).
function rowOf(setIndex) {
  return r => {
    const o = { ...itemBase(r.id, r.item), h: r.hit, l: r1(r.loss), s: r.source || "" };
    if (r.full_loss != null) o.f = r1(r.full_loss);
    if (r.exp_full) o.x = 1;
    if (r.worn) { o.w = 1; if (r.hit > 0 && o.f == null) o.f = 0; }
    // A set piece whose own piece switches a bonus on is measured without it (prebis -own-bonus); os is that piece
    // count and ob the loss with the bonus on.
    if (r.own_set) { o.os = r.own_set; o.ob = r1(r.set_loss); }
    // The same piece on the expertise base, the zero a swap past the expertise cap in its slot is set against.
    if (r.exp_base_loss != null) o.lx = r.exp_base_loss;
    if (r.exp_base_full_loss != null) o.fx = r.exp_base_full_loss;
    if (r.unconfirmed) o.u = 1;
    // Simmed again in 180 ± 60 s fights (runs.js withD60).
    if (r.d60) o.dn = 1;
    if (r.rank14) o.k = 1;
    if (r.rank_only) o.c = 1;
    const it = byId.get(r.id);
    const si = it?.setName ? setIndex.get("i" + it.setId) ?? setIndex.get("n" + it.setName) : undefined;
    if (si != null) o.st = si;
    if (r.replaces) o.r = r.replaces;
    if (r.set) o.t = r.set;
    // A ring or trinket in place of each worn one, by slot (prebis places): its change there, hit ignored (l), with
    // its hit counted (f). A worn item has only its own slot.
    if (r.places) {
      o.p = {};
      for (const p of r.places) {
        const c = { l: r1(p.loss) };
        if (p.full_loss != null) c.f = r1(p.full_loss);
        else if (r.worn && r.hit > 0) c.f = 0;
        if (p.exp_full) c.x = 1;
        o.p[p.slot] = c;
      }
    }
    return o;
  };
}

// The page's slot lists from its ranking j. extra names side rankings whose items join the lists; ties are the gear
// search's tie-break numbers (runs.searchTies) the rows take in place of their own.
function slotLists(j, extra, ties) {
  const sets = setValues(j.set_bonuses || []);
  // A set by its id, and by its name for a set the sim registers without one.
  const setIndex = new Map();
  sets.forEach((v, i) => { if (v.id) setIndex.set("i" + v.id, i); if (!setIndex.has("n" + v.n)) setIndex.set("n" + v.n, i); });
  const row = rowOf(setIndex);
  const slots = {};
  for (const [k, l] of Object.entries(j.slots)) slots[k] = l.map(row);

  // Side rankings' items join their slot lists, once each, when they are within the ranking's cutoff. A random-suffix
  // item's other suffixes are rows of their own, as in the ranking.
  let added = 0;
  for (const run of extra || []) {
    const x = runs.swap(run, j.pool);
    if (!x) { console.log("missing", run); continue; }
    for (const [k, l] of Object.entries(x.slots)) for (const r of l) {
      if (r.worn || r.loss > j.cutoff) continue;
      const o = row(r);
      if ((slots[k] ??= []).some(s => s.id === o.id && s.sx === o.sx)) continue;
      slots[k].push(o); added++;
    }
  }
  if (extra) console.log("added to slot lists", added);

  // A tie-break number replaces the row's own change (l) with the tie break's, to 0.01, its ± in percent (te) and the
  // BiS piece it was set against (tv). A ring or trinket takes it in the place of that piece, and as its own change when
  // that is the piece it replaces. Both items must carry the same hit, since the search sims the gear's real hit, and
  // the row must not be past the expertise cap, since its number counts expertise the search's gear could not. A row
  // simmed again in 180 ± 60 s fights keeps that number (user, 2026-12-27).
  for (const t of ties || []) {
    const list = slots[t.key] || [];
    const r = list.find(x => x.n === t.n), vs = list.find(x => x.n === t.vs && x.w);
    if (!r || !vs || r.dn || (r.h || 0) !== (vs.h || 0) || r.x || (t.place && r.p?.[t.place]?.x)) { console.log("search tie break not used:", t.n, "against", t.vs); continue; }
    const c = { l: r2(t.l), te: t.te, tv: t.vs };
    if (t.place && r.p?.[t.place]) Object.assign(r.p[t.place], c);
    if (!t.place || !r.p || r.r === t.vs) Object.assign(r, c);
  }

  // A slot whose BiS piece is measured without its own bonus is measured against that: every row's change is against
  // the BiS piece with the bonus counted out, so the piece reads 0.0 and the bonus stands beside it like any other set's.
  // A swap past the expertise cap is set against the piece measured on its own expertise base (lx, fx).
  const base = {};
  for (const [k, l] of Object.entries(slots)) {
    const w = l.find(r => r.w && r.os);
    if (!w) continue;
    const sl = w.l, sf = w.f, slx = w.lx ?? sl, sfx = w.fx ?? sf;
    base[k] = { n: w.n, p: w.os, l: sl, f: sf };
    for (const r of l) {
      const rl = r.x ? slx : sl, rf = r.x ? sfx : sf;
      r.l = r.te ? r2(r.l - rl) : r1(r.l - rl);
      if (r.ob != null) r.ob = r1(r.ob - rl);
      if (r.f != null) r.f = rf != null ? r1(r.f - rf) : undefined;
      if (r.w && !r.h) delete r.f;
    }
  }

  // Best first. A change within one sim's error bound of 0 ties with BiS, and BiS goes first among its ties. A row with a
  // tie-break number goes by that number.
  const eb = j.target_error_pct / 100 * j.ref_at_cap;
  const sortKey = r => r.te || Math.abs(r.l) > eb ? r.l : 0;
  for (const l of Object.values(slots)) l.sort((a, b) => sortKey(a) - sortKey(b) || (b.w || 0) - (a.w || 0) || a.l - b.l);
  // Random-suffix items the sim cannot tell apart (suffixStatsKey) show once: a BiS piece, else the first of them in the
  // list. same holds the others, with their names, links and sources.
  let merged = 0;
  for (const [k, l] of Object.entries(slots)) {
    const groups = new Map();
    for (const r of l) if (r.sx) { const key = suffixStatsKey(r.id, r.sx); groups.set(key, [...(groups.get(key) || []), r]); }
    const gone = new Set();
    for (const g of groups.values()) {
      if (g.length < 2) continue;
      const keep = g.find(r => r.w) || g[0];
      keep.same = g.filter(r => r !== keep).map(r => { gone.add(r); return { n: r.n, id: r.id, sx: r.sx, q: r.q, s: r.s }; });
      merged += keep.same.length;
    }
    slots[k] = l.filter(r => !gone.has(r));
  }
  console.log("random-suffix rows merged into one with the same stats:", merged);
  const hitItems = Object.entries(slots).flatMap(([k, l]) => l.filter(r => r.h > 0).map(r => ({ ...r, sl: k })))
    .sort((a, b) => (a.f ?? 0) - (b.f ?? 0) || a.l - b.l);
  const empty = Object.fromEntries(Object.entries(j.empty).map(([k, v]) => [k, r1(v)]));
  console.log("slot list rows", Object.values(slots).flat().length, "· hit items", hitItems.length, "· tie break rows", Object.values(slots).flat().filter(r => r.te).length);
  return { best: j.best_dps, bestCap: j.ref_at_cap, slots, sets, base, hitItems, empty };
}

module.exports = { slotLists };
