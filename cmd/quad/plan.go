package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/stevedsun/quadriga/core/spec"
	"github.com/stevedsun/quadriga/core/spec/analysis"
	"github.com/stevedsun/quadriga/core/spec/intake"
	"github.com/stevedsun/quadriga/core/spec/planning"
)

// cmdPlan implements `quad plan` (F-04): synthesize a spec from a process.
//
//	quad plan [--file <intake.yaml>] [--out <dir>] [--suggestions <file>]
//	         [--overrides <file>] [--force] [--overwrite] [--json]
//
// Stage ② has no built-in model (a global non-goal): a completion arrives
// as constrained JSON through --suggestions, produced by any model the user
// chooses. The constraint layer decides what survives. The plan is written
// only after the deterministic re-check passes — a spec that fails
// `quad validate --strict` never reaches the disk.
//
// Exit codes: 1 for every content refusal (the intake below plannable, an
// override the constraints reject, a re-check failure), 64 for command-line
// and file problems.
func cmdPlan(g globals, args []string) int {
	pf, rest, err := parsePlanFlags(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
		return exitUsage
	}
	if len(rest) > 0 {
		fmt.Fprintf(os.Stderr, "quad plan: unexpected argument %q\n", rest[0])
		return exitUsage
	}

	file := g.file
	if !g.fileSet {
		file = intake.DefaultFileName
	}
	useColor := !g.noColor && isTerminal(os.Stdout)

	doc, rep, code, ok := loadIntake(file, g.json, useColor)
	if !ok {
		if code != exitSuccess {
			return code
		}
		return exitSpecInvalid
	}

	// The planner needs the budget and critical-path inputs: the plannable
	// level, not just analyzable. Below it, the skeleton would guess, and
	// the estimate floor would be fiction.
	if rep.Level != intake.LevelPlannable {
		printIntakeReport(rep, g.json, useColor)
		if g.json {
			fmt.Fprintf(os.Stderr, "quad plan: requires level plannable, got %q\n", rep.Level)
		} else {
			fmt.Fprintf(os.Stderr, "quad plan: requires level plannable; fill the context_cost and duration blockers above first\n")
		}
		return exitSpecInvalid
	}

	// The F-03 report is recomputed, not read back: the analyzer is a pure
	// function, so analysis.json in the output directory is exactly what
	// this intake produces, and the verdict always matches the digest.
	res := analysis.Analyze(doc)

	plan, err := planning.Skeleton(doc, res)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
		return exitSpecInvalid
	}

	if pf.suggestions != "" {
		s, err := readSuggestions(pf.suggestions)
		if err != nil {
			fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
			return exitUsage
		}
		planning.ApplySuggestions(plan, s)
	}
	if pf.overrides != "" {
		o, err := readOverrides(pf.overrides)
		if err != nil {
			fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
			return exitUsage
		}
		if err := planning.ApplyOverrides(plan, o, pf.force); err != nil {
			fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
			return exitSpecInvalid
		}
	}

	// The deterministic re-check: F-01 validation with warnings promoted.
	// A plan that fails here is a bug or a broken override, never an
	// output.
	diags := planning.Check(plan)
	if spec.HasErrors(diags) {
		if g.json {
			return writeJSON(os.Stderr, g, diags, false)
		}
		writeHuman(os.Stderr, g, diags)
		fmt.Fprintf(os.Stderr, "quad plan: refusing to write a spec that fails --strict; fix the intake or the overrides\n")
		return exitSpecInvalid
	}

	src, err := planning.Render(plan)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
		return exitUsage
	}

	// One directory, easy to diff and review (F-04 4.5).
	outDir := pf.out
	if outDir == "" {
		outDir = "plan"
	}
	names := []string{"workflow.yaml", "rationale.md", "analysis.json", "plan.json"}
	if !pf.overwrite {
		var existing []string
		for _, name := range names {
			if _, err := os.Stat(filepath.Join(outDir, name)); err == nil {
				existing = append(existing, name)
			}
		}
		if len(existing) > 0 {
			fmt.Fprintf(os.Stderr, "quad plan: %s already exist in %s; plan history is never overwritten silently (use --overwrite or --out <new-dir>)\n",
				strings.Join(existing, ", "), outDir)
			return exitUsage
		}
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: cannot create %s: %v\n", outDir, err)
		return exitUsage
	}

	planJSON, err := json.MarshalIndent(plan, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: %v\n", err)
		return exitUsage
	}
	writes := []struct {
		name string
		data []byte
	}{
		{"workflow.yaml", src},
		{"rationale.md", []byte(planning.Rationale(plan))},
	}
	for _, w := range writes {
		if err := os.WriteFile(filepath.Join(outDir, w.name), w.data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "quad plan: cannot write %s: %v\n", slashPath(filepath.Join(outDir, w.name)), err)
			return exitUsage
		}
	}
	analysisPath := filepath.Join(outDir, "analysis.json")
	if err := writeAnalysisJSON(analysisPath, res); err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: cannot write %s: %v\n", analysisPath, err)
		return exitUsage
	}
	if err := os.WriteFile(filepath.Join(outDir, "plan.json"), append(planJSON, '\n'), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "quad plan: cannot write plan.json: %v\n", err)
		return exitUsage
	}

	if g.json {
		return emitIntakeJSON(plan)
	}
	renderPlan(plan, res, useColor, outDir, names)
	return exitSuccess
}

// renderPlan prints the human summary: the plan, the F-03 process review (so
// a process problem shows up before a spec does), every warning, and where
// everything landed.
func renderPlan(p *planning.Plan, res *analysis.Report, useColor bool, outDir string, names []string) {
	ui := uiFor(useColor)

	fmt.Printf("intake level: plannable · weights %s · verdict %s\n", ui.dim(res.WeightVersion), ui.verdict(res.Verdict))

	edges := 0
	for _, n := range p.Nodes {
		for _, r := range n.In {
			if r.Kind == "node" {
				edges++
			}
		}
	}
	fmt.Printf("plan: %d nodes, %d edges, %d human gates\n", len(p.Nodes), edges, len(p.HumanGates))
	for _, n := range p.Nodes {
		line := fmt.Sprintf("  %-20s ← %s", n.ID, strings.Join(n.Steps, " "))
		if n.Backend != "" {
			line += fmt.Sprintf("  (adapter %s)", n.Backend)
		} else {
			line += "  (adapter placeholder: override it or let a completion suggest one)"
		}
		fmt.Println(line)
	}
	for _, gate := range p.HumanGates {
		fmt.Printf("  human gate %-11s %s\n", gate.Step, gate.Title)
	}

	fmt.Printf("budget estimate (floor): %d nodes · %d tokens", p.BudgetEstimate.Nodes, p.BudgetEstimate.Tokens)
	if p.BudgetEstimate.Wall != "" {
		fmt.Printf(" · wall %s", p.BudgetEstimate.Wall)
	}
	if p.BudgetEstimate.ToolCalls > 0 {
		fmt.Printf(" · %d tool calls", p.BudgetEstimate.ToolCalls)
	}
	fmt.Println("  (an estimate, never a promise)")

	// The F-03 process review travels with the plan (F-04 failure mode
	// "the model cements a process error"): a redundant step is visible
	// before it becomes a node.
	fmt.Println("review:")
	fmt.Printf("  redundant steps: %s\n", reviewList(res.Review.RedundantSteps))
	fmt.Printf("  missing acceptance: %s\n", missingStr(res.Review.MissingAcceptance))
	if len(res.Review.WorkForHuman) > 0 {
		fmt.Println("  work for a human:")
		for _, w := range res.Review.WorkForHuman {
			fmt.Printf("    - %s: %s\n", w.Step, w.Reason)
		}
	}

	if len(p.Events) > 0 {
		fmt.Printf("suggestion decisions: %d (every rejection is in plan.json)\n", len(p.Events))
		for _, e := range p.Events {
			if e.Type == planning.EventRejected {
				fmt.Printf("  %s %s: %s\n", ui.yellow(e.Type), e.Target, e.Detail)
			}
		}
	}
	if len(p.Audit) > 0 {
		fmt.Printf("audit: %d forced decision(s)\n", len(p.Audit))
		for _, e := range p.Audit {
			fmt.Printf("  %s %s: %s\n", ui.red(e.Type), e.Target, e.Detail)
		}
	}
	for _, w := range p.Warnings {
		fmt.Printf("%s %s: %s\n", ui.yellow("warning"), w.Code, w.Message)
	}

	// Printed paths always use '/': the next line is a command the user
	// is meant to run, and the spec path grammar is '/' everywhere (F-01).
	// A platform-native separator would make it unusable on Windows.
	wrote := make([]string, len(names))
	for i, name := range names {
		wrote[i] = slashPath(filepath.Join(outDir, name))
	}
	fmt.Printf("wrote %s\n", ui.dim(strings.Join(wrote, ", ")))
	fmt.Printf("%s\n", ui.dim("next: quad validate --strict --file "+slashPath(filepath.Join(outDir, "workflow.yaml"))))
}

// readSuggestions loads a stage ② completion file. The field set is
// closed, the same rule every other document follows: a model emitting a
// near-miss field name must fail loudly (BUG-24), because a silently
// dropped field is the one error a model author can never see.
func readSuggestions(path string) (*planning.Suggestions, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read suggestions: %v", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var s planning.Suggestions
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("suggestions: %v", err)
	}
	return &s, nil
}

// readOverrides loads an overrides file.
func readOverrides(path string) (*planning.Overrides, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read overrides: %v", err)
	}
	return planning.ParseOverrides(data)
}

// planFlags holds the command-specific flags of `quad plan`.
type planFlags struct {
	out         string
	suggestions string
	overrides   string
	force       bool
	overwrite   bool
}

// parsePlanFlags splits value flags (--out, --suggestions, --overrides) from
// boolean flags (--force, --overwrite). Unknown flags are errors, the same
// rule the global parser follows: a typo must fail loudly.
func parsePlanFlags(args []string) (planFlags, []string, error) {
	var pf planFlags
	var rest []string
	valueFlags := map[string]bool{"out": true, "suggestions": true, "overrides": true}
	boolFlags := map[string]bool{"force": true, "overwrite": true}

	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			rest = append(rest, a)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !valueFlags[name] && !boolFlags[name] {
			return pf, nil, fmt.Errorf("unknown flag %s", a)
		}
		if boolFlags[name] {
			if hasValue && value != "true" && value != "false" {
				return pf, nil, fmt.Errorf("--%s takes no value (or =true/=false)", name)
			}
			pf.setBool(name, value != "false")
			continue
		}
		if !hasValue {
			if i+1 >= len(args) {
				return pf, nil, fmt.Errorf("--%s needs a value", name)
			}
			i++
			value = args[i]
		}
		if value == "" {
			return pf, nil, fmt.Errorf("--%s needs a value", name)
		}
		// A flag token is never a value (BUG-26).
		if strings.HasPrefix(value, "--") {
			return pf, nil, fmt.Errorf("--%s needs a value, got the flag %s", name, value)
		}
		pf.setValue(name, value)
	}
	return pf, rest, nil
}

func (pf *planFlags) setBool(name string, v bool) {
	switch name {
	case "force":
		pf.force = v
	case "overwrite":
		pf.overwrite = v
	}
}

func (pf *planFlags) setValue(name, v string) {
	switch name {
	case "out":
		pf.out = v
	case "suggestions":
		pf.suggestions = v
	case "overrides":
		pf.overrides = v
	}
}

// slashPath renders a path for printed output: forward slashes on every
// platform, so a printed command or path works identically in the docs, the
// shell, and a copy-paste.
func slashPath(p string) string {
	return filepath.ToSlash(p)
}
