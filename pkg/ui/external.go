package ui

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// External tools: the active request tab can be edited in $VISUAL/$EDITOR
// (x, or F4 while editing), and the response opened in $PAGER (v).
// Temporary files are private (0600) and removed afterwards.

type editorDoneMsg struct {
	path  string
	tab   string
	reqID string
	err   error
}

type pagerDoneMsg struct {
	path string
	err  error
}

// commandFromEnv returns the command named by the first set variable, split
// into program and arguments ("code -w" works), or the fallback.
func commandFromEnv(fallback string, vars ...string) []string {
	for _, v := range vars {
		if f := strings.Fields(os.Getenv(v)); len(f) > 0 {
			return f
		}
	}
	return strings.Fields(fallback)
}

func writeTemp(pattern, content string) (string, error) {
	f, err := os.CreateTemp("", pattern) // 0600
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := f.WriteString(content); err != nil {
		os.Remove(f.Name())
		return "", err
	}
	return f.Name(), nil
}

// execCommand is replaced in tests.
var execCommand = func(argv []string, path string, done func(error) tea.Msg) tea.Cmd {
	c := exec.Command(argv[0], append(argv[1:], path)...)
	return tea.ExecProcess(c, func(err error) tea.Msg { return done(err) })
}

// openInEditor edits the active request tab (headers, params, body, auth,
// docs) in the external editor.
func (m *Model) openInEditor() tea.Cmd {
	req := m.SelectedRequest
	if req == nil {
		m.StatusMsg = "No request selected"
		return nil
	}
	if !m.IsEditingContent {
		m.startEditingContent()
	}
	m.HeaderAC = nil
	ext := ".txt"
	if m.ActiveTab == "body" {
		switch strings.ToLower(req.BodyType) {
		case "json":
			ext = ".json"
		case "xml":
			ext = ".xml"
		case "graphql":
			ext = ".graphql"
		}
	}
	if m.ActiveTab == "docs" {
		ext = ".md"
	}
	path, err := writeTemp("brui-"+m.ActiveTab+"-*"+ext, m.ContentEditText)
	if err != nil {
		m.StatusMsg = "Cannot create a temporary file: " + err.Error()
		return nil
	}
	argv := commandFromEnv("vi", "VISUAL", "EDITOR")
	tab, id := m.ActiveTab, req.ID
	m.StatusMsg = fmt.Sprintf("Editing %s in %s…", tab, argv[0])
	return execCommand(argv, path, func(err error) tea.Msg { return editorDoneMsg{path: path, tab: tab, reqID: id, err: err} })
}

func (m *Model) applyEditorDone(msg editorDoneMsg) {
	defer os.Remove(msg.path)
	if msg.err != nil {
		m.StatusMsg = "Editor failed: " + msg.err.Error()
		return
	}
	data, err := os.ReadFile(msg.path)
	if err != nil {
		m.StatusMsg = "Cannot read the edited file: " + err.Error()
		return
	}
	if m.SelectedRequest == nil || m.SelectedRequest.ID != msg.reqID {
		m.StatusMsg = "The request changed while editing: edit discarded"
		return
	}
	text := strings.TrimSuffix(string(data), "\n") // editors add a final newline
	m.ActiveTab = msg.tab
	if !m.IsEditingContent {
		m.startEditingContent()
	}
	if text == m.ContentEditText {
		m.IsEditingContent = false
		m.StatusMsg = "No changes"
		return
	}
	m.ContentEditText = text
	m.ContentCursor = len(text)
	m.saveTabContent()
	m.IsEditingContent = false
	m.StatusMsg = fmt.Sprintf("%s updated from the editor — S to save to disk", msg.tab)
}

// responsePlainText is the active response tab as plain text.
func (m Model) responsePlainText() (string, string) {
	r := m.LastResponse
	if r == nil {
		return "", ""
	}
	switch m.ActiveRespTab {
	case "body":
		text, isJSON := bodyText(r, m.exploreView())
		if isJSON {
			return text + "\n", ".json"
		}
		return text + "\n", ".txt"
	case "headers":
		var sb strings.Builder
		fmt.Fprintf(&sb, "%s\n", r.StatusText)
		for _, k := range sortedKeys(r.Headers) {
			fmt.Fprintf(&sb, "%s: %s\n", k, r.Headers[k])
		}
		return sb.String(), ".txt"
	}
	var lines []string
	l := m.layout()
	for _, s := range m.responseContentLines(l) {
		lines = append(lines, ansi.Strip(s))
	}
	return strings.Join(lines, "\n") + "\n", ".txt"
}

// openInPager shows the response in the pager.
func (m *Model) openInPager() tea.Cmd {
	text, ext := m.responsePlainText()
	if text == "" {
		m.StatusMsg = "No response to show"
		return nil
	}
	path, err := writeTemp("brui-response-*"+ext, text)
	if err != nil {
		m.StatusMsg = "Cannot create a temporary file: " + err.Error()
		return nil
	}
	argv := commandFromEnv("less", "PAGER")
	return execCommand(argv, path, func(err error) tea.Msg { return pagerDoneMsg{path: path, err: err} })
}

func (m *Model) applyPagerDone(msg pagerDoneMsg) {
	os.Remove(msg.path)
	if msg.err != nil {
		m.StatusMsg = "Pager failed: " + msg.err.Error()
	}
}
