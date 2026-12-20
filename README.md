# RetBIS

Best-in-slot gear for Retribution Paladin in WoW Forever, found by simulation with
[WoWSims Forever](https://github.com/wowsims/forever). The results are published from `docs/` at
**https://thesorm.github.io/RetBis/**.

## Running

Needs Go, Node, and `FOREVER` set to a WoWSims Forever checkout.

```bash
export FOREVER=/path/to/forever
scripts/run_t1.sh          # every step (hours)
scripts/run_t1.sh page     # rebuild docs/ from runs/
```

`tools/prebis/README.md` describes the method.
