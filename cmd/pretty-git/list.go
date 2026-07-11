package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/sai/pretty-git/internal/git"
	ui "github.com/sai/pretty-git/internal/ui"
)

func runList() {
	branches, err := git.ListLocalBranches()
	if err != nil {
		fmt.Fprintf(os.Stderr, "pgit: %v\n", err)
		os.Exit(1)
	}
	if len(branches) == 0 {
		fmt.Fprintln(os.Stderr, "pgit: no branches found")
		os.Exit(0)
	}

	items := buildTreeItems(branches)
	repoName := git.RepoName()

	var sb strings.Builder

	badge := fmt.Sprintf("%d branches", len(items))
	sb.WriteString(ui.Header(ui.IconBranches, "Branches", "", repoName, badge) + "\n")
	w, _, terr := term.GetSize(int(os.Stdout.Fd()))
	width := dividerWidth(w, terr == nil)
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", width)) + "\n")

	for _, item := range items {
		sb.WriteString(renderTreeLine(item))
		sb.WriteString("\n")
	}

	page(sb.String())
}

type treeItem struct {
	branch     git.Branch
	treePrefix string
	depth      int
}

func buildTreeItems(branches []git.Branch) []treeItem {
	nodes := ui.BuildBranchTree(branches, "")
	result := make([]treeItem, 0, len(nodes))
	for _, n := range nodes {
		result = append(result, treeItem{branch: n.Branch, treePrefix: n.TreePrefix, depth: n.Depth})
	}
	return result
}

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
	case !b.ParentKnown:
		status = "  " + ui.StyleWarning.Render("⚠ parent gone")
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

func page(output string) {
	cmdName := os.Getenv("PAGER")
	if cmdName == "" {
		cmdName = "less"
	}

	var args []string
	if cmdName == "less" || strings.HasSuffix(cmdName, "/less") {
		args = []string{"-FR", "--tilde"}
	}

	cmd := exec.Command(cmdName, args...)
	cmd.Stdin = strings.NewReader(output)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Print(output)
	}
}
