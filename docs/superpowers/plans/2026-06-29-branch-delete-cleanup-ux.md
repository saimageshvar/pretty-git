# Branch Delete + Cleanup and UX Polish — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Add safe branch deletion (`Ctrl+X`), a multi-select cleanup sweep (`Ctrl+K` and a new `pgit clean` command), and five scannability/discoverability UX improvements.

**Architecture:** Pure git logic (merged-detection, child enumeration, reparent planning) lives in a new `internal/git/cleanup.go` and is unit-tested. A reusable `internal/ui/cleanup` Model owns the sweep; `pgit clean` runs it standalone and the branch browser nests it as a sub-mode. Single-delete is a confirm overlay inside the branch model. Shared UI helpers (`HighlightMatch`, `FilterPill`) live in `internal/ui/render.go`.

**Tech Stack:** Go 1.24, Bubble Tea + Bubbles + Lip Gloss, shelling out to `git`. Module path `github.com/sai/pretty-git`. Inline rendering only (never `tea.WithAltScreen()`).

**Build/verify after each task:** `go build -o ~/bin/pgit_local ./cmd/pretty-git && go vet ./... && go test ./...`

---

## File structure

```
internal/git/cleanup.go        NEW  pure logic + delete/reparent git ops
internal/git/cleanup_test.go   NEW  unit + temp-repo integration tests
internal/ui/render.go          EDIT HighlightMatch, FilterPill helpers
internal/ui/render_test.go     NEW  matchSpan tests
internal/ui/style.go           EDIT HEAD badge + root label styles
internal/ui/cleanup/model.go   NEW  multi-select sweep Model (Elm)
internal/ui/cleanup/keymap.go  NEW  sweep keybindings
internal/ui/cleanup/model_test.go NEW selection-logic tests
internal/ui/branch/keymap.go   EDIT add Delete (ctrl+x), Cleanup (ctrl+k)
internal/ui/branch/model.go    EDIT delete overlay, cleanup sub-mode, reload, UX helpers
internal/ui/log/model.go       EDIT filter pill + match highlight
cmd/pretty-git/clean.go        NEW  runClean()
cmd/pretty-git/main.go         EDIT dispatch "clean" + usage line
cmd/pretty-git/list.go         EDIT width-aware divider, reltime, root, HEAD
docs/commands.md               EDIT document delete/cleanup/clean
```

---

## Task 1: Pure cleanup logic in the git layer

**Files:**
- Create: `internal/git/cleanup.go`
- Test: `internal/git/cleanup_test.go`

- [ ] **Step 1: Write the failing tests (pure functions)**

Create `internal/git/cleanup_test.go`:

```go
package git

import (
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
}
```

- [ ] **Step 2: Run tests to verify they fail**

Run: `go test ./internal/git/ -run 'TestMergedIntoParent|TestChildren|TestReparentPlan' -v`
Expected: FAIL — `undefined: MergedIntoParent` (compile error).

- [ ] **Step 3: Implement the pure functions**

Create `internal/git/cleanup.go`:

```go
package git

import (
	"fmt"
	"os/exec"
	"strings"
)

// MergedIntoParent reports whether every commit on the branch is already in its
// recorded pgit-parent. A branch with no parent is never "merged into parent".
func MergedIntoParent(b Branch) bool {
	return b.Parent != "" && b.ParentAhead == 0
}

// Children returns the names of branches whose pgit-parent is name, in the
// order they appear in branches.
func Children(branches []Branch, name string) []string {
	var out []string
	for _, b := range branches {
		if b.Parent == name {
			out = append(out, b.Name)
		}
	}
	return out
}

// ReparentPlan computes the new pgit-parent for every branch that SURVIVES the
// deletion of all names in deleted but whose current parent is being deleted.
// Such a child is reparented to its nearest surviving ancestor, or to root
// (empty string) if none survives. Branches whose parent is not deleted, and
// branches that are themselves deleted, are absent from the result.
func ReparentPlan(branches []Branch, deleted []string) map[string]string {
	del := make(map[string]bool, len(deleted))
	for _, d := range deleted {
		del[d] = true
	}
	parentOf := make(map[string]string, len(branches))
	for _, b := range branches {
		parentOf[b.Name] = b.Parent
	}
	resolve := func(p string) string {
		for p != "" && del[p] {
			p = parentOf[p]
		}
		return p
	}
	plan := make(map[string]string)
	for _, b := range branches {
		if del[b.Name] {
			continue
		}
		if b.Parent != "" && del[b.Parent] {
			plan[b.Name] = resolve(b.Parent)
		}
	}
	return plan
}

// DeleteBranch removes a local branch. force=false uses `git branch -d` (which
// refuses an unmerged branch); force=true uses `-D`.
func DeleteBranch(name string, force bool) error {
	flag := "-d"
	if force {
		flag = "-D"
	}
	out, err := exec.Command("git", "branch", flag, name).CombinedOutput()
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return fmt.Errorf("%s", msg)
		}
		return err
	}
	return nil
}

// ApplyReparent rewrites pgit-parent for each child in plan. An empty target
// makes the child a root (unset). It attempts every entry and returns the first
// error encountered.
func ApplyReparent(plan map[string]string) error {
	var firstErr error
	for child, parent := range plan {
		var err error
		if parent == "" {
			err = UnsetParent(child)
		} else {
			err = SetParent(child, parent)
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// PurgeMetadata removes a branch's own pgit-parent and pgit-desc keys. Errors
// are ignored — missing keys are not a failure (UnsetParent/UnsetDescription
// already treat "not found" as success).
func PurgeMetadata(name string) {
	_ = UnsetParent(name)
	_ = UnsetDescription(name)
}
```

- [ ] **Step 4: Run tests to verify they pass**

Run: `go test ./internal/git/ -run 'TestMergedIntoParent|TestChildren|TestReparentPlan' -v`
Expected: PASS (3 tests).

- [ ] **Step 5: Commit**

```bash
git add internal/git/cleanup.go internal/git/cleanup_test.go
git commit -m "feat(git): pure cleanup logic — merged detection, children, reparent plan"
```

---

## Task 2: Integration test for delete + reparent (temp repo)

**Files:**
- Modify: `internal/git/cleanup_test.go` (append)

- [ ] **Step 1: Write the failing integration test**

First, update the import block at the top of `internal/git/cleanup_test.go` (created in Task 1) to add the three new imports — the block becomes exactly:

```go
import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
)
```

Then append this test and helper to the end of the file:

```go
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
	if err := os.WriteFile(filepath.Join(dir, ".gitkeep"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteBranchAndReparent(t *testing.T) {
	initRepo(t)

	// main -> a -> a1, a2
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
```

- [ ] **Step 2: Run to verify it compiles and passes**

Run: `go test ./internal/git/ -run TestDeleteBranchAndReparent -v`
Expected: PASS — the functions already exist from Task 1; this exercises them end-to-end against a real temp repo. (If it fails to compile, the import block doesn't match Step 1.)

- [ ] **Step 3: Run the full git package suite**

Run: `go test ./internal/git/ -v`
Expected: PASS (all git tests).

- [ ] **Step 4: Commit**

```bash
git add internal/git/cleanup_test.go
git commit -m "test(git): integration test for delete + child reparent"
```

---

## Task 3: Shared UI helpers — match highlight + filter pill

**Files:**
- Modify: `internal/ui/render.go`
- Test: `internal/ui/render_test.go`

- [ ] **Step 1: Write the failing test**

Create `internal/ui/render_test.go`:

```go
package ui

import "testing"

func TestMatchSpan(t *testing.T) {
	cases := []struct {
		text, query        string
		wantS, wantE       int
		wantOK             bool
	}{
		{"feature/api", "api", 8, 11, true},
		{"Feature/API", "api", 8, 11, true}, // case-insensitive
		{"feature/api", "", 0, 0, false},    // empty query
		{"feature/api", "xyz", 0, 0, false}, // no match
		{"abcabc", "bc", 1, 3, true},        // first occurrence
	}
	for _, c := range cases {
		s, e, ok := matchSpan(c.text, c.query)
		if s != c.wantS || e != c.wantE || ok != c.wantOK {
			t.Errorf("matchSpan(%q,%q) = (%d,%d,%v), want (%d,%d,%v)",
				c.text, c.query, s, e, ok, c.wantS, c.wantE, c.wantOK)
		}
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/ui/ -run TestMatchSpan -v`
Expected: FAIL — `undefined: matchSpan`.

- [ ] **Step 3: Implement the helpers**

Append to `internal/ui/render.go` (the file already imports `lipgloss` and `strings`):

```go
import "fmt" // add to the existing import block in render.go

// matchSpan returns the [start,end) rune range of the first case-insensitive
// occurrence of query in text. ok is false when query is empty or not found.
func matchSpan(text, query string) (start, end int, ok bool) {
	if query == "" {
		return 0, 0, false
	}
	tr := []rune(strings.ToLower(text))
	qr := []rune(strings.ToLower(query))
	for i := 0; i+len(qr) <= len(tr); i++ {
		if string(tr[i:i+len(qr)]) == string(qr) {
			return i, i + len(qr), true
		}
	}
	return 0, 0, false
}

// HighlightMatch renders text in base style, with the first case-insensitive
// match of query emphasised (bold + key-hint colour). Inherits base so the
// highlight survives a selected-row background. Returns base.Render(text) when
// there is no match.
func HighlightMatch(text, query string, base lipgloss.Style) string {
	s, e, ok := matchSpan(text, query)
	if !ok {
		return base.Render(text)
	}
	r := []rune(text)
	hl := base.Bold(true).Foreground(ColorKeyHint)
	return base.Render(string(r[:s])) + hl.Render(string(r[s:e])) + base.Render(string(r[e:]))
}

// FilterPill renders the always-on filter affordance: a search glyph, the live
// input view, and a shown/total result count. inputView is the textinput's
// rendered View() so the cursor stays live.
func FilterPill(inputView string, shown, total int) string {
	glyph := lipgloss.NewStyle().Bold(true).Foreground(ColorAccent).Render("⌕")
	count := StyleDim.Render(fmt.Sprintf("%d/%d", shown, total))
	return "  " + glyph + " " + inputView + "   " + count
}
```

(If `render.go` does not already import `fmt`, add it to the import block; `strings` and `lipgloss` are already imported.)

- [ ] **Step 4: Run to verify it passes**

Run: `go test ./internal/ui/ -run TestMatchSpan -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/ui/render.go internal/ui/render_test.go
git commit -m "feat(ui): HighlightMatch + FilterPill shared helpers"
```

---

## Task 4: UX — apply filter pill + match highlight to branch & log

**Files:**
- Modify: `internal/ui/branch/model.go` (footer + renderRow)
- Modify: `internal/ui/log/model.go` (renderFilterLine + renderListRow)

- [ ] **Step 1: Branch footer uses the pill**

In `internal/ui/branch/model.go`, in `func (m Model) footer()`, replace:

```go
	filterPrompt := "  " + ui.StyleDim.Render("filter: ") + m.filterInput.View()
```

with:

```go
	filterPrompt := ui.FilterPill(m.filterInput.View(), len(m.filtered), len(m.treeItems))
```

- [ ] **Step 2: Pass the active query into `renderRow` and highlight matches**

Change `renderRow`'s signature from
`renderRow(item renderItem, isSelected bool, termWidth int)` to
`renderRow(item renderItem, isSelected bool, termWidth int, query string)`, and
update its one call site in `renderSplitBody`:

```go
		listRow := renderRow(m.filtered[i], i == m.cursor, lw, m.filterInput.Value())
```

In the **non-selected** block of `renderRow`, replace the three name renders so
the match is highlighted (note `query` is the new param — when empty,
`HighlightMatch` returns the plain styled text, so this is safe in tree mode):

```go
	prefixS := ui.StyleTreeConnector.Render(item.treePrefix)
	var markerS, nameS string
	if b.IsCurrent {
		markerS = ui.StyleCurrentBranch.Render(markerChar)
		nameS = ui.HighlightMatch(nameText, query, ui.StyleCurrentBranch.Width(nameW))
	} else if b.IsRemote {
		markerS = " "
		nameS = ui.HighlightMatch(nameText, query, ui.StyleRemoteName.Width(nameW))
	} else {
		markerS = " "
		nameS = ui.HighlightMatch(nameText, query, lipgloss.NewStyle().Width(nameW))
	}
```

In the **selected** block of `renderRow`, replace the `nameS` render with the
highlighted version (preserving the selected background):

```go
		nameS := ui.HighlightMatch(nameText, query,
			lipgloss.NewStyle().Background(bg).Bold(true).Foreground(ui.ColorCursorFg).Width(nameW))
```

- [ ] **Step 3: Log filter line uses the pill**

In `internal/ui/log/model.go`, `renderFilterLine`, replace:

```go
	bar := "  " + ui.StyleDim.Render("filter: ") + m.filterInput.View()
```

with:

```go
	bar := ui.FilterPill(m.filterInput.View(), len(m.commits), len(m.base))
```

- [ ] **Step 4: Log subject highlights the match**

In `renderListRow`, for the non-selected row replace:

```go
	subjectS := lipgloss.NewStyle().Width(sw).Render(subjectText)
```

with:

```go
	subjectS := ui.HighlightMatch(subjectText, m.filterInput.Value(), lipgloss.NewStyle().Width(sw))
```

- [ ] **Step 5: Build, vet, manual check**

Run: `go build -o ~/bin/pgit_local ./cmd/pretty-git && go vet ./...`
Expected: clean build.
Manual: in `/tmp/pg-test`, run `pgit_local branch`, type a filter substring, confirm the pill shows `⌕ … N/M` and matched characters are highlighted. (Ask the human to confirm.)

- [ ] **Step 6: Commit**

```bash
git add internal/ui/branch/model.go internal/ui/log/model.go
git commit -m "feat(ui): stylish filter pill + match highlighting in branch & log"
```

---

## Task 5: UX — HEAD badge + root label styles, root label in browser

**Files:**
- Modify: `internal/ui/style.go`
- Modify: `internal/ui/branch/model.go` (`parentStatusText`)

**UX#9 scope note:** the interactive `pgit branch` browser already renders the
current branch persistently with a `★` marker + bold-green `StyleCurrentBranch`
(independent of the cursor), which satisfies "stronger current-branch emphasis"
there. The new `● HEAD` badge is added where there's horizontal room: `pgit list`
(Task 6). The cleanup sweep excludes the current branch entirely, so it has no
HEAD row by design.

- [ ] **Step 1: Add styles**

Append to the styles block in `internal/ui/style.go`:

```go
	// "● HEAD" badge marking the current branch even when not the cursor.
	StyleHeadBadge = lipgloss.NewStyle().
			Bold(true).
			Foreground(ColorCurrentBranch)

	// Dim "root" label shown in the vs-parent column for parent-less branches.
	StyleRootLabel = lipgloss.NewStyle().
			Italic(true).
			Foreground(ColorDim)
```

- [ ] **Step 2: Show "root" in the branch browser's vs-parent column**

In `internal/ui/branch/model.go`, `parentStatusText` currently returns a blank
cell when `b.Parent == ""`. Replace its leading guard:

```go
func parentStatusText(b git.Branch) (text string, style lipgloss.Style) {
	if b.IsRemote {
		return padRight("", colStatus), lipgloss.NewStyle()
	}
	if b.Parent == "" {
		return padRight("root", colStatus), ui.StyleRootLabel
	}
	switch {
```

(Leave the rest of the `switch` unchanged. Remotes still render blank.)

- [ ] **Step 3: Build**

Run: `go build -o ~/bin/pgit_local ./cmd/pretty-git`
Expected: clean build.

- [ ] **Step 4: Commit**

```bash
git add internal/ui/style.go internal/ui/branch/model.go
git commit -m "feat(ui): HEAD badge + root label styles; root label in browser"
```

---

## Task 6: UX — `pgit list` width-aware + reltime + root + HEAD

**Files:**
- Modify: `cmd/pretty-git/list.go`
- Test: `cmd/pretty-git/list_test.go` (new)

- [ ] **Step 1: Write the failing test for width selection**

Create `cmd/pretty-git/list_test.go`:

```go
package main

import "testing"

func TestDividerWidth(t *testing.T) {
	cases := []struct {
		w    int
		ok   bool
		want int
	}{
		{100, true, 100},  // tty, normal
		{200, true, 120},  // tty, capped at 120
		{0, false, 80},    // piped — fallback
		{-1, true, 80},    // bogus — fallback
	}
	for _, c := range cases {
		if got := dividerWidth(c.w, c.ok); got != c.want {
			t.Errorf("dividerWidth(%d,%v) = %d, want %d", c.w, c.ok, got, c.want)
		}
	}
}
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./cmd/pretty-git/ -run TestDividerWidth -v`
Expected: FAIL — `undefined: dividerWidth`.

- [ ] **Step 3: Implement width selection + apply it**

In `cmd/pretty-git/list.go`, add the import `"golang.org/x/term"` to the import
block, and add:

```go
// dividerWidth returns the rule width: the terminal width capped to 120 when
// known, else 80 (used when stdout is piped and has no size).
func dividerWidth(termWidth int, ok bool) int {
	if !ok || termWidth <= 0 {
		return 80
	}
	if termWidth > 120 {
		return 120
	}
	return termWidth
}
```

In `runList`, replace:

```go
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", 80)) + "\n")
```

with:

```go
	w, _, terr := term.GetSize(int(os.Stdout.Fd()))
	width := dividerWidth(w, terr == nil)
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", width)) + "\n")
```

- [ ] **Step 4: Enrich `renderTreeLine` — root label, reltime, HEAD badge**

Replace `func renderTreeLine(item treeItem) string` with:

```go
func renderTreeLine(item treeItem) string {
	b := item.branch

	prefix := ui.StyleTreeConnector.Render(item.treePrefix)

	var name string
	if b.IsCurrent {
		name = ui.StyleCurrentBranch.Render(b.Name) + "  " + ui.StyleHeadBadge.Render("● HEAD")
	} else {
		name = lipgloss.NewStyle().Foreground(ui.ColorHeader).Render(b.Name)
	}

	var desc string
	if b.Description != "" {
		desc = "  " + ui.StyleDesc.Italic(true).Render(b.Description)
	}

	var status string
	switch {
	case b.Parent == "":
		status = "  " + ui.StyleRootLabel.Render("root")
	case b.ParentAhead == 0:
		status = "  " + lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓ merged")
	case b.ParentBehind == 0:
		status = "  " + lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Render(fmt.Sprintf("↑%d", b.ParentAhead))
	default:
		status = "  " + lipgloss.NewStyle().Foreground(ui.ColorParentDiverged).Render(fmt.Sprintf("↑%d ↓%d", b.ParentAhead, b.ParentBehind))
	}

	var when string
	if b.RelTime != "" {
		when = "  " + ui.StyleRelTime.Render(b.RelTime)
	}

	return prefix + name + status + desc + when
}
```

- [ ] **Step 5: Run tests + build + manual check**

Run: `go test ./cmd/pretty-git/ -run TestDividerWidth -v && go build -o ~/bin/pgit_local ./cmd/pretty-git`
Expected: PASS + clean build.
Manual: in `/tmp/pg-test`, `pgit_local list` shows root branches labelled `root`, the current branch with `● HEAD`, and relative times; the divider spans the terminal width. (Ask the human to confirm.)

- [ ] **Step 6: Commit**

```bash
git add cmd/pretty-git/list.go cmd/pretty-git/list_test.go
git commit -m "feat(list): width-aware divider, reltime, root label, HEAD badge"
```

---

## Task 7: Cleanup sweep keymap

**Files:**
- Create: `internal/ui/cleanup/keymap.go`

- [ ] **Step 1: Create the keymap**

Create `internal/ui/cleanup/keymap.go`:

```go
package cleanup

import "github.com/charmbracelet/bubbles/key"

type keyMap struct {
	Up      key.Binding
	Down    key.Binding
	Toggle  key.Binding // space — toggle the highlighted row
	All     key.Binding // a — toggle all merged rows
	Force   key.Binding // shift+D — force-include an unmerged row
	Confirm key.Binding // enter — go to confirm / execute delete
	Cancel  key.Binding // esc — back from confirm / quit
	Quit    key.Binding // ctrl+c
}

func defaultKeyMap() keyMap {
	return keyMap{
		Up:      key.NewBinding(key.WithKeys("up"), key.WithHelp("↑", "up")),
		Down:    key.NewBinding(key.WithKeys("down"), key.WithHelp("↓", "down")),
		Toggle:  key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "toggle")),
		All:     key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "all merged")),
		Force:   key.NewBinding(key.WithKeys("D"), key.WithHelp("shift+D", "force unmerged")),
		Confirm: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "delete")),
		Cancel:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Quit:    key.NewBinding(key.WithKeys("ctrl+c")),
	}
}
```

- [ ] **Step 2: Build**

Run: `go build ./internal/ui/cleanup/ 2>&1 | head` (will fail until model.go exists — acceptable; full build happens in Task 8).

- [ ] **Step 3: Commit**

```bash
git add internal/ui/cleanup/keymap.go
git commit -m "feat(cleanup): sweep keymap"
```

---

## Task 8: Cleanup sweep Model

**Files:**
- Create: `internal/ui/cleanup/model.go`
- Test: `internal/ui/cleanup/model_test.go`

- [ ] **Step 1: Write the failing selection-logic test**

Create `internal/ui/cleanup/model_test.go`:

```go
package cleanup

import "github.com/sai/pretty-git/internal/git"
import "testing"

func sample() []git.Branch {
	return []git.Branch{
		{Name: "main"},                                  // root, excluded as candidate? no parent -> not merged
		{Name: "a", Parent: "main", ParentAhead: 0},     // merged -> precheck
		{Name: "b", Parent: "main", ParentAhead: 0},     // merged -> precheck
		{Name: "c", Parent: "main", ParentAhead: 2},     // unmerged
		{Name: "cur", Parent: "main", IsCurrent: true},  // excluded (current)
		{Name: "r", IsRemote: true},                     // excluded (remote)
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
```

- [ ] **Step 2: Run to verify it fails**

Run: `go test ./internal/ui/cleanup/ -v`
Expected: FAIL — `undefined: New`.

- [ ] **Step 3: Implement the Model**

Create `internal/ui/cleanup/model.go`:

```go
package cleanup

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sai/pretty-git/internal/git"
	ui "github.com/sai/pretty-git/internal/ui"
)

const maxVisible = 12

type row struct {
	branch     git.Branch
	treePrefix string
	merged     bool
	checked    bool
	forced     bool // unmerged but explicitly force-included
}

type Model struct {
	rows        []row
	allBranches []git.Branch // full set, for reparent planning
	cursor      int
	offset      int
	visibleRows int
	width       int
	repoName    string

	confirming bool
	deleting   bool
	done       bool
	quitting   bool
	standalone bool // true when run by `pgit clean` (returns tea.Quit on finish)

	result string // summary after deletion
	err    string

	spinner spinner.Model
	keys    keyMap
}

type deleteDoneMsg struct {
	deleted    int
	reparented int
	target     string // grandparent target summary (first non-root target)
	err        error
}

// New builds a cleanup Model from the full local branch set. Candidates are the
// local, non-current branches; merged-into-parent ones start checked.
func New(branches []git.Branch, repoName string, w, h int) Model {
	nodes := ui.BuildBranchTree(branches, "")
	var rows []row
	for _, n := range nodes {
		b := n.Branch
		if b.IsRemote || b.IsCurrent {
			continue
		}
		merged := git.MergedIntoParent(b)
		rows = append(rows, row{
			branch:     b,
			treePrefix: n.TreePrefix,
			merged:     merged,
			checked:    merged,
		})
	}

	vis := len(rows)
	if vis > maxVisible {
		vis = maxVisible
	}
	if h > 6 && vis > h-6 {
		vis = h - 6
	}
	if vis < 1 {
		vis = 1
	}

	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Bold(true).Foreground(ui.ColorAccent)

	return Model{
		rows:        rows,
		allBranches: branches,
		visibleRows: vis,
		width:       w,
		repoName:    repoName,
		spinner:     sp,
		keys:        defaultKeyMap(),
	}
}

// Standalone marks this model as the top-level program (pgit clean), so it
// issues tea.Quit when finished. Nested use (branch browser) leaves it false.
func (m Model) Standalone() Model { m.standalone = true; return m }

func (m Model) Init() tea.Cmd { return m.spinner.Tick }

// Finished reports that the sweep is complete (deleted or user quit).
func (m Model) Finished() bool { return m.done || m.quitting }

// Result returns the post-deletion summary line (empty if user cancelled).
func (m Model) Result() string { return m.result }

func (m *Model) toggle() {
	if len(m.rows) == 0 {
		return
	}
	r := &m.rows[m.cursor]
	if !r.merged && !r.forced {
		return // unmerged rows need force, not space
	}
	r.checked = !r.checked
}

func (m *Model) force() {
	if len(m.rows) == 0 {
		return
	}
	r := &m.rows[m.cursor]
	if r.merged {
		return // already toggleable
	}
	r.forced = true
	r.checked = true
}

func (m *Model) toggleAllMerged() {
	// If every merged row is checked, uncheck them; else check all merged.
	allOn := true
	for _, r := range m.rows {
		if r.merged && !r.checked {
			allOn = false
			break
		}
	}
	for i := range m.rows {
		if m.rows[i].merged {
			m.rows[i].checked = !allOn
		}
	}
}

func (m Model) selectedNames() []string {
	var out []string
	for _, r := range m.rows {
		if r.checked {
			out = append(out, r.branch.Name)
		}
	}
	return out
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.WindowSizeMsg:
		m.width = msg.Width
		return m, nil

	case deleteDoneMsg:
		m.deleting = false
		if msg.err != nil {
			m.err = msg.err.Error()
			m.confirming = false
			return m, nil
		}
		summary := fmt.Sprintf("✓ deleted %d", msg.deleted)
		if msg.reparented > 0 {
			summary += fmt.Sprintf(" · reparented %d child", msg.reparented)
			if msg.reparented != 1 {
				summary += "ren"
			}
			if msg.target != "" {
				summary += " to " + msg.target
			}
		}
		m.result = summary
		m.done = true
		if m.standalone {
			return m, tea.Quit
		}
		return m, nil

	case tea.KeyMsg:
		if m.deleting {
			return m, nil
		}
		if m.confirming {
			switch {
			case key.Matches(msg, m.keys.Quit), key.Matches(msg, m.keys.Cancel):
				m.confirming = false
				return m, nil
			case key.Matches(msg, m.keys.Confirm):
				m.deleting = true
				return m, tea.Batch(m.spinner.Tick, m.doDelete())
			}
			return m, nil
		}
		switch {
		case key.Matches(msg, m.keys.Quit), key.Matches(msg, m.keys.Cancel):
			m.quitting = true
			if m.standalone {
				return m, tea.Quit
			}
			return m, nil
		case key.Matches(msg, m.keys.Up):
			if m.cursor > 0 {
				m.cursor--
				m.clampScroll()
			}
		case key.Matches(msg, m.keys.Down):
			if m.cursor < len(m.rows)-1 {
				m.cursor++
				m.clampScroll()
			}
		case key.Matches(msg, m.keys.Toggle):
			m.toggle()
		case key.Matches(msg, m.keys.All):
			m.toggleAllMerged()
		case key.Matches(msg, m.keys.Force):
			m.force()
		case key.Matches(msg, m.keys.Confirm):
			if len(m.selectedNames()) > 0 {
				m.confirming = true
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) clampScroll() {
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+m.visibleRows {
		m.offset = m.cursor - m.visibleRows + 1
	}
}

// doDelete deletes the checked branches, reparents surviving children, and
// purges the deleted branches' own metadata.
func (m Model) doDelete() tea.Cmd {
	names := m.selectedNames()
	forced := make(map[string]bool)
	for _, r := range m.rows {
		if r.checked && r.forced {
			forced[r.branch.Name] = true
		}
	}
	all := m.allBranches
	return func() tea.Msg {
		plan := git.ReparentPlan(all, names)
		var firstTarget string
		for _, t := range plan {
			if t != "" {
				firstTarget = t
				break
			}
		}
		deleted := 0
		for _, n := range names {
			if err := git.DeleteBranch(n, forced[n]); err != nil {
				return deleteDoneMsg{deleted: deleted, err: err}
			}
			git.PurgeMetadata(n)
			deleted++
		}
		if err := git.ApplyReparent(plan); err != nil {
			return deleteDoneMsg{deleted: deleted, reparented: len(plan), target: firstTarget, err: err}
		}
		return deleteDoneMsg{deleted: deleted, reparented: len(plan), target: firstTarget}
	}
}

func (m Model) View() string {
	if m.quitting && m.standalone {
		return ""
	}
	if m.done && m.standalone {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(ui.Header("⌫", "Cleanup merged", "", m.repoName,
		fmt.Sprintf("%d selected", len(m.selectedNames()))) + "\n")
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")

	if m.confirming {
		sb.WriteString(m.viewConfirm())
		return sb.String()
	}

	if len(m.rows) == 0 {
		sb.WriteString("  " + ui.StyleDim.Render("nothing to clean — no merged branches") + "\n")
		sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
		sb.WriteString("  " + ui.RenderHints([2]string{"esc", "quit"}))
		return sb.String()
	}

	end := m.offset + m.visibleRows
	if end > len(m.rows) {
		end = len(m.rows)
	}
	for i := m.offset; i < end; i++ {
		sb.WriteString(m.renderRow(i) + "\n")
	}

	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	if m.err != "" {
		sb.WriteString("  " + ui.StyleError.Render("✗ "+m.err) + "\n")
	}
	sb.WriteString("  " + ui.RenderHints(
		[2]string{"↑↓", "nav"},
		[2]string{"space", "toggle"},
		[2]string{"a", "all"},
		[2]string{"shift+D", "force"},
		[2]string{"enter", "delete"},
		[2]string{"esc", "cancel"},
	))
	return sb.String()
}

func (m Model) renderRow(i int) string {
	r := m.rows[i]
	b := r.branch

	box := "[ ]"
	if r.checked {
		box = "[" + lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓") + "]"
	}

	var status string
	switch {
	case r.merged:
		status = lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓ merged")
	default:
		status = lipgloss.NewStyle().Foreground(ui.ColorParentDiverged).
			Render(fmt.Sprintf("↑%d unmerged", b.ParentAhead))
	}

	parent := ui.StyleDim.Render("→ " + b.Parent)
	when := ui.StyleRelTime.Render(b.RelTime)
	line := fmt.Sprintf("%s %s  %s  %s  %s", box, b.Name, parent, status, when)

	if i == m.cursor {
		return lipgloss.NewStyle().
			Background(ui.ColorCursorBg).
			Foreground(ui.ColorCursorFg).
			Width(m.width - 2).
			Render("  » " + line)
	}
	return "    " + line
}

func (m Model) viewConfirm() string {
	names := m.selectedNames()
	plan := git.ReparentPlan(m.allBranches, names)

	var sb strings.Builder
	sb.WriteString("  " + ui.StyleWarning.Render(fmt.Sprintf("Delete %d branches?", len(names))) +
		"  " + ui.StyleDim.Render(strings.Join(names, ", ")) + "\n")
	if len(plan) > 0 {
		var children []string
		for c := range plan {
			children = append(children, c)
		}
		sb.WriteString("  " + ui.StyleDim.Render(fmt.Sprintf("↪ reparents %d child branch(es): ", len(plan))) +
			strings.Join(children, ", ") + "\n")
	}
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	if m.deleting {
		sb.WriteString("  " + m.spinner.View() + " " +
			lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true).Render("deleting…"))
		return sb.String()
	}
	sb.WriteString("  " + ui.RenderHints([2]string{"enter", "confirm"}, [2]string{"esc", "back"}))
	return sb.String()
}
```

- [ ] **Step 4: Run tests + build**

Run: `go test ./internal/ui/cleanup/ -v && go build ./internal/ui/cleanup/`
Expected: PASS (2 tests) + clean build.

- [ ] **Step 5: Commit**

```bash
git add internal/ui/cleanup/model.go internal/ui/cleanup/model_test.go
git commit -m "feat(cleanup): multi-select sweep Model with confirm + reparent"
```

---

## Task 9: `pgit clean` command

**Files:**
- Create: `cmd/pretty-git/clean.go`
- Modify: `cmd/pretty-git/main.go`

- [ ] **Step 1: Create the command**

Create `cmd/pretty-git/clean.go`:

```go
package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/sai/pretty-git/internal/git"
	cleanupui "github.com/sai/pretty-git/internal/ui/cleanup"
)

func runClean() {
	if git.CurrentBranch() == "" {
		fmt.Fprintln(os.Stderr, "pgit: not a git repository or detached HEAD")
		os.Exit(1)
	}

	branches, err := git.ListLocalBranches()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}

	// Any sweepable (merged-into-parent, non-current) candidates?
	hasCandidate := false
	for _, b := range branches {
		if !b.IsCurrent && git.MergedIntoParent(b) {
			hasCandidate = true
			break
		}
	}
	if !hasCandidate {
		fmt.Fprintln(os.Stderr, "pgit: nothing to clean — no merged branches")
		os.Exit(0)
	}

	repoName := git.RepoName()
	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		width, height = 120, 40
	}

	m := cleanupui.New(branches, repoName, width, height).Standalone()
	p := tea.NewProgram(m, tea.WithOutput(os.Stderr))
	result, err := p.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}
	if final, ok := result.(cleanupui.Model); ok && final.Result() != "" {
		fmt.Println(final.Result())
	}
}
```

- [ ] **Step 2: Wire dispatch + usage in `main.go`**

In `cmd/pretty-git/main.go`, add a case in the second switch (after `case "list":`):

```go
	case "clean":
		runWithUpdate("clean", runClean)
```

And add to `usage()` after the `list` line:

```go
		"  clean                     delete merged branches (cleanup sweep)\n" +
```

- [ ] **Step 3: Build + manual check**

Run: `go build -o ~/bin/pgit_local ./cmd/pretty-git`
Expected: clean build.
Manual: in `/tmp/pg-test` with at least one merged child branch, `pgit_local clean` opens the sweep, pre-checks merged branches; `enter` → confirm → `enter` deletes and prints `✓ deleted N …`. With no merged branches it prints "nothing to clean". (Ask the human to confirm.)

- [ ] **Step 4: Commit**

```bash
git add cmd/pretty-git/clean.go cmd/pretty-git/main.go
git commit -m "feat: pgit clean — standalone cleanup sweep command"
```

---

## Task 10: Branch browser — delete overlay (`Ctrl+X`)

**Files:**
- Modify: `internal/ui/branch/keymap.go`
- Modify: `internal/ui/branch/model.go`

- [ ] **Step 1: Add keybindings**

In `internal/ui/branch/keymap.go`, add to the `keyMap` struct:

```go
	Delete  key.Binding // ctrl+x: delete highlighted branch
	Cleanup key.Binding // ctrl+k: open cleanup sweep
```

In `defaultKeyMap`, add bindings:

```go
		Delete: key.NewBinding(
			key.WithKeys("ctrl+x"),
			key.WithHelp("ctrl+x", "delete"),
		),
		Cleanup: key.NewBinding(
			key.WithKeys("ctrl+k"),
			key.WithHelp("ctrl+k", "cleanup"),
		),
```

In `ShortHelp`, add `k.Delete` for `ModeSwitch` only:

```go
func (k keyMap) ShortHelp() []key.Binding {
	if k.mode == ModeSelect {
		return []key.Binding{k.Up, k.Down, k.Switch, k.EscBack}
	}
	return []key.Binding{k.Up, k.Down, k.Switch, k.Edit, k.Delete, k.Cleanup, k.EscBack}
}
```

- [ ] **Step 2: Add delete-overlay state + messages to the model**

In `internal/ui/branch/model.go`, add fields to `Model`:

```go
	// single-delete overlay
	deleting    bool
	delTarget   git.Branch
	delChildren []string
	delBusy     bool
```

Add a message type near the other msg types:

```go
type deletedMsg struct {
	err  error
	name string
}
```

- [ ] **Step 3: Route keys for delete + dispatch the overlay**

In `Model.Update`, extend the `tea.KeyMsg` branch (cleanup's `m.cleaning` is
handled at the top of `Update` in Task 11, not here):

```go
	case tea.KeyMsg:
		if m.editing {
			return m.updateEdit(msg)
		}
		if m.deleting {
			return m.updateDelete(msg)
		}
		return m.updateKeys(msg)
```

In `updateKeys`, add cases before the filter fallthrough:

```go
	case key.Matches(msg, m.keys.Delete):
		if m.mode == ModeSelect || len(m.filtered) == 0 {
			return m, nil
		}
		b := m.filtered[m.cursor].branch
		if b.IsRemote {
			return m, nil
		}
		if b.IsCurrent {
			m.err = "can't delete the current branch"
			return m, nil
		}
		m.deleting = true
		m.delTarget = b
		m.delChildren = git.Children(m.branches, b.Name)
		m.delBusy = false
		m.err = ""
		return m, nil
```

- [ ] **Step 4: Implement `updateDelete` + the delete command + reload**

Add to `model.go`:

```go
func (m Model) updateDelete(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.delBusy {
		return m, nil
	}
	merged := git.MergedIntoParent(m.delTarget)
	switch msg.String() {
	case "esc", "ctrl+c":
		m.deleting = false
		return m, nil
	case "enter":
		if !merged {
			return m, nil // unmerged: plain enter is inert; require shift+D
		}
		m.delBusy = true
		return m, doDelete(m.delTarget, m.branches, false)
	case "D": // shift+D — force
		m.delBusy = true
		return m, doDelete(m.delTarget, m.branches, true)
	}
	return m, nil
}

func doDelete(target git.Branch, all []git.Branch, force bool) tea.Cmd {
	return func() tea.Msg {
		if err := git.DeleteBranch(target.Name, force); err != nil {
			return deletedMsg{err: err, name: target.Name}
		}
		git.PurgeMetadata(target.Name)
		plan := git.ReparentPlan(all, []string{target.Name})
		_ = git.ApplyReparent(plan)
		return deletedMsg{name: target.Name}
	}
}

func reloadBranches() tea.Cmd {
	return func() tea.Msg {
		bs, err := git.ListLocalBranches()
		return reloadedMsg{branches: bs, err: err}
	}
}

type reloadedMsg struct {
	branches []git.Branch
	err      error
}
```

Handle the new messages in `Model.Update` (add cases alongside `editSavedMsg`):

```go
	case deletedMsg:
		m.delBusy = false
		m.deleting = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		return m, reloadBranches()

	case reloadedMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		local, remote := 0, 0
		for _, b := range msg.branches {
			if b.IsRemote {
				remote++
			} else {
				local++
			}
		}
		m.branches = msg.branches
		m.localCount, m.remoteCount = local, remote
		m.treeItems = buildRenderItems(msg.branches)
		m.filtered = m.treeItems
		m.applyFilter()
		if m.cursor >= len(m.filtered) {
			m.cursor = len(m.filtered) - 1
		}
		if m.cursor < 0 {
			m.cursor = 0
		}
		m.clampScroll()
		return m, nil
```

- [ ] **Step 5: Render the delete overlay**

In `Model.View`, after the `m.editing` check, add:

```go
	if m.deleting {
		return m.viewDelete()
	}
```

And add:

```go
func (m Model) viewDelete() string {
	var sb strings.Builder
	b := m.delTarget
	merged := git.MergedIntoParent(b)

	sb.WriteString(ui.Header(ui.IconBranches, "Branches", "", m.repoName, "delete") + "\n")
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")

	if merged {
		sb.WriteString("  " + ui.StyleWarning.Render("Delete branch") + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Render(b.Name) + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓ merged into "+b.Parent) + "\n")
	} else {
		sb.WriteString("  " + ui.StyleError.Render("Delete branch") + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Render(b.Name) + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorParentDiverged).Render(
				fmt.Sprintf("⚠ unmerged — %d commits not in parent", b.ParentAhead)) + "\n")
	}

	if len(m.delChildren) > 0 {
		target := b.Parent
		if target == "" {
			target = "root"
		}
		sb.WriteString("  " + ui.StyleDim.Render(fmt.Sprintf("↪ %d child(ren) will reparent to: ", len(m.delChildren))) +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Render(target) + "\n")
		sb.WriteString("    " + ui.StyleDim.Render(strings.Join(m.delChildren, ", ")) + "\n")
	}

	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	if m.delBusy {
		sb.WriteString("  " + m.spinner.View() + " " +
			lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true).Render("deleting…"))
		return sb.String()
	}
	if merged {
		sb.WriteString("  " + ui.RenderHints([2]string{"enter", "delete"}, [2]string{"esc", "cancel"}))
	} else {
		sb.WriteString("  " + ui.StyleDim.Render("enter (blocked)") + "   " +
			ui.RenderHints([2]string{"shift+D", "force-delete (data loss)"}, [2]string{"esc", "cancel"}))
	}
	return sb.String()
}
```

- [ ] **Step 6: Build + manual check**

Run: `go build -o ~/bin/pgit_local ./cmd/pretty-git && go vet ./...`
Expected: clean build (Task 10 is self-contained — it doesn't reference cleanup).
Manual: in `/tmp/pg-test`, highlight a merged branch with a child, `Ctrl+X` → overlay shows reparent notice → `enter` deletes and the tree refreshes with the child reparented. On an unmerged branch, `enter` does nothing; `shift+D` force-deletes. On the current branch, `Ctrl+X` shows the "can't delete" hint. (Ask the human to confirm.)

- [ ] **Step 7: Commit**

```bash
git add internal/ui/branch/keymap.go internal/ui/branch/model.go
git commit -m "feat(branch): ctrl+x delete overlay with reparent + reload"
```

---

## Task 11: Branch browser — nested cleanup sub-mode (`Ctrl+K`)

**Files:**
- Modify: `internal/ui/branch/model.go`

- [ ] **Step 1: Add cleanup sub-mode state + import**

In `internal/ui/branch/model.go`, add the import:

```go
	cleanupui "github.com/sai/pretty-git/internal/ui/cleanup"
```

Add fields to `Model`:

```go
	// cleanup sub-mode (Ctrl+K)
	cleaning bool
	cleanup  cleanupui.Model
```

- [ ] **Step 2: Open cleanup on `Ctrl+K`**

In `updateKeys`, add a case:

```go
	case key.Matches(msg, m.keys.Cleanup):
		if m.mode == ModeSelect {
			return m, nil
		}
		m.cleaning = true
		m.cleanup = cleanupui.New(m.branches, m.repoName, m.width, 0) // nested (not Standalone)
		m.err = ""
		return m, m.cleanup.Init()
```

- [ ] **Step 3: Delegate ALL messages to the nested model while cleaning**

The nested cleanup model issues its own async command (`deleteDoneMsg`) and
spinner ticks. Those messages are delivered to the **top-level** program — the
branch `Model.Update` — not to the child. So while `m.cleaning`, every message
must be forwarded to the cleanup model, not just key presses. Add this as the
**first statement** inside `func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd)`,
before the `switch msg := msg.(type)`:

```go
	// While the nested cleanup sweep is active, forward every message to it.
	if m.cleaning {
		if ws, ok := msg.(tea.WindowSizeMsg); ok {
			m.width = ws.Width // keep our own width current for when we return
		}
		updated, cmd := m.cleanup.Update(msg)
		m.cleanup = updated.(cleanupui.Model)
		if m.cleanup.Finished() {
			m.cleaning = false
			// A non-empty result means branches were deleted -> reload the tree.
			if m.cleanup.Result() != "" {
				return m, tea.Batch(reloadBranches(), m.spinner.Tick)
			}
			return m, m.spinner.Tick // restart our own spinner loop
		}
		return m, cmd
	}
```

(No `updateCleaning` helper and no `spinner.TickMsg` special-case are needed —
this single block handles keys, ticks, and the async delete result.)

In `Model.View`, after the `m.deleting` check, add:

```go
	if m.cleaning {
		return m.cleanup.View()
	}
```

- [ ] **Step 4: Build + manual check**

Run: `go build -o ~/bin/pgit_local ./cmd/pretty-git && go vet ./... && go test ./...`
Expected: clean build, all tests pass.
Manual: in `/tmp/pg-test`, `pgit_local branch` → `Ctrl+K` opens the sweep with merged branches pre-checked → `enter`/`enter` deletes → returns to the browser with the tree refreshed. `esc` in the sweep returns to the browser unchanged. (Ask the human to confirm.)

- [ ] **Step 5: Commit**

```bash
git add internal/ui/branch/model.go
git commit -m "feat(branch): ctrl+k nested cleanup sweep with reload"
```

---

## Task 12: Docs + final verification

**Files:**
- Modify: `docs/commands.md`

- [ ] **Step 1: Document delete/cleanup/clean**

In `docs/commands.md`, under `## pgit branch` Keybindings table, add rows:

```markdown
| `Ctrl+X` | Delete the selected branch (reparents its children; unmerged needs `Shift+D` to force) |
| `Ctrl+K` | Open the cleanup sweep (bulk-delete merged branches) |
```

Add a new section after `## pgit list`:

```markdown
## pgit clean

Bulk-delete branches that are fully merged into their `pgit-parent`.

```bash
pgit clean
```

Opens a multi-select sweep with merged branches pre-checked. Unmerged branches
are shown but require `Shift+D` to include (force). Deleting a branch reparents
any children to its parent (grandparent), keeping the tree intact. The same
screen is reachable via `Ctrl+K` in `pgit branch`. Prints
`✓ deleted N · reparented M children to <target>` on completion, or
`nothing to clean` when there are no merged branches.

### Keybindings

| Key | Action |
|-----|--------|
| `↑` / `↓` | Navigate |
| `Space` | Toggle the highlighted row |
| `a` | Toggle all merged rows |
| `Shift+D` | Force-include an unmerged row |
| `Enter` | Confirm → delete the checked set |
| `Esc` | Back from confirm / quit |
```

Also add `clean` to the command list under `## Version & help` overview if one exists.

- [ ] **Step 2: Full verification**

Run:

```bash
go build -o ~/bin/pgit_local ./cmd/pretty-git
go vet ./...
go test ./...
```

Expected: clean build, no vet issues, all tests pass.

- [ ] **Step 3: Manual acceptance pass against `/tmp/pg-test`**

Seed the repo with: `main`; `a` (parent main, merged) with child `a1`; `c`
(parent main, unmerged, 2 commits); `b` (root, no parent). Then verify:

1. `pgit_local list` — `b` shows `root`, current branch shows `● HEAD`, reltimes present, divider spans width.
2. `pgit_local branch` — filter pill `⌕ N/M`, typing highlights matches.
3. `Ctrl+X` on `a` — reparent notice for `a1`; `enter` deletes; `a1` now under `main`.
4. `Ctrl+X` on `c` — `enter` inert; `shift+D` force-deletes.
5. `Ctrl+K` — sweep pre-checks merged; delete; returns refreshed.
6. `pgit clean` — same sweep standalone; prints summary; "nothing to clean" when none.

(Ask the human to run these and confirm.)

- [ ] **Step 4: Commit**

```bash
git add docs/commands.md
git commit -m "docs: document branch delete, cleanup sweep, and pgit clean"
```

---

## Notes for the implementer

- **Never add `tea.WithAltScreen()`** — all programs render inline.
- The branch browser routes printable keys to the filter; only chords/arrows/enter/esc are free for actions. `ctrl+d`/`ctrl+u` are already PageDown/PageUp.
- `shift+D` arrives as the key string `"D"` (capital). Lowercase `d` would type into a filter — but the delete overlay and cleanup sweep have no always-on filter, so `"D"` is safe there.
- Reparent targets come from each branch's own `Parent` field (already loaded) — no extra git calls needed to plan.
- After any mutation in the branch browser, reload via `git.ListLocalBranches()` so `ParentAhead`/`ParentBehind` are recomputed correctly rather than patched in memory.
- Build target is always `~/bin/pgit_local`, never `pgit`.
```
