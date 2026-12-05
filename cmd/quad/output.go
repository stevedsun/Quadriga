package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"

	"github.com/stevedsun/quadriga/core/spec"
)

// out writes diagnostics in the requested format. Human output goes to the
// terminal with optional color; JSON output is the stable CI contract and is
// byte-identical on every platform.
func out(w io.Writer, g globals, diags []spec.Diagnostic, valid bool) int {
	if g.json {
		return writeJSON(w, g, diags, valid)
	}
	writeHuman(w, g, diags)
	errs, warns := spec.Count(diags)
	state := "invalid"
	if valid {
		state = "valid"
	}
	fmt.Fprintf(w, "%s: %s (%d errors, %d warnings)\n", g.file, state, errs, warns)
	if valid {
		return exitSuccess
	}
	return exitSpecInvalid
}

type validateJSON struct {
	Valid       bool              `json:"valid"`
	Spec        string            `json:"spec"`
	Errors      int               `json:"errors"`
	Warnings    int               `json:"warnings"`
	Diagnostics []spec.Diagnostic `json:"diagnostics"`
}

func writeJSON(w io.Writer, g globals, diags []spec.Diagnostic, valid bool) int {
	errs, warns := spec.Count(diags)
	if diags == nil {
		diags = []spec.Diagnostic{}
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(validateJSON{
		Valid:       valid,
		Spec:        g.file,
		Errors:      errs,
		Warnings:    warns,
		Diagnostics: diags,
	})
	if valid {
		return exitSuccess
	}
	return exitSpecInvalid
}

// writeHuman renders one line per diagnostic:
//
//	quadriga.yaml:14:7  error  L2.needs.unknown  graph[1].needs[0]: ...
//
// Errors print red and warnings yellow when writing to a terminal, unless
// --no-color is set.
func writeHuman(w io.Writer, g globals, diags []spec.Diagnostic) {
	useColor := !g.noColor && isTerminal(w)
	for _, d := range diags {
		level := string(d.Level)
		if useColor {
			switch d.Level {
			case spec.LevelError:
				level = "\x1b[31merror\x1b[0m"
			case spec.LevelWarning:
				level = "\x1b[33mwarning\x1b[0m"
			}
		}
		fmt.Fprintf(w, "%s  %s  %s  %s: %s\n",
			d.Location(), level, d.Code, d.Field, d.Message)
	}
}

func isTerminal(w io.Writer) bool {
	fi, ok := w.(*os.File)
	if !ok {
		return false
	}
	stat, err := fi.Stat()
	if err != nil {
		return false
	}
	return stat.Mode()&os.ModeCharDevice != 0
}
