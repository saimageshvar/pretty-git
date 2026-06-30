# Command Reference

---

## pgit branch

Browse local branches and switch between them.

```bash
pgit branch
```

### What you see

A split-pane view: branch list on the left, branch details on the right. The current branch is shown first; others are sorted by most-recent commit.

The detail pane shows:
- Branch name and description
- Parent branch and relationship (merged / N ahead / diverged)

### Keybindings

| Key | Action |
|-----|--------|
| `↑` / `↓` | Navigate list |
| `Enter` | Switch to selected branch |
| `Ctrl+E` | Edit description and parent branch |
| `Ctrl+X` | Delete the selected branch (reparents its children; unmerged needs `Shift+D` to force) |
| `Ctrl+K` | Open the cleanup sweep (bulk-delete merged branches) |
| `Esc` | Clear filter / quit |
| `Ctrl+C` | Force quit |

### Branch metadata

`pgit` can store a **description** and a **parent branch** for each branch. These live in your local `.git/config` and are used across all commands.

```
branch.<name>.pgit-desc    # short description
branch.<name>.pgit-parent  # parent branch name
```

Edit them with `Ctrl+E` in the branch browser, or set them at creation time with `pgit checkout -b`.

---

## pgit checkout

Switch branches or create new ones.

### Usage

```bash
pgit checkout                            # same as pgit branch
pgit checkout <name>                     # switch if branch exists; open create form if not
pgit checkout -b                         # open create wizard on current branch
pgit checkout -b <name>                  # create wizard pre-filled with name
pgit checkout -b <name> -p <parent>      # create off <parent>, no TUI
pgit checkout -b <name> -p <parent> -d <desc>  # …with a description, no TUI
```

### Create wizard

Running `pgit checkout -b` opens a three-field form:

1. **Branch name** — text input
2. **Parent branch** — scrollable list of local branches (defaults to current branch)
3. **Description** — optional short text, stored in `.git/config`

Tab / Shift+Tab moves between fields. Enter on the last field creates the branch and switches to it.

### Flags

| Flag | Description |
|------|-------------|
| `-b` | Create mode — open the create wizard |
| `-p <branch>` | Parent branch — the new branch is **created from** it and records it as its parent |
| `-d <desc>` | Set the branch description |

The new branch always starts from its parent (or the current branch when no `-p` is given), so the recorded parent matches the real fork point.

When a name **and** a parent are given (`-b <name> -p <parent>`), the branch is created immediately without opening a TUI — description is optional. This is the path scripts and agents should use.

Run `pgit checkout --help` for the full command reference. Every command supports `-h`/`--help`.

---

## pgit list

Print the branch tree to the terminal, piped through your default pager (`less` by default).

```bash
pgit list
```

### What you see

A tree view of all local branches showing:
- **Parent-child relationships** — branches nested under their parent with `├─` and `└─` connectors
- **Current branch** — marked with ★
- **Description** — if set via `pgit branch` (Ctrl+E) or `pgit checkout -b`
- **Parent status** — `✓ merged`, `↑N` ahead, or `↑N ↓M` diverged

Output is piped through `less -FR` (respects `$PAGER` if set).

---

## pgit clean

Bulk-delete branches that are fully merged into their `pgit-parent`.

```bash
pgit clean
```

Opens a multi-select sweep with merged branches pre-checked. Unmerged branches
are shown but require `Shift+D` to include (force). Deleting a branch reparents
any children to its parent (grandparent), keeping the tree intact. The same
screen is reachable via `Ctrl+K` in `pgit branch`. Prints
`✓ deleted N · reparented M children to <target>` on completion (the
`to <target>` part only appears when there is a single reparent destination), or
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

---

## pgit log

Browse commit history with an inline detail pane.

```bash
pgit log          # commits on HEAD
pgit log <ref>    # commits on any branch, tag, or commit hash
```

Shows up to 200 commits.

### What you see

Left pane: commit list — short hash, author, relative date, subject line.
Right pane (open with `→`): full commit message, author email, absolute date, file change stats.

### Keybindings

The log view is fzf-style: every printable key types into an always-on filter, so navigation uses non-typing keys.

| Key | Action |
|-----|--------|
| *type any text* | Filter commits instantly (see Filtering) |
| `↑` / `↓` | Navigate commits |
| `PgUp` / `PgDn` or `Ctrl+U` / `Ctrl+D` | Page up / down |
| `→` | Open detail pane |
| `←` | Close detail pane (back to list) |
| `Ctrl+F` | Toggle the filter bar (My commits / Skip merges) |
| `Esc` | Clear the filter, or quit if it's already empty |
| `Ctrl+C` | Quit |

### Filtering

Start typing to filter. Filtering is two-stage:

1. **Instant** — the loaded commits are narrowed client-side as you type, matching subject, author, short hash, or message body.
2. **Full history** — after a brief pause a background `git log --grep` runs over the entire history (a "searching history…" loader shows while it's in flight) and merges in older matches beyond the loaded set.

Press `Ctrl+F` to open the boolean filter bar; `←`/`→` move between toggles, `Space` toggles, `Esc` exits:

- **My commits** — show only commits by your git user email
- **Skip merges** — hide merge commits

---

## pgit merge

Merge another branch into your current branch.

```bash
pgit merge
```

### What you see

The same interactive branch picker as `pgit branch`, in select mode. Choose a branch and press `Enter` to merge it into the branch you're currently on. Press `Esc` / `q` to cancel without merging.

### Behaviour

- Pre-flight checks abort with a message if you're not in a repo / on a detached HEAD, or if there are no other local branches to merge.
- Runs `git merge <selected>` with git's output passed straight through.
- **Success:** prints `✓ Merged '<branch>' into '<current>'`.
- **Conflicts:** `pgit` stays silent and lets git's own instructions (`git merge --continue`, `git merge --abort`) guide you.

---

## pgit prompt

Print compact git context for embedding in your shell prompt.

```bash
pgit prompt [flags]
```

Outputs nothing when not in a git repo or on a detached HEAD.

### Flags

| Flag | Default | Description |
|------|---------|-------------|
| `--shell bash` | — | Required for bash. Wraps ANSI escapes so line-length is counted correctly. |
| `--max-desc N` | `32` | Max characters of branch description to show. Set to `0` to hide. |
| `--newline` | off | Two-line layout — git info on line 1, arrow on line 2. |
| `--arrow CHAR` | `❯` | Arrow character. Only shown with `--newline`. |
| `--no-color` | off | Plain text, no ANSI colour codes. |

### Shell setup

See [docs/prompt.md](prompt.md) for setup instructions and examples.

---

## Version & help

```bash
pgit version      # also: pgit --version, pgit -v
pgit help         # also: pgit --help, pgit -h
```

`version` prints the build version, commit, and date. `help` (and a bare `pgit`) lists every command: `branch`, `checkout`, `log`, `merge`, `list`, `clean`, `prompt`.

---

## Environment variables

| Variable | Effect |
|----------|--------|
| `PGIT_NO_UPDATE_CHECK=1` | Disable the automatic update-available notification |

---

## Global notes

- All TUI views use **inline rendering** — they render inside the terminal's normal scrollback, not an alternate screen. After you quit, the output remains visible in your history.
- Mouse support is not enabled; all interaction is keyboard-driven.
- `pgit` requires `git` to be installed and available on your `$PATH`.
