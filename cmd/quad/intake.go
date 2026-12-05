package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/stevedsun/quadriga/core/spec/intake"
)

// cmdIntake dispatches the intake command group (F-02 section 4.1):
//
//	quad intake init                   generate an annotated skeleton
//	quad intake validate               three validation levels, current level
//	quad intake show [--tree]          steps, artifacts, dependencies
//	quad intake diff <a> <b>           compare two intake versions
//
// The global --file flag addresses the intake file; for intake commands it
// defaults to intake.yaml instead of quadriga.yaml.
func cmdIntake(g globals, args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "quad intake: expected one of init, validate, show, diff")
		return exitUsage
	}
	sub, rest := args[0], args[1:]
	flags, positional := parseCommandFlags(rest, map[string]bool{"tree": true})

	file := g.file
	if !g.fileSet {
		file = intake.DefaultFileName
	}
	useColor := !g.noColor && isTerminal(os.Stdout)

	switch sub {
	case "init":
		return intakeInit(file, g.json)
	case "validate":
		return intakeValidate(file, g.json, useColor)
	case "show":
		return intakeShow(file, g.json, useColor, flags["tree"])
	case "diff":
		return intakeDiff(positional, g.json, useColor)
	}
	fmt.Fprintf(os.Stderr, "quad intake: unknown subcommand %q\n", sub)
	return exitUsage
}

// loadIntake reads and validates an intake file, printing the report when the
// file is invalid. ok is false when the intake is invalid: the caller exits
// with exitSpecInvalid, or with the returned code when even the JSON report
// could not be written.
func loadIntake(path string, jsonOut, useColor bool) (*intake.Document, *intake.Report, int, bool) {
	doc, issues := intake.Load(path)
	rep := intake.Validate(doc, issues)
	if !rep.Valid {
		return nil, rep, printIntakeReport(rep, jsonOut, useColor), false
	}
	return doc, rep, exitSuccess, true
}

// ---------------------------------------------------------------------------
// quad intake init
// ---------------------------------------------------------------------------

func intakeInit(file string, jsonOut bool) int {
	if err := intake.WriteSkeleton(file, "my-process"); err != nil {
		fmt.Fprintf(os.Stderr, "quad intake init: %v\n", err)
		return exitUsage
	}
	if jsonOut {
		return emitIntakeJSON(map[string]any{"wrote": file, "level": string(intake.LevelDraft)})
	}
	fmt.Printf("wrote %s (placeholders only — no fictional business content)\n", file)
	fmt.Printf("next: quad intake validate --file %s\n", file)
	return exitSuccess
}

// ---------------------------------------------------------------------------
// quad intake validate
// ---------------------------------------------------------------------------

func intakeValidate(file string, jsonOut, useColor bool) int {
	doc, issues := intake.Load(file)
	rep := intake.Validate(doc, issues)
	if code := printIntakeReport(rep, jsonOut, useColor); code != exitSuccess {
		return code
	}
	if !rep.Valid {
		return exitSpecInvalid
	}
	return exitSuccess
}

// printIntakeReport renders a validation report in the documented shape:
//
//	level: analyzable
//	blockers for plannable:
//	  - steps[3].context_cost: missing (needed for window split estimate)
func printIntakeReport(rep *intake.Report, jsonOut, useColor bool) int {
	if jsonOut {
		return emitIntakeJSON(rep)
	}
	ui := uiFor(useColor)
	fmt.Printf("%s  %s\n", rep.Path, ui.dim(shortDigest(rep.Digest)))

	if rep.Level == intake.LevelInvalid {
		fmt.Printf("level: %s\n", ui.red(string(intake.LevelInvalid)))
		fmt.Println("errors:")
		for _, e := range rep.Errors {
			fmt.Printf("  - %s\n", ui.red(e.String()))
			if e.Suggestion != "" {
				fmt.Printf("      %s %s\n", ui.dim("→"), e.Suggestion)
			}
		}
		return exitSuccess
	}

	fmt.Printf("level: %s\n", ui.level(rep.Level))
	if rep.NextLevel != "" && len(rep.Blockers) > 0 {
		fmt.Printf("blockers for %s:\n", rep.NextLevel)
		for _, b := range rep.Blockers {
			fmt.Printf("  - %s\n", b.String())
			if b.Suggestion != "" {
				fmt.Printf("      %s %s\n", ui.dim("→"), b.Suggestion)
			}
		}
	} else if rep.Level == intake.LevelPlannable {
		fmt.Printf("%s\n", ui.green("plannable — ready for spec generation (F-04)"))
	}
	if len(rep.Warnings) > 0 {
		fmt.Println("warnings:")
		for _, w := range rep.Warnings {
			fmt.Printf("  - %s\n", ui.yellow(w.String()))
			if w.Suggestion != "" {
				fmt.Printf("      %s %s\n", ui.dim("→"), w.Suggestion)
			}
		}
	}
	return exitSuccess
}

// ---------------------------------------------------------------------------
// quad intake show [--tree]
// ---------------------------------------------------------------------------

func intakeShow(file string, jsonOut, useColor, tree bool) int {
	doc, rep, code, ok := loadIntake(file, jsonOut, useColor)
	if !ok {
		if code != exitSuccess {
			// Even the report could not be written (a closed pipe).
			return code
		}
		return exitSpecInvalid
	}
	if jsonOut {
		return emitIntakeJSON(buildShowView(doc, rep, tree))
	}
	renderShow(doc, rep, useColor, tree)
	return exitSuccess
}

// showView is the stable JSON shape of the show output.
type showView struct {
	Intake struct {
		Name    string `json:"name"`
		Owner   string `json:"owner,omitempty"`
		Version *int   `json:"version,omitempty"`
	} `json:"intake"`
	File   string        `json:"file"`
	Digest string        `json:"intake_digest"`
	Level  intake.Level  `json:"level"`
	Counts intake.Counts `json:"counts"`
	Inputs []string      `json:"inputs,omitempty"`
	Steps  []showStep    `json:"steps"`
	Edges  []string      `json:"edges,omitempty"`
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

func buildShowView(d *intake.Document, rep *intake.Report, tree bool) *showView {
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
		row.Destination, _ = intake.ActorDestination(s.Actor)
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
		row.Needs = intake.Needs(d.Intake, s.ID)
		v.Steps = append(v.Steps, row)
	}
	if tree {
		for _, e := range intake.Edges(d.Intake) {
			v.Edges = append(v.Edges, e.String())
		}
	}
	return v
}

func renderShow(d *intake.Document, rep *intake.Report, useColor, tree bool) {
	ui := uiFor(useColor)
	in := d.Intake
	header := "intake: " + in.Metadata.Name
	if in.Metadata.Version != nil {
		header += fmt.Sprintf(" v%d", *in.Metadata.Version)
	}
	if in.Metadata.Owner != "" {
		header += " · owner: " + in.Metadata.Owner
	}
	fmt.Println(header)
	fmt.Printf("file: %s · %s\n", d.Path, ui.dim(shortDigest(d.Digest)))
	fmt.Printf("level: %s · steps: %d · human gates: %d · artifacts: %d\n",
		ui.level(rep.Level), rep.Counts.Steps, rep.Counts.HumanGates, rep.Counts.Artifacts)
	fmt.Println()

	// Steps table.
	var rows [][]string
	for _, s := range in.Steps {
		verify := "-"
		if s.Verify != nil {
			verify = s.Verify.Kind
		}
		human := "-"
		if s.Actor == intake.ActorHuman || s.HumanChecked() {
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
		var consumers []string
		for _, e := range intake.Edges(in) {
			if e.FromGlobal() && e.Artifact == g.Name {
				consumers = append(consumers, e.To)
			}
		}
		typ := g.Type
		if g.Format != "" {
			typ += "/" + g.Format
		}
		arows = append(arows, []string{g.Name, typ, "(input)", dashIfEmpty(consumers)})
	}
	for _, s := range in.Steps {
		for _, o := range s.Out {
			typ := o.Type
			if o.Format != "" {
				typ += "/" + o.Format
			}
			cons := "-"
			if consumers := intake.Consumers(in, s.ID, o.Name); len(consumers) > 0 {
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
		for _, e := range intake.Edges(in) {
			fmt.Printf("  %s\n", e)
		}
	}
}

func joinNames(decls []intake.ArtifactDecl) string {
	names := make([]string, len(decls))
	for i, a := range decls {
		names[i] = a.Name
	}
	return strings.Join(names, ",")
}

func dashIfEmpty(list []string) string {
	if len(list) == 0 {
		return "-"
	}
	return strings.Join(list, ",")
}

// ---------------------------------------------------------------------------
// quad intake diff <a> <b>
// ---------------------------------------------------------------------------

func intakeDiff(args []string, jsonOut, useColor bool) int {
	if len(args) != 2 {
		fmt.Fprintln(os.Stderr, "quad intake diff: expected two file paths")
		return exitUsage
	}
	// A diff compares two explicit files; each side must load and validate
	// like `quad intake validate` does.
	side := func(path string) (*intake.Document, *intake.Report, int, bool) {
		doc, issues := intake.Load(path)
		rep := intake.Validate(doc, issues)
		if !rep.Valid {
			return nil, rep, printIntakeReport(rep, jsonOut, useColor), false
		}
		return doc, rep, exitSuccess, true
	}
	docA, repA, code, ok := side(args[0])
	if !ok {
		if code != exitSuccess {
			return code
		}
		return exitSpecInvalid
	}
	docB, repB, code, ok := side(args[1])
	if !ok {
		if code != exitSuccess {
			return code
		}
		return exitSpecInvalid
	}
	res := intake.Diff(docA, docB, repA.Level, repB.Level)
	if jsonOut {
		return emitIntakeJSON(res)
	}
	renderDiff(res, args, useColor)
	return exitSuccess
}

func renderDiff(res *intake.DiffResult, args []string, useColor bool) {
	ui := uiFor(useColor)
	if res.Empty() {
		fmt.Printf("no structural changes between %s and %s\n", args[0], args[1])
		return
	}

	if len(res.StepsAdded) > 0 || len(res.StepsRemoved) > 0 {
		fmt.Println("steps:")
		for _, s := range res.StepsAdded {
			fmt.Printf("  %s %s  %s\n", ui.green("+"), s.ID, s.Title)
		}
		for _, s := range res.StepsRemoved {
			fmt.Printf("  %s %s  %s\n", ui.red("-"), s.ID, s.Title)
		}
	}
	if len(res.ArtifactsAdded) > 0 || len(res.ArtifactsRemoved) > 0 {
		fmt.Println("artifacts:")
		for _, a := range res.ArtifactsAdded {
			fmt.Printf("  %s %s.%s\n", ui.green("+"), a.Step, a.Name)
		}
		for _, a := range res.ArtifactsRemoved {
			fmt.Printf("  %s %s.%s\n", ui.red("-"), a.Step, a.Name)
		}
	}
	if len(res.Changes) > 0 {
		fmt.Println("changed:")
		for _, c := range res.Changes {
			line := fmt.Sprintf("  ~ %s: %s -> %s", c.Path, c.Before, c.After)
			if c.Comment != "" {
				line += "  " + ui.yellow("["+c.Comment+"]")
			}
			fmt.Println(line)
		}
	}
	if res.LevelA != res.LevelB {
		fmt.Printf("level: %s -> %s\n", ui.level(res.LevelA), ui.level(res.LevelB))
	} else {
		fmt.Printf("level: %s (unchanged)\n", ui.level(res.LevelB))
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

// emitIntakeJSON writes one JSON object and returns the exit code: a write
// failure (a closed pipe) must not be reported as success.
func emitIntakeJSON(v any) int {
	if err := encodeJSON(os.Stdout, v); err != nil {
		fmt.Fprintf(os.Stderr, "quad: cannot write JSON output: %v\n", err)
		return exitUsage
	}
	return exitSuccess
}

func shortDigest(digest string) string {
	if len(digest) > 20 {
		return digest[:20] + "…"
	}
	return digest
}

// ui carries the color decision for one rendering pass.
type ui struct{ color bool }

func uiFor(color bool) ui { return ui{color: color} }

const (
	ansiRed    = "\033[31m"
	ansiGreen  = "\033[32m"
	ansiYellow = "\033[33m"
	ansiCyan   = "\033[36m"
	ansiDim    = "\033[2m"
	ansiReset  = "\033[0m"
)

func (u ui) wrap(code, s string) string {
	if !u.color {
		return s
	}
	return code + s + ansiReset
}

func (u ui) red(s string) string    { return u.wrap(ansiRed, s) }
func (u ui) green(s string) string  { return u.wrap(ansiGreen, s) }
func (u ui) yellow(s string) string { return u.wrap(ansiYellow, s) }
func (u ui) dim(s string) string    { return u.wrap(ansiDim, s) }

func (u ui) level(l intake.Level) string {
	switch l {
	case intake.LevelInvalid:
		return u.red(string(l))
	case intake.LevelDraft:
		return u.wrap(ansiYellow, string(l))
	case intake.LevelAnalyzable:
		return u.wrap(ansiCyan, string(l))
	case intake.LevelPlannable:
		return u.green(string(l))
	}
	return string(l)
}
