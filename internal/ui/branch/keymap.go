package branch

import (
	"github.com/charmbracelet/bubbles/key"
)

// PickerMode controls the Enter-key behavior in the branch list.
type PickerMode int

const (
	ModeSwitch PickerMode = iota // default: checkout/switch to selected branch
	ModeSelect                    // return selected branch name, no git action
)

// String returns a human-readable label for the mode, used in key hints.
func (m PickerMode) String() string {
	switch m {
	case ModeSelect:
		return "select"
	default:
		return "switch"
	}
}

// keyMap defines all keybindings for the branch view.
type keyMap struct {
	Up       key.Binding
	Down     key.Binding
	PageUp   key.Binding
	PageDown key.Binding
	Switch   key.Binding
	Edit     key.Binding
	Delete   key.Binding // ctrl+x: delete highlighted branch
	Cleanup  key.Binding // ctrl+k: open cleanup sweep
	EscBack  key.Binding // esc: clear filter if active, else quit
	Quit     key.Binding // ctrl+c: force quit

	mode PickerMode
}

// defaultKeyMap returns the keybindings used by the branch view.
func defaultKeyMap(mode PickerMode) keyMap {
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
		Switch: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", mode.String()),
		),
		Edit: key.NewBinding(
			key.WithKeys("ctrl+e"),
			key.WithHelp("ctrl+e", "edit"),
		),
		Delete: key.NewBinding(
			key.WithKeys("ctrl+x"),
			key.WithHelp("ctrl+x", "delete"),
		),
		Cleanup: key.NewBinding(
			key.WithKeys("ctrl+k"),
			key.WithHelp("ctrl+k", "bulk delete"),
		),
		EscBack: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "clear/quit"),
		),
		Quit: key.NewBinding(
			key.WithKeys("ctrl+c"),
		),
		mode: mode,
	}
}

// ShortHelp implements help.KeyMap — shown in normal navigation mode.
// Edit is only offered in ModeSwitch; merge-selection has no edit affordance.
func (k keyMap) ShortHelp() []key.Binding {
	if k.mode == ModeSelect {
		return []key.Binding{k.Up, k.Down, k.Switch, k.EscBack}
	}
	return []key.Binding{k.Up, k.Down, k.Switch, k.Edit, k.Delete, k.Cleanup, k.EscBack}
}

// FullHelp implements help.KeyMap — not used, but required by the interface.
func (k keyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{k.ShortHelp()}
}
