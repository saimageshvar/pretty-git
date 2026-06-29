package main

import (
	"fmt"
	"os"
	"os/exec"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/sai/pretty-git/internal/git"
	ui "github.com/sai/pretty-git/internal/ui"
	branchui "github.com/sai/pretty-git/internal/ui/branch"
)

func runMerge() {
	// ── Pre-flight checks ──────────────────────────────────────────────
	currentBranch := git.CurrentBranch()
	if currentBranch == "" {
		fmt.Fprintln(os.Stderr, "pgit: not a git repository or detached HEAD")
		os.Exit(1)
	}

	branches, err := git.ListLocalBranches()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}

	// Count branches excluding the current one
	mergeable := 0
	for _, b := range branches {
		if !b.IsCurrent {
			mergeable++
		}
	}
	if mergeable == 0 {
		fmt.Fprintln(os.Stderr, "pgit: no other local branches to merge")
		os.Exit(0)
	}

	repoName := git.RepoName()

	width, height, err := term.GetSize(int(os.Stdout.Fd()))
	if err != nil {
		width, height = 120, 40
	}

	// ── Open branch picker in select mode ──────────────────────────────
	m := branchui.New(branches, repoName, width, height, branchui.ModeSelect).
		WithSelectPrompt(currentBranch)

	p := tea.NewProgram(m, tea.WithOutput(os.Stderr))
	result, err := p.Run()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}

	final, ok := result.(branchui.Model)
	if !ok || final.SwitchedTo() == "" {
		return // user quit without selecting
	}

	selectedBranch := final.SwitchedTo()

	// ── Run git merge with passthrough output ──────────────────────────
	cmd := exec.Command("git", "merge", selectedBranch)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	err = cmd.Run()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			// Non-exit error (e.g. command not found)
			fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
			os.Exit(1)
		}
	}

	switch exitCode {
	case 0:
		fmt.Printf("✓ Merged '%s' into '%s'\n", selectedBranch, currentBranch)
	case 1:
		// Conflicts — git printed its own diagnostics above; add a styled,
		// scannable summary of the conflicted files and how to proceed.
		printConflictSummary(selectedBranch, currentBranch)
	default:
		os.Exit(exitCode)
	}
}

// printConflictSummary lists the conflicted files and the standard next steps
// after a merge that stopped on conflicts.
func printConflictSummary(from, into string) {
	files := git.ConflictedFiles()

	title := ui.StyleError.Render(fmt.Sprintf("✗ Merge conflict: '%s' → '%s'", from, into))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, title)

	if len(files) > 0 {
		noun := "file"
		if len(files) != 1 {
			noun = "files"
		}
		fmt.Fprintln(os.Stderr, "  "+ui.StyleDim.Render(fmt.Sprintf("%d %s conflicted:", len(files), noun)))
		for _, f := range files {
			fmt.Fprintln(os.Stderr, "    "+ui.StyleWarning.Render("• ")+f)
		}
	}

	cont := ui.StyleKeyHint.Render("git merge --continue")
	abort := ui.StyleKeyHint.Render("git merge --abort")
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, "  "+ui.StyleDim.Render("resolve, then: ")+cont)
	fmt.Fprintln(os.Stderr, "  "+ui.StyleDim.Render("or abort with: ")+abort)
	os.Exit(1)
}
