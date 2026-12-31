# The site

`scripts/run.sh page` builds the site in `docs/` from the runs in `runs/<list>/<step>`, in four steps.
Each step needs `FOREVER` set to a WoWSims Forever checkout.

| Step | Reads | Writes |
|---|---|---|
| `make_data.js` | `runs/`, the Forever database, `inputs/` | `bisdata.json` (gitignored) |
| `fetch_icons.js` | `bisdata.json` | `icons_map.json` |
| `build.js` | `site/`, `bisdata.json`, `icons_map.json`, `inputs/tiers.json` | `docs/index.html` |
| `export.js` | `bisdata.json`, `inputs/*run_info.json`, `notes.json` | each page's results file in `docs/` |

`pages.js` lists the gear pages (Phase 1 BiS and Pre BiS); each reads `runs/<key>/<step>`, one folder per step of
`scripts/run.sh`. Both pages go through the same code, so a page shows a section whenever its runs exist. To add a
page, add a list file in `scripts/lists/`, a `gearPage` entry in `pages.js` and a view in `site/body.html`. The site
opens on Phase 1 BiS Gear, or on the first page with data while Phase 1 BiS has none.

## Data (`data/`, used by `make_data.js`)

- `game.js`: the Forever database and tooltips, and helpers for items, enchants and sets.
- `runs.js`: reads any of a run's JSON files, a ranking, a search's best gear with its character stats and WoWSims
  link (`<pool>.sheet.json`, `scripts/run.sh`'s `sheets` step), and a search's tie break from `run.log`. A ranking,
  enchant or consumable run takes its weapon and haste rows from the `haste` step's rerun in 180 ± 60 s fights
  (`<step>_d60`; `swap_d60` for the rankings simmed in the swap's fight), and those rows' hover texts say so.
- `notes.js`: reads a value page's hand-written notes (`buff_notes.json` and the like) and checks their names, and
  `slot_times.json`, how long each raid buff and consumable slot's buff lasts, which orders those pages' slots.
- `lists.js`: a page's slot lists from its ranking, plus set bonus values and hit items. Random-suffix items with the
  same stats show as one row.
- `targets.js`: the zone and mob-type windows from the side rankings.
- `sources.js`: newer sources, the BoE mark, and each item's source category and link.
- `rows.js`: every row a page holds, for the passes over all of them.
- `buffs.js`: a page's raid buff values (`prebis -buff-values`), with the hand-written notes in `buff_notes.json`.
- `consumes.js`: a page's consumable values (`prebis -consumable-values`) in the raid buffs' shape, with the
  hand-written notes in `consumable_notes.json`. The rows that work against one creature type only (slaying potions,
  Holy Water) come from the `consumes_target` step, each simmed against its type.
- `enchants.js`: a page's enchant values (`prebis -enchant-values`) in the same shape, with the hand-written notes in
  `enchant_notes.json`.
- `raids.js`: each raid boss's changes to each gear set (`prebis -boss-sets`), in the fights of `inputs/boss_fights.json`,
  and which boss drops each item.
- `kit.js`: a page's DPS and mana split into the gear and the raid buffs', consumables' and enchants' shares
  (`prebis -kit-values`), the box atop those three pages.

## Site (`site/`, joined by `build.js` into one file)

- `head.html`, `body.html`: the page shell. Each view is a page in the side menu.
- `css/`: `base` (layout, menu, toggles), `sheet` (gear sheet), `windows` (slot lists and the windows under them),
  `tiers` (tier boxes), `buffs` (raid buff and consumable pages), `raids` (raid page), `tooltip` (hover texts).
- `js/`, in build order:
  - `data.js`: the data, each page's state, `use()`.
  - `format.js`: numbers, links and hover text lines.
  - `tiers.js`: the Simple view's tier boxes.
  - `sheet.js`: the gear sheet.
  - `windows.js`: window and row markup.
  - `slots.js`: the slot windows, and the Simple view's items by source (a window per raid boss and other source).
  - `sections.js`: hit items, set bonuses, zones and targets.
  - `buffs.js`: a raid buff page: the total from raid buffs, then one window per buff slot, four to a row.
    `drawValueView` draws it, and the consumable page the same way.
  - `consumes.js`: a consumable page's texts; each row's second line names the profession or world event.
  - `enchants.js`: an enchant page's texts: one window per gear slot.
  - `raids.js`: the raid pages, one per raid: a card per boss with its fight and only what changes in the set there.
  - `views.js`: draws each page.
  - `tooltip.js`: hover texts in Wowhead's frame.
  - `menu.js`: the side menu and routing.

`read_tiers.js` checks `inputs/tiers.json` for `build.js`. It only reads that file, which is filled by hand.
