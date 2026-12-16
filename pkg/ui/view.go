package ui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

// Main screen, in the style of Posting (https://github.com/darrenburns/posting):
// a tinted sidebar (pixel logo, "Requests" header, search box, collection
// tree) next to a borderless content column (collection · environment, open
// request tabs, URL bar, request editor, response), with a key-hint footer.
//
// layout() is the single source of truth for where everything is drawn:
// rendering and mouse hit-testing both use it, so they cannot drift apart.

type screenLayout struct {
	W, H int

	SidebarW int // sidebar column, including its right edge line
	CX, CW   int // content column inner area (1-column margin on each side)
	FullCX   int // first column of the content column (= SidebarW)
	FullCW   int // whole content column width

	TopRow, TabRow, URLRow, ResolvedRow, ReqTabsRow, ReqBannerRow int

	ReqTop, ReqH int // request editor rows

	SepRow, RespTabsRow int
	RespTop, RespH      int // response body rows
	InfoRow             int // response info bar
	FooterRow           int

	SideTabsRow, SideSearchRow int
	TreeTop, TreeH             int
}

func (m Model) layout() screenLayout {
	l := screenLayout{W: m.Width, H: m.Height}

	l.SidebarW = min(max(m.Width*28/100, 24), 42)
	if l.SidebarW > m.Width-20 {
		l.SidebarW = max(m.Width-20, 0)
	}
	l.FullCX = l.SidebarW
	l.FullCW = max(m.Width-l.SidebarW, 0)
	l.CX = l.SidebarW + 1
	l.CW = max(l.FullCW-2, 1)

	l.TopRow, l.TabRow = 0, 1
	l.URLRow, l.ResolvedRow, l.ReqTabsRow, l.ReqBannerRow = 3, 4, 5, 6
	l.ReqTop = 7
	l.FooterRow = m.Height - 1

	// separator + response tabs + gap + info bar = 4 fixed rows
	rest := max(m.Height-1-l.ReqTop-4, 4)
	l.ReqH = max(rest*45/100, 2)
	l.RespH = max(rest-l.ReqH, 2)
	l.SepRow = l.ReqTop + l.ReqH
	l.RespTabsRow = l.SepRow + 1
	l.RespTop = l.RespTabsRow + 2
	l.InfoRow = l.RespTop + l.RespH

	l.SideTabsRow, l.SideSearchRow, l.TreeTop = 4, 5, 7
	l.TreeH = max(m.Height-1-l.TreeTop, 1)
	return l
}

// tabRange is a clickable label: columns [start, end) on the screen.
type tabRange struct {
	id         string
	start, end int
}

func hitRange(ranges []tabRange, x int) string {
	for _, r := range ranges {
		if x >= r.start && x < r.end {
			return r.id
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Whole screen
// ---------------------------------------------------------------------------

func (m Model) baseView() string {
	if m.Width <= 0 || m.Height <= 0 {
		return "Loading brui..."
	}
	l := m.layout()
	side := m.sidebarRows(l)
	content := m.contentRows(l)

	rows := make([]string, m.Height)
	for i := 0; i < m.Height-1; i++ {
		rows[i] = side[i] + content[i]
	}
	rows[m.Height-1] = m.renderFooter(l)
	screen := strings.Join(rows, "\n")
	if box, row, col, ok := m.headerACBox(l); ok {
		screen = overlayAt(screen, box, row, col, m.Width)
	}

	switch {
	case m.CollectionPicker != nil:
		screen = overlayModal(screen, m.renderCollectionPickerModal(), m.Width, m.Height)
	case m.CurlExport != nil:
		screen = overlayModal(screen, m.renderCurlExportModal(), m.Width, m.Height)
	case m.CurlImport != nil:
		screen = overlayModal(screen, m.renderCurlImportModal(), m.Width, m.Height)
	case m.IsNewReqPromptOpen:
		screen = overlayModal(screen, m.renderNewReqModal(), m.Width, m.Height)
	case m.IsEnvPromptOpen:
		screen = overlayModal(screen, m.renderPromptModal(), m.Width, m.Height)
	case m.IsEnvModalOpen:
		screen = overlayModal(screen, m.renderEnvironmentModal(), m.Width, m.Height)
	case m.OAuthPrompt != nil:
		screen = overlayModal(screen, m.renderOAuthPromptModal(), m.Width, m.Height)
	}

	if m.IsHelpModalOpen {
		return overlayModal(screen, m.renderHelpModal(), m.Width, m.Height)
	}
	if m.Palette != nil {
		row, col, _, _ := m.paletteGeom()
		return overlayAt(screen, m.renderPalette(), row, col, m.Width)
	}
	if m.Jump {
		return m.overlayJump(screen)
	}
	return screen
}

// anyModalOpen reports whether a dialog owns the keyboard.
func (m Model) anyModalOpen() bool {
	return m.IsHelpModalOpen || m.CollectionPicker != nil || m.CurlExport != nil || m.CurlImport != nil ||
		m.OAuthPrompt != nil || m.IsNewReqPromptOpen || m.IsEnvPromptOpen || m.IsEnvModalOpen
}

func (m Model) fg(c string) lipgloss.Style { return lipgloss.NewStyle().Foreground(lipgloss.Color(c)) }

// ---------------------------------------------------------------------------
// Sidebar
// ---------------------------------------------------------------------------

func (m Model) sidebarBg() string { return m.Theme.ModalBg }

func (m Model) sidebarRows(l screenLayout) []string {
	n := max(m.Height-1, 0)
	rows := make([]string, n)
	sw := max(l.SidebarW-1, 0)
	bg := m.sidebarBg()
	edge := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.BorderFocus)).Background(lipgloss.Color(m.Theme.Bg)).Render("│")
	if l.SidebarW == 0 {
		edge = ""
	}
	line := func(s string) string { return padAndPaint(s, sw, m.Theme.Fg, bg) + edge }
	for i := range rows {
		rows[i] = line("")
	}
	set := func(r int, s string) {
		if r >= 0 && r < n {
			rows[r] = line(s)
		}
	}

	t := m.Theme
	sub := m.fg(t.Subtext)
	dog1, dog2, dog3 := renderDogSprite()
	set(0, " "+dog1+"  "+m.fg(t.Accent).Bold(true).Render("brui"))
	set(1, " "+dog2+"  "+sub.Render("Bruno TUI"))
	ver := ""
	if m.Version != "" {
		ver = m.fg(t.Border).Render(m.Version)
	}
	set(2, " "+dog3+"  "+ver)

	total := 0
	var count func(f *bru.BrunoFolder)
	count = func(f *bru.BrunoFolder) {
		total += len(f.Requests)
		for _, s := range f.Folders {
			count(s)
		}
	}
	total += len(m.Coll.Requests)
	for _, f := range m.Coll.Folders {
		count(f)
	}
	_ = total
	sideTabs, _ := m.sideTabsLine()
	set(l.SideTabsRow, sideTabs)

	if m.SideMode == "history" {
		set(l.SideSearchRow, " "+sub.Render("Responses, newest first"))
		selLine := func(s string) string { return padAndPaint(s, sw, t.SelectionFg, t.Selection) + edge }
		for i, row := range m.historyRows(l, sw, line, selLine) {
			if l.TreeTop+i < n {
				rows[l.TreeTop+i] = row
			}
		}
		return rows
	}

	if m.Search != nil {
		if l.SideSearchRow < n {
			rows[l.SideSearchRow] = m.searchBoxLine(sw) + edge
		}
	} else {
		set(l.SideSearchRow, " "+sub.Render("/ Search requests…"))
	}

	offset := m.sidebarViewOffset()
	treeRows := l.TreeH
	r0 := l.TreeTop
	if m.Search != nil && len(m.VisibleItems) == 0 {
		set(r0, sub.Render("  no matching requests"))
		r0++
		treeRows--
	}
	for r := 0; r < treeRows; r++ {
		idx := offset + r
		if idx >= len(m.VisibleItems) || r0+r >= n {
			break
		}
		it := m.VisibleItems[idx]
		selected := idx == m.SelectedIdx
		s := m.treeLine(it, sw, selected)
		if selected {
			rows[r0+r] = padAndPaint(s, sw, t.SelectionFg, t.Selection) + edge
		} else {
			rows[r0+r] = line(s)
		}
	}
	return rows
}

// methodAbbrev shortens a method to 3 columns, like Posting's sidebar.
func methodAbbrev(method string) string {
	switch method {
	case "POST":
		return "POS"
	case "PATCH":
		return "PAT"
	case "DELETE":
		return "DEL"
	case "OPTIONS":
		return "OPT"
	case "HEAD":
		return "HEA"
	}
	return fmt.Sprintf("%-3s", method)
}

func (m Model) treeLine(it TreeItem, width int, selected bool) string {
	t := m.Theme
	bgOpt := func(s lipgloss.Style) lipgloss.Style {
		if selected {
			return s.Background(lipgloss.Color(t.Selection))
		}
		return s
	}
	guide := bgOpt(m.fg(t.Border)).Render(strings.Repeat("│ ", it.Depth))
	if it.Type == "folder" {
		marker := "▼"
		if !it.Expanded {
			marker = "▶"
		}
		name := bgOpt(m.fg(t.Subtext).Bold(true)).Render(marker + " " + it.Folder.Name + "/")
		return ansi.Truncate(" "+guide+name, width, "…")
	}
	req := it.Request
	badge := bgOpt(lipgloss.NewStyle().Foreground(theme.MethodColor(string(req.Method), t)).Bold(true)).Render(methodAbbrev(string(req.Method)))
	nameSt := bgOpt(m.fg(t.Fg))
	if selected {
		nameSt = bgOpt(m.fg(t.SelectionFg))
	}
	if m.SelectedRequest == req {
		nameSt = nameSt.Foreground(lipgloss.Color(t.Accent)).Bold(true)
	}
	mod := ""
	if m.ModifiedRequests[req.ID] {
		mod = bgOpt(m.fg(t.Warn)).Render(" •")
	}
	return ansi.Truncate(" "+guide+badge+" "+nameSt.Render(req.Name)+mod, width, "…")
}

// ---------------------------------------------------------------------------
// Content column
// ---------------------------------------------------------------------------

// cline draws one content row: 1-column margins, inner text cut to CW.
func (m Model) cline(l screenLayout, s string) string {
	return padAndPaint(" "+ansi.Truncate(s, l.CW, ""), l.FullCW, m.Theme.Fg, m.Theme.Bg)
}

func (m Model) contentRows(l screenLayout) []string {
	n := max(m.Height-1, 0)
	rows := make([]string, n)
	for i := range rows {
		rows[i] = m.cline(l, "")
	}
	set := func(r int, s string) {
		if r >= 0 && r < n {
			rows[r] = s
		}
	}

	text, _ := m.topBarLine(l)
	set(l.TopRow, m.cline(l, text))
	set(l.TabRow, m.cline(l, m.renderTabBar(l.CW)))

	req := m.SelectedRequest
	if req == nil {
		set(l.URLRow, m.cline(l, m.fg(m.Theme.Subtext).Render("No request selected — pick one from the sidebar or press N to create one")))
	} else {
		bar, _ := m.urlBar(l)
		set(l.URLRow, m.cline(l, bar))
		if strings.Contains(req.URL, "{{") && !m.IsEditingURL {
			resolved, missing := m.resolveForDisplay(req.URL)
			row := m.fg(m.Theme.Subtext).Italic(true).Render("→ " + resolved)
			if len(missing) > 0 {
				row = m.fg(m.Theme.Warn).Render("⚠ not defined in " + envLabel(m.Coll.ActiveEnvironment) + ": " + strings.Join(missing, ", "))
			}
			set(l.ResolvedRow, m.cline(l, row))
		}
		tabs, _ := m.reqTabsLine(l)
		set(l.ReqTabsRow, m.cline(l, tabs))
		if m.IsEditingContent {
			banner := m.fg(m.Theme.Patch).Bold(true).Render("✎ Editing "+strings.ToLower(m.ActiveTab)) +
				m.fg(m.Theme.Subtext).Render("  ·  Esc done  ·  Ctrl+S save  ·  Ctrl+R send")
			set(l.ReqBannerRow, m.cline(l, banner))
		}
		for i, s := range m.requestBodyRows(l) {
			set(l.ReqTop+i, m.cline(l, s))
		}
	}

	set(l.SepRow, padAndPaint(m.fg(m.Theme.Border).Render(strings.Repeat("─", l.FullCW)), l.FullCW, m.Theme.Fg, m.Theme.Bg))
	rtabs, _ := m.respTabsLine(l)
	set(l.RespTabsRow, m.cline(l, rtabs))
	for i, s := range m.responseRows(l) {
		set(l.RespTop+i, m.cline(l, s))
	}
	if info := m.respInfoBar(l); info != "" {
		set(l.InfoRow, info)
	}
	return rows
}

// topBarLine is the right-aligned "collection  ◆ env" row; the ranges are
// "collection" (opens the picker) and "env" (opens the env manager).
func (m Model) topBarLine(l screenLayout) (string, []tabRange) {
	t := m.Theme
	coll := m.Coll.Name
	if coll == "" {
		coll = "no collection"
	}
	env := m.Coll.ActiveEnvironment
	if env == "" {
		env = "no environment"
	}
	collS := m.fg(t.Subtext).Render(coll)
	envS := m.fg(t.Accent).Render("◆ ") + m.fg(t.Accent).Bold(true).Render(env)
	collW, envW := ansi.StringWidth(coll), 2+ansi.StringWidth(env)
	total := collW + 4 + envW
	pad := max(l.CW-total, 0)
	start := l.CX + pad
	ranges := []tabRange{
		{id: "collection", start: start, end: start + collW},
		{id: "env", start: start + collW + 4, end: start + collW + 4 + envW},
	}
	return strings.Repeat(" ", pad) + collS + "    " + envS, ranges
}

// urlBar draws " METHOD ▾  url…  [200] [Send]". Ranges: "method", "url",
// "send" (absolute columns).
func (m Model) urlBar(l screenLayout) (string, []tabRange) {
	t := m.Theme
	req := m.SelectedRequest
	surface := lipgloss.Color(t.Surface)
	x := l.CX

	methodTxt := fmt.Sprintf(" %-7s▾ ", req.Method)
	methodW := ansi.StringWidth(methodTxt)
	method := lipgloss.NewStyle().Foreground(theme.MethodColor(string(req.Method), t)).Background(lipgloss.Color(t.Selection)).Bold(true).Render(methodTxt)

	sendTxt, sendBg := " Send ", t.Accent
	if m.isSelectedRequestSending() {
		sendTxt, sendBg = " Stop ", t.Warn
	}
	send := lipgloss.NewStyle().Foreground(lipgloss.Color(t.ModalBg)).Background(lipgloss.Color(sendBg)).Bold(true).Render(sendTxt)
	sendW := ansi.StringWidth(sendTxt)

	badge, badgeW := "", 0
	if r := m.LastResponse; r != nil && !m.isSelectedRequestSending() {
		txt := fmt.Sprintf(" %d ", r.Status)
		badge = lipgloss.NewStyle().Foreground(lipgloss.Color(t.ModalBg)).Background(lipgloss.Color(m.statusColor(r.Status))).Bold(true).Render(txt) + " "
		badgeW = ansi.StringWidth(txt) + 1
	}

	urlW := max(l.CW-methodW-1-badgeW-sendW-1, 4)
	var urlTxt string
	if m.IsEditingURL {
		urlTxt = m.urlEditView(urlW - 2)
	} else {
		urlTxt = ansi.Truncate(highlightVariables(req.URL, t), urlW-2, "…")
	}
	urlBox := padAndPaint(" "+urlTxt, urlW, t.Fg, t.Surface)
	if m.IsEditingURL {
		urlBox = lipgloss.NewStyle().Background(surface).Render(urlBox)
	}

	ranges := []tabRange{
		{id: "method", start: x, end: x + methodW},
		{id: "url", start: x + methodW + 1, end: x + methodW + 1 + urlW},
		{id: "send", start: x + methodW + 1 + urlW + 1 + badgeW, end: x + methodW + 1 + urlW + 1 + badgeW + sendW},
	}
	return method + " " + urlBox + " " + badge + send, ranges
}

// urlViewStart is the first rune of the URL shown while editing, scrolled so
// the cursor stays visible in a field of the given width.
func urlViewStart(text string, cursor, width int) int {
	col := len([]rune(text[:min(max(cursor, 0), len(text))]))
	if width < 2 || col < width-1 {
		return 0
	}
	return col - (width - 1)
}

func (m Model) urlEditView(width int) string {
	start := urlViewStart(m.URLEditText, m.URLCursor, width)
	runes := []rune(m.URLEditText)
	startByte := len(string(runes[:min(start, len(runes))]))
	visible := m.URLEditText[startByte:]
	before, curChar, after := splitAtCursor(visible, m.URLCursor-startByte)
	cur := lipgloss.NewStyle().Foreground(lipgloss.Color("#11111b")).Background(lipgloss.Color(m.Theme.Accent)).Bold(true).Render(curChar)
	return ansi.Truncate(before+cur+after, width, "")
}

func (m Model) statusColor(code int) string {
	switch {
	case code >= 500:
		return m.Theme.Error
	case code >= 400:
		return m.Theme.Warn
	case code >= 300:
		return m.Theme.Put
	default:
		return m.Theme.Success
	}
}

func envLabel(name string) string {
	if name == "" {
		return "the collection (no environment selected)"
	}
	return "env " + name
}

// resolveForDisplay substitutes {{variables}} for the preview row under the
// URL bar. Secret values are masked; unknown variables stay as written and
// are listed in missing.
func (m Model) resolveForDisplay(text string) (resolved string, missing []string) {
	seen := map[string]bool{}
	resolved = varRegex.ReplaceAllStringFunc(text, func(match string) string {
		name := strings.TrimSuffix(strings.TrimPrefix(match, "{{"), "}}")
		if bru.IsDynamicVariable(name) {
			return match
		}
		val, src, ok := bru.LookupVariable(name, m.Coll)
		if !ok {
			if !seen[name] {
				seen[name] = true
				missing = append(missing, name)
			}
			return match
		}
		if src == bru.SourceSecret {
			return "••••••"
		}
		return val
	})
	return resolved, missing
}

var reqTabs = []struct{ id, label string }{
	{"headers", "Headers"},
	{"params", "Params"},
	{"body", "Body"},
	{"auth", "Auth"},
	{"docs", "Docs"},
}

func (m Model) reqTabBadge(id string) string {
	req := m.SelectedRequest
	if req == nil {
		return ""
	}
	switch id {
	case "headers":
		n := 0
		for _, h := range req.Headers {
			if h.Enabled {
				n++
			}
		}
		if n > 0 {
			return fmt.Sprint(n)
		}
	case "params":
		if len(req.Params) > 0 {
			return fmt.Sprint(len(req.Params))
		}
	case "body":
		if strings.TrimSpace(req.BodyContent) != "" {
			return "•"
		}
	case "auth":
		if req.AuthType != "" && req.AuthType != "none" && req.AuthType != "inherit" {
			return "•"
		}
	case "docs":
		if strings.TrimSpace(req.Docs) != "" {
			return "•"
		}
	}
	return ""
}

// labelTabs renders "Label n   Label n" with the active one underlined and
// returns each tab's absolute column range.
func (m Model) labelTabs(x int, ids, labels, badges []string, active string) (string, []tabRange, int) {
	t := m.Theme
	var sb strings.Builder
	var ranges []tabRange
	w := 0
	for i, id := range ids {
		if i > 0 {
			sb.WriteString("   ")
			w += 3
		}
		lbl := m.fg(t.Subtext).Render(labels[i])
		if id == active {
			lbl = m.fg(t.Accent).Bold(true).Underline(true).Render(labels[i])
		}
		seg := lbl
		segW := ansi.StringWidth(labels[i])
		if badges[i] != "" {
			seg += m.fg(t.Accent).Render(" " + badges[i])
			segW += 1 + ansi.StringWidth(badges[i])
		}
		ranges = append(ranges, tabRange{id: id, start: x + w, end: x + w + segW})
		sb.WriteString(seg)
		w += segW
	}
	return sb.String(), ranges, w
}

const (
	reqExportCurlBtnLabel = " Y cURL "
	reqImportCurlBtnLabel = " P Import "
)

// reqTabsLine: request tabs on the left, cURL export/import buttons and a
// "Request" label on the right. Range ids: tab ids, "curl-export", "curl-import".
func (m Model) reqTabsLine(l screenLayout) (string, []tabRange) {
	t := m.Theme
	x := l.CX
	ids := make([]string, len(reqTabs))
	labels := make([]string, len(reqTabs))
	badges := make([]string, len(reqTabs))
	for i, rt := range reqTabs {
		ids[i], labels[i], badges[i] = rt.id, rt.label, m.reqTabBadge(rt.id)
	}
	line, ranges, w := m.labelTabs(x, ids, labels, badges, m.ActiveTab)

	btn := lipgloss.NewStyle().Background(lipgloss.Color(t.Surface))
	key := btn.Foreground(lipgloss.Color(t.Accent)).Bold(true)
	txt := btn.Foreground(lipgloss.Color(t.Fg))
	render := func(label string) string { // " Y cURL " -> key + text
		f := strings.Fields(label)
		return key.Render(" "+f[0]) + txt.Render(" "+strings.Join(f[1:], " ")+" ")
	}
	expW, impW := ansi.StringWidth(reqExportCurlBtnLabel), ansi.StringWidth(reqImportCurlBtnLabel)
	right := expW + 1 + impW
	label := "  Request"
	if w+3+right+len(label) > l.CW {
		label = ""
	}
	if w+3+right+len(label) <= l.CW {
		gap := l.CW - w - right - len(label)
		es := x + w + gap
		ranges = append(ranges,
			tabRange{id: "curl-export", start: es, end: es + expW},
			tabRange{id: "curl-import", start: es + expW + 1, end: es + expW + 1 + impW})
		line += strings.Repeat(" ", gap) + render(reqExportCurlBtnLabel) + " " + render(reqImportCurlBtnLabel) + m.fg(t.Subtext).Render(label)
	}
	return line, ranges
}

// requestContentLines is the read-only content of the active request tab.
func (m Model) requestContentLines() []string {
	req := m.SelectedRequest
	var out []string
	bold := lipgloss.NewStyle().Bold(true)
	sub := m.fg(m.Theme.Subtext)
	switch m.ActiveTab {
	case "headers":
		for _, h := range req.Headers {
			if h.Enabled {
				out = append(out, fmt.Sprintf(" %s: %s", bold.Render(h.Name), highlightVariables(h.Value, m.Theme)))
			} else {
				out = append(out, sub.Render(fmt.Sprintf(" # %s: %s", h.Name, h.Value)))
			}
		}
		if len(req.Headers) == 0 {
			out = append(out, sub.Render(" No headers — press I to add one (Name: value per line)"))
		}
	case "params":
		for _, p := range req.Params {
			name := p.Name
			if p.Type == bru.ParamTypePath {
				name = ":" + name
			}
			line := fmt.Sprintf(" %s = %s", bold.Render(name), highlightVariables(p.Value, m.Theme))
			if !p.Enabled {
				line = sub.Render(" # " + name + " = " + p.Value)
			}
			out = append(out, line)
		}
		if len(req.Params) == 0 {
			out = append(out, sub.Render(" No parameters"))
		}
	case "body":
		if req.BodyContent != "" {
			rows := strings.Split(req.BodyContent, "\n")
			if strings.EqualFold(req.BodyType, "json") {
				rows = highlightJSONText(req.BodyContent, m.Theme)
			}
			for _, r := range rows {
				out = append(out, " "+r)
			}
		} else {
			out = append(out, sub.Render(" Empty body"))
		}
	case "auth":
		if oauthLines := m.oauthAuthTabLines(req); oauthLines != nil {
			return oauthLines
		}
		out = append(out, fmt.Sprintf(" Auth Mode: [%s]", req.AuthType))
		if req.AuthBearerToken != "" {
			out = append(out, fmt.Sprintf(" Bearer Token: %s", highlightVariables(req.AuthBearerToken, m.Theme)))
		}
	case "docs":
		if req.Docs != "" {
			for _, r := range strings.Split(req.Docs, "\n") {
				out = append(out, " "+r)
			}
		} else {
			out = append(out, sub.Render(" No documentation"))
		}
	}
	return out
}

// requestBodyRows returns exactly ReqH rows for the request editor.
func (m Model) requestBodyRows(l screenLayout) []string {
	capacity := l.ReqH
	rows := make([]string, 0, capacity)
	if !m.IsEditingContent {
		lines := m.requestContentLines()
		scroll := min(max(m.ReqScroll, 0), max(len(lines)-capacity, 0))
		for r := 0; r < capacity; r++ {
			if i := scroll + r; i < len(lines) {
				rows = append(rows, lines[i])
			} else {
				rows = append(rows, "")
			}
		}
		return rows
	}

	raw := strings.Split(m.ContentEditText, "\n")
	curLine, curCol, count := 0, 0, 0
	for i, s := range raw {
		if m.ContentCursor >= count && m.ContentCursor <= count+len(s) {
			curLine, curCol = i, m.ContentCursor-count
			break
		}
		count += len(s) + 1
	}
	offset := m.ContentScroll
	if curLine < offset {
		offset = curLine
	} else if curLine >= offset+capacity {
		offset = curLine - capacity + 1
	}
	offset = max(offset, 0)
	for r := 0; r < capacity; r++ {
		i := offset + r
		switch {
		case i >= len(raw):
			rows = append(rows, "")
		case i == curLine:
			b, c, a := splitAtCursor(raw[i], curCol)
			cur := lipgloss.NewStyle().Foreground(lipgloss.Color("#11111b")).Background(lipgloss.Color(m.Theme.Accent)).Bold(true).Render(c)
			rows = append(rows, " "+b+cur+a)
		default:
			rows = append(rows, " "+raw[i])
		}
	}
	return rows
}

// respTabsLine: response tabs on the left; size, time and status badge on
// the right. Range ids are the response tab ids.
func (m Model) respTabsLine(l screenLayout) (string, []tabRange) {
	t := m.Theme
	ids := make([]string, len(respTabs))
	labels := make([]string, len(respTabs))
	badges := make([]string, len(respTabs))
	for i, rt := range respTabs {
		ids[i], labels[i] = rt.id, rt.label
		switch rt.id {
		case "headers":
			if m.LastResponse != nil && len(m.LastResponse.Headers) > 0 {
				badges[i] = fmt.Sprint(len(m.LastResponse.Headers))
			}
		case "console":
			if n, errs := m.consoleEntryCount(); errs > 0 {
				badges[i] = fmt.Sprintf("%d, %d!", n, errs)
			} else if n > 0 {
				badges[i] = fmt.Sprint(n)
			}
		case "cookies":
			if n := len(bru.ActiveCookieJar().List()); n > 0 {
				badges[i] = fmt.Sprint(n)
			}
		}
	}
	line, ranges, w := m.labelTabs(l.CX, ids, labels, badges, m.ActiveRespTab)

	// Right side, from the richest variant to the most compact one that fits.
	var variants []string
	switch r := m.LastResponse; {
	case m.isSelectedRequestSending():
		frames := []string{"◐", "◓", "◑", "◒"}
		spin := m.fg(t.Accent).Bold(true).Render(frames[m.spinFrame%len(frames)] + " sending")
		variants = []string{spin + m.fg(t.Subtext).Render("  "+m.elapsedText()), spin}
	case r != nil:
		col := m.statusColor(r.Status)
		badge := func(txt string) string {
			return lipgloss.NewStyle().Foreground(lipgloss.Color(t.ModalBg)).Background(lipgloss.Color(col)).Bold(true).Render(" " + txt + " ")
		}
		meta := m.fg(t.Fg).Render(humanSize(r.SizeBytes)) + m.fg(t.Subtext).Render(" in ") + m.fg(t.Fg).Render(fmt.Sprintf("%d ms", r.DurationMs))
		code := fmt.Sprint(r.Status)
		full := strings.TrimSpace(code + " " + ansi.Truncate(statusTextOnly(r), 24, "…"))
		variants = []string{meta + "  " + badge(full), meta + "  " + badge(code), badge(code)}
	}
	variants = append(variants, "")
	label := m.fg(t.Subtext).Render("  Response")
	for _, right := range variants {
		rw := ansi.StringWidth(right)
		if gap := l.CW - w - rw - ansi.StringWidth(label); gap >= 2 {
			return line + strings.Repeat(" ", gap) + right + label, ranges
		}
		if gap := l.CW - w - rw; gap >= 2 {
			return line + strings.Repeat(" ", gap) + right, ranges
		}
	}
	return line, ranges
}

// statusTextOnly strips the leading status code bru puts in StatusText.
func statusTextOnly(r *bru.HTTPResponse) string {
	s := strings.TrimSpace(r.StatusText)
	if code := fmt.Sprint(r.Status); strings.HasPrefix(s, code) {
		s = strings.TrimSpace(strings.TrimPrefix(s, code))
	}
	return s
}

func humanSize(n int64) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KB", float64(n)/(1<<10))
	default:
		return fmt.Sprintf("%d B", n)
	}
}

// responseContentLines is everything the active response tab can show.
func (m Model) responseContentLines(l screenLayout) []string {
	sub := m.fg(m.Theme.Subtext)
	switch {
	case m.isSelectedRequestSending() && m.ActiveRespTab != "console":
		return m.spinnerLines(l.CW, l.RespH)
	case m.ActiveRespTab == "console":
		return m.consoleLines()
	case m.ActiveRespTab == "cookies":
		return m.cookieLines(l.CW)
	case m.ActiveRespTab == "trace":
		return m.traceLines(l.CW)
	case m.SelectedRequest == nil && m.LastResponse == nil:
		return []string{sub.Render(" No request open. Select a request from the sidebar.")}
	case m.LastResponse == nil:
		return []string{sub.Render(" Press Space or Enter to send the request.")}
	case m.ActiveRespTab == "headers":
		var out []string
		for _, k := range sortedKeys(m.LastResponse.Headers) {
			out = append(out, fmt.Sprintf(" %s: %s", lipgloss.NewStyle().Bold(true).Render(k), m.LastResponse.Headers[k]))
		}
		return out
	default:
		return m.responseBodyLines(l.CW)
	}
}

func (m Model) respScrollOffset(total, capacity int) int {
	return min(max(m.RespScroll, 0), max(total-capacity, 0))
}

func (m Model) responseRows(l screenLayout) []string {
	lines := m.responseContentLines(l)
	off := m.respScrollOffset(len(lines), l.RespH)
	rows := make([]string, 0, l.RespH)
	for r := 0; r < l.RespH; r++ {
		if i := off + r; i < len(lines) {
			rows = append(rows, lines[i])
		} else {
			rows = append(rows, "")
		}
	}
	return rows
}

// respInfoBar: content type, size in lines and scroll position under the body.
func (m Model) respInfoBar(l screenLayout) string {
	if m.LastResponse == nil || m.isSelectedRequestSending() {
		return ""
	}
	t := m.Theme
	bar := lipgloss.NewStyle().Background(lipgloss.Color(t.Surface))
	lines := m.responseContentLines(l)
	var left string
	info, hasInfo := "", false
	if m.ActiveRespTab == "body" {
		info, hasInfo = m.exploreInfo(bar)
	}
	switch {
	case hasInfo:
		left = info
	case m.ActiveRespTab == "body":
		ct := headerValue(m.LastResponse.Headers, "Content-Type")
		if i := strings.Index(ct, ";"); i >= 0 {
			ct = ct[:i]
		}
		if ct == "" {
			ct = "body"
		}
		left = bar.Foreground(lipgloss.Color(t.Accent)).Render(" "+ct) + bar.Foreground(lipgloss.Color(t.Subtext)).Render(fmt.Sprintf("  %d lines", len(lines)))
	default:
		left = bar.Foreground(lipgloss.Color(t.Subtext)).Render(fmt.Sprintf(" %d rows", len(lines)))
	}
	pos := ""
	if len(lines) > l.RespH {
		off := m.respScrollOffset(len(lines), l.RespH)
		pos = fmt.Sprintf("%d–%d of %d ", off+1, min(off+l.RespH, len(lines)), len(lines))
	}
	right := bar.Foreground(lipgloss.Color(t.Subtext)).Render(pos)
	gap := max(l.CW-ansi.StringWidth(left)-ansi.StringWidth(right), 0)
	inner := left + bar.Render(strings.Repeat(" ", gap)) + right
	return padAndPaint(" "+inner, l.FullCW, t.Fg, t.Bg)
}

func headerValue(h map[string]string, name string) string {
	for k, v := range h {
		if strings.EqualFold(k, name) {
			return v
		}
	}
	return ""
}

// ---------------------------------------------------------------------------
// Footer
// ---------------------------------------------------------------------------

type keyHint struct{ key, desc string }

const helpStatusButtonLabel = "? Help"

// footerHints are the context-sensitive shortcuts shown in the footer, most
// important first (the least important are dropped when space runs out).
func (m Model) footerHints() []keyHint {
	switch {
	case m.IsHelpModalOpen:
		return []keyHint{{"↑/↓", "Scroll"}, {"PgUp/PgDn", "Page"}, {"Esc", "Close"}}
	case m.CollectionPicker != nil:
		return []keyHint{{"↑/↓", "Select"}, {"Enter", "Open"}, {"Tab", "Browse"}, {"P", "Path"}, {"Esc", "Close"}}
	case m.CurlExport != nil:
		return []keyHint{{"Enter", "Copy"}, {"Tab", "Resolved/Raw"}, {"↑/↓", "Scroll"}, {"Esc", "Close"}}
	case m.CurlImport != nil:
		return []keyHint{{"Ctrl+V", "Paste"}, {"Enter", "Import"}, {"Tab", "Name"}, {"Esc", "Cancel"}}
	case m.IsNewReqPromptOpen:
		if m.NewReqStep == 1 {
			return []keyHint{{"←/→", "Method"}, {"Enter", "Next"}, {"Esc", "Cancel"}}
		}
		return []keyHint{{"Enter", "Next"}, {"Esc", "Cancel"}}
	case m.IsEnvPromptOpen:
		return []keyHint{{"Enter", "Save"}, {"Esc", "Cancel"}}
	case m.IsEnvModalOpen:
		if m.EnvModalFocusPane == "vars" {
			return []keyHint{{"Enter", "Edit"}, {"N", "New var"}, {"X", "Secret"}, {"D", "Delete"}, {"Tab", "Envs"}, {"Esc", "Close"}}
		}
		return []keyHint{{"Enter", "Activate"}, {"N", "New env"}, {"Tab", "Vars"}, {"Esc", "Close"}}
	case m.IsEditingURL:
		return []keyHint{{"Enter", "Apply URL"}, {"Esc", "Cancel"}, {"Ctrl+R", "Send"}, {"Ctrl+S", "Save"}, {"Tab", "Complete"}, {"^P", "Commands"}}
	case m.IsEditingContent:
		if m.HeaderAC != nil {
			return []keyHint{{"Tab/Enter", "Accept"}, {"↑/↓", "Choose"}, {"Esc", "Close list"}}
		}
		return []keyHint{{"Esc", "Done Editing"}, {"Ctrl+S", "Save"}, {"Ctrl+R", "Send"}, {"F4", "$EDITOR"}, {"Tab", "Indent"}, {"^P", "Commands"}}
	case m.OAuthPrompt != nil && m.OAuthPrompt.Prompt.Automatic:
		return []keyHint{{"Esc", "Cancel"}}
	case m.OAuthPrompt != nil:
		return []keyHint{{"Enter", "Submit"}, {"Ctrl+Y", "Copy URL"}, {"Ctrl+O", "Reopen browser"}, {"Esc", "Cancel"}}
	case m.Search != nil:
		return []keyHint{{"Enter", "Open"}, {"↑/↓", "Select"}, {"Esc", "Cancel"}}
	case m.exploreView() != nil && m.exploreView().inputKind == "find":
		return []keyHint{{"Enter/↓", "Next"}, {"↑", "Previous"}, {"Esc", "Close"}}
	case m.exploreView() != nil && m.exploreView().inputKind == "filter":
		return []keyHint{{"Enter", "Apply"}, {"Esc", "Cancel"}, {"Ctrl+U", "Clear"}}
	case m.IsSending:
		return []keyHint{{"Esc", "Cancel request"}, {"↑/↓", "Select"}}
	case m.SideMode == "history":
		return []keyHint{{"↑/↓", "Select"}, {"Enter", "Open response"}, {"H", "Requests"}, {"Space", "Send"}, {"^P", "Commands"}, {"q", "Quit"}}
	}
	hints := []keyHint{{"Space", "Send"}, {"^P", "Commands"}, {"^O", "Jump"}, {"U", "Edit URL"}, {"I", "Edit"}, {"/", "Search"}, {"E", "Env"}, {"S", "Save"}}
	if m.LastResponse != nil && m.ActiveRespTab == "body" {
		hints = append(hints[:3], append([]keyHint{{"f", "Find"}, {"$", "Filter"}, {"z", "Fold"}}, hints[3:]...)...)
	}
	if m.ActiveRespTab == "console" && len(m.ScriptLogs) > 0 {
		hints = append([]keyHint{{"Ctrl+L", "Clear console"}}, hints...)
	}
	if m.ActiveRespTab == "cookies" && len(bru.ActiveCookieJar().List()) > 0 {
		hints = append([]keyHint{{"Ctrl+L", "Delete cookies"}}, hints...)
	}
	if m.SelectedRequest != nil && bru.EffectiveOAuth2(m.SelectedRequest, m.Coll) != nil {
		hints = append(hints, keyHint{"O", "OAuth2 token"})
	}
	hints = append(hints, keyHint{"H", "History"}, keyHint{"x", "$EDITOR"})
	if m.LastResponse != nil {
		hints = append(hints, keyHint{"v", "Pager"})
	}
	return append(hints, keyHint{"q", "Quit"})
}

func (m Model) renderHint(h keyHint) string {
	return m.fg(m.Theme.Accent).Bold(true).Render(h.key) + m.fg(m.Theme.Fg).Render(" "+h.desc)
}

// helpStatusButtonStartCol is where the right-aligned "? Help" button starts.
func (m Model) helpStatusButtonStartCol() int {
	return max(m.Width-ansi.StringWidth(helpStatusButtonLabel)-2, 0)
}

func (m Model) renderFooter(l screenLayout) string {
	t := m.Theme
	if len(m.ACCandidates) > 0 {
		var cands []string
		for idx, cand := range m.ACCandidates {
			col := t.Put
			if cand.Type == "env" {
				col = t.Accent
			}
			label := fmt.Sprintf("{{%s}} (%s)", cand.Name, cand.Type)
			if idx == m.ACSelectedIdx {
				cands = append(cands, lipgloss.NewStyle().Background(lipgloss.Color(t.Selection)).Foreground(lipgloss.Color(t.SelectionFg)).Bold(true).Render(" "+label+" "))
			} else {
				cands = append(cands, m.fg(col).Render(" "+label+" "))
			}
		}
		title := m.fg(t.Patch).Bold(true).Render(" Autocomplete ")
		hints := m.fg(t.Subtext).Render(" │ Tab/Enter accept  ←/→ select  Esc cancel")
		return padAndPaint(title+strings.Join(cands, "")+hints, l.W, t.Fg, t.Surface)
	}

	help := " " + m.renderHint(keyHint{"?", "Help"}) + " "
	helpW := ansi.StringWidth(help)

	status := m.StatusMsg
	var left string
	if status == "" || status == "Ready" {
		left = m.fg(t.Subtext).Render(" brui " + m.Version)
	} else {
		maxW := max(l.W/2, l.W-helpW-40)
		left = " " + m.fg(t.Accent).Bold(true).Render(ansi.Truncate(status, max(maxW-1, 0), "…"))
	}
	leftW := ansi.StringWidth(left)

	avail := l.W - leftW - helpW - 2
	var parts []string
	used := 0
	for _, h := range m.footerHints() {
		s := m.renderHint(h)
		w := ansi.StringWidth(s)
		if used > 0 {
			w += 2
		}
		if used+w > avail {
			break
		}
		parts = append(parts, s)
		used += w
	}
	hints := strings.Join(parts, "  ")
	gap := max(l.W-leftW-ansi.StringWidth(hints)-helpW, 0)
	return padAndPaint(left+strings.Repeat(" ", gap)+hints+help, l.W, t.Fg, t.ModalBg)
}

// ---------------------------------------------------------------------------
// Mouse on the main screen (no modal open)
// ---------------------------------------------------------------------------

func (m *Model) handleMainMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	l := m.layout()
	if msg.Action == tea.MouseActionPress {
		m.HeaderAC = nil
	}
	x, y := msg.X, msg.Y
	inSidebar := x < l.SidebarW
	inContent := x >= l.FullCX

	if inContent && y == l.TabRow {
		m.handleTabBarMouse(msg, x-l.CX, l.CW)
		return *m, nil
	}

	wheel := msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown ||
		msg.Button == tea.MouseButtonWheelLeft || msg.Button == tea.MouseButtonWheelRight
	if wheel {
		up := msg.Button == tea.MouseButtonWheelUp
		down := msg.Button == tea.MouseButtonWheelDown
		switch {
		case inSidebar && m.SideMode == "history":
			if up {
				m.moveHistory(-1)
			} else if down {
				m.moveHistory(1)
			}
		case inSidebar && y >= l.TreeTop && y < l.FooterRow:
			h := m.sidebarListHeight()
			if up && m.SidebarOffset > 0 {
				m.SidebarOffset--
				if m.SelectedIdx > m.SidebarOffset+h-1 {
					m.SelectedIdx = m.SidebarOffset + h - 1
					m.selectCurrentItem()
				}
			} else if down {
				if m.SidebarOffset < max(len(m.VisibleItems)-h, 0) {
					m.SidebarOffset++
				}
				if m.SelectedIdx < m.SidebarOffset {
					m.SelectedIdx = m.SidebarOffset
					m.selectCurrentItem()
				}
			}
		case inContent && y >= l.ReqTop && y < l.SepRow:
			scroll := &m.ReqScroll
			if m.IsEditingContent {
				scroll = &m.ContentScroll
			}
			if up && *scroll > 0 {
				*scroll--
			} else if down {
				*scroll++
			}
		case inContent && y >= l.RespTabsRow && y <= l.InfoRow:
			if up {
				m.RespScroll = max(m.RespScroll-2, 0)
			} else if down {
				m.RespScroll += 2
			}
		}
		return *m, nil
	}

	if msg.Action != tea.MouseActionPress || msg.Button != tea.MouseButtonLeft {
		return *m, nil
	}

	if y == l.FooterRow {
		if len(m.ACCandidates) > 0 {
			if x >= m.Width-18 {
				m.ACCandidates = nil
				m.ACSelectedIdx = 0
			} else {
				m.acceptAutocomplete()
			}
		}
		return *m, nil
	}

	if inSidebar {
		if y == l.SideTabsRow {
			_, ranges := m.sideTabsLine()
			if id := hitRange(ranges, x); id != "" && (id == "history") != (m.SideMode == "history") {
				m.toggleSideMode()
			}
			return *m, nil
		}
		if m.SideMode == "history" {
			if y >= l.TreeTop {
				m.openHistoryEntry(m.HistOffset + y - l.TreeTop)
			}
			return *m, nil
		}
		switch {
		case y == l.SideSearchRow:
			if m.Search == nil {
				m.openSearch()
			}
		case y >= l.TreeTop:
			m.clickTreeRow(y - l.TreeTop)
		}
		return *m, nil
	}
	if !inContent {
		return *m, nil
	}

	switch {
	case y == l.TopRow:
		_, ranges := m.topBarLine(l)
		switch hitRange(ranges, x) {
		case "collection":
			m.OpenCollectionPicker(false)
		case "env":
			m.openEnvironmentModal()
		}

	case y == l.URLRow && m.SelectedRequest != nil:
		_, ranges := m.urlBar(l)
		switch hitRange(ranges, x) {
		case "method":
			m.cycleMethod()
			m.IsEditingURL = false
			m.ACCandidates = nil
		case "send":
			if m.isSelectedRequestSending() {
				m.cancelCurrentRequest()
				return *m, nil
			}
			return *m, m.sendCurrentRequest()
		case "url":
			var urlStart, urlW int
			for _, r := range ranges {
				if r.id == "url" {
					urlStart, urlW = r.start, r.end-r.start
				}
			}
			if !m.IsEditingURL {
				m.IsEditingURL = true
				m.URLEditText = m.SelectedRequest.URL
				m.URLCursor = len(m.URLEditText)
			}
			start := urlViewStart(m.URLEditText, m.URLCursor, urlW-2)
			col := max(x-urlStart-1, 0) + start
			m.URLCursor = runeOffset(m.URLEditText, col)
			m.updateAutocomplete()
			m.StatusMsg = "Editing URL. [Enter/Esc] Done  [Ctrl+S] Save"
		}

	case y == l.ReqTabsRow && m.SelectedRequest != nil:
		_, ranges := m.reqTabsLine(l)
		switch id := hitRange(ranges, x); id {
		case "":
		case "curl-export":
			m.openCurlExportModal()
		case "curl-import":
			m.openCurlImportModal()
		default:
			m.IsEditingURL = false
			m.ACCandidates = nil
			m.ReqScroll = 0
			m.ActiveTab = id
			if m.IsEditingContent {
				m.startEditingContent()
			}
		}

	case y >= l.ReqTop && y < l.SepRow && m.SelectedRequest != nil:
		m.IsEditingURL = false
		m.ACCandidates = nil
		scroll := m.ContentScroll
		if !m.IsEditingContent {
			scroll = m.ReqScroll
			m.startEditingContent()
		}
		lines := strings.Split(m.ContentEditText, "\n")
		target := min(max(scroll+y-l.ReqTop, 0), len(lines)-1)
		offset := 0
		for i := 0; i < target; i++ {
			offset += len(lines[i]) + 1
		}
		m.ContentCursor = offset + runeOffset(lines[target], max(x-l.CX-1, 0))

	case y >= l.RespTop && y < l.InfoRow && m.ActiveRespTab == "body" && m.LastResponse != nil && !m.isSelectedRequestSending():
		lines := m.responseBodyLines(l.CW)
		m.toggleFoldAtRow(m.respScrollOffset(len(lines), l.RespH) + y - l.RespTop)

	case y == l.RespTabsRow:
		_, ranges := m.respTabsLine(l)
		if id := hitRange(ranges, x); id != "" {
			m.setRespTab(id)
		} else if m.LastResponse == nil {
			return *m, m.sendCurrentRequest()
		}
	}
	return *m, nil
}

func (m *Model) clickTreeRow(row int) {
	if m.Search != nil && len(m.VisibleItems) == 0 {
		return
	}
	idx := m.sidebarViewOffset() + row
	if idx < 0 || idx >= len(m.VisibleItems) {
		return
	}
	m.SelectedIdx = idx
	it := m.VisibleItems[idx]
	if m.Search != nil {
		m.acceptSearch()
		return
	}
	if it.Type == "folder" {
		m.lastSidebarClickTime = time.Time{}
		m.ExpandedFolders[it.Folder.ID] = !m.ExpandedFolders[it.Folder.ID]
		m.rebuildTree()
		return
	}
	now := time.Now()
	if m.lastSidebarClickIdx == idx && !m.lastSidebarClickTime.IsZero() && now.Sub(m.lastSidebarClickTime) <= doubleClickWindow {
		m.lastSidebarClickTime = time.Time{}
		m.openRequestTab(it.Request)
		return
	}
	m.lastSidebarClickIdx = idx
	m.lastSidebarClickTime = now
	m.selectCurrentItem()
}
