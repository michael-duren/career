package scenarios

import (
	"fmt"
	"math/rand/v2"
	"strconv"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

func rides(r *rand.Rand) Round {
	drivers := pick(r, 1e6, 2e6, 5e6)
	every := pick(r, 4, 5)
	w := drivers / float64(every)
	searches := pick(r, 20e3, 50e3)
	const (
		pingBytes      = 100
		readsPerSearch = 5
	)
	ops := w + searches*readsPerSearch
	mem := drivers * pingBytes
	cn := ceilInt(ops / napkin.CacheOpsPerNode)
	ingress := w * pingBytes * napkin.BitsPerByte
	wRate, opsRate, memSize := napkin.FormatRate(w), napkin.FormatRate(ops), napkin.FormatBytes(mem)

	facts := []Fact{
		{"Drivers online", napkin.FormatCount(drivers), skills.IconUsers},
		{"Ping every", fmt.Sprintf("%d s", every), skills.IconClock},
		{"Ping size", "~100 B", skills.IconSize},
		{"Nearby searches", napkin.FormatRate(searches), skills.IconRate},
		{"Ops per search", "~5 cache reads", skills.IconCache},
	}

	writesMeter := func(label string) skills.MeterVisual {
		return skills.MeterVisual{Value: w, Warn: 1e4, Max: 2e4, Unit: napkin.UnitRate, Label: label}
	}
	steps := []skills.Step{
		step("per_sec", skills.Number(skills.Step{
			Prompt: "Location writes per second?", Hint: hintPerSec, Unit: napkin.UnitRate, Answer: w,
			Visuals:  []skills.Visual{writesMeter("vs one DB primary")},
			Solution: []string{fmt.Sprintf("%s ÷ %d s = %s", napkin.FormatCount(drivers), every, wRate)},
		})),
		step("db_writes", skills.Choice(r, skills.Step{
			Prompt:   fmt.Sprintf("Write every ping (%s) as a row in Postgres?", wRate),
			Visuals:  []skills.Visual{writesMeter("writes vs one primary")},
			Solution: []string{wRate + " vs 10–20k/s per primary", "store latest location in memory, sample to disk"},
			Know:     []string{skills.KnowDBWrite},
		},
			napkin.Option{Label: "Yes, one primary handles it.", Note: fmt.Sprintf("Missed bottleneck: %s is far past 10–20k writes/s.", wRate)},
			napkin.Option{Label: "No: keep latest positions in an in-memory geo index; persist samples.", Correct: true, Note: "Right: you need the latest point, not every row."},
			napkin.Option{Label: "Yes, behind a queue.", Note: "A queue cannot fix a sustained rate 10×+ past capacity."},
		)),
		step("size_total", skills.Number(skills.Step{
			Prompt: "Memory to hold every driver's latest location?", Hint: "GB, MB…", Unit: napkin.UnitBytes, Answer: mem,
			Visuals:  []skills.Visual{skills.MeterVisual{Value: mem, Warn: 8e11, Max: 1e12, Unit: napkin.UnitBytes, Label: "vs one cache node (~1 TB)"}},
			Solution: []string{fmt.Sprintf("%s × 100 B = %s", napkin.FormatCount(drivers), memSize), "tiny: memory is not the issue"},
			Know:     []string{skills.KnowCacheMB},
		})),
		step("cache_nodes", skills.Int(skills.Step{
			Prompt:  fmt.Sprintf("Cache ops/s = writes + searches × 5 = %s. How many nodes?", opsRate),
			Hint:    "nodes",
			Int:     napkin.IntAnswer{Answer: cn, Lo: ceilInt(ops / napkin.CacheOpsMax), Hi: ceilInt(ops / 7e4)},
			Visuals: []skills.Visual{skills.NodesVisual{Count: cn, Icon: skills.IconCache, Label: "cache nodes at 100k ops/s"}},
			Solution: []string{
				fmt.Sprintf("%s + %s × 5 = %s", wRate, napkin.FormatRate(searches), opsRate),
				fmt.Sprintf("÷ 100k → %d", cn),
			},
			Know: []string{skills.KnowCacheOp},
		})),
		step("bottleneck", skills.Choice(r, skills.Step{
			Prompt: "What sets that node count?",
			Visuals: []skills.Visual{skills.DuelVisual{Constraints: []skills.Constraint{
				{Label: "memory", Nodes: 1, Icon: skills.IconCache},
				{Label: labelOps, Nodes: cn, Icon: skills.IconRate},
			}}},
			Solution: []string{"memory " + memSize + " → 1 node", fmt.Sprintf("ops %s → %d nodes", opsRate, cn)},
			Know:     []string{skills.KnowCacheOp},
		},
			napkin.Option{Label: "Memory", Note: memSize + " fits one node many times over."},
			napkin.Option{Label: "Operations per second", Correct: true, Note: "Right."},
			napkin.Option{Label: "Network bandwidth", Note: "Check: next question."},
		)),
		step("bandwidth", skills.Number(skills.Step{
			Prompt: "Ingress bandwidth for the pings?", Hint: "Gbps, Mbps…", Unit: napkin.UnitBitrate, Answer: ingress,
			Visuals: []skills.Visual{skills.MeterVisual{Value: ingress, Warn: 2e10, Max: 25e9, Unit: napkin.UnitBitrate, Label: "vs one 25 Gbps NIC"}},
			Solution: []string{
				fmt.Sprintf("%s × 100 B = %s/s", wRate, napkin.FormatBytes(w*pingBytes)),
				"× 8 = " + napkin.FormatBits(ingress),
				"well under one 25 Gbps NIC",
			},
			Know: []string{skills.KnowBits},
		})),
	}

	sketch := Sketch{Components: []SketchComponent{
		{"Geo cache", fmt.Sprintf("%d nodes", cn), labelOps, skills.IconCache},
		{"Database", "sampled history", fmt.Sprintf("raw pings would need ~%d primaries", ceilInt(w/15e3)), skills.IconDatabase},
		{"Network", napkin.FormatBits(ingress), "not a factor", skills.IconWire},
	}}

	design := DesignQuestion{
		Prompt: nfr("nearby-driver search p99 under **100 ms**, positions at most **5 s** old, survive the loss of a node."),
		Context: []ContextValue{
			{"Location writes", wRate},
			{"Nearby searches", napkin.FormatRate(searches)},
			{"Cache ops", opsRate},
			{"Cache nodes", strconv.Itoa(cn)},
			{"Memory for latest positions", memSize},
			{"Ingress bandwidth", napkin.FormatBits(ingress)},
		},
		Points: []KeyPoint{
			{"latest_in_memory", fmt.Sprintf("Write-heavy (~%s): keep only the latest position in memory, not a row per ping", wRate), ConceptWriteScaling, 25},
			{"geo_cells", "Partition by geo cell (geohash or H3) so a search touches a few shards", ConceptPartitioning, 20},
			{"hot_cells", "Hot cells (airports, stadiums) contend: split them finer or add read replicas for them", ConceptContention, 15},
			{"last_write_wins", "5 s staleness allows last-write-wins and async persistence, no transactions", ConceptConsistency, 15},
			{"parallel_cells", "Search queries neighbouring cells in parallel; latency is the slowest shard", ConceptLatency, 10},
			{pointSignals, "Signals: ops/s per shard vs 100k, skew between shards, p99", ConceptSignals, 15},
		},
		Flags: []RedFlag{
			{"row_per_ping", "Writes every ping as a database row"},
			{"strong_consistency", "Uses transactions or strong consistency for positions"},
			{"queue_for_rate", "Uses a queue to fix a sustained write rate"},
		},
		Model: fmt.Sprintf("This is write-heavy: about %s location updates against a handful of searches, far past any single database. "+
			"Only the latest point matters, so positions live in an in-memory geo index (%d nodes, bound by ops/s; the data is only %s), and history is sampled to disk asynchronously. "+
			"I'd partition by geo cell so a search reads the rider's cell and its neighbours in parallel, which keeps p99 near the slowest shard. "+
			"Five-second staleness means last-write-wins is fine and no transactions are needed; a lost node repopulates within one ping interval. "+
			"The contention is hot cells, airports and stadiums, so those get split finer or replicated. "+
			"I'd watch ops/s per shard, skew, and p99.",
			wRate, cn, memSize),
		FollowUp: "A concert lets out and 20,000 riders search the same cell. What breaks first?",
	}
	return Round{Facts: facts, Steps: steps, Sketch: sketch, Design: design}
}
