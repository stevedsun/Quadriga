// Command quad is the Quadriga CLI. It is a thin shell: every command loads a
// spec through core/spec and prints results. The commands that need later
// features (run, analyze, plan, ...) are registered as placeholders so the
// command surface described in F-01 exists from day one.
package main

import (
	"fmt"
	"os"
)

// Exit codes are part of the F-01 contract. Scripts depend on them.
//
// Codes 0-5 are reserved for spec and run outcomes. Codes 64-78 are reserved
// for process-level codes (BSD sysexits values): 64 is EX_USAGE for
// command-line misuse, 69 is EX_UNAVAILABLE for a command whose feature has
// not landed. A script that branches on the code can tell "the user typed the
// command wrong" (64) from "the workflow they wrote is broken" (1).
const (
	exitSuccess         = 0  // success
	exitSpecInvalid     = 1  // the spec is invalid (L1 or L2)
	exitAdmissionFailed = 2  // admission failed (L3, enforced by F-05)
	exitRunFailed       = 3  // the run failed (a node failed, F-05)
	exitBudgetExceeded  = 4  // the budget is exceeded (F-05)
	exitGateFailed      = 5  // validation did not pass (a gate failed, F-06)
	exitUsage           = 64 // EX_USAGE: the command line is malformed
	exitNotImplemented  = 69 // EX_UNAVAILABLE: command requires a feature that has not landed
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	globals, rest, err := parseGlobals(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad: %v\n", err)
		return exitUsage
	}

	if len(rest) == 0 {
		usage(os.Stderr)
		return exitUsage
	}

	cmd, args := rest[0], rest[1:]
	switch cmd {
	case "init":
		return cmdInit(globals, args)
	case "validate":
		return cmdValidate(globals, args)
	case "explain":
		return cmdExplain(globals, args)
	case "migrate":
		return cmdMigrate(globals, args)
	case "intake":
		return cmdIntake(globals, args)
	case "analyze":
		return cmdAnalyze(globals, args)
	case "plan":
		return cmdPlan(globals, args)
	case "run", "status", "logs", "verify", "memory", "skill":
		return cmdNotImplemented(globals, cmd, args)
	case "help", "--help", "-h":
		usage(os.Stdout)
		return exitSuccess
	case "version", "--version":
		fmt.Printf("quad %s (spec %s)\n", version, specVersion)
		return exitSuccess
	default:
		fmt.Fprintf(os.Stderr, "quad: unknown command %q\n\n", cmd)
		usage(os.Stderr)
		return exitUsage
	}
}

const (
	version     = "0.1.0"
	specVersion = "quadriga/v1"
)

func usage(w *os.File) {
	fmt.Fprintf(w, `quad is the Quadriga CLI.

Usage:
  quad [global flags] <command> [command flags]

Commands:
  init                 Generate a minimal spec and directory skeleton
  validate [--strict]  L1 and L2 checks with structured errors
  explain              Static analysis: graph shape, critical path, budget
  migrate              Convert a spec to the current apiVersion
  intake init           Generate an annotated intake skeleton (F-02)
  intake validate       Validate an intake and report its level
  intake show [--tree] Show steps, artifacts, and dependencies
  intake diff <a> <b>   Compare two intake versions
  analyze              Suitability verdict, boundaries, and blockers on an
                       intake (F-03); writes analysis.json
  plan                 Synthesize a spec from an intake (F-04): skeleton,
                       constrained suggestions, overrides, re-check; writes
                       workflow.yaml, rationale.md, analysis.json, plan.json
                       into --out (default plan/)
  run                  Schedule and execute (F-05, not yet implemented)
  status               Node status table for the current run (F-05)
  logs --node          Node events and output (F-10)
  verify               Re-run validation and report coverage (F-06)
  memory / skill       Capability and memory management (F-08, F-09)

Global flags:
  --file <path>    Spec file (default quadriga.yaml);
                   intake file (default intake.yaml) for intake commands
  --run-dir <path> Run directory (default runs)
  --json           Machine-readable output
  --no-color       Disable color in human output
`)
}
