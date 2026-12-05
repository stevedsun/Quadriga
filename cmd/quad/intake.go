package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"quadriga/core/spec"
)

// intakeOptions carries the global flags for the intake command group.
type intakeOptions struct {
	file    *string
	json    *bool
	noColor *bool
	tree    *bool
}

// runIntake dispatches the intake command group: init, validate, show, diff
// (F-02 section 4.1). Flags are accepted on either side of the subcommand,
// so both `quad intake validate --file x.yaml` and `quad intake --file x.yaml
// validate` work.
func runIntake(args []string) int {
	subs := []string{"init", "validate", "show", "diff"}
	var sub string
	var rest []string
	for i, a := range args {
		if containsArg(subs, a) && !strings.HasPrefix(a, "-") {
			sub = a
			rest = make([]string, 0, len(args)-1)
			rest = append(rest, args[:i]...)
			rest = append(rest, args[i+1:]...)
			break
		}
	}
	if sub == "" {
		fmt.Fprintln(os.Stderr, "quad intake: expected one of init, validate, show, diff")
		usage()
		return exitUsage
	}

	fs := flag.NewFlagSet("quad intake "+sub, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	opts := intakeOptions{
		file:    fs.String("file", spec.DefaultFileName, "intake file path"),
		json:    fs.Bool("json", false, "machine-readable output for CI"),
		noColor: fs.Bool("no-color", false, "disable colored output"),
		tree:    fs.Bool("tree", false, "include the dependency tree"),
	}
	if err := fs.Parse(rest); err != nil {
		return exitUsage
	}

	colorEnabled = !*opts.noColor && os.Getenv("NO_COLOR") == "" && isTerminal(os.Stdout)

	switch sub {
	case "init":
		return intakeInit(opts)
	case "validate":
		return intakeValidate(opts)
	case "show":
		return intakeShow(opts)
	case "diff":
		return intakeDiff(opts, fs.Args())
	}
	return exitUsage // unreachable
}

func containsArg(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// loadValid loads and validates a file, printing errors when the file is
// invalid. ok is false when the caller must stop with exitInvalid.
func loadValid(path string, opts intakeOptions, quiet bool) (*spec.Document, *spec.Report, bool) {
	doc, issues := spec.Load(path)
	rep := spec.Validate(doc, issues)
	if !rep.Valid {
		if !quiet {
			printReport(rep, opts)
		}
		return nil, rep, false
	}
	return doc, rep, true
}

// ---------------------------------------------------------------------------
// quad intake init
// ---------------------------------------------------------------------------

func intakeInit(opts intakeOptions) int {
	if err := spec.WriteSkeleton(*opts.file, "my-process"); err != nil {
		fmt.Fprintf(os.Stderr, "quad intake init: %v\n", err)
		return exitInvalid
	}
	if *opts.json {
		emitJSON(map[string]any{"wrote": *opts.file, "level": string(spec.LevelDraft)})
		return exitOK
	}
	fmt.Printf("wrote %s (placeholders only — no fictional business content)\n", *opts.file)
	fmt.Printf("next: fill in the steps, then run %s\n",
		colorize(ansiCyan, "quad intake validate --file "+*opts.file))
	return exitOK
}

// ---------------------------------------------------------------------------
// quad intake validate
// ---------------------------------------------------------------------------

func intakeValidate(opts intakeOptions) int {
	doc, issues := spec.Load(*opts.file)
	rep := spec.Validate(doc, issues)
	if *opts.json {
		emitJSON(rep)
	} else {
		printReport(rep, opts)
	}
	if !rep.Valid {
		return exitInvalid
	}
	return exitOK
}

// printReport renders a validation report in the documented shape:
//
//	level: analyzable
//	blockers for plannable:
//	  - steps[3].context_cost: missing (needed for window split estimate)
func printReport(rep *spec.Report, opts intakeOptions) {
	digest := rep.Digest
	if len(digest) > 20 {
		digest = digest[:20] + "…"
	}
	fmt.Printf("%s  %s\n", rep.Path, colorize(ansiDim, digest))

	switch rep.Level {
	case spec.LevelInvalid:
		fmt.Printf("level: %s\n", colorize(ansiRed, string(spec.LevelInvalid)))
	default:
		fmt.Printf("level: %s\n", colorLevel(rep.Level))
	}

	if rep.Level == spec.LevelInvalid {
		fmt.Println("errors:")
		for _, e := range rep.Errors {
			fmt.Printf("  - %s\n", colorize(ansiRed, e.String()))
			if e.Suggestion != "" {
				fmt.Printf("      %s %s\n", colorize(ansiDim, "→"), e.Suggestion)
			}
		}
		return
	}

	if rep.NextLevel != "" && len(rep.Blockers) > 0 {
		fmt.Printf("blockers for %s:\n", rep.NextLevel)
		for _, b := range rep.Blockers {
			fmt.Printf("  - %s\n", b.String())
			if b.Suggestion != "" {
				fmt.Printf("      %s %s\n", colorize(ansiDim, "→"), b.Suggestion)
			}
		}
	} else if rep.Level == spec.LevelPlannable {
		fmt.Printf("%s\n", colorize(ansiGreen, "plannable — ready for spec generation (F-04)"))
	}

	if len(rep.Warnings) > 0 {
		fmt.Println("warnings:")
		for _, w := range rep.Warnings {
			fmt.Printf("  - %s\n", colorize(ansiYellow, w.String()))
			if w.Suggestion != "" {
				fmt.Printf("      %s %s\n", colorize(ansiDim, "→"), w.Suggestion)
			}
		}
	}
}

// ---------------------------------------------------------------------------
// quad intake show [--tree]
// ---------------------------------------------------------------------------

func intakeShow(opts intakeOptions) int {
	doc, rep, ok := loadValid(*opts.file, opts, false)
	if !ok {
		return exitInvalid
	}
	if *opts.json {
		emitJSON(buildShowView(doc, rep, *opts.tree))
		return exitOK
	}
	renderShow(doc, rep, *opts.tree)
	return exitOK
}

// showView is the stable JSON shape of the show output.
type showView struct {
	Intake struct {
		Name    string `json:"name"`
		Owner   string `json:"owner,omitempty"`
		Version *int   `json:"version,omitempty"`
	} `json:"intake"`
	File   string      `json:"file"`
	Digest string      `json:"intake_digest"`
	Level  spec.Level  `json:"level"`
	Counts spec.Counts `json:"counts"`
	Inputs []string    `json:"inputs,omitempty"`
	Steps  []showStep  `json:"steps"`
	Edges  []string    `json:"edges,omitempty"`
}

type showStep struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Actor       string   `json:"actor"`
	Destination string   `json:"destination"`
	Verify      string   `json:"verify,omitempty"`
	HumanCheck  bool     `json:"human_check"`
	In          []string `json:"in,omitempty"`
	Out         []string `json:"out,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	Needs       []string `json:"needs,omitempty"`
}

func buildShowView(d *spec.Document, rep *spec.Report, tree bool) *showView {
	v := &showView{}
	v.Intake.Name = d.Intake.Metadata.Name
	v.Intake.Owner = d.Intake.Metadata.Owner
	v.Intake.Version = d.Intake.Metadata.Version
	v.File = d.Path
	v.Digest = d.Digest
	v.Level = rep.Level
	v.Counts = rep.Counts
	for _, g := range d.Intake.Inputs {
		v.Inputs = append(v.Inputs, g.Name)
	}
	for _, s := range d.Intake.Steps {
		row := showStep{ID: s.ID, Title: s.Title, Actor: s.Actor, HumanCheck: s.HumanChecked()}
		row.Destination, _ = spec.ActorDestination(s.Actor)
		if s.Verify != nil {
			row.Verify = s.Verify.Kind
		}
		for _, t := range s.In {
			row.In = append(row.In, t.Name)
		}
		for _, o := range s.Out {
			row.Out = append(row.Out, o.Name)
		}
		row.Permissions = s.Permissions
		row.Needs = spec.Needs(d.Intake, s.ID)
		v.Steps = append(v.Steps, row)
	}
	if tree {
		for _, e := range spec.Edges(d.Intake) {
			v.Edges = append(v.Edges, e.String())
		}
	}
	return v
}

func renderShow(d *spec.Document, rep *spec.Report, tree bool) {
	in := d.Intake
	header := "intake: " + in.Metadata.Name
	if in.Metadata.Version != nil {
		header += fmt.Sprintf(" v%d", *in.Metadata.Version)
	}
	if in.Metadata.Owner != "" {
		header += " · owner: " + in.Metadata.Owner
	}
	fmt.Println(header)
	digest := d.Digest
	if len(digest) > 20 {
		digest = digest[:20] + "…"
	}
	fmt.Printf("file: %s · %s\n", d.Path, colorize(ansiDim, digest))
	fmt.Printf("level: %s · steps: %d · human gates: %d · artifacts: %d\n",
		colorLevel(rep.Level), rep.Counts.Steps, rep.Counts.HumanGates, rep.Counts.Artifacts)
	fmt.Println()

	// Steps table.
	var rows [][]string
	for _, s := range in.Steps {
		verify := "-"
		if s.Verify != nil {
			verify = s.Verify.Kind
		}
		human := "-"
		if s.Actor == spec.ActorHuman || s.HumanChecked() {
			human = "yes"
		}
		rows = append(rows, []string{
			s.ID, s.Title, s.Actor, verify, human,
			joinNames(s.In), joinNames(s.Out), strings.Join(s.Permissions, ","),
		})
	}
	fmt.Println(renderTable(
		[]string{"ID", "TITLE", "ACTOR", "VERIFY", "HUMAN", "IN", "OUT", "PERMS"}, rows))

	// Artifacts table.
	var arows [][]string
	for _, g := range in.Inputs {
		consumers := make([]string, 0)
		for _, e := range spec.Edges(in) {
			if e.FromGlobal() && e.Artifact == g.Name {
				consumers = append(consumers, e.To)
			}
		}
		typ := g.Type
		if g.Format != "" {
			typ += "/" + g.Format
		}
		arows = append(arows, []string{g.Name, typ, "(input)", joinSorted(consumers)})
	}
	for _, s := range in.Steps {
		for _, o := range s.Out {
			typ := o.Type
			if o.Format != "" {
				typ += "/" + o.Format
			}
			consumers := spec.Consumers(in, s.ID, o.Name)
			cons := "-"
			if len(consumers) > 0 {
				cons = strings.Join(consumers, ",")
			}
			arows = append(arows, []string{o.Name, typ, s.ID, cons})
		}
	}
	fmt.Println()
	fmt.Println(renderTable([]string{"ARTIFACT", "TYPE", "PRODUCER", "CONSUMERS"}, arows))

	if tree {
		fmt.Println()
		fmt.Println("tree:")
		for _, e := range spec.Edges(in) {
			fmt.Printf("  %s\n", e)
		}
	}
}

func joinNames(decls []spec.ArtifactDecl) string {
	names := make([]string, len(decls))
	for i, a := range decls {
		names[i] = a.Name
	}
	return strings.Join(names, ",")
}

func joinSorted(ids []string) string {
	if len(ids) == 0 {
		return "-"
	}
	return strings.Join(ids, ",")
}

// ---------------------------------------------------------------------------
// quad intake diff <a> <b>
// ---------------------------------------------------------------------------

func intakeDiff(opts intakeOptions, args []string) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "quad intake diff: expected two file paths")
		return exitUsage
	}
	docs := make([]*spec.Document, 2)
	reps := make([]*spec.Report, 2)
	for i, p := range args {
		d, r, ok := loadValid(p, opts, false)
		if !ok {
			return exitInvalid
		}
		docs[i], reps[i] = d, r
	}
	res := spec.Diff(docs[0], docs[1], reps[0].Level, reps[1].Level)
	if *opts.json {
		emitJSON(res)
		return exitOK
	}
	renderDiff(res, args)
	return exitOK
}

func renderDiff(res *spec.DiffResult, args []string) {
	if res.Empty() {
		fmt.Printf("no structural changes between %s and %s\n", args[0], args[1])
		return
	}

	if len(res.StepsAdded) > 0 || len(res.StepsRemoved) > 0 {
		fmt.Println("steps:")
		for _, s := range res.StepsAdded {
			fmt.Printf("  %s %s  %s\n", colorize(ansiGreen, "+"), s.ID, s.Title)
		}
		for _, s := range res.StepsRemoved {
			fmt.Printf("  %s %s  %s\n", colorize(ansiRed, "-"), s.ID, s.Title)
		}
	}
	if len(res.ArtifactsAdded) > 0 || len(res.ArtifactsRemoved) > 0 {
		fmt.Println("artifacts:")
		for _, a := range res.ArtifactsAdded {
			fmt.Printf("  %s %s.%s\n", colorize(ansiGreen, "+"), a.Step, a.Name)
		}
		for _, a := range res.ArtifactsRemoved {
			fmt.Printf("  %s %s.%s\n", colorize(ansiRed, "-"), a.Step, a.Name)
		}
	}
	if len(res.Changes) > 0 {
		fmt.Println("changed:")
		for _, c := range res.Changes {
			line := fmt.Sprintf("  ~ %s: %s -> %s", c.Path, c.Before, c.After)
			if c.Comment != "" {
				line += "  " + colorize(ansiYellow, "["+c.Comment+"]")
			}
			fmt.Println(line)
		}
	}
	if res.LevelA != res.LevelB {
		fmt.Printf("level: %s -> %s\n", colorLevel(res.LevelA), colorLevel(res.LevelB))
	} else {
		fmt.Printf("level: %s (unchanged)\n", colorLevel(res.LevelB))
	}
}

// ---------------------------------------------------------------------------
// Rendering helpers.
// ---------------------------------------------------------------------------

// renderTable pads rows into aligned columns. Column order is stable, so the
// output reads well in a terminal and diffs cleanly in review.
func renderTable(headers []string, rows [][]string) string {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = len(h)
	}
	for _, r := range rows {
		for i, c := range r {
			if i < len(widths) && len(c) > widths[i] {
				widths[i] = len(c)
			}
		}
	}
	var b strings.Builder
	writeRow := func(cells []string) {
		for i, c := range cells {
			if i > 0 {
				b.WriteString("  ")
			}
			b.WriteString(c)
			if i < len(widths) {
				b.WriteString(strings.Repeat(" ", widths[i]-len(c)))
			}
		}
		b.WriteString("\n")
	}
	writeRow(headers)
	for i := range headers {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(strings.Repeat("-", widths[i]))
	}
	b.WriteString("\n")
	for _, r := range rows {
		writeRow(r)
	}
	return b.String()
}

func emitJSON(v any) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

// ANSI color support. Colors are off by default when stdout is not a
// terminal, when NO_COLOR is set, or when --no-color is passed.
var colorEnabled bool

const (
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
	ansiDim    = "\033[2m"
	ansiReset  = "\033[0m"
)

func colorize(code, s string) string {
	if !colorEnabled {
		return s
	}
	return code + s + ansiReset
}

func colorLevel(l spec.Level) string {
	switch l {
	case spec.LevelInvalid:
		return colorize(ansiRed, string(l))
	case spec.LevelDraft:
		return colorize(ansiYellow, string(l))
	case spec.LevelAnalyzable:
		return colorize(ansiCyan, string(l))
	case spec.LevelPlannable:
		return colorize(ansiGreen, string(l))
	}
	return string(l)
}

// isTerminal reports whether f is attached to a character device.
func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}
