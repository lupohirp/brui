package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

const usersJSON = `{"users":[{"id":1,"name":"Ada","tags":["admin","dev"],"score":9.50},{"id":2,"name":"Linus","active":true,"score":7}],"total":2,"meta":{"next":null}}`

func TestJSONPath(t *testing.T) {
	cases := []struct{ expr, want string }{
		{"$.total", "2"},
		{"total", "2"},
		{"$.users[0].name", `"Ada"`},
		{"$.users[-1].name", `"Linus"`},
		{"$['users'][1][\"id\"]", "2"},
		{"$.users[*].name", "[\n  \"Ada\",\n  \"Linus\"\n]"},
		{"$.users[0:1].id", "[\n  1\n]"},
		{"$..name", "[\n  \"Ada\",\n  \"Linus\"\n]"},
		{"$.users[?(@.active)].name", "[\n  \"Linus\"\n]"},
		{"$.users[?(@.score >= 9)].id", "[\n  1\n]"},
		{"$.users[?(@.name == 'Ada')].tags[1]", "[\n  \"dev\"\n]"},
		{"$.users[0].score", "9.50"}, // number formatting kept
		{"$.meta", "{\n  \"next\": null\n}"},
		{"$.users[0].*", "[\n  1,\n  \"Ada\",\n  [\n    \"admin\",\n    \"dev\"\n  ],\n  9.50\n]"},
	}
	for _, c := range cases {
		got, _, err := filterJSON(usersJSON, c.expr)
		if err != nil {
			t.Errorf("%s: %v", c.expr, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.expr, got, c.want)
		}
	}
	for _, bad := range []string{"$.users[", "$.users[?(@.x ==)]", "$.missing", "$.users[x]"} {
		if _, _, err := filterJSON(usersJSON, bad); err == nil {
			t.Errorf("%s: expected an error", bad)
		}
	}
	// Key order and HTML characters survive.
	got, _, _ := filterJSON(`{"z":1,"a":"<b>&"}`, "$")
	if got != "{\n  \"z\": 1,\n  \"a\": \"<b>&\"\n}" {
		t.Errorf("order/escaping changed: %s", got)
	}
}

func exploreModel() Model {
	m := NewModel(&bru.BrunoCollection{RuntimeVariables: map[string]any{}})
	m.Width, m.Height = 120, 40
	m.LastResponse = &bru.HTTPResponse{Status: 200, Body: usersJSON, IsJSON: true, Headers: map[string]string{"Content-Type": "application/json"}}
	return m
}

func bodyPlain(m Model) string {
	var out []string
	for _, l := range m.responseBodyLines(m.layout().CW) {
		out = append(out, ansi.Strip(l))
	}
	return strings.Join(out, "\n")
}

func TestJSONFolding(t *testing.T) {
	m := exploreModel()
	m = press(m, "z")
	body := bodyPlain(m)
	if !strings.Contains(body, `"users": [ … ],  2 items`) || !strings.Contains(body, `"meta": { … }  1 key`) {
		t.Fatalf("fold all should collapse to the top level:\n%s", body)
	}
	if strings.Contains(body, "Ada") {
		t.Fatal("folded content still visible")
	}

	// Clicking the folded "users" line opens it again.
	l := m.layout()
	rows := strings.Split(body, "\n")
	for r, row := range rows {
		if strings.Contains(row, `"users"`) {
			m = clickAt(m, l.CX+10, l.RespTop+r)
			break
		}
	}
	if body = bodyPlain(m); strings.Contains(body, `"users": [ …`) || !strings.Contains(body, `{ … },  4 keys`) {
		t.Fatalf("click should unfold users, showing its (still folded) items:\n%s", body)
	}
	m = press(m, "Z")
	if strings.Contains(bodyPlain(m), "…") {
		t.Fatal("Z should expand everything")
	}

	// A new response starts unfolded.
	m = press(m, "z")
	m.LastResponse = &bru.HTTPResponse{Status: 200, Body: usersJSON, IsJSON: true}
	if strings.Contains(bodyPlain(m), "…") {
		t.Fatal("fold state leaked to another response")
	}
}

func TestResponseFind(t *testing.T) {
	m := exploreModel()
	m = press(m, "z", "f")
	m = typeText(m, "linus")
	ex := m.exploreView()
	if ex == nil || ex.inputKind != "find" || ex.search != "linus" {
		t.Fatalf("find not active: %+v", ex)
	}
	// The match was inside a folded node: it is revealed.
	if !strings.Contains(bodyPlain(m), `"name": "Linus"`) {
		t.Fatal("match inside a folded node should be revealed")
	}
	if !strings.Contains(ansi.Strip(m.View()), "1/1") {
		t.Fatal("info bar should count matches")
	}
	// Highlight puts a background on the matched text only.
	spans := highlightSpans([]span{{text: `  "name": "Linus",`, color: "x"}}, []searchHit{{0, 11, 16}}, 0, theme.Mocha)
	var hl []string
	for _, sp := range spans {
		if sp.bg != "" {
			hl = append(hl, sp.text)
		}
	}
	if strings.Join(hl, "") != "Linus" || spans[len(spans)-1].bg != "" {
		t.Fatalf("bad highlight spans: %+v", spans)
	}
	m = press(m, "esc")
	if ex := m.exploreView(); ex.inputKind != "" || ex.search != "" {
		t.Fatal("esc should close find and clear it")
	}
}

func TestResponseFilterKeys(t *testing.T) {
	m := exploreModel()
	m = press(m, "$")
	if ex := m.exploreView(); ex == nil || ex.inputKind != "filter" || ex.input != "$." {
		t.Fatalf("filter input not started: %+v", ex)
	}
	m = typeText(m, "users[*].name")
	m = press(m, "enter")
	body := bodyPlain(m)
	if !strings.Contains(body, `"Ada"`) || strings.Contains(body, `"total"`) {
		t.Fatalf("filter not applied:\n%s", body)
	}
	if !strings.Contains(ansi.Strip(m.View()), "filter $.users[*].name") {
		t.Fatal("info bar should show the filter")
	}

	// Bad expression: error shown, full body kept.
	m = press(m, "$")
	m = press(m, "ctrl+u")
	m = typeText(m, "$.users[")
	m = press(m, "enter")
	if ex := m.exploreView(); ex.filterErr == "" || !strings.Contains(bodyPlain(m), `"total"`) {
		t.Fatalf("bad filter should report an error and keep the body: %+v", ex)
	}
	// Empty clears.
	m = press(m, "$", "ctrl+u", "enter")
	if ex := m.exploreView(); ex.filter != "" {
		t.Fatalf("empty filter should clear: %q", ex.filter)
	}
}
