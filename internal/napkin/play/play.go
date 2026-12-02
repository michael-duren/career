// Package play turns the Napkin engine into rounds (docs/napkin/spec.md, "Progress" and
// "Architecture"): it parses round templates, regenerates a round from its seed, grades a
// submitted answer, computes progress from stored answers, and projects rounds into the API's
// response types. Like the rest of internal/napkin it has no database or HTTP.
//
// A round's questions are never stored. A drill's skills are drawn with weights from the answers
// stored before the round's progress cutoff, so the same seed, sheet version and earlier answers
// always give the same round.
package play

import (
	"errors"
	"strconv"
	"strings"

	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
	"github.com/michael-duren/career-strategy/internal/napkin/skills"
)

// Kind is what a round is: a drill of single questions or a chained scenario.
type Kind string

// Round kinds, as napkin_rounds.kind stores them.
const (
	KindDrill    Kind = "drill"
	KindScenario Kind = "scenario"
)

// ErrBadTemplate is returned for a kind and template that name no round.
var ErrBadTemplate = errors.New("napkin: unknown round kind or template")

// DrillLength is how many questions a drill has.
const DrillLength = 8

// DrillTiers is the highest tier with its own drill; tier 5 is the scenarios.
const DrillTiers = 4

// Template is what a round is generated from besides its seed: a scenario, one tier's skills, one
// skill (a practice drill), or every unlocked tier (a mixed drill, when Tier and Skill are unset).
type Template struct {
	Kind     Kind
	Scenario string
	Tier     int
	Skill    string
}

const (
	tierPrefix  = "tier:"
	skillPrefix = "skill:"
	mixed       = "mixed"
)

// ParseTemplate reads a round's kind and template as the API and napkin_rounds carry them: a
// scenario id for a scenario, and "tier:N", "skill:id" or "mixed" for a drill.
func ParseTemplate(kind, template string) (Template, error) {
	switch Kind(kind) {
	case KindScenario:
		if _, ok := scenarios.Lookup(template); ok {
			return Template{Kind: KindScenario, Scenario: template}, nil
		}
	case KindDrill:
		switch {
		case template == mixed:
			return Template{Kind: KindDrill}, nil
		case strings.HasPrefix(template, tierPrefix):
			n, err := strconv.Atoi(strings.TrimPrefix(template, tierPrefix))
			if err == nil && n >= 1 && n <= DrillTiers && template == tierPrefix+strconv.Itoa(n) {
				return Template{Kind: KindDrill, Tier: n}, nil
			}
		case strings.HasPrefix(template, skillPrefix):
			id := strings.TrimPrefix(template, skillPrefix)
			if _, ok := skills.Lookup(id); ok {
				return Template{Kind: KindDrill, Skill: id}, nil
			}
		}
	}
	return Template{}, ErrBadTemplate
}

// String is the template as napkin_rounds.template stores it.
func (t Template) String() string {
	switch {
	case t.Kind == KindScenario:
		return t.Scenario
	case t.Skill != "":
		return skillPrefix + t.Skill
	case t.Tier != 0:
		return tierPrefix + strconv.Itoa(t.Tier)
	default:
		return mixed
	}
}

// RequiredTier is the tier that must be open to start the round, or 0 when any round of the
// template may start: mixed drills draw only from open tiers, and scenarios are always allowed as
// a preview.
func (t Template) RequiredTier() int {
	if t.Kind != KindDrill {
		return 0
	}
	if t.Skill != "" {
		s, _ := skills.Lookup(t.Skill)
		return s.Tier
	}
	return t.Tier
}

// Title is the round's heading, as the prototype words it.
func (t Template) Title() string {
	switch {
	case t.Kind == KindScenario:
		s, _ := scenarios.Lookup(t.Scenario)
		return "Scenario · " + s.Name
	case t.Skill != "":
		s, _ := skills.Lookup(t.Skill)
		return "Practice · " + s.Name
	case t.Tier != 0:
		return "Drill · Tier " + strconv.Itoa(t.Tier) + " " + tiers[t.Tier-1].Name
	default:
		return "Mixed drill"
	}
}

// Tier is one rung of the ladder.
type Tier struct {
	N           int    `json:"n"`
	Name        string `json:"name"`
	Description string `json:"description"`
}

var tiers = []Tier{
	{N: 1, Name: "Units", Description: "Base-N lengths, bytes, per-second, bits on the wire"},
	{N: 2, Name: "Rates", Description: "Users to requests/s, peaks, reads, bandwidth, connections"},
	{N: 3, Name: "Latency", Description: "Hop costs, fan-out, budgets, when a cache actually helps"},
	{N: 4, Name: "Limits", Description: "Does one box hold it? How many nodes? What binds?"},
	{N: scenarios.Tier, Name: "Scenarios", Description: "Interview prompts: chain it all into a capacity sketch"},
}

// Tiers returns the five ladder tiers in order. The slice is a copy.
func Tiers() []Tier { return append([]Tier(nil), tiers...) }
