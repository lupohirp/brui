package ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

func tabsTestModel(n int) Model {
	reqs := make([]*bru.BrunoRequest, n)
	for i := 0; i < n; i++ {
		method := bru.MethodGet
		switch i % 4 {
		case 1:
			method = bru.MethodPost
		case 2:
			method = bru.MethodPut
		case 3:
			method = bru.MethodDelete
		}
		reqs[i] = &bru.BrunoRequest{
			ID:          fmt.Sprintf("req-%d", i+1),
			Name:        fmt.Sprintf("Request %d", i+1),
			Method:      method,
			URL:         fmt.Sprintf("https://api.example.com/v1/items/%d", i+1),
			BodyType:    "json",
			BodyContent: fmt.Sprintf(`{"id": %d}`, i+1),
		}
	}
	coll := &bru.BrunoCollection{
		Name:             "TabsColl",
		Requests:         reqs,
		RuntimeVariables: map[string]any{},
	}
	m := NewModel(coll)
	m.Width = 120
	m.Height = 35
	return m
}

func TestRequestTabsPreviewVsEnterAndDoubleClick(t *testing.T) {
	m := tabsTestModel(3)
	if len(m.OpenTabs) != 1 || m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-1" {
		t.Fatalf("initial tab state wrong: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}

	// Arrow down previews req-2 WITHOUT opening a new tab.
	m = press(m, "down")
	if len(m.OpenTabs) != 1 || m.ActiveTabIdx != -1 || m.SelectedRequest.ID != "req-2" {
		t.Fatalf("down should only preview req-2: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}

	// Ctrl+W while previewing must not close req-1's tab.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	m = nm.(Model)
	if len(m.OpenTabs) != 1 {
		t.Fatalf("ctrl+w in preview mode should not close unrelated tab: len=%d", len(m.OpenTabs))
	}

	// Changing sub-tab during preview and pressing Enter carries it into the opened tab.
	m.ActiveTab = "params"
	m = press(m, "enter")
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-2" || m.ActiveTab != "params" {
		t.Fatalf("enter should open req-2 tab keeping sub-tab: len=%d active=%d req=%v tab=%s",
			len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest, m.ActiveTab)
	}
	if m.IsSending {
		t.Fatal("first enter on unopened request should open its tab, not send it")
	}

	// Single click on req-3 in sidebar (third tree row) only previews it.
	clickReq3 := tea.MouseMsg{X: 5, Y: m.layout().TreeTop + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft}
	nm, _ = m.Update(clickReq3)
	m = nm.(Model)
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != -1 || m.SelectedRequest.ID != "req-3" {
		t.Fatalf("single click should preview req-3 without opening tab: len=%d active=%d req=%v",
			len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}

	// A slow second click (> doubleClickWindow) still only previews.
	m.lastSidebarClickTime = time.Now().Add(-2 * doubleClickWindow)
	nm, _ = m.Update(clickReq3)
	m = nm.(Model)
	if len(m.OpenTabs) != 2 {
		t.Fatalf("slow second click should not open tab: len=%d", len(m.OpenTabs))
	}

	// Immediate second click (double-click) opens req-3 as tab 2.
	nm, _ = m.Update(clickReq3)
	m = nm.(Model)
	if len(m.OpenTabs) != 3 || m.ActiveTabIdx != 2 || m.SelectedRequest.ID != "req-3" {
		t.Fatalf("double-click should open req-3 tab: len=%d active=%d req=%v",
			len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
}

func TestRequestTabsOpenDeduplicateAndPreserveState(t *testing.T) {
	m := tabsTestModel(3)

	// Customize state on Request 1.
	m.ActiveTab = "body"
	m.ActiveRespTab = "headers"
	m.LastResponse = &bru.HTTPResponse{Status: 200, StatusText: "200 OK", Body: "one"}
	m.ReqScroll = 3
	m.RespScroll = 5

	// Move down and press Enter to open Request 2 as second tab.
	m = press(m, "down", "enter")
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-2" {
		t.Fatalf("after down+enter: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
	if m.ActiveTab != "headers" || m.ActiveRespTab != "body" || m.LastResponse != nil || m.ReqScroll != 0 || m.RespScroll != 0 {
		t.Fatalf("new tab should have clean state: tab=%s respTab=%s resp=%v scrolls=%d,%d",
			m.ActiveTab, m.ActiveRespTab, m.LastResponse, m.ReqScroll, m.RespScroll)
	}

	// Customize state on Request 2.
	m.ActiveTab = "params"
	m.LastResponse = &bru.HTTPResponse{Status: 201, StatusText: "201 Created", Body: "two"}
	m.ReqScroll = 1
	m.RespScroll = 2

	// Move back up to Request 1: activates existing tab 0 without duplicating.
	m = press(m, "up")
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-1" {
		t.Fatalf("revisiting req-1 should reuse tab: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
	if m.ActiveTab != "body" || m.ActiveRespTab != "headers" || m.LastResponse == nil || m.LastResponse.Body != "one" || m.ReqScroll != 3 || m.RespScroll != 5 {
		t.Fatalf("req-1 state not restored: tab=%s respTab=%s resp=%+v scrolls=%d,%d",
			m.ActiveTab, m.ActiveRespTab, m.LastResponse, m.ReqScroll, m.RespScroll)
	}

	// Switch forward with ']' and back with '['.
	m = press(m, "]")
	if m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-2" || m.ActiveTab != "params" || m.LastResponse == nil || m.LastResponse.Body != "two" {
		t.Fatalf("']' did not restore req-2 state: active=%d req=%v tab=%s resp=%+v",
			m.ActiveTabIdx, m.SelectedRequest, m.ActiveTab, m.LastResponse)
	}
	if m.SelectedIdx != 1 {
		t.Errorf("switching tab should sync sidebar SelectedIdx to 1, got %d", m.SelectedIdx)
	}

	// Preview req-3 (not open), then ']' jumps back to open tabs cleanly.
	m = press(m, "down")
	if m.ActiveTabIdx != -1 {
		t.Fatalf("expected preview mode ActiveTabIdx=-1, got %d", m.ActiveTabIdx)
	}
	m = press(m, "]")
	if m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-1" {
		t.Fatalf("']' from preview should jump to tab 0, got active=%d req=%v", m.ActiveTabIdx, m.SelectedRequest)
	}

	// Ctrl+PgUp wraps back to req-2.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlPgUp})
	m = nm.(Model)
	if m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-2" {
		t.Fatalf("ctrl+pgup did not switch to req-2: active=%d", m.ActiveTabIdx)
	}
}

func TestRequestTabsCloseAndEmptyState(t *testing.T) {
	m := tabsTestModel(3)
	m = press(m, "down", "enter", "down", "enter") // open req-1, req-2, req-3; active=2
	if len(m.OpenTabs) != 3 || m.ActiveTabIdx != 2 {
		t.Fatalf("expected 3 tabs active=2, got len=%d active=%d", len(m.OpenTabs), m.ActiveTabIdx)
	}

	// Close active tab (req-3) with Ctrl+W -> falls back to req-2.
	nm, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	m = nm.(Model)
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-2" {
		t.Fatalf("after ctrl+w: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}

	// Shift+W closes other tabs, leaving only req-2.
	m = press(m, "W")
	if len(m.OpenTabs) != 1 || m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-2" {
		t.Fatalf("after Shift+W: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}

	// Close the last remaining tab -> empty state renders cleanly.
	nm, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	m = nm.(Model)
	if len(m.OpenTabs) != 0 || m.ActiveTabIdx != -1 || m.SelectedRequest != nil {
		t.Fatalf("expected empty tab state, got len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
	view := m.View()
	if lipgloss.Width(view) != m.Width || lipgloss.Height(view) != m.Height {
		t.Errorf("empty tab view dimensions %dx%d != %dx%d", lipgloss.Width(view), lipgloss.Height(view), m.Width, m.Height)
	}
	if !strings.Contains(ansi.Strip(view), "No open tabs") {
		t.Error("expected empty tab bar placeholder text")
	}

	// Pressing Enter on the selected sidebar request reopens its tab.
	m = press(m, "enter")
	if len(m.OpenTabs) != 1 || m.ActiveTabIdx != 0 || m.SelectedRequest == nil {
		t.Fatalf("Enter should reopen selected request tab: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
}

func TestRequestTabsMouseClickCloseAndWheel(t *testing.T) {
	m := tabsTestModel(3)
	m = press(m, "down", "enter", "down", "enter") // tabs: req-1 (0), req-2 (1), req-3 (2 active)

	sidebarW, contentW := m.layout().CX-1, m.layout().CW // tab bar starts at CX
	g := m.computeTabBarGeom(contentW)
	if len(g.tabs) != 3 {
		t.Fatalf("expected 3 visible tabs, got %d", len(g.tabs))
	}

	// Left-click tab 0 body -> switches to req-1.
	clickTab0 := tea.MouseMsg{
		X:      sidebarW + g.tabs[0].start + 2,
		Y:      m.layout().TabRow,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	}
	nm, _ := m.Update(clickTab0)
	m = nm.(Model)
	if m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-1" {
		t.Fatalf("click on tab 0 failed: active=%d req=%v", m.ActiveTabIdx, m.SelectedRequest)
	}

	// Left-click close button '×' on inactive tab 1 -> closes req-2, keeps req-1 active.
	g = m.computeTabBarGeom(contentW)
	clickClose1 := tea.MouseMsg{
		X:      sidebarW + g.tabs[1].closeStart + 1,
		Y:      m.layout().TabRow,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	}
	nm, _ = m.Update(clickClose1)
	m = nm.(Model)
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-1" {
		t.Fatalf("closing inactive tab 1 failed: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
	if m.OpenTabs[1].Request.ID != "req-3" {
		t.Fatalf("remaining second tab should be req-3, got %s", m.OpenTabs[1].Request.ID)
	}

	// Mouse wheel down on tab bar -> next tab (req-3).
	nm, _ = m.Update(tea.MouseMsg{X: sidebarW + 2, Y: m.layout().TabRow, Button: tea.MouseButtonWheelDown})
	m = nm.(Model)
	if m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-3" {
		t.Fatalf("wheel down on tab bar failed: active=%d req=%v", m.ActiveTabIdx, m.SelectedRequest)
	}

	// Middle-click tab 0 -> closes req-1, ActiveTabIdx shifts from 1 to 0 (still req-3).
	g = m.computeTabBarGeom(contentW)
	nm, _ = m.Update(tea.MouseMsg{
		X:      sidebarW + g.tabs[0].start + 2,
		Y:      m.layout().TabRow,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonMiddle,
	})
	m = nm.(Model)
	if len(m.OpenTabs) != 1 || m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-3" {
		t.Fatalf("middle-click close tab 0 failed: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
}

func TestRequestTabsBackgroundSendRoutesResponseToOriginTab(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("response-from-req-1"))
	}))
	defer srv.Close()

	m := tabsTestModel(2)
	m.Coll.Requests[0].URL = srv.URL
	m = press(m, "down", "enter") // open req-2 as tab 1
	m.LastResponse = &bru.HTTPResponse{Status: 202, StatusText: "202 Accepted", Body: "existing-req-2"}
	m = press(m, "[") // back to req-1 (tab 0)

	cmd := m.sendCurrentRequest()
	if cmd == nil || !m.IsSending || m.sendingReq != m.Coll.Requests[0] {
		t.Fatal("expected req-1 to be sending")
	}

	// Switch to tab 1 while req-1 is in flight.
	m = press(m, "]")
	if m.SelectedRequest.ID != "req-2" {
		t.Fatalf("expected req-2 active, got %v", m.SelectedRequest)
	}
	if m.isSelectedRequestSending() {
		t.Error("req-2 response pane should not show spinner while req-1 is in flight")
	}
	if !strings.Contains(ansi.Strip(m.View()), "existing-req-2") {
		t.Error("req-2 should still show its own response while req-1 is in flight")
	}

	// Deliver req-1 completion while viewing req-2.
	for _, msg := range runCmdSync(cmd) {
		if done, ok := msg.(requestDoneMsg); ok {
			nm, _ := m.Update(done)
			m = nm.(Model)
		}
	}

	// req-2's response must remain untouched.
	if m.LastResponse == nil || m.LastResponse.Body != "existing-req-2" {
		t.Fatalf("req-2 response was clobbered: %+v", m.LastResponse)
	}
	if !strings.Contains(m.StatusMsg, "Request 1") {
		t.Errorf("background completion status should mention Request 1: %q", m.StatusMsg)
	}

	// Switching back to req-1 shows its newly arrived response.
	m = press(m, "[")
	if m.LastResponse == nil || m.LastResponse.Body != "response-from-req-1" {
		t.Fatalf("req-1 did not receive its response: %+v", m.LastResponse)
	}
}

func TestRequestTabsOverflowAndStrictDimensions(t *testing.T) {
	m := tabsTestModel(15)
	for i := 0; i < 14; i++ {
		m = press(m, "down", "enter")
	}
	if len(m.OpenTabs) != 15 || m.ActiveTabIdx != 14 {
		t.Fatalf("expected 15 tabs active=14, got len=%d active=%d", len(m.OpenTabs), m.ActiveTabIdx)
	}

	sizes := [][2]int{{80, 24}, {100, 30}, {120, 35}, {160, 45}}
	for _, sz := range sizes {
		m.Width, m.Height = sz[0], sz[1]
		m.syncTabScroll()
		view := m.View()
		if gotW := lipgloss.Width(view); gotW != sz[0] {
			t.Errorf("at %dx%d: width=%d", sz[0], sz[1], gotW)
		}
		if gotH := lipgloss.Height(view); gotH != sz[1] {
			t.Errorf("at %dx%d: height=%d", sz[0], sz[1], gotH)
		}
		lines := strings.Split(view, "\n")
		for idx, line := range lines {
			if lw := ansi.StringWidth(line); lw != sz[0] {
				t.Errorf("at %dx%d: line %d width=%d != %d", sz[0], sz[1], idx, lw, sz[0])
			}
		}

		// Overflow left arrow must appear when on the last of 15 tabs at 80 cols.
		if sz[0] == 80 {
			tabLine := ansi.Strip(lines[m.layout().TabRow])
			if !strings.Contains(tabLine, "◀") {
				t.Errorf("expected left overflow arrow at 80 cols, got %q", tabLine)
			}
		}
	}

	// Clicking the left overflow arrow switches to the previous tab.
	m.Width, m.Height = 80, 24
	m.syncTabScroll()
	sidebarW, contentW := m.layout().CX-1, m.layout().CW // tab bar starts at CX
	g := m.computeTabBarGeom(contentW)
	if !g.hasLeft {
		t.Fatal("expected hasLeft=true at 80 cols with 15 tabs")
	}
	nm, _ := m.Update(tea.MouseMsg{
		X:      sidebarW + g.leftStart + 1,
		Y:      m.layout().TabRow,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = nm.(Model)
	if m.ActiveTabIdx != 13 {
		t.Fatalf("clicking left overflow arrow should move active tab to 13, got %d", m.ActiveTabIdx)
	}
}

func TestRequestTabsSearchDoesNotSpamTabs(t *testing.T) {
	m := tabsTestModel(4)
	m.LastResponse = &bru.HTTPResponse{Status: 200, StatusText: "200 OK", Body: "keep-me"}

	// Search for "Request 3" and cancel with Esc: should not add tabs and must restore req-1.
	m = press(m, "/", "3", "esc")
	if len(m.OpenTabs) != 1 || m.ActiveTabIdx != 0 || m.SelectedRequest.ID != "req-1" {
		t.Fatalf("cancelled search polluted tabs: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
	if m.LastResponse == nil || m.LastResponse.Body != "keep-me" {
		t.Fatalf("cancelled search lost previous response: %+v", m.LastResponse)
	}

	// Search for "Request 4" and accept with Enter: opens exactly one new tab for req-4.
	m = press(m, "/", "4", "enter")
	if len(m.OpenTabs) != 2 || m.ActiveTabIdx != 1 || m.SelectedRequest.ID != "req-4" {
		t.Fatalf("accepted search should open req-4 tab: len=%d active=%d req=%v", len(m.OpenTabs), m.ActiveTabIdx, m.SelectedRequest)
	}
}

func TestRequestTabsSwitchCommitsInlineURLEdit(t *testing.T) {
	m := tabsTestModel(2)
	m = press(m, "down", "enter") // open req-2
	m = press(m, "[")             // back to req-1

	// Start editing URL on req-1 and append "/edited".
	m = press(m, "u")
	if !m.IsEditingURL {
		t.Fatal("expected IsEditingURL=true")
	}
	m.URLEditText += "/edited"
	m.URLCursor = len(m.URLEditText)

	// Click tab 1 in the tab bar while URL edit is open.
	sidebarW, contentW := m.layout().CX-1, m.layout().CW // tab bar starts at CX
	g := m.computeTabBarGeom(contentW)
	nm, _ := m.Update(tea.MouseMsg{
		X:      sidebarW + g.tabs[1].start + 2,
		Y:      m.layout().TabRow,
		Action: tea.MouseActionPress,
		Button: tea.MouseButtonLeft,
	})
	m = nm.(Model)

	if m.IsEditingURL {
		t.Error("switching tabs should exit URL edit mode")
	}
	if !strings.HasSuffix(m.Coll.Requests[0].URL, "/edited") {
		t.Errorf("URL edit was not committed to req-1: %q", m.Coll.Requests[0].URL)
	}
	if !m.ModifiedRequests[m.Coll.Requests[0].ID] {
		t.Error("req-1 should be marked modified after committed URL edit")
	}
	if m.SelectedRequest.ID != "req-2" {
		t.Fatalf("expected active request to be req-2, got %v", m.SelectedRequest)
	}
}
