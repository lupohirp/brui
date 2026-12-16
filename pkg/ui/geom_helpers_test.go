package ui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// rangeOf returns the clickable range with the given id.
func rangeOf(t *testing.T, ranges []tabRange, id string) tabRange {
	t.Helper()
	for _, r := range ranges {
		if r.id == id {
			return r
		}
	}
	t.Fatalf("no clickable range %q in %+v", id, ranges)
	return tabRange{}
}

// clickAt sends a left click at screen cell (x, y).
func clickAt(m Model, x, y int) Model {
	nm, _ := m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	return nm.(Model)
}
