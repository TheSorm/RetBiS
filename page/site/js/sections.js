// The windows under the slot lists: hit items, set bonuses, zone items and target types. Hit items, zones and targets
// are half-width windows of small windows (nestWin), two to a row.

// One small window per slot with every item with hit in it, by its DPS with its hit counted (the rest of the gear 5%
// under the cap); its hit shows under its name.
function hitSection() {
  return nestWin("Hit items", ORDER.map(k => {
    const rows = P.lists.hitItems.filter(r => r.sl === k).map(r => listRow(r, {
      top: r.w ? BIS_MARK({}) : num(r.f, dpsTip(r)),
      meta: [`<span class="num">${pct(r.h)}</span> hit`, ...tagsOf(r)], tip: itemTip(r),
    })).join("");
    return rows ? win(SLOT_LABEL[k], rows, "mobwin", `<span class="shead">DPS vs. BiS<small>non hit capped</small></span>`) : "";
  }).join(""));
}

// Every ranked set by what all its bonuses add.
function setSection() {
  const rows = P.lists.sets.filter(v => v.b.some(b => b.v != null)).sort((a, b) => b.t - a.t || a.n.localeCompare(b.n));
  return twin("Set bonuses", ["Set", "Bonuses", "DPS from full set"], "big t-set", rows.map(v => {
    const tip = v.b.map(b => [`(${b.p})`, b.d || "", bonusNum(b)].join(TAB)).join("\n");
    // The set's icon is its main piece's (the chest, else the weapon), framed in that piece's quality.
    const q = v.mq ?? 4;
    const name = itemCell(iconLink({ id: v.mi, q }), `<span class="sname q${q}">${setLink(v)}</span>`, v.w ? `${v.w} worn` : "");
    const bonuses = `<div class="tcell tmid tbon">${v.b.map(b => `<b class="num${b.v != null && b.v > EB ? " gain" : ""}">${bonusNum(b)}</b>`).join('<span class="tsep">|</span>')}</div>`;
    return trow("", tip, [name, bonuses, dpsCell(`<span class="schg num${v.t > EB ? " gain" : ""}">${plus(v.t)}</span>`)]);
  }).join(""));
}

// One small window per raid: its header says what BiS gains there over no zone, and each item whose area types count
// in that raid is against BiS there, with no zone under it.
function zoneSection() {
  return nestWin("Zone items", P.zone.raids.map(z => {
    const rows = z.rows.map(r => {
      // An item with hit has its change with its hit counted too, in its number's hover text.
      const top = num(r.l, r.f != null || r.x ? dpsTip({ l: r.l, f: r.f, h: r.f != null, x: r.x }, "BiS in " + z.name) : "");
      const below = r.no ? plainNum(r.no.l, dpsTip({ l: r.no.l, x: r.no.x }, "BiS with no zone")) : "";
      const tip = [`${r.a}: ${r.e}`, r.r ? `Replaces ${r.r}` : "", d60Tip(r)].filter(Boolean).join("\n");
      return listRow(r, { top, below, meta: [SLOT_LABEL[r.sl] || esc(r.sl), ...tagsOf(r)], tip });
    }).join("");
    return win(z.name, rows, "mobwin zonewin", `<span class="shead">BiS ${plus(z.gain)}<small>over no zone</small></span>`);
  }).join(""));
}

// One small window per mob type or creature family. Its header says what BiS gains against that target over BiS with no
// mob type or family; each item in it is against BiS on that target (BiS items read BiS), with its DPS against a
// target with neither under it.
function mobSection() {
  return nestWin("Mob types and families", P.mob.groups.map(g => {
    const head = `<span class="shead"${g.ex ? ' title="Includes Exorcism, which the rotation casts only on Undead and Demons."' : ""}>` +
      `BiS ${plus(g.gain)}<small>over no ${g.fam ? "creature family" : "mob type"}</small></span>`;
    const rows = g.rows.map(r => {
      const top = r.w ? BIS_MARK({}) : num(r.lt, r.x ? dpsTip({ l: r.lt, x: 1 }, "BiS on " + g.name) : "");
      const below = r.no && !r.w ? plainNum(r.no.l, dpsTip({ l: r.no.l, x: r.no.x }, "BiS with no mob type or family")) : "";
      const replaces = (r.vs || r.no || {}).r;
      const tip = [r.e, replaces ? `Replaces ${replaces}` : "", d60Tip(r)].filter(Boolean).join("\n");
      return listRow(r, { top, below, meta: [SLOT_LABEL[r.sl] || esc(r.sl), ...tagsOf(r)], tip });
    }).join("");
    return win(esc(g.name), rows, "mobwin", head);
  }).join(""));
}
