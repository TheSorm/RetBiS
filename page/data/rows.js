// Every item row a page's data holds, for the passes that touch them all (sources, icons, unobtainable items).
const gearRows = p => p.sets.flatMap(s => s.gear);
// A list row's same-stats items (lists.js same) count as rows here, so they get sources and categories too.
const listRows = p => {
  if (!p.lists) return [];
  const l = [...Object.values(p.lists.slots).flat(), ...p.lists.hitItems];
  return [...l, ...l.flatMap(r => r.same || [])];
};
const targetRows = p => [...(p.zone?.raids || []).flatMap(z => z.rows), ...(p.mob?.groups || []).flatMap(g => g.rows)];
// The raid bosses' items and the ones they replace.
const bossRows = p => (p.raids?.raids || []).flatMap(r => r.bosses).flatMap(b => b.sets).filter(Boolean)
  .flatMap(s => [...s.items, ...s.worn]).flatMap(r => r.o ? [r, r.o] : [r]);
const allRows = p => [...gearRows(p), ...listRows(p), ...targetRows(p), ...bossRows(p)];

// Leaves out every list and target row keep() refuses. Gear is not filtered: a set wearing such an item stops the build.
function filterRows(p, keep) {
  if (gearRows(p).some(r => !keep(r))) throw new Error("a best set wears an unobtainable item: rerun it");
  if (p.lists) {
    for (const k of Object.keys(p.lists.slots)) p.lists.slots[k] = p.lists.slots[k].filter(keep);
    p.lists.hitItems = p.lists.hitItems.filter(keep);
  }
  for (const z of p.zone?.raids || []) z.rows = z.rows.filter(keep);
  for (const g of p.mob?.groups || []) g.rows = g.rows.filter(keep);
}

module.exports = { gearRows, allRows, filterRows };
