# RetBIS

Best-in-slot gear for Retribution Paladin in WoW Forever, found by simulation with
[WoWSims Forever](https://github.com/wowsims/forever). The results are published from `docs/` at
**https://TheSorm.github.io/RetBiS/**.

## Running

Needs Go, Node, and `FOREVER` set to a WoWSims Forever checkout.

```bash
export FOREVER=/path/to/forever
scripts/run.sh t1-bis all           # every step of the tier 1 list (hours)
scripts/run.sh pre-bis refine swap  # some steps of the pre-raid list
scripts/run.sh page                 # rebuild docs/ from runs/
```

Both lists run the same steps (`scripts/run.sh` lists them) into `runs/<list>/<step>`. What sets a list apart, the gear
it lets in and its setup (build, buffs, consumables, enchants, rotation, fight), is in `scripts/lists/<list>.sh`. A
stopped run resumes when its step runs again; delete its folder in `runs/` to start it over.
`tools/prebis/README.md` describes the method, and `page/README.md` describes how the site is built.
