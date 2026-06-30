package main

// commandHelp returns detailed, agent-friendly help for a single command,
// shown for `pgit <command> -h` / `--help`. Each ends with a trailing newline.
func commandHelp(cmd string) string {
	switch cmd {
	case "branch":
		return `pgit branch — browse and switch branches

Usage:
  pgit branch                  open the interactive branch browser

An fzf-style split view: branch list on the left, details on the right.
Type to filter instantly; the current branch is marked with ★.

Keys:
  type        filter by name/description
  ↑ / ↓       navigate
  PgUp/PgDn   page
  enter       switch to the selected branch
  ctrl+e      edit the branch's parent and description
  ctrl+x      delete the selected branch (shift+D to force unmerged)
  ctrl+k      open the cleanup sweep (delete merged branches)
  esc         clear the filter, or quit if empty
  ctrl+c      quit

See also: pgit list (static tree), pgit checkout (create branches).
`
	case "checkout":
		return `pgit checkout — switch branches or create new ones

Usage:
  pgit checkout                                  browse & switch branches (interactive)
  pgit checkout <name>                           switch to <name>; if missing, open the create form
  pgit checkout -b                               open the create-branch wizard
  pgit checkout -b <name>                        open the wizard, name pre-filled
  pgit checkout -b <name> -p <parent>            create <name> off <parent> (no TUI)
  pgit checkout -b <name> -p <parent> -d <desc>  …and set a description (no TUI)

Flags:
  -b            create mode
  -p <branch>   parent branch — the new branch is created FROM this branch and
                recorded as its parent (drives the tree, vs-parent status, PR base)
  -d <desc>     short description, stored in git config

Notes:
  • With a name AND a parent, the branch is created without opening the TUI —
    this is the path for scripts and agents. Description is optional.
  • The new branch always starts from its parent. Without -p it starts from the
    current branch and records no parent.
  • Parent and description live in .git/config:
    branch.<name>.pgit-parent / branch.<name>.pgit-desc

Examples:
  pgit checkout -b feat/auth -p main
  pgit checkout -b fix/login -p release/1.2 -d "redirect bug"
`
	case "list":
		return `pgit list — print the branch tree

Usage:
  pgit list                    print the parent/child branch tree to your pager

A static, scannable tree of all local branches with descriptions and
vs-parent status (✓ merged, ↑N ahead, ↑N ↓M diverged). The current branch
is marked with ● HEAD. Output is piped through $PAGER (default: less -FR).
`
	case "clean":
		return `pgit clean — delete merged branches

Usage:
  pgit clean                   open the multi-select cleanup sweep

Branches fully merged into their pgit-parent are pre-checked; unmerged
branches require shift+D to force-include. Deleting a branch reparents its
children to its parent (grandparent), keeping the tree intact. Also reachable
via ctrl+k in pgit branch.

Keys:
  ↑ / ↓       navigate
  space       toggle the highlighted row
  a           toggle all merged rows
  shift+D     force-include an unmerged row
  enter       delete the checked set
  esc         cancel / quit
`
	case "log":
		return `pgit log — browse commit history

Usage:
  pgit log                     commits on HEAD
  pgit log <ref>               commits on any branch, tag, or commit

An fzf-style split view (up to 200 commits) with an inline detail pane.

Keys:
  type        filter instantly (subject/author/hash; full-history grep runs in the background)
  ↑ / ↓       navigate
  PgUp/PgDn   page
  →           open the detail pane   ← back to the list
  ctrl+f      toggle filters (My commits / Skip merges)
  esc         clear the filter, or quit if empty
  ctrl+c      quit
`
	case "merge":
		return `pgit merge — merge a branch into the current one

Usage:
  pgit merge                   pick a branch and merge it into the current branch

Opens the branch picker; press enter to merge the selected branch into the
branch you're on. On success prints "✓ Merged …"; on conflict prints a summary
of the conflicted files and the git merge --continue / --abort next steps.
`
	case "prompt":
		return `pgit prompt — git context for your shell prompt

Usage:
  pgit prompt [flags]          print a compact git segment (nothing outside a git repo)

Flags:
  --shell bash    wrap ANSI escapes for bash line-length counting
  --max-desc N    max chars of description to show (default 32; 0 = hide)
  --newline       two-line layout (git info on line 1, arrow on line 2)
  --arrow CHAR    arrow char for --newline (default ❯)
  --no-color      plain text, no ANSI colour

zsh:   PROMPT='$(pgit prompt) '$PROMPT
bash:  PS1='$(pgit prompt --shell bash) '$PS1
`
	}
	return usage()
}
