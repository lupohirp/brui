package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
)

// Every mode must render exactly Width x Height, without panicking, from
// tiny to wide terminals.
func TestAllModesKeepScreenSize(t *testing.T) {
	sizes := [][2]int{{30, 8}, {40, 12}, {60, 16}, {80, 24}, {100, 30}, {200, 60}}
	modes := map[string]func(Model) Model{
		"normal":  func(m Model) Model { return m },
		"palette": func(m Model) Model { return press(m, "ctrl+p") },
		"jump":    func(m Model) Model { return press(m, "ctrl+o") },
		"history": func(m Model) Model { return press(m, "H") },
		"find":    func(m Model) Model { return typeText(press(m, "f"), "a") },
		"filter":  func(m Model) Model { return press(m, "$") },
		"folded":  func(m Model) Model { return press(m, "z") },
		"trace": func(m Model) Model {
			m.setRespTab("trace")
			return m
		},
		"headerAC": func(m Model) Model { return typeText(press(m, "i"), "acc") },
		"urlEdit":  func(m Model) Model { return press(m, "u") },
	}
	for _, sz := range sizes {
		for name, mode := range modes {
			m := exploreModel()
			req := &bru.BrunoRequest{ID: "r", Name: "A request with a rather long name", Method: bru.MethodPatch, URL: "{{host}}/very/long/path/that/keeps/going/and/going"}
			m.Coll.Requests = []*bru.BrunoRequest{req}
			m.Coll.Path = "/c"
			m.History = bru.NewHistoryStore("")
			_ = m.History.Add("/c", bru.HistoryEntry{RequestName: req.Name, Method: "PATCH", Response: m.LastResponse})
			m.rebuildTree()
			m.openRequestTab(req)
			m.LastResponse = &bru.HTTPResponse{Status: 404, StatusText: "404 Not Found", Body: usersJSON, IsJSON: true,
				Timing: &bru.RequestTiming{DNSMs: 1, ConnectMs: 2, TLSMs: 3, WaitMs: 40, DownloadMs: 1, TotalMs: 47, Protocol: "HTTP/2.0"}}
			m.Width, m.Height = sz[0], sz[1]
			m = mode(m)
			lines := strings.Split(m.View(), "\n")
			if len(lines) != sz[1] {
				t.Errorf("%s at %v: %d lines", name, sz, len(lines))
				continue
			}
			for i, line := range lines {
				if w := ansi.StringWidth(line); w != sz[0] {
					t.Errorf("%s at %v: line %d width %d", name, sz, i, w)
					break
				}
			}
		}
	}
}
