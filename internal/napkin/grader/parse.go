package grader

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/michael-duren/career-strategy/internal/leetgrinder"
	"github.com/michael-duren/career-strategy/internal/napkin/play"
	"github.com/michael-duren/career-strategy/internal/napkin/scenarios"
)

// Response limits.
const (
	// maxResponseBytes bounds the JSON accepted from the model.
	maxResponseBytes = 48 << 10
	// MaxText caps a stored quote, strength or gap, in characters.
	MaxText = 300
	// MaxNotes is how many strengths and how many gaps are kept.
	MaxNotes = 2
	// MaxNumbers is how many number checks are kept.
	MaxNumbers = 6
	// MinEvidence is the fewest characters, after normalising, a hit or partial's quote needs to
	// count as evidence, so a word such as "a" or "cache" does not.
	MinEvidence = 8
)

type rawGrade struct {
	Points    *[]rawPoint  `json:"points"`
	Flags     *[]rawFlag   `json:"flags"`
	Numbers   *[]rawNumber `json:"numbers"`
	Strengths *[]string    `json:"strengths"`
	Gaps      *[]string    `json:"gaps"`
}

type rawPoint struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Quote   string `json:"quote"`
}

type rawFlag struct {
	ID    string `json:"id"`
	Quote string `json:"quote"`
}

type rawNumber struct {
	Quote   string `json:"quote"`
	Label   string `json:"label"`
	Verdict string `json:"verdict"`
}

// Errors ParseGrade returns. They never quote the response.
var (
	errResponseTooLong  = errors.New("too long")
	errNotJSONObject    = errors.New("not the expected JSON object")
	errTextAfterJSON    = errors.New("unexpected text after the JSON object")
	errRequiredMissing  = errors.New("a required field is missing")
	errUnknownVerdict   = errors.New("a key point has an unknown verdict")
	errNoPointsAnswered = errors.New("no key point of the rubric was graded")
)

// ParseGrade validates the model's JSON against the design question d and the answer it grades,
// and returns the grade to store. Only the schema fields are accepted. Every quote must appear in
// the answer (ignoring case, spacing and typographic quotes): a hit or partial whose quote does
// not, or is shorter than MinEvidence characters, is marked a miss, and a red flag or number
// check whose quote does not is dropped. Point,
// flag and label names the rubric does not have are dropped, repeats keep the first, and a key
// point the model left out is a miss. The score is not read from the model: AIGrade.Score
// computes it. Error messages never quote the response.
func ParseGrade(text string, d *scenarios.DesignQuestion, answer string) (play.AIGrade, error) {
	if len(text) > maxResponseBytes {
		return play.AIGrade{}, errResponseTooLong
	}
	dec := json.NewDecoder(strings.NewReader(strings.TrimSpace(text)))
	dec.DisallowUnknownFields()
	var raw rawGrade
	if err := dec.Decode(&raw); err != nil {
		return play.AIGrade{}, errNotJSONObject
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return play.AIGrade{}, errTextAfterJSON
	}
	if raw.Points == nil || raw.Flags == nil || raw.Numbers == nil || raw.Strengths == nil || raw.Gaps == nil {
		return play.AIGrade{}, errRequiredMissing
	}
	haystack := normalize(answer)
	found := func(quote string) bool {
		q := normalize(quote)
		return q != "" && strings.Contains(haystack, q)
	}
	points, err := parsePoints(*raw.Points, d, found)
	if err != nil {
		return play.AIGrade{}, err
	}
	return play.AIGrade{
		Points:    points,
		Flags:     parseFlags(*raw.Flags, d, found),
		Numbers:   parseNumbers(*raw.Numbers, d, found),
		Strengths: notes(*raw.Strengths),
		Gaps:      notes(*raw.Gaps),
	}, nil
}

// parsePoints keeps one mark per rubric point, in the rubric's order.
func parsePoints(raw []rawPoint, d *scenarios.DesignQuestion, found func(string) bool) ([]play.PointMark, error) {
	out := make([]play.PointMark, 0, len(d.Points))
	graded := 0
	for _, k := range d.Points {
		m := play.PointMark{ID: k.ID, Concept: k.Concept, Mark: play.MarkMiss}
		i := slices.IndexFunc(raw, func(p rawPoint) bool { return p.ID == k.ID })
		if i >= 0 {
			graded++
			switch mark := play.Mark(raw[i].Verdict); mark {
			case play.MarkHit, play.MarkPartial:
				if found(raw[i].Quote) && utf8.RuneCountInString(normalize(raw[i].Quote)) >= MinEvidence {
					m.Mark, m.Quote = mark, clean(raw[i].Quote)
				}
			case play.MarkMiss:
			default:
				return nil, errUnknownVerdict
			}
		}
		out = append(out, m)
	}
	if graded == 0 && len(d.Points) > 0 {
		return nil, errNoPointsAnswered
	}
	return out, nil
}

// parseFlags keeps the known red flags whose quotes appear in the answer, in the rubric's order.
func parseFlags(raw []rawFlag, d *scenarios.DesignQuestion, found func(string) bool) []play.FlagFound {
	out := []play.FlagFound{}
	for _, f := range d.Flags {
		i := slices.IndexFunc(raw, func(r rawFlag) bool { return r.ID == f.ID && found(r.Quote) })
		if i >= 0 {
			out = append(out, play.FlagFound{ID: f.ID, Quote: clean(raw[i].Quote)})
		}
	}
	return out
}

// parseNumbers keeps up to MaxNumbers checks against known context values whose quotes appear in
// the answer.
func parseNumbers(raw []rawNumber, d *scenarios.DesignQuestion, found func(string) bool) []play.NumberCheck {
	out := []play.NumberCheck{}
	for _, r := range raw {
		if len(out) == MaxNumbers {
			break
		}
		i := slices.IndexFunc(d.Context, func(c scenarios.ContextValue) bool { return c.Label == strings.TrimSpace(r.Label) })
		mark := play.NumberMark(r.Verdict)
		if i < 0 || !found(r.Quote) || (mark != play.NumberOK && mark != play.NumberOff) {
			continue
		}
		out = append(out, play.NumberCheck{Quote: clean(r.Quote), Label: d.Context[i].Label, Value: d.Context[i].Value, Mark: mark})
	}
	return out
}

// notes cleans strengths or gaps to one line each, dropping empty ones, and keeps MaxNotes.
func notes(raw []string) []string {
	out := []string{}
	for _, s := range raw {
		if len(out) == MaxNotes {
			break
		}
		if c := clean(s); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// clean makes model text safe to store and show: valid UTF-8, no control characters, one line,
// at most MaxText characters.
func clean(s string) string {
	return strings.TrimSpace(leetgrinder.CleanAnalysisText(strings.Join(strings.Fields(s), " "), MaxText))
}

// normalize folds case, spacing and typographic quotes and dashes, so a quote copied with small
// differences still matches the answer it came from.
func normalize(s string) string {
	s = strings.NewReplacer("‘", "'", "’", "'", "“", `"`, "”", `"`, "–", "-", "—", "-", "−", "-").Replace(s)
	s = strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
	return strings.ToLower(strings.Trim(s, ` "'.,;:…`))
}
