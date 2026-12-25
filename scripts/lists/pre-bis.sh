# The pre-raid list (page Pre BiS): what sets scripts/run.sh pre-bis apart, the gear it lets in and its setup. Sourced
# by run.sh after lib.sh.
#
# The gear it lets in. The pool is prebis's `all`: every source outside raids, reputation and battleground or Blood
# Moon PvP included. The source-unconfirmed 1.60.1 items and rank-14 items are in no `all` search.
POOL=all
# Left out of every run (user, 2026-12-21): Band of the Better Half, inputs/unobtainable.txt (Titanic Leggings), and
# inputs/prebis_exclude.txt, which holds the crafted Justice pieces (Guardians of Hyjal recipes), every honor-rank piece
# (Sergeant Major Clate and Master Sergeant Biggins), the raid reputations' items (The Watchers, Brood of Nozdormu) and
# Doomwarden Spaulders (likely raid loot, user 2026-12-22). Also left out (user, 2026-12-22): inputs/raid_crafted_ids.txt,
# every crafted item whose recipe needs a reagent only raids give: Malleable Essence of Nature (disenchanted from Hyjal
# Summit and Barrow Deeps loot), Fiery Core, Lava Core, Core Leather, Sulfuron Ingot (Molten Core), Scale of Onyxia,
# Bloodvine, Souldarite and the primal leathers (Zul'Gurub). The list comes from the game files' SpellEffect (create
# item) and SpellReagents, the sources from Wowhead Forever.
EXCLUDE="284716,$(list unobtainable.txt),$(list prebis_exclude.txt),$(list raid_crafted_ids.txt)"
# The first set, Tier 0.5: the best gear that wears at least 4 Soulforge Armor pieces.
MIN_SET="Soulforge Armor:4"
# The alternative: the best gear with no Soulforge piece (Lightforge, tier 0, allowed).
ALT_EXCLUDE=$(list soulforge_ids.txt)
# Left out of the rankings too: the source-unconfirmed items (inputs/unconfirmed_ids.txt), raid loot to the search.
RANK_EXCLUDE=$(list unconfirmed_ids.txt)
# Flags that let more items into every run, and into the swap ranking alone.
INCLUDE=""
SWAP_INCLUDE=""
# Highborne Research Tablet and Arcanite Dragonling, which tie with Maelstrom at the ranking's ±, simmed to the tie
# break's ± in the winning gear for the site (user, 2026-12-22).
TIE_ITEMS=260205,16022

# The setup. BUILD is a build SIML (sim/siml/SPEC.md §5) whose sections replace the spec defaults': talents, race and
# professions (settings:), consumables, the gear's enchants (gear:; a search keeps only each slot's enchant from it),
# buffs, party_buffs, raid_buffs, debuffs and the encounter. Empty takes the spec's unsealed_wrath build. Its rotation
# does not count: APL names the rotation under the spec's apls/ (empty: default). SETUP holds more prebis flags for
# every run (-duration, -targets, -phase, -min-level). SWAP_SET is the consumes step's item swap set row, with
# SWAP_IMBUE the oil or stone on its main hand (empty: no such row). RAID_CONSUMABLES non-empty adds the consumables
# whose stats count only in the phase's raids (the Natural flasks) to the consumes step.
# The build (user, 2026-12-22): Strength on neck and gloves, no Dragonbreath Chili, Elemental Sharpening Stone.
BUILD="$ROOT/inputs/prebis_build.siml"
APL=""
SETUP=""
# The Manual Crowd Pummeler as the sim's site sets it (user, 2026-12-22): the Holy Shock preset's swap set (Pummeler
# with Spellblasting) and Frost Oil (3829), run by the default rotation.
SWAP_SET="$FOREVER/ui/specs/paladin/retribution/gear_sets/holy_shock_item_swap.gear.siml"
SWAP_IMBUE=3829
# Pre-raid gear: no raid consumables.
RAID_CONSUMABLES=""
