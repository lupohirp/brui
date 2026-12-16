package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

func paletteTestModel() Model {
	coll := &bru.BrunoCollection{
		Name:              "Demo",
		ActiveEnvironment: "Local",
		RuntimeVariables:  map[string]any{},
		Environments: []*bru.BrunoEnvironment{
			{Name: "Local", Variables: map[string]string{}},
			{Name: "Staging", Variables: map[string]string{}},
		},
		Folders: []*bru.BrunoFolder{{ID: "f", Name: "Users", Requests: []*bru.BrunoRequest{
			{ID: "a", Name: "List users", Method: bru.MethodGet, URL: "https://x/users"},
			{ID: "b", Name: "Delete user", Method: bru.MethodDelete, URL: "https://x/users/1"},
		}}},
	}
	m := NewModel(coll)
	m.Width, m.Height = 120, 35
	return m
}

func typeText(m Model, s string) Model {
	for _, r := range s {
		var msg tea.KeyMsg
		if r == ' ' {
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		} else {
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}}
		}
		nm, _ := m.Update(msg)
		m = nm.(Model)
	}
	return m
}

func TestFuzzyMatch(t *testing.T) {
	if _, pos, ok := fuzzyMatch("sr", "Send request"); !ok || len(pos) != 2 || pos[0] != 0 || pos[1] != 5 {
		t.Fatalf("sr should match the word starts of Send request: %v %v", pos, ok)
	}
	if _, _, ok := fuzzyMatch("xyz", "Send request"); ok {
		t.Fatal("xyz must not match")
	}
	a, _, _ := fuzzyMatch("save", "Save request")
	b, _, _ := fuzzyMatch("save", "Show response headers via env")
	if a <= b {
		t.Fatalf("a contiguous prefix should score higher: %d vs %d", a, b)
	}
}

func TestPaletteRunsCommandsAndOpensRequests(t *testing.T) {
	m := paletteTestModel()
	m = press(m, "ctrl+p")
	if m.Palette == nil {
		t.Fatal("ctrl+p should open the palette")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Commands") || !strings.Contains(view, "Send request") {
		t.Fatalf("palette not drawn:\n%s", view)
	}

	m = typeText(m, "dracula")
	if got := m.paletteMatches(); len(got) == 0 || got[0].item.title != "Theme: Dracula" {
		t.Fatalf("expected Theme: Dracula first, got %+v", got)
	}
	m = press(m, "enter")
	if m.Palette != nil || theme.AllThemes[m.ThemeIdx].Name != "Dracula" {
		t.Fatalf("enter should run the command and close: palette=%v theme=%s", m.Palette, m.Theme.Name)
	}

	m = press(m, "ctrl+p")
	m = typeText(m, "staging")
	m = press(m, "enter")
	if m.Coll.ActiveEnvironment != "Staging" {
		t.Fatalf("environment command not applied: %q", m.Coll.ActiveEnvironment)
	}

	// Requests are listed too, and can be found by folder.
	m = press(m, "ctrl+p")
	m = typeText(m, "users delete")
	m = press(m, "enter")
	if m.SelectedRequest == nil || m.SelectedRequest.ID != "b" || m.findTab(m.SelectedRequest) < 0 {
		t.Fatalf("request not opened in a tab: %v", m.SelectedRequest)
	}

	// Descriptions are not searched: "del" finds requests and commands named so.
	m = press(m, "ctrl+p")
	m = typeText(m, "del")
	for _, pm := range m.paletteMatches() {
		if pm.item.title == "Change method" {
			t.Fatal("del must not match Change method through its description")
		}
	}
	m = press(m, "esc")

	// Esc closes without running anything; backspace edits the query.
	m = press(m, "ctrl+p")
	m = typeText(m, "quiz")
	m = press(m, "backspace")
	if m.Palette.Query != "qui" {
		t.Fatalf("backspace: query=%q", m.Palette.Query)
	}
	m = press(m, "esc")
	if m.Palette != nil {
		t.Fatal("esc should close the palette")
	}
}

func TestJumpMode(t *testing.T) {
	m := paletteTestModel()
	m = press(m, "down", "enter") // open "List users"
	m = press(m, "ctrl+o")
	if !m.Jump {
		t.Fatal("ctrl+o should start jump mode")
	}
	if !strings.Contains(ansi.Strip(m.View()), "Press a key to jump") {
		t.Fatal("jump banner missing")
	}

	// Find the label drawn on the response Headers tab and press it.
	l := m.layout()
	_, ranges := m.respTabsLine(l)
	headersCol := rangeOf(t, ranges, "headers").start
	key := ""
	for _, jt := range m.jumpTargets() {
		if jt.row == l.RespTabsRow && jt.col == headersCol {
			key = jt.key
		}
	}
	if key == "" {
		t.Fatal("no jump label on the response Headers tab")
	}
	m = press(m, key)
	if m.Jump || m.ActiveRespTab != "headers" {
		t.Fatalf("jump did not act: jump=%v tab=%s", m.Jump, m.ActiveRespTab)
	}

	// Labels are unique, and any other key just dismisses.
	seen := map[string]bool{}
	for _, jt := range m.jumpTargets() {
		if seen[jt.key] {
			t.Fatalf("duplicate jump key %q", jt.key)
		}
		seen[jt.key] = true
	}
	m = press(m, "ctrl+o")
	before := m.ActiveTab
	m = press(m, "esc")
	if m.Jump || m.ActiveTab != before {
		t.Fatal("esc should only dismiss jump mode")
	}
}

func TestPaletteAndJumpKeepScreenSize(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {120, 35}} {
		m := paletteTestModel()
		m.Width, m.Height = sz[0], sz[1]
		m = press(m, "down", "enter")
		for _, mode := range []string{"ctrl+p", "ctrl+o"} {
			v := press(m, mode).View()
			lines := strings.Split(v, "\n")
			if len(lines) != sz[1] {
				t.Fatalf("%s at %v: %d lines", mode, sz, len(lines))
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w != sz[0] {
					t.Fatalf("%s at %v: line %d width %d", mode, sz, i, w)
				}
			}
		}
	}
}

func TestCtrlPKeepsItsMeaningInSearch(t *testing.T) {
	m := paletteTestModel()
	m = press(m, "/")
	m = typeText(m, "user")
	m = press(m, "down")
	before := m.SelectedIdx
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m = nm.(Model)
	if m.Palette != nil {
		t.Fatal("ctrl+p in search must move to the previous result, not open the palette")
	}
	if m.SelectedIdx >= before {
		t.Fatalf("ctrl+p should select the previous result: %d -> %d", before, m.SelectedIdx)
	}
}

func TestPaletteShowsEnvironmentsFirst(t *testing.T) {
	m := paletteTestModel()
	m = press(m, "down", "enter", "ctrl+p")
	view := ansi.Strip(m.View())
	for _, want := range []string{"Environment: Local", "Environment: Staging"} {
		if !strings.Contains(view, want) {
			t.Fatalf("%s should be visible without typing:\n%s", want, view)
		}
	}
}
