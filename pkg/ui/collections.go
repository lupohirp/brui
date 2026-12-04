package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

// Collection Picker & Switcher modal ([C], clicking Collection [C] in the
// header, or automatically at startup via `brui --pick` / outside a collection).
// Supports picking from recent + Bruno-discovered collections, browsing folders
// on disk, or entering a path directly.

type dirEntryItem struct {
	Name        string
	Path        string
	IsParent    bool
	IsBrunoColl bool
}

type collectionPickerState struct {
	Mode          string // "list", "browse", "path"
	Items         []bru.KnownCollection
	SelectedIdx   int
	ListOffset    int
	BrowseDir     string
	BrowseEntries []dirEntryItem
	BrowseIdx     int
	BrowseOffset  int
	PathInput     string
	PathCursor    int
	ErrMsg        string
	QuitOnEsc     bool
}

// OpenCollectionPicker opens the collection selector modal. When quitOnEsc is
// true and no collection is loaded yet, pressing Esc or q exits brui.
func (m *Model) OpenCollectionPicker(quitOnEsc bool) {
	items := bru.MergeKnownCollections(m.RecentCollections, bru.DiscoverBrunoCollections())

	startDir := ""
	if m.Coll != nil && m.Coll.Path != "" {
		startDir = filepath.Dir(m.Coll.Path)
	}
	if startDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			startDir = home
		} else if wd, err := os.Getwd(); err == nil {
			startDir = wd
		}
	}

	selIdx := 0
	if m.Coll != nil && m.Coll.Path != "" {
		for i, it := range items {
			if it.Path == m.Coll.Path {
				selIdx = i
				break
			}
		}
	}

	mode := "list"
	if len(items) == 0 {
		mode = "browse"
	}

	st := &collectionPickerState{
		Mode:        mode,
		Items:       items,
		SelectedIdx: selIdx,
		BrowseDir:   startDir,
		QuitOnEsc:   quitOnEsc,
	}
	st.loadBrowseDir(startDir)
	m.CollectionPicker = st
	m.StatusMsg = "Select a Bruno collection  [Enter] Open  [Tab] Browse  [P] Path"
}

func (st *collectionPickerState) loadBrowseDir(dir string) {
	if dir == "" {
		return
	}
	clean := filepath.Clean(dir)
	entries, err := os.ReadDir(clean)
	if err != nil {
		st.ErrMsg = fmt.Sprintf("Cannot read %s: %v", clean, err)
		return
	}
	st.BrowseDir = clean
	st.ErrMsg = ""
	st.BrowseIdx = 0
	st.BrowseOffset = 0

	var items []dirEntryItem
	parent := filepath.Dir(clean)
	if parent != clean {
		items = append(items, dirEntryItem{
			Name:     "..",
			Path:     parent,
			IsParent: true,
		})
	}

	var dirs []dirEntryItem
	for _, e := range entries {
		if !e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		full := filepath.Join(clean, e.Name())
		dirs = append(dirs, dirEntryItem{
			Name:        e.Name(),
			Path:        full,
			IsBrunoColl: bru.HasCollectionMarker(full),
		})
	}
	// Put detected Bruno collections first, then alphabetical.
	sort.Slice(dirs, func(i, j int) bool {
		if dirs[i].IsBrunoColl != dirs[j].IsBrunoColl {
			return dirs[i].IsBrunoColl
		}
		return strings.ToLower(dirs[i].Name) < strings.ToLower(dirs[j].Name)
	})
	st.BrowseEntries = append(items, dirs...)
}

func expandHomePath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}

func shortenHomePath(p string) string {
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		if p == home {
			return "~"
		}
		if strings.HasPrefix(p, home+string(filepath.Separator)) {
			return "~" + p[len(home):]
		}
	}
	return p
}

func (m *Model) openCollectionAt(rawPath string) bool {
	st := m.CollectionPicker
	p := expandHomePath(rawPath)
	if p == "" {
		if st != nil {
			st.ErrMsg = "Enter a directory path"
		}
		return false
	}
	absPath, err := filepath.Abs(p)
	if err != nil {
		if st != nil {
			st.ErrMsg = fmt.Sprintf("Invalid path: %v", err)
		}
		return false
	}
	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		if st != nil {
			st.ErrMsg = fmt.Sprintf("Not a directory: %s", absPath)
		}
		return false
	}

	coll, err := bru.LoadCollection(absPath)
	if err != nil {
		if st != nil {
			st.ErrMsg = fmt.Sprintf("Failed to load collection: %v", err)
		}
		return false
	}
	if m.Coll != nil && m.Coll.Secrets != nil {
		coll.Secrets = m.Coll.Secrets
	} else {
		coll.Secrets = bru.DefaultSecretStore()
	}

	m.applyLoadedCollection(coll)
	m.recordRecentCollection(absPath)
	m.CollectionPicker = nil
	m.StatusMsg = fmt.Sprintf("Opened collection: %s", coll.Name)
	return true
}

func (m *Model) applyLoadedCollection(coll *bru.BrunoCollection) {
	m.commitPendingEdits()
	if m.IsSending {
		m.cancelCurrentRequest()
	}

	m.Coll = coll
	m.SelectedIdx = 0
	m.SidebarOffset = 0
	m.Search = nil
	m.ExpandedFolders = make(map[string]bool)
	m.ModifiedRequests = make(map[string]bool)
	m.OpenTabs = nil
	m.ActiveTabIdx = -1
	m.TabScroll = 0
	m.SelectedRequest = nil
	m.ActiveTab = "headers"
	m.ActiveRespTab = "body"
	m.LastResponse = nil
	m.ScriptLogs = nil
	m.ReqScroll = 0
	m.RespScroll = 0
	m.IsEditingURL = false
	m.IsEditingContent = false
	m.ACCandidates = nil
	m.ACSelectedIdx = 0
	m.Hover = nil

	var markExpanded func(f *bru.BrunoFolder)
	markExpanded = func(f *bru.BrunoFolder) {
		m.ExpandedFolders[f.ID] = true
		for _, sub := range f.Folders {
			markExpanded(sub)
		}
	}
	for _, f := range coll.Folders {
		markExpanded(f)
	}

	m.rebuildTreeItems()
	for i, it := range m.VisibleItems {
		if it.Type == "request" {
			m.SelectedIdx = i
			m.openRequestTab(it.Request)
			break
		}
	}
	m.syncSidebarOffset()
}

func (m *Model) recordRecentCollection(absPath string) {
	clean := filepath.Clean(absPath)
	next := make([]string, 0, len(m.RecentCollections)+1)
	next = append(next, clean)
	for _, p := range m.RecentCollections {
		if filepath.Clean(p) == clean {
			continue
		}
		next = append(next, p)
	}
	m.RecentCollections = next
	if m.OnCollectionOpen != nil {
		_ = m.OnCollectionOpen(clean)
	}
}

func (m Model) collectionPickerLayout() (modalW, modalH int) {
	modalW = m.Width * 76 / 100
	if modalW < 58 {
		modalW = min(m.Width-2, 58)
	}
	if modalW > 96 {
		modalW = 96
	}
	if modalW < 30 {
		modalW = max(m.Width, 30)
	}

	modalH = m.Height * 70 / 100
	if modalH < 14 {
		modalH = min(m.Height-2, 14)
	}
	if modalH > 26 {
		modalH = 26
	}
	if modalH < 10 {
		modalH = max(m.Height, 10)
	}
	return modalW, modalH
}

func (m Model) collectionPickerListCapacity() int {
	_, modalH := m.collectionPickerLayout()
	// 2 border + title + modeTabs + sep + footer + optional subheader = 7 chrome rows
	cap := modalH - 7
	if cap < 3 {
		cap = 3
	}
	return cap
}

func (m *Model) handleCollectionPickerKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	st := m.CollectionPicker
	if st == nil {
		return *m, nil
	}

	canClose := !st.QuitOnEsc || (m.Coll != nil && m.Coll.Path != "")

	if st.Mode == "path" {
		switch msg.Type {
		case tea.KeyCtrlC:
			return *m, tea.Quit
		case tea.KeyEsc:
			st.ErrMsg = ""
			if len(st.Items) > 0 {
				st.Mode = "list"
			} else {
				st.Mode = "browse"
			}
			return *m, nil
		case tea.KeyTab:
			st.ErrMsg = ""
			st.Mode = "list"
			return *m, nil
		case tea.KeyEnter:
			m.openCollectionAt(st.PathInput)
			return *m, nil
		case tea.KeyBackspace:
			if st.PathCursor > 0 && len(st.PathInput) > 0 {
				st.PathInput, st.PathCursor = deleteBefore(st.PathInput, st.PathCursor)
				st.ErrMsg = ""
			}
			return *m, nil
		case tea.KeyDelete:
			if st.PathCursor < len(st.PathInput) {
				st.PathInput = deleteAfter(st.PathInput, st.PathCursor)
				st.ErrMsg = ""
			}
			return *m, nil
		case tea.KeyLeft:
			if st.PathCursor > 0 {
				st.PathCursor = prevBoundary(st.PathInput, st.PathCursor)
			}
			return *m, nil
		case tea.KeyRight:
			if st.PathCursor < len(st.PathInput) {
				st.PathCursor = nextBoundary(st.PathInput, st.PathCursor)
			}
			return *m, nil
		case tea.KeyHome, tea.KeyCtrlA:
			st.PathCursor = 0
			return *m, nil
		case tea.KeyEnd, tea.KeyCtrlE:
			st.PathCursor = len(st.PathInput)
			return *m, nil
		case tea.KeyRunes, tea.KeySpace:
			ch := string(msg.Runes)
			if msg.Type == tea.KeySpace {
				ch = " "
			}
			ch = strings.NewReplacer("\n", "", "\r", "").Replace(ch)
			st.PathInput = st.PathInput[:st.PathCursor] + ch + st.PathInput[st.PathCursor:]
			st.PathCursor += len(ch)
			st.ErrMsg = ""
			return *m, nil
		}
		return *m, nil
	}

	switch msg.String() {
	case "ctrl+c":
		return *m, tea.Quit

	case "esc", "q":
		if !canClose {
			return *m, tea.Quit
		}
		m.CollectionPicker = nil
		m.StatusMsg = "Ready"
		return *m, nil

	case "tab":
		st.ErrMsg = ""
		if st.Mode == "list" {
			st.Mode = "browse"
		} else {
			st.Mode = "list"
		}
		return *m, nil

	case "b", "B":
		st.ErrMsg = ""
		st.Mode = "browse"
		return *m, nil

	case "p", "P":
		st.ErrMsg = ""
		st.Mode = "path"
		if st.PathInput == "" && st.BrowseDir != "" {
			st.PathInput = shortenHomePath(st.BrowseDir)
			st.PathCursor = len(st.PathInput)
		}
		return *m, nil
	}

	cap := m.collectionPickerListCapacity()

	if st.Mode == "list" {
		switch msg.String() {
		case "up", "k":
			if st.SelectedIdx > 0 {
				st.SelectedIdx--
				if st.SelectedIdx < st.ListOffset {
					st.ListOffset = st.SelectedIdx
				}
			}
		case "down", "j":
			if st.SelectedIdx < len(st.Items)-1 {
				st.SelectedIdx++
				if st.SelectedIdx >= st.ListOffset+cap {
					st.ListOffset = st.SelectedIdx - cap + 1
				}
			}
		case "enter", " ":
			if st.SelectedIdx >= 0 && st.SelectedIdx < len(st.Items) {
				m.openCollectionAt(st.Items[st.SelectedIdx].Path)
			}
		}
		return *m, nil
	}

	// Browse mode
	switch msg.String() {
	case "up", "k":
		if st.BrowseIdx > 0 {
			st.BrowseIdx--
			if st.BrowseIdx < st.BrowseOffset {
				st.BrowseOffset = st.BrowseIdx
			}
		}
	case "down", "j":
		if st.BrowseIdx < len(st.BrowseEntries)-1 {
			st.BrowseIdx++
			if st.BrowseIdx >= st.BrowseOffset+cap {
				st.BrowseOffset = st.BrowseIdx - cap + 1
			}
		}
	case "left", "h", "backspace":
		parent := filepath.Dir(st.BrowseDir)
		if parent != st.BrowseDir {
			st.loadBrowseDir(parent)
		}
	case "right", "l":
		if st.BrowseIdx >= 0 && st.BrowseIdx < len(st.BrowseEntries) {
			st.loadBrowseDir(st.BrowseEntries[st.BrowseIdx].Path)
		}
	case "enter":
		if st.BrowseIdx >= 0 && st.BrowseIdx < len(st.BrowseEntries) {
			ent := st.BrowseEntries[st.BrowseIdx]
			if ent.IsBrunoColl && !ent.IsParent {
				m.openCollectionAt(ent.Path)
			} else {
				st.loadBrowseDir(ent.Path)
			}
		}
	case " ", "o", "O":
		target := st.BrowseDir
		if st.BrowseIdx >= 0 && st.BrowseIdx < len(st.BrowseEntries) && !st.BrowseEntries[st.BrowseIdx].IsParent {
			target = st.BrowseEntries[st.BrowseIdx].Path
		}
		m.openCollectionAt(target)
	}
	return *m, nil
}

func (m *Model) handleCollectionPickerMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	st := m.CollectionPicker
	if st == nil {
		return *m, nil
	}

	modalW, modalH := m.collectionPickerLayout()
	startRow, startCol := modalOrigin(m.Width, m.Height, modalW, modalH)
	cap := m.collectionPickerListCapacity()

	if msg.Button == tea.MouseButtonWheelUp {
		if st.Mode == "list" && st.SelectedIdx > 0 {
			st.SelectedIdx--
			if st.SelectedIdx < st.ListOffset {
				st.ListOffset = st.SelectedIdx
			}
		} else if st.Mode == "browse" && st.BrowseIdx > 0 {
			st.BrowseIdx--
			if st.BrowseIdx < st.BrowseOffset {
				st.BrowseOffset = st.BrowseIdx
			}
		}
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		if st.Mode == "list" && st.SelectedIdx < len(st.Items)-1 {
			st.SelectedIdx++
			if st.SelectedIdx >= st.ListOffset+cap {
				st.ListOffset = st.SelectedIdx - cap + 1
			}
		} else if st.Mode == "browse" && st.BrowseIdx < len(st.BrowseEntries)-1 {
			st.BrowseIdx++
			if st.BrowseIdx >= st.BrowseOffset+cap {
				st.BrowseOffset = st.BrowseIdx - cap + 1
			}
		}
		return *m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return *m, nil
	}

	canClose := !st.QuitOnEsc || (m.Coll != nil && m.Coll.Path != "")

	// Click outside modal closes if allowed.
	if msg.X < startCol || msg.X >= startCol+modalW || msg.Y < startRow || msg.Y >= startRow+modalH {
		if canClose {
			m.CollectionPicker = nil
			m.StatusMsg = "Ready"
		}
		return *m, nil
	}

	relX := msg.X - startCol
	relY := msg.Y - startRow

	// Top title row: [Esc Close] / [q Quit] button on right.
	if relY <= 1 && relX >= modalW-14 {
		if !canClose {
			return *m, tea.Quit
		}
		m.CollectionPicker = nil
		m.StatusMsg = "Ready"
		return *m, nil
	}

	// Row 2: mode tabs (" [ Collections ]  [ Browse Folders ]  [ Enter Path ] ")
	if relY == 2 {
		st.ErrMsg = ""
		if relX < 19 {
			st.Mode = "list"
		} else if relX < 39 {
			st.Mode = "browse"
		} else {
			st.Mode = "path"
			if st.PathInput == "" && st.BrowseDir != "" {
				st.PathInput = shortenHomePath(st.BrowseDir)
				st.PathCursor = len(st.PathInput)
			}
		}
		return *m, nil
	}

	// List / Browse rows start at relY == 5 (border=0, title=1, tabs=2, sep=3, subheader=4, rows=5..)
	if relY >= 5 && relY < modalH-2 {
		row := relY - 5
		if st.Mode == "list" {
			idx := st.ListOffset + row
			if idx >= 0 && idx < len(st.Items) {
				st.SelectedIdx = idx
				m.openCollectionAt(st.Items[idx].Path)
			}
		} else if st.Mode == "browse" {
			idx := st.BrowseOffset + row
			if idx >= 0 && idx < len(st.BrowseEntries) {
				st.BrowseIdx = idx
				ent := st.BrowseEntries[idx]
				if ent.IsBrunoColl && !ent.IsParent {
					m.openCollectionAt(ent.Path)
				} else {
					st.loadBrowseDir(ent.Path)
				}
			}
		}
		return *m, nil
	}

	return *m, nil
}

func (m Model) renderCollectionPickerModal() string {
	st := m.CollectionPicker
	modalW, modalH := m.collectionPickerLayout()
	innerW := modalW - 2
	innerH := modalH - 2
	modalBg := lipgloss.Color(m.Theme.ModalBg)
	surfaceBg := lipgloss.Color(m.Theme.Surface)

	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(modalBg)
	okStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Success)).Background(modalBg).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Error)).Background(modalBg).Bold(true)
	closeStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Delete)).Background(modalBg).Bold(true)

	canClose := !st.QuitOnEsc || (m.Coll != nil && m.Coll.Path != "")
	closeLabel := "[Esc Close]"
	if !canClose {
		closeLabel = "[Esc Quit]"
	}
	titleLeft := " " + accent.Render("OPEN BRUNO COLLECTION")
	closeBtn := closeStyle.Render(closeLabel)
	gap := max(innerW-ansi.StringWidth(titleLeft)-ansi.StringWidth(closeBtn)-1, 1)
	rowTitle := padAndPaint(titleLeft+strings.Repeat(" ", gap)+closeBtn, innerW, m.Theme.Fg, m.Theme.ModalBg)

	renderTab := func(label string, active bool) string {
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
	tabRow := padAndPaint(
		" "+renderTab("Collections", st.Mode == "list")+
			"  "+renderTab("Browse [B]", st.Mode == "browse")+
			"  "+renderTab("Path [P]", st.Mode == "path"),
		innerW, m.Theme.Fg, m.Theme.ModalBg,
	)

	sep := padAndPaint(
		lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Background(modalBg).Render(strings.Repeat("─", innerW)),
		innerW, m.Theme.Border, m.Theme.ModalBg,
	)

	// Content rows: innerH - 4 (title, tabs, sep, footer)
	contentH := max(innerH-4, 3)
	var bodyRows []string

	switch st.Mode {
	case "list":
		subHdr := fmt.Sprintf(" Recent & Bruno Collections (%d):", len(st.Items))
		if st.ErrMsg != "" {
			bodyRows = append(bodyRows, padAndPaint(" "+errStyle.Render(st.ErrMsg), innerW, m.Theme.Error, m.Theme.ModalBg))
		} else {
			bodyRows = append(bodyRows, padAndPaint(subtext.Render(subHdr), innerW, m.Theme.Subtext, m.Theme.ModalBg))
		}
		listCap := max(contentH-1, 1)
		if len(st.Items) == 0 {
			bodyRows = append(bodyRows, padAndPaint(subtext.Render("  No saved collections yet. Press [B] to browse folders or [P] to enter a path."), innerW, m.Theme.Subtext, m.Theme.ModalBg))
		} else {
			for r := 0; r < listCap; r++ {
				idx := st.ListOffset + r
				if idx >= len(st.Items) {
					break
				}
				it := st.Items[idx]
				isSel := idx == st.SelectedIdx
				isCur := m.Coll != nil && m.Coll.Path == it.Path

				shortPath := shortenHomePath(it.Path)
				badge := "[" + it.Source + "]"
				if isCur {
					badge = "[current]"
				}

				if isSel {
					selBg := lipgloss.Color(m.Theme.Selection)
					selFg := lipgloss.Color(m.Theme.SelectionFg)
					nameSt := lipgloss.NewStyle().Foreground(selFg).Background(selBg).Bold(true)
					tagSt := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(selBg).Bold(true)
					pathSt := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(selBg)
					line := " ▸ " + nameSt.Render(it.Name) + " " + tagSt.Render(badge) + "  " + pathSt.Render(shortPath)
					bodyRows = append(bodyRows, padAndPaint(line, innerW, m.Theme.SelectionFg, m.Theme.Selection))
				} else {
					nameSt := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Fg)).Background(modalBg).Bold(true)
					tagStyle := subtext
					if isCur {
						tagStyle = okStyle
					}
					line := "   " + nameSt.Render(it.Name) + " " + tagStyle.Render(badge) + "  " + subtext.Render(shortPath)
					bodyRows = append(bodyRows, padAndPaint(line, innerW, m.Theme.Fg, m.Theme.ModalBg))
				}
			}
		}

	case "browse":
		dirLabel := " Folder: " + shortenHomePath(st.BrowseDir)
		if st.ErrMsg != "" {
			bodyRows = append(bodyRows, padAndPaint(" "+errStyle.Render(st.ErrMsg), innerW, m.Theme.Error, m.Theme.ModalBg))
		} else {
			bodyRows = append(bodyRows, padAndPaint(accent.Render(dirLabel), innerW, m.Theme.Accent, m.Theme.ModalBg))
		}
		listCap := max(contentH-1, 1)
		for r := 0; r < listCap; r++ {
			idx := st.BrowseOffset + r
			if idx >= len(st.BrowseEntries) {
				break
			}
			ent := st.BrowseEntries[idx]
			isSel := idx == st.BrowseIdx
			icon := "> "
			if ent.IsParent {
				icon = "← "
			} else if ent.IsBrunoColl {
				icon = "◆ "
			}

			if isSel {
				selBg := lipgloss.Color(m.Theme.Selection)
				selFg := lipgloss.Color(m.Theme.SelectionFg)
				nameSt := lipgloss.NewStyle().Foreground(selFg).Background(selBg).Bold(true)
				tag := ""
				if ent.IsBrunoColl {
					tag = " " + lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Success)).Background(selBg).Bold(true).Render("[Bruno]")
				}
				line := " ▸ " + icon + nameSt.Render(ent.Name) + tag
				bodyRows = append(bodyRows, padAndPaint(line, innerW, m.Theme.SelectionFg, m.Theme.Selection))
			} else {
				tag := ""
				if ent.IsBrunoColl {
					tag = " " + okStyle.Render("[Bruno]")
				}
				line := "   " + icon + ent.Name + tag
				bodyRows = append(bodyRows, padAndPaint(line, innerW, m.Theme.Fg, m.Theme.ModalBg))
			}
		}

	case "path":
		bodyRows = append(bodyRows, padAndPaint(subtext.Render(" Enter or paste a Bruno collection folder path (~ supported):"), innerW, m.Theme.Subtext, m.Theme.ModalBg))
		bodyRows = append(bodyRows, padAndPaint("", innerW, m.Theme.Fg, m.Theme.ModalBg))

		before, curChar, after := splitAtCursor(st.PathInput, st.PathCursor)
		curBlock := lipgloss.NewStyle().
			Foreground(lipgloss.Color("#11111b")).
			Background(lipgloss.Color(m.Theme.Accent)).
			Bold(true).
			Render(curChar)
		inpW := max(innerW-4, 10)
		inputBox := lipgloss.NewStyle().
			Width(inpW).
			MaxWidth(inpW).
			Background(surfaceBg).
			Foreground(lipgloss.Color(m.Theme.Fg)).
			Render(" " + before + curBlock + after)
		bodyRows = append(bodyRows, padAndPaint("  "+inputBox, innerW, m.Theme.Fg, m.Theme.ModalBg))
		if st.ErrMsg != "" {
			bodyRows = append(bodyRows, padAndPaint("", innerW, m.Theme.Fg, m.Theme.ModalBg))
			bodyRows = append(bodyRows, padAndPaint("  "+errStyle.Render(st.ErrMsg), innerW, m.Theme.Error, m.Theme.ModalBg))
		}
	}

	for len(bodyRows) < contentH {
		bodyRows = append(bodyRows, padAndPaint("", innerW, m.Theme.Fg, m.Theme.ModalBg))
	}
	if len(bodyRows) > contentH {
		bodyRows = bodyRows[:contentH]
	}

	var footerText string
	switch st.Mode {
	case "list":
		footerText = " [↑/↓] Select   [Enter] Open   [B/Tab] Browse Folders   [P] Path   " + closeLabel
	case "browse":
		footerText = " [↑/↓] Move   [Enter] Open/Enter   [Space/O] Open Folder   [←] Up   [Tab] List"
	case "path":
		footerText = " [Enter] Open Collection   [Tab] Back to List   [Esc] Cancel"
	}
	footerRow := padAndPaint(subtext.Render(footerText), innerW, m.Theme.Subtext, m.Theme.ModalBg)

	allRows := make([]string, 0, innerH)
	allRows = append(allRows, rowTitle, tabRow, sep)
	allRows = append(allRows, bodyRows...)
	allRows = append(allRows, footerRow)

	boxStyle := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return boxStyle.Render(strings.Join(allRows, "\n"))
}
