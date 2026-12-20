#!/bin/sh
# Runs the tier 1 BiS chain into runs/ and rebuilds the page and results in docs/.
#
#   scripts/run_t1.sh                  every step, in order
#   scripts/run_t1.sh swap side page   only those steps
#
# Steps and their time on the 2026-12 runs:
#   build     builds tools/prebis into bin/
#   ids       rewrites inputs/ from the database (scripts/make_ids.js)
#   search    the BiS search, runs/bis_search (about 2 h)
#   swap      every item swapped into BiS, runs/swap (about 50 min); it also measures the set bonus values and each
#             set piece without its own bonus, which the 2026-12 runs did separately in runs/set_values and
#             runs/swap_justice_slots
#   side      items the search's level filter keeps out, zone items, mob-type and creature-family items, each swapped
#             into BiS against their zone or target (about 70 min)
#   no_tier1  the best set without any Justice piece, runs/no_tier1_search (about 70 min)
#   sources   every item's drop location from the current database, runs/sources.json; no sims, so a newer
#             database's sources reach the page without a rerun (scripts/run_t1.sh build sources page)
#   page      the page, docs/index.html, and the results as plain JSON, docs/retribution_t1_bis.json
#
# FOREVER must name a WoWSims Forever checkout. prebis builds against it and runs from it, since it reads the
# spec's build, rotation and database from there. Every sim stops at the UI's 0.1% error target with seed 4242, so
# a rerun on the same Forever commit gives the same numbers.
set -e
ROOT=$(cd "$(dirname "$0")/.." && pwd)
: "${FOREVER:?set FOREVER to a WoWSims Forever checkout}"
# A mixed path (C:/...) under Git Bash, which both Go and node read.
FOREVER=$(cd "$FOREVER" && pwd)
command -v cygpath > /dev/null && FOREVER=$(cygpath -m "$FOREVER")
export FOREVER
P="$ROOT/bin/prebis.exe"
R="$ROOT/runs"
C="-final-iterations 6000 -keep 12 -screen 40 -search-unconfirmed"
# Left out of every pool: Band of the Better Half, and the items in inputs/unobtainable.txt.
UNOBT=$(tr -s ', \n' ',' < "$ROOT/inputs/unobtainable.txt" | sed 's/^,//; s/,$//')
X="284716,$UNOBT"
STEPS=${*:-build ids search swap side no_tier1 sources page}

prebis() { # prebis <run> <flags...>: one run, its log at runs/<run>/run.log
	name=$1; shift
	mkdir -p "$R/$name"
	echo "$(date +%H:%M) $name"
	(cd "$FOREVER" && "$P" "$@" -out "$R/$name" > "$R/$name/run.log" 2>&1) || echo "$name failed, see runs/$name/run.log"
	# The log names its output folder by full path; keep only the part inside the repo.
	sed -i "s#$(cygpath -m "$R")#runs#g; s#$R#runs#g" "$R/$name/run.log"
}
# An id list from inputs/<file>, by key. Paths go to node as arguments, which Git Bash turns into Windows paths.
ids() { node -e "process.stdout.write(require(process.argv[1])[process.argv[2]].join(','))" "$ROOT/inputs/$1" "$2"; }

for step in $STEPS; do
	case $step in
	build)
		# go.mod requires the Forever module; a workspace file in bin/ points it at $FOREVER.
		mkdir -p "$ROOT/bin"
		printf 'go 1.27.0\n\nuse ..\n\nreplace github.com/wowsims/forever => %s\n' "$FOREVER" > "$ROOT/bin/go.work"
		(cd "$ROOT" && GOWORK="$ROOT/bin/go.work" go build -tags=with_db -o "$P" ./tools/prebis) ;;
	ids)
		node "$ROOT/scripts/make_ids.js" ;;
	search)
		prebis bis_search -pools raid -rank-only 16022,10543 -zone none -exclude "$X" $C ;;
	swap)
		prebis swap -pools raid -swap-from "$R/bis_search" -rank14 -rank-only 16022,10543 -zone none -exclude "$X" $C ;;
	side)
		F="-pools raid -swap-from $R/bis_search -exclude $X $C"
		prebis nolevel $F -swap-items "$(cat "$ROOT/inputs/nolevel_ids.txt")" -zone none
		for z in hyjal:16597 barrow:16871 none:none; do
			prebis "zone_${z%%:*}" $F -swap-items "$(cat "$ROOT/inputs/zone_ids.txt")" -zone "${z#*:}"
		done
		prebis mob_none $F -swap-items "$(cat "$ROOT/inputs/mob_all_ids.txt")" -zone none -mob-type none
		for t in 1:Beast 2:Demon 3:Dragonkin 4:Elemental 5:Giant 6:Humanoid 7:Mechanical 8:Undead; do
			prebis "mob_${t#*:}" $F -swap-items "$(ids mob_ids.json "${t%%:*}")" -zone none -mob-type "${t#*:}"
		done
		for f in $(node -e "console.log(Object.keys(require(process.argv[1])).join(' '))" "$ROOT/inputs/fam_ids.json"); do
			prebis "family_$f" $F -swap-items "$(ids fam_ids.json "$f")" -zone none -creature-family "$f"
		done ;;
	no_tier1)
		prebis no_tier1_search -pools raid -rank-only 16022,10543 -zone none $C -exclude "$(cat "$ROOT/inputs/no_tier1_exclude.txt"),$UNOBT" ;;
	sources)
		(cd "$FOREVER" && "$P" -rank14 -sources-out "$R/sources.json" > /dev/null 2>&1) || echo "sources failed" ;;
	page)
		node "$ROOT/page/make_data.js"
		node "$ROOT/page/fetch_icons.js"
		node "$ROOT/page/build.js"
		node "$ROOT/page/export.js" ;;
	*)
		echo "unknown step: $step"; exit 1 ;;
	esac
done
