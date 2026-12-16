package ui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Jump mode (Ctrl+O): a one-key label is drawn over every part of the screen
// (environment, URL bar, Send, request and response tabs, open tabs, search
// box, visible requests); pressing it acts there. Any other key dismisses.

const jumpKeys = "1234qwertyuiopasdfghjklzxcvbnm567890"

type jumpTarget struct {
	key      string
	row, col int
	run      func(m *Model) tea.Cmd
}

func (m *Model) startEditingURL() {
	if m.SelectedRequest == nil {
		return
	}
	m.IsEditingContent = false
	m.IsEditingURL = true
	m.URLEditText = m.SelectedRequest.URL
	m.URLCursor = len(m.URLEditText)
	m.updateAutocomplete()
}

func (m Model) jumpTargets() []jumpTarget {
	l := m.layout()
	var out []jumpTarget
	next := 0
	add := func(row, col int, run func(m *Model) tea.Cmd) {
		if next >= len(jumpKeys) || row < 0 || row >= l.FooterRow || col < 0 || col >= m.Width {
			return
		}
		out = append(out, jumpTarget{key: string(jumpKeys[next]), row: row, col: col, run: run})
		next++
	}
	do := func(f func(m *Model)) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { f(m); return nil }
	}

	_, top := m.topBarLine(l)
	for _, r := range top {
		switch r.id {
		case "collection":
			add(l.TopRow, r.start, do(func(m *Model) { m.OpenCollectionPicker(false) }))
		case "env":
			add(l.TopRow, r.start, do(func(m *Model) { m.openEnvironmentModal() }))
		}
	}

	if m.SelectedRequest != nil {
		_, url := m.urlBar(l)
		for _, r := range url {
			switch r.id {
			case "method":
				add(l.URLRow, r.start, do(func(m *Model) { m.cycleMethod() }))
			case "url":
				add(l.URLRow, r.start, do(func(m *Model) { m.startEditingURL() }))
			case "send":
				add(l.URLRow, r.start, func(m *Model) tea.Cmd { return m.sendCurrentRequest() })
			}
		}
		_, req := m.reqTabsLine(l)
		for _, r := range req {
			id := r.id
			switch id {
			case "curl-export":
				add(l.ReqTabsRow, r.start, do(func(m *Model) { m.openCurlExportModal() }))
			case "curl-import":
				add(l.ReqTabsRow, r.start, do(func(m *Model) { m.openCurlImportModal() }))
			default:
				add(l.ReqTabsRow, r.start, do(func(m *Model) {
					m.IsEditingURL = false
					m.ActiveTab = id
					m.ReqScroll = 0
				}))
			}
		}
	}

	_, resp := m.respTabsLine(l)
	for _, r := range resp {
		id := r.id
		add(l.RespTabsRow, r.start, do(func(m *Model) { m.setRespTab(id) }))
	}

	g := m.computeTabBarGeom(l.CW)
	for _, th := range g.tabs {
		idx := th.tabIdx
		add(l.TabRow, l.CX+th.start, do(func(m *Model) { m.switchToTab(idx) }))
	}

	_, side := m.sideTabsLine()
	for _, r := range side {
		if (r.id == "history") != (m.SideMode == "history") {
			add(l.SideTabsRow, r.start, do(func(m *Model) { m.toggleSideMode() }))
		}
	}
	if m.SideMode == "history" {
		n := len(m.historyEntries())
		for r := 0; r < l.TreeH && m.HistOffset+r < n; r++ {
			idx := m.HistOffset + r
			add(l.TreeTop+r, 0, do(func(m *Model) { m.openHistoryEntry(idx) }))
		}
		return out
	}

	add(l.SideSearchRow, 1, do(func(m *Model) { m.openSearch() }))

	offset := m.sidebarViewOffset()
	for r := 0; r < l.TreeH && next < len(jumpKeys); r++ {
		idx := offset + r
		if idx >= len(m.VisibleItems) {
			break
		}
		add(l.TreeTop+r, 0, do(func(m *Model) {
			m.SelectedIdx = idx
			it := m.VisibleItems[idx]
			if it.Type == "folder" {
				m.ExpandedFolders[it.Folder.ID] = !m.ExpandedFolders[it.Folder.ID]
				m.rebuildTree()
				return
			}
			m.openRequestTab(it.Request)
			m.syncSidebarOffset()
		}))
	}
	return out
}

func (m *Model) handleJumpKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.Jump = false
	key := msg.String()
	for _, t := range m.jumpTargets() {
		if t.key == key {
			return *m, t.run(m)
		}
	}
	return *m, nil
}

// overlayJump draws the labels over the screen and the banner in the footer.
func (m Model) overlayJump(screen string) string {
	t := m.Theme
	label := lipgloss.NewStyle().Foreground(lipgloss.Color(t.ModalBg)).Background(lipgloss.Color(t.Patch)).Bold(true)
	for _, jt := range m.jumpTargets() {
		box := label.Render(" " + jt.key + " ")
		col := min(jt.col, m.Width-ansi.StringWidth(" "+jt.key+" "))
		screen = overlayAt(screen, box, jt.row, max(col, 0), m.Width)
	}
	lines := strings.Split(screen, "\n")
	if n := len(lines); n > 0 {
		msg := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Patch)).Bold(true).Render("Press a key to jump") +
			lipgloss.NewStyle().Foreground(lipgloss.Color(t.Subtext)).Render("   ·   Esc to dismiss")
		pad := max((m.Width-ansi.StringWidth(msg))/2, 0)
		lines[n-1] = padAndPaint(strings.Repeat(" ", pad)+msg, m.Width, t.Fg, t.ModalBg)
	}
	return strings.Join(lines, "\n")
}
