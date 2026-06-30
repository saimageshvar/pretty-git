package cleanup

import "github.com/charmbracelet/bubbles/key"

type keyMap struct {
	Up      key.Binding
	Down    key.Binding
	Toggle  key.Binding // space — toggle the highlighted row
	All     key.Binding // a — toggle all merged rows
	Force   key.Binding // shift+D — force-include an unmerged row
	Confirm key.Binding // enter — go to confirm / execute delete
	Cancel  key.Binding // esc — back from confirm / quit
	Quit    key.Binding // ctrl+c
}

func defaultKeyMap() keyMap {
	return keyMap{
		Up:      key.NewBinding(key.WithKeys("up"), key.WithHelp("↑", "up")),
		Down:    key.NewBinding(key.WithKeys("down"), key.WithHelp("↓", "down")),
		Toggle:  key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "toggle")),
		All:     key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "all merged")),
		Force:   key.NewBinding(key.WithKeys("D"), key.WithHelp("shift+D", "force unmerged")),
		Confirm: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "delete")),
		Cancel:  key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "cancel")),
		Quit:    key.NewBinding(key.WithKeys("ctrl+c")),
	}
}
