// Package skills holds one seeded generator per Napkin skill (docs/napkin/spec.md, "Skills"),
// ported from the GEN table of the prototype (docs/napkin/reference/poc.html): the same prompts,
// parameter ranges, answer formulas, bands, option notes, worked solutions, numbers to know and
// visuals. A generator is a pure function of its random source, so a step is regenerated from
// (skill, seed, sheet version) and never stored.
package skills

import (
	"errors"
	"math/rand/v2"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

var (
	// ErrUnknownSkill is returned for a skill id with no generator.
	ErrUnknownSkill = errors.New("napkin: unknown skill")
	// ErrUnknownVersion is returned for a sheet version the generators were not written for.
	ErrUnknownVersion = errors.New("napkin: unknown sheet version")
)

// Skill is one trainable skill and its generator.
type Skill struct {
	ID   string
	Tier int
	Name string
	Icon Icon
	// AnswerKind is the kind-of-answer label shown above the prompt, e.g. "Rate · per second".
	AnswerKind string
	make       func(r *rand.Rand) Step
}

// Make generates a step for the skill from r.
func (s Skill) Make(r *rand.Rand) Step {
	st := s.make(r)
	st.Skill = s.ID
	return st
}

var registry = []Skill{
	{ID: "base_n", Tier: 1, Name: "Base-N length", Icon: IconID, AnswerKind: "Length · characters", make: baseN},
	{ID: "size_total", Tier: 1, Name: "Dataset size", Icon: IconSize, AnswerKind: "Size · bytes", make: sizeTotal},
	{ID: "per_sec", Tier: 1, Name: "Per day → per second", Icon: IconRate, AnswerKind: kindRate, make: perSec},
	{ID: "nic", Tier: 1, Name: "Bandwidth ↔ throughput", Icon: IconWire, AnswerKind: kindRate, make: nic},

	{ID: "avg_rate", Tier: 2, Name: "Average rate", Icon: IconRate, AnswerKind: kindRate, make: avgRate},
	{ID: "peak_rate", Tier: 2, Name: "Peak rate", Icon: IconRate, AnswerKind: kindRate, make: peakRate},
	{ID: "read_rate", Tier: 2, Name: "Read/write ratio", Icon: IconRate, AnswerKind: kindRate, make: readRate},
	{ID: "bandwidth", Tier: 2, Name: "Bandwidth from traffic", Icon: IconWire, AnswerKind: "Bandwidth · bits per second", make: bandwidth},
	{ID: "concurrency", Tier: 2, Name: "Concurrent users", Icon: IconConnection, AnswerKind: "Count · connections", make: concurrency},

	{ID: "path_latency", Tier: 3, Name: "Request path latency", Icon: IconClock, AnswerKind: kindTime, make: pathLatency},
	{ID: "fanout", Tier: 3, Name: "Fan-out latency", Icon: IconClock, AnswerKind: kindTime, make: fanout},
	{ID: "budget", Tier: 3, Name: "Latency budget", Icon: IconClock, AnswerKind: kindTime, make: budget},
	{ID: "cache_need", Tier: 3, Name: "When to cache", Icon: IconCache, AnswerKind: kindDecision, make: cacheNeed},
	{ID: "cross_region", Tier: 3, Name: "Cross-region writes", Icon: IconGlobe, AnswerKind: kindDecision, make: crossRegion},
	{ID: "queue_sync", Tier: 3, Name: "Queues in a request path", Icon: IconQueue, AnswerKind: kindDecision, make: queueSync},

	{ID: "db_writes", Tier: 4, Name: "DB write limits", Icon: IconDatabase, AnswerKind: kindDecision, make: dbWrites},
	{ID: "db_storage", Tier: 4, Name: "DB storage limits", Icon: IconDatabase, AnswerKind: kindDecision, make: dbStorage},
	{ID: "cache_fit", Tier: 4, Name: "Cache memory", Icon: IconCache, AnswerKind: kindDecision, make: cacheFit},
	{ID: "cache_nodes", Tier: 4, Name: "Cache throughput", Icon: IconCache, AnswerKind: "Count · nodes", make: cacheNodes},
	{ID: "db_reads", Tier: 4, Name: "DB reads behind a cache", Icon: IconDatabase, AnswerKind: kindRate, make: dbReads},
	{ID: "app_servers", Tier: 4, Name: "App servers from CPU", Icon: IconCPU, AnswerKind: "Count · servers", make: appServers},
	{ID: "ws_servers", Tier: 4, Name: "Connection servers", Icon: IconConnection, AnswerKind: "Count · servers", make: wsServers},
	{ID: "brokers", Tier: 4, Name: "Kafka brokers", Icon: IconQueue, AnswerKind: "Count · brokers", make: brokers},
	{ID: "bottleneck", Tier: 4, Name: "Binding constraint", Icon: IconDecision, AnswerKind: kindDecision, make: bottleneck},
}

const (
	kindRate     = "Rate · per second"
	kindTime     = "Time · milliseconds"
	kindDecision = "Decision"
)

// Skills returns every skill in ladder order (tier, then the prototype's order). The slice is a
// copy.
func Skills() []Skill { return append([]Skill(nil), registry...) }

// Lookup returns the skill with the given id.
func Lookup(id string) (Skill, bool) {
	for _, s := range registry {
		if s.ID == id {
			return s, true
		}
	}
	return Skill{}, false
}

// NewRand returns the seeded random source a round is generated from. The same seed always gives
// the same sequence, which is what lets the server regenerate a round instead of storing it.
func NewRand(seed uint64) *rand.Rand {
	return rand.New(rand.NewPCG(seed, pcgStream))
}

// pcgStream is the PCG's second seed word, fixed so a round depends on its seed alone.
const pcgStream = 0x6e61706b696e // "napkin"

// Generate makes the step for a skill from a seed and sheet version. The same three always give
// the same step. No skill generator has changed since napkin.SheetV1, so every known version
// gives the same step for a seed.
func Generate(id string, seed uint64, version string) (Step, error) {
	if !napkin.KnownSheetVersion(version) {
		return Step{}, ErrUnknownVersion
	}
	s, ok := Lookup(id)
	if !ok {
		return Step{}, ErrUnknownSkill
	}
	return s.Make(NewRand(seed)), nil
}
