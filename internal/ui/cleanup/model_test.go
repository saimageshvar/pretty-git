package cleanup

import "github.com/sai/pretty-git/internal/git"
import "strings"
import "testing"

func sample() []git.Branch {
	return []git.Branch{
		{Name: "main"},                                                    // root, no parent -> not merged
		{Name: "a", Parent: "main", ParentAhead: 0, ParentKnown: true},    // merged -> precheck
		{Name: "b", Parent: "main", ParentAhead: 0, ParentKnown: true},    // merged -> precheck
		{Name: "c", Parent: "main", ParentAhead: 2, ParentKnown: true},    // unmerged
		{Name: "cur", Parent: "main", IsCurrent: true, ParentKnown: true}, // excluded (current)
		{Name: "r", IsRemote: true},                                       // excluded (remote)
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

func TestDeletionsPlan(t *testing.T) {
	m := New(sample(), "repo", 120, 40)
	// Force-include the unmerged branch "c".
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
	m.force()

	dels := m.deletions()
	if len(dels) != 3 {
		t.Fatalf("deletions = %+v, want a,b,c", dels)
	}
	by := map[string]git.PlannedDelete{}
	for _, d := range dels {
		by[d.Name] = d
	}
	// Merged rows a,b carry their parent for containment verification and are
	// NOT user-forced; the git layer decides -d/-D from containment.
	for _, n := range []string{"a", "b"} {
		if by[n].UserForced {
			t.Errorf("%s (merged) should not be UserForced", n)
		}
		if by[n].Parent != "main" {
			t.Errorf("%s parent = %q, want main", n, by[n].Parent)
		}
	}
	// c was force-included by the user.
	if !by["c"].UserForced {
		t.Error("c (Shift+D) should be UserForced")
	}
}

func TestFailSummaryNamesBranchAndReason(t *testing.T) {
	// No failures → empty.
	if got := failSummary(git.SweepResult{}); got != "" {
		t.Errorf("empty result summary = %q, want \"\"", got)
	}

	// One failure → one line naming the branch and git's (error:-stripped) reason.
	one := failSummary(git.SweepResult{
		Failed: []git.DeleteFailure{{Name: "featureB", Err: "error: the branch 'featureB' is not fully merged\nhint: ..."}},
	})
	want := "could not delete featureB — the branch 'featureB' is not fully merged"
	if one != want {
		t.Errorf("single summary = %q, want %q", one, want)
	}

	// Multiple failures → header plus one itemized line per branch, each with its reason.
	multi := failSummary(git.SweepResult{
		Failed: []git.DeleteFailure{
			{Name: "a", Err: "used by worktree at /tmp/x"},
			{Name: "b", Err: "branch not found"},
		},
	})
	for _, sub := range []string{"could not delete 2 branches:", "a — used by worktree at /tmp/x", "b — branch not found"} {
		if !strings.Contains(multi, sub) {
			t.Errorf("multi summary %q missing %q", multi, sub)
		}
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
