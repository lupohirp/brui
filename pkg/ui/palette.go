package ui

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

// Command palette (Ctrl+P): every action brui offers, plus every request of
// the collection, behind one fuzzy search box.

type paletteItem struct {
	title string // what is matched and shown
	hint  string // dim description after the title
	key   string // shortcut shown on the right
	run   func(m *Model) tea.Cmd
	// request items can also be found by folder: every query word must
	// appear in "folder path + title"
	isRequest bool
}

type paletteState struct {
	Query  string
	Sel    int
	Scroll int
}

type paletteMatch struct {
	item  paletteItem
	score int
	pos   []int // matched rune positions in item.title
}

func (m *Model) openPalette() {
	m.Palette = &paletteState{}
	m.Jump = false
}

// paletteItems lists the commands available right now, then the requests.
func (m Model) paletteItems() []paletteItem {
	var items []paletteItem
	add := func(title, hint, key string, run func(m *Model) tea.Cmd) {
		items = append(items, paletteItem{title: title, hint: hint, key: key, run: run})
	}
	do := func(f func(m *Model)) func(m *Model) tea.Cmd {
		return func(m *Model) tea.Cmd { f(m); return nil }
	}

	if m.SelectedRequest != nil {
		add("Send request", "run the open request", "Space", func(m *Model) tea.Cmd { return m.sendCurrentRequest() })
	}
	// Environments come right away: switching is the most common action.
	for _, env := range m.Coll.Environments {
		name := env.Name
		hint := "switch to this environment"
		if name == m.Coll.ActiveEnvironment {
			hint = "active"
		}
		add("Environment: "+name, hint, "", do(func(m *Model) {
			m.Coll.ActiveEnvironment = name
			m.StatusMsg = fmt.Sprintf("Environment switched to: [%s]", name)
		}))
	}
	if m.SelectedRequest != nil {
		add("Edit URL", "", "U", do(func(m *Model) { m.startEditingURL() }))
		for _, rt := range reqTabs {
			id := rt.id
			add("Edit "+strings.ToLower(rt.label), "open the "+rt.label+" tab in the editor", "I", do(func(m *Model) {
				m.ActiveTab = id
				m.ReqScroll = 0
				m.startEditingContent()
			}))
		}
		add("Edit in external editor", "the active tab in $VISUAL / $EDITOR", "x", func(m *Model) tea.Cmd { return m.openInEditor() })
		add("Change method", "cycle GET, POST, PUT, PATCH, DELETE", "M", do(func(m *Model) { m.cycleMethod() }))
		add("Save request", "write the .bru file", "S", do(func(m *Model) { _ = m.saveCurrentRequest() }))
		add("Copy as cURL", "export the request as a curl command", "Y", do(func(m *Model) { m.openCurlExportModal() }))
		if bru.EffectiveOAuth2(m.SelectedRequest, m.Coll) != nil {
			add("Get OAuth2 token", "fetch or refresh the token", "O", func(m *Model) tea.Cmd { return m.fetchOAuthToken() })
		}
	}
	if m.isSelectedRequestSending() {
		add("Cancel request", "stop the request in flight", "Esc", do(func(m *Model) { m.cancelCurrentRequest() }))
	}
	add("New request", "", "N", do(func(m *Model) { m.openNewRequestPrompt() }))
	add("Import cURL", "paste a curl command as a new request", "P", do(func(m *Model) { m.openCurlImportModal() }))
	add("Search requests", "filter the sidebar", "/", do(func(m *Model) { m.openSearch() }))
	add("Jump", "move to any part of the screen with one key", "^O", do(func(m *Model) { m.Jump = true }))
	if m.LastResponse != nil {
		add("Open response in pager", "$PAGER (less)", "v", func(m *Model) tea.Cmd { return m.openInPager() })
		add("Find in response", "highlight text in the body", "f", do(func(m *Model) { m.startExploreInput("find") }))
		if m.LastResponse.IsJSON {
			add("Filter response (JSONPath)", "e.g. $.items[*].id", "$", do(func(m *Model) { m.startExploreInput("filter") }))
			add("Fold JSON", "collapse to the top level", "z", do(func(m *Model) { m.foldAll(true) }))
			add("Unfold JSON", "expand every node", "Z", do(func(m *Model) { m.foldAll(false) }))
			if ex := m.exploreView(); ex != nil && ex.filter != "" {
				add("Clear response filter", ex.filter, "", do(func(m *Model) { m.applyFilter("") }))
			}
		}
	}
	for _, rt := range respTabs {
		id := rt.id
		add("Show response "+strings.ToLower(rt.label), "", "Tab", do(func(m *Model) { m.setRespTab(id) }))
	}
	if len(m.ScriptLogs) > 0 {
		add("Clear console", "", "^L", do(func(m *Model) { m.ScriptLogs = nil; m.RespScroll = 0; m.StatusMsg = "Console cleared" }))
	}
	if len(bru.ActiveCookieJar().List()) > 0 {
		add("Delete all cookies", "", "^L", do(func(m *Model) { bru.ActiveCookieJar().Clear(); m.StatusMsg = "All cookies deleted" }))
	}
	if len(m.OpenTabs) > 0 {
		add("Close tab", "", "^W", do(func(m *Model) { m.closeActiveTab() }))
		add("Close other tabs", "", "W", do(func(m *Model) { m.closeOtherTabs() }))
		add("Next tab", "", "]", do(func(m *Model) { m.nextTab() }))
		add("Previous tab", "", "[", do(func(m *Model) { m.prevTab() }))
	}
	if m.SideMode == "history" {
		add("Show requests", "sidebar", "H", do(func(m *Model) { m.toggleSideMode() }))
	} else {
		add("Show history", "past responses of this collection", "H", do(func(m *Model) { m.toggleSideMode() }))
	}
	if len(m.historyEntries()) > 0 {
		add("Clear history", "delete the stored responses of this collection", "", do(func(m *Model) { m.clearHistory() }))
	}
	add("Change collection", "", "C", do(func(m *Model) { m.OpenCollectionPicker(false) }))
	add("Manage environments", "variables and secrets", "E", do(func(m *Model) { m.openEnvironmentModal() }))
	for i, th := range theme.AllThemes {
		idx := i
		hint := ""
		if idx == m.ThemeIdx {
			hint = "current"
		}
		add("Theme: "+th.Name, hint, "", do(func(m *Model) { m.setTheme(idx) }))
	}
	add("Keyboard shortcuts", "", "?", do(func(m *Model) { m.openHelpModal() }))
	add("Quit", "", "q", func(m *Model) tea.Cmd { return tea.Quit })

	for _, r := range allRequestsWithPath(m.Coll) {
		req := r.req
		add(fmt.Sprintf("%-6s %s", req.Method, req.Name), r.path, "", do(func(m *Model) {
			m.openRequestTab(req)
			m.syncSidebarToRequest(req)
		}))
		items[len(items)-1].isRequest = true
	}
	return items
}

type requestWithPath struct {
	req  *bru.BrunoRequest
	path string
}

func allRequestsWithPath(c *bru.BrunoCollection) []requestWithPath {
	var out []requestWithPath
	if c == nil {
		return nil
	}
	for _, r := range c.Requests {
		out = append(out, requestWithPath{r, ""})
	}
	var walk func(f *bru.BrunoFolder, path string)
	walk = func(f *bru.BrunoFolder, path string) {
		path = strings.TrimPrefix(path+"/"+f.Name, "/")
		for _, r := range f.Requests {
			out = append(out, requestWithPath{r, path})
		}
		for _, s := range f.Folders {
			walk(s, path)
		}
	}
	for _, f := range c.Folders {
		walk(f, "")
	}
	return out
}

// fuzzyMatch matches query as a subsequence of text (case-insensitive) and
// scores it: consecutive runs and word starts are worth more, gaps cost.
func fuzzyMatch(query, text string) (int, []int, bool) {
	q := []rune(strings.ToLower(strings.ReplaceAll(query, " ", "")))
	if len(q) == 0 {
		return 0, nil, true
	}
	t := []rune(text)
	lt := []rune(strings.ToLower(text))
	pos := make([]int, 0, len(q))
	score, qi, last := 0, 0, -2
	for i := 0; i < len(lt) && qi < len(q); i++ {
		if lt[i] != q[qi] {
			continue
		}
		s := 1
		if i == last+1 {
			s += 5
		}
		if i == 0 || !unicode.IsLetter(t[i-1]) && !unicode.IsDigit(t[i-1]) || unicode.IsUpper(t[i]) && i > 0 && unicode.IsLower(t[i-1]) {
			s += 8
		}
		if last >= 0 {
			s -= min(i-last-1, 3)
		}
		score += s
		pos = append(pos, i)
		last = i
		qi++
	}
	if qi < len(q) {
		return 0, nil, false
	}
	return score, pos, true
}

func (m Model) paletteMatches() []paletteMatch {
	items := m.paletteItems()
	var out []paletteMatch
	query := ""
	if m.Palette != nil {
		query = strings.TrimSpace(m.Palette.Query)
	}
	for i, it := range items {
		score, pos, ok := fuzzyMatch(query, it.title)
		if !ok {
			if !it.isRequest || !allWordsIn(query, it.hint+" "+it.title) {
				continue
			}
			score, pos = 0, nil // found through its folder
		}
		out = append(out, paletteMatch{item: it, score: score*1000 - i, pos: pos})
	}
	if query != "" {
		sort.SliceStable(out, func(a, b int) bool { return out[a].score > out[b].score })
	}
	return out
}

func allWordsIn(query, text string) bool {
	text = strings.ToLower(text)
	for _, w := range strings.Fields(strings.ToLower(query)) {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return true
}

func (m *Model) runPaletteItem(it paletteItem) tea.Cmd {
	m.Palette = nil
	return it.run(m)
}

func (m *Model) handlePaletteKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.Palette
	matches := m.paletteMatches()
	_, _, _, rows := m.paletteGeom()
	move := func(d int) {
		if len(matches) == 0 {
			return
		}
		p.Sel = (p.Sel + d + len(matches)) % len(matches)
	}
	switch msg.String() {
	case "esc", "ctrl+c":
		m.Palette = nil
		return *m, nil
	case "enter":
		if p.Sel >= 0 && p.Sel < len(matches) {
			return *m, m.runPaletteItem(matches[p.Sel].item)
		}
		return *m, nil
	case "up", "ctrl+p", "shift+tab":
		move(-1)
	case "down", "ctrl+n", "tab":
		move(1)
	case "pgup":
		p.Sel = max(p.Sel-rows, 0)
	case "pgdown":
		p.Sel = min(p.Sel+rows, max(len(matches)-1, 0))
	case "backspace":
		if r := []rune(p.Query); len(r) > 0 {
			p.Query = string(r[:len(r)-1])
			p.Sel = 0
		}
	case "ctrl+u":
		p.Query, p.Sel = "", 0
	case "ctrl+w":
		q := strings.TrimRight(p.Query, " ")
		if i := strings.LastIndex(q, " "); i >= 0 {
			p.Query = q[:i+1]
		} else {
			p.Query = ""
		}
		p.Sel = 0
	default:
		if msg.Type == tea.KeyRunes || msg.Type == tea.KeySpace {
			p.Query += string(msg.Runes)
			if msg.Type == tea.KeySpace && len(msg.Runes) == 0 {
				p.Query += " "
			}
			p.Sel = 0
		}
	}
	m.clampPaletteScroll(rows)
	return *m, nil
}

func (m *Model) clampPaletteScroll(rows int) {
	p := m.Palette
	if p == nil {
		return
	}
	if p.Sel < p.Scroll {
		p.Scroll = p.Sel
	}
	if p.Sel >= p.Scroll+rows {
		p.Scroll = p.Sel - rows + 1
	}
	p.Scroll = max(p.Scroll, 0)
}

// paletteGeom: box top-left corner, width and number of result rows.
func (m Model) paletteGeom() (row, col, w, rows int) {
	w = min(76, m.Width-4)
	rows = max(min(12, m.Height-8), 1)
	return 2, max((m.Width-w)/2, 0), w, rows
}

func (m Model) renderPalette() string {
	t := m.Theme
	p := m.Palette
	_, _, w, rows := m.paletteGeom()
	inner := w - 2
	bg := t.ModalBg
	bgC := lipgloss.Color(bg)
	border := lipgloss.NewStyle().Foreground(lipgloss.Color(t.BorderFocus)).Background(bgC)
	sub := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Subtext)).Background(bgC)
	wrap := func(s string) string {
		return border.Render("│") + padAndPaint(s, inner, t.Fg, bg) + border.Render("│")
	}

	title := " Commands "
	top := border.Render("╭─") + lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bgC).Bold(true).Render(title) +
		border.Render(strings.Repeat("─", max(inner-1-len(title), 0))+"╮")

	cursor := lipgloss.NewStyle().Background(lipgloss.Color(t.Accent)).Render(" ")
	input := " " + lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bgC).Bold(true).Render("›") + " " +
		lipgloss.NewStyle().Foreground(lipgloss.Color(t.Fg)).Background(bgC).Render(p.Query) + cursor
	if p.Query == "" {
		input += sub.Render(" Search for commands or requests…")
	}
	lines := []string{top, wrap(input), wrap(sub.Render(strings.Repeat("─", inner)))}

	matches := m.paletteMatches()
	for r := 0; r < rows; r++ {
		i := p.Scroll + r
		if i >= len(matches) {
			if r == 0 {
				lines = append(lines, wrap(sub.Render("  No matching commands")))
			} else {
				lines = append(lines, wrap(""))
			}
			continue
		}
		lines = append(lines, m.paletteRow(matches[i], inner, i == p.Sel))
	}
	count := fmt.Sprintf(" %d/%d ", min(p.Sel+1, len(matches)), len(matches))
	help := " ↑↓ select  Enter run  Esc close "
	if ansi.StringWidth(help)+len(count) > inner {
		help = ""
	}
	if len(count) > inner {
		count = ""
	}
	gap := max(inner-ansi.StringWidth(help)-len(count), 0)
	lines = append(lines, border.Render("╰")+sub.Render(help)+border.Render(strings.Repeat("─", gap))+sub.Render(count)+border.Render("╯"))
	return strings.Join(lines, "\n")
}

func (m Model) paletteRow(pm paletteMatch, inner int, selected bool) string {
	t := m.Theme
	bg := t.ModalBg
	fg := t.Fg
	if selected {
		bg, fg = t.Selection, t.SelectionFg
	}
	bgC := lipgloss.Color(bg)
	base := lipgloss.NewStyle().Foreground(lipgloss.Color(fg)).Background(bgC)
	hl := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bgC).Bold(true).Underline(true)
	sub := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Subtext)).Background(bgC)
	border := lipgloss.NewStyle().Foreground(lipgloss.Color(t.BorderFocus)).Background(lipgloss.Color(t.ModalBg))

	isPos := map[int]bool{}
	for _, p := range pm.pos {
		isPos[p] = true
	}
	var title strings.Builder
	runes := []rune(pm.item.title)
	// requests start with their method: colour it like the sidebar does
	methodEnd := 0
	for _, mth := range []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS", "HEAD"} {
		if strings.HasPrefix(pm.item.title, fmt.Sprintf("%-6s ", mth)) {
			methodEnd = len(mth)
			break
		}
	}
	for i, r := range runes {
		st := base
		if i < methodEnd {
			st = st.Foreground(theme.MethodColor(strings.TrimSpace(string(runes[:methodEnd])), t)).Bold(true)
		}
		if isPos[i] {
			st = hl
		}
		title.WriteString(st.Render(string(r)))
	}
	left := base.Render("  ") + title.String()
	if pm.item.hint != "" {
		left += sub.Render("  " + pm.item.hint)
	}
	right := ""
	if pm.item.key != "" {
		right = lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bgC).Render(pm.item.key) + base.Render(" ")
	}
	rw := ansi.StringWidth(right)
	left = ansi.Truncate(left, max(inner-rw-1, 0), "…")
	gap := max(inner-ansi.StringWidth(left)-rw, 0)
	return border.Render("│") + left + base.Render(strings.Repeat(" ", gap)) + right + border.Render("│")
}

func (m *Model) handlePaletteMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	row, col, w, rows := m.paletteGeom()
	p := m.Palette
	matches := m.paletteMatches()
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		p.Scroll = max(p.Scroll-1, 0)
		return *m, nil
	case tea.MouseButtonWheelDown:
		p.Scroll = max(min(p.Scroll+1, len(matches)-rows), 0)
		return *m, nil
	}
	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return *m, nil
	}
	if msg.X < col || msg.X >= col+w || msg.Y < row || msg.Y > row+rows+3 {
		m.Palette = nil // click outside closes
		return *m, nil
	}
	if i := p.Scroll + msg.Y - (row + 3); msg.Y >= row+3 && i < len(matches) {
		return *m, m.runPaletteItem(matches[i].item)
	}
	return *m, nil
}
