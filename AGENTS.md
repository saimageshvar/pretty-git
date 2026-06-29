# AGENTS.md

This file provides guidance to AI coding agents (Claude Code, etc.) when working in this repository. `.claude/CLAUDE.md` is a symlink to this file.

## What this is

`pretty-git` (`pgit`) prettifies git output with aesthetic, information-dense, keyboard-driven TUI views — "fzf for your git workflow". Goals: fewer commands / more insight, vibrant UI, clarity over raw git output.

## Critical constraints

- **Inline rendering only — never use `tea.WithAltScreen()`.** The program renders inside the terminal's scrollback (like `fzf`), so output stays visible after quitting and history is preserved. This shapes every UI decision: views are capped to a handful of visible rows (`maxVisible`), not full-screen.
- **Build target for local testing is `pgit_local`, never `pgit`.** The point is to leave the user's already-installed `pgit` binary untouched while you iterate. After every code change, build with:
  ```bash
  go build -o ~/bin/pgit_local ./cmd/pretty-git
  ```
- **Test against `/tmp/pg-test`.** Create the repo if it doesn't exist, otherwise reuse it, and seed it with whatever branches, commits, and files the change under test needs (e.g. parent/child branches with `pgit-parent`/`pgit-desc` config, divergent history, uncommitted changes). Then run `pgit_local` there.
- For TUI behavior you can't observe directly, ask the human to run `pgit_local` and confirm the output before proceeding.

## Build, run, test

```bash
go build -o ~/bin/pgit_local ./cmd/pretty-git   # local build (do this after changes)
go test ./...                                    # all tests
go test ./internal/update/ -run TestName         # single test
go vet ./...                                      # vet
```

There are currently few tests (see `internal/update/update_test.go`); most behavior is verified by running the binary against `/tmp/pg-test` (see above).

## Architecture

The codebase follows **The Elm Architecture** via Bubble Tea (Model / Update / View). Layering:

- `cmd/pretty-git/` — one file per subcommand. `main.go` dispatches `os.Args[1]` to `runBranch` / `runCheckout` / `runLog` / `runMerge` / `runList` / `runPrompt`, each wrapped by `update.MaybeNotifyAndUpdate` (the auto-update check). Subcommand files wire up the git layer and launch the relevant TUI.
- `internal/git/git.go` — all git operations, shelling out to `git`. The central type is `Branch`, which carries not just git state (ahead/behind, upstream, hash) but `pgit`'s own metadata: `Parent`, `Description`, and parent-relative `ParentAhead`/`ParentBehind`.
- `internal/ui/` — TUI code. Shared styling lives in `style.go` (the adaptive light/dark color palette — synthwave neon on dark, jewel tones on light). Each interactive command has its own subpackage (`branch/`, `checkout/`, `log/`) containing a `model.go` (Elm model + Update/View) and usually a `keymap.go` (Bubbles `key.Binding` definitions + help). Tree-style rendering uses box-drawing connectors (`├─`, `└─`, `│`).
- `internal/update/` — once-per-24h GitHub release check with an interactive "Update now? [Y/n]" prompt. Disabled by `PGIT_NO_UPDATE_CHECK=1`.

### Branch metadata model (core concept)

`pgit`'s distinguishing feature is **parent tracking + descriptions** stored in local `.git/config`:

```
branch.<name>.pgit-parent   # parent branch name (empty = root)
branch.<name>.pgit-desc     # short description
```

This metadata powers the branch tree (`pgit list`), the split-pane detail view, parent-relative ahead/behind status, and the shell prompt. Set it via `pgit checkout -b <name> -p <parent> -d <desc>` or edit later with `Ctrl+E` in the branch browser. Many downstream consumers (and external tooling like the `pgit` skill / `raise-pr` base detection) depend on these config keys — preserve their names.

## Commands (current)

`branch`, `checkout`, `log`, `merge`, `list`, `prompt`. **`stash` was removed** (commit `cf1fb49`) and `list` added in its place. The source of truth for available commands is `cmd/pretty-git/main.go`.

- `merge` reuses the branch picker in select mode (`branchui.ModeSelect`), then runs `git merge <selected>` into the current branch with passthrough output — git's own conflict guidance is left intact.
- `list` prints the parent/child branch tree (built in `cmd/pretty-git/list.go`) through `$PAGER` (default `less -FR`); the interactive `branch` browser shows the same data in a split pane.

> ⚠️ A dead `internal/ui/stash/` package remains from the removed `stash` command — remove it when you next touch that area.

## Conventions

- **Go**, module path `github.com/sai/pretty-git` (note: `sai`, not `saimageshvar`), Go 1.24.
- TUI via Bubble Tea + Bubbles + Lip Gloss. Offline reference docs for all three are in `references/` — consult them before reaching for the network.
- Output must be **colourful, vibrant, and scannable** — use the shared palette in `internal/ui/style.go` (don't hardcode new colors ad hoc), box-drawing trees, status markers/icons, and clear visual hierarchy.
- Mouse support is intentionally off; everything is keyboard-driven.
- Design specs and implementation plans live in `docs/superpowers/specs/` and `docs/superpowers/plans/`.

## Releasing

Tag-driven via GoReleaser + GitHub Actions (`.github/workflows/release.yaml`): push a `vMAJOR.MINOR.PATCH` tag → builds Linux/macOS amd64+arm64, packages a `.deb`, publishes a GitHub Release with checksums. The released binary is named `pgit`. See `RELEASING.md`.
