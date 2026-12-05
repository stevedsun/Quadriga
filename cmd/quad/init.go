package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/stevedsun/quadriga/core/spec"
)

// cmdInit implements `quad init`: write a minimal spec and the directory
// skeleton. It never overwrites an existing spec.
func cmdInit(g globals, args []string) int {
	if len(args) > 0 {
		fmt.Fprintf(os.Stderr, "quad init: unexpected argument %q\n", args[0])
		return exitSpecInvalid
	}
	if _, err := os.Stat(g.file); err == nil {
		fmt.Fprintf(os.Stderr, "quad init: %s already exists; remove it first if you want to start over\n", g.file)
		return exitSpecInvalid
	}
	if err := os.WriteFile(g.file, []byte(spec.InitTemplate), 0o644); err != nil {
		fmt.Fprintf(os.Stderr, "quad init: %v\n", err)
		return exitSpecInvalid
	}
	fmt.Printf("wrote %s\n", g.file)

	for _, dir := range []string{"artifacts", "schemas", "checks", g.runDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "quad init: %v\n", err)
			return exitSpecInvalid
		}
		// .gitkeep lets the skeleton survive an empty-directory-pruning VCS.
		keep := filepath.Join(dir, ".gitkeep")
		if _, err := os.Stat(keep); os.IsNotExist(err) {
			if werr := os.WriteFile(keep, nil, 0o644); werr != nil {
				fmt.Fprintf(os.Stderr, "quad init: %v\n", werr)
				return exitSpecInvalid
			}
		}
		fmt.Printf("created %s/\n", dir)
	}
	fmt.Printf("\nnext: quad validate\n")
	return exitSuccess
}
