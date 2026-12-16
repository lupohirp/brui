package ui

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

func TestHistoryAndTrace(t *testing.T) {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n++
		fmt.Fprintf(w, `{"call":%d}`, n)
	}))
	defer srv.Close()

	req := &bru.BrunoRequest{ID: "r", Name: "Ping", Method: bru.MethodGet, URL: srv.URL + "/ping", FilePath: "/coll/Ping.bru"}
	coll := &bru.BrunoCollection{Path: "/coll", RuntimeVariables: map[string]any{}, Requests: []*bru.BrunoRequest{req}}
	m := NewModel(coll)
	m.Width, m.Height = 120, 35
	m.History = bru.NewHistoryStore(t.TempDir())
	m.openRequestTab(req)
	m.executeCurrentRequest()
	m.executeCurrentRequest()

	list := m.historyEntries()
	if len(list) != 2 || !strings.Contains(list[0].Response.Body, `"call":2`) || list[0].RequestFile != req.FilePath {
		t.Fatalf("history not recorded newest first: %+v", list)
	}

	// Trace tab shows the phases.
	m.setRespTab("trace")
	view := ansi.Strip(m.View())
	for _, want := range []string{"Timing", "TCP connect", "Waiting (TTFB)", "Total", "HTTP/1.1"} {
		if !strings.Contains(view, want) {
			t.Fatalf("trace tab missing %q:\n%s", want, view)
		}
	}

	// H shows the history; opening the older entry restores its response.
	m = press(m, "H")
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "History 2") || !strings.Contains(view, "GET 200 Ping") {
		t.Fatalf("history sidebar not shown:\n%s", view)
	}
	m = press(m, "down", "enter")
	if m.LastResponse == nil || !strings.Contains(m.LastResponse.Body, `"call":1`) || m.SelectedRequest != req {
		t.Fatalf("older response not opened: %+v", m.LastResponse)
	}
	m = press(m, "H")
	if m.SideMode != "" {
		t.Fatal("H should go back to the requests")
	}

	// Clicking the History label switches too.
	l := m.layout()
	_, ranges := m.sideTabsLine()
	m = clickAt(m, rangeOf(t, ranges, "history").start, l.SideTabsRow)
	if m.SideMode != "history" {
		t.Fatal("click on History should switch the sidebar")
	}
}
