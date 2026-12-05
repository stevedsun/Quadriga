package intake

import (
	"fmt"
	"sort"
)

// FieldChange is one changed field between two intake versions.
type FieldChange struct {
	Path    string `json:"path"`
	Before  string `json:"before"`
	After   string `json:"after"`
	Comment string `json:"comment,omitempty"`
}

// Boundary marks permission changes: a permission domain change is a
// boundary candidate (F-02 field reference), so it is called out.
func (c FieldChange) Boundary() bool { return c.Comment == "permission boundary change" }

// StepDelta names an added or removed step.
type StepDelta struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// ArtifactDelta names an added or removed artifact, with its producer.
type ArtifactDelta struct {
	Step string `json:"step"`
	Name string `json:"name"`
}

// DiffResult compares two intake versions. Level changes are included so a
// reviewer sees whether a version moved up or down a refinement level.
type DiffResult struct {
	StepsAdded       []StepDelta     `json:"steps_added"`
	StepsRemoved     []StepDelta     `json:"steps_removed"`
	ArtifactsAdded   []ArtifactDelta `json:"artifacts_added"`
	ArtifactsRemoved []ArtifactDelta `json:"artifacts_removed"`
	Changes          []FieldChange   `json:"changes"`
	LevelA           Level           `json:"level_a"`
	LevelB           Level           `json:"level_b"`
}

// Empty reports whether the two versions are structurally identical.
func (r *DiffResult) Empty() bool {
	return len(r.StepsAdded) == 0 && len(r.StepsRemoved) == 0 &&
		len(r.ArtifactsAdded) == 0 && len(r.ArtifactsRemoved) == 0 &&
		len(r.Changes) == 0 && r.LevelA == r.LevelB
}

// Diff compares two parsed intake documents. levelA and levelB are the
// refinement levels the caller computed for each side.
func Diff(a, b *Document, levelA, levelB Level) *DiffResult {
	res := &DiffResult{LevelA: levelA, LevelB: levelB}

	stepsA := map[string]int{}
	for i, s := range a.Intake.Steps {
		stepsA[s.ID] = i
	}
	stepsB := map[string]int{}
	for i, s := range b.Intake.Steps {
		stepsB[s.ID] = i
	}

	// Added and removed steps, in document order.
	for _, s := range b.Intake.Steps {
		if _, ok := stepsA[s.ID]; !ok {
			res.StepsAdded = append(res.StepsAdded, StepDelta{ID: s.ID, Title: s.Title})
		}
	}
	for _, s := range a.Intake.Steps {
		if _, ok := stepsB[s.ID]; !ok {
			res.StepsRemoved = append(res.StepsRemoved, StepDelta{ID: s.ID, Title: s.Title})
		}
	}

	// Added and removed artifacts, keyed by producer step and name.
	artsA := map[string]ArtifactDelta{}
	for _, s := range a.Intake.Steps {
		for _, o := range s.Out {
			artsA[s.ID+"."+o.Name] = ArtifactDelta{Step: s.ID, Name: o.Name}
		}
	}
	artsB := map[string]ArtifactDelta{}
	for _, s := range b.Intake.Steps {
		for _, o := range s.Out {
			artsB[s.ID+"."+o.Name] = ArtifactDelta{Step: s.ID, Name: o.Name}
		}
	}
	res.ArtifactsAdded = deltaInOrder(b, artsA, artsB)
	res.ArtifactsRemoved = deltaInOrder(a, artsB, artsA)

	// Field changes on common steps. Text edits to title and action are
	// deliberately not reported: git diff already shows them, and the
	// structural view stays signal-only.
	for _, s := range a.Intake.Steps {
		j, ok := stepsB[s.ID]
		if !ok {
			continue
		}
		t := b.Intake.Steps[j]
		p := func(field string) string { return s.ID + "." + field }
		if s.Actor != t.Actor {
			res.Changes = append(res.Changes, FieldChange{
				Path: p("actor"), Before: s.Actor, After: t.Actor,
				Comment: "actor destination changes",
			})
		}
		if verifyKind(s) != verifyKind(t) {
			res.Changes = append(res.Changes, FieldChange{
				Path: p("verify.kind"), Before: verifyKind(s), After: verifyKind(t),
			})
		}
		if s.HumanChecked() != t.HumanChecked() {
			res.Changes = append(res.Changes, FieldChange{
				Path: p("human_check"), Before: fmt.Sprintf("%t", s.HumanChecked()), After: fmt.Sprintf("%t", t.HumanChecked()),
				Comment: "a human gate appears or disappears",
			})
		}
		if perms := diffStrings(s.Permissions, t.Permissions); perms != "" {
			res.Changes = append(res.Changes, FieldChange{
				Path: p("permissions"), Before: joinList(s.Permissions), After: joinList(t.Permissions),
				Comment: "permission boundary change",
			})
		}
	}

	// Metadata changes worth a structural review.
	if a.Intake.Metadata.Name != b.Intake.Metadata.Name {
		res.Changes = append(res.Changes, FieldChange{
			Path: "metadata.name", Before: a.Intake.Metadata.Name, After: b.Intake.Metadata.Name,
		})
	}
	if metaVersion(a) != metaVersion(b) {
		res.Changes = append(res.Changes, FieldChange{
			Path: "metadata.version", Before: metaVersion(a), After: metaVersion(b),
		})
	}
	return res
}

// deltaInOrder lists artifacts present in mine but missing from other, in
// side's producer order.
func deltaInOrder(side *Document, other, mine map[string]ArtifactDelta) []ArtifactDelta {
	var out []ArtifactDelta
	for _, s := range side.Intake.Steps {
		for _, o := range s.Out {
			key := s.ID + "." + o.Name
			if _, exists := other[key]; exists {
				continue
			}
			if d, ok := mine[key]; ok {
				out = append(out, d)
			}
		}
	}
	if len(out) == 0 {
		out = nil
	}
	return out
}

func verifyKind(s Step) string {
	if s.Verify == nil {
		return ""
	}
	return s.Verify.Kind
}

func metaVersion(d *Document) string {
	if d.Intake.Metadata.Version == nil {
		return ""
	}
	return fmt.Sprintf("%d", *d.Intake.Metadata.Version)
}

// diffStrings returns "" when the two permission lists are equal as sets.
func diffStrings(a, b []string) string {
	if len(a) != len(b) {
		return "changed"
	}
	sa := append([]string{}, a...)
	sb := append([]string{}, b...)
	sort.Strings(sa)
	sort.Strings(sb)
	for i := range sa {
		if sa[i] != sb[i] {
			return "changed"
		}
	}
	return ""
}
