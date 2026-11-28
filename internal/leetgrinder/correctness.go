package leetgrinder

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// MaxCorrectnessAnswer caps each correctness answer, in characters.
const MaxCorrectnessAnswer = 2000

// ErrCorrectnessInvalid means a correctness answer is too long or not valid text.
var ErrCorrectnessInvalid = errors.New("each correctness answer must be valid text of 2,000 characters or fewer")

// Correctness is the learner's argument that an attempt's algorithm is
// correct, one answer per step of the proof.
type Correctness struct {
	Claim       string `json:"claim"`
	Invariant   string `json:"invariant"`
	Initially   string `json:"initially"`
	AfterStep   string `json:"afterStep"`
	Therefore   string `json:"therefore"`
	Termination string `json:"termination"`
}

// CorrectnessField is one correctness answer with its form name, label and hint.
type CorrectnessField struct{ Name, Label, Hint, Value string }

// Fields lists the answers in proof order.
func (c Correctness) Fields() []CorrectnessField {
	return []CorrectnessField{
		{"claim", "Claim", "What exactly does my algorithm guarantee?", c.Claim},
		{"invariant", "Invariant / induction hypothesis / recurrence relation", "What remains true throughout the algorithm?", c.Invariant},
		{"initially", "1. Initially...", "Why does it hold initially?", c.Initially},
		{"afterStep", "2. After one step...", "Why does one step preserve it?", c.AfterStep},
		{"therefore", "3. Therefore...", "What follows from initialization and preservation?", c.Therefore},
		{"termination", "Termination", "When the algorithm ends, why does this imply the answer is correct?", c.Termination},
	}
}

// Validate checks that every answer is valid text within MaxCorrectnessAnswer.
func (c Correctness) Validate() error {
	for _, f := range c.Fields() {
		if !utf8.ValidString(f.Value) || strings.ContainsRune(f.Value, 0) || utf8.RuneCountInString(f.Value) > MaxCorrectnessAnswer {
			return ErrCorrectnessInvalid
		}
	}
	return nil
}

// FeedbackSection is one labeled part of Claude's correctness feedback. Step
// marks the numbered parts of "Why it holds".
type FeedbackSection struct {
	Label, Body string
	Step        bool
}

// feedbackLabel matches the section labels the analysis prompt asks for. A
// match counts when it ends in a colon, stands alone on its line, is a
// numbered step, or is "Why it holds" followed by its parenthesised steps, so
// prose such as "Termination, however, is fine" is not split.
var feedbackLabel = regexp.MustCompile(`(?m)(^|\s)(Claim|Invariant(?: / induction hypothesis / recurrence relation)?|Why it holds(?: \([^)\n]*\))?|[123]\. (?:Initially|After one step|Therefore)|Termination)(\s*:|,)?`)

// CorrectnessSections splits correctness feedback into its labeled sections.
// It returns nil when the text has no recognisable labels.
func CorrectnessSections(text string) []FeedbackSection {
	var sections []FeedbackSection
	body := 0
	add := func(end int) {
		if len(sections) == 0 {
			if s := strings.TrimSpace(text[:end]); s != "" {
				sections = append(sections, FeedbackSection{Body: s})
			}
			return
		}
		sections[len(sections)-1].Body = strings.TrimSpace(text[body:end])
	}
	for _, m := range feedbackLabel.FindAllStringSubmatchIndex(text, -1) {
		before, label, colon := text[m[2]:m[3]], text[m[4]:m[5]], m[6] >= 0 && strings.Contains(text[m[6]:m[7]], ":")
		step := label[0] >= '1' && label[0] <= '3'
		ownLine := (before == "" || before == "\n") && (m[1] == len(text) || text[m[1]] == '\n')
		if !colon && !step && !ownLine && !strings.HasPrefix(label, "Why it holds (") {
			continue
		}
		add(m[2])
		if i := strings.Index(label, " ("); i >= 0 {
			label = label[:i]
		}
		sections = append(sections, FeedbackSection{Label: label, Step: step})
		body = m[1]
	}
	if len(sections) == 0 {
		return nil
	}
	add(len(text))
	return sections
}

// codeFeedbackLabel matches a short label opening a line of code feedback,
// such as "Edge cases:" or "- Naming:".
var codeFeedbackLabel = regexp.MustCompile(`^(?:[-•*]\s+)?([A-Z][A-Za-z'/-]*(?: [A-Za-z'/-]+){0,4}):(?:\s+|$)`)

// CodeFeedbackSections splits code feedback into sections at lines that open
// with a short label. It returns nil when no line does.
func CodeFeedbackSections(text string) []FeedbackSection {
	var sections []FeedbackSection
	labeled := false
	for line := range strings.SplitSeq(text, "\n") {
		if m := codeFeedbackLabel.FindStringSubmatchIndex(line); m != nil {
			sections = append(sections, FeedbackSection{Label: line[m[2]:m[3]], Body: line[m[1]:]})
			labeled = true
			continue
		}
		if len(sections) == 0 {
			sections = append(sections, FeedbackSection{})
		}
		last := &sections[len(sections)-1]
		last.Body += "\n" + line
	}
	if !labeled {
		return nil
	}
	out := sections[:0]
	for _, s := range sections {
		s.Body = strings.TrimSpace(s.Body)
		if s.Label != "" || s.Body != "" {
			out = append(out, s)
		}
	}
	return out
}
