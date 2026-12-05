// Command doccheck keeps documentation status honest.
//
// A status is a claim, and a claim that nothing checks decays. Bugs and
// features carry YAML front matter with a status. Feature acceptance criteria
// carry an inline verification command. This tool runs those commands and
// refuses to accept a status the commands do not support.
//
// Usage:
//
//	go run ./tools/doccheck             # check everything, exit 1 on any mismatch
//	go run ./tools/doccheck --json      # machine-readable output
//	go run ./tools/doccheck --write     # sync [ ]/[x] with the real result
//	go run ./tools/doccheck --only F-02 # one document (substring match on the id)
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// Status values. Bug status is a binary; a bug is either reproduced or fixed.
// Feature status follows the vocabulary in docs/features/README.md.
const (
	statusOpen        = "open"
	statusFixed       = "fixed"
	statusDraft       = "draft"
	statusInReview    = "in-review"
	statusFinal       = "final"
	statusImplemented = "implemented"
)

type meta struct {
	ID        string   `yaml:"id"`
	Kind      string   `yaml:"kind"`
	Status    string   `yaml:"status"`
	Severity  string   `yaml:"severity"`
	Area      string   `yaml:"area"`
	FoundIn   string   `yaml:"found_in"`
	Feature   string   `yaml:"feature"`
	Verify    string   `yaml:"verify"`
	DependsOn []string `yaml:"depends_on"`
	Milestone string   `yaml:"milestone"`
}

type result string

const (
	resultNotRun     result = "not-run"
	resultPassed     result = "passed"
	resultFailed     result = "failed"
	resultManual     result = "manual"
	resultUnverified result = "unverified"
	resultSkipped    result = "skipped"
)

type criterion struct {
	Line    int
	Text    string
	Checked bool
	Verify  string // empty = no command, "none" = needs human judgment
	Result  result
	Detail  string
}

type doc struct {
	Path     string
	Kind     string
	Meta     meta
	Criteria []criterion
	lines    []string
	fmLines  int // number of lines occupied by the front matter and delimiters
	Errors   []string
}

func main() {
	root := flag.String("root", ".", "repository root")
	asJSON := flag.Bool("json", false, "machine-readable output")
	write := flag.Bool("write", false, "update [ ]/[x] to match verification results")
	only := flag.String("only", "", "only check documents whose id contains this string")
	timeout := flag.Duration("timeout", 5*time.Minute, "per-command timeout")
	flag.Parse()

	docs, err := loadDocs(*root)
	if err != nil {
		fatal(err)
	}
	docs = selectDocs(docs, *only)

	for i := range docs {
		checkDoc(&docs[i], *root, *timeout, *write)
	}

	changed := 0
	if *write {
		for i := range docs {
			if n, err := writeCheckboxes(&docs[i]); err != nil {
				docs[i].Errors = append(docs[i].Errors, err.Error())
			} else {
				changed += n
			}
		}
	}

	if *asJSON {
		printJSON(docs, changed)
	} else {
		printHuman(docs, changed)
	}
	if hasErrors(docs) {
		os.Exit(1)
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "doccheck: %v\n", err)
	os.Exit(1)
}

// loadDocs reads every bug and feature document except the feature index.
func loadDocs(root string) ([]doc, error) {
	var docs []doc
	dirs := []struct {
		path string
		kind string
	}{
		{"docs/bugs", "bug"},
		{"docs/features", "feature"},
	}
	for _, d := range dirs {
		entries, err := os.ReadDir(filepath.Join(root, d.path))
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return nil, err
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") || e.Name() == "README.md" {
				continue
			}
			names = append(names, e.Name())
		}
		sort.Strings(names)
		for _, name := range names {
			path := filepath.Join(root, d.path, name)
			src, err := os.ReadFile(path)
			if err != nil {
				return nil, err
			}
			doc, err := parseDoc(path, d.kind, src)
			if err != nil {
				doc = doc0(path, d.kind, err)
			}
			docs = append(docs, doc)
		}
	}
	return docs, nil
}

func doc0(path, kind string, err error) doc {
	return doc{Path: path, Kind: kind, Errors: []string{err.Error()}}
}

// parseDoc splits the YAML front matter from the body and extracts the
// acceptance criteria of a feature document.
func parseDoc(path, kind string, src []byte) (doc, error) {
	normalized := bytes.ReplaceAll(src, []byte("\r\n"), []byte("\n"))
	text := string(normalized)
	if !strings.HasPrefix(text, "---\n") {
		return doc{}, fmt.Errorf("missing YAML front matter; every document starts with id, kind, and status")
	}
	rest := text[4:]
	end := strings.Index(rest, "\n---\n")
	if end < 0 {
		return doc{}, fmt.Errorf("unterminated YAML front matter")
	}
	var m meta
	if err := yaml.Unmarshal([]byte(rest[:end]), &m); err != nil {
		return doc{}, fmt.Errorf("invalid front matter: %v", err)
	}
	body := rest[end+5:]
	fmLines := strings.Count(text[:len(text)-len(body)], "\n")

	d := doc{Path: path, Kind: kind, Meta: m, lines: strings.Split(text, "\n"), fmLines: fmLines}
	if kind == "feature" {
		d.Criteria = parseCriteria(body, fmLines)
	}
	if m.ID == "" {
		d.Errors = append(d.Errors, "front matter has no id")
	}
	if m.Kind != "" && m.Kind != kind {
		d.Errors = append(d.Errors, fmt.Sprintf("kind is %q but the file lives under docs/%ss", m.Kind, kind))
	}
	if m.Status == "" {
		d.Errors = append(d.Errors, "front matter has no status")
	}
	if base := filepath.Base(path); m.ID != "" && !strings.HasPrefix(base, m.ID+"-") {
		d.Errors = append(d.Errors, fmt.Sprintf("id %q does not match the file name %q", m.ID, base))
	}
	return d, nil
}

// parseCriteria walks the body for markdown task items. A trailing
// `<!-- verify: CMD -->` names the command that decides the item.
func parseCriteria(body string, offset int) []criterion {
	var out []criterion
	for i, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if !(strings.HasPrefix(trimmed, "- [ ] ") || strings.HasPrefix(trimmed, "- [x] ") || strings.HasPrefix(trimmed, "- [X] ")) {
			continue
		}
		c := criterion{
			Line:    offset + i + 1,
			Checked: trimmed[3] != ' ',
			Text:    strings.TrimSpace(trimmed[6:]),
		}
		if idx := strings.LastIndex(c.Text, "<!--"); idx >= 0 && strings.HasSuffix(strings.TrimSpace(c.Text), "-->") {
			comment := strings.TrimSpace(c.Text[idx:])
			c.Text = strings.TrimSpace(c.Text[:idx])
			comment = strings.TrimSuffix(strings.TrimPrefix(comment, "<!--"), "-->")
			comment = strings.TrimSpace(comment)
			if strings.HasPrefix(comment, "verify:") {
				c.Verify = strings.TrimSpace(strings.TrimPrefix(comment, "verify:"))
			}
		}
		out = append(out, c)
	}
	return out
}

// checkDoc enforces the status rules for one document.
func checkDoc(d *doc, root string, timeout time.Duration, write bool) {
	if len(d.Errors) > 0 && d.Meta.ID == "" {
		return // unparseable; already reported
	}
	switch d.Kind {
	case "bug":
		checkBug(d, root, timeout)
	case "feature":
		checkFeature(d, root, timeout, write)
	}
}

func checkBug(d *doc, root string, timeout time.Duration) {
	switch d.Meta.Status {
	case statusOpen, statusFixed:
	default:
		d.Errors = append(d.Errors, fmt.Sprintf("unknown bug status %q; use open or fixed", d.Meta.Status))
		return
	}
	if d.Meta.Verify == "" {
		if d.Meta.Status == statusFixed {
			d.Errors = append(d.Errors, "status is fixed but the front matter has no verify command")
		}
		return
	}
	pass, detail := runVerify(root, d.Meta.Verify, timeout)
	switch {
	case d.Meta.Status == statusFixed && !pass:
		d.Errors = append(d.Errors, fmt.Sprintf("status is fixed but verify fails: %s\n%s", d.Meta.Verify, detail))
	case d.Meta.Status == statusOpen && pass:
		d.Errors = append(d.Errors, "status is open but verify passes; set status: fixed or the entry is stale")
	}
}

func checkFeature(d *doc, root string, timeout time.Duration, write bool) {
	switch d.Meta.Status {
	case statusDraft, statusInReview, statusFinal, statusImplemented:
	default:
		d.Errors = append(d.Errors, fmt.Sprintf("unknown feature status %q; use draft, in-review, final, or implemented", d.Meta.Status))
		return
	}
	verified := 0
	for i := range d.Criteria {
		c := &d.Criteria[i]
		switch c.Verify {
		case "":
			c.Result = resultUnverified
		case "none":
			c.Result = resultManual
		default:
			pass, detail := runVerify(root, c.Verify, timeout)
			verified++
			if pass {
				c.Result = resultPassed
			} else {
				c.Result = resultFailed
				c.Detail = detail
			}
			if c.Checked != pass && !write {
				d.Errors = append(d.Errors, fmt.Sprintf(
					"line %d: the checkbox says %v but the verify command says %v\n  %s",
					c.Line, c.Checked, pass, c.Verify))
			}
		}
	}
	if d.Meta.Status != statusImplemented {
		return
	}
	if len(d.Criteria) == 0 {
		d.Errors = append(d.Errors, "status is implemented but the document has no acceptance criteria")
		return
	}
	if verified == 0 {
		d.Errors = append(d.Errors, "status is implemented but no acceptance criterion has a verify command")
	}
	for _, c := range d.Criteria {
		switch c.Result {
		case resultUnverified:
			d.Errors = append(d.Errors, fmt.Sprintf(
				"line %d: acceptance criterion has no verify command; add one or mark it <!-- verify: none -->\n  %s", c.Line, c.Text))
		case resultFailed:
			d.Errors = append(d.Errors, fmt.Sprintf("line %d: acceptance criterion fails: %s", c.Line, c.Verify))
		}
	}
}

// runVerify executes one verification command from the repository root.
func runVerify(root, command string, timeout time.Duration) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		// Verify commands use single quotes around -run patterns, which cmd.exe
		// does not understand. PowerShell treats them as literal strings.
		cmd = exec.CommandContext(ctx, "powershell", "-NoProfile", "-NonInteractive", "-Command", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	detail := strings.TrimSpace(string(out))
	if len(detail) > 1500 {
		detail = "..." + detail[len(detail)-1500:]
	}
	return err == nil, detail
}

// writeCheckboxes makes the markdown agree with the commands. It only touches
// items that have a real command; manual and unverified items are left alone.
func writeCheckboxes(d *doc) (int, error) {
	changed := 0
	for _, c := range d.Criteria {
		if c.Result != resultPassed && c.Result != resultFailed {
			continue
		}
		want := c.Result == resultPassed
		if c.Checked == want {
			continue
		}
		idx := c.Line - 1
		if idx < 0 || idx >= len(d.lines) {
			continue
		}
		line := d.lines[idx]
		if want {
			line = strings.Replace(line, "- [ ] ", "- [x] ", 1)
		} else {
			line = strings.Replace(line, "- [x] ", "- [ ] ", 1)
			line = strings.Replace(line, "- [X] ", "- [ ] ", 1)
		}
		d.lines[idx] = line
		changed++
	}
	if changed == 0 {
		return 0, nil
	}
	return changed, os.WriteFile(d.Path, []byte(strings.Join(d.lines, "\n")), 0o644)
}

// selectDocs validates cross references on the full set before filtering.
// Filtering first would make every `feature:` and `depends_on:` look missing,
// because the referenced document was dropped with the rest.
func selectDocs(all []doc, only string) []doc {
	validateCrossReferences(all)
	if only == "" {
		return all
	}
	return filterDocs(all, only)
}

func validateCrossReferences(docs []doc) {
	ids := map[string]bool{}
	for _, d := range docs {
		ids[d.Meta.ID] = true
	}
	seen := map[string]string{}
	for i := range docs {
		d := &docs[i]
		if prev, dup := seen[d.Meta.ID]; dup && d.Meta.ID != "" {
			d.Errors = append(d.Errors, fmt.Sprintf("duplicate id %q, also used by %s", d.Meta.ID, prev))
		}
		seen[d.Meta.ID] = d.Path
	}
	for i := range docs {
		d := &docs[i]
		if d.Meta.Feature != "" && !ids[d.Meta.Feature] {
			d.Errors = append(d.Errors, fmt.Sprintf("feature %q does not exist", d.Meta.Feature))
		}
		for _, dep := range d.Meta.DependsOn {
			if dep != "" && !ids[dep] {
				d.Errors = append(d.Errors, fmt.Sprintf("depends_on %q does not exist", dep))
			}
		}
	}
}

func filterDocs(docs []doc, only string) []doc {
	var out []doc
	for _, d := range docs {
		if strings.Contains(d.Meta.ID, only) {
			out = append(out, d)
		}
	}
	return out
}

func hasErrors(docs []doc) bool {
	for _, d := range docs {
		if len(d.Errors) > 0 {
			return true
		}
	}
	return false
}

func printHuman(docs []doc, changed int) {
	fmt.Printf("doccheck: %d documents\n\n", len(docs))
	for _, kind := range []string{"bug", "feature"} {
		fmt.Printf("%ss\n", kind)
		for _, d := range docs {
			if d.Kind != kind {
				continue
			}
			fmt.Printf("  %-8s %-14s %s", d.Meta.ID, d.Meta.Status, summary(d))
			if len(d.Errors) > 0 {
				fmt.Print("   FAIL")
			}
			fmt.Println()
		}
		fmt.Println()
	}
	var errors int
	for _, d := range docs {
		for _, e := range d.Errors {
			errors++
			fmt.Printf("%s:\n  %s\n", d.Path, strings.ReplaceAll(e, "\n", "\n  "))
		}
	}
	if changed > 0 {
		fmt.Printf("\nupdated %d checkbox(es)\n", changed)
	}
	if errors == 0 {
		fmt.Println("all status claims are backed by passing checks")
		return
	}
	fmt.Printf("\n%d problem(s)\n", errors)
}

func summary(d doc) string {
	if d.Kind != "feature" {
		if d.Meta.Verify == "" {
			return "no verify command"
		}
		return "verify: " + d.Meta.Verify
	}
	if len(d.Criteria) == 0 {
		return "no acceptance criteria"
	}
	var passed, failed, manual, unverified int
	for _, c := range d.Criteria {
		switch c.Result {
		case resultPassed:
			passed++
		case resultFailed:
			failed++
		case resultManual:
			manual++
		case resultUnverified:
			unverified++
		}
	}
	return fmt.Sprintf("%d criteria: %d passed, %d manual, %d unverified, %d failed",
		len(d.Criteria), passed, manual, unverified, failed)
}

type jsonDoc struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Path     string          `json:"path"`
	Status   string          `json:"status"`
	Verify   string          `json:"verify,omitempty"`
	Criteria []jsonCriterion `json:"criteria,omitempty"`
	Errors   []string        `json:"errors,omitempty"`
}

type jsonCriterion struct {
	Line   int    `json:"line"`
	Text   string `json:"text"`
	Verify string `json:"verify,omitempty"`
	Result string `json:"result"`
}

func printJSON(docs []doc, changed int) {
	out := struct {
		OK      bool      `json:"ok"`
		Changed int       `json:"changed"`
		Docs    []jsonDoc `json:"documents"`
	}{OK: !hasErrors(docs), Changed: changed}
	for _, d := range docs {
		jd := jsonDoc{ID: d.Meta.ID, Kind: d.Kind, Path: d.Path, Status: d.Meta.Status, Verify: d.Meta.Verify, Errors: d.Errors}
		for _, c := range d.Criteria {
			jd.Criteria = append(jd.Criteria, jsonCriterion{Line: c.Line, Text: c.Text, Verify: c.Verify, Result: string(c.Result)})
		}
		out.Docs = append(out.Docs, jd)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintf(os.Stderr, "doccheck: %v\n", err)
		os.Exit(1)
	}
}
