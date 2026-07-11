package cleanup

import (
	"fmt"
	"sort"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/sai/pretty-git/internal/git"
	ui "github.com/sai/pretty-git/internal/ui"
)

const maxVisible = 12

type row struct {
	branch  git.Branch
	merged  bool
	checked bool
	forced  bool // unmerged but explicitly force-included
}

type Model struct {
	rows        []row
	allBranches []git.Branch // full set, for reparent planning
	cursor      int
	offset      int
	visibleRows int
	width       int
	repoName    string

	confirming bool
	deleting   bool
	done       bool
	quitting   bool
	standalone bool // true when run by `pgit clean` (returns tea.Quit on finish)

	result      string // success summary after deletion (empty if nothing deleted)
	failSummary string // summary of branches git refused to delete (empty if none)
	err         string

	spinner spinner.Model
	keys    keyMap
}

type deleteDoneMsg struct {
	res git.SweepResult
}

// New builds a cleanup Model from the full local branch set. Candidates are the
// local, non-current branches; merged-into-parent ones start checked.
func New(branches []git.Branch, repoName string, w, h int) Model {
	nodes := ui.BuildBranchTree(branches, "")
	var merged, other []row
	for _, n := range nodes {
		b := n.Branch
		if b.IsRemote || b.IsCurrent {
			continue
		}
		isMerged := git.MergedIntoParent(b)
		r := row{
			branch:  b,
			merged:  isMerged,
			checked: isMerged,
		}
		if isMerged {
			merged = append(merged, r)
		} else {
			other = append(other, r)
		}
	}
	// Group merged-first (stable within each group) so the pre-selected rows
	// cluster at the top under their section header.
	rows := append(merged, other...)

	vis := len(rows)
	if vis > maxVisible {
		vis = maxVisible
	}
	if h > 6 && vis > h-6 {
		vis = h - 6
	}
	if vis < 1 {
		vis = 1
	}

	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Bold(true).Foreground(ui.ColorAccent)

	return Model{
		rows:        rows,
		allBranches: branches,
		visibleRows: vis,
		width:       w,
		repoName:    repoName,
		spinner:     sp,
		keys:        defaultKeyMap(),
	}
}

// Standalone marks this model as the top-level program (pgit clean), so it
// issues tea.Quit when finished. Nested use (branch browser) leaves it false.
func (m Model) Standalone() Model { m.standalone = true; return m }

func (m Model) Init() tea.Cmd { return m.spinner.Tick }

// Finished reports that the sweep is complete (deleted or user quit).
func (m Model) Finished() bool { return m.done || m.quitting }

// Result returns the post-deletion success summary (empty if nothing deleted).
func (m Model) Result() string { return m.result }

// FailSummary returns a warning line naming branches git refused to delete (or
// a reparent failure), or empty if the sweep hit no errors.
func (m Model) FailSummary() string { return m.failSummary }

func (m *Model) toggle() {
	if len(m.rows) == 0 {
		return
	}
	r := &m.rows[m.cursor]
	if !r.merged && !r.forced {
		return // unmerged rows need force, not space
	}
	r.checked = !r.checked
}

func (m *Model) force() {
	if len(m.rows) == 0 {
		return
	}
	r := &m.rows[m.cursor]
	if r.merged {
		return // already toggleable
	}
	r.forced = true
	r.checked = true
}

func (m *Model) toggleAllMerged() {
	// If every merged row is checked, uncheck them; else check all merged.
	allOn := true
	for _, r := range m.rows {
		if r.merged && !r.checked {
			allOn = false
			break
		}
	}
	for i := range m.rows {
		if m.rows[i].merged {
			m.rows[i].checked = !allOn
		}
	}
}

func (m Model) selectedNames() []string {
	var out []string
	for _, r := range m.rows {
		if r.checked {
			out = append(out, r.branch.Name)
		}
	}
	return out
}

// deletions returns the checked branches as a delete plan. Merged rows carry
// their pgit-parent so the git layer can verify containment before force-
// deleting (git's plain `-d` compares against HEAD/upstream, not the pgit-
// parent, so it wrongly refuses stacked children — and in a bulk sweep the user
// can't check out each parent first). Force-included unmerged rows (Shift+D)
// are marked UserForced so they delete on the user's explicit say-so.
func (m Model) deletions() []git.PlannedDelete {
	var out []git.PlannedDelete
	for _, r := range m.rows {
		if !r.checked {
			continue
		}
		out = append(out, git.PlannedDelete{
			Name:       r.branch.Name,
			Parent:     r.branch.Parent,
			UserForced: r.forced,
		})
	}
	return out
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.WindowSizeMsg:
		m.width = msg.Width
		vis := len(m.rows)
		if vis > maxVisible {
			vis = maxVisible
		}
		if msg.Height > 6 && vis > msg.Height-6 {
			vis = msg.Height - 6
		}
		if vis < 1 {
			vis = 1
		}
		m.visibleRows = vis
		m.clampScroll()
		return m, nil

	case deleteDoneMsg:
		m.deleting = false
		m.confirming = false
		res := msg.res

		if n := len(res.Deleted); n > 0 {
			summary := fmt.Sprintf("✓ deleted %d", n)
			// Only claim reparenting when it actually succeeded.
			if res.Reparented > 0 && res.ReparentErr == nil {
				summary += fmt.Sprintf(" · reparented %d child", res.Reparented)
				if res.Reparented != 1 {
					summary += "ren"
				}
				if res.Target != "" {
					summary += " to " + res.Target
				}
			}
			m.result = summary
		}

		// The successful deletions above stand; report what could NOT be deleted
		// (and why) as a non-fatal, clearly itemized warning.
		m.failSummary = failSummary(res)
		if m.failSummary != "" {
			m.err = m.failSummary
		}

		m.done = true
		if m.standalone {
			return m, tea.Quit
		}
		return m, nil

	case tea.KeyMsg:
		if m.deleting {
			return m, nil
		}
		if m.confirming {
			switch {
			case key.Matches(msg, m.keys.Quit), key.Matches(msg, m.keys.Cancel):
				m.confirming = false
				return m, nil
			case key.Matches(msg, m.keys.Confirm):
				m.deleting = true
				return m, tea.Batch(m.spinner.Tick, m.doDelete())
			}
			return m, nil
		}
		switch {
		case key.Matches(msg, m.keys.Quit), key.Matches(msg, m.keys.Cancel):
			m.quitting = true
			if m.standalone {
				return m, tea.Quit
			}
			return m, nil
		case key.Matches(msg, m.keys.Up):
			if m.cursor > 0 {
				m.cursor--
				m.clampScroll()
			}
		case key.Matches(msg, m.keys.Down):
			if m.cursor < len(m.rows)-1 {
				m.cursor++
				m.clampScroll()
			}
		case key.Matches(msg, m.keys.Toggle):
			m.toggle()
		case key.Matches(msg, m.keys.All):
			m.toggleAllMerged()
		case key.Matches(msg, m.keys.Force):
			m.force()
		case key.Matches(msg, m.keys.Confirm):
			if len(m.selectedNames()) > 0 {
				m.confirming = true
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) clampScroll() {
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+m.visibleRows {
		m.offset = m.cursor - m.visibleRows + 1
	}
}

// doDelete deletes the checked branches, reparents surviving children, and
// purges the deleted branches' own metadata.
// failSummary renders a clear, itemized account of what the sweep could NOT
// delete — each branch with git's reason — plus any reparenting failure. It is
// empty when the sweep hit no errors.
func failSummary(res git.SweepResult) string {
	var lines []string
	switch n := len(res.Failed); {
	case n == 1:
		f := res.Failed[0]
		lines = append(lines, fmt.Sprintf("could not delete %s — %s", f.Name, firstLine(f.Err)))
	case n > 1:
		lines = append(lines, fmt.Sprintf("could not delete %d branches:", n))
		for _, f := range res.Failed {
			lines = append(lines, fmt.Sprintf("    • %s — %s", f.Name, firstLine(f.Err)))
		}
	}
	if res.ReparentErr != nil {
		lines = append(lines, "reparent failed — "+firstLine(res.ReparentErr.Error()))
	}
	return strings.Join(lines, "\n")
}

// firstLine returns the first non-empty line of git's output, stripping a
// leading "error: " so the reason reads cleanly (git often trails with hints).
func firstLine(s string) string {
	for _, ln := range strings.Split(s, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		return strings.TrimPrefix(ln, "error: ")
	}
	return strings.TrimSpace(s)
}

func (m Model) doDelete() tea.Cmd {
	dels := m.deletions()
	all := m.allBranches
	return func() tea.Msg {
		return deleteDoneMsg{res: git.SweepDelete(all, dels)}
	}
}

func (m Model) View() string {
	if m.quitting && m.standalone {
		return ""
	}
	if m.done && m.standalone {
		return ""
	}

	var sb strings.Builder
	sb.WriteString(ui.Header("⌫", "Bulk Delete", "", m.repoName,
		fmt.Sprintf("%d selected", len(m.selectedNames()))) + "\n")
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")

	if m.confirming {
		sb.WriteString(m.viewConfirm())
		return sb.String()
	}

	if len(m.rows) == 0 {
		sb.WriteString("  " + ui.StyleDim.Render("nothing to delete — no merged branches") + "\n")
		sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
		sb.WriteString("  " + ui.RenderHints([2]string{"esc", "quit"}))
		return sb.String()
	}

	end := m.offset + m.visibleRows
	if end > len(m.rows) {
		end = len(m.rows)
	}
	for i := m.offset; i < end; i++ {
		// Emit a dim, non-selectable section header at the top of each group as
		// it scrolls into view (first visible row, or a merged/unmerged boundary).
		if i == m.offset || m.rows[i].merged != m.rows[i-1].merged {
			if m.rows[i].merged {
				sb.WriteString(ui.StyleDim.Render(" Merged into parent — pre-selected:") + "\n")
			} else {
				sb.WriteString(ui.StyleDim.Render(" Unmerged — Shift+D to include:") + "\n")
			}
		}
		sb.WriteString(m.renderRow(i) + "\n")
	}

	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	if m.err != "" {
		sb.WriteString("  " + ui.StyleError.Render("✗ "+m.err) + "\n")
	}
	// Context-aware hints: a merged row can be toggled / select-all'd; an
	// unmerged or root row needs Shift+D to be force-included.
	if len(m.rows) > 0 && m.rows[m.cursor].merged {
		sb.WriteString("  " + ui.RenderHints(
			[2]string{"↑↓", "nav"},
			[2]string{"space", "toggle"},
			[2]string{"a", "all"},
			[2]string{"enter", "delete"},
			[2]string{"esc", "cancel"},
		))
	} else {
		sb.WriteString("  " + ui.RenderHints(
			[2]string{"↑↓", "nav"},
			[2]string{"shift+D", "force-include"},
			[2]string{"enter", "delete"},
			[2]string{"esc", "cancel"},
		))
	}
	return sb.String()
}

func (m Model) renderRow(i int) string {
	r := m.rows[i]
	b := r.branch

	box := "[ ]"
	if r.checked {
		box = "[" + lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓") + "]"
	}

	var status string
	switch {
	case b.Parent == "":
		status = ui.StyleDim.Render("no parent")
	case !b.ParentKnown:
		status = ui.StyleWarning.Render("⚠ parent missing")
	case r.merged:
		status = lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓ merged")
	default:
		status = lipgloss.NewStyle().Foreground(ui.ColorParentDiverged).
			Render(fmt.Sprintf("↑%d unmerged", b.ParentAhead))
	}

	when := ui.StyleRelTime.Render(b.RelTime)
	var line string
	if b.Parent != "" {
		parent := ui.StyleDim.Render("→ " + b.Parent)
		line = fmt.Sprintf("%s %s  %s  %s  %s", box, b.Name, parent, status, when)
	} else {
		line = fmt.Sprintf("%s %s  %s  %s", box, b.Name, status, when)
	}

	if i == m.cursor {
		return lipgloss.NewStyle().
			Background(ui.ColorCursorBg).
			Foreground(ui.ColorCursorFg).
			Width(m.width - 2).
			Render("  » " + line)
	}
	return "    " + line
}

func (m Model) viewConfirm() string {
	names := m.selectedNames()
	plan := git.ReparentPlan(m.allBranches, names)

	var sb strings.Builder
	sb.WriteString("  " + ui.StyleWarning.Render(fmt.Sprintf("Delete %d branches?", len(names))) +
		"  " + ui.StyleDim.Render(strings.Join(names, ", ")) + "\n")
	if len(plan) > 0 {
		var children []string
		for c := range plan {
			children = append(children, c)
		}
		sort.Strings(children) // deterministic order — map iteration is randomized, which flickered across re-renders
		sb.WriteString("  " + ui.StyleDim.Render(fmt.Sprintf("↪ reparents %d child branch(es): ", len(plan))) +
			strings.Join(children, ", ") + "\n")
	}
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	if m.deleting {
		sb.WriteString("  " + m.spinner.View() + " " +
			lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true).Render("deleting…"))
		return sb.String()
	}
	sb.WriteString("  " + ui.RenderHints([2]string{"enter", "confirm"}, [2]string{"esc", "back"}))
	return sb.String()
}
