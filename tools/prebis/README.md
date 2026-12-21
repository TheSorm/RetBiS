# prebis: best gear by sim

`tools/prebis` finds the best gear a spec can get from a pool of sources, per slot, by running the sim, and ranks every
other item by a swap into that gear. It was built for Unsealed Wrath Retribution and defaults to that build; the
tier 1 list runs it on the phase 1 raids plus every source outside them (`-pools raid`). Every mechanic it relies on
comes from the sim itself, never from what vanilla did: Forever changes both content and mechanics (Humans, for one,
have no weapon skill racial; `sim/core/racials.go`).

## Running it

The tool builds against the WoWSims Forever checkout that `FOREVER` names: `scripts/run_t1.sh build` writes
`bin/go.work`, which points the Forever module at it. The tool reads the spec's build, rotation and database files by
relative path, so it runs from the Forever root. `scripts/run_t1.sh` runs every step of the tier 1 list; by hand:

```bash
scripts/run_t1.sh build
cd "$FOREVER" && /path/to/RetBIS/bin/prebis.exe -pools raid -final-iterations 6000 -keep 12 -screen 40 -out /path/to/RetBIS/runs/bis_search
```

The commands below write `prebis` for that binary. With those flags the `raid` pool's search takes 1 to 2 hours on
8 cores. `-pools all` (every source outside raids) and `-pools open` (farmable only) are the other pools. Outputs in
`-out`:

- `report.md`: each pool's best gear, then each slot's ranked items with their hit, DPS, loss, set bonuses and the
  other slots they change, then the pooled hit list.
- `rankings.json`: the same rankings as data.
- `extras.json`: per pool, the list cutoff, each slot's empty-slot DPS, the notes for slots where nothing beats empty,
  and the hit list.
- `<pool>.gear.json` (`raid.gear.json`, ...): the best gear as `EquipmentSpec` JSON. `bin/wowsimcli siml print -kind gear
x.gear.json` turns one into a `.gear.siml` for `ui/specs/<class>/<spec>/gear_sets`.

Flags worth knowing:

| Flag                      | Default                                  | What it sets                                                                                                                                                      |
| ------------------------- | ---------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `-spec`, `-build`, `-apl` | Retribution, `unsealed_wrath`, `default` | The setup simmed: a preset build over the spec's `defaults.siml`, with the APL as its rotation.                                                                   |
| `-quick-iterations`       | 400                                      | The first cut every candidate in a slot runs.                                                                                                                     |
| `-keep`                   | 10                                       | Candidates per slot past the first cut. Up to three more that carry 1% hit always stay.                                                                           |
| `-iterations`             | 2000                                     | The hit-free search's sims.                                                                                                                                       |
| `-final-iterations`       | 10000                                    | The refinement's sims, and the DPS the report shows. 6000 is enough with the fixed seed.                                                                          |
| `-seed`                   | 4242                                     | The seed every sim runs, so two sims differ by the gear alone.                                                                                                    |
| `-screen`                 | 30                                       | Items per slot kept by EP before any sim.                                                                                                                         |
| `-phase`, `-min-level`    | 1, 50                                    | The latest content phase and lowest required level an item may have.                                                                                              |
| `-mob-type`               | `none`                                   | The target's mob type. Leave it at `none`; see "The target" below.                                                                                                |
| `-baseline`               |                                          | Sims the build's own gear at `-final-iterations` and stops.                                                                                                       |
| `-sources-out file`       |                                          | Writes every item's source, as the reports label it, to `file` and stops; runs no sim. `scripts/run_t1.sh sources page` takes a newer database's drop locations to the page this way. |
| `-hit-curve x.gear.json`  |                                          | Sims that gear from 4% under to 6% over its hit and prints DPS per step and the character sheet's cap. With `-cap-only`, prints the gear's hit and cap and stops. |

## The search

### 0. The target

Set the target's mob type to none. The spec defaults' raid target is mechanical (`mob_type=mechanical` in
`defaults.siml`), and a target of any mob type lifts every item with a bonus against that type. Counterattack
Lodestone gains about 6 DPS against a mechanical target, enough to take a trinket slot from Hand of Justice.
`loadSettings` sets every target's mob type to none unless `-mob-type` names one. Keep the rest of the encounter as
the spec defaults have it.

### 1. Item pools

Items come from `assets/database` with their sources: phase 1 or earlier, required level 50 to 60, usable by the
build's class, race and faction. Each pool is a set of source rules.

- `all`: every source outside raids, reputation and PvP included.
- `open` (farmable): dungeon drops, quests, crafting, non-PvP vendors and named open-world mobs. No reputation, PvP,
  profession-only items, items with no source, generic world drops or Darkmoon Cards.
- `raid`: `all` plus the phase's raids. In phase 1 these are the patch 1.60.1 raids: Onyxia's Lair, Hyjal Summit and
  The Barrow Deeps (the database's raid drops, with zone and boss), the Onyxia head quests, the Justice pieces from the
  Sentinel tokens and four Wild King items (`raidRewards`).

`-exclude` keeps items out of every pool; it defaults to Band of the Better Half (284716), which has no known source.
Rank 14 PvP rewards (`rank14Prefixes`) are in no pool.

Patch 1.60.1 items the database and Wowhead both list no source for (first seen on or after `raidPatchFirstSeen`) are
"source unconfirmed". The search takes them only with `-search-unconfirmed`, which counts them as raid items (the tier 1
runs use it since 2026-12-20); without it `-swap` ranks them beside the rest so a reader sees what they would be worth. Many look like Barrow Deeps loot from bosses whose loot Wowhead did not list yet (on 2026-12-16 Darlissa,
Del'lyn and Ravus). Check Wowhead's loot guides again before rerunning, and move any item that has a source by then.

Items with an equip limit category (the Watchers rings, Don Julio's and Don Rodrigo's Band, the crafted "Artisan's
Tier" pieces) are held to the category's quantity, as the gear editor does.

The database does not record every lock. These rules are written into `main.go` by hand and were confirmed for
Forever, so check them again when content changes:

- The Onyxia head quests (For All To See, Celebrating Good Times, Victory for the Alliance/Horde), The Forging of
  Quel'Serrar and Onyxia Scale crafts are raid gear and in neither pool.
- Everything the battleground vendors and honor officers sell is PvP (`pvpVendors`), and so are the Alterac Valley
  quests (`pvpQuests`).
- Pix Xizzix sells Blood Moon PvP rewards.
- Crafted items named Timbermaw or "of the Dawn" need reputation recipes. The database has no recipe items.
- Darkmoon Card trinkets are not farmable.

Soulforge Armor is Dungeon Set 2 (Tier 0.5) in its Season of Discovery reissue (`ItemSetSoulforgeArmorReissue`).
Deliana in Ironforge and Mokvar in Orgrimmar sell it, so it counts as farmable. The user says it is bought with dungeon
tokens. That is not confirmed here: nothing in the database or protos records what a vendor charges (`SoldBySource`
holds only the NPC, zone and faction).

### 2. Screening

Each slot keeps its top `-screen` items by EP (the preset's weights, used only here), plus every set piece and every
item with an effect EP cannot see. Trinkets and weapons with an effect always stay. A random-suffix item keeps its
three best suffixes.

### 3. Hit cap, from the sim

The melee hit cap is where most of the gain or loss in this gear sits: below it, 1% hit is worth about 15 DPS; above
it, about 1. Never assume where it is. For each gear set the tool asks the sim's character sheet
(`core.ComputeStats`, `MeleeCritCapInfo.remaining_hit`) how much melee miss is left with the gear's own hit taken
away. That remainder, at `core.HitRatingPerHitPercent` rating per 1%, is the hit that gear needs. Weapon skill from
any source (items can add it through A_MOD_SKILL effects), hit from talents and buffs, and the target's level all
reach it. The sheet floors total hit at zero, which is why the probe removes exactly the gear's hit and no more.

One sweep from 2% to 12% hit on the start gear measures what hit is worth below the cap (`capSlope`) and logs the
DPS curve's knee beside the sheet's cap. The two should agree; if they do not, stop and find out why.

For this build both read 70 rating (7%): the sheet's 8% base miss against the level 63 target, less 1% the build
gets elsewhere. Swords and axes read the same.

### 4. Hit-free search

Starting from the preset gear, every candidate in a slot is simmed with the rest of the gear held: all at
`-quick-iterations`, then the best `-keep` at `-iterations`. The winner stays, whole item sets are tried after each
pass, and passes repeat until nothing changes.

Every sim here tops the gear's hit up to its cap with bonus hit rating. Without that, swapping one item into a
capped set credits whichever item supplies the last 1% with the full 15 DPS, so weak hit items (Smolderweb's Eye)
win slots they should not. Topped up, items compete on everything but hit.

### 5. Refinement: the solver proposes, real sims decide

Around the hit-free gear (the center):

1. Each slot's options are valued with hit topped up: the slot's ranked items, the main hands with their off-hands,
   and every pair of the best rings and of the best trinkets.
2. An exact solver picks one option per slot for the most DPS. Each option's value is summed, less `capSlope` for
   each point of rating the gear falls short of its cap.
3. The solver proposes full gear sets: as it sees best, the center itself, with every ranked item forced in, with
   each slot left empty (and the center with that slot emptied), and with the 2 to 6 best pieces of each item set
   forced in. About 200 proposals a round.
4. Every proposal is simmed for real, with no bonus hit. The best becomes the new center if it beats the old one by
   more than 0.5 DPS (`noiseDPS`), and the round repeats, up to five rounds.

The real sims are what decide. The solver adds each slot's value up as if slots were independent, and set bonuses
break that: in one run its three rounds gave gear that really simmed at 921.3, 918.9 and 908.1 DPS, swinging between
three and five Soulforge pieces, and the last was kept. Never keep the solver's answer without a real sim.

### 6. Rankings

An item's DPS is the best real sim among the proposals that wear it. Its loss is the gap to the best gear, and "also
changes" lists the other slots that proposal swaps, usually to keep hit at the cap. Rings and trinkets are ranked per
item across both slots, so the two best both read 0.

An item in the best gear keeps the best gear's DPS and no swaps unless a proposal beats it by more than `noiseDPS`,
the same rule the refinement stopped on. Otherwise every BiS row would show some proposal a few tenths higher that
only swaps a trinket. A proposal within the noise above the best gear is a tie: its row reads 0 loss and sorts after
the worn item.

### 7. Swap ranking (`-swap`)

The user asked for this ranking for the raid list: each item swapped alone into the best gear, with no rebuild
around it. The best gear itself comes from the search on real hit. The user set two numbers per item (2026-12-17):

- **Hit ignored.** The swapped gear and the best gear both run with their gear hit held at exactly the cap (bonus
  stats make up or take away the difference), so an item's hit plays no part. Every list is sorted by it, and it
  picks which worn ring or trinket an item replaces. A one-hander is simmed with the best off-hand.
- **Full impact**, for an item with hit. Everything except the slot sits 5% of hit (50 rating) under the cap and the
  item's own hit goes on top; the best gear's own piece is simmed on the same base with its own hit. The difference
  counts the item's hit in full.

Since the best gear meets the cap with hit from some slots, an item with no hit can read better than a worn hit
piece with hit ignored; the full impact shows what that hit is worth. The swap report ends with every hit item
pooled across slots and sorted by full impact.

The ranking also measures what each bonus of every set in the lists is worth in the best gear (`set_bonuses` in the
swap JSON; the user's ask, 2026-12-19): the DPS with the set counted at the bonus's piece count, less the DPS at the
count of the bonus below it, hit held at the cap. That is how much more DPS an upgrade must bring to justify breaking
the bonus. No item changes: `setrows.go` adds copies of worn items to the sim's item table under new ids, with the
same stats but counted as pieces of the set, and swaps them in for the originals. Only items with no effect of their
own stand in, since an effect hangs on the original id, and only items in no set, so the best gear's own set keeps its
count. For the best gear's own set (Justice Battlegear) the lower counts come from copies of its worn pieces counted
as no set. `-set-values-only` with `-swap-from` measures just these (`<pool>.setvalues.json`); `-set-values=false`
skips them. Wearing a real set also replaces the best items of its other slots; the search's set proposals (§5)
cover that.

So every set piece is ranked on its own stats, a set piece whose own piece switches a bonus on is measured without that
bonus (`-own-bonus`, on by default; the user's ask, 2026-12-19): the item swapped in, or worn, as a copy counted as no
set. Its row keeps the loss with the bonus on as `set_loss`, and `own_set` gives the piece count. For the best gear
that means each worn Justice piece shows what it is worth without the 5-piece bonus it completes, and gets a
full-impact number even without hit. The page measures each Justice slot against that bonus-free piece, so the piece
reads 0.0 and every change is relative to it, while the bonus stands beside it like any other set's. A piece of any other
set is alone in the best gear and never switches a bonus on, so its row is unchanged.

The tier 1 page also shows the best set without any Justice piece (the user's ask, 2026-12-20): a plain search with
`-exclude` holding Band of the Better Half, the Sentinel token pieces (280925-280942) and the crafted Justice pieces
(273908-273919). It found 1089.2 DPS in 1h08m (two refinement rounds). Only the set is shown; the slot lists still
measure against BiS.

`-set-rows` (off by default) instead gives each set piece a row per bonus, switched on around that piece the same
way. The user replaced those rows with the per-set values on 2026-12-19.

Every final sim (search proposals, set checks and the swap ranking) stops at `-target-error`, the DPS 95% ± as a
percent of the mean, by default the UI's 0.1% (`rounds.DefaultTargetErrorPct`), capped at 100,000 iterations. The
quick cuts keep their `-quick-iterations` and `-iterations` counts. `-target-error 0` runs `-final-iterations`.

The search ends with a tie break (since 2026-12-20, at the user's ask). Every gear of the last refinement round within
one `-target-error` ± of the best is simmed again to `-tie-error` (0.01% by default, up to `-tie-max-iterations`,
2,000,000), and the highest wins; the log names each one with its DPS, the ± it reached and its iterations. The winner
keeps its DPS from the round, so the rankings still compare sims of one precision. In the tier 1 search such ties are
mostly rings and trinkets. `-tie-error 0` skips it. `-refine-from dir` reruns only the refinement, tie break included,
from a pool's `<pool>.gear.json` in `dir`, and writes the search's outputs.

`-swap-from dir` reruns only this ranking around a pool's `<pool>.gear.json` in `dir`. Outputs: `<pool>.swap.md` and
`<pool>.swap.json`, with the same list rules as the other rankings (empty-slot floor, cutoff, at least five, hit list).
`-swap-slots main_hand,rings` ranks only the slots named, as the report names them; a rerun of one slot then takes
minutes, not half an hour, and its rows replace that slot's rows in the full run's output.

Rank-14 PvP items stay out of every pool. `-rank14` ranks them in the swap ranking, beside the source-unconfirmed
items, and keeps them out of the search, so the best gear never holds one. The user asked for the rank-14 weapons in
the comparison but not in the BiS list. The phase filter still applies: in phase 1 that is the Premier Grand
Marshal's weapons (item level 68); the Grand Marshal's ones (item level 78) are phase 2.

`-rank-only ids` does the same for any item: ranked, never in the best gear. The user ruled that an on-use item with
an hour's cooldown (Arcanite Dragonling, Goblin Construction Helmet) stays out of the BiS list and is only compared;
the tier 1 run passes `-rank-only 16022,10543`.

Every list is simmed in the zone the spec defaults name; for Retribution that is Hyjal Summit, which counts as Forest
and Grassland and as Mountainous, so items with a bonus there carry it. `-zone id` puts the fight in another zone with
the area types the database gives it (The Barrow Deeps, 16871: Haunted and Cavernous), and `-zone none` in no zone.
`-swap-items ids` ranks only those items, unscreened and past the level filter: a quest reward with a zone bonus, like
Cleansed Vilebranch Medallion, often has no required level, so the search's `-min-level 50` never holds it.

The tier 1 page's mob-type section takes its items from the database's item-level `mobTypes`, not only from
`mobTypeStats`: a proc that does more against a type (Libram of the Wild Sky against Beasts, Abysswalker Greathammer's
Light in the Dark against Demons) has no stat bonus, and the first run missed 22 such items. Each is ranked with
`-swap-items` under `-mob-type <type>` and under `-mob-type none`; when the two agree within 1 DPS, the bonus is not in
the sim (Right Tusk of Umbrinoth on 2026-12-18).

Some items count against a creature family instead (the item's `creatureFamilies`): Hand of Justice's extra attack
fires three times as often against Dwarves, and Highborne Research Tablet hits Naga and Satyrs twice as hard.
`-creature-family name` (a proto `CreatureFamily` name: Dwarf, Orc, Naga, ...) gives every target that family; with
no `-mob-type` the sim counts the target as the family's mob type too (a Dwarf is Humanoid). The page's section
ranks each family item against its own family the same way.

```bash
prebis -pools raid -swap -final-iterations 6000 -keep 12 -screen 40 -out raid_out
prebis -pools raid -swap-from raid_out -swap-items 270275,278433 -zone 16871 -final-iterations 6000 -keep 12 -screen 40 -out zone_barrow
prebis -pools raid -swap-from raid_out -swap-slots main_hand -rank14 -final-iterations 6000 -keep 12 -screen 40 -out r14_out
```

## What every report must show

These rules come from the user and apply to every report, page or table built from a run. `writeReport` does all of
them; a page or table built from a run's JSON keeps them.

### Set pieces name the bonus they need

A row for a set piece says how many of its set's pieces the row's gear wears, which bonuses are active, and which
bonus this piece completes: "6 Soulforge Armor pieces worn; 2, 3, 4, 6-piece bonus active; this piece completes the
6-piece". The thresholds come from the set's registration in the sim (`core.ItemSets()`). When a piece ranks well only
with a bonus on, say so in any write-up, since a reader buying one piece will not get it.

### Items that do nothing are left out

Sim the slot empty as well. An item within `noiseDPS` of the empty slot does nothing for the build and stays out of
the slot's list. When no item in a slot beats the empty slot, the report says that in one line: "No farmable libram
improves Unsealed Wrath DPS." Never rank items whose differences are only noise.

### Lists end at a DPS gap, not a count

A slot's list holds every item whose loss against the slot's best is within 10% of the best gear's DPS (about 92
to 97 DPS for these sets), however many that is, and never fewer than five items. When fewer than five fall inside
the cutoff, the next best fill the list to five. A slot with fewer than five items that do anything (see "Items that do
nothing are left out") lists only those. State the cutoff in the report, and never cut a list at a count while
items inside the cutoff remain.

### A separate list of hit items

Every report has its own ranking of the items that carry hit, all slots pooled: each item's slot, its hit rating,
and its loss against the best gear with the hit cap still met (the per-slot loss, from step 6). The list shows the
cheapest places to get hit. It does not replace the per-slot lists.

## Limits

- An alternative's DPS is the best set the solver found around it. A better rebuild may exist, so its loss is an
  upper bound.
- Enchants are the preset gear's, applied by slot to whatever item the slot holds.
- Items whose effects the sim does not support (Smolderweb's Eye's on-use) are ranked on their stats alone.
- Rates the sim marks as observed and not final (the Soulforge 4-piece, 0.9 procs per minute) carry into the
  rankings.
