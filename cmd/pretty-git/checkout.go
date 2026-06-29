package main

import (
	"flag"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/sai/pretty-git/internal/git"
	checkoutui "github.com/sai/pretty-git/internal/ui/checkout"
)

// runCheckout handles:
//   pgit checkout            → branch switcher UI (same as pgit branch)
//   pgit checkout <name>     → switch directly if exists; open create form if not
//   pgit checkout -b [name]  → open create-branch form
func runCheckout(args []string) {
	// ── No args: open branch switcher ──────────────────────────────────────
	if len(args) == 0 {
		runBranch()
		return
	}

	// ── Branch name (no dash prefix): switch or create ─────────────────────
	if !strings.HasPrefix(args[0], "-") {
		name := args[0]
		if git.BranchExists(name) {
			if err := git.SwitchBranch(name); err != nil {
				fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
				os.Exit(1)
			}
			fmt.Printf("✓ Switched to '%s'\n", name)
			return
		}
		// Branch doesn't exist — open create form with name pre-filled
		runCheckoutCreate([]string{"-b", name})
		return
	}

	if args[0] != "-b" {
		fmt.Fprintln(os.Stderr, "usage: pgit checkout [-b [branch-name] [-p parent] [-d description]]")
		os.Exit(1)
	}
	runCheckoutCreate(args)
}

// runCheckoutCreate handles `pgit checkout -b [name] [-p parent] [-d desc]`.
func runCheckoutCreate(args []string) {

	fs := flag.NewFlagSet("checkout -b", flag.ExitOnError)
	parentFlag := fs.String("p", "", "parent branch")
	descFlag := fs.String("d", "", "branch description")

	// The first positional arg after "-b" is the branch name (optional).
	// Parse remaining args after "-b".
	remaining := args[1:]
	// Separate branch name from flags (branch name must come before any -flag).
	var branchName string
	if len(remaining) > 0 && !strings.HasPrefix(remaining[0], "-") {
		branchName = remaining[0]
		remaining = remaining[1:]
	}

	if err := fs.Parse(remaining); err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}

	parent := *parentFlag
	desc := *descFlag

	// Auto-prefill parent from the current branch when not explicitly provided.
	// initialParent is used for the TUI form; parent (flag value) drives the
	// "skip TUI" shortcut so auto-fill never bypasses the form.
	initialParent := parent
	if initialParent == "" {
		initialParent = git.CurrentBranch()
	}

	// ── Name + parent provided: create directly without TUI ─────────────────
	// The branch is created FROM the parent, so the recorded parent always
	// matches the real fork point. Description is optional. This is the path
	// scripts and agents use.
	if branchName != "" && parent != "" {
		if err := git.CreateBranch(branchName, parent); err != nil {
			fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
			os.Exit(1)
		}
		if err := git.SetParent(branchName, parent); err != nil {
			fmt.Fprintf(os.Stderr, "pgit: warning: could not set parent: %v\n", err)
		}
		if desc != "" {
			if err := git.SetDescription(branchName, desc); err != nil {
				fmt.Fprintf(os.Stderr, "pgit: warning: could not set description: %v\n", err)
			}
		}
		printCreated(branchName, parent, desc)
		return
	}

	// ── At least one field missing: open TUI form ───────────────────────────
	branches, err := git.ListLocalBranches()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}

	repoName := git.RepoName()

	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		width, height = 120, 40
	}

	m := checkoutui.New(branches, repoName, width, height,
		branchName, initialParent, desc)

	p := tea.NewProgram(m, tea.WithOutput(os.Stderr))
	result, err := p.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}

	final, ok := result.(checkoutui.Model)
	if !ok || final.WasQuit() {
		return
	}

	r := final.Result()
	printCreated(r.Name, r.Parent, r.Description)
}

func printCreated(name, parent, desc string) {
	fmt.Printf("✓ Created branch '%s'\n", name)
	fmt.Printf("  Branch: %s\n", name)
	if parent != "" {
		fmt.Printf("  Parent: %s\n", parent)
	}
	if desc != "" {
		fmt.Printf("  Desc:   %s\n", desc)
	}
}
