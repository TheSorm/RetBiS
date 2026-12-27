// An enchant page: drawn like the consumable page (buffs.js, consumes.js), one window per gear slot, five rows tall.
// A row's second line names the profession an enchant needs, and a row with nothing there is one line (oneLine); its
// hover text names the item it was simmed on.
const ENCHANT_TEXT = {
  group: "enchants", cls: "cwin", oneLine: true,
  alone: "Stand-alone enchants", inKit: "On the gear",
  // The window names the slot, so "Enchant Gloves - Holy Power" shows as "Holy Power" and "Weapon Counterweight" as
  // "Counterweight"; a two-hand enchant is not marked (user, 2026-12-23).
  name: b => b.n.replace(/^Enchant [^-]+ - /, "").replace(/^Weapon /, ""),
  meta: b => (b.tags || []).map(esc).join(" · "),
  // Slots in the gear page's slot window order (ORDER, slots.js; user, 2026-12-24): weapon first, then head to feet.
  order: (a, b) => enchantAt(a) - enchantAt(b),
};
const enchantAt = s => {
  const i = ORDER.findIndex(k => SLOT_LABEL[k] === s.n);
  return i < 0 ? ORDER.length : i;
};

const drawEnchantView = (view, page) => drawValueView(view, page, page.enchants, ENCHANT_TEXT);
