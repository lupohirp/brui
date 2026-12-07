package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Keyboard shortcuts help modal ([?] or [F1], or clicking [?] Help in the
// bottom status bar). Displays every keybinding grouped by context, adapting
// between a two-column and single-column scrollable layout.

const helpStatusButtonLabel = "[?] Help"

type helpEntry struct {
	Key  string
	Desc string
}

type helpSection struct {
	Title   string
	Entries []helpEntry
}

var helpLeftSections = []helpSection{
	{
		Title: "EXPLORER & NAVIGATION",
		Entries: []helpEntry{
			{"↑/↓, k/j", "Move selection up / down"},
			{"→, l", "Expand or enter open folder"},
			{"←, h", "Collapse or jump to parent"},
			{"Enter", "Toggle folder / open tab / send"},
			{"/, Ctrl+F", "Search (name, folder, URL)"},
			{"C", "Open / switch collection"},
			{"N, Ctrl+N", "Create new request"},
		},
	},
	{
		Title: "REQUEST & RESPONSE",
		Entries: []helpEntry{
			{"Space, ^R, F5", "Send selected request"},
			{"Esc", "Cancel in-flight request"},
			{"1 – 5", "Request tabs (Headers..Docs)"},
			{"Tab", "Response tabs (Body..Cookies)"},
			{"[ / ], ^PgUp/Dn", "Previous / next open request tab"},
			{"Ctrl+W / Shift+W", "Close active / other request tabs"},
			{"PgUp, Ctrl+U", "Scroll response up"},
			{"PgDn, Ctrl+D", "Scroll response down"},
			{"Ctrl+L", "Clear Console / delete Cookies"},
			{"O", "Fetch or refresh OAuth2 token"},
		},
	},
	{
		Title: "SEARCH (/) & DIALOGS",
		Entries: []helpEntry{
			{"Ctrl+P / Ctrl+N", "Previous / next search result"},
			{"Ctrl+W / Ctrl+U", "Delete word / clear search"},
			{"Tab / Shift+Tab", "Next / prev field (New Req)"},
			{"Ctrl+Y", "Copy OAuth2 login URL"},
			{"Ctrl+O", "Reopen browser (OAuth2)"},
		},
	},
}

var helpRightSections = []helpSection{
	{
		Title: "EDITING",
		Entries: []helpEntry{
			{"U", "Edit URL ({{ for autocomplete)"},
			{"I", "Edit active request tab"},
			{"M", "Cycle method (GET..DELETE)"},
			{"S", "Save request to .bru file"},
			{"Y", "Export / copy request as cURL"},
			{"P", "Import / paste cURL as request"},
			{"Ctrl+S", "Save while editing URL / tab"},
			{"Ctrl+R, F5", "Send while editing URL / tab"},
			{"Tab", "Accept autocomplete / indent"},
			{"Home/End, ^A/^E", "Jump to start / end of line"},
		},
	},
	{
		Title: "ENVIRONMENT MANAGER (E)",
		Entries: []helpEntry{
			{"E", "Open Environment Manager"},
			{"Tab, ←/→", "Switch Envs / Variables pane"},
			{"Enter, Space", "Activate env / edit variable"},
			{"N", "New environment or variable"},
			{"D, Delete", "Delete selected variable"},
			{"X", "Toggle variable ↔ secret"},
			{"Ctrl+T", "Show / hide secret on edit"},
			{"S", "Save environment to disk"},
		},
	},
	{
		Title: "GENERAL & MOUSE",
		Entries: []helpEntry{
			{"T", "Cycle color theme"},
			{"?, F1", "Open / close shortcuts help"},
			{"q, Ctrl+C", "Quit brui"},
			{"Hover {{var}}", "Show variable value & source"},
			{"Click / Wheel", "Select, edit, scroll with mouse"},
		},
	},
}

// helpStatusButtonStartCol returns the 0-based screen column where the
// right-aligned [?] Help button begins on the status bar.
func (m Model) helpStatusButtonStartCol() int {
	// Button rendered as " [?] Help " (1 char padding on each side).
	btnW := ansi.StringWidth(helpStatusButtonLabel) + 2
	col := m.Width - btnW
	if col < 0 {
		return 0
	}
	return col
}

func (m *Model) openHelpModal() {
	m.IsHelpModalOpen = true
	m.HelpScroll = 0
}

func (m *Model) closeHelpModal() {
	m.IsHelpModalOpen = false
	m.HelpScroll = 0
}

func (m Model) helpModalLayout() (modalW, modalH int, twoCol bool) {
	modalW = m.Width - 6
	if modalW > 114 {
		modalW = 114
	}
	if modalW < 48 {
		modalW = m.Width - 2
	}
	if modalW < 24 {
		modalW = max(m.Width, 24)
	}
	innerW := modalW - 2
	twoCol = innerW >= 102

	totalRows := len(m.helpContentRows(innerW, twoCol))
	maxH := m.Height - 6
	if m.Height < 12 {
		maxH = m.Height - 2
	}
	if maxH < 8 {
		maxH = max(m.Height, 8)
	}
	// 2 border lines + title + separator + footer = 5 chrome lines.
	modalH = totalRows + 5
	if modalH > maxH {
		modalH = maxH
	}
	if modalH < 8 {
		modalH = 8
	}
	return modalW, modalH, twoCol
}

func (m Model) helpSectionLines(sections []helpSection, colW int) []string {
	t := m.Theme
	bg := lipgloss.Color(t.ModalBg)
	headStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bg).Bold(true)
	keyStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Patch)).Background(bg).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Fg)).Background(bg)

	keyW := 15
	if colW < 40 {
		keyW = 13
	}

	var lines []string
	for sIdx, sec := range sections {
		if sIdx > 0 {
			lines = append(lines, padAndPaint("", colW, t.Fg, t.ModalBg))
		}
		lines = append(lines, padAndPaint(" "+headStyle.Render(sec.Title), colW, t.Fg, t.ModalBg))
		for _, e := range sec.Entries {
			k := ansi.Truncate(e.Key, keyW, "…")
			if pad := keyW - ansi.StringWidth(k); pad > 0 {
				k += strings.Repeat(" ", pad)
			}
			descAvail := colW - keyW - 4
			desc := e.Desc
			if descAvail > 1 && ansi.StringWidth(desc) > descAvail {
				desc = ansi.Truncate(desc, descAvail, "…")
			}
			row := " " + keyStyle.Render(k) + "  " + descStyle.Render(desc)
			lines = append(lines, padAndPaint(row, colW, t.Fg, t.ModalBg))
		}
	}
	return lines
}

func (m Model) helpContentRows(innerW int, twoCol bool) []string {
	if !twoCol {
		all := make([]helpSection, 0, len(helpLeftSections)+len(helpRightSections))
		all = append(all, helpLeftSections[0], helpLeftSections[1], helpRightSections[0], helpRightSections[1], helpLeftSections[2], helpRightSections[2])
		return m.helpSectionLines(all, innerW)
	}

	leftW := (innerW - 1) / 2
	rightW := innerW - 1 - leftW
	left := m.helpSectionLines(helpLeftSections, leftW)
	right := m.helpSectionLines(helpRightSections, rightW)

	n := max(len(left), len(right))
	emptyLeft := padAndPaint("", leftW, m.Theme.Fg, m.Theme.ModalBg)
	emptyRight := padAndPaint("", rightW, m.Theme.Fg, m.Theme.ModalBg)
	sep := lipgloss.NewStyle().
		Background(lipgloss.Color(m.Theme.ModalBg)).
		Foreground(lipgloss.Color(m.Theme.Border)).
		Render("│")

	rows := make([]string, n)
	for i := 0; i < n; i++ {
		l := emptyLeft
		if i < len(left) {
			l = left[i]
		}
		r := emptyRight
		if i < len(right) {
			r = right[i]
		}
		rows[i] = l + sep + r
	}
	return rows
}

func (m Model) helpMaxScroll() int {
	modalW, modalH, twoCol := m.helpModalLayout()
	total := len(m.helpContentRows(modalW-2, twoCol))
	viewH := max(modalH-5, 1)
	if total > viewH {
		return total - viewH
	}
	return 0
}

func (m *Model) scrollHelp(delta int) {
	m.HelpScroll += delta
	if m.HelpScroll < 0 {
		m.HelpScroll = 0
	}
	if maxS := m.helpMaxScroll(); m.HelpScroll > maxS {
		m.HelpScroll = maxS
	}
}

func (m *Model) handleHelpModalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "?", "f1", "q", "enter":
		m.closeHelpModal()
	case "ctrl+c":
		return *m, tea.Quit
	case "up", "k":
		m.scrollHelp(-1)
	case "down", "j":
		m.scrollHelp(1)
	case "pgup", "ctrl+u":
		m.scrollHelp(-5)
	case "pgdown", "ctrl+d":
		m.scrollHelp(5)
	case "home", "g":
		m.HelpScroll = 0
	case "end", "G":
		m.HelpScroll = m.helpMaxScroll()
	}
	return *m, nil
}

func (m *Model) handleHelpModalMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button == tea.MouseButtonWheelUp {
		m.scrollHelp(-2)
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		m.scrollHelp(2)
		return *m, nil
	}
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		modalW, modalH, _ := m.helpModalLayout()
		startRow, startCol := modalOrigin(m.Width, m.Height, modalW, modalH)

		// Click outside the modal closes it.
		if msg.X < startCol || msg.X >= startCol+modalW || msg.Y < startRow || msg.Y >= startRow+modalH {
			m.closeHelpModal()
			return *m, nil
		}

		// Click on [Esc Close] in the top-right corner of the modal.
		relX := msg.X - startCol
		relY := msg.Y - startRow
		if relY <= 1 && relX >= modalW-14 {
			m.closeHelpModal()
			return *m, nil
		}
	}
	return *m, nil
}

func (m Model) renderHelpModal() string {
	modalW, modalH, twoCol := m.helpModalLayout()
	innerW := modalW - 2
	viewH := max(modalH-5, 1)
	t := m.Theme
	modalBg := lipgloss.Color(t.ModalBg)

	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Subtext)).Background(modalBg)
	closeStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Delete)).Background(modalBg).Bold(true)

	titleLeft := " " + accent.Render("KEYBOARD SHORTCUTS")
	closeBtn := closeStyle.Render("[Esc Close]")
	gap := innerW - ansi.StringWidth(titleLeft) - ansi.StringWidth(closeBtn) - 1
	if gap < 1 {
		gap = 1
	}
	row0 := padAndPaint(titleLeft+strings.Repeat(" ", gap)+closeBtn, innerW, t.Fg, t.ModalBg)
	row1 := padAndPaint(
		lipgloss.NewStyle().Foreground(lipgloss.Color(t.Border)).Background(modalBg).Render(strings.Repeat("─", innerW)),
		innerW, t.Fg, t.ModalBg,
	)

	allRows := m.helpContentRows(innerW, twoCol)
	offset := m.HelpScroll
	if maxS := max(len(allRows)-viewH, 0); offset > maxS {
		offset = maxS
	}
	if offset < 0 {
		offset = 0
	}

	var bodyRows []string
	for r := 0; r < viewH; r++ {
		idx := offset + r
		if idx < len(allRows) {
			bodyRows = append(bodyRows, allRows[idx])
		} else {
			bodyRows = append(bodyRows, padAndPaint("", innerW, t.Fg, t.ModalBg))
		}
	}

	var footLeft, footRight string
	if len(allRows) > viewH {
		footLeft = " " + subtext.Render("[↑/↓] Scroll   [PgUp/PgDn] Page   [?/Esc] Close")
		footRight = subtext.Render(fmt.Sprintf("%d–%d / %d ", offset+1, min(offset+viewH, len(allRows)), len(allRows)))
	} else {
		footLeft = " " + subtext.Render("[?/Esc] Close")
	}
	footGap := innerW - ansi.StringWidth(footLeft) - ansi.StringWidth(footRight)
	if footGap < 1 {
		footGap = 1
	}
	footer := padAndPaint(footLeft+strings.Repeat(" ", footGap)+footRight, innerW, t.Fg, t.ModalBg)

	lines := make([]string, 0, modalH-2)
	lines = append(lines, row0, row1)
	lines = append(lines, bodyRows...)
	lines = append(lines, footer)

	box := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(t.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return box.Render(strings.Join(lines, "\n"))
}
