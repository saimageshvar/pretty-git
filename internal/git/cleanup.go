package git

import (
	"fmt"
	"os/exec"
	"strings"
)

// MergedIntoParent reports whether every commit on the branch is already in its
// recorded pgit-parent. A branch with no parent — or one whose parent ref no
// longer resolves (ParentKnown false) — is never "merged into parent", so a
// dangling parent can't masquerade as merged and get pre-selected for deletion.
func MergedIntoParent(b Branch) bool {
	return b.Parent != "" && b.ParentKnown && b.ParentAhead == 0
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
	exists := make(map[string]bool, len(branches))
	for _, b := range branches {
		parentOf[b.Name] = b.Parent
		exists[b.Name] = true
	}
	// Walk up to the nearest ancestor that both survives the sweep AND still
	// exists. A deleted ancestor is skipped to its own parent; a missing one
	// (dangling parent link) can't be walked further, so it resolves to root —
	// never reparent a survivor onto a branch that isn't there.
	resolve := func(p string) string {
		seen := make(map[string]bool)
		for p != "" && (del[p] || !exists[p]) {
			if seen[p] {
				return "" // cycle → treat as root
			}
			seen[p] = true
			p = parentOf[p] // "" when p is unknown (dangling)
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

// DeleteFailure records a branch that could not be deleted, with git's reason.
type DeleteFailure struct {
	Name string
	Err  string
}

// PlannedDelete describes one branch to remove in a sweep.
type PlannedDelete struct {
	Name       string
	Parent     string // pgit-parent, used to verify containment for auto deletes
	UserForced bool   // user explicitly force-included an unmerged branch (Shift+D)
}

// SweepResult summarizes a bulk-delete sweep.
type SweepResult struct {
	Deleted     []string        // branches successfully deleted, in attempt order
	Failed      []DeleteFailure // branches git refused to delete
	Reparented  int             // surviving children moved to a new parent
	Target      string          // the unambiguous reparent destination, if any
	ReparentErr error           // first error while rewriting pgit-parent, if any
}

// SweepDelete deletes each planned branch, PURGING the metadata of each one that
// is removed, then reparents the surviving children of the branches that were
// ACTUALLY deleted. A failure to delete one branch is recorded and the sweep
// continues — it never aborts the remaining deletions. Reparenting keys off the
// deleted set (not the requested set) so children of a branch that failed to
// delete keep their still-present parent.
//
// Force-deletion (`git branch -D`) is used only when it is SAFE to skip git's
// merge check: either the user explicitly force-included the branch, or the
// branch is provably contained in an existing parent (all its commits are
// reachable from the parent, so nothing is lost). An "auto" delete whose parent
// cannot be verified (e.g. the parent was deleted) falls back to `git branch -d`,
// which refuses to drop unmerged commits — surfacing the branch as a failure
// rather than silently destroying work.
func SweepDelete(all []Branch, dels []PlannedDelete) SweepResult {
	var res SweepResult
	// Decide force up front, against the repo state BEFORE any deletion — a
	// contained child must still qualify even if its parent is deleted earlier
	// in this same sweep.
	force := make([]bool, len(dels))
	for i, d := range dels {
		force[i] = d.UserForced || ContainedInParent(d.Name, d.Parent)
	}
	for i, d := range dels {
		if err := DeleteBranch(d.Name, force[i]); err != nil {
			res.Failed = append(res.Failed, DeleteFailure{Name: d.Name, Err: err.Error()})
			continue
		}
		PurgeMetadata(d.Name)
		res.Deleted = append(res.Deleted, d.Name)
	}

	plan := ReparentPlan(all, res.Deleted)
	res.Reparented = len(plan)
	// Only name a target when it's unambiguous: a single distinct non-empty
	// destination. Multiple distinct targets (or all-to-root) → no "to X".
	targetSet := make(map[string]bool)
	for _, t := range plan {
		if t != "" {
			targetSet[t] = true
		}
	}
	if len(targetSet) == 1 {
		for t := range targetSet {
			res.Target = t
		}
	}
	res.ReparentErr = ApplyReparent(plan)
	return res
}

// ContainedInParent reports whether the branch is fully contained in its
// (existing) pgit-parent — every commit reachable from it is also reachable
// from the parent, so force-deleting it loses no work. Returns false when there
// is no parent or the parent ref does not resolve, so an unverifiable parent is
// never trusted as a licence to force-delete.
func ContainedInParent(name, parent string) bool {
	return parent != "" && IsAncestor(name, parent)
}

// IsAncestor reports whether ancestor is fully contained in descendant — i.e.
// every commit reachable from ancestor is also reachable from descendant. It
// returns false if either ref does not resolve, so an invalid/deleted parent is
// treated as "not contained" rather than trusted.
func IsAncestor(ancestor, descendant string) bool {
	return exec.Command("git", "merge-base", "--is-ancestor", ancestor, descendant).Run() == nil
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
