package intake

import (
	"fmt"
	"os"
	"strings"
)

// Skeleton renders an annotated intake skeleton. It contains placeholders
// only — no fictional business content (F-02 failure mode "copying the
// template"): example fields that look real get copied without being thought
// about.
//
// The skeleton deliberately validates at the draft level with no errors: the
// first `quad intake validate` then prints exactly the gaps to the next level,
// which is the authoring flow's shortest path.
func Skeleton(name string) string {
	if name == "" {
		name = "my-process"
	}
	var b strings.Builder
	b.WriteString(`# Quadriga intake — a structured description of how the work is done
# today. It does not run. Analysis and planning read it.
#
# Refinement levels: draft -> analyzable -> plannable.
# Run ` + "`quad intake validate`" + ` after every change to see the current level
# and the gaps to the next one.
apiVersion: quadriga/v1
kind: Intake
metadata:
  name: `)
	b.WriteString(name)
	b.WriteString(`          # lowercase letters, digits, dashes
  owner: <who is responsible>
  version: 1                # increment by hand; review changes with git diff

# Optional background for the analyzer.
# context:
#   domain: <what this process is about>
#   constraints: [<a limit that always applies>]
#   known_failures: [<what usually goes wrong>]

# External inputs of the whole process. Steps reference these by name.
inputs:
  - {name: source-data, type: file, format: <extension>, required: true}

steps:
  # The most recent task you actually finished is the best source.
  # Memory simplifies a process, and the steps it drops are often the
  # ones that most need automation.
  - id: s1
    title: <one-line summary of the step>
    actor: human            # human | tool | llm | external
    action: <verb-first description of the concrete action done today>
    # --- fill these to reach "analyzable" ---
    # in:   [{name: source-data, type: file, required: true}]
    # out:  [{name: <artifact-name>, type: json, required: true}]
    #       a step you cannot describe is usually exploratory;
    #       mark it actor: human first
    # verify:
    #   kind: manual        # schema | test | manual | none
    #   ref: null           # required for schema and test
    # permissions: []       # minimum permissions, e.g. fs:read
    # --- fill these to reach "plannable" ---
    # context_cost: 12k     # rough context consumption of the step
    # duration: 5m          # rough duration today
`)
	return b.String()
}

// WriteSkeleton writes the skeleton to path. It refuses to overwrite an
// existing file: large rewrites go to a new file, history is never silently
// replaced (F-02 section 4.8).
func WriteSkeleton(path, name string) error {
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("%s already exists; intake history is never overwritten", path)
	}
	return os.WriteFile(path, []byte(Skeleton(name)), 0o644)
}
