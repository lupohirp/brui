package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

// Response history (sidebar "History", H) and request timing (Trace tab).

func (m Model) historyEntries() []bru.HistoryEntry {
	if m.History == nil || m.Coll == nil || m.Coll.Path == "" {
		return nil
	}
	return m.History.List(m.Coll.Path)
}

// recordHistory stores a response of req in the collection's history.
func (m *Model) recordHistory(req *bru.BrunoRequest, resp *bru.HTTPResponse) {
	if m.History == nil || m.Coll == nil || m.Coll.Path == "" || resp == nil {
		return
	}
	e := bru.HistoryEntry{Time: time.Now(), URL: resp.URL, Response: resp}
	if req != nil {
		e.RequestName, e.RequestFile, e.Method = req.Name, req.FilePath, string(req.Method)
		if e.URL == "" {
			e.URL = bru.BuildURL(req, m.Coll)
		}
	}
	if err := m.History.Add(m.Coll.Path, e); err != nil {
		m.StatusMsg += "  |  history not saved: " + err.Error()
	}
	if m.SideMode == "history" {
		m.HistIdx, m.HistOffset = 0, 0
	}
}

func (m *Model) toggleSideMode() {
	if m.SideMode == "history" {
		m.SideMode = ""
		m.StatusMsg = "Requests"
		return
	}
	if m.Search != nil {
		m.cancelSearch()
	}
	m.SideMode = "history"
	m.HistIdx, m.HistOffset = 0, 0
	n := len(m.historyEntries())
	switch {
	case m.History == nil || m.Coll == nil || m.Coll.Path == "":
		m.StatusMsg = "History is kept for collections opened from disk"
	case n == 0:
		m.StatusMsg = "No responses yet: send a request and it shows up here"
	default:
		m.StatusMsg = fmt.Sprintf("History: %d responses — Enter opens one, H back to requests", n)
	}
}

func (m *Model) moveHistory(d int) {
	n := len(m.historyEntries())
	if n == 0 {
		return
	}
	m.HistIdx = min(max(m.HistIdx+d, 0), n-1)
	h := m.layout().TreeH
	if m.HistIdx < m.HistOffset {
		m.HistOffset = m.HistIdx
	}
	if m.HistIdx >= m.HistOffset+h {
		m.HistOffset = m.HistIdx - h + 1
	}
}

// findRequestFor finds the collection request a history entry came from.
func (m Model) findRequestFor(e bru.HistoryEntry) *bru.BrunoRequest {
	var byName *bru.BrunoRequest
	for _, r := range allRequestsWithPath(m.Coll) {
		if e.RequestFile != "" && r.req.FilePath == e.RequestFile {
			return r.req
		}
		if byName == nil && r.req.Name == e.RequestName && string(r.req.Method) == e.Method {
			byName = r.req
		}
	}
	return byName
}

// openHistoryEntry shows the stored response, in its request's tab when the
// request still exists.
func (m *Model) openHistoryEntry(idx int) {
	list := m.historyEntries()
	if idx < 0 || idx >= len(list) {
		return
	}
	m.HistIdx = idx
	e := list[idx]
	resp := *e.Response
	when := e.Time.Local().Format("15:04:05")
	if req := m.findRequestFor(e); req != nil {
		m.openRequestTab(req)
		m.applyResponseToRequest(req, &resp)
		m.StatusMsg = fmt.Sprintf("History: response of %s at %s", when, e.Time.Local().Format("02 Jan"))
	} else {
		m.commitPendingEdits()
		m.saveActiveTabState()
		m.ActiveTabIdx = -1
		m.SelectedRequest = nil
		m.LastResponse = &resp
		m.RespScroll = 0
		m.StatusMsg = fmt.Sprintf("History: %s %s at %s (request no longer in the collection)", e.Method, e.RequestName, when)
	}
	if e.Truncated {
		m.StatusMsg += "  |  body cut to 256 KB"
	}
	m.syncTabScroll()
}

func (m *Model) clearHistory() {
	if m.History == nil || m.Coll == nil || m.Coll.Path == "" {
		return
	}
	if err := m.History.Clear(m.Coll.Path); err != nil {
		m.StatusMsg = "Could not clear history: " + err.Error()
		return
	}
	m.HistIdx, m.HistOffset = 0, 0
	m.StatusMsg = "History cleared"
}

// sideTabsLine is "Requests n   History m"; ranges "requests" and "history".
func (m Model) sideTabsLine() (string, []tabRange) {
	t := m.Theme
	reqs := len(allRequestsWithPath(m.Coll))
	hist := len(m.historyEntries())
	labels := []struct{ id, label string }{{"requests", "Requests"}, {"history", "History"}}
	counts := []int{reqs, hist}
	var sb strings.Builder
	var ranges []tabRange
	x := 1
	sb.WriteString(" ")
	for i, lb := range labels {
		active := (lb.id == "history") == (m.SideMode == "history")
		st := m.fg(t.Subtext)
		if active {
			st = m.fg(t.Accent).Bold(true).Underline(true)
		}
		seg := st.Render(lb.label) + m.fg(t.Subtext).Render(fmt.Sprintf(" %d", counts[i]))
		w := ansi.StringWidth(lb.label) + 1 + len(fmt.Sprint(counts[i]))
		ranges = append(ranges, tabRange{id: lb.id, start: x, end: x + w})
		sb.WriteString(seg + "   ")
		x += w + 3
	}
	return sb.String(), ranges
}

func (m Model) historyRows(l screenLayout, width int, line func(string) string, selLine func(string) string) []string {
	t := m.Theme
	list := m.historyEntries()
	var rows []string
	if len(list) == 0 {
		return []string{line(m.fg(t.Subtext).Render("  No responses yet"))}
	}
	now := time.Now()
	for r := 0; r < l.TreeH; r++ {
		i := m.HistOffset + r
		if i >= len(list) {
			break
		}
		e := list[i]
		selected := i == m.HistIdx
		bgOpt := func(s lipgloss.Style) lipgloss.Style {
			if selected {
				return s.Background(lipgloss.Color(t.Selection))
			}
			return s
		}
		when := e.Time.Local().Format("15:04")
		if now.Sub(e.Time) > 20*time.Hour {
			when = e.Time.Local().Format("02/01")
		}
		status := "ERR"
		col := t.Error
		if e.Response != nil {
			status = fmt.Sprint(e.Response.Status)
			col = m.statusColor(e.Response.Status)
		}
		left := " " + bgOpt(lipgloss.NewStyle().Foreground(theme.MethodColor(e.Method, t)).Bold(true)).Render(methodAbbrev(e.Method)) +
			" " + bgOpt(m.fg(col).Bold(true)).Render(status) + " "
		nameFg := t.Fg
		if selected {
			nameFg = t.SelectionFg
		}
		right := bgOpt(m.fg(t.Subtext)).Render(" " + when)
		nameW := max(width-ansi.StringWidth(left)-ansi.StringWidth(right), 1)
		name := bgOpt(m.fg(nameFg)).Render(ansi.Truncate(e.RequestName, nameW, "…"))
		gap := max(nameW-ansi.StringWidth(e.RequestName), 0)
		s := left + name + bgOpt(lipgloss.NewStyle()).Render(strings.Repeat(" ", gap)) + right
		if selected {
			rows = append(rows, selLine(s))
		} else {
			rows = append(rows, line(s))
		}
	}
	return rows
}

// --- Trace tab --------------------------------------------------------------

func fmtMs(v float64) string {
	switch {
	case v >= 1000:
		return fmt.Sprintf("%.2f s", v/1000)
	case v >= 100:
		return fmt.Sprintf("%.0f ms", v)
	default:
		return fmt.Sprintf("%.1f ms", v)
	}
}

func (m Model) traceLines(width int) []string {
	t := m.Theme
	sub := m.fg(t.Subtext)
	r := m.LastResponse
	if r == nil {
		return []string{sub.Render(" Send the request to see its timing.")}
	}
	tm := r.Timing
	if tm == nil {
		return []string{sub.Render(" No timing recorded for this response.")}
	}
	phases := []struct {
		name  string
		ms    float64
		color string
		skip  string
	}{
		{"DNS lookup", tm.DNSMs, t.Put, "—"},
		{"TCP connect", tm.ConnectMs, t.Patch, "—"},
		{"TLS handshake", tm.TLSMs, t.Post, "—"},
		{"Waiting (TTFB)", tm.WaitMs, t.Get, ""},
		{"Download", tm.DownloadMs, t.Accent, ""},
	}
	if tm.Reused {
		phases[0].skip, phases[1].skip, phases[2].skip = "reused", "reused", "reused"
	}
	barW := max(width-30, 10)
	total := max(tm.TotalMs, 0.001)
	var out []string
	out = append(out, " "+m.fg(t.Accent).Bold(true).Render("Timing")+sub.Render("  (last hop)"))
	offset := tm.TotalMs - tm.DNSMs - tm.ConnectMs - tm.TLSMs - tm.WaitMs - tm.DownloadMs // redirects, queueing
	offset = max(offset, 0)
	pos := offset
	for _, p := range phases {
		val := fmtMs(p.ms)
		if p.ms == 0 && p.skip != "" {
			val = p.skip
		}
		start := int(pos / total * float64(barW))
		n := int(p.ms/total*float64(barW) + 0.5)
		if p.ms > 0 && n == 0 {
			n = 1
		}
		start = min(start, barW-n)
		bar := strings.Repeat(" ", max(start, 0)) + m.fg(p.color).Render(strings.Repeat("█", n))
		out = append(out, fmt.Sprintf(" %-15s%10s  ", p.name, val)+bar)
		pos += p.ms
	}
	out = append(out, " "+lipgloss.NewStyle().Bold(true).Render(fmt.Sprintf("%-15s%10s", "Total", fmtMs(tm.TotalMs))))
	out = append(out, "")

	conn := "new connection"
	if tm.Reused {
		conn = "reused connection"
	}
	info := []string{conn}
	for _, s := range []string{tm.RemoteAddr, tm.Protocol, tm.TLSVersion} {
		if s != "" {
			info = append(info, s)
		}
	}
	kv := func(k, v string) string { return " " + sub.Render(fmt.Sprintf("%-15s", k)) + v }
	out = append(out, kv("Connection", strings.Join(info, " · ")))
	if tm.Redirects > 0 {
		out = append(out, kv("Redirects", fmt.Sprint(tm.Redirects)))
	}
	if r.URL != "" {
		out = append(out, kv("URL", ansi.Truncate(r.URL, max(width-17, 10), "…")))
	}
	out = append(out, kv("Size", humanSize(r.SizeBytes)))
	return out
}
