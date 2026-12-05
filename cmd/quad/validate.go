package main

import (
	"fmt"
	"os"

	"github.com/stevedsun/quadriga/core/spec"
)

// loadSpec reads the spec file and runs L1 and L2. On any error it prints the
// diagnostics and returns a non-nil exit code.
func loadSpec(g globals) (*spec.Workflow, []spec.Diagnostic, int) {
	src, err := os.ReadFile(g.file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad: cannot read %s: %v\n", g.file, err)
		return nil, nil, exitSpecInvalid
	}
	wf, _, diags := spec.Load(g.file, src)
	if spec.HasErrors(diags) {
		return nil, diags, exitSpecInvalid
	}
	return wf, diags, exitSuccess
}

// cmdValidate implements `quad validate`: L1 and L2 checks with structured
// errors. --strict promotes warnings to errors so "connected but not
// referenced" fails CI.
func cmdValidate(g globals, args []string) int {
	flags, rest := parseCommandFlags(args, map[string]bool{"strict": true})
	if len(rest) > 0 {
		fmt.Fprintf(os.Stderr, "quad validate: unexpected argument %q\n", rest[0])
		return exitSpecInvalid
	}
	src, err := os.ReadFile(g.file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad: cannot read %s: %v\n", g.file, err)
		return exitSpecInvalid
	}
	_, _, diags := spec.Load(g.file, src)
	if flags["strict"] {
		spec.PromoteWarnings(diags)
	}
	return out(os.Stdout, g, diags, !spec.HasErrors(diags))
}
