package intake

import "fmt"

// Check tags for issues: which validation pass produced them.
const (
	CheckL1 = "L1" // structure
	CheckL2 = "L2" // references
	CheckL3 = "L3" // analyzability
	// CheckLevel tags a missing-field blocker for the next refinement level
	// (for example a missing context_cost at the analyzable level).
	CheckLevel = "level"
)

// Issue is one validation finding. Every L1 and L2 error points at a field
// path of the form steps[i].field (F-02 acceptance criterion) and carries a
// suggestion (F-02 goal: "report validation errors ... with a suggestion").
type Issue struct {
	Check      string `json:"check"`
	Path       string `json:"path"`
	Line       int    `json:"line,omitempty"`
	Message    string `json:"message"`
	Suggestion string `json:"suggestion,omitempty"`
}

// String renders the issue as one line, with the source line when known.
func (i Issue) String() string {
	if i.Line > 0 {
		return fmt.Sprintf("%s (line %d): %s", i.Path, i.Line, i.Message)
	}
	return fmt.Sprintf("%s: %s", i.Path, i.Message)
}

// Counts are the summary numbers of an intake, used by the show command and
// by later analysis stages.
type Counts struct {
	Steps             int     `json:"steps"`
	HumanGates        int     `json:"human_gates"`
	Artifacts         int     `json:"artifacts"`
	HumanFallbackRate float64 `json:"human_fallback_rate"`
}

// Report is the full validation result of one intake file. The --json output
// of `quad intake validate` serializes this struct, so its field order is the
// stable contract for CI.
type Report struct {
	Path   string `json:"file"`
	Digest string `json:"intake_digest"`

	// Valid is true when L1 and L2 passed. An invalid report has no level.
	Valid bool `json:"valid"`

	Level     Level   `json:"level"`
	NextLevel Level   `json:"next_level,omitempty"`
	Errors    []Issue `json:"errors"`
	Blockers  []Issue `json:"blockers"`
	Warnings  []Issue `json:"warnings"`
	Counts    Counts  `json:"counts"`
}
