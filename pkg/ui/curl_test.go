package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

func TestCurlExportModalCopiesAndTogglesVars(t *testing.T) {
	var copied string
	origWrite := writeClipboard
	writeClipboard = func(s string) error {
		copied = s
		return nil
	}
	t.Cleanup(func() { writeClipboard = origWrite })

	coll := &bru.BrunoCollection{
		Name:              "Demo",
		ActiveEnvironment: "Dev",
		Environments: []*bru.BrunoEnvironment{
			{Name: "Dev", Variables: map[string]string{"host": "https://api.dev.local", "tok": "abc123"}},
		},
		Requests: []*bru.BrunoRequest{
			{
				ID:              "r1",
				Name:            "Create Item",
				Method:          bru.MethodPost,
				URL:             "{{host}}/items",
				AuthType:        "bearer",
				AuthBearerToken: "{{tok}}",
				BodyType:        "json",
				BodyContent:     `{"ok":true}`,
			},
		},
	}
	m := NewModel(coll)
	m.Width, m.Height = 120, 35

	// Press 'y' -> opens export modal and copies resolved cURL immediately.
	m = press(m, "y")
	if m.CurlExport == nil {
		t.Fatal("expected CurlExport modal to open on 'y'")
	}
	if !strings.Contains(copied, "https://api.dev.local/items") || !strings.Contains(copied, "Bearer abc123") {
		t.Fatalf("expected resolved cURL copied, got:\n%s", copied)
	}

	// Strict dimensions across terminal sizes.
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 35}, {160, 45}} {
		m.Width, m.Height = sz[0], sz[1]
		view := m.View()
		if lipgloss.Width(view) != sz[0] || lipgloss.Height(view) != sz[1] {
			t.Errorf("export modal at %dx%d rendered %dx%d", sz[0], sz[1], lipgloss.Width(view), lipgloss.Height(view))
		}
		for i, line := range strings.Split(view, "\n") {
			if w := ansi.StringWidth(line); w != sz[0] {
				t.Errorf("export modal at %dx%d line %d width=%d != %d", sz[0], sz[1], i, w, sz[0])
			}
		}
	}

	// Press 'r' -> switches to raw {{variables}} and re-copies.
	m = press(m, "r")
	if m.CurlExport.ResolveVars {
		t.Fatal("expected ResolveVars=false after 'r'")
	}
	if !strings.Contains(copied, "{{host}}/items") || !strings.Contains(copied, "Bearer {{tok}}") {
		t.Fatalf("expected raw cURL copied after toggle, got:\n%s", copied)
	}

	// Esc closes modal.
	m = press(m, "esc")
	if m.CurlExport != nil {
		t.Fatal("Esc should close CurlExport modal")
	}
}

func TestCurlImportModalPasteCreatesBruAndOpensTab(t *testing.T) {
	dir := makeTempCollection(t, "ImportTest", "Existing")
	coll, err := bru.LoadCollection(dir)
	if err != nil {
		t.Fatal(err)
	}

	origRead := readClipboard
	readClipboard = func() (string, error) {
		return `curl -X POST 'https://api.example.com/v1/orders' -H 'X-App: brui' -d '{"item":"coffee"}'`, nil
	}
	t.Cleanup(func() { readClipboard = origRead })

	m := NewModel(coll)
	m.Width, m.Height = 120, 35

	// Press 'p' -> opens import modal.
	m = press(m, "p")
	if m.CurlImport == nil {
		t.Fatal("expected CurlImport modal to open on 'p'")
	}

	// Ctrl+V pastes from clipboard and auto-parses + infers name.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlV})
	m = nm.(Model)
	if m.CurlImport.Parsed == nil || m.CurlImport.Parsed.Method != bru.MethodPost {
		t.Fatalf("expected parsed POST request, got parsed=%+v err=%q", m.CurlImport.Parsed, m.CurlImport.ParseErr)
	}
	if m.CurlImport.Name == "" {
		t.Fatal("expected auto-inferred request name")
	}

	// Strict dimensions while import modal is open.
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 35}, {160, 45}} {
		m.Width, m.Height = sz[0], sz[1]
		view := m.View()
		if lipgloss.Width(view) != sz[0] || lipgloss.Height(view) != sz[1] {
			t.Errorf("import modal at %dx%d rendered %dx%d", sz[0], sz[1], lipgloss.Width(view), lipgloss.Height(view))
		}
	}

	// Enter saves the .bru file, closes modal, and opens it in a new tab.
	m = press(m, "enter")
	if m.CurlImport != nil {
		t.Fatalf("import modal should close after Enter, err=%q", m.CurlImport.ParseErr)
	}
	if m.SelectedRequest == nil || m.SelectedRequest.URL != "https://api.example.com/v1/orders" {
		t.Fatalf("imported request not selected: %+v", m.SelectedRequest)
	}
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 1 {
		t.Fatalf("expected imported request opened in tab 1, got len=%d active=%d", len(m.OpenTabs), m.ActiveTabIdx)
	}
	if _, err := os.Stat(m.SelectedRequest.FilePath); err != nil {
		t.Fatalf("imported .bru file missing on disk: %v", err)
	}
	if filepath.Dir(m.SelectedRequest.FilePath) != dir {
		t.Errorf("expected file saved in %s, got %s", dir, m.SelectedRequest.FilePath)
	}
}

func TestCurlImportBracketedPasteDoesNotSubmitEarly(t *testing.T) {
	dir := makeTempCollection(t, "PasteTest", "Existing")
	coll, err := bru.LoadCollection(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(coll)
	m.Width, m.Height = 120, 35
	m = press(m, "p")

	multiline := "curl 'https://api.example.com/health' \\\n  -H 'Accept: application/json'"
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(multiline), Paste: true})
	m = nm.(Model)

	if m.CurlImport == nil {
		t.Fatal("bracketed paste must keep modal open for review before Enter")
	}
	if m.CurlImport.Parsed == nil || m.CurlImport.Parsed.URL != "https://api.example.com/health" {
		t.Fatalf("bracketed paste did not parse: %+v err=%q", m.CurlImport.Parsed, m.CurlImport.ParseErr)
	}
}

func TestCurlButtonsClickOnRequestSeparator(t *testing.T) {
	origWrite := writeClipboard
	writeClipboard = func(string) error { return nil }
	t.Cleanup(func() { writeClipboard = origWrite })

	dir := makeTempCollection(t, "BtnTest", "Ping")
	coll, err := bru.LoadCollection(dir)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(coll)
	m.Width, m.Height = 120, 35

	sidebarW, contentW, _, _, _ := m.layoutDimensions()
	expStart, _, impStart, _ := reqActionButtonRanges(contentW - 2)
	if expStart < 0 || impStart < 0 {
		t.Fatal("expected action buttons visible at 120x35")
	}

	// Click [Y] cURL button on separator row (reqTop+3 = 9).
	nm, _ := m.Update(tea.MouseMsg{
		X:      sidebarW + 1 + expStart + 2,
		Y:      5 + tabBarH + 3,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = nm.(Model)
	if m.CurlExport == nil {
		t.Fatal("clicking [Y] cURL button should open CurlExport modal")
	}
	m = press(m, "esc")

	// Click [P] Import button on separator row (reqTop+3 = 9).
	nm, _ = m.Update(tea.MouseMsg{
		X:      sidebarW + 1 + impStart + 2,
		Y:      5 + tabBarH + 3,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = nm.(Model)
	if m.CurlImport == nil {
		t.Fatal("clicking [P] Import button should open CurlImport modal")
	}
}
