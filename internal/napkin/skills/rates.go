package skills

import (
	"fmt"
	"math/rand/v2"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

// Tier 2: rates.

type action struct {
	name    string
	perUser []int
}

var actions = []action{
	{"posts", []int{1, 2, 5}},
	{"likes", []int{10, 20, 50}},
	{"messages", []int{20, 40, 100}},
	{"searches", []int{3, 5, 10}},
	{"orders", []int{1, 2}},
}

func avgRate(r *rand.Rand) Step {
	dau := pick(r, 1e6, 5e6, 10e6, 50e6, 100e6, 500e6)
	a := pick(r, actions...)
	k := pick(r, a.perUser...)
	daily := dau * float64(k)
	t := daily / napkin.SecondsPerDay
	return Number(Step{
		Prompt: fmt.Sprintf("**%s** daily active users each make **%d** %s a day. Average %s per second?",
			napkin.FormatCount(dau), k, a.name, a.name),
		Hint:   "per second",
		Unit:   napkin.UnitRate,
		Answer: t,
		Solution: []string{
			fmt.Sprintf("%s × %d = %s/day", napkin.FormatCount(dau), k, napkin.FormatCount(daily)),
			fmt.Sprintf("÷ 10⁵ s ≈ %s (exact %s)", napkin.FormatRate(daily/napkin.DayShortcut), napkin.FormatRate(t)),
		},
		Know: []string{KnowDay},
	})
}

func peakRate(r *rand.Rand) Step {
	dau := pick(r, 5e6, 10e6, 50e6, 100e6, 300e6)
	a := pick(r, actions...)
	k := pick(r, a.perUser...)
	f := pick(r, 2, 3, 3, 5, 10)
	daily := dau * float64(k)
	t := daily / napkin.SecondsPerDay * float64(f)
	note := "if these are DB writes: one primary handles this"
	if t > napkin.DBWriteTPS {
		note = "if these are DB writes: above 10k/s, start thinking about write scaling"
	}
	return Number(Step{
		Prompt: fmt.Sprintf("**%s** DAU, **%d** %s each per day, and the busiest hour runs **%d×** the average. Peak %s/s?",
			napkin.FormatCount(dau), k, a.name, f, a.name),
		Hint:   "per second",
		Unit:   napkin.UnitRate,
		Answer: t,
		Solution: []string{
			fmt.Sprintf("average ≈ %s ÷ 10⁵ ≈ %s", napkin.FormatCount(daily), napkin.FormatRate(daily/napkin.DayShortcut)),
			fmt.Sprintf("× %d ≈ %s (exact %s)", f, napkin.FormatRate(daily/napkin.DayShortcut*float64(f)), napkin.FormatRate(t)),
			note,
		},
		Know: []string{KnowDay, KnowDBWrite},
	})
}

func readRate(r *rand.Rand) Step {
	w := pick(r, 500.0, 1000, 2000, 5000, 10000)
	ratio := pick(r, 10, 50, 100, 1000)
	t := w * float64(ratio)
	note := "under one DB's ~50k reads/s"
	if t > napkin.DBReadTPS {
		note = "over one DB's ~50k reads/s: cache or replicas"
	}
	return Number(Step{
		Prompt: fmt.Sprintf("Writes run at **%s** and the service is read-heavy at **%d:1** reads to writes. Reads per second?",
			napkin.FormatRate(w), ratio),
		Hint:    "reads per second",
		Unit:    napkin.UnitRate,
		Answer:  t,
		Visuals: []Visual{MeterVisual{Value: t, Warn: 4e4, Max: 5e4, Unit: napkin.UnitRate, Label: "vs one DB node (~50k reads/s)"}},
		Solution: []string{
			fmt.Sprintf("%s × %d = %s", napkin.FormatRate(w), ratio, napkin.FormatRate(t)),
			note,
		},
		Know: []string{KnowDBRead, KnowCacheOp},
	})
}

func bandwidth(r *rand.Rand) Step {
	p := pick(r, 2e3, 10e3, 50e3, 200e3)
	s := pick(r, 2e3, 20e3, 200e3, 2e6)
	t := p * s * napkin.BitsPerByte
	return Number(Step{
		Prompt:  fmt.Sprintf("Peak **%s** responses averaging **%s**. Egress bandwidth?", napkin.FormatRate(p), napkin.FormatBytes(s)),
		Hint:    "Gbps, Mbps…",
		Unit:    napkin.UnitBitrate,
		Answer:  t,
		Visuals: []Visual{MeterVisual{Value: t, Warn: 2e10, Max: napkin.AppNICBitsPerSec, Unit: napkin.UnitBitrate, Label: "vs one 25 Gbps NIC"}},
		Solution: []string{
			fmt.Sprintf("%s × %s = %s/s", napkin.FormatRate(p), napkin.FormatBytes(s), napkin.FormatBytes(p*s)),
			"× 8 = " + napkin.FormatBits(t),
			fmt.Sprintf("≈ %s servers' worth of 25 Gbps NICs", napkin.Sig(t/napkin.AppNICBitsPerSec)),
		},
		Know: []string{KnowBits, KnowNIC},
	})
}

func concurrency(r *rand.Rand) Step {
	dau := pick(r, 10e6, 50e6, 100e6, 500e6)
	pct := pick(r, 5, 10, 20)
	t := dau * float64(pct) / 100
	servers := ceilInt(t / napkin.AppConnections)
	return Number(Step{
		Prompt: fmt.Sprintf("A chat app has **%s** DAU; at peak **%d%%** hold an open WebSocket. Concurrent connections?",
			napkin.FormatCount(dau), pct),
		Hint:    "open connections",
		Unit:    napkin.UnitCount,
		Answer:  t,
		Visuals: []Visual{NodesVisual{Count: servers, Icon: IconConnection, Label: "connection servers at 100k each"}},
		Solution: []string{
			fmt.Sprintf("%s × %s = %s", napkin.FormatCount(dau), num(float64(pct)/100), napkin.FormatCount(t)),
			fmt.Sprintf("÷ 100k per server ≈ %d connection servers", servers),
		},
		Know: []string{KnowConns},
	})
}
