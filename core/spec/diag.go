// Package spec loads and validates Quadriga workflow specs.
//
// Validation has three levels. L1 (syntax) and L2 (semantics) are pure
// functions of the spec file and run here. L3 (admission) depends on the
// runtime environment and runs in the scheduler before a node starts.
//
// Every L1 and L2 error and warning carries a file location (line and column)
// and a field path into the document. A diagnostic without a location is a
// bug. The one exception is the L2.skipped info note, which is about the file
// as a whole and therefore has no field path.
package spec

import (
	"fmt"
	"io"
	"sort"
	"strings"
)

// Level classifies a diagnostic. A spec with any error is invalid. Warnings do
// not invalidate a spec unless validation runs in strict mode. Info notes
// carry no validity signal: --strict never promotes them, and they change
// neither the error nor the warning count.
type Level string

const (
	LevelError   Level = "error"
	LevelWarning Level = "warning"
	LevelInfo    Level = "info"
)

// Diagnostic is one finding about a spec. The JSON field order is the stable
// CI contract: quad validate --json output must be byte-identical across
// platforms and releases for the same spec.
type Diagnostic struct {
	Level   Level  `json:"level"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
}

// Location renders the file:line:col form used in human output.
func (d Diagnostic) Location() string {
	return fmt.Sprintf("%s:%d:%d", d.File, d.Line, d.Col)
}

// sortDiagnostics orders diagnostics deterministically: by file, line, column,
// code, then field path. The same spec must always produce the same order.
func sortDiagnostics(ds []Diagnostic) {
	sort.SliceStable(ds, func(i, j int) bool {
		a, b := ds[i], ds[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Col != b.Col {
			return a.Col < b.Col
		}
		if a.Code != b.Code {
			return a.Code < b.Code
		}
		return a.Field < b.Field
	})
}

// HasErrors reports whether any diagnostic is an error.
func HasErrors(ds []Diagnostic) bool {
	for _, d := range ds {
		if d.Level == LevelError {
			return true
		}
	}
	return false
}

// PromoteWarnings turns warnings into errors (strict mode). "connected but not
// referenced" is a warning by default; --strict makes it fail validation.
func PromoteWarnings(ds []Diagnostic) {
	for i := range ds {
		if ds[i].Level == LevelWarning {
			ds[i].Level = LevelError
		}
	}
}

// WriteHuman renders diagnostics for a terminal. Colors are applied by the
// caller; this output stays plain so it is diffable.
func WriteHuman(w io.Writer, ds []Diagnostic) {
	for _, d := range ds {
		fmt.Fprintf(w, "%s  %s  %s  %s: %s\n", d.Location(), d.Level, d.Code, d.Field, d.Message)
	}
}

// Count returns the number of errors and warnings.
func Count(ds []Diagnostic) (errors, warnings int) {
	for _, d := range ds {
		switch d.Level {
		case LevelError:
			errors++
		case LevelWarning:
			warnings++
		}
	}
	return
}

// FieldPath joins path segments into the canonical dotted form used in
// diagnostics, e.g. ("graph[2]", "needs[0]") -> "graph[2].needs[0]".
func FieldPath(segments ...string) string {
	var b strings.Builder
	for _, s := range segments {
		if s == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		b.WriteString(s)
	}
	return b.String()
}
