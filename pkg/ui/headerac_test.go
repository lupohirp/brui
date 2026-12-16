package ui

import (
	"os"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

func headersModel() Model {
	req := &bru.BrunoRequest{ID: "r", Name: "R", Method: bru.MethodPost, URL: "https://x", BodyType: "json", BodyContent: `{"a":1}`}
	m := NewModel(&bru.BrunoCollection{RuntimeVariables: map[string]any{}, Requests: []*bru.BrunoRequest{req}})
	m.Width, m.Height = 120, 35
	m.openRequestTab(req)
	return m
}

func TestHeaderAutocomplete(t *testing.T) {
	m := headersModel()
	m = press(m, "i") // edit the Headers tab
	m = typeText(m, "cont")
	if m.HeaderAC == nil || m.HeaderAC.items[0].text != "Content-Type" {
		t.Fatalf("expected Content-Type first, got %+v", m.HeaderAC)
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "Content-Type") || !strings.Contains(view, "media type of the body") {
		t.Fatalf("dropdown not drawn:\n%s", view)
	}
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = nm.(Model)
	if m.ContentEditText != "Content-Type: " {
		t.Fatalf("name not completed: %q", m.ContentEditText)
	}
	// Values for the header are offered right away.
	if m.HeaderAC == nil || !m.HeaderAC.value || m.HeaderAC.items[0].text != "application/json" {
		t.Fatalf("expected value suggestions: %+v", m.HeaderAC)
	}
	m = typeText(m, "text/p")
	m = press(m, "enter")
	if m.ContentEditText != "Content-Type: text/plain" {
		t.Fatalf("value not completed: %q", m.ContentEditText)
	}
	if h := m.SelectedRequest.Headers; len(h) != 1 || h[0].Name != "Content-Type" || h[0].Value != "text/plain" {
		t.Fatalf("headers not applied: %+v", h)
	}
	// Esc closes the dropdown first, then leaves editing.
	m = press(m, "enter")
	m = typeText(m, "acc")
	m = press(m, "esc")
	if m.HeaderAC != nil || !m.IsEditingContent {
		t.Fatal("first esc should only close the dropdown")
	}
	m = press(m, "esc")
	if m.IsEditingContent {
		t.Fatal("second esc should stop editing")
	}
	// Other tabs never get header suggestions.
	m.ActiveTab = "body"
	m = press(m, "i")
	m = typeText(m, "cont")
	if m.HeaderAC != nil {
		t.Fatal("no header suggestions in the body")
	}
}

func TestExternalEditorRoundTrip(t *testing.T) {
	m := headersModel()
	m.ActiveTab = "body"
	var gotArgv []string
	var gotPath string
	orig := execCommand
	execCommand = func(argv []string, path string, done func(error) tea.Msg) tea.Cmd {
		gotArgv, gotPath = argv, path
		_ = os.WriteFile(path, []byte(`{"a":2}`+"\n"), 0o600) // what the user typed
		return func() tea.Msg { return done(nil) }
	}
	t.Cleanup(func() { execCommand = orig })
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "code -w")

	nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	m = nm.(Model)
	if cmd == nil || len(gotArgv) != 2 || gotArgv[0] != "code" || !strings.HasSuffix(gotPath, ".json") {
		t.Fatalf("editor not started as expected: %v %q", gotArgv, gotPath)
	}
	if st, err := os.Stat(gotPath); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("temp file must be private: %v", err)
	}
	nm, _ = m.Update(cmd())
	m = nm.(Model)
	if m.SelectedRequest.BodyContent != `{"a":2}` || m.IsEditingContent || !m.ModifiedRequests["r"] {
		t.Fatalf("edit not applied: %q editing=%v", m.SelectedRequest.BodyContent, m.IsEditingContent)
	}
	if _, err := os.Stat(gotPath); !os.IsNotExist(err) {
		t.Fatal("temp file not removed")
	}

	// The pager gets the response as plain text.
	m.LastResponse = &bru.HTTPResponse{Status: 200, Body: `{"ok":true}`, IsJSON: true}
	execCommand = func(argv []string, path string, done func(error) tea.Msg) tea.Cmd {
		gotArgv, gotPath = argv, path
		data, _ := os.ReadFile(path)
		if !strings.Contains(string(data), `"ok": true`) {
			t.Errorf("pager file: %q", data)
		}
		return func() tea.Msg { return done(nil) }
	}
	t.Setenv("PAGER", "")
	nm, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	m = nm.(Model)
	if cmd == nil || gotArgv[0] != "less" {
		t.Fatalf("pager not started: %v", gotArgv)
	}
	nm, _ = m.Update(cmd())
	if _, err := os.Stat(gotPath); !os.IsNotExist(err) {
		t.Fatal("pager temp file not removed")
	}
	_ = nm
}
