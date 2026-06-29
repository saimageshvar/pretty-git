# Branch delete + cleanup, and five UX polish items — Design

Date: 2026-06-29
Status: Approved (brainstorm), pending implementation plan

## Summary

Add safe branch **deletion** and a **cleanup sweep** to `pgit`, plus five
scannability/discoverability improvements. Deletion is exposed three ways that
share one engine:

- `Ctrl+X` in the `pgit branch` browser — delete the highlighted branch.
- `Ctrl+K` in the browser — open the multi-select cleanup sweep.
- `pgit clean` — a standalone command that opens the same sweep directly.

Bundled UX items:

1. **Discoverable, stylish filter** (branch + log).
2. **Match-substring highlighting** in filtered results.
3. **Fix + enrich `pgit list`** (terminal-width divider, relative time).
4. **Stronger current-branch emphasis** in the tree.
5. **"root" label** for parent-less branches instead of a blank cell.

This serves pgit's stated goal — *fewer commands / more insight* — by turning
metadata it already computes (`✓ merged` vs `pgit-parent`) into one-keystroke
cleanup, and by acting on the branch graph rather than wrapping a generic git
verb.

## Decisions locked during brainstorm

- **"Merged" = merged into the branch's `pgit-parent`** — reuse the existing
  `ParentAhead == 0` status. No new ahead/behind computation against a base
  branch.
- **Unmerged deletes are gated** — merged branches delete on a normal confirm
  (`git branch -d`); unmerged branches require an explicit force step
  (`git branch -D` behind `shift+D`), never plain `enter`.
- **Children auto-reparent with a visible notice** — when a deleted branch has
  children in the pgit tree, each child's `pgit-parent` is rewritten to the
  deleted branch's parent (grandparent); if the grandparent is empty the child
  becomes a root. The confirm step and result line state how many children moved
  and to where.
- **Sweep scope = merged preselected, unmerged force-only** — the cleanup view
  lists merged branches pre-checked and unmerged branches unchecked (includable
  via `shift+D`), in one unified list.
- **Surface = Option A + standalone command** — in-browser chords *and*
  `pgit clean`, both driving the same cleanup engine.

## Keybinding constraint (load-bearing)

The branch browser (like `log`) is fzf-style: every printable key feeds an
**always-on filter**, so action keys must be non-printable chords. Existing
chords are `ctrl+e` (edit), `ctrl+u`/`ctrl+d` (page up/down — **`ctrl+d` is
taken**), `ctrl+c` (quit), plus `enter`/`esc`/arrows.

- **`Ctrl+X`** — delete highlighted branch (free; mnemonic "cut").
- **`Ctrl+K`** — open cleanup sweep (free; mnemonic "kill stale").

The **cleanup sweep drops the always-on filter** so `space` (toggle) and `a`
(toggle-all) are available as selection keys. The candidate list is bounded
(merged + unmerged locals), so live filtering is unnecessary there.

## Architecture

A new reusable cleanup Model owns the multi-select sweep; the browser nests it
as a sub-mode (mirroring the existing `editing` sub-mode), and `pgit clean`
launches it standalone. Single delete is a lightweight confirm overlay inside
the branch model. All git mutation lives in the git layer.

```
cmd/pretty-git/
  clean.go          NEW — runClean(): launch cleanup Model standalone
  main.go           EDIT — dispatch "clean" + usage line
  list.go           EDIT — UX#3 (width + reltime + root label + HEAD emphasis)

internal/git/git.go EDIT — DeleteBranch, BranchChildren, ReparentChildren,
                            metadata cleanup; reuse ParentAhead==0 + SetParent/
                            UnsetParent/UnsetDescription

internal/ui/
  style.go          EDIT — styles for filter pill, match highlight, HEAD badge,
                            root label (use existing palette colors)
  render.go         EDIT/NEW — shared FilterPill() + HighlightMatch() helpers
  cleanup/
    model.go        NEW — multi-select sweep Model (Elm), confirm step, result
    keymap.go       NEW — ↑↓ / space / a / shift+D / enter / esc
  branch/
    model.go        EDIT — Ctrl+X confirm overlay; Ctrl+K nests cleanup sub-mode;
                            apply filter pill, match highlight, HEAD, root label
    keymap.go       EDIT — add Delete (ctrl+x), Cleanup (ctrl+k) bindings + help
  log/
    model.go        EDIT — apply filter pill + match highlight
```

### Data flow — delete

1. UI calls `git.DeleteBranch(name, force)`. Merged → `force=false` (`-d`);
   forced unmerged → `force=true` (`-D`).
2. On success, UI calls `git.ReparentChildren(name, grandparent)` then clears
   the deleted branch's own `pgit-parent`/`pgit-desc`.
3. Browser rebuilds its in-memory tree (same path as edit-save) and stays open;
   `pgit clean` prints a result line and exits.

The grandparent for a branch is the value of its own `pgit-parent` (already on
the `Branch` struct), so reparent targets are known without extra git calls.

## Component contracts

### git layer (`internal/git/git.go`)

- `DeleteBranch(name string, force bool) error` — `git branch -d|-D <name>`;
  surfaces git's stderr on failure (consistent with existing helpers). Caller is
  responsible for not passing the current branch.
- `BranchChildren(name string) []string` — names whose `pgit-parent == name`,
  read from the existing local-config map. Stable order.
- `ReparentChildren(deleted, grandparent string) error` — for each child:
  `SetParent(child, grandparent)`, or `UnsetParent(child)` when `grandparent ==
  ""`. Best-effort: collects and returns the first error but attempts all.
- Reuse: `UnsetParent`, `UnsetDescription`, `ParentAhead`, `SetParent`,
  `CurrentBranch`.

"Merged into parent" is `b.Parent != "" && b.ParentAhead == 0`. A branch with no
parent is **not** auto-swept (it has no merge target); it can still be deleted
via `Ctrl+X` (treated as unmerged → force gate, since we can't prove safety).

### cleanup Model (`internal/ui/cleanup/`)

- Input: `[]git.Branch` (locals), repo name, terminal size. Current branch and
  remotes are excluded from the candidate list.
- State: per-row `checked` and `forced` flags; a `confirming` step; a final
  `result` summary. Pre-check rule: merged-into-parent → checked.
- Keys: `↑/↓` nav, `space` toggle, `a` toggle-all (merged rows only), `shift+D`
  force-include an unmerged row (sets `forced`, checks it), `enter` →
  confirm step → delete, `esc` cancel/back.
- Confirm step shows: count to delete, the names, and "↪ reparents N child
  branches to <targets>" computed across the whole selected set (a child of one
  doomed branch that is itself doomed is not counted as a survivor to reparent).
- On confirm: delete in dependency-safe order (children before parents among the
  selected set isn't required for `-d`, but reparent must run for *surviving*
  children only). Result line: `✓ deleted N · reparented M children to <target>`.
- Reusable: the same Model is embedded by the branch browser (sub-mode) and run
  standalone by `pgit clean`. Standalone exit prints the result line to stdout.

### branch browser (`internal/ui/branch/model.go`)

- New `Ctrl+X` confirm overlay (one branch):
  - Merged: shows reparent notice (if any children); `enter` deletes, `esc`
    cancels.
  - Unmerged / parent-less: shows `⚠ unmerged — N commits not in parent`; plain
    `enter` is inert; `shift+D` force-deletes; `esc` cancels.
  - Current branch: `Ctrl+X` is a no-op with a brief hint ("can't delete the
    current branch").
- New `Ctrl+K` enters the nested cleanup sub-mode; on exit, refresh tree + return
  to list (cursor restored like the edit-save path).
- Apply the shared filter pill, match highlight, HEAD emphasis, and root label.

### Shared UI helpers (`internal/ui/`)

- `HighlightMatch(text, query string, base lipgloss.Style) string` — case-
  insensitive first-match span styled bold + `ColorKeyHint`, rest in `base`.
  Returns `base.Render(text)` when query is empty or absent. Must be safe inside
  a selected-row background.
- `FilterPill(value, placeholder string, active bool, shown, total int) string`
  — `⌕` glyph + field (placeholder when empty) + `shown/total` count; accent
  border/label when active. Shared by branch + log footers.

## UX item details

1. **Filter pill** — replaces the bare `filter: ▏`. Always visible; reads `⌕
   type to filter…` empty, lights up when text present, shows `shown/total`.
   Communicates the otherwise-surprising "typing filters" behavior.
2. **Match highlight** — branch name + description (browser), commit subject +
   author + short hash (log). Uses `HighlightMatch`.
3. **`pgit list` fix** — replace `strings.Repeat("─", 80)` with detected width
   (`term.GetSize` on the controlling tty / stderr fd; fallback 80 when not a
   tty, since output is piped to the pager). Add relative time and align the
   parent-status column with the browser. Also apply root label + HEAD emphasis.
4. **Current-branch emphasis** — a persistent `● HEAD` badge (accent/green) on
   the current branch row even when it isn't the cursor, in browser, cleanup
   list, and `pgit list`.
5. **"root" label** — parent-less branches render a dim `root` in the "vs
   parent" column instead of a blank cell (browser + `pgit list`).

## Error handling

- Delete failures (e.g. git refuses) surface git's stderr in the existing error
  line; the overlay/sweep stays open so the user can retry or cancel.
- Reparent is best-effort; if a child's `SetParent` fails, the delete is not
  rolled back (the branch is already gone), but the result line notes the
  reparent error so the user can fix metadata via `Ctrl+E`.
- `pgit clean` with zero candidates prints "nothing to clean — no merged
  branches" and exits 0 without launching the TUI.

## Testing

First real unit tests for `internal/git` and `internal/ui`:

- `BranchChildren` / reparent-target computation (grandparent, root fallback,
  multi-level, deleted-set survivors).
- Merged detection (`Parent != "" && ParentAhead == 0`).
- `HighlightMatch` (no match, mid-string, case-insensitive, empty query, full
  match).
- `pgit list` width selection (tty vs piped fallback).

TUI flows verified by building `pgit_local` and running against a seeded
`/tmp/pg-test` containing: `main`; a merged branch with a child; an unmerged
branch; a parent-less (root) branch; the current branch. Interactive behavior
(overlays, sweep, refresh) confirmed by the human running `pgit_local`.

## Out of scope

- Remote branch deletion (`git push --delete`).
- Restack/rebase, `pgit pr`, `--json`, and other roadmap items.
- Multi-select *switch* (selection is delete-only here).
- Live filtering inside the cleanup sweep.
