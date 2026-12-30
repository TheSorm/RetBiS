// The site's gear pages and the runs under runs/ each is built from. make_data.js reads the runs, build.js checks each
// page's tiers (inputs/tiers.json, by key) and export.js writes each page's results file.
//
// Every page is one BiS list of scripts/run.sh, which runs the same steps for each list into runs/<key>/, one folder per
// step; the list's own file in scripts/lists/ holds only what it lets in. A page shows a section once its run exists:
//   sets     the gear sets the page's toggle switches between, first set first: refine and alt_refine, the searches'
//            best gear refined
//   open     the set the page opens on, by its place in sets (0 when left out)
//   swap     the ranking of every item swapped into the first set, the page's slot lists
//   extra    side rankings whose items join the slot lists: items the search's level filter kept out (lowlevel), and
//            zone and mob-type items measured with no zone or target
//   zones    side rankings in each raid, and the one with no zone they are measured against
//   targets  the mob_<type> and family_<family> side rankings in dir, measured against none (no target)
//   buffs    the raid buff values in the first set (prebis -buff-values), the page's Raid Buffs view
//   consumes the consumable values in the first set (prebis -consumable-values), the page's Consumables view
//   enchants the enchant values in the first set (prebis -enchant-values), the page's Enchants view
//   kit      the first set with raid buffs, consumables and enchants each on or off (prebis -kit-values): the box atop
//            the Enchants, Raid Buffs and Consumables views
//   raids    each raid boss's changes to each set (prebis -boss-sets), one run per set in sets' order, in the fights of
//            inputs/<fights>: the page's Raids view
//   export   the results file in docs/, its title, its settings (inputs/) and, optionally, its notes (page/)

// The raids of the side runs' zones (run.sh side, zone_<step>), with the area types an item's bonus needs there.
const RAIDS = [
  { name: "Hyjal Summit", step: "hyjal", areas: [1, 2] },
  { name: "The Barrow Deeps", step: "barrow", areas: [7, 8] },
];

function gearPage({ key, pool, first, open = 0, export: exp }) {
  const run = step => `${key}/${step}`;
  return {
    key, pool,
    sets: [
      { label: first, search: run("refine") },
      { label: "Alternative", search: run("alt_refine") },
    ],
    open,
    swap: run("swap"),
    extra: [run("lowlevel"), run("zone_none"), run("mob_none")],
    zones: { none: run("zone_none"), raids: RAIDS.map(z => ({ name: z.name, run: run("zone_" + z.step), areas: z.areas })) },
    targets: { dir: key, none: run("mob_none") },
    buffs: run("buffs"),
    consumes: run("consumes"),
    enchants: run("enchants"),
    kit: run("kit"),
    raids: { fights: "boss_fights.json", runs: [run("raids"), run("raids_alt")] },
    export: exp,
  };
}

module.exports = [
  gearPage({
    // Phase 1 BiS opens on the Alternative (user, 2026-12-24).
    key: "t1-bis", pool: "raid", first: "Tier 1", open: 1,
    export: { file: "retribution_t1_bis.json", title: "Retribution Paladin tier 1 best in slot, WoW Forever", settings: "run_info.json" },
  }),
  gearPage({
    key: "pre-bis", pool: "all", first: "Tier 0.5",
    export: { file: "retribution_pre_bis.json", title: "Retribution Paladin pre-raid best in slot, WoW Forever", settings: "prebis_run_info.json" },
  }),
];
