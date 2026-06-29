package ui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Header icons — one per command, shared so every view's header reads the same.
const (
	IconBranches = "⎇" // branch list / list
	IconNew      = "✦" // checkout create
	IconEdit     = "✦" // branch edit
	IconMerge    = "⛙" // merge select
	IconLog      = "◷" // log
)

// Header renders the standard pgit header line:
//
//	  <icon> <Title> <subtitle>  <repo>  <badge>
//
// subtitle (e.g. a log ref or merge target) and badge are optional — pass ""
// to omit. The caller is responsible for the divider line that follows.
func Header(icon, title, subtitle, repo, badge string) string {
	var b strings.Builder
	b.WriteString("  ")
	if icon != "" {
		b.WriteString(StyleHeader.Render(icon) + " ")
	}
	b.WriteString(StyleHeader.Render(title))
	if subtitle != "" {
		b.WriteString(" " + StyleAccent.Render(subtitle))
	}
	if repo != "" {
		b.WriteString("  " + StyleAccent.Render(repo))
	}
	if badge != "" {
		b.WriteString("  " + StyleCountBadge.Render(badge))
	}
	return b.String()
}

// RenderHints renders a footer hint row from {key, description} pairs in the
// shared style: amber-bold key + body-coloured description, two spaces apart.
// Used by the form views; list views render hints via bubbles' help.Model.
func RenderHints(pairs ...[2]string) string {
	descSt := lipgloss.NewStyle().Foreground(ColorHeader)
	var b strings.Builder
	for i, p := range pairs {
		if i > 0 {
			b.WriteString("  ")
		}
		b.WriteString(StyleKeyHint.Render(p[0]) + " " + descSt.Render(p[1]))
	}
	return b.String()
}
