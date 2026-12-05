// Package spec defines the data contracts for Quadriga documents: the
// workflow spec (F-01) and the structured intake (F-02).
//
// This file set implements the intake side: the schema types, the three
// validation levels (L1 structure, L2 references, L3 analyzability), the three
// refinement levels (draft, analyzable, plannable), the intake digest, and the
// diff between two intake versions.
//
// Intake describes how a human does the work today. It is not a runtime
// contract: the runtime counterparts of these fields are produced later, in
// the F-04 planning stage.
package intake

// APIVersion is the only accepted apiVersion for intake documents.
const APIVersion = "quadriga/v1"

// KindIntake is the document kind of an intake file.
const KindIntake = "Intake"

// DefaultFileName is the default intake file name. Commands take --file to
// override it.
const DefaultFileName = "intake.yaml"

// Level is a refinement level, see F-02 section 4.4.
type Level string

// Refinement levels. LevelInvalid means the file was rejected by L1 or L2 and
// has no refinement level at all.
const (
	LevelInvalid    Level = "invalid"
	LevelDraft      Level = "draft"
	LevelAnalyzable Level = "analyzable"
	LevelPlannable  Level = "plannable"
)

// Next returns the level above l, or "" for LevelPlannable and LevelInvalid.
func (l Level) Next() Level {
	switch l {
	case LevelDraft:
		return LevelAnalyzable
	case LevelAnalyzable:
		return LevelPlannable
	}
	return ""
}

// Step actors, see F-02 section 4.3.
const (
	ActorHuman    = "human"
	ActorTool     = "tool"
	ActorLLM      = "llm"
	ActorExternal = "external"
)

// Actors lists the accepted actor values in their documentation order.
var Actors = []string{ActorHuman, ActorTool, ActorLLM, ActorExternal}

// ActorDestination maps every actor to its downstream destination, so that no
// actor value lacks a branch in later stages (F-02 acceptance criterion:
// "all four actor values have a defined destination in F-03 and F-04, with no
// missing branch"). Analysis (F-03) and planning (F-04) consume this mapping
// instead of switching on actor strings themselves.
func ActorDestination(actor string) (string, bool) {
	switch actor {
	case ActorHuman:
		return "human gate (excluded from agent split)", true
	case ActorTool:
		return "deterministic node (calls an external command or script)", true
	case ActorLLM:
		return "agent node (needs a harness)", true
	case ActorExternal:
		return "external system (needs an adapter)", true
	}
	return "", false
}

// Verification kinds, see F-02 section 4.3.
const (
	VerifySchema = "schema"
	VerifyTest   = "test"
	VerifyManual = "manual"
	VerifyNone   = "none"
)

// VerifyKinds lists the accepted verify.kind values.
var VerifyKinds = []string{VerifySchema, VerifyTest, VerifyManual, VerifyNone}

// machineActor reports whether a machine executes the step. A
// machine-executed step needs a decidable completion condition.
func machineActor(actor string) bool {
	return actor == ActorTool || actor == ActorLLM || actor == ActorExternal
}

// Intake is the root of an intake document.
type Intake struct {
	APIVersion string         `yaml:"apiVersion"`
	Kind       string         `yaml:"kind"`
	Metadata   IntakeMetadata `yaml:"metadata"`
	Context    *IntakeContext `yaml:"context,omitempty"`
	Inputs     []ArtifactDecl `yaml:"inputs,omitempty"`
	Steps      []Step         `yaml:"steps"`
}

// IntakeMetadata identifies the intake file.
type IntakeMetadata struct {
	Name    string `yaml:"name"`
	Owner   string `yaml:"owner,omitempty"`
	Version *int   `yaml:"version,omitempty"`
}

// IntakeContext is optional background for the analyzer.
type IntakeContext struct {
	Domain        string   `yaml:"domain"`
	Constraints   []string `yaml:"constraints,omitempty"`
	KnownFailures []string `yaml:"known_failures,omitempty"`
}

// ArtifactDecl describes one input or output artifact of a step, or one global
// input of the process.
type ArtifactDecl struct {
	Name     string `yaml:"name"`
	Type     string `yaml:"type,omitempty"`
	Format   string `yaml:"format,omitempty"`
	Schema   string `yaml:"schema,omitempty"`
	Required *bool  `yaml:"required,omitempty"`
}

// Verify states how to tell a step was done correctly.
type Verify struct {
	Kind string `yaml:"kind"`
	Ref  string `yaml:"ref,omitempty"`
}

// Step is one step of the described process. The closed field set is part of
// the design: a new field must prove which decision it affects (F-02 failure
// mode "over-modeling"), so unknown fields are L1 errors.
type Step struct {
	ID          string         `yaml:"id"`
	Title       string         `yaml:"title"`
	Actor       string         `yaml:"actor"`
	Action      string         `yaml:"action"`
	In          []ArtifactDecl `yaml:"in,omitempty"`
	Out         []ArtifactDecl `yaml:"out,omitempty"`
	Verify      *Verify        `yaml:"verify,omitempty"`
	HumanCheck  *bool          `yaml:"human_check,omitempty"`
	Permissions []string       `yaml:"permissions,omitempty"`
	Tools       []string       `yaml:"tools,omitempty"`
	ContextCost string         `yaml:"context_cost,omitempty"`
	Duration    string         `yaml:"duration,omitempty"`
	Notes       string         `yaml:"notes,omitempty"`
}

// HumanChecked reports whether a human must check the step result. A missing
// human_check field means false.
func (s *Step) HumanChecked() bool {
	return s.HumanCheck != nil && *s.HumanCheck
}
