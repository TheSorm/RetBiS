// The Simple view's hand-set tiers (P.tiers, by rowKey: [tier, comment, hit, at, role], at the entry's place in its
// list and role "tank", "caster" or "").
// The box's hover text is the item's DPS change. A box with a comment has a "!" icon left of it whose hover text is
// the comment, and a hit item's box shows HIT under its tier. A tank item has a shield left of those, a caster item the
// mage's class icon. Only that icon's hover text asks to pass the item to that role (ROLE_NOTE).
// A tier is any text. Its first letter sets its colour, an item quality's (S legendary, A epic, B rare, C uncommon,
// D common, any other letter poor), and its place: S, then A to Z, then a tier starting with no letter. Each + moves
// it up within its letter and each - down, so "C-" follows "C".
// A row's key: its item id, with the suffix of a random-suffix item, since one item can show with several suffixes
// (read_tiers.js keys the tiers the same way).
const rowKey = r => r.sx ? `${r.id}:${r.sx}` : String(r.id);
const tierOf = r => P.tiers[rowKey(r)];
const TIER_QUALITY = { S: 5, A: 4, B: 3, C: 2, D: 1 };
const tierLetter = t => t[0].toUpperCase();
const tierRank = t => {
  const l = tierLetter(t);
  const base = l === "S" ? 0 : /[A-Z]/.test(l) ? l.charCodeAt(0) - 64 : 99;
  return base - ((t.match(/\+/g) || []).length - (t.match(/[-−]/g) || []).length) / 10;
};
// Best tier first; within one tier, items keep the order tiers.json lists them in; untiered items keep the slot list's
// DPS order after them.
const tierOrder = (a, b) => {
  const ta = tierOf(a), tb = tierOf(b);
  return (ta ? tierRank(ta[0]) : Infinity) - (tb ? tierRank(tb[0]) : Infinity) || (ta ? ta[3] : 0) - (tb ? tb[3] : 0);
};
const ROLE_NOTE = {
  tank: "A good item, but pass it to tanks if they need it.",
  caster: "A good item, but pass it to casters if they need it.",
};
function tierBox(r, tip = dpsTip(r)) {
  const [t, c, hit, , role] = tierOf(r);
  const box = `<span class="tier tq${TIER_QUALITY[tierLetter(t)] ?? 0}${hit ? " thit" : ""}" title="${esc(tip)}">${esc(t)}</span>`;
  const icons = (role ? `<span class="trole t${role}" title="${esc(ROLE_NOTE[role])}"></span>` : "") +
    (c ? `<span class="tinfo" title="${esc(c)}"></span>` : "");
  return icons ? `<span class="tside">${icons}${box}</span>` : box;
}
// In the Simple view a row shows its tier in place of its numbers; a BiS item with none keeps its BiS mark. tip is the
// box's hover text when it is not the item's change against BiS (rings and trinkets).
const tierNums = (r, tip) => tierOf(r) ? { side: tierBox(r, tip) } : { top: r.w ? BIS_MARK(r) : "" };
