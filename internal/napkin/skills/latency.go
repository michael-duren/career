package skills

import (
	"fmt"
	"math/rand/v2"
	"slices"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

// Tier 3: latency.

var pathHops = []TimedHop{
	{"read from the cache", napkin.LatCache, IconCache},
	{"indexed DB read (row in memory)", napkin.LatDBMem, IconDatabase},
	{"DB read that goes to disk", napkin.LatDBDisk, IconDatabase},
	{"DB commit (write)", napkin.LatCommit, IconDatabase},
	{"publish to Kafka and wait for the ack", napkin.LatKafka, IconQueue},
	{"call a service in another AZ", napkin.LatCrossAZ, IconServer},
	{"call a service in the same AZ", napkin.LatSameAZ, IconServer},
}

func pathLatency(r *rand.Rand) Step {
	n := between(r, 3, 5)
	hops := make([]TimedHop, 0, n+1)
	for range n {
		hops = append(hops, pick(r, pathHops...))
	}
	if chance(r, 0.35) {
		far := TimedHop{"synchronous call to a service in another region", napkin.LatCrossRegion, IconGlobe}
		hops = slices.Insert(hops, between(r, 0, len(hops)), far)
	}
	var t float64
	path := make([]PathHop, len(hops))
	solution := make([]string, 0, len(hops)+1)
	for i, h := range hops {
		t += h.Ms
		path[i] = PathHop{Label: h.Label, Icon: h.Icon}
		solution = append(solution, fmt.Sprintf("%s: ~%s", h.Label, napkin.FormatMs(h.Ms)))
	}
	return Number(Step{
		Prompt:   "An app server handles a request by doing these one after another. Rough server-side latency?",
		Hint:     "milliseconds",
		Unit:     napkin.UnitMs,
		Answer:   t,
		Full:     1.6,
		Zero:     5,
		Path:     &RequestPath{Hops: path},
		Visuals:  []Visual{StackVisual{Hops: hops}},
		Solution: append(solution, "total ≈ "+napkin.FormatMs(t)),
		Know:     []string{KnowRegions, KnowDBLat, KnowCommit},
	})
}

func fanout(r *rand.Rand) Step {
	n := pick(r, 10, 20, 50)
	l := pick(r, 5, 10, 20)
	parallel := chance(r, 0.5)
	lat := float64(l)
	if !parallel {
		t := float64(n) * lat
		return Number(Step{
			Prompt: fmt.Sprintf("A query fans out to **%d** shards, each answering in about **%d ms**, **one after another**. Rough latency for the whole query?", n, l),
			Hint:   "milliseconds",
			Unit:   napkin.UnitMs,
			Answer: t, Full: napkin.DefaultFull, Zero: 6,
			Visuals: []Visual{FanVisual{Shards: n, Latency: lat, Parallel: false}},
			Solution: []string{
				"sequential: add them up",
				fmt.Sprintf("%d × %d ms = %s", n, l, napkin.FormatMs(t)),
				fmt.Sprintf("parallelize it and you'd be near %d ms", l),
			},
			Know: []string{knowFanout},
		})
	}
	// Parallel calls finish at the slowest shard, about 1.5× a typical call.
	t := lat * 1.5
	return Number(Step{
		Prompt: fmt.Sprintf("A query fans out to **%d** shards, each answering in about **%d ms**, **all in parallel**. Rough latency for the whole query?", n, l),
		Hint:   "milliseconds",
		Unit:   napkin.UnitMs,
		Answer: t, Full: 1.6, Zero: 6,
		Visuals: []Visual{FanVisual{Shards: n, Latency: lat, Parallel: true}},
		Solution: []string{
			"parallel: wait for the slowest shard, not the sum",
			fmt.Sprintf("≈ %d ms plus some tail (≈ %s)", l, napkin.FormatMs(t)),
			fmt.Sprintf("with %d shards, p99 of the slowest dominates", n),
		},
		Know: []string{knowFanout},
	})
}

const knowFanout = "Parallel calls cost the slowest one; sequential calls add"

func budget(r *rand.Rand) Step {
	target := pick(r, 200, 300, 500)
	k := between(r, 1, 3)
	commit := chance(r, 0.5)
	inside := napkin.LatCache + float64(k)*napkin.LatDBDisk
	disk := fmt.Sprintf("%d disk read%s", k, plural(k))
	hops := []TimedHop{
		{"user ↔ your region", napkin.LatCrossRegion, IconGlobe},
		{"cache read", napkin.LatCache, IconCache},
		{disk, float64(k) * napkin.LatDBDisk, IconDatabase},
	}
	commitPrompt, commitLine := "", ""
	if commit {
		inside += napkin.LatCommit
		hops = append(hops, TimedHop{"commit", napkin.LatCommit, IconDatabase})
		commitPrompt, commitLine = " and one commit", ", commit ≈ 10 ms"
	}
	t := float64(target) - napkin.LatCrossRegion - inside
	return Number(Step{
		Prompt: fmt.Sprintf("p99 target is **%d ms** end to end. The user is in another region from your servers (one round trip). "+
			"The request does a cache read, **%d** DB read%s from disk%s. How many ms are left for app CPU and everything else?",
			target, k, plural(k), commitPrompt),
		Hint:    "milliseconds left",
		Unit:    napkin.UnitMs,
		Answer:  t,
		Full:    1.4,
		Zero:    4,
		Visuals: []Visual{StackVisual{Hops: hops, Target: float64(target)}},
		Solution: []string{
			fmt.Sprintf("cross-region round trip ≈ %s ms", num(napkin.LatCrossRegion)),
			fmt.Sprintf("cache ≈ 1 ms, %s ≈ %s ms%s", disk, num(float64(k)*napkin.LatDBDisk), commitLine),
			fmt.Sprintf("%d − %s − %s ≈ %s", target, num(napkin.LatCrossRegion), num(inside), napkin.FormatMs(t)),
			"the network to the user is the biggest line item",
		},
		Know: []string{KnowRegions, KnowDBLat},
	})
}

func cacheNeed(r *rand.Rand) Step {
	switch pick(r, "fast", "fast", "load", "expensive") {
	case "fast":
		reads := pick(r, 2e3, 5e3, 10e3, 20e3)
		target := pick(r, 100, 200)
		return Choice(r, Step{
			Prompt: fmt.Sprintf("Profile lookups by primary key: **%s** reads, p99 target **%d ms**, one Postgres instance. Add a Redis cache?",
				napkin.FormatRate(reads), target),
			Visuals: []Visual{dbReadMeter(reads)},
			Solution: []string{
				fmt.Sprintf("indexed read ≈ 1–5 ms vs %d ms target", target),
				napkin.FormatRate(reads) + " vs ~50k reads/s per node",
				"no cache needed; it would be extra infrastructure",
			},
			Know: []string{KnowDBLat, KnowDBRead},
		},
			napkin.Option{Label: "No. An indexed read is a few ms, and the DB handles this rate.", Correct: true, Note: "Right: 1–5 ms per lookup, well under 50k reads/s."},
			napkin.Option{Label: "Yes. DB reads are too slow for the target.", Note: "Overestimating latency: an indexed lookup is 1–5 ms (disk 5–30), far under the target."},
			napkin.Option{Label: "Yes. One DB cannot serve that many reads.", Note: fmt.Sprintf("One node serves up to ~50k reads/s; %s is fine.", napkin.FormatRate(reads))},
		)
	case "load":
		reads := pick(r, 150e3, 300e3, 600e3)
		return Choice(r, Step{
			Prompt:  fmt.Sprintf("Product page reads by ID: **%s** at peak, p99 target 100 ms, one Postgres instance. Add a cache?", napkin.FormatRate(reads)),
			Visuals: []Visual{dbReadMeter(reads)},
			Solution: []string{
				napkin.FormatRate(reads) + " vs ~50k reads/s per DB node",
				fmt.Sprintf("cache: %s ÷ 100k ≈ %d nodes", napkin.FormatRate(reads), ceilInt(reads/napkin.CacheOpsPerNode)),
			},
			Know: []string{KnowDBRead, KnowCacheOp},
		},
			napkin.Option{Label: "Yes, for throughput: the reads are far past one node.", Correct: true, Note: "Right: ~50k reads/s per node; a few cache nodes absorb this."},
			napkin.Option{Label: "No. Indexed reads are only a few ms.", Note: "Latency is fine, but one node cannot serve this many reads/s."},
			napkin.Option{Label: "Yes, to cut per-read latency from ~50 ms.", Note: "Indexed reads are 1–5 ms; the reason is throughput, not latency."},
		)
	default:
		return Choice(r, Step{
			Prompt:  "A dashboard query joins four tables and aggregates a month of rows: about **400 ms**. p99 target 100 ms, 200 reads/s. Add a cache?",
			Visuals: []Visual{StackVisual{Hops: []TimedHop{{"4-table join + aggregate", 400, IconDatabase}}, Target: 100}},
			Solution: []string{
				"400 ms query vs 100 ms target",
				"the work per query is the problem, not the read rate",
				"cache the result or keep a materialized view",
			},
			Know: []string{"Cheap indexed lookups: skip the cache. Expensive queries: cache them."},
		},
			napkin.Option{Label: "Yes: cache or precompute the expensive result.", Correct: true, Note: "Right: caching expensive queries is still wise."},
			napkin.Option{Label: "No. DB reads are a few ms.", Note: "That holds for indexed row lookups, not heavy aggregations."},
			napkin.Option{Label: "No. Add read replicas instead.", Note: "Replicas add throughput, but each query still takes ~400 ms."},
		)
	}
}

func dbReadMeter(reads float64) MeterVisual {
	return MeterVisual{Value: reads, Warn: 4e4, Max: 5e4, Unit: napkin.UnitRate, Label: "reads vs one DB node"}
}

func crossRegion(r *rand.Rand) Step {
	target := pick(r, 20, 50, 300)
	fits := target >= 200
	right := "No: one cross-region round trip (50–150 ms) blows the budget; replicate async."
	wrong := "Yes: cross-region adds only 1–2 ms."
	verdict := fmt.Sprintf("≈ 110 ms > %d ms: does not fit", target)
	if fits {
		right = "Yes, it fits: a cross-region round trip adds ~50–150 ms."
		wrong = "No: cross-region replication takes seconds."
		verdict = fmt.Sprintf("≈ 110 ms < %d ms: fits", target)
	}
	return Choice(r, Step{
		Prompt: fmt.Sprintf("Write p99 target: **%d ms**. Should each write wait for synchronous replication to a second region before acknowledging?", target),
		Visuals: []Visual{StackVisual{Hops: []TimedHop{
			{"commit", napkin.LatCommit, IconDatabase},
			{"cross-region round trip", napkin.LatCrossRegion, IconGlobe},
		}, Target: float64(target)}},
		Solution: []string{"cross-region round trip ≈ 50–150 ms", "commit ≈ 5–15 ms on top", verdict},
		Know:     []string{KnowRegions, KnowCommit},
	},
		napkin.Option{Label: right, Correct: true, Note: "Right."},
		napkin.Option{Label: wrong, Note: "1–2 ms is cross-AZ. Cross-region is 50–150 ms."},
		napkin.Option{Label: "Yes, if we replicate to another AZ instead.", Note: "Cross-AZ (1–2 ms) is a different question; it does not give regional redundancy."},
	)
}

func queueSync(r *rand.Rand) Step {
	target := pick(r, 50, 100, 200)
	return Choice(r, Step{
		Prompt: fmt.Sprintf("An API publishes an event to Kafka and waits for the ack before responding. p99 target **%d ms**, same region. "+
			"Is the queue too slow for a synchronous path?", target),
		Visuals: []Visual{StackVisual{Hops: []TimedHop{{"Kafka publish + ack", napkin.LatKafka, IconQueue}}, Target: float64(target)}},
		Solution: []string{
			"Kafka publish + ack ≈ 1–5 ms",
			fmt.Sprintf("vs %d ms target: plenty of room", target),
			"the risk is consumer backlog, not the publish",
		},
		Know: []string{KnowKafkaLt},
	},
		napkin.Option{Label: "No: ~1–5 ms end to end in region, fine while there is no backlog.", Correct: true, Note: "Right."},
		napkin.Option{Label: "Yes: queues add hundreds of ms; make the API async.", Note: "Outdated: modern brokers are 1–5 ms in region."},
		napkin.Option{Label: "Yes: Kafka acks take ~50 ms.", Note: "That is a cross-region number, not an in-region broker ack."},
	)
}
