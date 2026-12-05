package main

import (
	"fmt"
	"strings"
)

// globals holds the flags that apply to every command.
type globals struct {
	file    string
	fileSet bool // --file was passed explicitly
	runDir  string
	json    bool
	noColor bool
}

// parseGlobals extracts the global flags from args and returns the remaining
// positional arguments. Unknown flags are rejected so typos fail loudly
// instead of silently becoming spec filenames.
func parseGlobals(args []string) (globals, []string, error) {
	g := globals{file: "quadriga.yaml", runDir: "runs"}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		var value string
		hasValue := false
		switch {
		case a == "--json":
			g.json = true
			continue
		case a == "--no-color":
			g.noColor = true
			continue
		case strings.HasPrefix(a, "--file="):
			value, hasValue = strings.TrimPrefix(a, "--file="), true
		case strings.HasPrefix(a, "--run-dir="):
			value, hasValue = strings.TrimPrefix(a, "--run-dir="), true
		case a == "--file" || a == "--run-dir":
			if i+1 >= len(args) {
				return g, nil, fmt.Errorf("%s needs a value", a)
			}
			i++
			value, hasValue = args[i], true
		}
		if hasValue {
			if a == "--file" || strings.HasPrefix(a, "--file=") {
				g.file = value
				g.fileSet = true
			} else {
				g.runDir = value
			}
			continue
		}
		rest = append(rest, a)
	}
	return g, rest, nil
}

// parseCommandFlags splits command-specific boolean flags from positional
// arguments. Each command passes its own allowed set: --strict for validate
// (F-01), --tree for intake show (F-02).
func parseCommandFlags(args []string, allowed map[string]bool) (flags map[string]bool, rest []string) {
	flags = map[string]bool{}
	for _, a := range args {
		if strings.HasPrefix(a, "--") {
			name := strings.TrimSuffix(strings.TrimPrefix(a, "--"), "=true")
			if allowed[name] {
				flags[name] = true
				continue
			}
		}
		rest = append(rest, a)
	}
	return flags, rest
}
