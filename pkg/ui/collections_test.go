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

func makeTempCollection(t *testing.T, name, reqName string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "bruno.json"), []byte(`{"name":"`+name+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	reqBru := "meta {\n  name: " + reqName + "\n  type: http\n  seq: 1\n}\n\nget {\n  url: https://example.com/ping\n}\n"
	if err := os.WriteFile(filepath.Join(dir, "ping.bru"), []byte(reqBru), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCollectionPickerListSwitchAndDimensions(t *testing.T) {
	t.Setenv("BRUI_BRUNO_STATE", filepath.Join(t.TempDir(), "missing.json"))
	dirA := makeTempCollection(t, "Alpha API", "Ping Alpha")
	dirB := makeTempCollection(t, "Beta API", "Ping Beta")

	collA, err := bru.LoadCollection(dirA)
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(collA)
	m.Width, m.Height = 120, 35
	m.RecentCollections = []string{dirA, dirB}
	var openedPath string
	m.OnCollectionOpen = func(p string) error {
		openedPath = p
		return nil
	}

	// Open with 'c'.
	m = press(m, "c")
	if m.CollectionPicker == nil || m.CollectionPicker.Mode != "list" {
		t.Fatalf("expected collection picker in list mode, got %+v", m.CollectionPicker)
	}

	// Strict dimensions across terminal sizes.
	for _, sz := range [][2]int{{80, 24}, {100, 30}, {120, 35}, {160, 45}} {
		m.Width, m.Height = sz[0], sz[1]
		view := m.View()
		if lipgloss.Width(view) != sz[0] || lipgloss.Height(view) != sz[1] {
			t.Errorf("at %dx%d: rendered %dx%d", sz[0], sz[1], lipgloss.Width(view), lipgloss.Height(view))
		}
		for i, l := range strings.Split(view, "\n") {
			if w := ansi.StringWidth(l); w != sz[0] {
				t.Errorf("at %dx%d: line %d width %d != %d", sz[0], sz[1], i, w, sz[0])
			}
		}
	}

	// Move down to Beta API and press Enter.
	m = press(m, "down", "enter")
	if m.CollectionPicker != nil {
		t.Fatal("picker should close after opening collection")
	}
	if m.Coll.Name != "Beta API" || m.Coll.Path != dirB {
		t.Fatalf("expected Beta API (%s), got %s (%s)", dirB, m.Coll.Name, m.Coll.Path)
	}
	if openedPath != dirB {
		t.Errorf("OnCollectionOpen got %q, want %q", openedPath, dirB)
	}
	if len(m.OpenTabs) != 1 || m.SelectedRequest == nil || m.SelectedRequest.Name != "Ping Beta" {
		t.Fatalf("tabs/request not reset for new collection: tabs=%d req=%v", len(m.OpenTabs), m.SelectedRequest)
	}
}

func TestCollectionPickerBrowseAndPathModes(t *testing.T) {
	t.Setenv("BRUI_BRUNO_STATE", filepath.Join(t.TempDir(), "missing.json"))
	parent := t.TempDir()
	collDir := filepath.Join(parent, "my-service")
	if err := os.MkdirAll(collDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(collDir, "bruno.json"), []byte(`{"name":"My Service"}`), 0o644)
	_ = os.WriteFile(filepath.Join(collDir, "health.bru"), []byte("meta {\n  name: Health\n}\nget {\n  url: https://example.com\n}\n"), 0o644)

	m := NewModel(bru.EmptyCollection())
	m.Width, m.Height = 120, 35
	m.OpenCollectionPicker(true)
	if m.CollectionPicker == nil || m.CollectionPicker.Mode != "browse" {
		t.Fatalf("with no known collections, picker should start in browse mode, got %+v", m.CollectionPicker)
	}

	// Browse parent dir -> "my-service" should be detected with IsBrunoColl=true.
	m.CollectionPicker.loadBrowseDir(parent)
	found := false
	for i, e := range m.CollectionPicker.BrowseEntries {
		if e.Name == "my-service" && e.IsBrunoColl {
			m.CollectionPicker.BrowseIdx = i
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected my-service with IsBrunoColl=true in %+v", m.CollectionPicker.BrowseEntries)
	}
	if !strings.Contains(ansi.Strip(m.View()), "[Bruno]") {
		t.Error("expected [Bruno] marker in browse view")
	}

	// Pressing Enter on a Bruno folder opens it directly.
	m = press(m, "enter")
	if m.CollectionPicker != nil || m.Coll.Name != "My Service" {
		t.Fatalf("expected My Service to be opened, picker=%v coll=%v", m.CollectionPicker, m.Coll.Name)
	}

	// Test path mode: invalid path shows error, valid path opens.
	m.OpenCollectionPicker(false)
	m = press(m, "p")
	if m.CollectionPicker.Mode != "path" {
		t.Fatalf("expected path mode, got %s", m.CollectionPicker.Mode)
	}
	m.CollectionPicker.PathInput = filepath.Join(parent, "does-not-exist")
	m.CollectionPicker.PathCursor = len(m.CollectionPicker.PathInput)
	m = press(m, "enter")
	if m.CollectionPicker == nil || m.CollectionPicker.ErrMsg == "" {
		t.Fatal("invalid path should stay open and set ErrMsg")
	}
	m.CollectionPicker.PathInput = collDir
	m.CollectionPicker.PathCursor = len(collDir)
	m = press(m, "enter")
	if m.CollectionPicker != nil || m.Coll.Path != collDir {
		t.Fatalf("valid path should open collection, picker=%v path=%q", m.CollectionPicker, m.Coll.Path)
	}
}

func TestCollectionPickerQuitOnEscWhenEmpty(t *testing.T) {
	t.Setenv("BRUI_BRUNO_STATE", filepath.Join(t.TempDir(), "missing.json"))
	m := NewModel(bru.EmptyCollection())
	m.Width, m.Height = 100, 30
	m.OpenCollectionPicker(true)

	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil {
		t.Fatal("expected tea.Quit cmd when pressing Esc on initial empty collection picker")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Fatalf("expected tea.QuitMsg, got %T", cmd())
	}
}
