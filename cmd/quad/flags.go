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
// instead of silently becoming spec filenames. A flag with a missing or empty
// value (--file at the end of the line, --file=, --file "") is a usage error
// that names the flag, so both the =-joined and space-separated forms behave
// identically.
func parseGlobals(args []string) (globals, []string, error) {
	g := globals{file: "quadriga.yaml", runDir: "runs"}
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		var value string
		hasValue := false
		flag := a
		if idx := strings.Index(a, "="); idx >= 0 {
			flag = a[:idx]
		}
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
			if value == "" {
				return g, nil, fmt.Errorf("%s needs a value", flag)
			}
			// A flag token is never a value (BUG-26): swallowing it would
			// write a directory named --force and leave the flag unset.
			if strings.HasPrefix(value, "--") {
				return g, nil, fmt.Errorf("%s needs a value, got the flag %s", flag, value)
			}
			if flag == "--file" {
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
// (F-01), --tree for intake show (F-02). The bare form and the =true/=false
// forms are all accepted (--strict=false means "not strict"); anything else
// is left in rest for the caller to reject as an unexpected argument.
func parseCommandFlags(args []string, allowed map[string]bool) (flags map[string]bool, rest []string) {
	flags = map[string]bool{}
	for _, a := range args {
		if !strings.HasPrefix(a, "--") {
			rest = append(rest, a)
			continue
		}
		name, value, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		if !allowed[name] {
			rest = append(rest, a)
			continue
		}
		if !hasValue {
			flags[name] = true
			continue
		}
		switch value {
		case "true":
			flags[name] = true
		case "false":
			flags[name] = false
		default:
			rest = append(rest, a)
		}
	}
	return flags, rest
}
