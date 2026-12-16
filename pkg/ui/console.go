package ui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// Response pane tabs, in Tab-key cycling order.
var respTabs = []struct{ id, label string }{
	{"body", "Body"},
	{"headers", "Headers"},
	{"console", "Console"},
	{"cookies", "Cookies"},
	{"trace", "Trace"},
}

func nextRespTab(cur string) string {
	for i, t := range respTabs {
		if t.id == cur {
			return respTabs[(i+1)%len(respTabs)].id
		}
	}
	return respTabs[0].id
}

func (m *Model) setRespTab(id string) {
	m.ActiveRespTab = id
	m.RespScroll = 0
	if id == "console" {
		m.scrollConsoleToEnd()
	}
}

// consoleEntryCount counts log entries, excluding per-run separators.
func (m Model) consoleEntryCount() (total, errors int) {
	for _, e := range m.ScriptLogs {
		switch e.Type {
		case "run":
			continue
		case "error":
			errors++
		}
		total++
	}
	return total, errors
}

// consoleLines renders script console output, one run section per request.
func (m Model) consoleLines() []string {
	if len(m.ScriptLogs) == 0 {
		return []string{" No script output yet: console.log() from pre-request and post-response scripts shows up here."}
	}
	sub := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext))
	var lines []string
	for _, e := range m.ScriptLogs {
		if e.Type == "run" {
			lines = append(lines, sub.Render(fmt.Sprintf(" ── %s  %s ──", e.Timestamp, e.Message)))
			continue
		}
		color := m.Theme.Fg
		switch e.Type {
		case "warn":
			color = m.Theme.Warn
		case "error":
			color = m.Theme.Error
		}
		style := lipgloss.NewStyle().Foreground(lipgloss.Color(color))
		prefix := fmt.Sprintf(" %s %-5s ", e.Timestamp, e.Type)
		for i, l := range strings.Split(e.Message, "\n") {
			if i == 0 {
				lines = append(lines, sub.Render(prefix)+style.Render(l))
			} else {
				lines = append(lines, strings.Repeat(" ", len(prefix))+style.Render(l))
			}
		}
	}
	return lines
}

// respBodyCapacity is the number of content rows in the response pane.
func (m Model) respBodyCapacity() int {
	return max(m.layout().RespH, 0)
}

func (m *Model) scrollConsoleToEnd() {
	m.RespScroll = 0
	if over := len(m.consoleLines()) - m.respBodyCapacity(); over > 0 {
		m.RespScroll = over
	}
}
