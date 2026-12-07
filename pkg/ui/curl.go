package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

// cURL Import ([P]) and Export ([Y]) modals.

type curlExportState struct {
	ResolveVars bool
	Command     string
	Scroll      int
	Note        string
}

type curlImportState struct {
	Focus       int // 0: cURL command box, 1: Request name
	CurlText    string
	CurlCursor  int
	CurlScroll  int
	Name        string
	NameCursor  int
	NameTouched bool
	Parsed      *bru.BrunoRequest
	ParseErr    string
}

const (
	reqExportCurlBtnLabel = " [Y] cURL "
	reqImportCurlBtnLabel = " [P] Import "
)

// reqActionButtonRanges returns the column spans (relative to the request
// pane's inner area) of the [Y] cURL and [P] Import buttons drawn on the
// separator line (row reqTop+3). Returns empty spans if the pane is too narrow.
func reqActionButtonRanges(innerW int) (exportStart, exportEnd, importStart, importEnd int) {
	expW := ansi.StringWidth(reqExportCurlBtnLabel)
	impW := ansi.StringWidth(reqImportCurlBtnLabel)
	// Leave room for "── [I] Edit Content " (~20 cols) + "──" trailing border (2 cols).
	rightTotal := expW + 1 + impW + 2
	if innerW < 24+rightTotal {
		return -1, -1, -1, -1
	}
	importEnd = innerW - 2
	importStart = importEnd - impW
	exportEnd = importStart - 1
	exportStart = exportEnd - expW
	return exportStart, exportEnd, importStart, importEnd
}

func (m *Model) copyExportCurl(st *curlExportState) {
	if err := writeClipboard(st.Command); err != nil {
		st.Note = fmt.Sprintf("Clipboard error: %v", err)
		return
	}
	if st.ResolveVars {
		st.Note = "Copied to clipboard (resolved variables)"
	} else {
		st.Note = "Copied to clipboard (raw {{variables}})"
	}
}

func (m *Model) openCurlExportModal() {
	if m.SelectedRequest == nil {
		m.StatusMsg = "No request selected to export as cURL"
		return
	}
	m.commitPendingEdits()
	st := &curlExportState{ResolveVars: true}
	st.Command = m.buildExportCurl(st.ResolveVars)
	m.copyExportCurl(st)
	m.CurlExport = st
	m.StatusMsg = "Exported as cURL and copied to clipboard  [R] Toggle vars  [C] Copy  [Esc] Close"
}

func (m Model) buildExportCurl(resolveVars bool) string {
	if m.SelectedRequest == nil {
		return ""
	}
	opts := bru.ExportCurlOptions{ResolveVars: resolveVars}
	if resolveVars && m.OAuth != nil {
		if tok, cfg := m.OAuth.Cached(m.SelectedRequest, m.Coll); tok != nil {
			if cfg != nil && cfg.TokenSource == "id_token" && tok.IDToken != "" {
				opts.OAuthToken = tok.IDToken
			} else {
				opts.OAuthToken = tok.AccessToken
			}
		}
	}
	return bru.ExportCurl(m.SelectedRequest, m.Coll, opts)
}

func (m Model) curlModalLayout() (modalW, modalH int) {
	modalW = m.Width * 80 / 100
	if modalW < 60 {
		modalW = min(m.Width-2, 60)
	}
	if modalW > 106 {
		modalW = 106
	}
	if modalW < 30 {
		modalW = max(m.Width, 30)
	}

	modalH = m.Height * 72 / 100
	if modalH < 14 {
		modalH = min(m.Height-2, 14)
	}
	if modalH > 28 {
		modalH = 28
	}
	if modalH < 10 {
		modalH = max(m.Height, 10)
	}
	return modalW, modalH
}

func wrapPlainLines(text string, width int) []string {
	if width < 8 {
		width = 8
	}
	var out []string
	for _, raw := range strings.Split(text, "\n") {
		if raw == "" {
			out = append(out, "")
			continue
		}
		for ansi.StringWidth(raw) > width {
			part := ansi.Truncate(raw, width, "")
			if len(part) == 0 {
				break
			}
			out = append(out, part)
			raw = raw[len(part):]
		}
		out = append(out, raw)
	}
	return out
}

func (m *Model) handleCurlExportKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.CurlExport
	if st == nil {
		return *m, nil
	}
	switch msg.String() {
	case "esc", "q":
		m.CurlExport = nil
		m.StatusMsg = "Ready"
	case "r", "R", "tab":
		st.ResolveVars = !st.ResolveVars
		st.Command = m.buildExportCurl(st.ResolveVars)
		st.Scroll = 0
		m.copyExportCurl(st)
	case "c", "C", "y", "Y", "enter":
		m.copyExportCurl(st)
	case "up", "k":
		if st.Scroll > 0 {
			st.Scroll--
		}
	case "down", "j":
		st.Scroll++
	case "pgup", "ctrl+u":
		st.Scroll = max(st.Scroll-6, 0)
	case "pgdown", "ctrl+d":
		st.Scroll += 6
	}
	return *m, nil
}

func (m *Model) handleCurlExportMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	st := m.CurlExport
	if st == nil {
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelUp {
		if st.Scroll > 0 {
			st.Scroll--
		}
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		st.Scroll++
		return *m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return *m, nil
	}
	modalW, modalH := m.curlModalLayout()
	startRow, startCol := modalOrigin(m.Width, m.Height, modalW, modalH)
	if msg.X < startCol || msg.X >= startCol+modalW || msg.Y < startRow || msg.Y >= startRow+modalH {
		m.CurlExport = nil
		m.StatusMsg = "Ready"
		return *m, nil
	}
	relX := msg.X - startCol
	relY := msg.Y - startRow
	if relY <= 1 && relX >= modalW-14 {
		m.CurlExport = nil
		m.StatusMsg = "Ready"
		return *m, nil
	}
	// Mode / Copy row (relY == 2):
	// "  Resolved [R]    Raw {{vars}} [R]    [C] Copy   ..."
	if relY == 2 {
		switch {
		case relX < 18:
			if !st.ResolveVars {
				st.ResolveVars = true
				st.Command = m.buildExportCurl(true)
				st.Scroll = 0
			}
			m.copyExportCurl(st)
		case relX < 38:
			if st.ResolveVars {
				st.ResolveVars = false
				st.Command = m.buildExportCurl(false)
				st.Scroll = 0
			}
			m.copyExportCurl(st)
		default:
			m.copyExportCurl(st)
		}
		return *m, nil
	}
	return *m, nil
}

func (m Model) renderCurlExportModal() string {
	st := m.CurlExport
	modalW, modalH := m.curlModalLayout()
	innerW := modalW - 2
	innerH := modalH - 2
	modalBg := lipgloss.Color(m.Theme.ModalBg)
	surfaceBg := lipgloss.Color(m.Theme.Surface)

	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(modalBg)
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Success)).Background(modalBg).Bold(true)
	closeStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Delete)).Background(modalBg).Bold(true)

	titleLeft := " " + accent.Render("EXPORT AS CURL")
	closeBtn := closeStyle.Render("[Esc Close]")
	gap := max(innerW-ansi.StringWidth(titleLeft)-ansi.StringWidth(closeBtn)-1, 1)
	rowTitle := padAndPaint(titleLeft+strings.Repeat(" ", gap)+closeBtn, innerW, m.Theme.Fg, m.Theme.ModalBg)

	modePill := func(label string, active bool) string {
		if active {
			return lipgloss.NewStyle().
				Foreground(lipgloss.Color(m.Theme.SelectionFg)).
				Background(lipgloss.Color(m.Theme.Selection)).
				Bold(true).
				Render(" " + label + " ")
		}
		return lipgloss.NewStyle().
			Foreground(lipgloss.Color(m.Theme.Subtext)).
			Background(modalBg).
			Render(" " + label + " ")
	}
	copyPill := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#11111b")).
		Background(lipgloss.Color(m.Theme.Accent)).
		Bold(true).
		Render(" [C] Copy ")
	rowMode := padAndPaint(
		" "+modePill("Resolved [R]", st.ResolveVars)+"  "+modePill("Raw {{vars}} [R]", !st.ResolveVars)+"  "+copyPill+"  "+okStyle.Render(st.Note),
		innerW, m.Theme.Fg, m.Theme.ModalBg,
	)

	sep := padAndPaint(
		lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Background(modalBg).Render(strings.Repeat("─", innerW)),
		innerW, m.Theme.Border, m.Theme.ModalBg,
	)

	// Code area: innerH - 4 (title, mode, sep, footer)
	codeH := max(innerH-4, 3)
	codeW := max(innerW-4, 10)
	wrapped := wrapPlainLines(st.Command, codeW)

	maxScroll := max(len(wrapped)-codeH, 0)
	scroll := st.Scroll
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}

	var rows []string
	rows = append(rows, rowTitle, rowMode, sep)
	for r := 0; r < codeH; r++ {
		idx := scroll + r
		text := ""
		if idx < len(wrapped) {
			text = wrapped[idx]
		}
		codeLine := lipgloss.NewStyle().
			Width(codeW + 2).
			MaxWidth(codeW + 2).
			Background(surfaceBg).
			Foreground(lipgloss.Color(m.Theme.Fg)).
			Render(" " + text)
		rows = append(rows, padAndPaint(" "+codeLine+" ", innerW, m.Theme.Fg, m.Theme.ModalBg))
	}

	footer := padAndPaint(
		subtext.Render(" [C / Enter] Copy   [R / Tab] Toggle Resolved/Raw   [↑/↓] Scroll   [Esc] Close"),
		innerW, m.Theme.Subtext, m.Theme.ModalBg,
	)
	rows = append(rows, footer)

	boxStyle := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return boxStyle.Render(strings.Join(rows, "\n"))
}

// --- Import from cURL Modal ---

func (m *Model) openCurlImportModal() {
	if m.Coll == nil || m.Coll.Path == "" {
		m.StatusMsg = "Open a collection first [C] before importing a cURL command"
		return
	}
	m.commitPendingEdits()
	m.CurlImport = &curlImportState{Focus: 0}
	m.StatusMsg = "Import cURL: paste with Ctrl+Shift+V / Ctrl+V  [Enter] Import  [Tab] Name  [Esc] Cancel"
}

func (st *curlImportState) reparse() {
	trimmed := strings.TrimSpace(st.CurlText)
	if trimmed == "" {
		st.Parsed = nil
		st.ParseErr = ""
		if !st.NameTouched {
			st.Name = ""
			st.NameCursor = 0
		}
		return
	}
	req, err := bru.ParseCurl(trimmed)
	if err != nil {
		st.Parsed = nil
		st.ParseErr = err.Error()
		return
	}
	st.Parsed = req
	st.ParseErr = ""
	if !st.NameTouched {
		st.Name = req.Name
		st.NameCursor = len(st.Name)
	}
}

func (st *curlImportState) insertCurlText(s string) {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	st.CurlText = st.CurlText[:st.CurlCursor] + s + st.CurlText[st.CurlCursor:]
	st.CurlCursor += len(s)
	st.reparse()
}

func (m *Model) handleCurlImportKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.CurlImport
	if st == nil {
		return *m, nil
	}

	// Bracketed paste (Ctrl+Shift+V / Cmd+V): insert verbatim without submitting.
	if msg.Paste {
		pasted := string(msg.Runes)
		if st.Focus == 0 {
			st.insertCurlText(pasted)
		} else {
			clean := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(pasted)
			st.Name = st.Name[:st.NameCursor] + clean + st.Name[st.NameCursor:]
			st.NameCursor += len(clean)
			st.NameTouched = true
		}
		return *m, nil
	}

	switch msg.Type {
	case tea.KeyEsc:
		m.CurlImport = nil
		m.StatusMsg = "Ready"
		return *m, nil

	case tea.KeyTab, tea.KeyShiftTab:
		st.Focus = (st.Focus + 1) % 2
		return *m, nil

	case tea.KeyCtrlV:
		clip, err := readClipboard()
		if err != nil {
			st.ParseErr = err.Error()
			return *m, nil
		}
		if st.Focus == 0 {
			st.insertCurlText(clip)
		} else {
			clean := strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ").Replace(clip)
			st.Name = st.Name[:st.NameCursor] + clean + st.Name[st.NameCursor:]
			st.NameCursor += len(clean)
			st.NameTouched = true
		}
		return *m, nil

	case tea.KeyCtrlU:
		if st.Focus == 0 {
			st.CurlText = ""
			st.CurlCursor = 0
			st.CurlScroll = 0
			st.reparse()
		} else {
			st.Name = ""
			st.NameCursor = 0
			st.NameTouched = true
		}
		return *m, nil

	case tea.KeyCtrlS, tea.KeyEnter:
		if m.importParsedCurl() {
			m.CurlImport = nil
		}
		return *m, nil

	case tea.KeyCtrlJ:
		if st.Focus == 0 {
			st.insertCurlText("\n")
		}
		return *m, nil

	case tea.KeyBackspace:
		if st.Focus == 0 {
			if st.CurlCursor > 0 && len(st.CurlText) > 0 {
				st.CurlText, st.CurlCursor = deleteBefore(st.CurlText, st.CurlCursor)
				st.reparse()
			}
		} else {
			if st.NameCursor > 0 && len(st.Name) > 0 {
				st.Name, st.NameCursor = deleteBefore(st.Name, st.NameCursor)
				st.NameTouched = true
			}
		}
		return *m, nil

	case tea.KeyDelete:
		if st.Focus == 0 {
			if st.CurlCursor < len(st.CurlText) {
				st.CurlText = deleteAfter(st.CurlText, st.CurlCursor)
				st.reparse()
			}
		} else {
			if st.NameCursor < len(st.Name) {
				st.Name = deleteAfter(st.Name, st.NameCursor)
				st.NameTouched = true
			}
		}
		return *m, nil

	case tea.KeyLeft:
		if st.Focus == 0 {
			if st.CurlCursor > 0 {
				st.CurlCursor = prevBoundary(st.CurlText, st.CurlCursor)
			}
		} else {
			if st.NameCursor > 0 {
				st.NameCursor = prevBoundary(st.Name, st.NameCursor)
			}
		}
		return *m, nil

	case tea.KeyRight:
		if st.Focus == 0 {
			if st.CurlCursor < len(st.CurlText) {
				st.CurlCursor = nextBoundary(st.CurlText, st.CurlCursor)
			}
		} else {
			if st.NameCursor < len(st.Name) {
				st.NameCursor = nextBoundary(st.Name, st.NameCursor)
			}
		}
		return *m, nil

	case tea.KeyHome, tea.KeyCtrlA:
		if st.Focus == 0 {
			st.CurlCursor = 0
		} else {
			st.NameCursor = 0
		}
		return *m, nil

	case tea.KeyEnd, tea.KeyCtrlE:
		if st.Focus == 0 {
			st.CurlCursor = len(st.CurlText)
		} else {
			st.NameCursor = len(st.Name)
		}
		return *m, nil

	case tea.KeyRunes, tea.KeySpace:
		ch := string(msg.Runes)
		if msg.Type == tea.KeySpace {
			ch = " "
		}
		if st.Focus == 0 {
			st.insertCurlText(ch)
		} else {
			st.Name = st.Name[:st.NameCursor] + ch + st.Name[st.NameCursor:]
			st.NameCursor += len(ch)
			st.NameTouched = true
		}
		return *m, nil
	}

	return *m, nil
}

func (m *Model) handleCurlImportMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	st := m.CurlImport
	if st == nil {
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelUp {
		if st.CurlScroll > 0 {
			st.CurlScroll--
		}
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		st.CurlScroll++
		return *m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return *m, nil
	}
	modalW, modalH := m.curlModalLayout()
	startRow, startCol := modalOrigin(m.Width, m.Height, modalW, modalH)
	if msg.X < startCol || msg.X >= startCol+modalW || msg.Y < startRow || msg.Y >= startRow+modalH {
		m.CurlImport = nil
		m.StatusMsg = "Ready"
		return *m, nil
	}
	relX := msg.X - startCol
	relY := msg.Y - startRow
	if relY <= 1 && relX >= modalW-14 {
		m.CurlImport = nil
		m.StatusMsg = "Ready"
		return *m, nil
	}
	if relY == 3 {
		st.Focus = 1
	} else if relY >= 5 && relY < modalH-3 {
		st.Focus = 0
	}
	return *m, nil
}

func findFolderByPath(folders []*bru.BrunoFolder, dir string) *bru.BrunoFolder {
	for _, f := range folders {
		if f.Path == dir {
			return f
		}
		if sub := findFolderByPath(f.Folders, dir); sub != nil {
			return sub
		}
	}
	return nil
}

func (m *Model) importParsedCurl() bool {
	st := m.CurlImport
	if st == nil {
		return false
	}
	st.reparse()
	if st.Parsed == nil {
		if st.ParseErr == "" {
			st.ParseErr = "Paste a cURL command first (Ctrl+Shift+V or Ctrl+V)"
		}
		return false
	}

	req := st.Parsed.Clone()
	name := strings.TrimSpace(st.Name)
	if name == "" {
		name = req.Name
	}
	if name == "" {
		name = "Imported Request"
	}
	req.Name = name

	targetDir := m.Coll.Path
	var targetFolder *bru.BrunoFolder
	if m.SelectedIdx >= 0 && m.SelectedIdx < len(m.VisibleItems) {
		it := m.VisibleItems[m.SelectedIdx]
		if it.Type == "folder" && it.Folder != nil {
			targetFolder = it.Folder
			if targetFolder.Path != "" {
				targetDir = targetFolder.Path
			}
		} else if it.Type == "request" && it.Request != nil && it.Request.FilePath != "" {
			targetDir = filepath.Dir(it.Request.FilePath)
			targetFolder = findFolderByPath(m.Coll.Folders, targetDir)
		}
	}

	slug := strings.ToLower(strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		if r == ' ' {
			return '-'
		}
		return -1
	}, name))
	if slug == "" {
		slug = "imported-request"
	}

	filename := slug + ".bru"
	fullPath := filepath.Join(targetDir, filename)
	for counter := 1; ; counter++ {
		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			break
		}
		filename = fmt.Sprintf("%s-%d.bru", slug, counter)
		fullPath = filepath.Join(targetDir, filename)
	}

	relPath, err := filepath.Rel(m.Coll.Path, fullPath)
	if err != nil {
		relPath = filename
	}
	req.ID = relPath
	req.Filename = filename
	req.FilePath = fullPath
	req.RelativePath = relPath

	raw := bru.SerializeRequest(req)
	if err := os.WriteFile(fullPath, []byte(raw), 0o644); err != nil {
		st.ParseErr = fmt.Sprintf("Failed to write .bru file: %v", err)
		return false
	}

	if targetFolder != nil {
		targetFolder.Requests = append(targetFolder.Requests, req)
		m.ExpandedFolders[targetFolder.ID] = true
	} else {
		m.Coll.Requests = append(m.Coll.Requests, req)
	}

	m.rebuildTreeItems()
	for idx, item := range m.VisibleItems {
		if item.Type == "request" && item.Request != nil && item.Request.FilePath == fullPath {
			m.SelectedIdx = idx
			m.openRequestTab(item.Request)
			m.syncSidebarOffset()
			break
		}
	}

	m.StatusMsg = fmt.Sprintf("Imported cURL: %s %s [%s]", req.Method, req.Name, filename)
	return true
}

func (m Model) renderCurlImportModal() string {
	st := m.CurlImport
	modalW, modalH := m.curlModalLayout()
	innerW := modalW - 2
	innerH := modalH - 2
	modalBg := lipgloss.Color(m.Theme.ModalBg)
	surfaceBg := lipgloss.Color(m.Theme.Surface)

	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(modalBg)
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Success)).Background(modalBg).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Error)).Background(modalBg).Bold(true)
	closeStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Delete)).Background(modalBg).Bold(true)

	titleLeft := " " + accent.Render("IMPORT FROM CURL")
	closeBtn := closeStyle.Render("[Esc Close]")
	gap := max(innerW-ansi.StringWidth(titleLeft)-ansi.StringWidth(closeBtn)-1, 1)
	rowTitle := padAndPaint(titleLeft+strings.Repeat(" ", gap)+closeBtn, innerW, m.Theme.Fg, m.Theme.ModalBg)

	sep := padAndPaint(
		lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Background(modalBg).Render(strings.Repeat("─", innerW)),
		innerW, m.Theme.Border, m.Theme.ModalBg,
	)

	// Name field row
	nameLbl := subtext.Render(" Name:  ")
	if st.Focus == 1 {
		nameLbl = accent.Render(" Name:> ")
	}
	nameW := max(innerW-12, 10)
	nameDisp := st.Name
	if st.Focus == 1 {
		nb, nc, na := splitAtCursor(st.Name, st.NameCursor)
		cur := lipgloss.NewStyle().Foreground(lipgloss.Color("#11111b")).Background(lipgloss.Color(m.Theme.Accent)).Bold(true).Render(nc)
		nameDisp = nb + cur + na
	} else if nameDisp == "" {
		nameDisp = lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(surfaceBg).Render("(auto-detected from URL)")
	}
	nameBox := lipgloss.NewStyle().Width(nameW).MaxWidth(nameW).Background(surfaceBg).Foreground(lipgloss.Color(m.Theme.Fg)).Render(" " + nameDisp)
	rowName := padAndPaint(nameLbl+nameBox, innerW, m.Theme.Fg, m.Theme.ModalBg)

	curlLbl := subtext.Render(" cURL command (paste with Ctrl+Shift+V or Ctrl+V):")
	if st.Focus == 0 {
		curlLbl = accent.Render(" cURL command (paste with Ctrl+Shift+V or Ctrl+V):")
	}
	rowCurlHdr := padAndPaint(curlLbl, innerW, m.Theme.Fg, m.Theme.ModalBg)

	// Text area: innerH - 6 (title, sep, name, curlHdr, preview, footer)
	boxH := max(innerH-6, 3)
	codeW := max(innerW-4, 10)

	var textLines []string
	if st.CurlText == "" {
		if st.Focus == 0 {
			cur := lipgloss.NewStyle().Foreground(lipgloss.Color("#11111b")).Background(lipgloss.Color(m.Theme.Accent)).Bold(true).Render(" ")
			placeholder := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(surfaceBg).Render("curl -X POST 'https://api.example.com/...' -H 'Content-Type: application/json' -d '{}'")
			textLines = []string{cur + placeholder}
		} else {
			textLines = []string{lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(surfaceBg).Render("curl -X POST 'https://api.example.com/...'")}
		}
	} else {
		// Render with cursor if focused on cURL box.
		displayText := st.CurlText
		if st.Focus == 0 {
			b, c, a := splitAtCursor(st.CurlText, st.CurlCursor)
			cur := lipgloss.NewStyle().Foreground(lipgloss.Color("#11111b")).Background(lipgloss.Color(m.Theme.Accent)).Bold(true).Render(c)
			displayText = b + cur + a
		}
		textLines = wrapPlainLines(displayText, codeW)
	}

	maxScroll := max(len(textLines)-boxH, 0)
	scroll := st.CurlScroll
	if st.Focus == 0 && len(textLines) > boxH && scroll == 0 {
		scroll = maxScroll
	}
	if scroll > maxScroll {
		scroll = maxScroll
	}
	if scroll < 0 {
		scroll = 0
	}

	var rows []string
	rows = append(rows, rowTitle, sep, rowName, rowCurlHdr)
	for r := 0; r < boxH; r++ {
		idx := scroll + r
		line := ""
		if idx < len(textLines) {
			line = textLines[idx]
		}
		cell := lipgloss.NewStyle().
			Width(codeW + 2).
			MaxWidth(codeW + 2).
			Background(surfaceBg).
			Foreground(lipgloss.Color(m.Theme.Fg)).
			Render(" " + line)
		rows = append(rows, padAndPaint(" "+cell+" ", innerW, m.Theme.Fg, m.Theme.ModalBg))
	}

	// Live parse preview row
	var previewRow string
	switch {
	case st.ParseErr != "":
		previewRow = padAndPaint(" "+errStyle.Render("✗ "+st.ParseErr), innerW, m.Theme.Error, m.Theme.ModalBg)
	case st.Parsed != nil:
		summary := fmt.Sprintf("✓ %s %s", st.Parsed.Method, st.Parsed.URL)
		if n := len(st.Parsed.Headers); n > 0 {
			summary += fmt.Sprintf("  ·  %d headers", n)
		}
		if st.Parsed.AuthType != "" && st.Parsed.AuthType != "none" {
			summary += "  ·  auth:" + st.Parsed.AuthType
		}
		if st.Parsed.BodyType != "" && st.Parsed.BodyType != "none" {
			summary += "  ·  " + st.Parsed.BodyType
		}
		previewRow = padAndPaint(" "+okStyle.Render(summary), innerW, m.Theme.Success, m.Theme.ModalBg)
	default:
		previewRow = padAndPaint(" "+subtext.Render("Waiting for a cURL command..."), innerW, m.Theme.Subtext, m.Theme.ModalBg)
	}
	rows = append(rows, previewRow)

	footer := padAndPaint(
		subtext.Render(" [Enter / Ctrl+S] Import & Open   [Ctrl+V] Paste Clipboard   [Tab] Focus Name   [Ctrl+U] Clear   [Esc] Cancel"),
		innerW, m.Theme.Subtext, m.Theme.ModalBg,
	)
	rows = append(rows, footer)

	boxStyle := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return boxStyle.Render(strings.Join(rows, "\n"))
}
