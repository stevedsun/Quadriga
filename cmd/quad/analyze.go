package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/stevedsun/quadriga/core/spec/analysis"
	"github.com/stevedsun/quadriga/core/spec/intake"
)

// cmdAnalyze implements `quad analyze` (F-03): deterministic boundary
// extraction and suitability scoring on a validated intake.
//
//	quad analyze [--explain-score] [--file <intake.yaml>] [--json]
//
// The verdict is written to analysis.json next to the intake file, so a
// verdict always traces back to the exact intake version (F-02 4.8).
// --explain-score prints the evidence behind each dimension; the JSON output
// carries it always.
func cmdAnalyze(g globals, args []string) int {
	flags, rest := parseCommandFlags(args, map[string]bool{"explain-score": true})
	if len(rest) > 0 {
		fmt.Fprintf(os.Stderr, "quad analyze: unexpected argument %q\n", rest[0])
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
			// Even the report could not be written (a closed pipe).
			return code
		}
		return exitSpecInvalid
	}

	// F-03 4.1: the analyzer requires at least analyzable. Below that it
	// refuses to run and does not infer; a forced score without acceptance
	// criteria is more dangerous than no score.
	if rep.Level != intake.LevelAnalyzable && rep.Level != intake.LevelPlannable {
		printIntakeReport(rep, g.json, useColor)
		if g.json {
			fmt.Fprintf(os.Stderr, "quad analyze: requires level analyzable, got %q\n", rep.Level)
		} else {
			fmt.Fprintf(os.Stderr, "quad analyze: requires level analyzable; fill the blockers above first\n")
		}
		return exitSpecInvalid
	}

	res := analysis.Analyze(doc)

	// Traceability (F-02 4.8): the verdict lands in analysis.json beside
	// the intake file. Copy the directory and the verdict travels with it.
	analysisPath := filepath.Join(filepath.Dir(file), "analysis.json")
	if err := writeAnalysisJSON(analysisPath, res); err != nil {
		fmt.Fprintf(os.Stderr, "quad analyze: cannot write %s: %v\n", analysisPath, err)
		return exitUsage
	}

	if g.json {
		return emitIntakeJSON(res)
	}
	renderAnalyze(res, rep.Level, useColor, flags["explain-score"], analysisPath)
	return exitSuccess
}

// writeAnalysisJSON writes the analysis report as one indented JSON object.
func writeAnalysisJSON(path string, res *analysis.Report) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err := enc.Encode(res); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// renderAnalyze prints the human verdict. Every verdict is an answer, not an
// error: the exit code is 0 whatever the verdict says.
func renderAnalyze(res *analysis.Report, level intake.Level, useColor, explain bool, analysisPath string) {
	ui := uiFor(useColor)

	fmt.Printf("intake level: %s · weights %s\n", ui.level(level), ui.dim(res.WeightVersion))
	fmt.Printf("verdict: %s  (score %.1f / %.1f)\n", ui.verdict(res.Verdict), res.Score, res.MaxScore)

	fmt.Println("dimensions:")
	for _, d := range res.Dimensions {
		line := fmt.Sprintf("  %s %-28s %d/2", d.Key, d.Name, d.Score)
		if explain {
			for _, ev := range d.Evidence {
				line += fmt.Sprintf("\n      %s %s", ui.dim("·"), ev)
			}
		}
		fmt.Println(line)
	}

	if len(res.Boundaries) > 0 {
		fmt.Println("boundaries:")
		for _, b := range res.Boundaries {
			line := fmt.Sprintf("  after %s  [%s]", b.After, strings.Join(b.Rules, " "))
			if explain {
				for _, ev := range b.Evidence {
					line += fmt.Sprintf("\n      %s %s", ui.dim("·"), ev)
				}
			}
			fmt.Println(line)
		}
	}

	if len(res.MinimalSplit) > 0 {
		fmt.Println("minimal split:")
		for _, s := range res.MinimalSplit {
			fmt.Printf("  [%s]  %s\n", strings.Join(s.Agents, " | "), s.Note)
		}
	}

	if len(res.Blockers) > 0 {
		fmt.Println("blockers:")
		for _, b := range res.Blockers {
			step := b.Step
			if step == "" {
				step = "(process)"
			}
			fmt.Printf("  - %s: %s\n      %s %s\n", step, b.Issue, ui.dim("→"), b.Advice)
		}
	}

	if len(res.AntipatternHits) > 0 {
		fmt.Printf("antipatterns: %s\n", strings.Join(res.AntipatternHits, ", "))
	}

	fmt.Println("review:")
	fmt.Printf("  redundant steps: %s\n", reviewList(res.Review.RedundantSteps))
	fmt.Printf("  missing acceptance: %s\n", missingStr(res.Review.MissingAcceptance))
	if len(res.Review.WorkForHuman) > 0 {
		fmt.Println("  work for a human:")
		for _, w := range res.Review.WorkForHuman {
			fmt.Printf("    - %s: %s\n", w.Step, w.Reason)
		}
	} else {
		fmt.Println("  work for a human: none")
	}

	fmt.Printf("wrote %s\n", ui.dim(analysisPath))
	if !explain {
		fmt.Printf("%s\n", ui.dim("re-run with --explain-score to see the evidence behind each score"))
	}
}

func reviewList(steps []analysis.RedundantStep) string {
	if len(steps) == 0 {
		return "none"
	}
	parts := make([]string, len(steps))
	for i, r := range steps {
		parts[i] = fmt.Sprintf("%s (also produced by %s)", r.Step, r.AlsoProducedBy)
	}
	return strings.Join(parts, "; ")
}

func missingStr(m analysis.MissingAcceptance) string {
	if len(m.Steps) == 0 {
		return "none"
	}
	return fmt.Sprintf("%s (%d%% of machine-executed steps)", strings.Join(m.Steps, ", "), int(m.Share*100))
}

// verdict colors the answer by its weight: green when a split pays off, red
// when automation is not on the table.
func (u ui) verdict(v analysis.Verdict) string {
	switch v {
	case analysis.VerdictMultiAgent:
		return u.green(string(v))
	case analysis.VerdictSplit:
		return u.wrap(ansiCyan, string(v))
	case analysis.VerdictNotSuitable:
		return u.red(string(v))
	default:
		return u.yellow(string(v))
	}
}
