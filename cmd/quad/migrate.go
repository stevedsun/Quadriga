package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/stevedsun/quadriga/core/spec"
)

// cmdMigrate implements `quad migrate`: explicit conversion between spec
// versions. There is only one version today, so the migration table is empty;
// the command exists so version policy ("no implicit compatibility") has an
// enforcement point from day one.
func cmdMigrate(g globals, args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "quad migrate: unexpected argument %q\n", args[0])
		return exitSpecInvalid
	}
	src, err := os.ReadFile(g.file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad: cannot read %s: %v\n", g.file, err)
		return exitSpecInvalid
	}
	// Read the apiVersion without full validation: an old spec may not pass
	// today's L1 checks, and migrate is exactly how the user gets there.
	version, err := readAPIVersion(src)
	if err != nil {
		fmt.Fprintf(os.Stderr, "quad migrate: %s: %v\n", g.file, err)
		return exitSpecInvalid
	}
	if version == spec.APIVersion {
		fmt.Printf("%s: already at %s, nothing to do\n", g.file, spec.APIVersion)
		return exitSuccess
	}
	fmt.Fprintf(os.Stderr,
		"quad migrate: %s uses apiVersion %q and there is no migration to %q in this build; "+
			"supported versions: %s\n",
		g.file, version, spec.APIVersion, spec.APIVersion)
	return exitSpecInvalid
}

// readAPIVersion extracts apiVersion from the YAML mapping without full
// validation. Anything unreadable is a migrate error, not a validate error.
func readAPIVersion(src []byte) (string, error) {
	// A tiny hand parse is enough: the first line-level `apiVersion:` key.
	// Full parsing belongs to validate; migrate only routes.
	for _, line := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimSpace(line)
		const key = "apiVersion:"
		if strings.HasPrefix(trimmed, key) {
			v := strings.Trim(strings.TrimSpace(trimmed[len(key):]), `"'`)
			if v == "" {
				return "", fmt.Errorf("apiVersion is empty")
			}
			return v, nil
		}
	}
	return "", fmt.Errorf("no apiVersion found; add `apiVersion: %s` at the top", spec.APIVersion)
}
