# prebis: best gear by sim

`tools/prebis` finds the best gear a spec can get from a pool of sources, per slot, by running the sim, and ranks every
other item by a swap into that gear. It was built for Unsealed Wrath Retribution and defaults to that build; the
tier 1 list runs it on the phase 1 raids plus every source outside them (`-pools raid`). Every mechanic it relies on
comes from the sim itself, never from what vanilla did: Forever changes both content and mechanics (Humans, for one,
have no weapon skill racial; `sim/core/racials.go`).

## Running it

The tool builds against the WoWSims Forever checkout that `FOREVER` names: `scripts/run.sh build` writes
`bin/go.work`, which points the Forever module at it. The tool reads the spec's build, rotation and database files by
relative path, so it runs from the Forever root. `scripts/run.sh <list> all` runs every step of a list, with the
flags its file in `scripts/lists/` gives; by hand:

```bash
scripts/run.sh build
cd "$FOREVER" && /path/to/RetBIS/bin/prebis.exe -pools raid -final-iterations 6000 -keep 12 -screen 40 -out /path/to/RetBIS/runs/t1-bis/search
```

The value steps (`-buff-values`, `-consumable-values`, `-enchant-values`, `-kit-values`) share `values.go`: a value
sim's result, the mana a sim's player spends and gains, the sheet stats a row changes, and the gain's text.

The commands below write `prebis` for that binary. With those flags the `raid` pool's search takes 1 to 2 hours on
8 cores. `-pools all` (every source outside raids) and `-pools open` (farmable only) are the other pools.

A stopped run resumes. Every finished sim goes into `sims.cache` in `-out`, one line each, keyed by the settings, each
slot's item, suffix and enchant, the bonus hit, the iterations, the stop and the seed. Run the same command into the
same folder again and every sim already there is read instead of run; with the fixed seed, the output is the same as
an uninterrupted run's. Delete the folder, or change a flag that changes the sims, to start over.

Outputs in `-out`:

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
| `-sources-out file`       |                                          | Writes every item's source, as the reports label it, to `file` and stops; runs no sim. `scripts/run.sh build sources page` takes a newer database's drop locations to the page this way. |
| `-min-set name:count`     |                                          | Every gear the search holds wears at least `count` pieces of that item set; see "A forced set" below.                                                             |
| `-min-items ids:count`    |                                          | The same rule over a list of item ids in place of an item set: every gear wears at least `count` of them (two ids in one slot count as a choice). With `-refine-from` a gear already wearing them, it forces items into a set (the tank and easy-to-get sets, runs/t1-bis/tank_refine and easy_refine). |
| `-buff-values`            |                                          | With `-swap-from`, measures every raid buff and debuff slot in that gear and stops; see "Raid buff values" below. `-buff-tie-error` (0.02) is its tie break's ±. |
| `-consumable-values`      |                                          | With `-swap-from`, measures every consumable slot in that gear and stops; see "Consumable values" below. `-buff-tie-error` is its tie break's ± too. |
| `-kit-values`             |                                          | With `-swap-from`, sims that gear with raid buffs, consumables and enchants each on or off, all 8 ways (`<pool>.kit.json`), and stops: the site's split of the DPS into the gear and each group's share. |
| `-sheet`                  |                                          | With `-swap-from`, writes that gear's character stats (the sim's final stats with the build's buffs and consumables, as the sim's Character Stats panel shows them) and a WoWSims link that opens it in the Retribution sim (`<pool>.sheet.json`), and stops; runs no sim. The gear sheet's middle box. |
| `-enchant-values`         |                                          | With `-swap-from`, measures every enchant each slot of that gear takes and stops; see "Enchant values" below. `-buff-tie-error` is its tie break's ± too. |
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

### A forced set (`-min-set`)

The pre-raid list shows the best gear with at least four Soulforge Armor pieces (`-min-set "Soulforge Armor:4"`, the
user's ask, 2026-12-21), even where fewer would sim higher. The start gear wears the whole set when the preset gear
holds too few pieces. The slot passes skip any swap that drops the count under the minimum, and the set trials and
proposals that break it are not simmed. The solver itself counts the set's pieces as part of its state, so it can move
the set from one slot to another, and each slot keeps every piece of the set past its quick cut. Item rankings from
such a run only compare gear that meets the minimum. `scripts/run.sh pre-bis search alt` runs this search and
the one without any Soulforge piece; `scripts/lists/pre-bis.sh` lists the pool and what it leaves out.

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
  A ring or trinket row also keeps `places`: its numbers in place of each worn piece (user, 2026-12-21, for the
  page's Detailed view, one half window per worn piece). The place the row took has the row's own numbers, tie break
  included; the other is the plain swap at the ranking's precision, with its full impact on that place's base. A worn
  piece has only its own slot.
- **Full impact**, for an item with hit. Everything except the slot sits 5% of hit (50 rating) under the cap and the
  item's own hit goes on top; the best gear's own piece is simmed on the same base with its own hit. The difference
  counts the item's hit in full.

Since the best gear meets the cap with hit from some slots, an item with no hit can read better than a worn hit
piece with hit ignored; the full impact shows what that hit is worth. The swap report ends with every hit item
pooled across slots and sorted by full impact.

**Expertise** has only one number (user, 2026-12-23). A swap that keeps the gear at or under the expertise cap keeps
its plain number, since all of its expertise counts. A swap that takes the gear past the cap is simmed again by its
**expertise full impact**, which replaces that number: everything except the slot sits 5% of expertise (50 rating)
under the cap and the item's own expertise goes on top, against the best gear's own piece on the same base, hit held
at the cap as in every swap. A hit item past the cap gets its hit full impact on that expertise base too. A ring or
trinket is judged this way in each place that takes the gear past the cap. The cap is the character sheet's
remaining dodge and parry with the gear's expertise taken away (`expCapFor`): 65 rating against a level 63 boss from
behind. The swap JSON marks these rows and places `exp_full`, and the page says so in their hover texts ("Expertise
Not Capped"). The T1 gear came within 3 rating of the cap; the pre-raid gear never got close.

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
from a pool's `<pool>.gear.json` in `dir`, and writes the search's outputs. `-tie-items ids` adds gears to the tie break
that no round proposed: the winner with each of those items in each place of its slot, simmed to the same ± and logged
as `tie break item <item> for <piece>`. They never win, so a `-rank-only` item may be one; they give the page an exact
number for an item that ties with a BiS piece at the ranking's ± (user, 2026-12-22).

The swap ranking has no tie break of its own (the user, 2026-12-21: only the ties of the best gear matter, and most
other near ties come from holding hit at the cap). The page takes the search's tie-break numbers instead:
`page/make_data.js` reads the tie-break lines of the search's `run.log`, and where two of those gears differ in one item
only, one of them wearing the best gear's piece there, the item's row reads the gap between them to 0.01, against that
piece. Both items must carry the same hit, since the search sims the gear's real hit. A ring or trinket takes the
number in the place of that piece. In the tier 0.5 search these are Amulet of the Darkmoon, Pristine Scorpid Leggings,
Highborne Research Tablet and Adaptive Combat Assistant.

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

### 8. Raid buff values (`-buff-values`)

Buffs that only one of can count share a slot, as the sim's buff categories put them (`buffSlots` in `buffs.go`):
the camp structures bid in the slot of the raid buff with their stats, and Flametongue Totem does nothing under
Windfury Totem. Each slot is simmed with the build's buffs and that slot cleared ("none"), and each of its buffs is
added back alone, so a buff's value is what it adds in a raid that has every other buff. Buffs that cannot add damage
(resistances, stamina, Devotion Aura, Judgement of Light) and the ones the spec's settings hide are left out, and so is
Innervate (user, 2026-12-22), which the sim's raid druid casts only at 1,000 mana or less. Two more sims give the
build's whole kit, with the mana the rotation spends and gains per second (`manaUse`, `manaRate`), and no buffs at all.

Every sim stops at `-target-error`. A slot is simmed again to `-buff-tie-error`, its "none" included, when two or more
of its buffs land within the error bound of the slot's best and give different stats (user, 2026-12-22). A higher rank
of the same buff, or a buff whose sheet stats are at least another's in every stat, is known to be the stronger, so it
needs no closer sim; a buff that changes no sheet stat (a proc, a debuff) always counts as different. A buff whose sim
gives the very DPS of "none" is marked "no effect": the same seed makes any change show.

Each buff is its trainer's top rank: the ranks the Ahn'Qiraj books teach (Blessings of Might and Wisdom, Strength of
Earth and Grace of Air Totem, Battle Shout Rank 7 and with it Battlegear of Wrath's 3-pc) are left out, since those
books are not in the game yet (user, 2026-12-22). Buffs of the same effect at full stacks (`sameEffect`: Expose and
Sunder Armor at 2250 armor; Curse of Recklessness, Faerie Fire and Dust Cloud at 505) show one number, the first's, the
one on the target from the pull (user, 2026-12-22); the sim stacks the raid's Sunder Armor over five global cooldowns.

Mana buffs (`manaSlots`: Blessing of Wisdom and Mana Well, Mana Spring, Spirit, Dark Inspiration, Mana Tide,
Innervate, Judgement of Wisdom) are measured in mana per second too, which the page shows instead of their DPS (user,
2026-12-22): the player's mana gain from spells and regeneration over the fight, with items (Demonic Rune, potions)
left out so a buff is not credited with the consumables it saves (`manaRate`). Their slots get no tie break. The cache
keeps a sim's mana, and a cached sim without it runs again when mana is needed.

Judgement of the Crusader shows the rotation's own judgement, with Libram of Fervor and without it (the libram slot
left empty), against the rotation not casting it and no copy on the target (user, 2026-12-22): that stands for its worth
whoever casts it, and the page does not call it self-cast. Its "none" sets the rotation's `Has assigned judgement`
variable to false, so the slot has another baseline and stays out of the summed slot values (`otherBaselineSlots`).
Output: `<pool>.buffs.json` and `<pool>.buffs.md`.

### 9. Consumable values (`-consumable-values`)

Measured the way raid buffs are, with the build's raid buffs on (`consumes.go`). Consumables only one of which counts
share a slot, as Forever's consumable settings offer them: one slot per consumable field (flask, food, offensive potion,
mana potion, conjured, explosive, weapon oil or stone, weapon imbue), one per exclusive group (each elixir and scroll
group, Zanza, Rum), and every other consumable alone. A Juju shares the slot of the elixir group of its stat, as the
settings offer it there, though the sim keeps no such group (R-0054). A scroll shares the slot of its stat's elixir
group too (user, 2026-12-22): only the strongest of a stat's elixir, Juju and scroll counts, so each is measured against
what replaces it. Goblin Sapper Charge and the other explosives
with a cooldown of their own, and Dragonbreath Chili, stand alone, since the settings pick them beside the explosive and
the food. Each slot is simmed with the build's consumables and that slot cleared ("none"), and each of its consumables
is added back alone.

The list (user, 2026-12-22) is every version of every consumable the build's class, race and professions can use that
the sim gives an effect. Left out are defensive potions, bandages, consumables whose stats are all defensive (stamina,
health, armor, resistances, avoidance, block, healing; `defensiveIdx`), weapon oils and imbues the main hand does not
take, and a consumable with no stats of its own that changes no sheet stat and whose sim gives the very DPS and mana of
none. A consumable of the build always shows. Engineering and world event consumables are tagged (user, 2026-12-22).
The report's last section and the JSON's `left_out` name every one left out and why.

With `-raid-consumables` (the t1-bis list, user 2026-12-25) the consumables whose stats count only in one of the
phase's raids join their field's slot: the Natural flasks, whose bonus counts in Hyjal Summit and The Barrow Deeps. Each
is tagged "Hyjal Summit / Barrow Deeps" and simmed, with a none of its own, in the first raid its zone stats name. The
hit flask's and the expertise flask's sims hold the gear's hit or expertise 5% under its cap (`fullImpactGap`,
`fullImpactExpGap`), so their whole 2% counts; the best gear sits within 2% of both caps. The tie break compares gains,
since these rows have their own none. `-consumable-slots Flask` sims only the named slots, for a side run whose rows
are merged into the step's results by hand.

The tie break is the raid buffs': a slot is simmed again to `-buff-tie-error` when two or more of its consumables land
within the error bound of its best and give different stats, unless nothing in the slot adds more than that bound.
Mana slots (`consManaSlots`: mana potion, conjured, Mana Regeneration elixirs, Spirit elixirs and scrolls) are
measured in mana per second over none and get no tie break; the page shows the DPS change under the mana (user,
2026-12-22). Unlike the raid buffs', this mana counts the consumables' own mana (`manaGain`), over the cap too, since a
mana potion's worth is its mana.

Arcane Intellect and Prayer of Spirit overwrite the Intellect and Spirit elixirs and scrolls (R-0054). Their slots are
simmed with that buff off, and the buff is a row of the slot (user, 2026-12-22; `overwritingBuffs`), so each consumable
reads against what the buff gives.

The sim drinks a mana potion only when all its mana fits, which in the 3-minute fight never comes, since the offensive
potion takes the shared cooldown at the pull and at 2:00. The mana potion slot is simmed with no offensive potion, and
each mana potion is cast first in the rotation whenever it is ready (user, 2026-12-22; `forcedPotionSlot`). Its none
differs from the build's, so it stays out of the summed slot values. Output: `<pool>.consumes.json` and
`<pool>.consumes.md`.

### 10. Enchant values (`-enchant-values`)

Measured the way consumables are (user, 2026-12-22; `enchants.go`), with the build's consumables and raid buffs on.
Every slot of the gear that an enchant can go on is a slot of the run. It is simmed with the gear's enchants and that
slot's enchant taken off ("none"), and each enchant the slot's item takes (`core.EnchantAppliesToItem`) is put on alone.
A sim's enchants are its job's own (`job.enchants`).

The list is every version of every enchant the build's class can use. Left out are enchants of a phase past `-phase`,
enchants that need a profession the build lacks, enchants whose stats are all defensive, and an enchant with no stats of
its own whose sim gives the very DPS and mana of none. The gear's own enchant always shows. One effect can carry several
database rows (2564 is Gloves - Superior Agility and Weapon - Agility), so a slot lists each effect once, under the row
for its item's type. A row links the item that puts the enchant on, else the spell that does. The tie break is the
consumables'. Output: `<pool>.enchants.json` and `<pool>.enchants.md`.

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
