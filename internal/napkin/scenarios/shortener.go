package scenarios

import (
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

func shortener(r *rand.Rand) Round {
	links := pick(r, 50e6, 100e6, 200e6)
	ids := pick(r, 100e9, 1e12)
	const (
		ratio = 100
		peak  = 3
		hit   = 0.95
		cores = 16
		cpuMs = 1
	)
	w := links / napkin.SecondsPerDay * peak
	reads := w * ratio
	perServer := cores / (cpuMs / 1000.0) * napkin.AppCPUTarget
	apps := ceilInt(reads / perServer)
	cn := ceilInt(reads / napkin.CacheOpsPerNode)
	k := ceilInt(math.Log(ids) / math.Log(62))
	dbReads := reads * (1 - hit)
	wRate, rRate := napkin.FormatRate(w), napkin.FormatRate(reads)
	hitPct := napkin.Sig(hit * 100)
	cacheHit := napkin.LatSameAZ + napkin.LatCache

	facts := []Fact{
		{"New links/day", napkin.FormatCount(links), skills.IconRate},
		{"Read : write", strconv.Itoa(ratio) + ":1", skills.IconRate},
		{"Peak factor", strconv.Itoa(peak) + "×", skills.IconRate},
		{"Plan IDs for", napkin.FormatCount(ids), skills.IconID},
		{"Cache hit rate", hitPct + "%", skills.IconCache},
		{"CPU per redirect", fmt.Sprintf("%d ms · %d cores", cpuMs, cores), skills.IconCPU},
	}

	dbReadsLine := "one primary + replicas handles it"
	if dbReads > napkin.DBReadTPS {
		dbReadsLine = "past ~50k: add replicas"
	}
	writesMeter := skills.MeterVisual{Value: w, Warn: 1e4, Max: 2e4, Unit: napkin.UnitRate, Label: "writes vs one primary"}
	steps := []skills.Step{
		step("peak_rate", skills.Number(skills.Step{
			Prompt: "Peak link creations per second?", Hint: hintPerSec, Unit: napkin.UnitRate, Answer: w,
			Visuals:  []skills.Visual{writesMeter},
			Solution: []string{napkin.FormatCount(links) + " ÷ 10⁵ ≈ " + napkin.FormatRate(links/napkin.DayShortcut) + " avg", fmt.Sprintf("× %d ≈ %s", peak, wRate)},
			Know:     []string{skills.KnowDay},
		})),
		step("read_rate", skills.Number(skills.Step{
			Prompt: "Peak redirects (reads) per second?", Hint: hintPerSec, Unit: napkin.UnitRate, Answer: reads,
			Visuals:  []skills.Visual{skills.MeterVisual{Value: reads, Warn: 4e4, Max: 5e4, Unit: napkin.UnitRate, Label: "reads vs one DB node"}},
			Solution: []string{fmt.Sprintf("%s × %d = %s", wRate, ratio, rRate)},
			Know:     []string{skills.KnowDBRead},
		})),
		step("db_writes", skills.Choice(r, skills.Step{
			Prompt:   fmt.Sprintf("Do link creations (%s peak) need anything beyond one DB primary?", wRate),
			Visuals:  []skills.Visual{writesMeter},
			Solution: []string{wRate + " vs 10–20k/s per primary", "one primary + replicas"},
			Know:     []string{skills.KnowDBWrite},
		},
			napkin.Option{Label: "No: one primary takes it.", Correct: true, Note: "Right: under 10–20k simple writes/s."},
			napkin.Option{Label: "Yes: put a queue in front.", Note: "Over-engineering: nothing to buffer."},
			napkin.Option{Label: "Yes: shard by short code.", Note: "Premature sharding: writes are well under one primary."},
		)),
		step("base_n", skills.Int(skills.Step{
			Prompt:  fmt.Sprintf("Codes come from a counter planned for **%s** IDs, base62. Code length?", napkin.FormatCount(ids)),
			Hint:    "characters",
			Int:     napkin.IntAnswer{Answer: k, Exact: true},
			Visuals: []skills.Visual{skills.CharsVisual{Length: k, Base: 62}},
			Solution: []string{
				fmt.Sprintf("log₁₀(%s) = %s", napkin.Sci(ids), napkin.Fixed(math.Log10(ids), 1)),
				fmt.Sprintf("÷ 1.79 ≈ %s → %d", napkin.Fixed(math.Log10(ids)/napkin.Log10Base62, 2), k),
			},
			Know: []string{skills.KnowBase62},
		})),
		step("cache_nodes", skills.Int(skills.Step{
			Prompt:   fmt.Sprintf("Redirects read from cache first. Cache nodes for %s?", rRate),
			Hint:     "nodes",
			Int:      napkin.IntAnswer{Answer: cn, Lo: ceilInt(reads / napkin.CacheOpsMax), Hi: ceilInt(reads / 7e4)},
			Visuals:  []skills.Visual{skills.NodesVisual{Count: cn, Icon: skills.IconCache, Label: "cache nodes at 100k ops/s"}},
			Solution: []string{fmt.Sprintf("%s ÷ 100k ≈ %d", rRate, cn)},
			Know:     []string{skills.KnowCacheOp},
		})),
		step("db_reads", skills.Number(skills.Step{
			Prompt: fmt.Sprintf("At %s%% hit rate, reads/s that reach the DB?", hitPct), Hint: hintPerSec, Unit: napkin.UnitRate, Answer: dbReads,
			Visuals:  []skills.Visual{skills.MeterVisual{Value: dbReads, Warn: 4e4, Max: 5e4, Unit: napkin.UnitRate, Label: "DB reads vs one node"}},
			Solution: []string{fmt.Sprintf("%s × 0.05 = %s", rRate, napkin.FormatRate(dbReads)), dbReadsLine},
			Know:     []string{skills.KnowDBRead},
		})),
		step("app_servers", skills.Int(skills.Step{
			Prompt: "App servers for the redirect peak at 70% CPU?",
			Hint:   "servers",
			Int: napkin.IntAnswer{
				Answer: apps,
				Lo:     ceilInt(reads / (perServer / napkin.AppCPUTarget * napkin.AppCPUScaleMax)),
				Hi:     ceilInt(reads / (perServer / napkin.AppCPUTarget * 0.6)),
			},
			Visuals: []skills.Visual{skills.NodesVisual{Count: apps, Icon: skills.IconServer, Label: "app servers at 70% CPU"}},
			Solution: []string{
				fmt.Sprintf("%d ÷ 0.001 s × 0.7 ≈ %s each", cores, napkin.FormatRate(perServer)),
				fmt.Sprintf("%s ÷ %s → %d", rRate, napkin.FormatRate(perServer), apps),
			},
			Know: []string{skills.KnowCPU},
		})),
		step("path_latency", skills.Number(skills.Step{
			Prompt: "Server-side latency of a redirect on a cache hit, same AZ?", Hint: "milliseconds", Unit: napkin.UnitMs,
			Answer: cacheHit, Full: 2, Zero: 8,
			Path: &skills.RequestPath{Hops: []skills.PathHop{{Label: "load balancer → app", Icon: skills.IconServer}, {Label: "read from the cache", Icon: skills.IconCache}}},
			Visuals: []skills.Visual{skills.StackVisual{Hops: []skills.TimedHop{
				{Label: "LB → app hop", Ms: napkin.LatSameAZ, Icon: skills.IconServer},
				{Label: "cache read", Ms: napkin.LatCache, Icon: skills.IconCache},
			}}},
			Solution: []string{"LB → app hop ≈ 0.5 ms", "cache read ≈ 1 ms", "≈ " + napkin.FormatMs(cacheHit) + ": the user's network dominates"},
			Know:     []string{skills.KnowCacheLt, skills.KnowRegions},
		})),
	}

	sketch := Sketch{Components: []SketchComponent{
		{"App tier", fmt.Sprintf("%d servers", apps), "CPU-bound", skills.IconServer},
		{"Cache", fmt.Sprintf("%d nodes", cn), "ops/s, not memory", skills.IconCache},
		{"Database", "1 primary + replicas", wRate + " writes is light", skills.IconDatabase},
		{"Queue", "none", "nothing to buffer", skills.IconQueue},
	}}

	design := DesignQuestion{
		Prompt: nfr("redirects p99 under **50 ms** for users worldwide, **99.99%** availability, short codes never collide."),
		Context: []ContextValue{
			{"Read : write", strconv.Itoa(ratio) + ":1"},
			{"Peak writes", wRate},
			{"Peak reads", rRate},
			{"Cache nodes", strconv.Itoa(cn)},
			{"DB reads after the cache", napkin.FormatRate(dbReads)},
			{"App servers", strconv.Itoa(apps)},
			{"Code length", fmt.Sprintf("%d characters", k)},
			{"Cache-hit redirect, server side", napkin.FormatMs(cacheHit)},
		},
		Points: []KeyPoint{
			{"read_path", fmt.Sprintf("Read-heavy (%d:1): scale the read path with cache and read replicas", ratio), ConceptReadScaling, 25},
			{"one_primary", fmt.Sprintf("Writes (~%s peak) fit one primary: no write sharding, no queue", wRate), ConceptWriteScaling, 20},
			{"regional_caches", "50 ms worldwide is under one cross-region round trip: serve redirects from regional or edge caches", ConceptLatency, 20},
			{"id_blocks", "One global counter is contended: hand each server a block of IDs (ranges), or hash with a collision check", ConceptContention, 15},
			{"hot_keys", "Viral links are hot keys: replicate them across cache nodes or cache in-process", ConceptContention, 10},
			{pointSignals, "Signals: cache ops/s per node vs 100k, DB reads vs 50k, replica lag, p99 latency", ConceptSignals, 10},
		},
		Flags: []RedFlag{
			{"shards_writes", "Shards the database for writes"},
			{"write_queue", "Puts a queue in front of the writes"},
			{"cache_for_latency", "Adds the cache to cut indexed-read latency instead of for volume and geography"},
			{"one_region", "Serves the whole world from one region"},
		},
		Model: fmt.Sprintf("This is read-heavy at %d:1, so the read path is where scale goes. "+
			"Peak creations are about %s, well under what one Postgres primary handles, so writes stay on one primary with replicas for failover; no sharding, no queue. "+
			"Redirects hit a cache first (%d nodes, sized by ops/s, not memory) and only ~5%% reach the DB. "+
			"A 50 ms p99 worldwide is less than one cross-region round trip, so I'd put read caches in each region or at the edge and replicate links out asynchronously; a new link taking a second to appear elsewhere is fine. "+
			"For collisions, one shared counter becomes a contention point, so each app server leases a block of IDs and encodes them in base62 (%d characters). "+
			"Viral links become hot keys, so I'd replicate those or cache them in-process. "+
			"I'd scale when cache nodes approach 100k ops/s, DB reads approach 50k/s, replica lag grows, or p99 drifts toward the budget.",
			ratio, wRate, cn, k),
		FollowUp: "An app server crashes halfway through its ID block. What happens, and does it matter?",
	}
	return Round{Facts: facts, Steps: steps, Sketch: sketch, Design: design}
}

// step sets the skill id a scenario step trains.
func step(skill string, s skills.Step) skills.Step {
	s.Skill = skill
	return s
}

func pick[T any](r *rand.Rand, xs ...T) T { return xs[r.IntN(len(xs))] }
