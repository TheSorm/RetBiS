# The plumbing under scripts/run.sh: the Forever checkout, the prebis binary, one run of it, the id lists in inputs/,
# and the build and page steps. Sourced, so $0 is the script that sources it.
#
# FOREVER must name a WoWSims Forever checkout. prebis builds against it and runs from it, since it reads the spec's
# build, rotation and database from there. Every sim stops at the UI's 0.1% error target with seed 4242, so a rerun
# on the same Forever commit gives the same numbers.
ROOT=$(cd "$(dirname "$0")/.." && pwd)
: "${FOREVER:?set FOREVER to a WoWSims Forever checkout}"
# A mixed path (C:/...) under Git Bash, which both Go and node read.
FOREVER=$(cd "$FOREVER" && pwd)
command -v cygpath > /dev/null && FOREVER=$(cygpath -m "$FOREVER")
export FOREVER
# The prebis binary; P names another, one built against an older Forever checkout for a run on that commit.
P="${P:-$ROOT/bin/prebis.exe}"
R="$ROOT/runs"
# An id list from inputs/<file>, comma separated.
list() { tr -s ', \n' ',' < "$ROOT/inputs/$1" | sed 's/^,//; s/,$//'; }
# An id list from the JSON file inputs/<file>, by key. Paths go to node as arguments, which Git Bash turns into Windows
# paths.
ids() { node -e "process.stdout.write(require(process.argv[1])[process.argv[2]].join(','))" "$ROOT/inputs/$1" "$2"; }

# prebis <run> <flags...>: one run into runs/<run>, its log appended to runs/<run>/run.log. prebis keeps every finished
# sim in the folder's sims.cache, so a rerun of a stopped run resumes where it was. The cache's keys hold the run's
# settings but not the Forever commit, so runs/<run>/forever.txt records the commit, and a folder simmed on another
# commit stops the step: delete the folder to start over.
prebis() {
	name=$1; shift
	dir="$R/$name"
	commit=$(git -C "$FOREVER" rev-parse --short=10 HEAD)
	mkdir -p "$dir"
	if [ -f "$dir/sims.cache" ]; then
		if [ -f "$dir/forever.txt" ] && [ "$(cat "$dir/forever.txt")" != "$commit" ]; then
			echo "runs/$name was simmed on Forever $(cat "$dir/forever.txt"), not $commit: delete the folder to start over"
			return 1
		fi
		echo "$(date +%H:%M) resuming from runs/$name/sims.cache" >> "$dir/run.log"
	fi
	echo "$commit" > "$dir/forever.txt"
	echo "$(date +%H:%M) $name"
	(cd "$FOREVER" && "$P" "$@" -out "$dir" >> "$dir/run.log" 2>&1) || echo "$name failed, see runs/$name/run.log"
	# The log names its output folder by full path; keep only the part inside the repo.
	mixed=$(command -v cygpath > /dev/null && cygpath -m "$R" || echo "$R")
	sed -i "s#$mixed#runs#g; s#$R#runs#g" "$dir/run.log"
}

# sheet <run> <flags...>: the character sheet and WoWSims link of the gear in runs/<run> (prebis -sheet), written
# beside it as <pool>.sheet.json. No sims, so it skips prebis()'s cache check and leaves the run's forever.txt alone:
# the stats are the current Forever commit's.
sheet() {
	name=$1; shift
	(cd "$FOREVER" && "$P" "$@" -swap-from "$R/$name" -sheet -out "$R/$name" > /dev/null 2>&1) || echo "sheet of $name failed"
}

# Builds tools/prebis into bin/. go.mod requires the Forever module; a workspace file in bin/ points it at $FOREVER.
build_prebis() {
	mkdir -p "$ROOT/bin"
	printf 'go 1.27.0\n\nuse ..\n\nreplace github.com/wowsims/forever => %s\n' "$FOREVER" > "$ROOT/bin/go.work"
	(cd "$ROOT" && GOWORK="$ROOT/bin/go.work" go build -tags=with_db -o "$P" ./tools/prebis)
}

# The site from every page's runs (page/README.md): docs/index.html and each page's results file in docs/.
build_page() {
	node "$ROOT/page/make_data.js"
	node "$ROOT/page/fetch_icons.js"
	node "$ROOT/page/build.js"
	node "$ROOT/page/export.js"
}
