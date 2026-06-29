package log

import "github.com/charmbracelet/bubbles/key"

// pane identifies which pane currently has focus.
type pane int

const (
	paneList    pane = 0
	paneDetail  pane = 1
	paneFilters pane = 2
)

// keyMap defines the log view's bindings. The view is fzf-style: every
// printable key types into an always-on filter, so navigation is restricted
// to non-typing keys (arrows, page keys, chords) — matching `pgit branch`.
type keyMap struct {
	// List pane navigation
	Up       key.Binding
	Down     key.Binding
	PageUp   key.Binding
	PageDown key.Binding

	// Pane switching
	FocusDetail  key.Binding // → enter detail pane
	FocusList    key.Binding // ← return to list pane
	FocusFilters key.Binding // ctrl+f enter filter bar

	EscBack key.Binding // esc: clear filter if active, else quit
	Quit    key.Binding // ctrl+c: force quit

	// Filter bar navigation (active when paneFilters focused)
	FilterLeft   key.Binding // ← move cursor left
	FilterRight  key.Binding // → move cursor right
	FilterToggle key.Binding // space toggle focused checkbox
	FilterExit   key.Binding // esc/enter exit filter bar
}

func defaultKeyMap() keyMap {
	return keyMap{
		Up: key.NewBinding(
			key.WithKeys("up"),
			key.WithHelp("↑", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("down"),
			key.WithHelp("↓", "down"),
		),
		PageUp: key.NewBinding(
			key.WithKeys("pgup", "ctrl+u"),
			key.WithHelp("PgUp", "page up"),
		),
		PageDown: key.NewBinding(
			key.WithKeys("pgdown", "ctrl+d"),
			key.WithHelp("PgDn", "page dn"),
		),
		FocusDetail: key.NewBinding(
			key.WithKeys("right"),
			key.WithHelp("→", "expand"),
		),
		FocusList: key.NewBinding(
			key.WithKeys("left"),
			key.WithHelp("←", "back"),
		),
		FocusFilters: key.NewBinding(
			key.WithKeys("ctrl+f"),
			key.WithHelp("ctrl+f", "filters"),
		),
		EscBack: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "clear/quit"),
		),
		Quit: key.NewBinding(
			key.WithKeys("ctrl+c"),
		),
		FilterLeft: key.NewBinding(
			key.WithKeys("left"),
			key.WithHelp("←/→", "move"),
		),
		FilterRight: key.NewBinding(
			key.WithKeys("right"),
		),
		FilterToggle: key.NewBinding(
			key.WithKeys(" "),
			key.WithHelp("space", "toggle"),
		),
		FilterExit: key.NewBinding(
			key.WithKeys("esc", "enter"),
			key.WithHelp("esc", "done"),
		),
	}
}

// listHelp is shown when the list pane is focused.
func (k keyMap) listHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.FocusDetail, k.FocusFilters, k.EscBack}
}

// detailHelp is shown when the detail pane is focused.
func (k keyMap) detailHelp() []key.Binding {
	return []key.Binding{k.Up, k.Down, k.FocusList, k.EscBack}
}

// filterHelp is shown when the filter bar is focused.
func (k keyMap) filterHelp() []key.Binding {
	return []key.Binding{k.FilterLeft, k.FilterToggle, k.FilterExit}
}

func (k keyMap) ShortHelp() []key.Binding  { return k.listHelp() }
func (k keyMap) FullHelp() [][]key.Binding { return [][]key.Binding{k.listHelp()} }
