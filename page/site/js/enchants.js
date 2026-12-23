// An enchant page: drawn like the consumable page (buffs.js, consumes.js), one window per gear slot, five rows tall.
// A row's second line names the profession an enchant needs; its hover text names the item it was simmed on.
const ENCHANT_TEXT = {
  group: "enchants", cls: "cwin",
  alone: "Stand-alone enchants", inKit: "On the gear",
  // The window names the slot, so "Enchant Gloves - Holy Power" shows as "Holy Power"; a 2H-only enchant says so below.
  name: b => b.n.replace(/^Enchant [^-]+ - /, ""),
  meta: b => [/^Enchant 2H /.test(b.n) ? "2H" : "", ...(b.tags || [])].filter(Boolean).map(esc).join(" · "),
};

const drawEnchantView = (view, page) => drawValueView(view, page, page.enchants, ENCHANT_TEXT);
