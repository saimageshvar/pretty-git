package cleanup

import "github.com/sai/pretty-git/internal/git"
import "testing"

func sample() []git.Branch {
	return []git.Branch{
		{Name: "main"},                                 // root, no parent -> not merged
		{Name: "a", Parent: "main", ParentAhead: 0},   // merged -> precheck
		{Name: "b", Parent: "main", ParentAhead: 0},   // merged -> precheck
		{Name: "c", Parent: "main", ParentAhead: 2},   // unmerged
		{Name: "cur", Parent: "main", IsCurrent: true}, // excluded (current)
		{Name: "r", IsRemote: true},                    // excluded (remote)
	}
}

func TestNewPrechecksMerged(t *testing.T) {
	m := New(sample(), "repo", 120, 40)
	// candidates exclude current + remote: main, a, b, c
	if len(m.rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(m.rows))
	}
	got := m.selectedNames()
	if len(got) != 2 {
		t.Errorf("preselected = %v, want [a b]", got)
	}
	// Merged rows are grouped first: the first 2 rows must be the merged ones.
	if !m.rows[0].merged || !m.rows[1].merged {
		t.Errorf("first rows merged = %v,%v, want true,true", m.rows[0].merged, m.rows[1].merged)
	}
}

func TestToggleAndForce(t *testing.T) {
	m := New(sample(), "repo", 120, 40)
	// find index of "c" (unmerged)
	ci := -1
	for i, r := range m.rows {
		if r.branch.Name == "c" {
			ci = i
		}
	}
	if ci < 0 {
		t.Fatal("c not found")
	}
	m.cursor = ci
	// space on an unmerged row must NOT check it (force required)
	m.toggle()
	if m.rows[ci].checked {
		t.Error("space should not check an unmerged row")
	}
	// force includes it
	m.force()
	if !m.rows[ci].checked || !m.rows[ci].forced {
		t.Error("force should check+force the unmerged row")
	}
}
