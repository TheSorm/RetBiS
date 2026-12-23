// A consumable page: drawn like the raid buff page (buffs.js), its rows' second line naming the profession or world
// event a consumable needs. Its windows are five rows tall and scroll (cwin, user 2026-12-22), and a mana slot's rows
// show their DPS change under their mana (user, 2026-12-22: Fishliver Oil's worth is its 20% attack speed).
const CONSUME_TEXT = {
  group: "consumes", cls: "cwin", manaDps: true,
  alone: "Stand-alone consumables", inKit: "In the default consumables",
  name: b => b.n,
  // Then which of its stats the build already gives (user, 2026-12-22), e.g. "Strength covered by Juju Power".
  meta: b => [...(b.tags || []), ...(b.cv || [])].map(esc).join(" · "),
};

const drawConsumeView = (view, page) => drawValueView(view, page, page.consumes, CONSUME_TEXT);
