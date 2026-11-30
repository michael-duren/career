package skills

import (
	"encoding/json"

	"github.com/michael-duren/career-strategy/internal/napkin"
)

// Icon names a line icon. The names match the frontend's NapkinIconName (src/lib/napkin/visuals.ts).
type Icon string

// Icons the skills, request paths and visuals use.
const (
	IconDatabase   Icon = "database"
	IconCache      Icon = "cache"
	IconServer     Icon = "server"
	IconCPU        Icon = "cpu"
	IconQueue      Icon = "queue"
	IconClock      Icon = "clock"
	IconRate       Icon = "rate"
	IconGlobe      Icon = "globe"
	IconUsers      Icon = "users"
	IconConnection Icon = "connection"
	IconWire       Icon = "wire"
	IconID         Icon = "id"
	IconSize       Icon = "size"
	IconDecision   Icon = "decision"
)

// Visual is a drawing a reveal carries (docs/napkin/spec.md, "Visuals"). Each one marshals to a
// JSON object whose "type" field is VisualType, the discriminator the client switches on.
type Visual interface {
	VisualType() string
}

// ScaleVisual is the log scale every number answer gets: your answer against the true value. It
// needs the answer, so it is built at reveal time by Step.Scale rather than by the generator.
type ScaleVisual struct {
	Value float64     `json:"value"`
	Truth float64     `json:"truth"`
	Full  float64     `json:"full"`
	Zero  float64     `json:"zero"`
	Unit  napkin.Unit `json:"unit"`
}

// TimedHop is one hop of a request in a time stack.
type TimedHop struct {
	Label string  `json:"label"`
	Ms    float64 `json:"ms"`
	Icon  Icon    `json:"icon"`
}

// StackVisual splits where a request's time goes, optionally against a target in ms (0 for none).
type StackVisual struct {
	Hops   []TimedHop `json:"hops"`
	Target float64    `json:"target,omitempty"`
}

// FanVisual draws the same shards called in parallel and one after another. Latency is one shard
// call in ms; Parallel is the mode the question asked about.
type FanVisual struct {
	Shards   int     `json:"shards"`
	Latency  float64 `json:"latency"`
	Parallel bool    `json:"parallel"`
}

// MeterVisual is a load against one box: Warn is where you would scale out, Max what it can take.
type MeterVisual struct {
	Value float64     `json:"value"`
	Warn  float64     `json:"warn"`
	Max   float64     `json:"max"`
	Unit  napkin.Unit `json:"unit"`
	Label string      `json:"label"`
}

// NodesVisual is a grid of the boxes an answer needs.
type NodesVisual struct {
	Count int    `json:"count"`
	Icon  Icon   `json:"icon"`
	Label string `json:"label"`
}

// Constraint is one constraint in a duel and the node count it needs.
type Constraint struct {
	Label string `json:"label"`
	Nodes int    `json:"nodes"`
	Icon  Icon   `json:"icon"`
}

// DuelVisual compares the nodes each constraint needs; the largest binds.
type DuelVisual struct {
	Constraints []Constraint `json:"constraints"`
}

// CharsVisual is a sample code of Length characters in Base (2 for bits, up to 62).
type CharsVisual struct {
	Length int `json:"length"`
	Base   int `json:"base"`
}

// PipeVisual is the unit chain from a NIC's Gbps to responses per second; Size is in bytes.
type PipeVisual struct {
	Gbps float64 `json:"gbps"`
	Size float64 `json:"size"`
}

// PathHop is one hop of a request path, drawn before answering (no numbers).
type PathHop struct {
	Label string `json:"label"`
	Icon  Icon   `json:"icon"`
}

// RequestPath is the chain of hops a latency question shows after the app server.
type RequestPath struct {
	Hops []PathHop `json:"hops"`
}

// VisualType returns "scale".
func (ScaleVisual) VisualType() string { return "scale" }

// VisualType returns "stack".
func (StackVisual) VisualType() string { return "stack" }

// VisualType returns "fan".
func (FanVisual) VisualType() string { return "fan" }

// VisualType returns "meter".
func (MeterVisual) VisualType() string { return "meter" }

// VisualType returns "nodes".
func (NodesVisual) VisualType() string { return "nodes" }

// VisualType returns "duel".
func (DuelVisual) VisualType() string { return "duel" }

// VisualType returns "chars".
func (CharsVisual) VisualType() string { return "chars" }

// VisualType returns "pipe".
func (PipeVisual) VisualType() string { return "pipe" }

// VisualType returns "path".
func (RequestPath) VisualType() string { return "path" }

// withType marshals a visual's fields (a plain copy without MarshalJSON, so this does not
// recurse) and adds the "type" discriminator.
func withType(typ string, fields any) ([]byte, error) {
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err = json.Unmarshal(raw, &obj); err != nil {
		return nil, err
	}
	tag, err := json.Marshal(typ)
	if err != nil {
		return nil, err
	}
	obj["type"] = tag
	return json.Marshal(obj)
}

// The plain types drop the MarshalJSON methods for withType.
type (
	plainScale ScaleVisual
	plainStack StackVisual
	plainFan   FanVisual
	plainMeter MeterVisual
	plainNodes NodesVisual
	plainDuel  DuelVisual
	plainChars CharsVisual
	plainPipe  PipeVisual
	plainPath  RequestPath
)

// MarshalJSON adds "type": "scale".
func (v ScaleVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainScale(v))
}

// MarshalJSON adds "type": "stack".
func (v StackVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainStack(v))
}

// MarshalJSON adds "type": "fan".
func (v FanVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainFan(v))
}

// MarshalJSON adds "type": "meter".
func (v MeterVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainMeter(v))
}

// MarshalJSON adds "type": "nodes".
func (v NodesVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainNodes(v))
}

// MarshalJSON adds "type": "duel".
func (v DuelVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainDuel(v))
}

// MarshalJSON adds "type": "chars".
func (v CharsVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainChars(v))
}

// MarshalJSON adds "type": "pipe".
func (v PipeVisual) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainPipe(v))
}

// MarshalJSON adds "type": "path".
func (v RequestPath) MarshalJSON() ([]byte, error) {
	return withType(v.VisualType(), plainPath(v))
}
