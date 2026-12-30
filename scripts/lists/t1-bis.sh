# The tier 1 list (page Phase 1 BiS): what sets scripts/run.sh t1-bis apart, the gear it lets in and its setup. Sourced by
# run.sh after lib.sh.
#
# The gear it lets in. The pool is prebis's `raid`: the phase's raids (Hyjal Summit, The Barrow Deeps, Onyxia's Lair) and every source
# outside them.
POOL=raid
# Left out of every run: Band of the Better Half, and the items in inputs/unobtainable.txt.
EXCLUDE="284716,$(list unobtainable.txt)"
# The first set, Tier 1: the best gear wearing all five Justice pieces (user, 2026-12-23: on Forever eaf5abb481 the best
# gear wears none).
MIN_SET="Justice Battlegear:5"
# The alternative: the best gear with no Justice piece (inputs/no_tier1_exclude.txt). On eaf5abb481 the unforced search
# already found it, so runs/t1-bis/alt_search holds that search and `alt` need not run again (user, 2026-12-23).
ALT_EXCLUDE=$(list no_tier1_exclude.txt)
# Left out of the rankings besides EXCLUDE: nothing.
RANK_EXCLUDE=""
# Every run takes the items new in 1.60.1 with no known source, as raid loot still labelled unconfirmed (user,
# 2026-12-20); the swap ranking also ranks the rank-14 PvP items, which no search holds.
INCLUDE="-search-unconfirmed"
SWAP_INCLUDE="-rank14"
# No items beyond the tie break's own gears.
TIE_ITEMS=""

# The setup, in the same variables as scripts/lists/pre-bis.sh, which says what each holds. The spec's unsealed_wrath
# build with its buffs, consumables and enchants, the default rotation, the spec defaults' fight.
BUILD=""
APL=""
SETUP=""
# The Manual Crowd Pummeler row as in the pre-raid list.
SWAP_SET="$FOREVER/ui/specs/paladin/retribution/gear_sets/holy_shock_item_swap.gear.siml"
SWAP_IMBUE=3829
# The Natural flasks, which count only in Hyjal Summit and The Barrow Deeps (user, 2026-12-25).
RAID_CONSUMABLES=1
# The raid bosses' fights the Raids page's sets are found in (user, 2026-12-29).
BOSS_FIGHTS=boss_fights.json
