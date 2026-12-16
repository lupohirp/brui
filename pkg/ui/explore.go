package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

// Response explorer: find text in the body (f), filter JSON with a JSONPath
// expression ($), and fold JSON objects/arrays (click a line, z / Z).

type respExplore struct {
	resp      *bru.HTTPResponse
	collapsed map[int]bool // source lines (of the shown text) whose node is folded
	filter    string       // applied JSONPath
	filterErr string
	filterN   int // number of matches of a non-definite filter
	search    string
	match     int // current search match
	input     string
	inputKind string // "", "find" or "filter"
	rev       int    // bumped on every change: part of the body cache key
}

// explore returns the explorer state of the response on screen, creating a
// fresh one when the response changed.
func (m *Model) explore() *respExplore {
	if m.respEx == nil || m.respEx.resp != m.LastResponse {
		rev := 0
		if m.respEx != nil {
			rev = m.respEx.rev + 1
		}
		m.respEx = &respExplore{resp: m.LastResponse, collapsed: map[int]bool{}, rev: rev}
	}
	return m.respEx
}

// exploreView is the read-only variant used while rendering.
func (m Model) exploreView() *respExplore {
	if m.respEx != nil && m.respEx.resp == m.LastResponse {
		return m.respEx
	}
	return nil
}

func (e *respExplore) touch() { e.rev++ }

// jsonNode describes one line of pretty-printed JSON.
type jsonLine struct {
	closeAt  int // for a line that opens a non-empty object/array: its closing line
	children int
	isArray  bool
}

// jsonStructure finds, for each line opening an object or array, its closing
// line and its number of direct children.
func jsonStructure(src []string) map[int]jsonLine {
	out := map[int]jsonLine{}
	var stack []int
	indentOf := func(s string) int { return len(s) - len(strings.TrimLeft(s, " ")) }
	for i, line := range src {
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if t[0] == '}' || t[0] == ']' {
			if n := len(stack); n > 0 {
				open := stack[n-1]
				stack = stack[:n-1]
				jl := out[open]
				jl.closeAt = i
				out[open] = jl
			}
			continue
		}
		if len(stack) > 0 && indentOf(line) == indentOf(src[stack[len(stack)-1]])+2 {
			parent := stack[len(stack)-1]
			jl := out[parent]
			jl.children++
			out[parent] = jl
		}
		if strings.HasSuffix(t, "{") || strings.HasSuffix(t, "[") {
			out[i] = jsonLine{isArray: strings.HasSuffix(t, "[")}
			stack = append(stack, i)
		}
	}
	return out
}

// bodyText is the text shown in the Body tab: the pretty JSON (or its
// filtered part), or the raw body.
func bodyText(resp *bru.HTTPResponse, ex *respExplore) (string, bool) {
	body := resp.Body
	isJSON := false
	if resp.IsJSON {
		body, isJSON = prettyJSON(body)
	}
	if isJSON && ex != nil && ex.filter != "" && ex.filterErr == "" {
		if out, _, err := filterJSON(resp.Body, ex.filter); err == nil {
			body = out
		}
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	return strings.TrimRight(body, "\n"), isJSON
}

type searchHit struct{ line, start, end int } // byte offsets in the source line

func findHits(src []string, query string) []searchHit {
	q := strings.ToLower(query)
	if q == "" {
		return nil
	}
	var hits []searchHit
	for i, line := range src {
		low := strings.ToLower(line)
		if len(low) != len(line) { // case folding changed byte lengths: match exactly
			low, q = line, query
		}
		for off := 0; ; {
			j := strings.Index(low[off:], q)
			if j < 0 {
				break
			}
			hits = append(hits, searchHit{i, off + j, off + j + len(q)})
			off += j + len(q)
		}
	}
	return hits
}

// highlightSpans splits spans so the byte ranges of hits get a background.
func highlightSpans(spans []span, hits []searchHit, current int, t theme.Theme) []span {
	if len(hits) == 0 {
		return spans
	}
	type mark struct {
		start, end int
		bg, fg     string
	}
	var marks []mark
	for i, h := range hits {
		bg := t.Warn
		if i == current {
			bg = t.Accent
		}
		marks = append(marks, mark{h.start, h.end, bg, t.ModalBg})
	}
	var out []span
	pos := 0
	for _, s := range spans {
		text := s.text
		for text != "" {
			end := pos + len(text)
			cut := len(text)
			var mk *mark
			for i := range marks {
				mm := &marks[i]
				switch {
				case pos >= mm.start && pos < mm.end:
					mk = mm
					cut = min(cut, mm.end-pos)
				case mm.start > pos && mm.start < end:
					cut = min(cut, mm.start-pos)
				}
			}
			piece := s
			piece.text = text[:cut]
			if mk != nil {
				piece.bg, piece.color, piece.bold = mk.bg, mk.fg, true
			}
			out = append(out, piece)
			text = text[cut:]
			pos += cut
		}
	}
	return out
}

// renderExploredBody renders the body rows and, for each row, its source line.
func renderExploredBody(resp *bru.HTTPResponse, ex *respExplore, t theme.Theme, width int) ([]string, []int) {
	text, isJSON := bodyText(resp, ex)
	src := strings.Split(text, "\n")
	var structure map[int]jsonLine
	if isJSON {
		structure = jsonStructure(src)
	}
	var hits []searchHit
	current := -1
	if ex != nil && ex.search != "" {
		hits = findHits(src, ex.search)
		if len(hits) > 0 {
			current = ((ex.match % len(hits)) + len(hits)) % len(hits)
		}
	}
	hitsOn := map[int][]searchHit{}
	currentOn := map[int]int{}
	for i, h := range hits {
		if i == current {
			currentOn[h.line] = len(hitsOn[h.line])
		}
		hitsOn[h.line] = append(hitsOn[h.line], h)
	}

	numW := len(fmt.Sprint(len(src)))
	gutter := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Border))
	fold := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Subtext))
	textW := width - numW - 5 // " 12 ▾ " + text
	p := paletteFor(t)

	var out []string
	var rowSrc []int
	for i := 0; i < len(src); i++ {
		line := strings.ReplaceAll(src[i], "\t", "    ")
		var spans []span
		if isJSON {
			spans = jsonSpans(line, p)
		} else {
			spans = []span{{text: line, color: t.Fg}}
		}
		cur := -1
		if c, ok := currentOn[i]; ok {
			cur = c
		}
		spans = highlightSpans(spans, hitsOn[i], cur, t)

		marker := "  "
		next := i
		if jl, ok := structure[i]; ok && jl.closeAt > i {
			marker = "▾ "
			if ex != nil && ex.collapsed[i] {
				marker = "▸ "
				what := fmt.Sprintf("%d keys", jl.children)
				if jl.isArray {
					what = fmt.Sprintf("%d items", jl.children)
				}
				if jl.children == 1 {
					what = strings.TrimSuffix(what, "s")
				}
				closer := strings.TrimSpace(src[jl.closeAt])
				spans = append(spans, span{text: " … ", color: t.Subtext}, span{text: closer, color: p.punct}, span{text: "  " + what, color: t.Subtext})
				next = jl.closeAt
			}
		}
		for j, row := range wrapSpans(spans, textW) {
			num := strings.Repeat(" ", numW)
			mk := "  "
			if j == 0 {
				num = fmt.Sprintf("%*d", numW, i+1)
				mk = marker
			}
			out = append(out, " "+gutter.Render(num)+" "+fold.Render(mk)+renderSpans(row))
			rowSrc = append(rowSrc, i)
		}
		i = next
	}
	return out, rowSrc
}

// --- state changes ----------------------------------------------------------

func (m *Model) bodyRowSrc() []int {
	m.responseBodyLines(m.layout().CW)
	if m.bodyCache != nil {
		return m.bodyCache.rowSrc
	}
	return nil
}

// toggleFoldAtRow folds/unfolds the JSON node drawn on body row r.
func (m *Model) toggleFoldAtRow(r int) bool {
	rows := m.bodyRowSrc()
	if r < 0 || r >= len(rows) || m.LastResponse == nil {
		return false
	}
	ex := m.explore()
	text, isJSON := bodyText(m.LastResponse, ex)
	if !isJSON {
		return false
	}
	line := rows[r]
	if jl, ok := jsonStructure(strings.Split(text, "\n"))[line]; !ok || jl.closeAt <= line {
		return false
	}
	ex.collapsed[line] = !ex.collapsed[line]
	ex.touch()
	return true
}

// foldAll collapses every node below the top level (on) or expands all.
func (m *Model) foldAll(on bool) {
	if m.LastResponse == nil {
		return
	}
	ex := m.explore()
	ex.collapsed = map[int]bool{}
	if on {
		text, isJSON := bodyText(m.LastResponse, ex)
		if !isJSON {
			m.StatusMsg = "Folding works on JSON responses"
			return
		}
		src := strings.Split(text, "\n")
		for line, jl := range jsonStructure(src) {
			if line > 0 && jl.closeAt > line {
				ex.collapsed[line] = true
			}
		}
		m.StatusMsg = "JSON folded (click a line to open it)"
	} else {
		m.StatusMsg = "JSON expanded"
	}
	ex.touch()
	m.RespScroll = 0
}

// revealMatch unfolds the nodes hiding the current match and scrolls to it.
func (m *Model) revealMatch() {
	ex := m.explore()
	text, isJSON := bodyText(m.LastResponse, ex)
	src := strings.Split(text, "\n")
	hits := findHits(src, ex.search)
	if len(hits) == 0 {
		return
	}
	ex.match = ((ex.match % len(hits)) + len(hits)) % len(hits)
	line := hits[ex.match].line
	if isJSON {
		for open, jl := range jsonStructure(src) {
			if open < line && jl.closeAt >= line && ex.collapsed[open] {
				delete(ex.collapsed, open)
			}
		}
	}
	ex.touch()
	for r, sl := range m.bodyRowSrc() {
		if sl == line {
			h := m.layout().RespH
			m.RespScroll = max(r-h/3, 0)
			return
		}
	}
}

func (m *Model) startExploreInput(kind string) {
	if m.LastResponse == nil {
		m.StatusMsg = "Send the request first"
		return
	}
	ex := m.explore()
	if kind == "filter" && !m.LastResponse.IsJSON {
		m.StatusMsg = "JSONPath filters work on JSON responses"
		return
	}
	m.setRespTab("body")
	ex.inputKind = kind
	ex.input = ex.search
	if kind == "filter" {
		ex.input = ex.filter
		if ex.input == "" {
			ex.input = "$."
		}
	}
	ex.touch()
}

func (m *Model) applyFilter(expr string) {
	ex := m.explore()
	ex.filter, ex.filterErr, ex.filterN = strings.TrimSpace(expr), "", 0
	ex.collapsed = map[int]bool{}
	if ex.filter == "$" {
		ex.filter = ""
	}
	if ex.filter != "" {
		_, n, err := filterJSON(m.LastResponse.Body, ex.filter)
		if err != nil {
			ex.filterErr = err.Error()
			m.StatusMsg = "JSONPath: " + err.Error()
		} else {
			ex.filterN = n
			m.StatusMsg = fmt.Sprintf("Filter applied: %d match(es)", n)
		}
	} else {
		m.StatusMsg = "Filter cleared"
	}
	ex.touch()
	m.RespScroll = 0
}

func (m *Model) handleExploreInputKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	ex := m.explore()
	find := ex.inputKind == "find"
	switch msg.String() {
	case "esc":
		if find {
			ex.search = ""
		}
		ex.inputKind = ""
		ex.touch()
		return *m, nil
	case "enter":
		if find {
			if ex.search != ex.input {
				ex.search, ex.match = ex.input, 0
			} else {
				ex.match++
			}
			m.revealMatch()
			return *m, nil
		}
		ex.inputKind = ""
		m.applyFilter(ex.input)
		return *m, nil
	case "down", "ctrl+n", "tab":
		if find {
			ex.search = ex.input
			ex.match++
			m.revealMatch()
		}
		return *m, nil
	case "up", "ctrl+p", "shift+tab":
		if find {
			ex.search = ex.input
			ex.match--
			m.revealMatch()
		}
		return *m, nil
	case "backspace":
		if r := []rune(ex.input); len(r) > 0 {
			ex.input = string(r[:len(r)-1])
		}
	case "ctrl+u":
		ex.input = ""
	default:
		switch msg.Type {
		case tea.KeyRunes:
			ex.input += string(msg.Runes)
		case tea.KeySpace:
			ex.input += " "
		default:
			return *m, nil
		}
	}
	if find { // incremental search
		ex.search, ex.match = ex.input, 0
		m.revealMatch()
	}
	ex.touch()
	return *m, nil
}

// exploreInfo is the explorer part of the info bar: the input being typed or
// the filter/search in effect.
func (m Model) exploreInfo(bar lipgloss.Style) (string, bool) {
	ex := m.exploreView()
	if ex == nil {
		return "", false
	}
	t := m.Theme
	acc := bar.Foreground(lipgloss.Color(t.Accent)).Bold(true)
	sub := bar.Foreground(lipgloss.Color(t.Subtext))
	fg := bar.Foreground(lipgloss.Color(t.Fg))
	cursor := lipgloss.NewStyle().Background(lipgloss.Color(t.Accent)).Render(" ")
	count := func() string {
		text, _ := bodyText(m.LastResponse, ex)
		n := len(findHits(strings.Split(text, "\n"), ex.search))
		if n == 0 {
			return bar.Foreground(lipgloss.Color(t.Error)).Render("  no matches")
		}
		return sub.Render(fmt.Sprintf("  %d/%d", ((ex.match%n)+n)%n+1, n))
	}
	switch ex.inputKind {
	case "find":
		s := acc.Render(" Find ") + fg.Render(ex.input) + cursor
		if ex.search != "" {
			s += count()
		}
		return s + sub.Render("   Enter/↓ next  ↑ previous  Esc close"), true
	case "filter":
		return acc.Render(" JSONPath ") + fg.Render(ex.input) + cursor + sub.Render("   Enter apply (empty clears)  Esc cancel"), true
	}
	var parts []string
	if ex.filter != "" {
		if ex.filterErr != "" {
			parts = append(parts, bar.Foreground(lipgloss.Color(t.Error)).Render(" filter "+ex.filter+": "+ex.filterErr))
		} else {
			parts = append(parts, acc.Render(" filter ")+fg.Render(ex.filter))
		}
	}
	if ex.search != "" {
		parts = append(parts, acc.Render(" find ")+fg.Render(ex.search)+count())
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, sub.Render("  ·")), true
}
