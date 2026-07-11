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
		{"merged", Branch{Parent: "main", ParentAhead: 0, ParentKnown: true}, true},
		{"ahead", Branch{Parent: "main", ParentAhead: 3, ParentKnown: true}, false},
		{"no parent", Branch{Parent: "", ParentAhead: 0, ParentKnown: false}, false},
		{"dangling parent", Branch{Parent: "ghost", ParentAhead: 0, ParentKnown: false}, false},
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

	// Reparenting must never point a survivor at a branch that does not exist:
	// if the nearest non-deleted ancestor is itself missing (a dangling parent),
	// the surviving child resolves to root ("") rather than the ghost name.
	dangling := []Branch{
		{Name: "main"},
		{Name: "P", Parent: "ghost"}, // P's recorded parent no longer exists
		{Name: "X", Parent: "P"},
	}
	got = ReparentPlan(dangling, []string{"P"})
	want = map[string]string{"X": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("delete P (dangling grandparent): ReparentPlan = %v, want %v", got, want)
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

// commitOnCurrent writes a file and commits it on the current branch, giving
// that branch a commit its base does not have (so `git branch -d` refuses it).
func commitOnCurrent(t *testing.T, name string) {
	t.Helper()
	if err := os.WriteFile(name+".txt", []byte(name), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "."}, {"commit", "-q", "-m", name}} {
		if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// A failure deleting one branch must not stop the others from being deleted,
// and reparenting must key off the branches that were ACTUALLY deleted.
func TestSweepDeleteContinuesPastFailure(t *testing.T) {
	initRepo(t)

	// main -> good (merged, deletable), main -> bad (unmerged, `-d` refuses).
	// bad has a child badchild; good has a child goodchild.
	if err := CreateBranch("good", "main"); err != nil {
		t.Fatal(err)
	}
	if err := CreateBranch("goodchild", "good"); err != nil {
		t.Fatal(err)
	}
	if err := SetParent("goodchild", "good"); err != nil {
		t.Fatal(err)
	}
	if err := CreateBranch("bad", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "bad") // makes bad unmerged relative to main
	if err := CreateBranch("badchild", "bad"); err != nil {
		t.Fatal(err)
	}
	if err := SetParent("badchild", "bad"); err != nil {
		t.Fatal(err)
	}
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}

	branches := []Branch{
		{Name: "main"},
		{Name: "good", Parent: "main"},
		{Name: "goodchild", Parent: "good"},
		{Name: "bad", Parent: "main"},
		{Name: "badchild", Parent: "bad"},
	}
	// Auto-delete bad first (not contained in main → refused), then good
	// (contained → force-deleted). A failure on bad must not stop good.
	res := SweepDelete(branches, []PlannedDelete{
		{Name: "bad", Parent: "main"},
		{Name: "good", Parent: "main"},
	})

	if !reflect.DeepEqual(res.Deleted, []string{"good"}) {
		t.Errorf("Deleted = %v, want [good]", res.Deleted)
	}
	if len(res.Failed) != 1 || res.Failed[0].Name != "bad" || res.Failed[0].Err == "" {
		t.Errorf("Failed = %+v, want one entry for bad with a message", res.Failed)
	}
	if BranchExists("bad") == false {
		t.Error("bad should survive its failed delete")
	}
	if BranchExists("good") {
		t.Error("good should have been deleted despite bad failing first")
	}
	// goodchild reparents to main; badchild stays on the surviving bad.
	parents := readAllParents()
	if parents["goodchild"] != "main" {
		t.Errorf("goodchild parent = %q, want main", parents["goodchild"])
	}
	if parents["badchild"] != "bad" {
		t.Errorf("badchild parent = %q, want bad (unchanged)", parents["badchild"])
	}
}

// A branch is only "merged into parent" when its parent ref actually resolves.
// A dangling pgit-parent (parent deleted/renamed) must NOT read as merged, or
// the delete UIs would mislabel it "✓ merged" and pre-select it.
func TestMergedStatusRequiresResolvableParent(t *testing.T) {
	initRepo(t)
	if err := CreateBranch("kid", "main"); err != nil {
		t.Fatal(err)
	}
	if err := SetParent("kid", "main"); err != nil {
		t.Fatal(err)
	}
	if err := CreateBranch("orphan", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "orphan") // real commits of its own
	if err := SetParent("orphan", "ghost"); err != nil {
		t.Fatal(err)
	}
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}

	bs, err := ListLocalBranches()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]Branch{}
	for _, b := range bs {
		byName[b.Name] = b
	}

	if !byName["kid"].ParentKnown || !MergedIntoParent(byName["kid"]) {
		t.Errorf("kid: ParentKnown=%v merged=%v, want true,true",
			byName["kid"].ParentKnown, MergedIntoParent(byName["kid"]))
	}
	if byName["orphan"].ParentKnown {
		t.Error("orphan's parent 'ghost' is missing → ParentKnown must be false")
	}
	if MergedIntoParent(byName["orphan"]) {
		t.Error("orphan must NOT read as merged-into-parent")
	}
}

func TestIsAncestor(t *testing.T) {
	initRepo(t)
	if err := CreateBranch("a", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "a")
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}
	if !IsAncestor("main", "a") {
		t.Error("main should be an ancestor of a")
	}
	if IsAncestor("a", "main") {
		t.Error("a (ahead) should not be an ancestor of main")
	}
	if IsAncestor("a", "ghost") {
		t.Error("a non-existent ref must yield false, not a panic/true")
	}
}

// A branch fully contained in its parent must be force-deleted even when it is
// not merged into HEAD — this is the stacked-child case the sweep must handle.
func TestSweepDeleteForcesContainedChild(t *testing.T) {
	initRepo(t)
	if err := CreateBranch("featureA", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "A") // featureA is ahead of main
	if err := CreateBranch("featureB", "featureA"); err != nil {
		t.Fatal(err)
	}
	// featureB tip == featureA tip → contained in featureA, but NOT in main (HEAD).
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}
	branches := []Branch{{Name: "main"}, {Name: "featureA", Parent: "main"}, {Name: "featureB", Parent: "featureA"}}
	res := SweepDelete(branches, []PlannedDelete{{Name: "featureB", Parent: "featureA"}})
	if BranchExists("featureB") {
		t.Error("featureB is contained in featureA and must be force-deleted")
	}
	if len(res.Failed) != 0 {
		t.Errorf("no failures expected, got %+v", res.Failed)
	}
}

// Containment is judged against the repo state at the START of the sweep, so a
// contained child is force-deleted even when its parent is deleted earlier in
// the same sweep (order independence).
func TestSweepDeleteContainmentIsOrderIndependent(t *testing.T) {
	initRepo(t)
	if err := CreateBranch("a", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "X") // a is ahead of main
	if err := CreateBranch("a1", "a"); err != nil {
		t.Fatal(err)
	}
	// a1 tip == a tip → contained in a (but not in main/HEAD).
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}
	branches := []Branch{{Name: "main"}, {Name: "a", Parent: "main"}, {Name: "a1", Parent: "a"}}
	// Parent "a" is listed BEFORE its contained child "a1". The user force-
	// included the unmerged parent; the child is an auto delete.
	res := SweepDelete(branches, []PlannedDelete{
		{Name: "a", UserForced: true},
		{Name: "a1", Parent: "a"},
	})
	if BranchExists("a1") {
		t.Error("a1 was contained in a at sweep start and must be deleted regardless of order")
	}
	if BranchExists("a") {
		t.Error("a was user-forced and must be deleted")
	}
	if len(res.Failed) != 0 {
		t.Errorf("no failures expected, got %+v", res.Failed)
	}
}

// A branch whose pgit-parent no longer exists must NOT be silently force-deleted
// when it holds commits of its own — that would lose them. It should be refused
// (git -d) and reported instead.
func TestSweepDeleteRefusesUncontainedAutoDelete(t *testing.T) {
	initRepo(t)
	if err := CreateBranch("orphan", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "orphan") // unique commit that exists only on orphan
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}
	branches := []Branch{{Name: "main"}, {Name: "orphan", Parent: "ghost"}}
	// Auto-delete (UserForced=false); parent "ghost" is missing → cannot verify
	// containment → must refuse rather than force.
	res := SweepDelete(branches, []PlannedDelete{{Name: "orphan", Parent: "ghost"}})
	if !BranchExists("orphan") {
		t.Fatal("orphan was force-deleted despite an unverifiable parent — commit lost")
	}
	if len(res.Failed) != 1 || res.Failed[0].Name != "orphan" {
		t.Errorf("expected orphan reported as failed, got %+v", res.Failed)
	}
}

// A branch the user explicitly force-included (Shift+D) is force-deleted even
// though it is unmerged and has no valid parent — the user opted in.
func TestSweepDeleteHonorsUserForce(t *testing.T) {
	initRepo(t)
	if err := CreateBranch("scratch", "main"); err != nil {
		t.Fatal(err)
	}
	commitOnCurrent(t, "scratch")
	if err := SwitchBranch("main"); err != nil {
		t.Fatal(err)
	}
	branches := []Branch{{Name: "main"}, {Name: "scratch", Parent: ""}}
	res := SweepDelete(branches, []PlannedDelete{{Name: "scratch", UserForced: true}})
	if BranchExists("scratch") {
		t.Error("user-forced scratch should be deleted")
	}
	if len(res.Failed) != 0 {
		t.Errorf("no failures expected, got %+v", res.Failed)
	}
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
