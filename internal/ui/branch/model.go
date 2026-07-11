package branch

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/sai/pretty-git/internal/git"
	ui "github.com/sai/pretty-git/internal/ui"
	cleanupui "github.com/sai/pretty-git/internal/ui/cleanup"
)

// ── Column widths ──────────────────────────────────────────────────────────

const (
	colMarker   = 1
	colNameMin  = 20 // minimum name column width
	colNameMax  = 60 // maximum name column width
	colDescMax  = 55 // maximum description column width
	colStatus   = 12 // "✓ merged", "↑99 ↓99", etc.
	colPad      = 2
	maxVisible  = 15 // max rows shown at once (inline / fzf-style)

	// split pane
	detailPanePct = 40 // right detail pane as % of terminal width

	// edit form
	editFocusParent   = 0
	editFocusDesc     = 1
	editLabelW        = 15
	editInputW        = 36
	maxEditPickerRows = 9
)

// ── renderItem ─────────────────────────────────────────────────────────────

// renderItem wraps a Branch with pre-computed tree display metadata.
type renderItem struct {
	branch     git.Branch
	treePrefix string // pre-colored ANSI string, e.g. "│  ├─ "
	depth      int    // 0 = root
}

// ── Model ──────────────────────────────────────────────────────────────────

type Model struct {
	branches    []git.Branch // raw, unchanged
	treeItems   []renderItem // full tree, built once at startup
	filtered    []renderItem // active list (tree mode or flat filter mode)
	cursor      int
	offset      int
	err         string
	switching   bool
	done        bool
	quitting    bool
	switchedTo  string
	width       int
	visibleRows int
	repoName    string
	localCount  int
	remoteCount int

	filterInput textinput.Model
	help        help.Model
	keys        keyMap

	// unified edit mode (replaces old settingParent + settingDesc modes)
	editing           bool
	editTargetBranch  string
	editFocused       int // editFocusParent | editFocusDesc
	editParentFilter  textinput.Model
	editAllItems      []renderItem // full picker tree (local only, excl. target)
	editPickerItems   []renderItem // filtered subset
	editParentCursor  int
	editParentOffset  int
	editSelectedParent string
	editDescInput     textinput.Model
	editSaving        bool

	// single-delete overlay (Ctrl+X)
	deleting    bool
	delTarget   git.Branch
	delChildren []string
	delBusy     bool

	// cleanup sub-mode (Ctrl+K)
	cleaning bool
	cleanup  cleanupui.Model

	spinner spinner.Model
	mode    PickerMode // controls Enter behavior: ModeSwitch or ModeSelect
	// selectTarget, when set in ModeSelect, names the branch the selection acts
	// upon (e.g. the current branch a merge will land in). Drives the header.
	selectTarget string
}

// WithSelectPrompt sets the target branch shown in the ModeSelect header
// (e.g. "⛙ Merge into <target>"). Returns the model for chaining.
func (m Model) WithSelectPrompt(target string) Model {
	m.selectTarget = target
	return m
}

type switchDoneMsg struct {
	err  error
	name string
}

type editSavedMsg struct {
	err    error
	branch string
	parent string // "" = cleared
	desc   string // "" = cleared
	ahead  int
	behind int
	known  bool // parent resolved when computing ahead/behind
}

type deletedMsg struct {
	err         error
	reparentErr error
	name        string
}

type reloadedMsg struct {
	branches []git.Branch
	err      error
}

func New(branches []git.Branch, repoName string, termWidth, termHeight int, modes ...PickerMode) Model {
	mode := ModeSwitch // default
	if len(modes) > 0 {
		mode = modes[0]
	}

	local, remote := 0, 0
	for _, b := range branches {
		if b.IsRemote {
			remote++
		} else {
			local++
		}
	}

	treeItems := buildRenderItems(branches)

	vis := len(treeItems)
	if vis > maxVisible {
		vis = maxVisible
	}
	// 5 = header(1) + 2 dividers + footer(1) + blank line
	if termHeight > 5 && vis > termHeight-5 {
		vis = termHeight - 5
	}
	if vis < 1 {
		vis = 1
	}

	// ── filter textinput ───────────────────────────────────────────────────
	ti := textinput.New()
	ti.Prompt = ""
	ti.PromptStyle = lipgloss.NewStyle()
	ti.TextStyle = lipgloss.NewStyle().Foreground(ui.ColorHeader)
	ti.PlaceholderStyle = lipgloss.NewStyle().Foreground(ui.ColorDim)
	ti.Placeholder = "type to filter…"
	ti.Cursor.Style = lipgloss.NewStyle().Foreground(ui.ColorAccent)
	_ = ti.Focus()

	// ── edit-form textinputs (initialised empty; populated on open) ────────
	epf := textinput.New()
	epf.Prompt = ""
	epf.PromptStyle = lipgloss.NewStyle()
	epf.TextStyle = lipgloss.NewStyle().Foreground(ui.ColorHeader)
	epf.PlaceholderStyle = lipgloss.NewStyle().Foreground(ui.ColorDim)
	epf.Placeholder = "type to filter…"
	epf.Cursor.Style = lipgloss.NewStyle().Foreground(ui.ColorAccent)

	edi := textinput.New()
	edi.Prompt = ""
	edi.PromptStyle = lipgloss.NewStyle()
	edi.TextStyle = lipgloss.NewStyle().Foreground(ui.ColorHeader)
	edi.PlaceholderStyle = lipgloss.NewStyle().Foreground(ui.ColorDim)
	edi.Placeholder = "short description…"
	edi.Cursor.Style = lipgloss.NewStyle().Foreground(ui.ColorAccent)
	edi.CharLimit = 120

	// ── help ───────────────────────────────────────────────────────────────
	h := help.New()
	h.Styles.ShortKey = lipgloss.NewStyle().Bold(true).Foreground(ui.ColorKeyHint)
	h.Styles.ShortDesc = lipgloss.NewStyle().Foreground(ui.ColorHeader)
	h.Styles.ShortSeparator = lipgloss.NewStyle().Foreground(ui.ColorTreeConnector)
	h.Width = termWidth

	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Bold(true).Foreground(ui.ColorAccent)

	// Start with the cursor on the current branch.
	initialCursor := 0
	for i, item := range treeItems {
		if item.branch.IsCurrent {
			initialCursor = i
			break
		}
	}

	return Model{
		branches:         branches,
		treeItems:        treeItems,
		filtered:         treeItems,
		cursor:           initialCursor,
		width:            termWidth,
		visibleRows:      vis,
		repoName:         repoName,
		localCount:       local,
		remoteCount:      remote,
		filterInput:      ti,
		editParentFilter: epf,
		editDescInput:    edi,
		help:             h,
		keys:             defaultKeyMap(mode),
		spinner:          sp,
		mode:             mode,
	}
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.filterInput.Focus())
}

// ── Update ─────────────────────────────────────────────────────────────────

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// While the nested cleanup sweep is active, forward every message to it.
	// The nested model's async commands (deleteDoneMsg) and spinner ticks are
	// delivered to this top-level program, not to the child — so we must forward
	// all messages, not just key presses.
	if m.cleaning {
		if ws, ok := msg.(tea.WindowSizeMsg); ok {
			m.width = ws.Width // keep our own width current for when we return
		}
		updated, cmd := m.cleanup.Update(msg)
		m.cleanup = updated.(cleanupui.Model)
		if m.cleanup.Finished() {
			m.cleaning = false
			// Surface any branches git refused to delete; reloadedMsg leaves
			// m.err intact on success so the warning survives the reload.
			m.err = m.cleanup.FailSummary()
			// A non-empty result means branches were deleted -> reload the tree.
			if m.cleanup.Result() != "" {
				return m, tea.Batch(reloadBranches(), m.spinner.Tick)
			}
			return m, m.spinner.Tick // restart our own spinner loop
		}
		return m, cmd
	}

	switch msg := msg.(type) {

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.help.Width = msg.Width
		vis := len(m.filtered)
		if vis > maxVisible {
			vis = maxVisible
		}
		if msg.Height > 5 && vis > msg.Height-5 {
			vis = msg.Height - 5
		}
		if vis < 1 {
			vis = 1
		}
		m.visibleRows = vis
		m.clampScroll()
		return m, nil

	case switchDoneMsg:
		m.switching = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.switchedTo = msg.name
		m.done = true
		return m, tea.Quit

	case editSavedMsg:
		m.editSaving = false
		if msg.err != nil {
			m.err = msg.err.Error()
			m.closeEditForm()
			return m, m.filterInput.Focus()
		}
		// Update in-memory branch data so the view reflects changes immediately.
		for i := range m.branches {
			if m.branches[i].Name == msg.branch {
				m.branches[i].Parent = msg.parent
				m.branches[i].ParentAhead = msg.ahead
				m.branches[i].ParentBehind = msg.behind
				m.branches[i].ParentKnown = msg.known
				m.branches[i].Description = msg.desc
				break
			}
		}
		m.treeItems = buildRenderItems(m.branches)
		m.filtered = m.treeItems
		savedName := m.editTargetBranch
		m.applyFilter()
		m.restoreCursor(savedName)
		m.closeEditForm()
		return m, m.filterInput.Focus()

	case deletedMsg:
		m.delBusy = false
		m.deleting = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		if msg.reparentErr != nil {
			m.err = "deleted '" + msg.name + "', but reparenting children failed: " +
				msg.reparentErr.Error() + " — fix with ctrl+e"
		}
		return m, reloadBranches()

	case reloadedMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		local, remote := 0, 0
		for _, b := range msg.branches {
			if b.IsRemote {
				remote++
			} else {
				local++
			}
		}
		m.branches = msg.branches
		m.localCount, m.remoteCount = local, remote
		m.treeItems = buildRenderItems(msg.branches)
		m.filtered = m.treeItems
		m.applyFilter()
		if m.cursor >= len(m.filtered) {
			m.cursor = len(m.filtered) - 1
		}
		if m.cursor < 0 {
			m.cursor = 0
		}
		m.clampScroll()
		return m, nil

	case tea.KeyMsg:
		if m.editing {
			return m.updateEdit(msg)
		}
		if m.deleting {
			return m.updateDelete(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m Model) updateKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Up):
		if m.cursor > 0 {
			m.cursor--
			m.clampScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.Down):
		if m.cursor < len(m.filtered)-1 {
			m.cursor++
			m.clampScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.PageUp):
		m.cursor -= m.visibleRows
		if m.cursor < 0 {
			m.cursor = 0
		}
		m.clampScroll()
		return m, nil

	case key.Matches(msg, m.keys.PageDown):
		m.cursor += m.visibleRows
		if m.cursor > len(m.filtered)-1 {
			m.cursor = len(m.filtered) - 1
		}
		if m.cursor < 0 {
			m.cursor = 0
		}
		m.clampScroll()
		return m, nil

	case key.Matches(msg, m.keys.Edit):
		// Edit is only available when switching branches, not when selecting
		// one for another operation (e.g. merge).
		if m.mode == ModeSelect || len(m.filtered) == 0 {
			return m, nil
		}
		b := m.filtered[m.cursor].branch
		if b.IsRemote {
			return m, nil
		}
		return m.openEditForm(b)

	case key.Matches(msg, m.keys.EscBack):
		// esc: clear filter if active, otherwise quit
		if m.filterInput.Value() != "" {
			var savedName string
			if len(m.filtered) > 0 && m.cursor < len(m.filtered) {
				savedName = m.filtered[m.cursor].branch.Name
			}
			m.filterInput.Reset()
			m.applyFilter()
			m.restoreCursor(savedName)
			return m, nil
		}
		m.quitting = true
		return m, tea.Quit

	case key.Matches(msg, m.keys.Quit):
		m.quitting = true
		return m, tea.Quit

	case key.Matches(msg, m.keys.Switch):
		if m.switching || len(m.filtered) == 0 {
			return m, nil
		}
		b := m.filtered[m.cursor].branch
		if b.IsCurrent {
			if m.mode == ModeSelect {
				m.err = "cannot merge a branch into itself"
			}
			return m, nil
		}
		if m.mode == ModeSelect {
			m.switchedTo = b.Name
			m.done = true
			return m, tea.Quit
		}
		m.switching = true
		m.err = ""
		name := b.Name
		if b.IsRemote {
			parts := strings.SplitN(name, "/", 3)
			if len(parts) == 3 {
				name = parts[2]
			}
		}
		return m, doSwitch(name)

	case key.Matches(msg, m.keys.Delete):
		if m.mode == ModeSelect || len(m.filtered) == 0 {
			return m, nil
		}
		b := m.filtered[m.cursor].branch
		if b.IsRemote {
			return m, nil
		}
		if b.IsCurrent {
			m.err = "can't delete the current branch"
			return m, nil
		}
		m.deleting = true
		m.delTarget = b
		m.delChildren = git.Children(m.branches, b.Name)
		m.delBusy = false
		m.err = ""
		return m, nil

	case key.Matches(msg, m.keys.Cleanup):
		if m.mode == ModeSelect {
			return m, nil
		}
		m.cleaning = true
		m.cleanup = cleanupui.New(m.branches, m.repoName, m.width, 0) // nested (not Standalone)
		m.err = ""
		return m, m.cleanup.Init()
	}

	// All other keys (letters, numbers, symbols, backspace, etc.) go to the filter input.
	var cmd tea.Cmd
	m.filterInput, cmd = m.filterInput.Update(msg)
	m.applyFilter()
	return m, cmd
}

// ── Delete overlay ─────────────────────────────────────────────────────────

func (m Model) updateDelete(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.delBusy {
		return m, nil
	}
	merged := git.MergedIntoParent(m.delTarget)
	switch msg.String() {
	case "esc", "ctrl+c":
		m.deleting = false
		return m, nil
	case "enter":
		if !merged {
			return m, nil // unmerged: plain enter is inert; require shift+D
		}
		m.delBusy = true
		return m, doDelete(m.delTarget, m.branches, false)
	case "D": // shift+D — force
		m.delBusy = true
		return m, doDelete(m.delTarget, m.branches, true)
	}
	return m, nil
}

// doDelete removes target, purges its metadata, and reparents its children.
// userForce is the caller's explicit "-D" intent (shift+D); otherwise the
// branch is force-deleted only when provably contained in its parent, so a
// stacked child that pgit shows as merged deletes on plain enter (git's own -d
// checks HEAD, not the pgit-parent, and would wrongly refuse it) while an
// unverifiable parent still falls back to the safe -d.
func doDelete(target git.Branch, all []git.Branch, userForce bool) tea.Cmd {
	return func() tea.Msg {
		force := userForce || git.ContainedInParent(target.Name, target.Parent)
		if err := git.DeleteBranch(target.Name, force); err != nil {
			return deletedMsg{err: err, name: target.Name}
		}
		git.PurgeMetadata(target.Name)
		plan := git.ReparentPlan(all, []string{target.Name})
		reErr := git.ApplyReparent(plan)
		return deletedMsg{name: target.Name, reparentErr: reErr}
	}
}

func reloadBranches() tea.Cmd {
	return func() tea.Msg {
		bs, err := git.ListLocalBranches()
		return reloadedMsg{branches: bs, err: err}
	}
}

// ── Edit form ──────────────────────────────────────────────────────────────

func (m Model) openEditForm(b git.Branch) (tea.Model, tea.Cmd) {
	m.editing = true
	m.editTargetBranch = b.Name
	m.editFocused = editFocusParent
	m.editSelectedParent = b.Parent
	m.editSaving = false
	m.err = ""

	m.filterInput.Blur()
	m.editParentFilter.Reset()
	m.editDescInput.SetValue(b.Description)

	// Build picker items (local branches, excluding the target)
	m.editAllItems = buildEditPickerItems(m.branches, b.Name)
	m.editPickerItems = m.editAllItems
	m.editParentCursor = 0
	m.editParentOffset = 0
	m.editPreselectParent()

	return m, m.editParentFilter.Focus()
}

func (m *Model) closeEditForm() {
	m.editing = false
	m.editTargetBranch = ""
	m.editSelectedParent = ""
	m.editParentFilter.Blur()
	m.editParentFilter.Reset()
	m.editDescInput.Blur()
	m.editDescInput.Reset()
	m.editAllItems = nil
	m.editPickerItems = nil
	m.editParentCursor = 0
	m.editParentOffset = 0
}

func (m Model) updateEdit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.editSaving {
		return m, nil
	}

	k := msg.String()
	switch k {
	case "ctrl+c", "esc":
		savedName := m.editTargetBranch
		m.closeEditForm()
		m.restoreCursor(savedName)
		return m, m.filterInput.Focus()

	case "tab":
		return m.editMoveFocus(1)

	case "shift+tab":
		return m.editMoveFocus(-1)

	case "enter":
		return m.editHandleEnter()

	case "up":
		if m.editFocused == editFocusParent && len(m.editPickerItems) > 0 {
			if m.editParentCursor > 0 {
				m.editParentCursor--
				m.editClampScroll()
			}
			return m, nil
		}

	case "down":
		if m.editFocused == editFocusParent && len(m.editPickerItems) > 0 {
			if m.editParentCursor < len(m.editPickerItems)-1 {
				m.editParentCursor++
				m.editClampScroll()
			}
			return m, nil
		}

	case "ctrl+d":
		if m.editFocused == editFocusParent {
			m.editSelectedParent = ""
			m.editParentFilter.Reset()
			m.editApplyFilter()
			return m, nil
		}
	}

	// Route keypress to the focused textinput
	switch m.editFocused {
	case editFocusParent:
		prev := m.editParentFilter.Value()
		var cmd tea.Cmd
		m.editParentFilter, cmd = m.editParentFilter.Update(msg)
		if m.editParentFilter.Value() != prev {
			m.editApplyFilter()
		}
		return m, cmd
	case editFocusDesc:
		var cmd tea.Cmd
		m.editDescInput, cmd = m.editDescInput.Update(msg)
		return m, cmd
	}

	return m, nil
}

func (m Model) editMoveFocus(delta int) (tea.Model, tea.Cmd) {
	m.editFocused = (m.editFocused + delta + 2) % 2

	m.editParentFilter.Blur()
	m.editDescInput.Blur()

	var cmd tea.Cmd
	switch m.editFocused {
	case editFocusParent:
		m.editPreselectParent()
		cmd = m.editParentFilter.Focus()
	case editFocusDesc:
		cmd = m.editDescInput.Focus()
	}
	return m, cmd
}

func (m Model) editHandleEnter() (tea.Model, tea.Cmd) {
	switch m.editFocused {
	case editFocusParent:
		// Confirm highlighted picker item (if any visible)
		if len(m.editPickerItems) > 0 {
			m.editSelectedParent = m.editPickerItems[m.editParentCursor].branch.Name
			m.editParentFilter.Reset()
			m.editApplyFilter()
		}
		return m.editMoveFocus(1)

	case editFocusDesc:
		return m.editSave()
	}
	return m, nil
}

func (m Model) editSave() (tea.Model, tea.Cmd) {
	m.editSaving = true
	return m, doSaveEdit(
		m.editTargetBranch,
		m.editSelectedParent,
		strings.TrimSpace(m.editDescInput.Value()),
	)
}

// ── Edit picker helpers ────────────────────────────────────────────────────

func (m *Model) editApplyFilter() {
	q := strings.ToLower(m.editParentFilter.Value())
	if q == "" {
		m.editPickerItems = m.editAllItems
	} else {
		var out []renderItem
		for _, item := range m.editAllItems {
			if strings.Contains(strings.ToLower(item.branch.Name), q) {
				out = append(out, renderItem{branch: item.branch})
			}
		}
		m.editPickerItems = out
	}
	m.editParentCursor = 0
	m.editParentOffset = 0
}

func (m *Model) editPreselectParent() {
	if m.editSelectedParent == "" {
		return
	}
	for i, item := range m.editPickerItems {
		if item.branch.Name == m.editSelectedParent {
			m.editParentCursor = i
			m.editClampScroll()
			return
		}
	}
}

func (m *Model) editClampScroll() {
	vis := maxEditPickerRows
	if m.editParentCursor < m.editParentOffset {
		m.editParentOffset = m.editParentCursor
	}
	if m.editParentCursor >= m.editParentOffset+vis {
		m.editParentOffset = m.editParentCursor - vis + 1
	}
}

// ── Split pane layout ──────────────────────────────────────────────────────

// listWidth returns the char width of the left (branch list) pane.
// Minimum is 54 = 19 (fixed overhead) + colNameMin(20) + colDescMin(15),
// which ensures the row never overflows the pane width.
func (m Model) listWidth() int {
	dw := m.width * detailPanePct / 100
	lw := m.width - dw - 3 // " │ "
	const minLW = 19 + colNameMin + 15 // = 54
	if lw < minLW {
		lw = minLW
	}
	return lw
}

// detailWidth returns the char width of the right (detail) pane.
func (m Model) detailWidth() int {
	dw := m.width - m.listWidth() - 3
	if dw < 20 {
		dw = 20
	}
	return dw
}

// buildBranchDetailLines builds the content lines for the right detail pane
// for the given branch, each padded/fitted to dw chars.
// wrapForPane wraps raw text to fit within maxW visible chars per line.
// Uses word-wrap when spaces are present (descriptions), otherwise
// character-level wrap (branch names with no spaces).
func wrapForPane(text string, maxW int) []string {
	if maxW < 1 {
		return []string{text}
	}
	runes := []rune(text)
	if len(runes) <= maxW {
		return []string{text}
	}
	// Word-wrap when spaces exist.
	if strings.ContainsRune(text, ' ') {
		var lines []string
		cur := ""
		for _, word := range strings.Fields(text) {
			switch {
			case cur == "":
				cur = word
			case len([]rune(cur))+1+len([]rune(word)) <= maxW:
				cur += " " + word
			default:
				lines = append(lines, cur)
				cur = word
			}
		}
		if cur != "" {
			lines = append(lines, cur)
		}
		return lines
	}
	// No spaces: hard-wrap at character boundaries.
	var lines []string
	for len(runes) > 0 {
		if len(runes) <= maxW {
			lines = append(lines, string(runes))
			break
		}
		lines = append(lines, string(runes[:maxW]))
		runes = runes[maxW:]
	}
	return lines
}

// appendWrapped styles and appends wrapped lines of text to lines.
// firstPrefix is used for line 0; contPrefix (same width, spaces) for continuations.
func appendWrapped(lines []string, text, firstPrefix, contPrefix string, dw int, style lipgloss.Style) []string {
	textW := dw - len([]rune(firstPrefix))
	if textW < 4 {
		textW = 4
	}
	chunks := wrapForPane(text, textW)
	for i, chunk := range chunks {
		prefix := contPrefix
		if i == 0 {
			prefix = firstPrefix
		}
		lines = append(lines, fitDetailLine(prefix+style.Render(chunk), dw))
	}
	return lines
}

func buildBranchDetailLines(b git.Branch, dw int) []string {
	var lines []string

	// Branch name — hard-wraps at character boundaries if longer than pane.
	lines = append(lines, "")
	lines = appendWrapped(lines, b.Name,
		"  ⎇ ", "    ", dw,
		lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Italic(true))

	// Description — word-wraps across multiple lines if needed.
	if b.Description != "" && !b.IsRemote {
		lines = append(lines, "")
		lines = appendWrapped(lines, b.Description,
			"  ", "  ", dw,
			lipgloss.NewStyle().Foreground(ui.ColorDesc).Italic(true))
	}

	// Parent name — wraps if the branch name is long.
	if b.Parent != "" && !b.IsRemote {
		lines = append(lines, "")
		lines = appendWrapped(lines, b.Parent,
			"  parent  ", "          ", dw,
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true))

		// Status relative to parent — single colour per state so wrapForPane works cleanly.
		var statusText string
		var statusStyle lipgloss.Style
		switch {
		case !b.ParentKnown:
			statusText = "⚠ parent branch missing"
			statusStyle = ui.StyleWarning.Bold(true)
		case b.ParentAhead == 0:
			statusText = "✓ all commits merged"
			statusStyle = lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Bold(true)
		case b.ParentBehind == 0:
			statusText = fmt.Sprintf("↑%d ahead · ready to merge", b.ParentAhead)
			statusStyle = lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true)
		default:
			statusText = fmt.Sprintf("↑%d ahead · ↓%d behind · rebase needed", b.ParentAhead, b.ParentBehind)
			statusStyle = lipgloss.NewStyle().Foreground(ui.ColorParentDiverged).Bold(true)
		}
		lines = appendWrapped(lines, statusText, "  ", "  ", dw, statusStyle)
	}

	// Last commit time.
	if b.RelTime != "" {
		lines = append(lines, "")
		lines = appendWrapped(lines, b.RelTime,
			"  last commit  ", "               ", dw,
			lipgloss.NewStyle().Foreground(ui.ColorRelTime))
	}

	return lines
}

// fitDetailLine fits s to exactly dw visible chars: pads if shorter, truncates if longer.
func fitDetailLine(s string, dw int) string {
	vis := lipgloss.Width(s)
	if vis == dw {
		return s
	}
	if vis < dw {
		return s + strings.Repeat(" ", dw-vis)
	}
	return lipgloss.NewStyle().MaxWidth(dw).Render(s)
}

// renderSplitColHeaders renders the column header row spanning both panes.
func (m Model) renderSplitColHeaders(lw int) string {
	listPart := lipgloss.NewStyle().Width(lw).MaxWidth(lw).Render(renderHeaders(lw))
	divider := lipgloss.NewStyle().Foreground(ui.ColorDivider).Render("│")
	title := ui.StyleDim.Render("  Branch detail")
	return listPart + " " + divider + " " + title
}

// renderSplitBody renders all visible rows: branch list on left, detail pane on right.
func (m Model) renderSplitBody(lw, dw int) string {
	end := m.offset + m.visibleRows
	if end > len(m.filtered) {
		end = len(m.filtered)
	}

	divider := lipgloss.NewStyle().Foreground(ui.ColorDivider).Render("│")

	// Build detail lines for the currently selected branch.
	var detailLines []string
	if len(m.filtered) > 0 && m.cursor < len(m.filtered) {
		detailLines = buildBranchDetailLines(m.filtered[m.cursor].branch, dw)
	}

	detailLineAt := func(i int) string {
		if i < len(detailLines) {
			return detailLines[i]
		}
		return strings.Repeat(" ", dw)
	}

	var rows []string
	for i := m.offset; i < end; i++ {
		listRow := renderRow(m.filtered[i], i == m.cursor, lw, m.filterInput.Value())
		// Normalize to exactly lw visible chars so the │ divider stays aligned
		// regardless of how long the RelTime string is.
		if vis := lipgloss.Width(listRow); vis < lw {
			listRow += strings.Repeat(" ", lw-vis)
		} else if vis > lw {
			listRow = lipgloss.NewStyle().MaxWidth(lw).Render(listRow)
		}
		rows = append(rows, listRow+" "+divider+" "+detailLineAt(i-m.offset))
	}

	// Fill rows up to max(visibleRows, len(detailLines)) so the right pane
	// always shows its full content even when only 1-2 branches exist.
	fillTo := m.visibleRows
	if len(detailLines) > fillTo {
		fillTo = len(detailLines)
	}
	emptyList := strings.Repeat(" ", lw+1) // lw + space before divider
	for i := end - m.offset; i < fillTo; i++ {
		rows = append(rows, emptyList+divider+" "+detailLineAt(i))
	}

	return strings.Join(rows, "\n") + "\n"
}

// ── View ───────────────────────────────────────────────────────────────────

func (m Model) View() string {
	if m.done || m.quitting {
		return ""
	}

	if m.editing {
		return m.viewEditForm()
	}

	if m.deleting {
		return m.viewDelete()
	}

	if m.cleaning {
		return m.cleanup.View()
	}

	var sb strings.Builder

	// Header — merge-selection mode gets a distinct title + prompt so it's
	// never mistaken for plain branch browsing.
	if m.mode == ModeSelect && m.selectTarget != "" {
		sb.WriteString(ui.Header(ui.IconMerge, "Merge into", m.selectTarget, m.repoName, "merge") + "\n")
		sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
		sb.WriteString("  " + ui.StyleDim.Render("Select a branch to merge into ") +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Render(m.selectTarget) + "\n")
	} else {
		badge := fmt.Sprintf("%d local · %d remote", m.localCount, m.remoteCount)
		sb.WriteString(ui.Header(ui.IconBranches, "Branches", "", m.repoName, badge) + "\n")
		sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	}

	lw := m.listWidth()
	dw := m.detailWidth()

	sb.WriteString(m.renderSplitColHeaders(lw) + "\n")
	if len(m.filtered) == 0 {
		sb.WriteString(ui.StyleDim.Render("  no branches match\n"))
	} else {
		sb.WriteString(m.renderSplitBody(lw, dw))
	}

	// Footer
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	sb.WriteString(m.footer())

	return sb.String()
}

// viewEditForm renders the checkout-style edit form as the full view.
func (m Model) viewEditForm() string {
	var sb strings.Builder

	// Header
	sb.WriteString(ui.Header(ui.IconEdit, "Edit Branch", m.editTargetBranch, "", "edit branch") + "\n")
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")

	sb.WriteString(m.editRenderParentField() + "\n")
	sb.WriteString(m.editRenderDescField() + "\n")

	// Picker panel — shown when parent field is focused
	if m.editFocused == editFocusParent && !m.editSaving {
		sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
		for _, l := range m.editPickerLines() {
			sb.WriteString(l + "\n")
		}
	}

	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	sb.WriteString(m.editFooter())

	return sb.String()
}

// viewDelete renders the single-branch delete confirmation overlay.
func (m Model) viewDelete() string {
	var sb strings.Builder
	b := m.delTarget
	merged := git.MergedIntoParent(b)

	sb.WriteString(ui.Header(ui.IconBranches, "Branches", "", m.repoName, "delete") + "\n")
	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")

	if merged {
		sb.WriteString("  " + ui.StyleWarning.Render("Delete branch") + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Render(b.Name) + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorParentMerged).Render("✓ merged into "+b.Parent) + "\n")
	} else {
		sb.WriteString("  " + ui.StyleError.Render("Delete branch") + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).Render(b.Name) + "  " +
			lipgloss.NewStyle().Foreground(ui.ColorParentDiverged).Render(
				fmt.Sprintf("⚠ unmerged — %d commits not in parent", b.ParentAhead)) + "\n")
	}

	if len(m.delChildren) > 0 {
		target := b.Parent
		if target == "" {
			target = "root"
		}
		sb.WriteString("  " + ui.StyleDim.Render(fmt.Sprintf("↪ %d child(ren) will reparent to: ", len(m.delChildren))) +
			lipgloss.NewStyle().Foreground(ui.ColorAccent).Render(target) + "\n")
		sb.WriteString("    " + ui.StyleDim.Render(strings.Join(m.delChildren, ", ")) + "\n")
	}

	sb.WriteString(ui.StyleDivider.Render(strings.Repeat("─", m.width)) + "\n")
	if m.delBusy {
		sb.WriteString("  " + m.spinner.View() + " " +
			lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true).Render("deleting…"))
		return sb.String()
	}
	if merged {
		sb.WriteString("  " + ui.RenderHints([2]string{"enter", "delete"}, [2]string{"esc", "cancel"}))
	} else {
		sb.WriteString("  " + ui.StyleDim.Render("enter (blocked)") + "   " +
			ui.RenderHints([2]string{"shift+D", "force-delete (data loss)"}, [2]string{"esc", "cancel"}))
	}
	return sb.String()
}

func (m Model) editRenderParentField() string {
	focused := m.editFocused == editFocusParent && !m.editSaving
	label := editFieldLabel("⎇ Parent:", focused)

	if focused {
		if m.editSelectedParent != "" {
			selS := lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).
				Render(m.editSelectedParent)
			filterS := lipgloss.NewStyle().
				Width(editInputW - lipgloss.Width(m.editSelectedParent) - 2).
				Render(m.editParentFilter.View())
			return "  " + label + " " + selS + "  " + ui.StyleDim.Render("filter: ") + filterS
		}
		return "  " + label + " " + lipgloss.NewStyle().Width(editInputW).Render(m.editParentFilter.View())
	}

	if m.editSelectedParent != "" {
		val := lipgloss.NewStyle().Foreground(ui.ColorAccent).Bold(true).
			Width(editInputW).Render(m.editSelectedParent)
		return "  " + label + " " + val
	}
	return "  " + label + " " + lipgloss.NewStyle().Foreground(ui.ColorDim).Width(editInputW).Render("(none)")
}

func (m Model) editRenderDescField() string {
	focused := m.editFocused == editFocusDesc && !m.editSaving
	label := editFieldLabel("✎ Desc:", focused)
	return "  " + label + " " + lipgloss.NewStyle().Width(editInputW).Render(m.editDescInput.View())
}

func editFieldLabel(text string, focused bool) string {
	s := lipgloss.NewStyle().Width(editLabelW)
	if focused {
		return s.Bold(true).Foreground(ui.ColorKeyHint).Render(text)
	}
	return s.Foreground(ui.ColorDim).Render(text)
}

func (m Model) editPickerLines() []string {
	var lines []string

	if len(m.editPickerItems) == 0 {
		lines = append(lines, ui.StyleDim.Render("  (no branches)"))
		return lines
	}

	end := m.editParentOffset + maxEditPickerRows
	if end > len(m.editPickerItems) {
		end = len(m.editPickerItems)
	}

	const indent = 4
	const nameMax = 28
	const descSep = 2

	for i := m.editParentOffset; i < end; i++ {
		item := m.editPickerItems[i]
		b := item.branch

		prefixLen := len([]rune(item.treePrefix))
		avail := m.width - indent - prefixLen
		nameW := avail
		if nameW > nameMax {
			nameW = nameMax
		}
		if nameW < 4 {
			nameW = 4
		}
		name := truncate(b.Name, nameW)

		descW := m.width - indent - prefixLen - nameW - descSep
		desc := ""
		if b.Description != "" && descW > 4 {
			desc = "  " + ui.StyleDesc.Italic(true).Render(truncate(b.Description, descW))
		}

		if i == m.editParentCursor {
			row := lipgloss.NewStyle().
				Background(ui.ColorCursorBg).
				Foreground(ui.ColorCursorFg).
				Bold(true).
				Width(m.width - 2).
				Render("  » " + item.treePrefix + name + desc)
			lines = append(lines, row)
		} else {
			prefixS := ui.StyleTreeConnector.Render(item.treePrefix)
			nameS := lipgloss.NewStyle().Foreground(ui.ColorHeader).Render(name)
			lines = append(lines, "    "+prefixS+nameS+desc)
		}
	}

	if len(m.editPickerItems) > maxEditPickerRows {
		shown := fmt.Sprintf("  %d–%d of %d", m.editParentOffset+1, end, len(m.editPickerItems))
		lines = append(lines, ui.StyleDim.Render(shown))
	}

	return lines
}

func (m Model) editFooter() string {
	if m.editSaving {
		return "  " + m.spinner.View() + " " +
			lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true).Render("saving…")
	}

	if m.editFocused == editFocusParent {
		return "  " + ui.RenderHints(
			[2]string{"↑/↓", "navigate"},
			[2]string{"enter", "select"},
			[2]string{"ctrl+d", "clear"},
			[2]string{"tab", "next field"},
			[2]string{"esc", "cancel"},
		)
	}

	return "  " + ui.RenderHints(
		[2]string{"tab/shift+tab", "navigate"},
		[2]string{"enter", "save"},
		[2]string{"esc", "cancel"},
	)
}




// shortHelpBindings returns the footer key hints, hiding the edit/delete hints
// when they don't apply to the highlighted row (current branch can't be
// deleted; remotes can't be edited or deleted). Select mode is unchanged.
func (m Model) shortHelpBindings() []key.Binding {
	if m.mode == ModeSelect {
		return m.keys.ShortHelp()
	}
	bindings := []key.Binding{m.keys.Up, m.keys.Down, m.keys.Switch}
	have := len(m.filtered) > 0 && m.cursor < len(m.filtered)
	var sel git.Branch
	if have {
		sel = m.filtered[m.cursor].branch
	}
	if have && !sel.IsRemote {
		bindings = append(bindings, m.keys.Edit)
	}
	if have && !sel.IsRemote && !sel.IsCurrent {
		bindings = append(bindings, m.keys.Delete)
	}
	bindings = append(bindings, m.keys.Cleanup, m.keys.EscBack)
	return bindings
}

func (m Model) footer() string {
	filterPrompt := ui.FilterPill(m.filterInput.View(), len(m.filtered), len(m.treeItems))
	hints := "  " + m.help.ShortHelpView(m.shortHelpBindings())

	switch {
	case m.switching:
		return lipgloss.NewStyle().Foreground(ui.ColorParentAhead).Bold(true).Render("  " + m.spinner.View() + " switching branch…")

	case m.err != "":
		return "  " + ui.StyleError.Render("✗ "+m.err) + "\n" + filterPrompt + "\n" + hints

	default:
		return filterPrompt + "\n" + hints
	}
}

// SwitchedTo returns the branch name after a successful switch.
func (m Model) SwitchedTo() string { return m.switchedTo }

// ── Row rendering ──────────────────────────────────────────────────────────

// columnWidths dynamically allocates the name and description column widths
// so they fill the available space after fixed columns (no time column).
// The description gets ~40% of available space; name gets the rest.
func columnWidths(termWidth int) (nameW, descW int) {
	// Fixed overhead: indent(2) + marker(1) + 3×pad + status
	const fixed = 2 + colMarker + 3*colPad + colStatus
	avail := termWidth - fixed
	if avail < 1 {
		return colNameMin, 0
	}
	descW = avail * 40 / 100
	if descW < 15 {
		descW = 15
	}
	if descW > colDescMax {
		descW = colDescMax
	}
	nameW = avail - descW
	if nameW < colNameMin {
		nameW = colNameMin
	}
	if nameW > colNameMax {
		nameW = colNameMax
	}
	return
}

// nameColWidth returns just the name column width (for callers that only need it).
func nameColWidth(termWidth int) int {
	nw, _ := columnWidths(termWidth)
	return nw
}

func renderHeaders(termWidth int) string {
	sep := strings.Repeat(" ", colPad)
	nw, dw := columnWidths(termWidth)
	nameH   := lipgloss.NewStyle().Width(nw).Render(ui.StyleDim.Render("Branch"))
	statusH := lipgloss.NewStyle().Width(colStatus).Render(ui.StyleDim.Render("vs parent"))
	descH   := ui.StyleDim.Render("Description")
	_ = dw // desc header is unbounded (last column)
	return "   " + sep + nameH + sep + statusH + sep + descH
}

func parentStatusText(b git.Branch) (text string, style lipgloss.Style) {
	if b.IsRemote {
		return padRight("", colStatus), lipgloss.NewStyle()
	}
	if b.Parent == "" {
		return padRight("root", colStatus), ui.StyleRootLabel
	}
	switch {
	case !b.ParentKnown:
		return padRight("⚠ parent gone", colStatus), ui.StyleWarning
	case b.ParentAhead == 0:
		return padRight("✓ merged", colStatus),
			lipgloss.NewStyle().Foreground(ui.ColorParentMerged)
	case b.ParentBehind == 0:
		return padRight(fmt.Sprintf("↑%d", b.ParentAhead), colStatus),
			lipgloss.NewStyle().Foreground(ui.ColorParentAhead)
	default:
		text = fmt.Sprintf("↑%d ↓%d", b.ParentAhead, b.ParentBehind)
		return padRight(text, colStatus),
			lipgloss.NewStyle().Foreground(ui.ColorParentDiverged)
	}
}

func renderRow(item renderItem, isSelected bool, termWidth int, query string) string {
	b := item.branch

	_, dw := columnWidths(termWidth)
	prefixW := len([]rune(item.treePrefix))
	nameW := nameColWidth(termWidth) - prefixW
	if nameW < 8 {
		nameW = 8
	}

	markerChar := " "
	switch {
	case b.IsCurrent:
		markerChar = "★"
	case isSelected:
		markerChar = "»"
	}

	nameText := padRight(truncate(b.Name, nameW), nameW)
	statusText, statusStyle := parentStatusText(b)
	descText := truncate(b.Description, dw)

	sep := strings.Repeat(" ", colPad)

	if isSelected {
		bg := ui.ColorCursorBg
		bgSep   := lipgloss.NewStyle().Background(bg).Render(sep)
		markerS := lipgloss.NewStyle().Background(bg).Bold(true).Foreground(ui.ColorAccent).Render(markerChar)
		prefixS := lipgloss.NewStyle().Background(bg).Foreground(ui.ColorDim).Render(item.treePrefix)
		nameS   := ui.HighlightMatch(nameText, query,
			lipgloss.NewStyle().Background(bg).Bold(true).Foreground(ui.ColorCursorFg))
		statusS := statusStyle.Background(bg).Width(colStatus).Render(statusText)
		descS   := lipgloss.NewStyle().Background(bg).Foreground(ui.ColorDesc).Italic(true).Width(dw).Render(descText)
		leftPad := lipgloss.NewStyle().Background(bg).Render("  ")
		used := 2 + colMarker + colPad + nameColWidth(termWidth) + colPad + colStatus + colPad + dw
		trail := ""
		if termWidth > used {
			trail = lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", termWidth-used))
		}
		return leftPad + markerS + bgSep + prefixS + nameS + bgSep + statusS + bgSep + descS + trail
	}

	prefixS := ui.StyleTreeConnector.Render(item.treePrefix)
	var markerS, nameS string
	if b.IsCurrent {
		markerS = ui.StyleCurrentBranch.Render(markerChar)
		nameS = ui.HighlightMatch(nameText, query, ui.StyleCurrentBranch)
	} else if b.IsRemote {
		markerS = " "
		nameS = ui.HighlightMatch(nameText, query, ui.StyleRemoteName)
	} else {
		markerS = " "
		nameS = ui.HighlightMatch(nameText, query, lipgloss.NewStyle())
	}

	statusS := statusStyle.Width(colStatus).Render(statusText)
	descS   := ui.StyleDesc.Italic(true).Render(descText)

	return "  " + markerS + sep + prefixS + nameS + sep + statusS + sep + descS
}

// ── Git commands ───────────────────────────────────────────────────────────

func doSwitch(name string) tea.Cmd {
	return func() tea.Msg {
		return switchDoneMsg{err: git.SwitchBranch(name), name: name}
	}
}

func doSaveEdit(branch, parent, desc string) tea.Cmd {
	return func() tea.Msg {
		// Set or clear parent
		if parent == "" {
			if err := git.UnsetParent(branch); err != nil {
				return editSavedMsg{err: err, branch: branch}
			}
		} else {
			if err := git.SetParent(branch, parent); err != nil {
				return editSavedMsg{err: err, branch: branch}
			}
		}

		// Set or clear description
		if desc == "" {
			if err := git.UnsetDescription(branch); err != nil {
				return editSavedMsg{err: err, branch: branch}
			}
		} else {
			if err := git.SetDescription(branch, desc); err != nil {
				return editSavedMsg{err: err, branch: branch}
			}
		}

		var ahead, behind int
		var known bool
		if parent != "" {
			ahead, behind, known = git.ParentAheadBehind(branch, parent)
		}
		return editSavedMsg{branch: branch, parent: parent, desc: desc, ahead: ahead, behind: behind, known: known}
	}
}

// ── Helpers ────────────────────────────────────────────────────────────────

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func padRight(s string, w int) string {
	r := []rune(s)
	if len(r) >= w {
		return s
	}
	return s + strings.Repeat(" ", w-len(r))
}

// ── Tree builders ──────────────────────────────────────────────────────────

// buildRenderItems converts a flat branch list into a DFS-ordered []renderItem,
// with remote branches appended flat at the end.
func buildRenderItems(branches []git.Branch) []renderItem {
	nodes := ui.BuildBranchTree(branches, "")
	result := make([]renderItem, 0, len(nodes)+len(branches))
	for _, n := range nodes {
		result = append(result, renderItem{branch: n.Branch, treePrefix: n.TreePrefix, depth: n.Depth})
	}
	for _, b := range branches {
		if b.IsRemote {
			result = append(result, renderItem{branch: b})
		}
	}
	return result
}

// buildEditPickerItems builds picker items for the edit form's parent picker.
// Only local branches are included; the branch being edited is excluded.
func buildEditPickerItems(branches []git.Branch, exclude string) []renderItem {
	nodes := ui.BuildBranchTree(branches, exclude)
	result := make([]renderItem, 0, len(nodes))
	for _, n := range nodes {
		result = append(result, renderItem{branch: n.Branch, treePrefix: n.TreePrefix, depth: n.Depth})
	}
	return result
}

func (m *Model) applyFilter() {
	q := strings.ToLower(m.filterInput.Value())
	if q == "" {
		m.filtered = m.treeItems
	} else {
		var out []renderItem
		for _, b := range m.branches {
			if strings.Contains(strings.ToLower(b.Name), q) ||
				strings.Contains(strings.ToLower(b.Description), q) {
				out = append(out, renderItem{branch: b})
			}
		}
		m.filtered = out
	}
	m.cursor = 0
	m.offset = 0

	vis := len(m.filtered)
	if vis > maxVisible {
		vis = maxVisible
	}
	if vis < 1 {
		vis = 1
	}
	m.visibleRows = vis
}

func (m *Model) clampScroll() {
	if m.cursor < m.offset {
		m.offset = m.cursor
	}
	if m.cursor >= m.offset+m.visibleRows {
		m.offset = m.cursor - m.visibleRows + 1
	}
}

// restoreCursor moves the cursor to the branch with the given name in filtered,
// falling back to 0 if not found.
func (m *Model) restoreCursor(name string) {
	if name == "" {
		return
	}
	for i, item := range m.filtered {
		if item.branch.Name == name {
			m.cursor = i
			m.clampScroll()
			return
		}
	}
}
