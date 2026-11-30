package skills

import (
	"fmt"
	"math"
	"math/rand/v2"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

// Tier 4: limits.

func dbWrites(r *rand.Rand) Step {
	low := chance(r, 0.5)
	var w float64
	if low {
		w = pick(r, 1e3, 3e3, 5e3, 8e3)
	} else {
		w = pick(r, 30e3, 50e3, 80e3)
	}
	rate := napkin.FormatRate(w)
	one := napkin.Option{Label: "One Postgres primary (with replicas for HA).", Correct: low,
		Note: fmt.Sprintf("Missed bottleneck: %s is past the 10–20k a primary sustains.", rate)}
	queue := napkin.Option{Label: "A message queue in front to buffer the writes.", Note: "A queue smooths spikes; it does not raise sustained capacity."}
	shard := napkin.Option{Label: "Partition writes across shards (or a write-scalable store).", Correct: !low, Note: "Right: sustained load past one primary."}
	result := fmt.Sprintf("≈ %d+ shards' worth of writes", ceilInt(w/15e3))
	if low {
		one.Note = "Right: a tuned primary takes 10–20k simple writes/s."
		queue.Note = "Over-engineering: nothing to buffer at this rate."
		shard.Note = "Over-engineering: premature sharding."
		result = "one primary, no queue"
	}
	return Choice(r, Step{
		Prompt:   fmt.Sprintf("Simple inserts with a couple of indexes at **%s** sustained. What does the write path need?", rate),
		Visuals:  []Visual{MeterVisual{Value: w, Warn: 1e4, Max: 2e4, Unit: napkin.UnitRate, Label: "writes vs one primary"}},
		Solution: []string{rate + " vs 10–20k writes/s per primary", result},
		Know:     []string{KnowDBWrite},
	}, one, queue, shard)
}

func dbStorage(r *rand.Rand) Step {
	tb := pick(r, 0.1, 0.5, 2, 10, 30, 90, 200)
	low := tb < 50
	size := num(tb) + " TB"
	if tb < 1 {
		size = num(tb*1000) + " GB"
	}
	one := napkin.Option{Label: "No: one instance (plus replicas) holds it.", Correct: low, Note: "Missed bottleneck: past ~50 TiB, plan to shard."}
	shard := napkin.Option{Label: "Yes: shard now to be safe.", Correct: !low, Note: "Right: past the ~50 TiB line."}
	result := "shard"
	if low {
		one.Note = "Right: single instances hold up to 64 TiB."
		shard.Note = "Premature sharding: the most common interview mistake."
		result = "one instance"
	}
	return Choice(r, Step{
		Prompt:   fmt.Sprintf("Your tables plus indexes total **%s**, growing slowly. Shard for storage?", size),
		Visuals:  []Visual{MeterVisual{Value: tb * 1e12, Warn: 5e13, Max: 7.04e13, Unit: napkin.UnitBytes, Label: "vs one instance (64 TiB)"}},
		Solution: []string{num(tb) + " TB vs ~50 TiB shard line (64 TiB max)", result},
		Know:     []string{KnowDBSize},
	}, one, shard, napkin.Option{Label: "Move it to S3 instead.", Note: "Object storage is for blobs, not rows you query."})
}

func cacheFit(r *rand.Rand) Step {
	var n, s, t float64
	for {
		n = pick(r, 1e8, 5e8, 1e9, 5e9, 1e10, 5e10)
		s = pick(r, 40.0, 100, 500, 1000)
		t = n * s
		// Skip sizes near one node's limit, where either answer could be argued.
		if t <= 6e11 || t >= 1.6e12 {
			break
		}
	}
	fits := t <= 6e11
	size := napkin.FormatBytes(t)
	nodes := ceilInt(t / napkin.CacheMemoryBytes)
	one := napkin.Option{Label: "One cache node (plus a replica) holds it all.", Correct: fits, Note: size + " is past one node's ~1 TB."}
	shard := napkin.Option{Label: "Shard across nodes by memory.", Correct: !fits, Note: fmt.Sprintf("Right: ≈ %d nodes by memory.", nodes)}
	result := fmt.Sprintf("÷ 1 TB ≈ %d nodes", nodes)
	if fits {
		one.Note = fmt.Sprintf("Right: %s fits in ~1 TB.", size)
		shard.Note = "Over-engineering: it fits on one node."
		result = "under ~1 TB: one node"
	}
	return Choice(r, Step{
		Prompt:   fmt.Sprintf("Cache **%s** entries of **%s** each. How should it be laid out?", napkin.FormatCount(n), napkin.FormatBytes(s)),
		Visuals:  []Visual{MeterVisual{Value: t, Warn: 8e11, Max: 1e12, Unit: napkin.UnitBytes, Label: "vs one cache node (~1 TB)"}},
		Solution: []string{fmt.Sprintf("%s × %s B = %s", napkin.Sci(n), num(s), size), result},
		Know:     []string{KnowCacheMB},
	}, one, shard, napkin.Option{Label: "Too big to cache; read from the DB.", Note: "Terabyte-scale caches are routine now."})
}

func cacheNodes(r *rand.Rand) Step {
	ops := pick(r, 150e3, 300e3, 600e3, 1.2e6, 3e6)
	a := ceilInt(ops / napkin.CacheOpsPerNode)
	optimistic := ceilInt(ops / napkin.CacheOpsMax)
	return Int(Step{
		Prompt:  fmt.Sprintf("Peak cache traffic is **%s** simple GETs and SETs. How many cache nodes for throughput?", napkin.FormatRate(ops)),
		Hint:    "nodes",
		Int:     napkin.IntAnswer{Answer: a, Lo: optimistic, Hi: ceilInt(ops / 7e4)},
		Visuals: []Visual{NodesVisual{Count: a, Icon: IconCache, Label: "cache nodes at 100k ops/s"}},
		Solution: []string{
			fmt.Sprintf("%s ÷ 100k per node ≈ %d", napkin.FormatRate(ops), a),
			fmt.Sprintf("(%d at the optimistic 200k/node)", optimistic),
		},
		Know: []string{KnowCacheOp},
	})
}

func dbReads(r *rand.Rand) Step {
	reads := pick(r, 100e3, 300e3, 1e6)
	hit := pick(r, 0.8, 0.9, 0.95, 0.99)
	t := reads * (1 - hit)
	note := "over ~50k: more replicas, or raise the hit rate"
	if t <= napkin.DBReadTPS {
		note = "under ~50k: one primary + replicas"
	}
	return Number(Step{
		Prompt: fmt.Sprintf("**%s** reads at peak, cache hit rate **%d%%**. Reads per second that reach the DB?",
			napkin.FormatRate(reads), int(math.Round(hit*100))),
		Hint:    "reads per second",
		Unit:    napkin.UnitRate,
		Answer:  t,
		Visuals: []Visual{MeterVisual{Value: t, Warn: 4e4, Max: 5e4, Unit: napkin.UnitRate, Label: "DB reads vs one node"}},
		Solution: []string{
			// Sig gives the same digits as the prototype's trim(1 - h, 2) for these hit rates.
			fmt.Sprintf("misses: %s × %s = %s", napkin.FormatRate(reads), napkin.Sig(1-hit), napkin.FormatRate(t)),
			note,
		},
		Know: []string{KnowDBRead},
	})
}

func appServers(r *rand.Rand) Step {
	peak := pick(r, 5e3, 20e3, 100e3, 400e3)
	ms := pick(r, 2, 5, 10, 20)
	cores := pick(r, 16, 32, 64)
	raw := float64(cores) / (float64(ms) / 1000)
	capacity := raw * napkin.AppCPUTarget
	a := max(1, ceilInt(peak/capacity))
	lo := max(1, ceilInt(peak/(raw*napkin.AppCPUScaleMax)))
	hi := max(2, ceilInt(peak/(raw*0.6)), a)
	return Int(Step{
		Prompt: fmt.Sprintf("Peak **%s**. Each request burns **%d ms** of CPU. Servers have **%d cores**; run them at 70%%. How many app servers?",
			napkin.FormatRate(peak), ms, cores),
		Hint:    "servers",
		Int:     napkin.IntAnswer{Answer: a, Lo: lo, Hi: hi},
		Visuals: []Visual{NodesVisual{Count: a, Icon: IconServer, Label: "app servers at 70% CPU"}},
		Solution: []string{
			fmt.Sprintf("one core: 1000 ÷ %d = %s req/s", ms, napkin.Sig(1000/float64(ms))),
			fmt.Sprintf("× %d cores × 0.7 ≈ %s per server", cores, napkin.FormatRate(capacity)),
			fmt.Sprintf("%s ÷ %s → %d servers", napkin.FormatRate(peak), napkin.FormatRate(capacity), a),
		},
		Know: []string{KnowCPU},
	})
}

func wsServers(r *rand.Rand) Step {
	conns := pick(r, 500e3, 2e6, 5e6, 20e6)
	a := ceilInt(conns / napkin.AppConnections)
	return Int(Step{
		Prompt:  fmt.Sprintf("**%s** concurrent WebSocket connections, mostly idle. How many connection servers?", napkin.FormatCount(conns)),
		Hint:    "servers",
		Int:     napkin.IntAnswer{Answer: a, Lo: ceilInt(conns / 1.2e5), Hi: ceilInt(conns / 5e4)},
		Visuals: []Visual{NodesVisual{Count: a, Icon: IconConnection, Label: "servers at 100k connections"}},
		Solution: []string{
			fmt.Sprintf("%s ÷ 100k per server ≈ %d", napkin.FormatCount(conns), a),
			"idle sockets cost memory, not much CPU",
		},
		Know: []string{KnowConns},
	})
}

func brokers(r *rand.Rand) Step {
	msgs := pick(r, 200e3, 1e6, 3e6, 8e6)
	a := ceilInt(msgs / napkin.KafkaScaleMsgs)
	return Int(Step{
		Prompt:  fmt.Sprintf("**%s** small messages into Kafka. Ignoring replication, how many brokers for throughput?", napkin.FormatRate(msgs)),
		Hint:    "brokers (throughput only)",
		Int:     napkin.IntAnswer{Answer: a, Lo: ceilInt(msgs / napkin.KafkaMsgsPerSec), Hi: max(ceilInt(msgs/5e5), a)},
		Visuals: []Visual{NodesVisual{Count: a, Icon: IconQueue, Label: "brokers at ~800k msgs/s"}},
		Solution: []string{
			fmt.Sprintf("%s ÷ ~800k per broker ≈ %d", napkin.FormatRate(msgs), a),
			"add replication (×3 copies) for durability on top",
		},
		Know: []string{KnowKafka},
	})
}

func bottleneck(r *rand.Rand) Step {
	var data, ops float64
	var byMem, byOps int
	for {
		data = pick(r, 5e10, 2e11, 6e11, 2e12, 5e12)
		ops = pick(r, 5e4, 2e5, 8e5, 3e6)
		byMem, byOps = ceilInt(data/napkin.CacheMemoryBytes), ceilInt(ops/napkin.CacheOpsPerNode)
		// Keep only clear winners: one constraint needs at least twice the nodes of the other.
		if max(byMem, byOps) >= 2*min(byMem, byOps) {
			break
		}
	}
	memWins := byMem > byOps
	winner := "ops"
	if memWins {
		winner = "memory"
	}
	return Choice(r, Step{
		Prompt: fmt.Sprintf("A cache must hold **%s** and serve **%s** of small reads. What sets the node count?",
			napkin.FormatBytes(data), napkin.FormatRate(ops)),
		Visuals: []Visual{DuelVisual{Constraints: []Constraint{
			{Label: "memory", Nodes: byMem, Icon: IconCache},
			{Label: "ops/s", Nodes: byOps, Icon: IconRate},
		}}},
		Solution: []string{
			fmt.Sprintf("memory: %s ÷ 1 TB → %d", napkin.FormatBytes(data), byMem),
			fmt.Sprintf("ops: %s ÷ 100k → %d", napkin.FormatRate(ops), byOps),
			fmt.Sprintf("the larger wins: %d nodes (%s)", max(byMem, byOps), winner),
		},
		Know: []string{KnowCacheMB, KnowCacheOp},
	},
		napkin.Option{Label: "Memory", Correct: memWins, Note: fmt.Sprintf("By memory: %d node%s; by ops: %d.", byMem, plural(byMem), byOps)},
		napkin.Option{Label: "Operations per second", Correct: !memWins, Note: fmt.Sprintf("By ops: %d node%s; by memory: %d.", byOps, plural(byOps), byMem)},
		napkin.Option{Label: "Network bandwidth", Note: "Small values: far under 25 Gbps."},
	)
}
