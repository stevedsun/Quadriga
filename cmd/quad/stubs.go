package main

import (
	"fmt"
	"os"
)

// notImplemented maps each planned command to the feature that owns it. The
// F-01 CLI surface is complete from day one; commands land feature by feature.
var notImplemented = map[string]string{
	"analyze": "F-03 (workflow analysis and suitability)",
	"plan":    "F-04 (harness planning)",
	"run":     "F-05 (orchestration runtime)",
	"status":  "F-05 (orchestration runtime)",
	"logs":    "F-10 (observability and run records)",
	"verify":  "F-06 (deterministic delivery)",
	"memory":  "F-09 (shared memory)",
	"skill":   "F-08 (capability registry)",
}

func cmdNotImplemented(g globals, cmd string, args []string) int {
	feature := notImplemented[cmd]
	fmt.Fprintf(os.Stderr, "quad %s: not implemented yet; requires %s\n", cmd, feature)
	return exitNotImplemented
}
