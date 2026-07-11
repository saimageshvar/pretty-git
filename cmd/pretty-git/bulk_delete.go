package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/sai/pretty-git/internal/git"
	cleanupui "github.com/sai/pretty-git/internal/ui/cleanup"
)

func runBulkDelete() {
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
		fmt.Fprintln(os.Stderr, "pgit: nothing to delete — no merged branches")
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
	if final, ok := result.(cleanupui.Model); ok {
		if final.Result() != "" {
			fmt.Println(final.Result())
		}
		if final.FailSummary() != "" {
			fmt.Fprintln(os.Stderr, "⚠ "+final.FailSummary())
		}
	}
}
