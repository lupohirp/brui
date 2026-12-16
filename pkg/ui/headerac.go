package ui

import (
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Header autocomplete: while editing the Headers tab, a dropdown under the
// cursor suggests header names (with a short description) and, after the
// colon, common values for that header. Tab/Enter accepts, ↑/↓ moves,
// Esc closes the dropdown.

type headerSuggestion struct{ text, desc string }

var commonHeaders = []headerSuggestion{
	{"Accept", "media types the client accepts"},
	{"Accept-Encoding", "compressions the client accepts"},
	{"Accept-Language", "preferred languages"},
	{"Access-Control-Request-Headers", "CORS preflight: headers to be sent"},
	{"Access-Control-Request-Method", "CORS preflight: method to be used"},
	{"Authorization", "credentials (Bearer, Basic…)"},
	{"Cache-Control", "caching directives"},
	{"Connection", "keep the connection open or close it"},
	{"Content-Disposition", "inline or attachment, file name"},
	{"Content-Encoding", "compression of the body"},
	{"Content-Language", "language of the body"},
	{"Content-Length", "size of the body in bytes"},
	{"Content-Type", "media type of the body"},
	{"Cookie", "cookies to send"},
	{"Date", "date the message was sent"},
	{"Expect", "expectations, e.g. 100-continue"},
	{"Forwarded", "client info added by proxies"},
	{"From", "e-mail of the user agent's owner"},
	{"Host", "host and port of the server"},
	{"Idempotency-Key", "makes a retried request safe"},
	{"If-Match", "only if the ETag matches"},
	{"If-Modified-Since", "only if changed since a date"},
	{"If-None-Match", "only if the ETag differs"},
	{"If-Range", "range only if unchanged"},
	{"If-Unmodified-Since", "only if unchanged since a date"},
	{"Origin", "origin of a cross-site request"},
	{"Pragma", "legacy cache control"},
	{"Prefer", "preferred server behaviour"},
	{"Proxy-Authorization", "credentials for a proxy"},
	{"Range", "request part of the resource"},
	{"Referer", "page that linked here"},
	{"TE", "accepted transfer encodings"},
	{"Traceparent", "W3C trace context"},
	{"Upgrade", "switch protocol"},
	{"User-Agent", "client software"},
	{"Via", "proxies the request went through"},
	{"X-API-Key", "API key"},
	{"X-Correlation-ID", "id to correlate logs"},
	{"X-Forwarded-For", "original client IP"},
	{"X-Forwarded-Host", "original Host"},
	{"X-Forwarded-Proto", "original protocol"},
	{"X-Request-ID", "unique id of the request"},
	{"X-Requested-With", "marks AJAX requests"},
}

var mediaTypes = []headerSuggestion{
	{"application/json", ""}, {"application/xml", ""}, {"application/x-www-form-urlencoded", ""},
	{"multipart/form-data", ""}, {"text/plain", ""}, {"text/html", ""}, {"application/octet-stream", ""}, {"*/*", ""},
}

var commonHeaderValues = map[string][]headerSuggestion{
	"accept":           mediaTypes,
	"content-type":     mediaTypes,
	"accept-encoding":  {{"gzip, deflate, br", ""}, {"gzip", ""}, {"identity", "no compression"}},
	"accept-language":  {{"it-IT,it;q=0.9,en;q=0.8", ""}, {"en-US,en;q=0.9", ""}},
	"authorization":    {{"Bearer {{access_token}}", "token from a variable"}, {"Basic ", "base64(user:password)"}},
	"cache-control":    {{"no-cache", ""}, {"no-store", ""}, {"max-age=0", ""}},
	"connection":       {{"keep-alive", ""}, {"close", ""}},
	"prefer":           {{"return=representation", ""}, {"return=minimal", ""}, {"respond-async", ""}},
	"x-requested-with": {{"XMLHttpRequest", ""}},
	"expect":           {{"100-continue", ""}},
	"pragma":           {{"no-cache", ""}},
}

type headerACState struct {
	items []headerSuggestion
	sel   int
	start int  // byte offset in ContentEditText of the text being completed
	value bool // completing a value (after the colon)
}

// curLineBounds returns the start of the cursor's line and the cursor column
// (bytes) in ContentEditText.
func (m Model) curLineBounds() (lineStart, col int) {
	cur := min(max(m.ContentCursor, 0), len(m.ContentEditText))
	lineStart = strings.LastIndex(m.ContentEditText[:cur], "\n") + 1
	return lineStart, cur - lineStart
}

func (m *Model) updateHeaderAC() {
	m.HeaderAC = nil
	if !m.IsEditingContent || m.ActiveTab != "headers" {
		return
	}
	lineStart, col := m.curLineBounds()
	before := m.ContentEditText[lineStart : lineStart+col]
	trimmed := strings.TrimLeft(before, " \t")
	if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "//") {
		return
	}
	if name, val, ok := strings.Cut(before, ":"); ok {
		key := strings.ToLower(strings.TrimSpace(name))
		typed := strings.TrimLeft(val, " ")
		var items []headerSuggestion
		for _, s := range commonHeaderValues[key] {
			if strings.HasPrefix(strings.ToLower(s.text), strings.ToLower(typed)) && s.text != typed {
				items = append(items, s)
			}
		}
		if len(items) == 0 {
			return
		}
		m.HeaderAC = &headerACState{items: items, start: lineStart + col - len(typed), value: true}
		return
	}
	if trimmed == "" {
		return
	}
	low := strings.ToLower(trimmed)
	var prefix, contains []headerSuggestion
	for _, h := range commonHeaders {
		hl := strings.ToLower(h.text)
		switch {
		case hl == low:
		case strings.HasPrefix(hl, low):
			prefix = append(prefix, h)
		case strings.Contains(hl, low):
			contains = append(contains, h)
		}
	}
	sort.SliceStable(prefix, func(a, b int) bool { return len(prefix[a].text) < len(prefix[b].text) })
	items := append(prefix, contains...)
	if len(items) == 0 {
		return
	}
	m.HeaderAC = &headerACState{items: items, start: lineStart + col - len(trimmed)}
}

func (m *Model) acceptHeaderAC() {
	ac := m.HeaderAC
	if ac == nil || ac.sel >= len(ac.items) {
		return
	}
	text := ac.items[ac.sel].text
	if !ac.value {
		text += ": "
	}
	m.ContentEditText = m.ContentEditText[:ac.start] + text + m.ContentEditText[m.ContentCursor:]
	m.ContentCursor = ac.start + len(text)
	m.saveTabContent()
	m.HeaderAC = nil
	if !ac.value {
		m.updateHeaderAC() // straight on to the values
	}
}

// handleHeaderACKeys handles the dropdown keys; it reports whether it did.
func (m *Model) handleHeaderACKeys(msg tea.KeyMsg) bool {
	ac := m.HeaderAC
	if ac == nil {
		return false
	}
	switch msg.String() {
	case "up", "ctrl+p":
		ac.sel = (ac.sel - 1 + len(ac.items)) % len(ac.items)
	case "down", "ctrl+n":
		ac.sel = (ac.sel + 1) % len(ac.items)
	case "tab", "enter":
		m.acceptHeaderAC()
	case "esc":
		m.HeaderAC = nil
	default:
		return false
	}
	return true
}

const headerACRows = 6

// headerACBox renders the dropdown and where to draw it.
func (m Model) headerACBox(l screenLayout) (box string, row, col int, ok bool) {
	ac := m.HeaderAC
	if ac == nil || !m.IsEditingContent {
		return "", 0, 0, false
	}
	curRow, curCol := m.contentCursorScreen(l)
	if curRow < 0 {
		return "", 0, 0, false
	}
	t := m.Theme
	nameW, descW := 0, 0
	for _, it := range ac.items {
		nameW = max(nameW, ansi.StringWidth(it.text))
		descW = max(descW, ansi.StringWidth(it.desc))
	}
	w := min(nameW+2+descW+2, l.CW-2)
	first := max(ac.sel-headerACRows+1, 0)
	var lines []string
	for i := first; i < len(ac.items) && i < first+headerACRows; i++ {
		it := ac.items[i]
		bg, fg := t.Surface, t.Fg
		if i == ac.sel {
			bg, fg = t.Selection, t.SelectionFg
		}
		st := lipgloss.NewStyle().Background(lipgloss.Color(bg))
		s := st.Foreground(lipgloss.Color(fg)).Bold(i == ac.sel).Render(" "+it.text+strings.Repeat(" ", nameW-ansi.StringWidth(it.text))) +
			st.Foreground(lipgloss.Color(t.Subtext)).Render(" "+it.desc)
		lines = append(lines, padAndPaint(ansi.Truncate(s, w, "…"), w, fg, bg))
	}
	row = curRow + 1
	if row+len(lines) > l.SepRow+l.RespH { // no room below: open upwards
		row = curRow - len(lines)
	}
	col = min(max(curCol-ansi.StringWidth(m.ContentEditText[ac.start:m.ContentCursor]), l.CX), m.Width-w)
	return strings.Join(lines, "\n"), row, max(col, 0), true
}

// contentCursorScreen is the screen cell of the content-edit cursor (rows
// are drawn as " " + line from column CX).
func (m Model) contentCursorScreen(l screenLayout) (row, col int) {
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
	} else if curLine >= offset+l.ReqH {
		offset = curLine - l.ReqH + 1
	}
	r := curLine - max(offset, 0)
	if r < 0 || r >= l.ReqH {
		return -1, 0
	}
	return l.ReqTop + r, l.CX + 1 + ansi.StringWidth(raw[curLine][:curCol])
}
