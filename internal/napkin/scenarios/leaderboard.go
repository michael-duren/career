package scenarios

import (
	"fmt"
	"math/rand/v2"
	"strconv"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// leaderboardDraws is what one sheet version's leaderboard draws its inputs from.
type leaderboardDraws struct {
	contests, viewers []float64
	// memoryModel words the model answer for memory when memory sets the node count. SheetV1's
	// draws never let it, so its model answer always credits reads.
	memoryModel bool
}

// leaderboardV1 is the prototype's leaderboard: with its draws memory needs at most 2 nodes and
// ops at least 2, so the bottleneck step always answers ops.
func leaderboardV1(r *rand.Rand) Round {
	return leaderboard(r, leaderboardDraws{contests: []float64{50e3, 100e3, 500e3}, viewers: []float64{1e6, 5e6}})
}

// leaderboardV2 adds 2M contests (8 TB, 8 nodes by memory) and 250K viewers (1 node by ops), so
// either constraint can set the node count.
func leaderboardV2(r *rand.Rand) Round {
	return leaderboard(r, leaderboardDraws{
		contests:    []float64{50e3, 100e3, 500e3, 2e6},
		viewers:     []float64{250e3, 1e6, 5e6},
		memoryModel: true,
	})
}

func leaderboard(r *rand.Rand, d leaderboardDraws) Round {
	contests := pick(r, d.contests...)
	const (
		users    = 100e3
		rowBytes = 40
		every    = 5
	)
	data := contests * users * rowBytes
	viewers := pick(r, d.viewers...)
	reads := viewers / every
	byMemory := ceilInt(data / napkin.CacheMemoryBytes)
	byOps := ceilInt(reads / napkin.CacheOpsPerNode)
	fits := data <= napkin.CacheMemoryBytes
	nodes := max(byMemory, byOps)
	dataSize, readRate, viewerCount := napkin.FormatBytes(data), napkin.FormatRate(reads), napkin.FormatCount(viewers)

	facts := []Fact{
		{"Contests", napkin.FormatCount(contests), skills.IconID},
		{"Users per contest", "≤ " + napkin.FormatCount(users), skills.IconUsers},
		{"Row", "36 B id + 4 B score", skills.IconSize},
		{"Live viewers", viewerCount, skills.IconUsers},
		{"Refresh", fmt.Sprintf("every %d s", every), skills.IconClock},
	}

	dataMeter := skills.MeterVisual{Value: data, Warn: 8e11, Max: 1e12, Unit: napkin.UnitBytes, Label: "vs one cache node (~1 TB)"}
	oneNode := napkin.Option{Label: "Yes, on one node.", Correct: fits, Note: dataSize + " is past ~1 TB."}
	sharded := napkin.Option{Label: "Yes, sharded by contest.", Correct: !fits, Note: fmt.Sprintf("Right: ≈ %d nodes by memory.", byMemory)}
	if fits {
		oneNode.Note = "Right: under ~1 TB."
		sharded.Note = "Over-engineering: it fits on one node."
	}
	setBy, dataReason := "memory", "shard by contest"
	if byOps >= byMemory {
		setBy = labelOps
	}
	if fits {
		dataReason = "fits one node"
	}
	memoryBinds := d.memoryModel && byMemory > byOps
	readsPoint := "Reads dominate"
	if memoryBinds {
		readsPoint = "Reads still outnumber writes"
	}

	steps := []skills.Step{
		step("size_total", skills.Number(skills.Step{
			Prompt: "Total leaderboard data?", Hint: "GB, TB…", Unit: napkin.UnitBytes, Answer: data,
			Visuals: []skills.Visual{dataMeter},
			Solution: []string{
				fmt.Sprintf("%s × %s × 40 B", napkin.FormatCount(contests), napkin.FormatCount(users)),
				"= " + dataSize,
			},
			Know: []string{"10¹² B = 1 TB"},
		})),
		step("cache_fit", skills.Choice(r, skills.Step{
			Prompt:   "Keep it all in a cache (sorted sets)?",
			Visuals:  []skills.Visual{dataMeter},
			Solution: []string{dataSize + " vs ~1 TB per node"},
			Know:     []string{skills.KnowCacheMB},
		}, oneNode, sharded, napkin.Option{Label: "No, too big for memory.", Note: "TB-scale caches are routine."})),
		step("per_sec", skills.Number(skills.Step{
			Prompt: "Leaderboard reads per second?", Hint: hintPerSec, Unit: napkin.UnitRate, Answer: reads,
			Visuals:  []skills.Visual{skills.MeterVisual{Value: reads, Warn: 1e5, Max: 2e5, Unit: napkin.UnitRate, Label: "vs one cache node (100k–200k ops/s)"}},
			Solution: []string{fmt.Sprintf("%s ÷ %d s = %s", viewerCount, every, readRate)},
		})),
		step("cache_nodes", skills.Int(skills.Step{
			Prompt: "Cache nodes, considering both memory and ops?",
			Hint:   "nodes",
			Int: napkin.IntAnswer{
				Answer: nodes,
				Lo:     max(byMemory, ceilInt(reads/napkin.CacheOpsMax)),
				Hi:     max(byMemory, ceilInt(reads/7e4)),
			},
			Visuals: []skills.Visual{skills.NodesVisual{Count: nodes, Icon: skills.IconCache, Label: "cache nodes"}},
			Solution: []string{
				fmt.Sprintf("memory → %d", byMemory),
				fmt.Sprintf("ops %s ÷ 100k → %d", readRate, byOps),
				fmt.Sprintf("take the larger: %d", nodes),
			},
			Know: []string{skills.KnowCacheOp, skills.KnowCacheMB},
		})),
		step("bottleneck", skills.Choice(r, skills.Step{
			Prompt: "What set that count?",
			Visuals: []skills.Visual{skills.DuelVisual{Constraints: []skills.Constraint{
				{Label: "memory", Nodes: byMemory, Icon: skills.IconCache},
				{Label: labelOps, Nodes: byOps, Icon: skills.IconRate},
			}}},
			Solution: []string{fmt.Sprintf("memory → %d, ops → %d", byMemory, byOps)},
			Know:     []string{skills.KnowCacheOp},
		},
			napkin.Option{Label: "Memory", Correct: byMemory > byOps, Note: fmt.Sprintf("memory %d vs ops %d", byMemory, byOps)},
			napkin.Option{Label: "Operations per second", Correct: byOps >= byMemory, Note: fmt.Sprintf("ops %d vs memory %d", byOps, byMemory)},
			napkin.Option{Label: "Network bandwidth", Note: "Small responses; not the limit."},
		)),
	}

	sketch := Sketch{Components: []SketchComponent{
		{"Cache", fmt.Sprintf("%d nodes", nodes), setBy, skills.IconCache},
		{"Data", dataSize, dataReason, skills.IconSize},
		{"Database", "scores of record", "writes are light", skills.IconDatabase},
	}}

	design := DesignQuestion{
		Prompt: nfr(fmt.Sprintf("a new score shows up in rankings within **2 s**, during a 100k-user contest watched by **%s** viewers.", viewerCount)),
		Context: []ContextValue{
			{"Leaderboard data", dataSize},
			{"Live viewers", viewerCount},
			{"Leaderboard reads", readRate},
			{"Cache nodes", strconv.Itoa(nodes)},
			{"Nodes by memory", strconv.Itoa(byMemory)},
			{"Nodes by ops/s", strconv.Itoa(byOps)},
		},
		Points: []KeyPoint{
			{"hot_sorted_set", "One contest is one sorted set: a hot key, all its writes land on one node", ConceptContention, 25},
			{"top_n_snapshot", fmt.Sprintf("%s (~%s): serve a top-N snapshot refreshed about every second, cached or behind a CDN", readsPoint, readRate), ConceptReadScaling, 20},
			{"contest_per_node", "Spread contests across nodes; keep each contest whole on one node so ranks stay exact", ConceptPartitioning, 15},
			{"zrank", "A personal rank is ZRANK, O(log n): cheap per request", ConceptCaching, 10},
			{"async_scores", "2 s freshness allows async score updates through a queue", ConceptAsync, 15},
			{pointSignals, "Signals: ops/s on the hottest node, p99, replica lag", ConceptSignals, 15},
		},
		Flags: []RedFlag{
			{"shard_by_user", "Shards one contest's sorted set by user (breaks ranking)"},
			{"order_by", "Runs ORDER BY on the database for every view"},
			{"strong_consistency", "Requires strong consistency for every viewer"},
		},
		Model: leaderboardLead(memoryBinds, viewerCount, readRate, dataSize, nodes, byOps) +
			"The contention is that one contest is one sorted set, so its writes all land on one node; at a 100k-user contest that's still modest, so I keep each contest whole on one node and spread contests across nodes. " +
			"Most viewers want the top of the board, so I'd publish a top-N snapshot every second and cache it, and answer personal ranks with ZRANK. " +
			"Two seconds of freshness lets submissions update scores asynchronously through a queue. " +
			"I'd watch the hottest node's ops/s, p99 and replica lag.",
		FollowUp: "The biggest contest grows to 1M users. Does one sorted set still work?",
	}
	return Round{Facts: facts, Steps: steps, Sketch: sketch, Design: design}
}

// leaderboardLead is the model answer's first sentence: which constraint set the node count.
func leaderboardLead(memory bool, viewerCount, readRate, dataSize string, nodes, byOps int) string {
	if memory {
		return fmt.Sprintf("Memory decides the node count: %s of data at about 1 TB a node needs %d, more than the %d that %s of reads need, so I shard by contest. ",
			dataSize, nodes, byOps, readRate)
	}
	return fmt.Sprintf("Reads dominate: %s viewers refreshing every 5 s is about %s, so the read path decides the node count (%d), not the %s of data. ",
		viewerCount, readRate, nodes, dataSize)
}
