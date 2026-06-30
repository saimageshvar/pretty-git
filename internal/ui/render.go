package ui

import (
	"fmt"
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

// matchSpan returns the [start,end) rune range of the first case-insensitive
// occurrence of query in text. ok is false when query is empty or not found.
func matchSpan(text, query string) (start, end int, ok bool) {
	if query == "" {
		return 0, 0, false
	}
	tr := []rune(strings.ToLower(text))
	qr := []rune(strings.ToLower(query))
	for i := 0; i+len(qr) <= len(tr); i++ {
		if string(tr[i:i+len(qr)]) == string(qr) {
			return i, i + len(qr), true
		}
	}
	return 0, 0, false
}

// HighlightMatch renders text in base style, with the first case-insensitive
// match of query emphasised (bold + key-hint colour). Inherits base so the
// highlight survives a selected-row background. Returns base.Render(text) when
// there is no match.
//
// NOTE: do not pass a base with a fixed Width — the style is applied per segment
// (pre/match/suffix), so a Width would pad EACH segment and triple the visible
// width on a match. Pre-pad the text or apply Width to the returned string instead.
func HighlightMatch(text, query string, base lipgloss.Style) string {
	s, e, ok := matchSpan(text, query)
	if !ok {
		return base.Render(text)
	}
	r := []rune(text)
	hl := base.Bold(true).Foreground(ColorKeyHint)
	return base.Render(string(r[:s])) + hl.Render(string(r[s:e])) + base.Render(string(r[e:]))
}

// FilterPill renders the always-on filter affordance: a search glyph, the live
// input view, and a shown/total result count. inputView is the textinput's
// rendered View() so the cursor stays live.
func FilterPill(inputView string, shown, total int) string {
	glyph := lipgloss.NewStyle().Bold(true).Foreground(ColorAccent).Render("⌕")
	count := StyleDim.Render(fmt.Sprintf("%d/%d", shown, total))
	return "  " + glyph + " " + inputView + "   " + count
}
