// Command quad is the Quadriga CLI. It is a thin shell: parsing, validation,
// and rendering logic live in core packages; this file only dispatches.
//
// Implemented today: the intake command group (F-02). Other command groups
// (validate, analyze, plan, run, ...) arrive with their features.
package main

import (
	"fmt"
	"os"
)

// Exit codes, shared with the F-01 contract.
const (
	exitOK      = 0 // success
	exitInvalid = 1 // the document is invalid (L1 or L2)
	exitUsage   = 2 // CLI usage error (L3 admission will also use 2 later)
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		usage()
		return exitUsage
	}
	switch args[0] {
	case "intake":
		return runIntake(args[1:])
	case "help", "--help", "-h":
		usage()
		return exitOK
	case "version", "--version":
		fmt.Println("quad (quadriga) v0")
		return exitOK
	default:
		fmt.Fprintf(os.Stderr, "quad: unknown command %q\n\n", args[0])
		usage()
		return exitUsage
	}
}

func usage() {
	fmt.Print(`quad — Quadriga harness CLI

Usage:
  quad <command> [flags]

Commands:
  intake init                   Generate an annotated intake skeleton
  intake validate               Validate an intake and report its level
  intake show [--tree]          Show steps, artifacts, and dependencies
  intake diff <a> <b>           Compare two intake versions

Global flags:
  --file <path>     Intake file (default intake.yaml)
  --json            Machine-readable output for CI
  --no-color        Disable colored output (also: NO_COLOR=1)

Only the intake command group is implemented. Exit codes: 0 ok,
1 invalid document, 2 usage error.
`)
}
