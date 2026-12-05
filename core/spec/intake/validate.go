package intake

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// Patterns for the intake schema.
var (
	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{0,63}$`)
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)
	costPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?[kKmM]?$`)
	permPattern = regexp.MustCompile(`^[a-z0-9_-]+(:[a-z0-9_.-]+)?$`)
)

// Validation thresholds, documented so they are easy to challenge.
const (
	// maxRecommendedSteps: above this, boundary noise grows and merging
	// neighboring steps is suggested (F-02 failure mode "too fine-grained").
	maxRecommendedSteps = 15
	// humanFallbackWarnRate: warn when more than half of the steps verify
	// manually or not at all (F-02 failure mode "fake intake").
	humanFallbackWarnRate = 0.5
)

// Validate runs the three validation levels on a parsed document and computes
// the refinement level, the blockers for the next level, the warnings, and
// the summary counts. parseIssues are the L1 issues collected during Load.
//
// Level semantics (F-02 section 4.4 and 4.5):
//   - L1 or L2 errors reject the file; the level is invalid.
//   - A file that passes L1 and L2 is at least draft.
//   - L3 failures do not reject: they downgrade the level to draft and are
//     reported as blockers for analyzable, with an explanation.
func Validate(d *Document, parseIssues []Issue) *Report {
	// Slices start non-nil so the JSON output is stable for CI ([] not null).
	rep := &Report{Level: LevelInvalid, Errors: []Issue{}, Blockers: []Issue{}, Warnings: []Issue{}}
	if d == nil {
		rep.Errors = parseIssues
		return rep
	}
	rep.Path = d.Path
	rep.Digest = d.Digest
	in := d.Intake

	l1 := append([]Issue{}, parseIssues...)
	l1 = append(l1, checkL1(d)...)
	if len(l1) > 0 {
		rep.Errors = l1
		return rep
	}

	l2 := checkL2(d)
	if len(l2) > 0 {
		rep.Errors = l2
		return rep
	}

	// L1 and L2 passed: the file is valid.
	rep.Valid = true
	rep.Counts = count(in)

	blockers := append(analyzableBlockers(d), checkL3(d)...)
	if len(blockers) > 0 {
		rep.Level = LevelDraft
		rep.NextLevel = LevelAnalyzable
		rep.Blockers = blockers
	} else {
		rep.Level = LevelAnalyzable
		rep.Blockers = plannableBlockers(d)
		if len(rep.Blockers) == 0 {
			rep.Level = LevelPlannable
			rep.NextLevel = ""
		} else {
			rep.NextLevel = LevelPlannable
		}
	}

	rep.Warnings = checkWarnings(d)

	// Empty lists serialize as [], never null: the JSON output is a CI
	// contract.
	if rep.Blockers == nil {
		rep.Blockers = []Issue{}
	}
	if rep.Warnings == nil {
		rep.Warnings = []Issue{}
	}
	return rep
}

// ---------------------------------------------------------------------------
// L1: structure. Required fields, types, enums, unique ids.
// ---------------------------------------------------------------------------

func checkL1(d *Document) []Issue {
	in := d.Intake
	var out []Issue
	add := func(path string, line int, msg, sug string) {
		out = append(out, Issue{Check: CheckL1, Path: path, Line: line, Message: msg, Suggestion: sug})
	}

	if in.APIVersion != APIVersion {
		add("apiVersion", 0,
			fmt.Sprintf("must be %q (got %q)", APIVersion, in.APIVersion),
			"version upgrades go through explicit migration, never implicit compatibility")
	}
	if in.Kind != KindIntake {
		add("kind", 0,
			fmt.Sprintf("must be %q (got %q)", KindIntake, in.Kind),
			"intake files describe a human process; workflow files use kind: Workflow")
	}
	if in.Metadata.Name == "" {
		add("metadata.name", 0, "required",
			"a short, stable name for the process; lowercase letters, digits, dashes")
	} else if !idPattern.MatchString(in.Metadata.Name) {
		add("metadata.name", 0,
			fmt.Sprintf("invalid name %q", in.Metadata.Name),
			"use lowercase letters, digits, and dashes, starting with a letter")
	}

	// Global inputs.
	seenInput := map[string]bool{}
	for j, g := range in.Inputs {
		if g.Name == "" {
			add(fmt.Sprintf("inputs[%d].name", j), 0, "required", "name is how steps reference this input")
		} else if !namePattern.MatchString(g.Name) {
			add(fmt.Sprintf("inputs[%d].name", j), 0,
				fmt.Sprintf("invalid name %q", g.Name),
				"use lowercase letters, digits, underscores, or dashes")
		} else if seenInput[g.Name] {
			add(fmt.Sprintf("inputs[%d].name", j), 0,
				fmt.Sprintf("duplicate input %q", g.Name), "input names must be unique across the process")
		}
		seenInput[g.Name] = true
	}

	if len(in.Steps) == 0 {
		add("steps", 0, "at least one step is required",
			"start from the most recent task you actually finished")
	}

	seenID := map[string]int{} // step id -> first index
	for i, s := range in.Steps {
		line := d.StepLine(i)
		p := func(field string) string { return fmt.Sprintf("steps[%d].%s", i, field) }

		switch {
		case s.ID == "":
			add(p("id"), line, "required", "a stable reference anchor, for example s1, s2, ...")
		case !idPattern.MatchString(s.ID):
			add(p("id"), line, fmt.Sprintf("invalid id %q", s.ID),
				"use lowercase letters, digits, and dashes, starting with a letter")
		}
		if s.ID != "" {
			if first, dup := seenID[s.ID]; dup {
				add(p("id"), line,
					fmt.Sprintf("duplicate id %q (first defined at steps[%d])", s.ID, first),
					"ids must be unique within the process")
			} else {
				seenID[s.ID] = i
			}
		}

		if blank(s.Title) {
			add(p("title"), line, "required", "a one-line summary of the step")
		}
		switch {
		case s.Actor == "":
			add(p("actor"), line, "required",
				"who executes: human, tool, llm, or external")
		case !contains(Actors, s.Actor):
			add(p("actor"), line,
				fmt.Sprintf("must be one of %s (got %q)", joinList(Actors), s.Actor),
				"`human` becomes a gate; `tool` and `llm` become machine nodes; `external` needs an adapter")
		}
		if blank(s.Action) {
			add(p("action"), line, "required",
				"start with a verb and describe the concrete action done today")
		}

		out = append(out, checkDecls(d, i, "in", s.In)...)
		out = append(out, checkDecls(d, i, "out", s.Out)...)

		if s.Verify != nil {
			switch {
			case s.Verify.Kind == "":
				add(p("verify.kind"), line, "required",
					"how to tell this step was done correctly: schema, test, manual, or none")
			case !contains(VerifyKinds, s.Verify.Kind):
				add(p("verify.kind"), line,
					fmt.Sprintf("must be one of %s (got %q)", joinList(VerifyKinds), s.Verify.Kind),
					"prefer schema or test; use manual only when nothing machine-checkable exists")
			case s.Verify.Kind == VerifySchema || s.Verify.Kind == VerifyTest:
				if s.Verify.Ref == "" {
					add(p("verify.ref"), line,
						fmt.Sprintf("required when verify.kind is %q", s.Verify.Kind),
						"point to a schema file or a test entry, relative to the intake file")
				}
			}
		}

		for j, perm := range s.Permissions {
			if !permPattern.MatchString(perm) {
				add(fmt.Sprintf("steps[%d].permissions[%d]", i, j), line,
					fmt.Sprintf("invalid permission %q", perm),
					"use a domain:action form, for example fs:read or net:https")
			}
		}
		for j, tool := range s.Tools {
			if blank(tool) {
				add(fmt.Sprintf("steps[%d].tools[%d]", i, j), line, "must not be blank", "name the tool, for example python")
			}
		}

		if s.ContextCost != "" && !costPattern.MatchString(s.ContextCost) {
			add(p("context_cost"), line,
				fmt.Sprintf("invalid value %q", s.ContextCost),
				"rough context consumption as tokens, for example 12k or 40000")
		}
		if s.Duration != "" {
			if d, err := time.ParseDuration(s.Duration); err != nil {
				add(p("duration"), line,
					fmt.Sprintf("invalid duration %q", s.Duration),
					"use a Go duration form, for example 5m, 90s, or 1h")
			} else if d <= 0 {
				// BUG-19: a zero duration is a meaningless estimate and
				// also erases the critical path.
				add(p("duration"), line,
					fmt.Sprintf("non-positive duration %q", s.Duration),
					"a rough estimate must still be positive, for example 5m")
			}
		}
	}
	return out
}

// checkDecls validates the artifact declarations of one step list.
func checkDecls(d *Document, i int, field string, decls []ArtifactDecl) []Issue {
	var out []Issue
	seen := map[string]bool{}
	for j, a := range decls {
		path := fmt.Sprintf("steps[%d].%s[%d]", i, field, j)
		switch {
		case a.Name == "":
			out = append(out, Issue{Check: CheckL1, Path: path + ".name",
				Message: "required", Suggestion: "the name other steps reference"})
		case !namePattern.MatchString(a.Name):
			out = append(out, Issue{Check: CheckL1, Path: path + ".name", Line: d.StepLine(i),
				Message:    fmt.Sprintf("invalid name %q", a.Name),
				Suggestion: "use lowercase letters, digits, underscores, or dashes"})
		case seen[a.Name]:
			out = append(out, Issue{Check: CheckL1, Path: path + ".name", Line: d.StepLine(i),
				Message:    fmt.Sprintf("duplicate name %q within the step's %s list", a.Name, field),
				Suggestion: "names must be unique within one step"})
		}
		seen[a.Name] = true
	}
	return out
}

// ---------------------------------------------------------------------------
// L2: references. Every in traces back to an upstream out or a global input;
// schema files exist and parse.
// ---------------------------------------------------------------------------

func checkL2(d *Document) []Issue {
	in := d.Intake
	var out []Issue
	idx := buildArtifactIndex(in)
	base := filepath.Dir(d.Path)

	for i, s := range in.Steps {
		for j, t := range s.In {
			if t.Name == "" || !namePattern.MatchString(t.Name) {
				continue // already reported at L1
			}
			path := fmt.Sprintf("steps[%d].in[%d] (%s)", i, j, t.Name)
			line := d.StepLine(i)
			switch _, ok := idx.resolve(t.Name); {
			case !ok && idx.global[t.Name] && len(idx.producer[t.Name]) > 0:
				out = append(out, Issue{Check: CheckL2, Path: path, Line: line,
					Message:    "ambiguous: matches both a global input and a step out",
					Suggestion: "rename one of the two so the source is unambiguous"})
			case !ok && len(idx.producer[t.Name]) > 1:
				producers := make([]string, 0, len(idx.producer[t.Name]))
				for _, pi := range idx.producer[t.Name] {
					producers = append(producers, in.Steps[pi].ID)
				}
				out = append(out, Issue{Check: CheckL2, Path: path, Line: line,
					Message:    fmt.Sprintf("ambiguous: %q is produced by %s", t.Name, joinList(producers)),
					Suggestion: "rename one of the outs, or rename this input to match exactly one producer"})
			case !ok:
				out = append(out, Issue{Check: CheckL2, Path: path, Line: line,
					Message:    "no source: no upstream out and no global input carries this name",
					Suggestion: "add the artifact to the producing step's out list, or declare it as a global input"})
			}
		}
	}

	// Schema files: existence and parse. Applies to out[].schema, global
	// inputs[].schema, and verify.ref with kind schema.
	checkSchema := func(path, ref string, line int, mustParse bool) {
		if ref == "" {
			return
		}
		full := filepath.Join(base, ref)
		data, err := os.ReadFile(full)
		if err != nil {
			out = append(out, Issue{Check: CheckL2, Path: path, Line: line,
				Message:    fmt.Sprintf("schema file %q not found", ref),
				Suggestion: "paths are relative to the intake file; commit schemas next to it"})
			return
		}
		if mustParse && !json.Valid(data) {
			out = append(out, Issue{Check: CheckL2, Path: path, Line: line,
				Message:    fmt.Sprintf("schema file %q is not valid JSON", ref),
				Suggestion: "fix the JSON, or drop the schema reference until one exists"})
		}
	}
	for i, s := range in.Steps {
		for j, a := range s.Out {
			checkSchema(fmt.Sprintf("steps[%d].out[%d].schema", i, j), a.Schema, d.StepLine(i), true)
		}
		if s.Verify != nil && s.Verify.Kind == VerifySchema {
			checkSchema(fmt.Sprintf("steps[%d].verify.ref", i), s.Verify.Ref, d.StepLine(i), true)
		}
		if s.Verify != nil && s.Verify.Kind == VerifyTest {
			checkSchema(fmt.Sprintf("steps[%d].verify.ref", i), s.Verify.Ref, d.StepLine(i), false)
		}
	}
	for j, g := range in.Inputs {
		checkSchema(fmt.Sprintf("inputs[%d].schema", j), g.Schema, 0, true)
	}
	return out
}

// ---------------------------------------------------------------------------
// L3: analyzability. No cycles, every out has a type, verify.kind matches
// actor. Failures downgrade the level to draft and are explained.
// ---------------------------------------------------------------------------

func checkL3(d *Document) []Issue {
	in := d.Intake
	var out []Issue

	if cyc := Cycle(in); cyc != nil {
		out = append(out, Issue{Check: CheckL3, Path: cyclePath(in, cyc), Line: 0,
			Message:    "cycle detected: " + joinList(cyc),
			Suggestion: "an in name that points back upstream closes a loop; remove that input or rename the artifact"})
	}

	for i, s := range in.Steps {
		for j, a := range s.Out {
			if blank(a.Type) {
				out = append(out, Issue{Check: CheckL3,
					Path: fmt.Sprintf("steps[%d].out[%d] (%s).type", i, j, a.Name), Line: d.StepLine(i),
					Message:    "missing (every out needs a type)",
					Suggestion: "state the artifact type, for example json, csv, md, or file"})
			}
		}
		// A machine-executed step cannot rely on a human judging its result
		// as its only completion proof: that contradicts the actor. `none`
		// is weaker and stays a warning (F-02 section 4.5 example).
		if s.Verify != nil && machineActor(s.Actor) && s.Verify.Kind == VerifyManual {
			out = append(out, Issue{Check: CheckL3,
				Path: fmt.Sprintf("steps[%d].verify.kind", i), Line: d.StepLine(i),
				Message:    fmt.Sprintf("actor %q cannot be verified by manual judgment alone", s.Actor),
				Suggestion: "add a schema or a test, or mark the step actor: human"})
		}
	}
	return out
}

// cyclePath picks the steps[i] path of the first cycle member.
func cyclePath(in *Intake, cyc []string) string {
	for _, id := range cyc {
		for i, s := range in.Steps {
			if s.ID == id {
				return fmt.Sprintf("steps[%d] (%s)", i, id)
			}
		}
	}
	return "steps"
}

// ---------------------------------------------------------------------------
// Refinement levels and blockers (F-02 section 4.4).
// ---------------------------------------------------------------------------

// analyzableBlockers lists what keeps the intake below analyzable: missing
// analysis fields and L3 failures.
func analyzableBlockers(d *Document) []Issue {
	var out []Issue
	for i, s := range d.Intake.Steps {
		p := func(field string) string { return fmt.Sprintf("steps[%d].%s", i, field) }
		line := d.StepLine(i)

		if !d.Has(i, "in") {
			out = append(out, levelIssue(p("in"), line, "missing (defines dependency edges)",
				"list what this step consumes; a source step takes a global input"))
		} else if len(s.In) == 0 {
			out = append(out, levelIssue(p("in"), line, "empty (defines dependency edges)",
				"a step with no input is rare; declare a global input or merge it into the consumer"))
		}
		if !d.Has(i, "out") {
			out = append(out, levelIssue(p("out"), line, "missing (defines artifacts and handoff contracts)",
				"describe what this step produces and in which format"))
		} else if len(s.Out) == 0 {
			out = append(out, levelIssue(p("out"), line, "empty (defines artifacts and handoff contracts)",
				"a step you cannot describe is usually exploratory; mark it actor: human first"))
		}
		if !d.Has(i, "verify") {
			out = append(out, levelIssue(p("verify"), line, "missing (decides whether the step can be automated)",
				"how to tell this step was done correctly; if nothing comes to mind, use kind: manual"))
		}
		if !d.Has(i, "permissions") {
			out = append(out, levelIssue(p("permissions"), line,
				"missing (a permission domain change is a boundary)",
				"list the minimum permissions; use [] when the step needs none"))
		}
	}
	return out
}

// plannableBlockers lists what keeps an analyzable intake below plannable.
func plannableBlockers(d *Document) []Issue {
	var out []Issue
	for i := range d.Intake.Steps {
		line := d.StepLine(i)
		if !d.Has(i, "context_cost") {
			out = append(out, levelIssue(fmt.Sprintf("steps[%d].context_cost", i), line,
				"missing (needed for window split estimate)",
				"rough context consumption for the step, for example 12k"))
		}
		if !d.Has(i, "duration") {
			out = append(out, levelIssue(fmt.Sprintf("steps[%d].duration", i), line,
				"missing (needed for critical path)",
				"rough duration of the step today, for example 5m"))
		}
	}
	return out
}

func levelIssue(path string, line int, msg, sug string) Issue {
	return Issue{Check: CheckLevel, Path: path, Line: line, Message: msg, Suggestion: sug}
}

// ---------------------------------------------------------------------------
// Warnings. Warnings never reject and never downgrade; they name the failure
// modes from F-02 section 5.
// ---------------------------------------------------------------------------

func checkWarnings(d *Document) []Issue {
	in := d.Intake
	var out []Issue

	for i, s := range in.Steps {
		// F-02 section 4.5: actor llm with verify.kind none. The step has
		// no way to prove completion. Not rejected, but later scoring drops.
		if machineActor(s.Actor) && s.Verify != nil && s.Verify.Kind == VerifyNone {
			out = append(out, Issue{Check: "warn",
				Path:    fmt.Sprintf("steps[%d] (%s)", i, s.ID),
				Line:    d.StepLine(i),
				Message: fmt.Sprintf("actor %q with verify.kind %q has no way to prove completion", s.Actor, VerifyNone),
				Suggestion: "add a schema or a test, or mark the step actor: human; " +
					"the determinism dimension of the analysis will otherwise score zero"})
		}
	}

	// Fake intake: verification hides behind human judgment.
	if n := len(in.Steps); n > 0 {
		fallback := 0
		for _, s := range in.Steps {
			if s.Verify != nil && (s.Verify.Kind == VerifyManual || s.Verify.Kind == VerifyNone) {
				fallback++
			}
		}
		rate := float64(fallback) / float64(n)
		if rate > humanFallbackWarnRate && n >= 2 {
			out = append(out, Issue{Check: "warn", Path: "steps",
				Message: fmt.Sprintf("human fallback rate %d%% (%d of %d steps verify manually or not at all)",
					int(rate*100), fallback, n),
				Suggestion: "steps that only a human can judge are gates, not automatable work; " +
					"write an acceptance condition for the rest"})
		}
	}

	// Too fine-grained: boundary noise.
	if n := len(in.Steps); n > maxRecommendedSteps {
		out = append(out, Issue{Check: "warn", Path: "steps",
			Message:    fmt.Sprintf("%d steps: above %d, boundary noise grows", n, maxRecommendedSteps),
			Suggestion: "merge neighboring steps; boundaries are cheaper to find on a coarse graph"})
	}
	return out
}

// ---------------------------------------------------------------------------
// Counts.
// ---------------------------------------------------------------------------

func count(in *Intake) Counts {
	c := Counts{Steps: len(in.Steps)}
	fallback := 0
	for _, s := range in.Steps {
		if s.Actor == ActorHuman || s.HumanChecked() {
			c.HumanGates++
		}
		c.Artifacts += len(s.Out)
		if s.Verify != nil && (s.Verify.Kind == VerifyManual || s.Verify.Kind == VerifyNone) {
			fallback++
		}
	}
	if n := len(in.Steps); n > 0 {
		c.HumanFallbackRate = float64(fallback) / float64(n)
	}
	return c
}

// ---------------------------------------------------------------------------
// Small helpers.
// ---------------------------------------------------------------------------

func blank(s string) bool {
	for _, r := range s {
		if r != ' ' && r != '\t' && r != '\n' && r != '\r' {
			return false
		}
	}
	return true
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

func joinList(list []string) string {
	out := ""
	for i, s := range list {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}
