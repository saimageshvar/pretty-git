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
		seen := make(map[string]bool)
		for p != "" && del[p] {
			if seen[p] {
				return "" // cycle → treat as root
			}
			seen[p] = true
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
