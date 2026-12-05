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

// validateJSON is the stable CI contract of `quad validate --json`. The
// error field is present only when a non-diagnostic failure occurred (an
// unreadable spec file, a failed write); diagnostics always travel in the
// diagnostics array.
type validateJSON struct {
	Valid       bool              `json:"valid"`
	Spec        string            `json:"spec"`
	Errors      int               `json:"errors"`
	Warnings    int               `json:"warnings"`
	Diagnostics []spec.Diagnostic `json:"diagnostics"`
	Error       string            `json:"error,omitempty"`
}

// encodeJSON writes one indented JSON object. The error is returned, never
// discarded: a caller that cannot write its output must not report success.
func encodeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

// writeJSON reports a validation result. A write failure (a closed pipe)
// returns a non-zero exit code instead of silently dropping the result.
func writeJSON(w io.Writer, g globals, diags []spec.Diagnostic, valid bool) int {
	errs, warns := spec.Count(diags)
	if diags == nil {
		diags = []spec.Diagnostic{}
	}
	if err := encodeJSON(w, validateJSON{
		Valid:       valid,
		Spec:        g.file,
		Errors:      errs,
		Warnings:    warns,
		Diagnostics: diags,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "quad: cannot write JSON output: %v\n", err)
		return exitUsage
	}
	if valid {
		return exitSuccess
	}
	return exitSpecInvalid
}

// writeJSONError reports a non-diagnostic failure (an unreadable spec file) in
// the JSON contract: stdout still carries one valid JSON object with
// valid:false and the reason in the error field, so a CI step doing
// `quad validate --json | jq .valid` gets an answer instead of a parser
// error. The human message goes to stderr; the exit code is the usage code.
func writeJSONError(w io.Writer, g globals, msg string) int {
	if err := encodeJSON(w, validateJSON{
		Valid:       false,
		Spec:        g.file,
		Errors:      1,
		Warnings:    0,
		Diagnostics: []spec.Diagnostic{},
		Error:       msg,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "quad: cannot write JSON output: %v\n", err)
	}
	return exitUsage
}

// unreadableSpec reports a spec file that cannot be read. Human mode prints
// one plain line to stderr. JSON mode keeps the machine contract (see
// writeJSONError). The exit code is the usage code: a missing file is
// command-line trouble, not a spec validation failure.
func unreadableSpec(g globals, err error) int {
	if g.json {
		return writeJSONError(os.Stdout, g, "cannot read "+g.file+": "+err.Error())
	}
	fmt.Fprintf(os.Stderr, "quad: cannot read %s: %v\n", g.file, err)
	return exitUsage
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
