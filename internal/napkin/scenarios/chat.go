package scenarios

import (
	"fmt"
	"math/rand/v2"
	"strconv"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

func chat(r *rand.Rand) Round {
	dau := pick(r, 20e6, 50e6, 100e6)
	const (
		online  = 0.1
		perUser = 40
		peak    = 3
	)
	conns := dau * online
	ws := ceilInt(conns / napkin.AppConnections)
	m := dau * perUser / napkin.SecondsPerDay * peak
	brokers := max(1, ceilInt(m/napkin.KafkaScaleMsgs))
	mRate := napkin.FormatRate(m)
	inRegion := napkin.LatKafka + 2*napkin.LatSameAZ
	crossRegion := inRegion + napkin.LatCrossRegion

	facts := []Fact{
		{"DAU", napkin.FormatCount(dau), skills.IconUsers},
		{"Online at peak", napkin.Sig(online*100) + "%", skills.IconConnection},
		{"Messages/user/day", strconv.Itoa(perUser), skills.IconRate},
		{"Peak factor", strconv.Itoa(peak) + "×", skills.IconRate},
		{"Message size", "~1 KB", skills.IconSize},
		{"Delivery", "via Kafka between servers", skills.IconQueue},
	}

	steps := []skills.Step{
		step("concurrency", skills.Number(skills.Step{
			Prompt: "Concurrent WebSocket connections at peak?", Hint: "connections", Unit: napkin.UnitCount, Answer: conns,
			Solution: []string{fmt.Sprintf("%s × %s = %s", napkin.FormatCount(dau), napkin.Sig(online), napkin.FormatCount(conns))},
			Know:     []string{skills.KnowConns},
		})),
		step("ws_servers", skills.Int(skills.Step{
			Prompt:   "How many connection servers?",
			Hint:     "servers",
			Int:      napkin.IntAnswer{Answer: ws, Lo: ceilInt(conns / 1.2e5), Hi: ceilInt(conns / 5e4)},
			Visuals:  []skills.Visual{skills.NodesVisual{Count: ws, Icon: skills.IconConnection, Label: "servers at 100k connections"}},
			Solution: []string{fmt.Sprintf("%s ÷ 100k ≈ %d", napkin.FormatCount(conns), ws)},
			Know:     []string{skills.KnowConns},
		})),
		step("peak_rate", skills.Number(skills.Step{
			Prompt: "Peak messages per second?", Hint: hintPerSec, Unit: napkin.UnitRate, Answer: m,
			Visuals: []skills.Visual{skills.MeterVisual{Value: m, Warn: 1e4, Max: 2e4, Unit: napkin.UnitRate, Label: "if each is a DB write: vs one primary"}},
			Solution: []string{
				fmt.Sprintf("%s × %d = %s/day", napkin.FormatCount(dau), perUser, napkin.FormatCount(dau*perUser)),
				fmt.Sprintf("÷ 10⁵ × %d ≈ %s", peak, napkin.FormatRate(dau*perUser/napkin.DayShortcut*peak)),
			},
			Know: []string{skills.KnowDay},
		})),
		step("db_writes", skills.Choice(r, skills.Step{
			Prompt:   fmt.Sprintf("Every message is persisted. At %s, what does storage need?", mRate),
			Visuals:  []skills.Visual{skills.MeterVisual{Value: m, Warn: 1e4, Max: 2e4, Unit: napkin.UnitRate, Label: "writes vs one primary"}},
			Solution: []string{mRate + " vs 10–20k per primary", fmt.Sprintf("≈ %d+ shards' worth", ceilInt(m/15e3))},
			Know:     []string{skills.KnowDBWrite},
		},
			napkin.Option{Label: "One Postgres primary.", Note: fmt.Sprintf("Missed bottleneck: %s is past 10–20k writes/s.", mRate)},
			napkin.Option{Label: "Partition writes, e.g. by conversation id.", Correct: true, Note: "Right: sustained writes past one primary."},
			napkin.Option{Label: "A queue in front of one primary.", Note: "A queue does not raise sustained write capacity."},
		)),
		step("brokers", skills.Int(skills.Step{
			Prompt: fmt.Sprintf("Brokers needed for %s messages, throughput only?", mRate),
			Hint:   "brokers (throughput only)",
			Int:    napkin.IntAnswer{Answer: brokers, Lo: 1, Hi: 3},
			Visuals: []skills.Visual{
				skills.NodesVisual{Count: brokers, Icon: skills.IconQueue, Label: "brokers for throughput"},
				skills.MeterVisual{Value: m, Warn: 8e5, Max: 1e6, Unit: napkin.UnitRate, Label: "msgs vs one broker"},
			},
			Solution: []string{fmt.Sprintf("%s vs ~800k per broker → %d", mRate, brokers), "run 3 anyway for replication"},
			Know:     []string{skills.KnowKafka},
		})),
		step("path_latency", skills.Number(skills.Step{
			Prompt: "Server-side delivery latency in one region?", Hint: "milliseconds", Unit: napkin.UnitMs,
			Answer: inRegion, Full: 2, Zero: 8,
			Path: &skills.RequestPath{Hops: []skills.PathHop{
				{Label: "sender's connection server", Icon: skills.IconConnection},
				{Label: "Kafka", Icon: skills.IconQueue},
				{Label: "recipient's connection server", Icon: skills.IconConnection},
			}},
			Visuals: []skills.Visual{skills.StackVisual{Hops: []skills.TimedHop{
				{Label: "hop to Kafka", Ms: napkin.LatSameAZ, Icon: skills.IconServer},
				{Label: "Kafka publish → consume", Ms: napkin.LatKafka, Icon: skills.IconQueue},
				{Label: "hop to socket", Ms: napkin.LatSameAZ, Icon: skills.IconConnection},
			}}},
			Solution: []string{"Kafka publish to consume ≈ 1–5 ms", "two same-AZ hops ≈ 1 ms", "≈ " + napkin.FormatMs(inRegion)},
			Know:     []string{skills.KnowKafkaLt},
		})),
		step("budget", skills.Number(skills.Step{
			Prompt: "Same message, but the recipient is connected in another region. Rough server-side latency now?",
			Hint:   "milliseconds", Unit: napkin.UnitMs,
			Answer: crossRegion, Full: 1.5, Zero: 5,
			Visuals: []skills.Visual{skills.StackVisual{Hops: []skills.TimedHop{
				{Label: "in-region path", Ms: inRegion, Icon: skills.IconQueue},
				{Label: "cross-region hop", Ms: napkin.LatCrossRegion, Icon: skills.IconGlobe},
			}}},
			Solution: []string{"in-region path ≈ " + napkin.FormatMs(inRegion), "+ cross-region hop ≈ 100 ms", "≈ " + napkin.FormatMs(crossRegion)},
			Know:     []string{skills.KnowRegions},
		})),
	}

	sketch := Sketch{Components: []SketchComponent{
		{"Connection tier", fmt.Sprintf("%d servers", ws), "connections, not CPU", skills.IconConnection},
		{"Kafka", "3 brokers", "replication, not throughput", skills.IconQueue},
		{"Message store", "partitioned", mRate + " writes", skills.IconDatabase},
		{"Latency", "~" + napkin.FormatMs(inRegion) + " / ~" + napkin.FormatMs(crossRegion), "same region / cross region", skills.IconClock},
	}}

	design := DesignQuestion{
		Prompt: nfr("messages arrive **in order within a conversation**, **99.9%** delivered within **1 s**, 99.95% availability."),
		Context: []ContextValue{
			{"Concurrent connections", napkin.FormatCount(conns)},
			{"Connection servers", strconv.Itoa(ws)},
			{"Peak messages", mRate},
			{"Kafka brokers for throughput", strconv.Itoa(brokers)},
			{"In-region delivery, server side", napkin.FormatMs(inRegion)},
			{"Cross-region delivery, server side", napkin.FormatMs(crossRegion)},
		},
		Points: []KeyPoint{
			{"partition_store", fmt.Sprintf("Writes (~%s peak) are past one primary: partition the message store by conversation id", mRate), ConceptWriteScaling, 25},
			{"per_conversation_order", "Ordering only matters per conversation: key Kafka partitions and the store by conversation, so order comes from one partition", ConceptConsistency, 20},
			{"connection_tier", fmt.Sprintf("Connection servers scale by open sockets (~100k each, %d servers), with a presence map to route to the right one", ws), ConceptPartitioning, 15},
			{"group_fanout", "Large groups: fan out through the queue (or on read) instead of synchronous writes to every member", ConceptAsync, 15},
			{"cross_region", "A cross-region recipient adds ~100 ms, well inside 1 s: route between regions, no global sync", ConceptLatency, 10},
			{pointSignals, "Signals: consumer lag, connections per server vs 100k, write rate per shard", ConceptSignals, 15},
		},
		Flags: []RedFlag{
			{"one_primary", "One database primary for all messages"},
			{"global_sequence", "A single global sequence for every message"},
			{"polling", "Clients poll for new messages instead of holding a connection"},
		},
		Model: fmt.Sprintf("Peak traffic is about %s messages, past what one primary sustains, so the message store is partitioned by conversation id. "+
			"That also solves ordering: I only need order within a conversation, so keying both the Kafka topic and the store by conversation keeps each conversation on one partition and avoids a global sequence. "+
			"The connection tier scales by sockets, about %d servers at ~100k each, with a presence service mapping users to servers. "+
			"Big groups fan out asynchronously through the queue. "+
			"In-region delivery is ~%s and a cross-region recipient is ~%s, both far inside 1 s. "+
			"I'd watch consumer lag, sockets per server, and writes per shard.",
			mRate, ws, napkin.FormatMs(inRegion), napkin.FormatMs(crossRegion)),
		FollowUp: "A 50,000-member group gets a message. Walk me through the fan-out.",
	}
	return Round{Facts: facts, Steps: steps, Sketch: sketch, Design: design}
}
