package git

import (
	"os"
	"os/exec"
	"reflect"
	"testing"
)

func TestMergedIntoParent(t *testing.T) {
	cases := []struct {
		name string
		b    Branch
		want bool
	}{
		{"merged", Branch{Parent: "main", ParentAhead: 0}, true},
		{"ahead", Branch{Parent: "main", ParentAhead: 3}, false},
		{"no parent", Branch{Parent: "", ParentAhead: 0}, false},
	}
	for _, c := range cases {
		if got := MergedIntoParent(c.b); got != c.want {
			t.Errorf("%s: MergedIntoParent = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestChildren(t *testing.T) {
	branches := []Branch{
		{Name: "main"},
		{Name: "a", Parent: "main"},
		{Name: "b", Parent: "main"},
		{Name: "a1", Parent: "a"},
	}
	got := Children(branches, "main")
	want := []string{"a", "b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Children(main) = %v, want %v", got, want)
	}
	if got := Children(branches, "a"); !reflect.DeepEqual(got, []string{"a1"}) {
		t.Errorf("Children(a) = %v, want [a1]", got)
	}
	if got := Children(branches, "a1"); got != nil {
		t.Errorf("Children(a1) = %v, want nil", got)
	}
}

func TestReparentPlan(t *testing.T) {
	branches := []Branch{
		{Name: "main"},
		{Name: "a", Parent: "main"},
		{Name: "a1", Parent: "a"},
		{Name: "a2", Parent: "a"},
		{Name: "b", Parent: ""}, // root, unaffected
	}

	// Delete "a": its surviving children reparent to grandparent "main".
	got := ReparentPlan(branches, []string{"a"})
	want := map[string]string{"a1": "main", "a2": "main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete a: ReparentPlan = %v, want %v", got, want)
	}

	// Delete "a" AND "main": children walk up to the nearest survivor (none) -> root "".
	got = ReparentPlan(branches, []string{"a", "main"})
	want = map[string]string{"a1": "", "a2": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete a+main: ReparentPlan = %v, want %v", got, want)
	}

	// A deleted child is not a surviving child needing reparent.
	got = ReparentPlan(branches, []string{"a", "a1"})
	want = map[string]string{"a2": "main"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete a+a1: ReparentPlan = %v, want %v", got, want)
	}

	// A self-referencing parent that is itself deleted must not hang; the
	// surviving child resolves to root ("").
	cyclic := []Branch{
		{Name: "x", Parent: "x"},
		{Name: "y", Parent: "x"},
	}
	got = ReparentPlan(cyclic, []string{"x"})
	want = map[string]string{"y": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete cyclic x: ReparentPlan = %v, want %v", got, want)
	}
}

// initRepo creates a throwaway git repo in a temp dir, chdirs into it, and
// returns a cleanup func (registered via t.Cleanup) that restores the cwd.
func initRepo(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(orig) })
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", args...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	runGit("init", "-q", "-b", "main")
	runGit("config", "user.email", "t@t.test")
	runGit("config", "user.name", "T")
	runGit("commit", "-q", "--allow-empty", "-m", "root")
}

func TestDeleteBranchAndReparent(t *testing.T) {
	initRepo(t)

	// main -> a -> a1
	if err := CreateBranch("a", "main"); err != nil {
		t.Fatal(err)
	}
	if err := SetParent("a", "main"); err != nil {
		t.Fatal(err)
	}
	if err := CreateBranch("a1", "a"); err != nil {
		t.Fatal(err)
	}
	if err := SetParent("a1", "a"); err != nil {
		t.Fatal(err)
	}
	if err := SetDescription("a1", "child one"); err != nil {
		t.Fatal(err)
	}
	// Switch off "a" so it can be deleted.
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}

	branches := []Branch{{Name: "main"}, {Name: "a", Parent: "main"}, {Name: "a1", Parent: "a"}}
	plan := ReparentPlan(branches, []string{"a"})

	if err := DeleteBranch("a", true); err != nil { // force: "a" has no commits beyond main but is not merged-tracked here
		t.Fatalf("DeleteBranch: %v", err)
	}
	PurgeMetadata("a")
	if err := ApplyReparent(plan); err != nil {
		t.Fatalf("ApplyReparent: %v", err)
	}

	if BranchExists("a") {
		t.Error("branch a should be deleted")
	}
	// a1 should now point at main; its description must be intact.
	parents := readAllParents()
	if parents["a1"] != "main" {
		t.Errorf("a1 parent = %q, want main", parents["a1"])
	}
	if got := GetDescription("a1"); got != "child one" {
		t.Errorf("a1 desc = %q, want 'child one'", got)
	}
	// a's own metadata must be gone.
	if _, ok := parents["a"]; ok {
		t.Error("a's pgit-parent should be purged")
	}
}
