package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

// Open request tabs: a single-row tab strip above the request pane holding
// every opened request with its own response, inner tab selection, and scroll
// offsets.

const (
	tabBarH         = 1
	maxTabNameWidth = 18
)

// RequestTab preserves per-request UI state across tab switches.
type RequestTab struct {
	Request       *bru.BrunoRequest
	ActiveTab     string            // "headers", "params", "body", "auth", "docs"
	ActiveRespTab string            // "body", "headers", "console", "cookies"
	LastResponse  *bru.HTTPResponse // last HTTP response received for this request
	ReqScroll     int
	RespScroll    int
}

func newRequestTab(req *bru.BrunoRequest) *RequestTab {
	return &RequestTab{
		Request:       req,
		ActiveTab:     "headers",
		ActiveRespTab: "body",
	}
}

// findTab returns the index of req in m.OpenTabs, or -1 if not open.
func (m Model) findTab(req *bru.BrunoRequest) int {
	if req == nil {
		return -1
	}
	for i, t := range m.OpenTabs {
		if t.Request == req {
			return i
		}
	}
	if req.FilePath != "" {
		for i, t := range m.OpenTabs {
			if t.Request != nil && t.Request.FilePath == req.FilePath {
				return i
			}
		}
	}
	if req.ID != "" {
		for i, t := range m.OpenTabs {
			if t.Request != nil && t.Request.ID == req.ID {
				return i
			}
		}
	}
	return -1
}

// saveActiveTabState snapshots the model's live request/response view state
// back into the currently active RequestTab.
func (m *Model) saveActiveTabState() {
	if m.ActiveTabIdx < 0 || m.ActiveTabIdx >= len(m.OpenTabs) {
		return
	}
	t := m.OpenTabs[m.ActiveTabIdx]
	if t.Request != m.SelectedRequest {
		return
	}
	t.ActiveTab = m.ActiveTab
	t.ActiveRespTab = m.ActiveRespTab
	t.LastResponse = m.LastResponse
	t.ReqScroll = m.ReqScroll
	t.RespScroll = m.RespScroll
}

// loadTabState restores tab idx into the model's live fields.
func (m *Model) loadTabState(idx int) {
	if idx < 0 || idx >= len(m.OpenTabs) {
		m.ActiveTabIdx = -1
		m.SelectedRequest = nil
		m.LastResponse = nil
		m.ReqScroll = 0
		m.RespScroll = 0
		return
	}
	t := m.OpenTabs[idx]
	m.ActiveTabIdx = idx
	m.SelectedRequest = t.Request
	if t.ActiveTab != "" {
		m.ActiveTab = t.ActiveTab
	} else {
		m.ActiveTab = "headers"
	}
	if t.ActiveRespTab != "" {
		m.ActiveRespTab = t.ActiveRespTab
	} else {
		m.ActiveRespTab = "body"
	}
	m.LastResponse = t.LastResponse
	m.ReqScroll = t.ReqScroll
	m.RespScroll = t.RespScroll
	if m.ActiveRespTab == "console" {
		m.scrollConsoleToEnd()
	}
	m.syncTabScroll()
}

// openRequestTab opens req in a tab (or activates its existing tab), saving
// any state on the previously active tab. If req was already being previewed,
// its current sub-tabs and scroll offsets are carried into the new tab.
func (m *Model) openRequestTab(req *bru.BrunoRequest) {
	if req == nil {
		return
	}
	wasPreviewing := m.SelectedRequest == req && m.findTab(req) < 0
	if m.SelectedRequest != nil && m.SelectedRequest != req {
		m.commitPendingEdits()
	}
	m.saveActiveTabState()

	if idx := m.findTab(req); idx >= 0 {
		m.loadTabState(idx)
		return
	}

	tab := newRequestTab(req)
	if wasPreviewing {
		if m.ActiveTab != "" {
			tab.ActiveTab = m.ActiveTab
		}
		if m.ActiveRespTab != "" {
			tab.ActiveRespTab = m.ActiveRespTab
		}
		tab.LastResponse = m.LastResponse
		tab.ReqScroll = m.ReqScroll
		tab.RespScroll = m.RespScroll
	}
	m.OpenTabs = append(m.OpenTabs, tab)
	m.loadTabState(len(m.OpenTabs) - 1)
}

// previewRequest displays req in the request/response panes without opening a
// new tab. If req already has an open tab, that existing tab is activated.
func (m *Model) previewRequest(req *bru.BrunoRequest) {
	if req == nil {
		return
	}
	if m.SelectedRequest != nil && m.SelectedRequest != req {
		m.commitPendingEdits()
	}
	m.saveActiveTabState()

	if idx := m.findTab(req); idx >= 0 {
		m.loadTabState(idx)
		return
	}

	m.ActiveTabIdx = -1
	m.SelectedRequest = req
	m.ActiveTab = "headers"
	m.ActiveRespTab = "body"
	m.LastResponse = nil
	m.ReqScroll = 0
	m.RespScroll = 0
}

// switchToTab activates the tab at idx and keeps the sidebar selection in sync.
func (m *Model) switchToTab(idx int) {
	if idx < 0 || idx >= len(m.OpenTabs) {
		return
	}
	if idx == m.ActiveTabIdx && m.SelectedRequest == m.OpenTabs[idx].Request {
		m.syncTabScroll()
		return
	}
	m.commitPendingEdits()
	m.saveActiveTabState()
	m.loadTabState(idx)
	m.syncSidebarToRequest(m.SelectedRequest)
}

// nextTab cycles forward through open request tabs.
func (m *Model) nextTab() {
	if len(m.OpenTabs) == 0 {
		return
	}
	if m.ActiveTabIdx < 0 {
		m.switchToTab(0)
		return
	}
	if len(m.OpenTabs) == 1 {
		return
	}
	next := (m.ActiveTabIdx + 1) % len(m.OpenTabs)
	m.switchToTab(next)
}

// prevTab cycles backward through open request tabs.
func (m *Model) prevTab() {
	if len(m.OpenTabs) == 0 {
		return
	}
	if m.ActiveTabIdx < 0 {
		m.switchToTab(len(m.OpenTabs) - 1)
		return
	}
	if len(m.OpenTabs) == 1 {
		return
	}
	prev := (m.ActiveTabIdx - 1 + len(m.OpenTabs)) % len(m.OpenTabs)
	m.switchToTab(prev)
}

// closeActiveTab closes the currently active request tab, if any.
func (m *Model) closeActiveTab() {
	if m.ActiveTabIdx < 0 || m.ActiveTabIdx >= len(m.OpenTabs) {
		return
	}
	m.closeTab(m.ActiveTabIdx)
}

// closeTab removes the tab at idx and activates a neighboring tab when closing
// the active one.
func (m *Model) closeTab(idx int) {
	if idx < 0 || idx >= len(m.OpenTabs) {
		return
	}
	closingActive := idx == m.ActiveTabIdx
	if closingActive {
		m.commitPendingEdits()
	} else {
		m.saveActiveTabState()
	}

	closedName := ""
	if m.OpenTabs[idx].Request != nil {
		closedName = m.OpenTabs[idx].Request.Name
	}

	m.OpenTabs = append(m.OpenTabs[:idx], m.OpenTabs[idx+1:]...)

	if len(m.OpenTabs) == 0 {
		m.ActiveTabIdx = -1
		m.TabScroll = 0
		m.SelectedRequest = nil
		m.LastResponse = nil
		m.ReqScroll = 0
		m.RespScroll = 0
		m.StatusMsg = "All tabs closed"
		return
	}

	if idx < m.ActiveTabIdx {
		m.ActiveTabIdx--
		m.syncTabScroll()
	} else if closingActive {
		nextIdx := idx
		if nextIdx >= len(m.OpenTabs) {
			nextIdx = len(m.OpenTabs) - 1
		}
		m.loadTabState(nextIdx)
		m.syncSidebarToRequest(m.SelectedRequest)
	} else {
		m.syncTabScroll()
	}

	if closedName != "" {
		m.StatusMsg = fmt.Sprintf("Closed tab: %s", closedName)
	}
}

// closeOtherTabs closes every open tab except the currently active one.
func (m *Model) closeOtherTabs() {
	if len(m.OpenTabs) <= 1 || m.ActiveTabIdx < 0 || m.ActiveTabIdx >= len(m.OpenTabs) {
		return
	}
	m.saveActiveTabState()
	active := m.OpenTabs[m.ActiveTabIdx]
	m.OpenTabs = []*RequestTab{active}
	m.ActiveTabIdx = 0
	m.TabScroll = 0
	m.StatusMsg = "Closed other tabs"
}

// syncSidebarToRequest highlights req in the explorer tree when visible.
func (m *Model) syncSidebarToRequest(req *bru.BrunoRequest) {
	if req == nil || m.Search != nil {
		return
	}
	for i, it := range m.VisibleItems {
		if it.Type == "request" && it.Request == req {
			m.SelectedIdx = i
			m.syncSidebarOffset()
			return
		}
	}
}

// applyResponseToRequest stores resp on the tab belonging to req (whether it
// is active or in the background) and updates the live response pane when req
// is currently displayed.
func (m *Model) applyResponseToRequest(req *bru.BrunoRequest, resp *bru.HTTPResponse) {
	if idx := m.findTab(req); idx >= 0 {
		m.OpenTabs[idx].LastResponse = resp
		m.OpenTabs[idx].RespScroll = 0
	}
	if req == nil || m.SelectedRequest == req {
		m.LastResponse = resp
		m.RespScroll = 0
	}
}

// isSelectedRequestSending reports whether the spinner should replace the
// response body for the currently displayed request.
func (m Model) isSelectedRequestSending() bool {
	if !m.IsSending {
		return false
	}
	return m.sendingReq == nil || m.sendingReq == m.SelectedRequest
}

// tabHit represents a single rendered tab's column span inside the tab bar.
type tabHit struct {
	tabIdx     int
	start, end int // relative to the tab bar's left edge, end exclusive
	closeStart int // inclusive
	closeEnd   int // exclusive
}

type tabBarGeom struct {
	startIdx    int
	endIdx      int // exclusive
	hasLeft     bool
	leftStart   int
	leftEnd     int
	hasRight    bool
	rightStart  int
	rightEnd    int
	tabs        []tabHit
	maxNameCols int
}

func (m Model) tabDisplayWidth(t *RequestTab, maxName int) (totalW, closeOffset int) {
	if t == nil || t.Request == nil {
		return 5, 2
	}
	req := t.Request
	// "▎" or " " (1) + method + " " (1) + name + [ " *" ] + [ " ◐" ] + " × " (3)
	w := 1 + ansi.StringWidth(string(req.Method)) + 1
	name := ansi.Truncate(req.Name, maxName, "…")
	w += ansi.StringWidth(name)
	if m.ModifiedRequests[req.ID] {
		w += 2
	}
	if m.IsSending && m.sendingReq == req {
		w += 2
	}
	closeOffset = w
	w += 3 // " × "
	return w, closeOffset
}

func (m Model) computeTabBarGeom(width int) tabBarGeom {
	g := tabBarGeom{maxNameCols: maxTabNameWidth}
	n := len(m.OpenTabs)
	if n == 0 || width <= 0 {
		return g
	}

	if limit := width - 16; limit < g.maxNameCols {
		if limit < 4 {
			limit = 4
		}
		g.maxNameCols = limit
	}

	widths := make([]int, n)
	closeOffsets := make([]int, n)
	for i, t := range m.OpenTabs {
		widths[i], closeOffsets[i] = m.tabDisplayWidth(t, g.maxNameCols)
	}

	const arrowW = 3 // " ◀ " / " ▶ "

	// fitEnd returns the exclusive end index starting from start that fits
	// inside width (accounting for left/right overflow arrows).
	fitEnd := func(start int) int {
		avail := width
		if start > 0 {
			avail -= arrowW
		}
		used := 0
		end := start
		for end < n {
			sep := 0
			if end > start {
				sep = 1
			}
			needRight := 0
			if end+1 < n {
				needRight = arrowW
			}
			if used+sep+widths[end]+needRight <= avail {
				used += sep + widths[end]
				end++
			} else {
				if end == start {
					// Always show at least one tab, even if truncated.
					end++
				}
				break
			}
		}
		return end
	}

	start := m.TabScroll
	if start < 0 {
		start = 0
	}
	if start >= n {
		start = n - 1
	}

	active := m.ActiveTabIdx
	if active >= 0 && active < n {
		if active < start {
			start = active
		}
		for start < active && fitEnd(start) <= active {
			start++
		}
	}

	// Pull start left if extra space opened up (e.g. after closing trailing tabs).
	for start > 0 && fitEnd(start-1) == n {
		start--
	}

	end := fitEnd(start)

	g.startIdx = start
	g.endIdx = end
	g.hasLeft = start > 0
	g.hasRight = end < n

	x := 0
	if g.hasLeft {
		g.leftStart = 0
		g.leftEnd = arrowW
		x += arrowW
	}

	maxX := width
	if g.hasRight {
		maxX = width - arrowW
	}

	for i := start; i < end; i++ {
		if i > start {
			x++ // "│" separator
		}
		tw := widths[i]
		if x+tw > maxX {
			tw = max(maxX-x, 0)
		}
		cStart := x + closeOffsets[i]
		cEnd := x + tw
		if cStart > cEnd {
			cStart = cEnd
		}
		g.tabs = append(g.tabs, tabHit{
			tabIdx:     i,
			start:      x,
			end:        x + tw,
			closeStart: cStart,
			closeEnd:   cEnd,
		})
		x += tw
	}

	if g.hasRight {
		g.rightStart = width - arrowW
		g.rightEnd = width
	}
	return g
}

func (m *Model) syncTabScroll() {
	if m.Width <= 0 {
		return
	}
	_, contentW, _, _, _ := m.layoutDimensions()
	g := m.computeTabBarGeom(contentW)
	m.TabScroll = g.startIdx
}

func (m Model) renderTabBar(width int) string {
	if width <= 0 {
		return ""
	}
	t := m.Theme
	barBg := lipgloss.Color(t.ModalBg)

	if len(m.OpenTabs) == 0 {
		empty := lipgloss.NewStyle().
			Foreground(lipgloss.Color(t.Subtext)).
			Background(barBg).
			Render(" No open tabs — select a request from the sidebar")
		return padAndPaint(empty, width, t.Subtext, t.ModalBg)
	}

	g := m.computeTabBarGeom(width)
	spinFrames := []string{"◐", "◓", "◑", "◒"}
	spinChar := spinFrames[m.spinFrame%len(spinFrames)]

	arrowStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.Accent)).
		Background(lipgloss.Color(t.Surface)).
		Bold(true)
	sepStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(t.Border)).
		Background(barBg)

	var sb strings.Builder
	curW := 0

	if g.hasLeft {
		s := arrowStyle.Render(" ◀ ")
		sb.WriteString(s)
		curW += ansi.StringWidth(s)
	}

	maxRight := width
	if g.hasRight {
		maxRight = width - 3
	}

	for idx, hit := range g.tabs {
		if idx > 0 {
			sb.WriteString(sepStyle.Render("│"))
			curW++
		}
		tab := m.OpenTabs[hit.tabIdx]
		isActive := hit.tabIdx == m.ActiveTabIdx
		req := tab.Request

		bg := barBg
		nameFg := lipgloss.Color(t.Subtext)
		closeFg := lipgloss.Color(t.Border)
		if isActive {
			bg = lipgloss.Color(t.Selection)
			nameFg = lipgloss.Color(t.SelectionFg)
			closeFg = lipgloss.Color(t.Subtext)
		}

		var part strings.Builder
		if isActive {
			part.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bg).Bold(true).Render("▎"))
		} else {
			part.WriteString(lipgloss.NewStyle().Background(bg).Render(" "))
		}

		methodSt := lipgloss.NewStyle().Foreground(theme.MethodColor(string(req.Method), t)).Background(bg).Bold(true)
		part.WriteString(methodSt.Render(string(req.Method)))

		name := ansi.Truncate(req.Name, g.maxNameCols, "…")
		nameSt := lipgloss.NewStyle().Foreground(nameFg).Background(bg)
		if isActive {
			nameSt = nameSt.Bold(true)
		}
		part.WriteString(nameSt.Render(" " + name))

		if m.ModifiedRequests[req.ID] {
			part.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(t.Warn)).Background(bg).Bold(true).Render(" *"))
		}
		if m.IsSending && m.sendingReq == req {
			part.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(t.Accent)).Background(bg).Bold(true).Render(" " + spinChar))
		}
		part.WriteString(lipgloss.NewStyle().Foreground(closeFg).Background(bg).Render(" × "))

		rendered := part.String()
		avail := max(maxRight-curW, 0)
		if ansi.StringWidth(rendered) > avail {
			rendered = ansi.Truncate(rendered, avail, "")
		}
		sb.WriteString(rendered)
		curW += ansi.StringWidth(rendered)
	}

	if g.hasRight {
		if gap := width - 3 - curW; gap > 0 {
			sb.WriteString(lipgloss.NewStyle().Background(barBg).Render(strings.Repeat(" ", gap)))
			curW += gap
		}
		s := arrowStyle.Render(" ▶ ")
		sb.WriteString(s)
		curW += ansi.StringWidth(s)
	}

	return padAndPaint(sb.String(), width, t.Fg, t.ModalBg)
}

// handleTabBarMouse handles clicks and wheel events over the request tab strip.
// relX is 0-based relative to the left edge of the content column.
func (m *Model) handleTabBarMouse(msg tea.MouseMsg, relX, contentW int) {
	if len(m.OpenTabs) == 0 {
		return
	}

	switch msg.Button {
	case tea.MouseButtonWheelUp, tea.MouseButtonWheelLeft:
		m.prevTab()
		return
	case tea.MouseButtonWheelDown, tea.MouseButtonWheelRight:
		m.nextTab()
		return
	}

	if msg.Action != tea.MouseActionPress {
		return
	}

	g := m.computeTabBarGeom(contentW)

	if msg.Button == tea.MouseButtonMiddle {
		for _, h := range g.tabs {
			if relX >= h.start && relX < h.end {
				m.closeTab(h.tabIdx)
				return
			}
		}
		return
	}

	if msg.Button != tea.MouseButtonLeft {
		return
	}

	if g.hasLeft && relX >= g.leftStart && relX < g.leftEnd {
		m.prevTab()
		return
	}
	if g.hasRight && relX >= g.rightStart && relX < g.rightEnd {
		m.nextTab()
		return
	}

	for _, h := range g.tabs {
		if relX >= h.start && relX < h.end {
			if relX >= h.closeStart && relX < h.closeEnd {
				m.closeTab(h.tabIdx)
			} else {
				m.switchToTab(h.tabIdx)
			}
			return
		}
	}
}
