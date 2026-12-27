//go:build with_db

package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wowsims/forever/sim/core/proto"
	goproto "google.golang.org/protobuf/proto"
)

// Every finished sim is kept in sims.cache in the -out folder, one JSON line each, so a run that stops (a restart, a
// crash) picks up where it was when run again with the same flags into the same folder: a sim already in the cache is
// not run again. Every sim runs the same seed, so a cached result is the one the sim would give. A sim's key holds
// everything its result depends on: the settings, each slot's item, suffix and enchant, the bonus hit, the iterations,
// the stop and the seed. A copy made by cloneAs is keyed by what it copies, since its id depends on the order copies
// are made in.
type cachedSim struct {
	Key     string  `json:"k"`
	DPS     float64 `json:"dps"`
	Iters   int32   `json:"n,omitempty"`
	Reached float64 `json:"e,omitempty"`
	// The player's mana per second (manaRate), kept for the sims that measure it (-buff-values).
	Mana *float64 `json:"mana,omitempty"`
	// The mana per second it spends (manaUse), kept for the sims that measure it.
	ManaUse *float64 `json:"mana_use,omitempty"`
}

var (
	simCache   = map[string]cachedSim{}
	cacheFile  *os.File
	cacheMu    sync.Mutex
	cacheHits  int
	cloneLabel = map[int32]string{} // a cloneAs copy's id -> what it copies, for its cache key
)

// Opens -out's sims.cache, reading the sims an earlier run of the same command finished.
func openCache() {
	path := filepath.Join(*outDir, "sims.cache")
	if f, err := os.Open(path); err == nil {
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 1<<20), 1<<20)
		for sc.Scan() {
			var c cachedSim
			if json.Unmarshal(sc.Bytes(), &c) == nil && c.Key != "" {
				c.Key = oneSpaced(c.Key)
				simCache[c.Key] = c
			}
		}
		f.Close()
		if len(simCache) > 0 {
			log.Printf("cache: %d sims from an earlier run in %s", len(simCache), filepath.ToSlash(path))
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	must(err)
	cacheFile = f
}

// The key of the sim job j would run.
func cacheKey(settings *proto.IndividualSimSettings, j job, enchants map[proto.ItemSlot]int32, bonusHit float64) string {
	s, err := goproto.MarshalOptions{Deterministic: true}.Marshal(settings)
	must(err)
	var b strings.Builder
	sum := sha256.Sum256(s)
	b.WriteString(hex.EncodeToString(sum[:8]))
	for i, c := range j.g {
		if c == nil {
			b.WriteString("|-")
			continue
		}
		id := fmt.Sprint(c.id)
		cloneMu.Lock()
		if l, ok := cloneLabel[c.id]; ok {
			id = "copy(" + l + ")"
		}
		cloneMu.Unlock()
		fmt.Fprintf(&b, "|%s:%d:%d", id, c.suffix, enchants[proto.ItemSlot(i)])
	}
	opts := simOptions(j)
	fmt.Fprintf(&b, "|hit=%.4f|it=%d|seed=%d|%v", bonusHit, opts.Iterations, opts.RandomSeed, opts.Precision)
	// Only a sim with expertise added says so, so every other sim keeps the key it had before expertise could be.
	if j.bonusExp != 0 {
		fmt.Fprintf(&b, "|exp=%.4f", j.bonusExp)
	}
	if j.bonusHaste != 0 {
		fmt.Fprintf(&b, "|haste=%.4f", j.bonusHaste)
	}
	// Its mana is manaGain's, not manaRate's.
	if j.manaItems {
		b.WriteString("|mana-items")
	}
	return oneSpaced(b.String())
}

// A key with each run of spaces as one: the stop is written in protobuf's text format, whose spacing changes from one
// build of the binary to the next on purpose, and a rebuild has to find the sims the last build ran.
func oneSpaced(key string) string { return strings.Join(strings.Fields(key), " ") }

func cached(key string) (cachedSim, bool) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	c, ok := simCache[key]
	if ok {
		cacheHits++
	}
	return c, ok
}

func storeSim(c cachedSim) {
	line, err := json.Marshal(c)
	must(err)
	cacheMu.Lock()
	defer cacheMu.Unlock()
	simCache[c.Key] = c
	if cacheFile != nil {
		_, err := cacheFile.Write(append(line, '\n'))
		must(err)
	}
}
