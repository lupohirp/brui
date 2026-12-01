package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

func helpTestModel(w, h int) Model {
	req := &bru.BrunoRequest{
		ID:     "r1",
		Name:   "Get User",
		Method: bru.MethodGet,
		URL:    "https://api.example.com/users",
	}
	coll := &bru.BrunoCollection{
		Name:     "TestColl",
		Requests: []*bru.BrunoRequest{req},
	}
	m := NewModel(coll)
	m.Width = w
	m.Height = h
	return m
}

func TestHelpModalOpenAndClose(t *testing.T) {
	m := helpTestModel(120, 35)

	// Open with '?'.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = nm.(Model)
	if !m.IsHelpModalOpen {
		t.Fatal("expected '?' to open help modal")
	}

	view := ansi.Strip(m.View())
	for _, want := range []string{
		"KEYBOARD SHORTCUTS",
		"EXPLORER & NAVIGATION",
		"REQUEST & RESPONSE",
		"EDITING",
		"ENVIRONMENT MANAGER (E)",
		"SEARCH (/) & DIALOGS",
		"GENERAL & MOUSE",
		"Cycle color theme",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("help modal view missing %q", want)
		}
	}

	// Close with '?'.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = nm.(Model)
	if m.IsHelpModalOpen {
		t.Fatal("expected '?' to toggle help modal closed")
	}

	// Open with F1, close with Esc.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyF1})
	m = nm.(Model)
	if !m.IsHelpModalOpen {
		t.Fatal("expected F1 to open help modal")
	}
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(Model)
	if m.IsHelpModalOpen {
		t.Fatal("expected Esc to close help modal")
	}

	// Open by clicking [?] Help on the bottom status bar.
	clickHelp := tea.MouseMsg{
		X:      m.Width - 3,
		Y:      m.Height - 1,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	}
	nm, _ = m.Update(clickHelp)
	m = nm.(Model)
	if !m.IsHelpModalOpen {
		t.Fatal("expected clicking [?] Help on status bar to open help modal")
	}

	// Clicking outside the modal closes it.
	nm, _ = m.Update(tea.MouseMsg{
		X:      0,
		Y:      0,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = nm.(Model)
	if m.IsHelpModalOpen {
		t.Fatal("expected clicking outside help modal to close it")
	}
}

func TestHelpModalStrictDimensions(t *testing.T) {
	sizes := [][2]int{
		{80, 24},
		{100, 30},
		{120, 35},
		{160, 45},
	}
	for _, sz := range sizes {
		m := helpTestModel(sz[0], sz[1])
		m.openHelpModal()
		view := m.View()
		if gotW := lipgloss.Width(view); gotW != sz[0] {
			t.Errorf("at %dx%d: rendered width %d != %d", sz[0], sz[1], gotW, sz[0])
		}
		if gotH := lipgloss.Height(view); gotH != sz[1] {
			t.Errorf("at %dx%d: rendered height %d != %d", sz[0], sz[1], gotH, sz[1])
		}
		for i, line := range strings.Split(view, "\n") {
			if w := ansi.StringWidth(line); w != sz[0] {
				t.Errorf("at %dx%d: line %d width %d != %d", sz[0], sz[1], i, w, sz[0])
			}
		}
	}
}

func TestHelpModalScrollOnSmallScreen(t *testing.T) {
	m := helpTestModel(80, 22)
	m.openHelpModal()
	if m.helpMaxScroll() == 0 {
		t.Fatal("expected help modal on 80x22 to require scrolling")
	}

	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = nm.(Model)
	if m.HelpScroll != 1 {
		t.Fatalf("expected HelpScroll=1 after Down, got %d", m.HelpScroll)
	}

	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	m = nm.(Model)
	if m.HelpScroll != 6 {
		t.Fatalf("expected HelpScroll=6 after PgDown, got %d", m.HelpScroll)
	}

	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	m = nm.(Model)
	if m.HelpScroll != m.helpMaxScroll() {
		t.Fatalf("expected HelpScroll=%d after 'G', got %d", m.helpMaxScroll(), m.HelpScroll)
	}

	// Wheel up scrolls back toward top.
	nm, _ = m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	m = nm.(Model)
	if m.HelpScroll >= m.helpMaxScroll() {
		t.Fatalf("expected wheel up to decrease HelpScroll, got %d", m.HelpScroll)
	}

	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'g'}})
	m = nm.(Model)
	if m.HelpScroll != 0 {
		t.Fatalf("expected HelpScroll=0 after 'g', got %d", m.HelpScroll)
	}
}

func TestHelpKeyDoesNotInterceptTextEditing(t *testing.T) {
	m := helpTestModel(120, 35)

	// In URL edit mode, '?' must type '?' (e.g. query string), not open help.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'u'}})
	m = nm.(Model)
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'?'}})
	m = nm.(Model)
	if m.IsHelpModalOpen {
		t.Fatal("'?' while editing URL must not open help modal")
	}
	if !strings.HasSuffix(m.URLEditText, "?") {
		t.Fatalf("expected '?' to be inserted into URL, got %q", m.URLEditText)
	}
}

func TestHelpModalOverEnvModalPreservesUnderlyingModal(t *testing.T) {
	m := helpTestModel(120, 35)
	m.openEnvironmentModal()

	// Click [?] Help on the bottom bar while Env Modal is open.
	nm, _ := m.Update(tea.MouseMsg{
		X:      m.Width - 3,
		Y:      m.Height - 1,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = nm.(Model)
	if !m.IsHelpModalOpen || !m.IsEnvModalOpen {
		t.Fatalf("expected both help and env modal flags set: help=%v env=%v", m.IsHelpModalOpen, m.IsEnvModalOpen)
	}

	// Esc closes only the help modal, returning to Env Modal.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = nm.(Model)
	if m.IsHelpModalOpen {
		t.Fatal("expected Esc to close help modal")
	}
	if !m.IsEnvModalOpen {
		t.Fatal("expected underlying env modal to remain open")
	}
}
