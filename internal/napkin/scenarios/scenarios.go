// Package scenarios holds the four Napkin interview scenarios (docs/napkin/spec.md, "Scenarios" and
// "Design questions"), ported from the SCENARIOS table of the prototype
// (docs/napkin/reference/poc.html). A scenario is a chain of the skills' steps over one set of random
// parameters, a capacity sketch, and a design question graded against key points. Like the skill
// generators, a round is a pure function of its random source, so it is regenerated from
// (scenario, seed, sheet version) and never stored; each sheet version keeps the generator it was
// created with.
package scenarios

import (
	"errors"
	"math"
	"math/rand/v2"

	"github.com/michael-duren/career-strategy/internal/napkin"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// ErrUnknownScenario is returned for a scenario id with no template.
var ErrUnknownScenario = errors.New("napkin: unknown scenario")

// Tier is the ladder tier every scenario step belongs to.
const Tier = 5

// Scenario is one interview prompt and its round template.
type Scenario struct {
	ID   string
	Name string
	// Sub is the one-line description under the name.
	Sub string
	// build makes a round for napkin.SheetVersion. old holds the builds of the older sheet
	// versions whose rounds differ from build's; any other known version uses build. A change to
	// what build draws or writes moves the current build into old under every version it served.
	build func(r *rand.Rand) Round
	old   map[string]func(r *rand.Rand) Round
}

// Round is one generated scenario: the facts shown beside every step, the number, whole-number and
// choice steps in order, then the capacity sketch and the design question that ends the round.
type Round struct {
	Facts  []Fact
	Steps  []skills.Step
	Sketch Sketch
	Design DesignQuestion
}

// Fact is one row of a scenario's facts table, such as "New links/day · 100M".
type Fact struct {
	Label string      `json:"label"`
	Value string      `json:"value"`
	Icon  skills.Icon `json:"icon"`
}

// Make generates a round of the scenario from r for napkin.SheetVersion.
func (s Scenario) Make(r *rand.Rand) Round { return s.build(r) }

// builder returns the build for a known sheet version.
func (s Scenario) builder(version string) func(r *rand.Rand) Round {
	if b, ok := s.old[version]; ok {
		return b
	}
	return s.build
}

var registry = []Scenario{
	{ID: "shortener", Name: "URL shortener", Sub: "Create short links, redirect fast.", build: shortener},
	{ID: "chat", Name: "Chat app", Sub: "1:1 and group messages over WebSockets.", build: chat},
	{ID: "rides", Name: "Ride-share locations", Sub: "Drivers ping GPS; riders search nearby.", build: rides},
	{ID: "leaderboard", Name: "Contest leaderboard", Sub: "Live rankings for coding contests.", build: leaderboardV2, old: map[string]func(r *rand.Rand) Round{napkin.SheetV1: leaderboardV1}},
}

// Scenarios returns every scenario in the prototype's order. The slice is a copy.
func Scenarios() []Scenario { return append([]Scenario(nil), registry...) }

// Lookup returns the scenario with the given id.
func Lookup(id string) (Scenario, bool) {
	for _, s := range registry {
		if s.ID == id {
			return s, true
		}
	}
	return Scenario{}, false
}

// Generate makes the round for a scenario from a seed and sheet version, drawing from the same
// seeded source as the skills (skills.NewRand) with the generator the version was created with.
// The same three always give the same round.
func Generate(id string, seed uint64, version string) (Round, error) {
	if !napkin.KnownSheetVersion(version) {
		return Round{}, skills.ErrUnknownVersion
	}
	s, ok := Lookup(id)
	if !ok {
		return Round{}, ErrUnknownScenario
	}
	return s.builder(version)(skills.NewRand(seed)), nil
}

func ceilInt(x float64) int { return int(math.Ceil(x)) }
