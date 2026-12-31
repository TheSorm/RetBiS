#!/bin/sh
# Runs a BiS list's steps into runs/<list>/ and rebuilds the site and results in docs/. Every list runs the same steps
# with the same precision; scripts/lists/<list>.sh holds only what sets the lists apart: the gear it lets in (its pool,
# the items it leaves out, what its first set must wear and its alternative must not, the tie break's extra items) and
# its setup (the build with its buffs, consumables and enchants, the rotation, the fight, the Pummeler swap set).
#
#   scripts/run.sh pre-bis refine swap   those steps of the pre-raid list (page Pre BiS)
#   scripts/run.sh t1-bis all            every step of the tier 1 list (page Phase 1 BiS), in order (hours)
#   scripts/run.sh build page            steps no list owns take no list
#
# Steps, in the order `all` runs them, with their time on the 2026-12 runs:
#   build       builds tools/prebis into bin/
#   ids         rewrites the id lists in inputs/ from the database (scripts/make_ids.js)
#   search      the first set's gear search, runs/<list>/search (about 2 h)
#   alt         the alternative set's gear search, runs/<list>/alt_search (about 70 min)
#   refine      the refinement and tie break alone, from search's gear, with the list's tie items, runs/<list>/refine.
#               Every step below works in its gear. A new build reaches the sets this way without a new search
#   alt_refine  the same from alt_search's gear, runs/<list>/alt_refine
#   swap        every item swapped alone into the first set, runs/<list>/swap (about 1 h); it also measures the set
#               bonus values and each set piece without its own bonus
#   lowlevel    the items the searches' required level filter (-min-level 50) keeps out, swapped alone into the first
#               set, runs/<list>/lowlevel: inputs/nolevel_ids.txt (no required level) and inputs/lowlevel_ids.txt (a
#               required level under 50); their rows join the slot lists (user, 2026-12-22)
#   side        zone items, mob-type items and creature-family items, each swapped into the first set in each raid or
#               against its target and with none, runs/<list>/zone_*, mob_* and family_* (about 70 min)
#   buffs       every raid buff and debuff slot in the first set, each buff against none in its slot. Every sim to the
#               0.1% error target; a slot whose close buffs give different stats is simmed again to 0.02% (user,
#               2026-12-22)
#   consumes    every consumable slot in the first set, each consumable against none in its slot. The same precision
#               and tie break as buffs. Every version of every consumable that can add damage or mana; Engineering and
#               world event ones tagged (user, 2026-12-22). One more stand-alone row is the Manual Crowd Pummeler swap,
#               set up as the sim's site sets it (user, 2026-12-22): the Holy Shock preset's swap set (Pummeler with
#               Spellblasting) and swap imbue Frost Oil, run by the default rotation, which the site's simple rotation
#               picks for Unsealed Wrath talents and which twists Seal of Fury while the Pummeler is on
#   consumes_target  the consumables that work against one creature type only (slaying potions, Holy Water), each against
#               that type (user, 2026-12-30); they take the place of consumes' rows on the page. consumes measures them
#               the same way since, so only a consumes run from before needs it (about 1 min)
#   enchants    every enchant each slot of the first set takes, against no enchant in that slot. The consumables'
#               precision, tie break and list rules (user, 2026-12-22); enchants of a later -phase left out
#   enchants_target  the enchants that work against one creature type only (Demonslaying and the like), each against that
#               type, runs/<list>/enchants_target (seconds). enchants measures them the same way; this redoes them alone
#   kit         the first set with raid buffs, consumables and enchants each on or off, all 8 ways: the shared box atop
#               the Raid Buffs, Consumables and Enchants pages (user, 2026-12-22)
#   haste       weapons and every haste item, enchant and consumable (scripts/haste_ids.js) again in 180 ± 60 s fights,
#               each into <step>_d60 beside the run it redoes; the page shows those rows' numbers instead (user,
#               2026-12-27); each haste enchant also with the gear's haste moved by -1 to +1%, its ± on the page. Run
#               it on the Forever commit the runs it redoes ran on
#   haste_raid  the raid flasks with haste the same way, runs/<list>/consumes_raid_d60, on the commit of consumes_raid
#   raids       each raid boss's changes to the first set and to the alternative (prebis -boss-sets), in the fights of
#               inputs/boss_fights.json, both sets at once into runs/<list>/raids and raids_alt (user, 2026-12-29); BOSS_NAMES, encounter ids, runs only those; a list
#               with BOSS_FIGHTS only (about 2 h)
#   sources     every item's drop location from the current database, runs/sources.json, for every list; no sims, so a
#               newer database's sources reach the page without a rerun (scripts/run.sh build sources page)
#   sheets      each set's character stats and WoWSims link, <pool>.sheet.json beside refine's and alt_refine's gear: the
#               middle box of the gear sheet (user, 2026-12-22); no sims
#   page        the site, docs/index.html, and every page's results file in docs/ (page/README.md)
#
# A stopped step resumes from its run's sims.cache when run again (lib.sh prebis); delete the run's folder to start it
# over.
set -e
. "$(dirname "$0")/lib.sh"
ALL="build ids search alt refine alt_refine swap lowlevel side buffs consumes enchants kit haste haste_raid raids sources sheets page"
LIST=""
if [ -n "$1" ] && [ -f "$ROOT/scripts/lists/$1.sh" ]; then
	LIST=$1; shift
	. "$ROOT/scripts/lists/$LIST.sh"
	# The build by a path Go reads under Git Bash too.
	[ -n "$BUILD" ] && command -v cygpath > /dev/null && BUILD=$(cygpath -m "$BUILD")
fi
STEPS=$*
[ "$STEPS" = all ] && STEPS=$ALL
if [ -z "$STEPS" ]; then
	echo "usage: scripts/run.sh [$(ls "$ROOT/scripts/lists" | sed 's/\.sh$//' | paste -sd '|')] step... | all"
	echo "steps: $ALL"
	exit 1
fi

# What every list shares: the items with an hour's cooldown (Arcanite Dragonling, Gnomish Battle Chicken), ranked but
# in no set; no zone and no target outside the side runs; the precision of every search and ranking.
RANK_ONLY=16022,10543
PRECISION="-final-iterations 6000 -keep 12 -screen 40"

# with_list <prebis|sheet> <folder> <flags...>: lib.sh's prebis or sheet on runs/<list>/<folder>, with the flags all of
# the list's runs take: its pool and setup, and the shared precision.
with_list() {
	fn=$1; name=$2; shift 2
	"$fn" "$LIST/$name" -pools "$POOL" -rank-only "$RANK_ONLY" -zone none $PRECISION $INCLUDE \
		${BUILD:+-build-file "$BUILD"} ${APL:+-apl "$APL"} $SETUP "$@"
}
# run <folder> <flags...>: one prebis run of the list into runs/<list>/<folder>.
run() { with_list prebis "$@"; }
# sheets <folder>: the character sheet of the gear in runs/<list>/<folder>.
sheets() { with_list sheet "$1"; }
# The repository's path as Go reads it under Git Bash too.
ROOT_M=$(command -v cygpath > /dev/null && cygpath -m "$ROOT" || echo "$ROOT")
need_list() { [ -n "$LIST" ] || { echo "step $1 needs a list: scripts/run.sh <list> $1"; exit 1; }; }
# The gear every step after the refinement works in, and what the rankings leave out.
SET="$R/$LIST/refine"
RANK_X="$EXCLUDE${RANK_EXCLUDE:+,$RANK_EXCLUDE}"
# The lowlevel and side runs measure no set bonus values: the page reads them from swap alone.
SIDE="-set-values=false"
# The haste steps' fights: 180 ± 60 s, so the swing timer's place against the 8 s cooldowns at the fight's end averages
# out (user, 2026-12-27).
D60="-duration-variation 60"
# haste <kind> <args...>: scripts/haste_ids.js. It reads the database from FOREVER_DATA when FOREVER is a checkout
# without the generated db.json (an older commit's worktree).
haste() { FOREVER="${FOREVER_DATA:-$FOREVER}" node "$ROOT/scripts/haste_ids.js" "$@"; }

for step in $STEPS; do
	case $step in
	build|ids|sources|page) ;;
	*) need_list "$step" ;;
	esac
	case $step in
	build)
		build_prebis ;;
	ids)
		node "$ROOT/scripts/make_ids.js" ;;
	search)
		run search -exclude "$EXCLUDE" ${MIN_SET:+-min-set "$MIN_SET"} ;;
	alt)
		run alt_search -exclude "$EXCLUDE,$ALT_EXCLUDE" ;;
	refine)
		run refine -exclude "$EXCLUDE" ${MIN_SET:+-min-set "$MIN_SET"} -refine-from "$R/$LIST/search" ${TIE_ITEMS:+-tie-items "$TIE_ITEMS"} ;;
	alt_refine)
		run alt_refine -exclude "$EXCLUDE,$ALT_EXCLUDE" -refine-from "$R/$LIST/alt_search" ;;
	swap)
		run swap -swap-from "$SET" -exclude "$RANK_X" $SWAP_INCLUDE ;;
	lowlevel)
		run lowlevel -swap-from "$SET" -exclude "$RANK_X" $SIDE -swap-items "$(list nolevel_ids.txt),$(list lowlevel_ids.txt)" ;;
	side)
		for z in hyjal:16597 barrow:16871 none:none; do
			run "zone_${z%%:*}" -swap-from "$SET" -exclude "$RANK_X" $SIDE -swap-items "$(list zone_ids.txt)" -zone "${z#*:}"
		done
		run mob_none -swap-from "$SET" -exclude "$RANK_X" $SIDE -swap-items "$(list mob_all_ids.txt)" -mob-type none
		for t in 1:Beast 2:Demon 3:Dragonkin 4:Elemental 5:Giant 6:Humanoid 7:Mechanical 8:Undead; do
			run "mob_${t#*:}" -swap-from "$SET" -exclude "$RANK_X" $SIDE -swap-items "$(ids mob_ids.json "${t%%:*}")" -mob-type "${t#*:}"
		done
		for f in $(node -e "console.log(Object.keys(require(process.argv[1])).join(' '))" "$ROOT/inputs/fam_ids.json"); do
			run "family_$f" -swap-from "$SET" -exclude "$RANK_X" $SIDE -swap-items "$(ids fam_ids.json "$f")" -creature-family "$f"
		done ;;
	buffs)
		run buffs -swap-from "$SET" -buff-values ;;
	consumes)
		run consumes -swap-from "$SET" -consumable-values ${SWAP_SET:+-swap-set "$SWAP_SET" -swap-imbue "$SWAP_IMBUE"} ${RAID_CONSUMABLES:+-raid-consumables} ;;
	consumes_target)
		run consumes_target -swap-from "$SET" -consumable-values -consumable-ids 9224,250954,250955,13180,22151 ;;
	enchants)
		run enchants -swap-from "$SET" -enchant-values ;;
	enchants_target)
		run enchants_target -swap-from "$SET" -enchant-values -enchant-ids 249,853,854,912 ;;
	kit)
		run kit -swap-from "$SET" -kit-values ;;
	haste)
		run swap_d60 -swap-from "$SET" -exclude "$RANK_X" $SIDE $SWAP_INCLUDE $D60 -swap-items "$(haste rows "$LIST" swap lowlevel zone_none mob_none)"
		for z in hyjal:16597 barrow:16871; do
			ids=$(haste rows "$LIST" "zone_${z%%:*}")
			[ -z "$ids" ] || run "zone_${z%%:*}_d60" -swap-from "$SET" -exclude "$RANK_X" $SIDE $D60 -swap-items "$ids" -zone "${z#*:}"
		done
		for d in "$R/$LIST"/mob_* "$R/$LIST"/family_*; do
			s=${d##*/}
			case $s in mob_none|*_d60) continue ;; esac
			ids=$(haste rows "$LIST" "$s")
			[ -z "$ids" ] && continue
			case $s in mob_*) t="-mob-type ${s#mob_}" ;; *) t="-creature-family ${s#family_}" ;; esac
			run "${s}_d60" -swap-from "$SET" -exclude "$RANK_X" $SIDE $D60 -swap-items "$ids" $t
		done
		# Each haste enchant also with the gear's haste moved by -1 to +1%, for its ± on the page (user, 2026-12-27).
		run enchants_d60 -swap-from "$SET" -enchant-values $D60 -enchant-ids "$(haste enchants)" -haste-band "-10,-5,0,5,10"
		run consumes_d60 -swap-from "$SET" -consumable-values $D60 -consumable-ids "$(haste consumables)" \
			${SWAP_SET:+-swap-set "$SWAP_SET" -swap-imbue "$SWAP_IMBUE"} ;;
	haste_raid)
		[ -z "$RAID_CONSUMABLES" ] || run consumes_raid_d60 -swap-from "$SET" -consumable-values -raid-consumables -consumable-slots Flask \
			$D60 -consumable-ids "$(haste consumables)" ;;
	raids)
		[ -n "$BOSS_FIGHTS" ] || continue
		BOSS="-boss-sets $ROOT_M/inputs/$BOSS_FIGHTS -boss-fixes $ROOT_M/runs/$LIST/swap/$POOL.swap.json ${BOSS_NAMES:+-boss-names $BOSS_NAMES}"
		# BOSS_KEEP=1 sims the changes each set already has again, without a search.
		keep() { [ -z "$BOSS_KEEP" ] || echo "-boss-keep $ROOT_M/runs/$LIST/$1/$POOL.bosses.json"; }
		# Faster with a lax collector, within a limit two of them leave room beside a game under (the machine has 16 GB).
		export GOGC=200 GOMEMLIMIT=900MiB
		run raids -swap-from "$SET" -exclude "$RANK_X" $BOSS $(keep raids) &
		run raids_alt -swap-from "$R/$LIST/alt_refine" -exclude "$RANK_X,$ALT_EXCLUDE" $BOSS $(keep raids_alt) &
		wait ;;
	sources)
		(cd "$FOREVER" && "$P" -rank14 -sources-out "$R/sources.json" > /dev/null 2>&1) || echo "sources failed" ;;
	sheets)
		sheets refine
		sheets alt_refine ;;
	page)
		build_page ;;
	*)
		echo "unknown step: $step"; exit 1 ;;
	esac
done
echo "$(date +%H:%M) done"
