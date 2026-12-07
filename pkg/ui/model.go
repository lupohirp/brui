package ui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/lupohirp/brui/pkg/bru"
	"github.com/lupohirp/brui/pkg/theme"
)

var varRegex = regexp.MustCompile(`\{\{([a-zA-Z0-9_$.-]+)\}\}`)

type TreeItem struct {
	Type     string // "folder" or "request"
	Folder   *bru.BrunoFolder
	Request  *bru.BrunoRequest
	Depth    int
	Expanded bool
}

type AutocompleteCandidate struct {
	Name string
	Type string // "dynamic", "env", "runtime", "system"
	Val  string
}

type Model struct {
	Coll          *bru.BrunoCollection
	Theme         theme.Theme
	Width         int
	Height        int
	SelectedIdx   int
	SidebarOffset int
	Search        *searchState // explorer search, nil when closed

	// In-flight indicator (spinner.go).
	spinGen          int
	spinFrame        int
	sendStarted      time.Time
	sendLabel        string
	VisibleItems     []TreeItem
	ExpandedFolders  map[string]bool
	SelectedRequest  *bru.BrunoRequest
	ActiveTab        string // "headers", "params", "body", "auth", "docs"
	ActiveRespTab    string // "body", "headers", "console", "cookies"
	LastResponse     *bru.HTTPResponse
	ScriptLogs       []bru.ConsoleLogEntry // console output of the scripts run so far
	StatusMsg        string
	ModifiedRequests map[string]bool

	// Inline Edit
	IsEditingURL bool
	URLEditText  string
	URLCursor    int

	// Inline Tab Content Edit
	IsEditingContent bool
	ContentEditText  string
	ContentCursor    int
	ContentScroll    int

	// Autocomplete state
	ACCandidates  []AutocompleteCandidate
	ACSelectedIdx int
	ACMatchPrefix string
	ACMatchStart  int

	// Environment Modal
	IsEnvModalOpen      bool
	EnvModalSelectedIdx int
	EnvModalFocusPane   string // "envs" or "vars"
	EnvModalVarIdx      int
	IsEnvPromptOpen     bool
	EnvPromptTitle      string
	EnvPromptText       string
	EnvPromptCursor     int
	EnvPromptAction     string // "edit_var", "new_var_name", "new_var_val", "new_env"
	EnvPromptTempKey    string
	EnvPromptReveal     bool // show the value of a secret being edited

	// New Request Prompt
	IsNewReqPromptOpen bool
	NewReqName         string
	NewReqMethod       bru.HttpMethod
	NewReqURL          string
	NewReqStep         int // 0: Name, 1: URL

	// Theme
	ThemeIdx int
	// OnThemeChange, if set, is invoked with the new theme name whenever the
	// user switches theme, so the choice can be persisted across sessions.
	OnThemeChange func(name string) error

	// Scrolling
	RespScroll int
	bodyCache  *bodyCache // rendered response body (shared by Model copies)
	ReqScroll  int

	// Variable tooltip shown while the mouse hovers a {{variable}}
	Hover *hoverInfo

	// OAuth2 token cache and the open authorization_code login dialog
	OAuth       *bru.OAuth2Manager
	OAuthPrompt *oauthPromptState

	// Keyboard Shortcuts Help Modal
	IsHelpModalOpen bool
	HelpScroll      int

	// Collection Picker / Switcher (collections.go)
	CollectionPicker  *collectionPickerState
	RecentCollections []string
	OnCollectionOpen  func(path string) error

	// cURL Export / Import Modals (curl.go)
	CurlExport *curlExportState
	CurlImport *curlImportState

	// Open request tabs (tabs.go)
	OpenTabs             []*RequestTab
	ActiveTabIdx         int
	TabScroll            int
	lastSidebarClickIdx  int
	lastSidebarClickTime time.Time

	// Async request execution
	IsSending  bool
	sendingReq *bru.BrunoRequest
	cancelSend context.CancelFunc
}

// maxScriptLogs caps the retained script console output.
const (
	maxScriptLogs     = 500
	doubleClickWindow = 450 * time.Millisecond
)

// requestDoneMsg is delivered when a background request (scripts + HTTP)
// completes.
type requestDoneMsg struct {
	result *bru.RunResult
	label  string // e.g. "GET Get User", used as console separator
	req    *bru.BrunoRequest
}

func NewModel(coll *bru.BrunoCollection) Model {
	m := Model{
		Coll:              coll,
		Theme:             theme.Mocha,
		ActiveTab:         "headers",
		ActiveRespTab:     "body",
		ActiveTabIdx:      -1,
		bodyCache:         &bodyCache{},
		StatusMsg:         "Ready",
		ExpandedFolders:   make(map[string]bool),
		ModifiedRequests:  make(map[string]bool),
		EnvModalFocusPane: "envs",
		OAuth:             bru.NewOAuth2Manager(""),
	}

	// Expand all folders by default
	var markExpanded func(f *bru.BrunoFolder)
	markExpanded = func(f *bru.BrunoFolder) {
		m.ExpandedFolders[f.ID] = true
		for _, sub := range f.Folders {
			markExpanded(sub)
		}
	}
	for _, f := range coll.Folders {
		markExpanded(f)
	}

	m.rebuildTreeItems()
	if len(m.VisibleItems) > 0 {
		for i, it := range m.VisibleItems {
			if it.Type == "request" {
				m.SelectedIdx = i
				m.openRequestTab(it.Request)
				break
			}
		}
	}
	m.syncSidebarOffset()
	return m
}

func (m *Model) rebuildTreeItems() {
	if m.Search != nil && strings.TrimSpace(m.Search.Query) != "" {
		m.VisibleItems = m.searchTree(m.Search.Query)
		m.SelectedIdx = min(max(m.SelectedIdx, 0), max(len(m.VisibleItems)-1, 0))
		m.syncSidebarOffset()
		return
	}
	var items []TreeItem

	for _, req := range m.Coll.Requests {
		items = append(items, TreeItem{Type: "request", Request: req, Depth: 0})
	}

	var walkFolders func(f *bru.BrunoFolder, depth int)
	walkFolders = func(f *bru.BrunoFolder, depth int) {
		expanded := m.ExpandedFolders[f.ID]
		items = append(items, TreeItem{Type: "folder", Folder: f, Depth: depth, Expanded: expanded})
		if expanded {
			for _, subF := range f.Folders {
				walkFolders(subF, depth+1)
			}
			for _, req := range f.Requests {
				items = append(items, TreeItem{Type: "request", Request: req, Depth: depth + 1})
			}
		}
	}

	for _, f := range m.Coll.Folders {
		walkFolders(f, 0)
	}

	m.VisibleItems = items
	if m.SelectedIdx >= len(m.VisibleItems) {
		m.SelectedIdx = len(m.VisibleItems) - 1
	}
	if m.SelectedIdx < 0 {
		m.SelectedIdx = 0
	}
}

func (m *Model) rebuildTree() {
	m.rebuildTreeItems()
	m.selectCurrentItem()
}

func (m Model) layoutDimensions() (sidebarW, contentW, bodyH, reqH, respH int) {
	W := m.Width
	H := m.Height

	headerH := 5
	statusH := 1
	bodyH = H - headerH - statusH
	if bodyH < 4 {
		bodyH = 4
	}

	sidebarW = W * 30 / 100
	if sidebarW < 24 {
		sidebarW = 24
	}
	if sidebarW > 45 {
		sidebarW = 45
	}
	contentW = W - sidebarW
	if contentW < 20 {
		contentW = 20
	}

	paneH := bodyH - tabBarH
	if paneH < 2 {
		paneH = 2
	}
	reqH = paneH * 52 / 100
	respH = paneH - reqH
	return
}

func (m Model) Init() tea.Cmd {
	return tea.SetWindowTitle("brui")
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.Width = msg.Width
		m.Height = msg.Height
		m.syncTabScroll()
		return m, nil

	case tea.KeyMsg:
		m.Hover = nil
		if m.IsHelpModalOpen {
			return m.handleHelpModalKeys(msg)
		}
		if m.CollectionPicker != nil {
			return m.handleCollectionPickerKeys(msg)
		}
		if m.CurlExport != nil {
			return m.handleCurlExportKeys(msg)
		}
		if m.CurlImport != nil {
			return m.handleCurlImportKeys(msg)
		}
		if m.OAuthPrompt != nil {
			return m.handleOAuthPromptKeys(msg)
		}
		if m.IsNewReqPromptOpen {
			return m.handleNewReqKeys(msg)
		}
		if m.IsEnvPromptOpen {
			return m.handleEnvPromptKeys(msg)
		}
		if m.IsEnvModalOpen {
			return m.handleEnvModalKeys(msg)
		}
		if m.IsEditingURL {
			return m.handleURLEditKeys(msg)
		}
		if m.IsEditingContent {
			return m.handleContentEditKeys(msg)
		}
		if m.Search != nil {
			return m.handleSearchKeys(msg)
		}
		return m.handleNormalKeys(msg)

	case tea.MouseMsg:
		if msg.Action == tea.MouseActionMotion && msg.Button == tea.MouseButtonNone {
			m.updateHover(msg.X, msg.Y)
			return m, nil
		}
		m.Hover = nil
		if m.OAuthPrompt != nil {
			return m, nil // the login dialog is modal
		}
		return m.handleMouse(msg)

	case requestDoneMsg:
		m.applyRunResultFor(msg.result, msg.label, msg.req)
		return m, nil

	case oauthPromptMsg:
		m.OAuthPrompt = &oauthPromptState{Prompt: msg.prompt}
		m.StatusMsg = "Complete the OAuth2 login in your browser"
		if msg.prompt.Automatic {
			m.StatusMsg = "Log in in the window that opened; brui continues automatically  [Esc] Cancel"
		}
		return m, waitForPrompt(msg.ch)

	case oauthDoneMsg:
		m.applyOAuthDone(msg)
		return m, nil

	case spinnerTickMsg:
		cmd := m.onSpinnerTick(msg) // before returning m: it updates the frame
		return m, cmd
	}

	return m, nil
}

// sendCurrentRequest commits any pending inline edit and runs the whole
// pipeline (pre-request scripts, HTTP call, post-response script) in the
// background on private copies, so slow scripts or bru.runRequest calls never
// freeze the UI and never race with it. Esc cancels it.
func (m *Model) sendCurrentRequest() tea.Cmd {
	if m.SelectedRequest == nil {
		m.StatusMsg = "No request selected"
		return nil
	}
	if m.IsSending {
		m.StatusMsg = "A request is already in flight..."
		return nil
	}
	m.commitPendingEdits()
	if m.findTab(m.SelectedRequest) < 0 {
		m.openRequestTab(m.SelectedRequest)
	}

	// Scripts run on a copy: req.setHeader/setUrl/... must affect only this
	// execution, never the request in the editor (which may be saved to disk).
	targetReq := m.SelectedRequest
	req := targetReq.Clone()
	coll := m.Coll.CloneForExecution()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelSend = cancel
	m.IsSending = true
	m.sendingReq = targetReq
	m.StatusMsg = fmt.Sprintf("Sending %s %s...  [Esc] Cancel", req.Method, req.Name)
	label := fmt.Sprintf("%s %s", req.Method, req.Name)
	prompt, listen, done := newPromptChannel(ctx)
	opts := bru.RunOptions{OAuth2: m.OAuth, Prompt: prompt}
	run := func() tea.Msg {
		defer cancel()
		defer done()
		return requestDoneMsg{result: bru.RunWithScripts(ctx, req, coll, opts), label: label, req: targetReq}
	}
	return tea.Batch(run, listen, m.startSpinner(label))
}

// cancelCurrentRequest aborts the in-flight request, if any.
func (m *Model) cancelCurrentRequest() {
	if m.IsSending && m.cancelSend != nil {
		m.cancelSend()
		m.StatusMsg = "Cancelling request..."
	}
}

// applyRunResult merges the outcome of a background run into the model. It
// runs on the UI goroutine, the only place the live collection is mutated.
func (m *Model) applyRunResult(r *bru.RunResult, label string) {
	m.applyRunResultFor(r, label, m.sendingReq)
}

func (m *Model) applyRunResultFor(r *bru.RunResult, label string, target *bru.BrunoRequest) {
	m.IsSending = false
	m.sendingReq = nil
	m.cancelSend = nil
	m.OAuthPrompt = nil

	if m.Coll.RuntimeVariables == nil {
		m.Coll.RuntimeVariables = map[string]any{}
	}
	for k, v := range r.RuntimeVariables {
		m.Coll.RuntimeVariables[k] = v
	}
	hasErrorLogs := false
	if len(r.Logs) > 0 {
		m.ScriptLogs = append(m.ScriptLogs, bru.ConsoleLogEntry{
			Timestamp: time.Now().Format("15:04:05"), Type: "run", Message: label,
		})
		m.ScriptLogs = append(m.ScriptLogs, r.Logs...)
		if over := len(m.ScriptLogs) - maxScriptLogs; over > 0 {
			m.ScriptLogs = m.ScriptLogs[over:]
		}
		for _, l := range r.Logs {
			hasErrorLogs = hasErrorLogs || l.Type == "error"
		}
	}
	defer func() {
		if hasErrorLogs && m.ActiveRespTab != "console" {
			m.StatusMsg += "  (details in Console tab)"
		}
		if m.ActiveRespTab == "console" {
			m.scrollConsoleToEnd()
		}
	}()

	switch {
	case errors.Is(r.Err, context.Canceled):
		m.StatusMsg = "Request cancelled"
	case errors.Is(r.Err, bru.ErrScriptTimeout):
		m.StatusMsg = fmt.Sprintf("Error: %v (limit %s)", r.Err, bru.ScriptTimeout)
	case r.Err != nil:
		m.StatusMsg = fmt.Sprintf("Error: %v", r.Err)
	default:
		m.applyResponseToRequest(target, r.Response)
		if target != nil && m.SelectedRequest != target {
			m.StatusMsg = fmt.Sprintf("Done [%s]: %s (%dms)", target.Name, r.Response.StatusText, r.Response.DurationMs)
		} else {
			m.StatusMsg = fmt.Sprintf("Done: %s (%dms)", r.Response.StatusText, r.Response.DurationMs)
		}
		if r.AuthNote != "" {
			m.StatusMsg += "  |  OAuth2: " + r.AuthNote
		}
		if r.PostScriptErr != nil {
			m.StatusMsg += fmt.Sprintf("  |  %v", r.PostScriptErr)
		}
	}
}

// commitPendingEdits applies and closes any inline URL / content editing.
func (m *Model) commitPendingEdits() {
	if m.IsEditingURL {
		if m.SelectedRequest != nil && m.SelectedRequest.URL != m.URLEditText {
			m.SelectedRequest.URL = m.URLEditText
			bru.SyncParamsFromURL(m.SelectedRequest)
			m.ModifiedRequests[m.SelectedRequest.ID] = true
		}
		m.IsEditingURL = false
		m.ACCandidates = nil
		m.ACSelectedIdx = 0
	}
	if m.IsEditingContent {
		m.saveTabContent()
		m.IsEditingContent = false
	}
}

func (m *Model) handleMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.Width <= 0 || m.Height <= 0 {
		return *m, nil
	}

	if m.IsHelpModalOpen {
		return m.handleHelpModalMouse(msg)
	}

	// Clicking [?] Help on the bottom status bar opens the shortcuts modal
	// from any view (except while autocomplete is occupying the status bar).
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft &&
		msg.Y >= m.Height-1 && len(m.ACCandidates) == 0 && msg.X >= m.helpStatusButtonStartCol() {
		m.openHelpModal()
		return *m, nil
	}

	if m.CollectionPicker != nil {
		return m.handleCollectionPickerMouse(msg)
	}

	if m.CurlExport != nil {
		return m.handleCurlExportMouse(msg)
	}

	if m.CurlImport != nil {
		return m.handleCurlImportMouse(msg)
	}

	if m.IsEnvModalOpen {
		return m.handleEnvModalMouse(msg)
	}

	sidebarW, contentW, bodyH, reqH, respH := m.layoutDimensions()
	_ = respH
	reqTop := 5 + tabBarH
	respTop := reqTop + reqH

	// 0. Request Tab Bar (row 5, cols sidebarW..Width-1)
	if msg.X >= sidebarW && msg.Y == 5 {
		m.handleTabBarMouse(msg, msg.X-sidebarW, contentW)
		return *m, nil
	}

	// 1. Mouse Wheel Scrolling
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown || msg.Button == tea.MouseButtonWheelLeft || msg.Button == tea.MouseButtonWheelRight {
		innerH := bodyH - 2
		if innerH < 1 {
			innerH = 1
		}

		// Over sidebar
		if msg.X < sidebarW && msg.Y >= 5 && msg.Y < 5+bodyH {
			if msg.Button == tea.MouseButtonWheelUp {
				if m.SidebarOffset > 0 {
					m.SidebarOffset--
				}
				if m.SelectedIdx > m.SidebarOffset+innerH-1 {
					m.SelectedIdx = m.SidebarOffset + innerH - 1
					m.selectCurrentItem()
				}
			} else if msg.Button == tea.MouseButtonWheelDown {
				maxOffset := len(m.VisibleItems) - innerH
				if maxOffset < 0 {
					maxOffset = 0
				}
				if m.SidebarOffset < maxOffset {
					m.SidebarOffset++
				}
				if m.SelectedIdx < m.SidebarOffset {
					m.SelectedIdx = m.SidebarOffset
					m.selectCurrentItem()
				}
			}
			return *m, nil
		}

		// Over Request Pane
		if msg.X >= sidebarW && msg.Y >= reqTop && msg.Y < respTop {
			if m.IsEditingContent {
				if msg.Button == tea.MouseButtonWheelUp {
					if m.ContentScroll > 0 {
						m.ContentScroll--
					}
				} else if msg.Button == tea.MouseButtonWheelDown {
					m.ContentScroll++
				}
			} else {
				if msg.Button == tea.MouseButtonWheelUp {
					if m.ReqScroll > 0 {
						m.ReqScroll--
					}
				} else if msg.Button == tea.MouseButtonWheelDown {
					m.ReqScroll++
				}
			}
			return *m, nil
		}

		// Over Response Pane
		if msg.X >= sidebarW && msg.Y >= respTop && msg.Y < 5+bodyH {
			if msg.Button == tea.MouseButtonWheelUp {
				if m.RespScroll > 0 {
					m.RespScroll -= 2
					if m.RespScroll < 0 {
						m.RespScroll = 0
					}
				}
			} else if msg.Button == tea.MouseButtonWheelDown {
				m.RespScroll += 2
			}
			return *m, nil
		}

		return *m, nil
	}

	// 2. Left Button Click
	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		// A. Header (rows 0..4)
		if msg.Y >= 0 && msg.Y < 5 {
			if msg.Y == 2 {
				// Line 2: " <dog2>  Collection [C]: [name]   Env [E]: [env]"
				collEnd := 12 + 16 + len(m.Coll.Name) + 2
				if msg.X >= collEnd {
					m.openEnvironmentModal()
				} else if msg.X >= 11 {
					m.OpenCollectionPicker(false)
				}
			}
			return *m, nil
		}

		// B. Sidebar (cols 0..sidebarW-1, rows 5..5+bodyH-1)
		if msg.X < sidebarW && msg.Y >= 5 && msg.Y < 5+bodyH {
			firstRow := 6
			if m.Search != nil {
				firstRow++ // search box
			}
			if msg.Y >= firstRow && msg.Y < 5+bodyH-1 {
				row := msg.Y - firstRow
				targetIdx := m.sidebarViewOffset() + row
				if targetIdx >= 0 && targetIdx < len(m.VisibleItems) {
					m.SelectedIdx = targetIdx
					it := m.VisibleItems[targetIdx]
					if m.Search != nil {
						m.acceptSearch()
						return *m, nil
					}
					if it.Type == "folder" {
						m.lastSidebarClickTime = time.Time{}
						m.ExpandedFolders[it.Folder.ID] = !m.ExpandedFolders[it.Folder.ID]
						m.rebuildTree()
					} else {
						now := time.Now()
						isDoubleClick := m.lastSidebarClickIdx == targetIdx &&
							!m.lastSidebarClickTime.IsZero() &&
							now.Sub(m.lastSidebarClickTime) <= doubleClickWindow
						if isDoubleClick {
							m.lastSidebarClickTime = time.Time{}
							m.openRequestTab(it.Request)
						} else {
							m.lastSidebarClickIdx = targetIdx
							m.lastSidebarClickTime = now
							m.selectCurrentItem()
						}
					}
				}
			}
			return *m, nil
		}

		// C. Request Pane (cols sidebarW..Width-1, rows reqTop..respTop-1)
		if msg.X >= sidebarW && msg.Y >= reqTop && msg.Y < respTop {
			relX := msg.X - sidebarW - 1
			if relX < 0 {
				relX = 0
			}

			// First inner row (reqTop+1): Method badge + URL
			if msg.Y == reqTop+1 && m.SelectedRequest != nil {
				badgeW := len(m.SelectedRequest.Method) + 4 // e.g. "[ GET ]" -> 7
				if relX >= 1 && relX <= 1+badgeW {
					m.cycleMethod()
					m.IsEditingURL = false
					m.ACCandidates = nil
					return *m, nil
				}
				urlStartCol := 1 + badgeW + 2 // " [ GET ]  " -> 1 + 7 + 2 = 10
				if relX >= urlStartCol {
					m.IsEditingURL = true
					m.URLEditText = m.SelectedRequest.URL
					clickCol := relX - urlStartCol
					if clickCol < 0 {
						clickCol = 0
					}
					m.URLCursor = runeOffset(m.URLEditText, clickCol)
					m.updateAutocomplete()
					m.StatusMsg = "Editing URL. [Enter/Esc] Done  [Ctrl+S] Save"
				}
				return *m, nil
			}

			// Second inner row (reqTop+2): Request Tabs
			if msg.Y == reqTop+2 {
				m.IsEditingURL = false
				m.ACCandidates = nil
				m.ReqScroll = 0
				if relX < 15 {
					m.ActiveTab = "headers"
				} else if relX < 28 {
					m.ActiveTab = "params"
				} else if relX < 39 {
					m.ActiveTab = "body"
				} else if relX < 50 {
					m.ActiveTab = "auth"
				} else {
					m.ActiveTab = "docs"
				}
				if m.IsEditingContent {
					m.startEditingContent()
				}
				return *m, nil
			}

			// Separator row (reqTop+3): clickable [Y] cURL and [P] Import buttons
			if msg.Y == reqTop+3 && m.SelectedRequest != nil {
				innerW := contentW - 2
				expStart, expEnd, impStart, impEnd := reqActionButtonRanges(innerW)
				if expStart >= 0 && relX >= expStart && relX < expEnd {
					m.openCurlExportModal()
					return *m, nil
				}
				if impStart >= 0 && relX >= impStart && relX < impEnd {
					m.openCurlImportModal()
					return *m, nil
				}
			}

			// Rows >= reqTop+3: Content area click to edit
			if msg.Y >= reqTop+3 && m.SelectedRequest != nil {
				m.IsEditingURL = false
				m.ACCandidates = nil
				rowInContent := msg.Y - (reqTop + 4)
				if rowInContent < 0 {
					rowInContent = 0
				}
				if !m.IsEditingContent {
					m.startEditingContent()
				}
				targetLineIdx := m.ReqScroll + rowInContent
				lines := strings.Split(m.ContentEditText, "\n")
				if targetLineIdx >= len(lines) {
					targetLineIdx = len(lines) - 1
				}
				if targetLineIdx < 0 {
					targetLineIdx = 0
				}
				offset := 0
				for i := 0; i < targetLineIdx; i++ {
					offset += len(lines[i]) + 1
				}
				clickCol := relX - 1
				if clickCol < 0 {
					clickCol = 0
				}
				if targetLineIdx < len(lines) {
					m.ContentCursor = offset + runeOffset(lines[targetLineIdx], clickCol)
				} else {
					m.ContentCursor = offset
				}
				return *m, nil
			}

			return *m, nil
		}

		// D. Response Pane (cols sidebarW..Width-1, rows respTop..5+bodyH-1)
		if msg.X >= sidebarW && msg.Y >= respTop && msg.Y < 5+bodyH {
			relX := msg.X - sidebarW - 1
			// Row respTop+1: Response tabs & status
			if msg.Y == respTop+1 {
				for _, tr := range m.respTabRanges() {
					if relX >= tr.start && relX < tr.end {
						m.setRespTab(tr.id)
						return *m, nil
					}
				}
				if m.LastResponse == nil {
					return *m, m.sendCurrentRequest()
				}
			}
			return *m, nil
		}

		// E. Status Bar (last row)
		if msg.Y >= m.Height-1 {
			if len(m.ACCandidates) > 0 {
				if msg.X >= m.Width-18 {
					m.ACCandidates = nil
					m.ACSelectedIdx = 0
				} else {
					m.acceptAutocomplete()
				}
			}
			return *m, nil
		}

	}

	return *m, nil
}

func (m *Model) handleURLEditKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyCtrlR, tea.KeyF5:
		return *m, m.sendCurrentRequest()

	case tea.KeyCtrlY:
		m.openCurlExportModal()
		return *m, nil

	case tea.KeyCtrlS:
		m.commitPendingEdits()
		if m.findTab(m.SelectedRequest) < 0 {
			m.openRequestTab(m.SelectedRequest)
		}
		_ = m.saveCurrentRequest()
		return *m, nil

	case tea.KeyEsc:
		m.IsEditingURL = false
		m.ACCandidates = nil
		m.ACSelectedIdx = 0
		return *m, nil

	case tea.KeyEnter:
		if len(m.ACCandidates) > 0 {
			m.acceptAutocomplete()
			return *m, nil
		}
		m.IsEditingURL = false
		if m.SelectedRequest != nil {
			if m.SelectedRequest.URL != m.URLEditText {
				m.SelectedRequest.URL = m.URLEditText
				bru.SyncParamsFromURL(m.SelectedRequest)
				m.ModifiedRequests[m.SelectedRequest.ID] = true
				m.StatusMsg = "URL updated. Press [S] to save to disk."
			}
		}
		return *m, nil

	case tea.KeyTab:
		if len(m.ACCandidates) > 0 {
			m.acceptAutocomplete()
		}
		return *m, nil

	case tea.KeyBackspace:
		if m.URLCursor > 0 && len(m.URLEditText) > 0 {
			m.URLEditText, m.URLCursor = deleteBefore(m.URLEditText, m.URLCursor)
			m.updateAutocomplete()
		}
		return *m, nil

	case tea.KeyDelete:
		if m.URLCursor < len(m.URLEditText) {
			m.URLEditText = deleteAfter(m.URLEditText, m.URLCursor)
			m.updateAutocomplete()
		}
		return *m, nil

	case tea.KeyLeft:
		if len(m.ACCandidates) > 0 {
			if m.ACSelectedIdx > 0 {
				m.ACSelectedIdx--
			} else {
				m.ACSelectedIdx = len(m.ACCandidates) - 1
			}
			return *m, nil
		}
		if m.URLCursor > 0 {
			m.URLCursor = prevBoundary(m.URLEditText, m.URLCursor)
			m.updateAutocomplete()
		}
		return *m, nil

	case tea.KeyRight:
		if len(m.ACCandidates) > 0 {
			if m.ACSelectedIdx < len(m.ACCandidates)-1 {
				m.ACSelectedIdx++
			} else {
				m.ACSelectedIdx = 0
			}
			return *m, nil
		}
		if m.URLCursor < len(m.URLEditText) {
			m.URLCursor = nextBoundary(m.URLEditText, m.URLCursor)
			m.updateAutocomplete()
		}
		return *m, nil

	case tea.KeyHome, tea.KeyCtrlA:
		m.URLCursor = 0
		m.updateAutocomplete()
		return *m, nil

	case tea.KeyEnd, tea.KeyCtrlE:
		m.URLCursor = len(m.URLEditText)
		m.updateAutocomplete()
		return *m, nil

	case tea.KeyRunes:
		ch := string(msg.Runes)
		m.URLEditText = m.URLEditText[:m.URLCursor] + ch + m.URLEditText[m.URLCursor:]
		m.URLCursor += len(ch)
		m.updateAutocomplete()
		return *m, nil
	}

	return *m, nil
}

func (m *Model) startEditingContent() {
	if m.SelectedRequest == nil {
		return
	}
	m.IsEditingContent = true
	m.IsEditingURL = false
	m.ACCandidates = nil

	req := m.SelectedRequest
	switch m.ActiveTab {
	case "headers":
		var lines []string
		for _, h := range req.Headers {
			if h.Enabled {
				lines = append(lines, fmt.Sprintf("%s: %s", h.Name, h.Value))
			} else {
				lines = append(lines, fmt.Sprintf("# %s: %s", h.Name, h.Value))
			}
		}
		m.ContentEditText = strings.Join(lines, "\n")
	case "params":
		var lines []string
		for _, p := range req.Params {
			name := p.Name
			if p.Type == bru.ParamTypePath {
				name = ":" + name
			}
			if p.Enabled {
				lines = append(lines, fmt.Sprintf("%s = %s", name, p.Value))
			} else {
				lines = append(lines, fmt.Sprintf("# %s = %s", name, p.Value))
			}
		}
		m.ContentEditText = strings.Join(lines, "\n")
	case "body":
		m.ContentEditText = req.BodyContent
	case "auth":
		m.ContentEditText = req.AuthBearerToken
	case "docs":
		m.ContentEditText = req.Docs
	default:
		m.ContentEditText = ""
	}
	m.ContentCursor = len(m.ContentEditText)
	m.ContentScroll = 0
	m.StatusMsg = fmt.Sprintf("Editing %s. [Esc] Done  [Ctrl+S] Save  [Enter] Newline", m.ActiveTab)
}

func (m *Model) saveTabContent() {
	if m.SelectedRequest == nil {
		return
	}
	req := m.SelectedRequest
	switch m.ActiveTab {
	case "headers":
		var newReqHeaders []bru.BruHeader
		lines := strings.Split(m.ContentEditText, "\n")
		for _, l := range lines {
			trimmed := strings.TrimSpace(l)
			if trimmed == "" {
				continue
			}
			enabled := true
			if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "~") {
				enabled = false
				trimmed = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(trimmed, "#"), "~"))
			}
			idx := strings.Index(trimmed, ":")
			if idx > 0 {
				name := strings.TrimSpace(trimmed[:idx])
				val := strings.TrimSpace(trimmed[idx+1:])
				newReqHeaders = append(newReqHeaders, bru.BruHeader{
					Name:    name,
					Value:   val,
					Enabled: enabled,
				})
			}
		}
		req.Headers = newReqHeaders
		m.ModifiedRequests[req.ID] = true

	case "params":
		var newParams []bru.BruParam
		lines := strings.Split(m.ContentEditText, "\n")
		for _, l := range lines {
			trimmed := strings.TrimSpace(l)
			if trimmed == "" {
				continue
			}
			enabled := true
			if strings.HasPrefix(trimmed, "#") {
				enabled = false
				trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "#"))
			}
			idx := strings.Index(trimmed, "=")
			if idx > 0 {
				name := strings.TrimSpace(trimmed[:idx])
				val := strings.TrimSpace(trimmed[idx+1:])
				typ := bru.ParamTypeQuery
				if strings.HasPrefix(name, ":") {
					typ = bru.ParamTypePath
					name = strings.TrimPrefix(name, ":")
				}
				newParams = append(newParams, bru.BruParam{
					Name:    name,
					Value:   val,
					Enabled: enabled,
					Type:    typ,
				})
			}
		}
		req.Params = newParams
		bru.SyncURLFromParams(req)
		m.ModifiedRequests[req.ID] = true

	case "body":
		req.BodyContent = m.ContentEditText
		m.ModifiedRequests[req.ID] = true

	case "auth":
		req.AuthBearerToken = m.ContentEditText
		m.ModifiedRequests[req.ID] = true

	case "docs":
		req.Docs = m.ContentEditText
		m.ModifiedRequests[req.ID] = true
	}
}

func (m *Model) moveContentCursorUp() {
	if m.ContentCursor == 0 {
		return
	}
	text := m.ContentEditText
	cur := m.ContentCursor
	lineStart := strings.LastIndex(text[:cur], "\n")
	col := runeCol(text[lineStart+1:], cur-(lineStart+1))
	if lineStart <= 0 {
		m.ContentCursor = 0
		return
	}
	prevLineEnd := lineStart
	prevLineStart := strings.LastIndex(text[:prevLineEnd], "\n")
	var prevLineLen int
	if prevLineStart == -1 {
		prevLineStart = 0
		prevLineLen = prevLineEnd
	} else {
		prevLineStart = prevLineStart + 1
		prevLineLen = prevLineEnd - prevLineStart
	}
	m.ContentCursor = prevLineStart + runeOffset(text[prevLineStart:prevLineStart+prevLineLen], col)
}

func (m *Model) moveContentCursorDown() {
	text := m.ContentEditText
	cur := m.ContentCursor
	if cur >= len(text) {
		return
	}
	lineStart := strings.LastIndex(text[:cur], "\n")
	col := runeCol(text[lineStart+1:], cur-(lineStart+1))
	nextNL := strings.Index(text[cur:], "\n")
	if nextNL == -1 {
		m.ContentCursor = len(text)
		return
	}
	nextLineStart := cur + nextNL + 1
	nextNextNL := strings.Index(text[nextLineStart:], "\n")
	var nextLineLen int
	if nextNextNL == -1 {
		nextLineLen = len(text) - nextLineStart
	} else {
		nextLineLen = nextNextNL
	}
	m.ContentCursor = nextLineStart + runeOffset(text[nextLineStart:nextLineStart+nextLineLen], col)
}

func (m *Model) handleContentEditKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.saveTabContent()
		m.IsEditingContent = false
		m.StatusMsg = fmt.Sprintf("Finished editing %s. Press [S] to save to disk.", m.ActiveTab)
		return *m, nil

	case tea.KeyCtrlS:
		m.saveTabContent()
		m.IsEditingContent = false
		_ = m.saveCurrentRequest()
		return *m, nil

	case tea.KeyCtrlY:
		m.openCurlExportModal()
		return *m, nil

	case tea.KeyCtrlR, tea.KeyF5:
		return *m, m.sendCurrentRequest()

	case tea.KeyEnter:
		m.ContentEditText = m.ContentEditText[:m.ContentCursor] + "\n" + m.ContentEditText[m.ContentCursor:]
		m.ContentCursor++
		m.saveTabContent()
		return *m, nil

	case tea.KeyBackspace:
		if m.ContentCursor > 0 && len(m.ContentEditText) > 0 {
			m.ContentEditText, m.ContentCursor = deleteBefore(m.ContentEditText, m.ContentCursor)
			m.saveTabContent()
		}
		return *m, nil

	case tea.KeyDelete:
		if m.ContentCursor < len(m.ContentEditText) {
			m.ContentEditText = deleteAfter(m.ContentEditText, m.ContentCursor)
			m.saveTabContent()
		}
		return *m, nil

	case tea.KeyLeft:
		if m.ContentCursor > 0 {
			m.ContentCursor = prevBoundary(m.ContentEditText, m.ContentCursor)
		}
		return *m, nil

	case tea.KeyRight:
		if m.ContentCursor < len(m.ContentEditText) {
			m.ContentCursor = nextBoundary(m.ContentEditText, m.ContentCursor)
		}
		return *m, nil

	case tea.KeyUp:
		m.moveContentCursorUp()
		return *m, nil

	case tea.KeyDown:
		m.moveContentCursorDown()
		return *m, nil

	case tea.KeyHome, tea.KeyCtrlA:
		text := m.ContentEditText
		cur := m.ContentCursor
		lineStart := strings.LastIndex(text[:cur], "\n")
		if lineStart == -1 {
			m.ContentCursor = 0
		} else {
			m.ContentCursor = lineStart + 1
		}
		return *m, nil

	case tea.KeyEnd, tea.KeyCtrlE:
		text := m.ContentEditText
		cur := m.ContentCursor
		nextNL := strings.Index(text[cur:], "\n")
		if nextNL == -1 {
			m.ContentCursor = len(text)
		} else {
			m.ContentCursor = cur + nextNL
		}
		return *m, nil

	case tea.KeyTab:
		indent := "  "
		m.ContentEditText = m.ContentEditText[:m.ContentCursor] + indent + m.ContentEditText[m.ContentCursor:]
		m.ContentCursor += len(indent)
		m.saveTabContent()
		return *m, nil

	case tea.KeyRunes:
		ch := string(msg.Runes)
		m.ContentEditText = m.ContentEditText[:m.ContentCursor] + ch + m.ContentEditText[m.ContentCursor:]
		m.ContentCursor += len(ch)
		m.saveTabContent()
		return *m, nil
	}

	return *m, nil
}

// expandOrEnter (→): opens a closed folder, or moves into an open one.
func (m *Model) expandOrEnter() {
	if m.SelectedIdx < 0 || m.SelectedIdx >= len(m.VisibleItems) {
		return
	}
	it := m.VisibleItems[m.SelectedIdx]
	if it.Type != "folder" {
		return
	}
	if !it.Expanded {
		m.ExpandedFolders[it.Folder.ID] = true
		m.rebuildTree()
		return
	}
	if next := m.SelectedIdx + 1; next < len(m.VisibleItems) && m.VisibleItems[next].Depth > it.Depth {
		m.SelectedIdx = next
		m.selectCurrentItem()
	}
}

// collapseOrParent (←): closes an open folder, otherwise selects the folder
// containing the current item.
func (m *Model) collapseOrParent() {
	if m.SelectedIdx < 0 || m.SelectedIdx >= len(m.VisibleItems) {
		return
	}
	it := m.VisibleItems[m.SelectedIdx]
	if it.Type == "folder" && it.Expanded {
		m.ExpandedFolders[it.Folder.ID] = false
		m.rebuildTree()
		return
	}
	for i := m.SelectedIdx - 1; i >= 0; i-- {
		if p := m.VisibleItems[i]; p.Type == "folder" && p.Depth == it.Depth-1 {
			m.SelectedIdx = i
			m.selectCurrentItem()
			return
		}
	}
}

func (m *Model) handleNormalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "ctrl+c":
		return *m, tea.Quit

	case "esc":
		m.cancelCurrentRequest()

	case "o", "O":
		return *m, m.fetchOAuthToken()

	case "up", "k":
		if m.SelectedIdx > 0 {
			m.SelectedIdx--
			m.selectCurrentItem()
		}

	case "down", "j":
		if m.SelectedIdx < len(m.VisibleItems)-1 {
			m.SelectedIdx++
			m.selectCurrentItem()
		}

	case "/", "ctrl+f":
		m.openSearch()

	case "right", "l":
		m.expandOrEnter()

	case "left", "h":
		m.collapseOrParent()

	case "enter":
		if m.SelectedIdx >= 0 && m.SelectedIdx < len(m.VisibleItems) {
			it := m.VisibleItems[m.SelectedIdx]
			if it.Type == "folder" {
				m.ExpandedFolders[it.Folder.ID] = !m.ExpandedFolders[it.Folder.ID]
				m.rebuildTree()
			} else if m.findTab(it.Request) < 0 || m.SelectedRequest != it.Request {
				m.openRequestTab(it.Request)
			} else {
				return *m, m.sendCurrentRequest()
			}
		}

	case "[", "ctrl+pgup":
		m.prevTab()

	case "]", "ctrl+pgdown":
		m.nextTab()

	case "ctrl+w":
		m.closeActiveTab()

	case "W":
		m.closeOtherTabs()

	case " ", "space", "ctrl+r", "f5":
		return *m, m.sendCurrentRequest()

	case "u", "U":
		if m.SelectedRequest != nil {
			m.IsEditingURL = true
			m.URLEditText = m.SelectedRequest.URL
			m.URLCursor = len(m.URLEditText)
			m.updateAutocomplete()
		}

	case "c", "C":
		m.OpenCollectionPicker(false)

	case "e", "E":
		m.openEnvironmentModal()

	case "m", "M":
		m.cycleMethod()

	case "s", "S":
		_ = m.saveCurrentRequest()

	case "i", "I":
		if m.SelectedRequest != nil {
			m.startEditingContent()
		}

	case "n", "N", "ctrl+n":
		m.openNewRequestPrompt()

	case "p", "P":
		m.openCurlImportModal()

	case "y", "Y", "ctrl+y":
		m.openCurlExportModal()

	case "t", "T":
		m.cycleTheme()

	case "?", "f1":
		m.openHelpModal()

	case "1":
		m.ActiveTab = "headers"
	case "2":
		m.ActiveTab = "params"
	case "3":
		m.ActiveTab = "body"
	case "4":
		m.ActiveTab = "auth"
	case "5":
		m.ActiveTab = "docs"

	case "tab":
		m.setRespTab(nextRespTab(m.ActiveRespTab))

	case "ctrl+l":
		if m.ActiveRespTab == "cookies" {
			bru.ActiveCookieJar().Clear()
			m.RespScroll = 0
			m.StatusMsg = "All cookies deleted"
			break
		}
		m.ScriptLogs = nil
		m.RespScroll = 0
		m.StatusMsg = "Console cleared"

	case "pgup", "ctrl+u":
		if m.RespScroll > 0 {
			m.RespScroll -= 5
			if m.RespScroll < 0 {
				m.RespScroll = 0
			}
		}

	case "pgdown", "ctrl+d":
		m.RespScroll += 5
	}

	return *m, nil
}

func (m *Model) executeCurrentRequest() {
	// Synchronous variant (used by tests / non-interactive callers).
	for _, msg := range runCmdSync(m.sendCurrentRequest()) {
		if done, ok := msg.(requestDoneMsg); ok {
			nm, _ := m.Update(done)
			*m = nm.(Model)
		}
	}
}

// runCmdSync runs cmd (expanding batches, in order) and returns its messages.
func runCmdSync(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, runCmdSync(c)...)
		}
		return out
	}
	if msg == nil {
		return nil
	}
	return []tea.Msg{msg}
}

func (m *Model) selectCurrentItem() {
	m.syncSidebarOffset()
	if m.SelectedIdx >= 0 && m.SelectedIdx < len(m.VisibleItems) {
		it := m.VisibleItems[m.SelectedIdx]
		if it.Type == "request" {
			m.previewRequest(it.Request)
		}
	}
}

func (m *Model) cycleEnvironment() {
	if len(m.Coll.Environments) == 0 {
		m.StatusMsg = "No environments defined"
		return
	}
	cur := m.Coll.ActiveEnvironment
	idx := -1
	for i, env := range m.Coll.Environments {
		if env.Name == cur {
			idx = i
			break
		}
	}
	nextIdx := (idx + 1) % len(m.Coll.Environments)
	m.Coll.ActiveEnvironment = m.Coll.Environments[nextIdx].Name
	m.StatusMsg = fmt.Sprintf("Environment switched to: [%s]", m.Coll.ActiveEnvironment)
}

func (m *Model) openEnvironmentModal() {
	m.IsEnvModalOpen = true
	m.EnvModalFocusPane = "envs"
	m.EnvModalVarIdx = 0
	idx := 0
	for i, env := range m.Coll.Environments {
		if env.Name == m.Coll.ActiveEnvironment {
			idx = i + 1
			break
		}
	}
	m.EnvModalSelectedIdx = idx
	m.StatusMsg = "Environment Manager open. [Tab] Focus Vars  [↑/↓] Select  [Enter] Activate  [Esc] Close"
}

func (m *Model) getSelectedEnv() *bru.BrunoEnvironment {
	if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
		return m.Coll.Environments[m.EnvModalSelectedIdx-1]
	}
	return nil
}

func (m *Model) getSelectedEnvVarKeys() []string {
	env := m.getSelectedEnv()
	if env == nil {
		return nil
	}
	return envVarKeys(env)
}

func (m *Model) saveEnvironment(env *bru.BrunoEnvironment) error {
	if env == nil {
		return nil
	}
	if env.FilePath == "" {
		envDir := filepath.Join(m.Coll.Path, "environments")
		_ = os.MkdirAll(envDir, 0755)
		env.FilePath = filepath.Join(envDir, env.Name+".bru")
	}
	raw := bru.SerializeEnvironment(env)
	err := os.WriteFile(env.FilePath, []byte(raw), 0644)
	if err != nil {
		m.StatusMsg = fmt.Sprintf("Failed to save env %s: %v", env.Name, err)
		return err
	}
	m.StatusMsg = fmt.Sprintf("Saved environment: %s", filepath.Base(env.FilePath))
	return nil
}

func (m *Model) handleEnvModalKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	totalEnvs := len(m.Coll.Environments) + 1

	switch msg.String() {
	case "esc", "q", "ctrl+c":
		if m.EnvModalFocusPane == "vars" {
			m.EnvModalFocusPane = "envs"
			m.StatusMsg = "Focused on Environments. [↑/↓] Select  [Enter] Activate  [Tab] Vars"
			return *m, nil
		}
		m.IsEnvModalOpen = false
		m.StatusMsg = "Ready"
		return *m, nil

	case "tab":
		if m.EnvModalFocusPane == "envs" {
			if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
				m.EnvModalFocusPane = "vars"
				m.EnvModalVarIdx = 0
				m.StatusMsg = "Focused on Variables. [↑/↓] Select  [Enter] Edit  [N] Add  [D] Delete  [Tab] Envs"
			}
		} else {
			m.EnvModalFocusPane = "envs"
			m.StatusMsg = "Focused on Environments. [↑/↓] Select  [Enter] Activate  [Tab] Vars"
		}
		return *m, nil

	case "left", "h":
		m.EnvModalFocusPane = "envs"
		return *m, nil

	case "right", "l":
		if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
			m.EnvModalFocusPane = "vars"
			m.EnvModalVarIdx = 0
		}
		return *m, nil

	case "up", "k":
		if m.EnvModalFocusPane == "vars" {
			if m.EnvModalVarIdx > 0 {
				m.EnvModalVarIdx--
			}
		} else {
			if m.EnvModalSelectedIdx > 0 {
				m.EnvModalSelectedIdx--
			}
		}
		return *m, nil

	case "down", "j":
		if m.EnvModalFocusPane == "vars" {
			varKeys := m.getSelectedEnvVarKeys()
			if m.EnvModalVarIdx < len(varKeys)-1 {
				m.EnvModalVarIdx++
			}
		} else {
			if m.EnvModalSelectedIdx < totalEnvs-1 {
				m.EnvModalSelectedIdx++
			}
		}
		return *m, nil

	case "enter", " ":
		if m.EnvModalFocusPane == "vars" {
			varKeys := m.getSelectedEnvVarKeys()
			if len(varKeys) > 0 && m.EnvModalVarIdx >= 0 && m.EnvModalVarIdx < len(varKeys) {
				m.openVarEditor(m.getSelectedEnv(), varKeys[m.EnvModalVarIdx])
			}
		} else {
			if m.EnvModalSelectedIdx == 0 {
				m.Coll.ActiveEnvironment = ""
				m.StatusMsg = "Environment disabled (No Environment)"
			} else {
				chosen := m.Coll.Environments[m.EnvModalSelectedIdx-1]
				m.Coll.ActiveEnvironment = chosen.Name
				m.StatusMsg = fmt.Sprintf("Environment switched to: [%s]", chosen.Name)
			}
		}
		return *m, nil

	case "n", "N":
		if m.EnvModalFocusPane == "vars" {
			if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
				m.IsEnvPromptOpen = true
				m.EnvPromptTitle = "NEW VARIABLE NAME"
				m.EnvPromptText = ""
				m.EnvPromptCursor = 0
				m.EnvPromptAction = "new_var_name"
			}
		} else {
			m.IsEnvPromptOpen = true
			m.EnvPromptTitle = "CREATE NEW ENVIRONMENT"
			m.EnvPromptText = ""
			m.EnvPromptCursor = 0
			m.EnvPromptAction = "new_env"
		}
		return *m, nil

	case "d", "D", "delete":
		if m.EnvModalFocusPane == "vars" {
			varKeys := m.getSelectedEnvVarKeys()
			if len(varKeys) > 0 && m.EnvModalVarIdx >= 0 && m.EnvModalVarIdx < len(varKeys) {
				key := varKeys[m.EnvModalVarIdx]
				env := m.getSelectedEnv()
				delete(env.Variables, key)
				if env.IsSecret(key) {
					env.SetSecret(key, false)
					_ = m.Coll.Secrets.Delete(m.Coll.Path, env.Name, key)
				}
				_ = m.saveEnvironment(env)
				if m.EnvModalVarIdx >= len(envVarKeys(env)) && m.EnvModalVarIdx > 0 {
					m.EnvModalVarIdx--
				}
				m.StatusMsg = fmt.Sprintf("Deleted variable [%s]", key)
			}
		}
		return *m, nil

	case "x", "X":
		if m.EnvModalFocusPane == "vars" {
			varKeys := m.getSelectedEnvVarKeys()
			if m.EnvModalVarIdx >= 0 && m.EnvModalVarIdx < len(varKeys) {
				m.toggleSecret(m.getSelectedEnv(), varKeys[m.EnvModalVarIdx])
			}
		}
		return *m, nil

	case "s", "S":
		if env := m.getSelectedEnv(); env != nil {
			_ = m.saveEnvironment(env)
		}
		return *m, nil
	}
	return *m, nil
}

func (m *Model) handleEnvPromptKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.IsEnvPromptOpen = false
		return *m, nil

	case tea.KeyCtrlT:
		m.EnvPromptReveal = !m.EnvPromptReveal
		return *m, nil

	case tea.KeyEnter:
		val := m.EnvPromptText
		switch m.EnvPromptAction {
		case "edit_var":
			if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
				env := m.Coll.Environments[m.EnvModalSelectedIdx-1]
				env.Variables[m.EnvPromptTempKey] = val
				_ = m.saveEnvironment(env)
				m.StatusMsg = fmt.Sprintf("Updated [%s] = %s", m.EnvPromptTempKey, val)
			}
			m.IsEnvPromptOpen = false

		case "edit_secret":
			if env := m.getSelectedEnv(); env != nil {
				m.StatusMsg = m.storeSecret(env, m.EnvPromptTempKey, val)
			}
			m.IsEnvPromptOpen = false

		case "new_var_name":
			key := strings.TrimSpace(val)
			if key != "" {
				m.EnvPromptTempKey = key
				m.EnvPromptTitle = fmt.Sprintf("VALUE FOR [%s]", key)
				m.EnvPromptText = ""
				m.EnvPromptCursor = 0
				m.EnvPromptAction = "new_var_val"
				return *m, nil
			}
			m.IsEnvPromptOpen = false

		case "new_var_val":
			if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
				env := m.Coll.Environments[m.EnvModalSelectedIdx-1]
				env.Variables[m.EnvPromptTempKey] = val
				_ = m.saveEnvironment(env)
				m.StatusMsg = fmt.Sprintf("Added variable [%s]", m.EnvPromptTempKey)
			}
			m.IsEnvPromptOpen = false

		case "new_env":
			name := strings.TrimSpace(val)
			if name != "" {
				newEnv := &bru.BrunoEnvironment{
					Name:      name,
					Variables: make(map[string]string),
				}
				m.Coll.Environments = append(m.Coll.Environments, newEnv)
				_ = m.saveEnvironment(newEnv)
				m.EnvModalSelectedIdx = len(m.Coll.Environments)
				m.StatusMsg = fmt.Sprintf("Created environment [%s]", name)
			}
			m.IsEnvPromptOpen = false
		}
		return *m, nil

	case tea.KeyBackspace:
		if m.EnvPromptCursor > 0 && len(m.EnvPromptText) > 0 {
			m.EnvPromptText, m.EnvPromptCursor = deleteBefore(m.EnvPromptText, m.EnvPromptCursor)
		}
		return *m, nil

	case tea.KeyDelete:
		if m.EnvPromptCursor < len(m.EnvPromptText) {
			m.EnvPromptText = deleteAfter(m.EnvPromptText, m.EnvPromptCursor)
		}
		return *m, nil

	case tea.KeyLeft:
		if m.EnvPromptCursor > 0 {
			m.EnvPromptCursor = prevBoundary(m.EnvPromptText, m.EnvPromptCursor)
		}
		return *m, nil

	case tea.KeyRight:
		if m.EnvPromptCursor < len(m.EnvPromptText) {
			m.EnvPromptCursor = nextBoundary(m.EnvPromptText, m.EnvPromptCursor)
		}
		return *m, nil

	case tea.KeyHome, tea.KeyCtrlA:
		m.EnvPromptCursor = 0
		return *m, nil

	case tea.KeyEnd, tea.KeyCtrlE:
		m.EnvPromptCursor = len(m.EnvPromptText)
		return *m, nil

	case tea.KeyRunes:
		ch := string(msg.Runes)
		m.EnvPromptText = m.EnvPromptText[:m.EnvPromptCursor] + ch + m.EnvPromptText[m.EnvPromptCursor:]
		m.EnvPromptCursor += len(ch)
		return *m, nil
	}
	return *m, nil
}

func (m *Model) handleEnvModalMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	modalW := m.Width * 75 / 100
	if modalW < 54 {
		modalW = 54
	}
	if modalW > 95 {
		modalW = 95
	}
	modalH := m.Height * 65 / 100
	if modalH < 14 {
		modalH = 14
	}
	if modalH > 26 {
		modalH = 26
	}

	startRow := (m.Height - modalH) / 2
	startCol := (m.Width - modalW) / 2
	totalEnvs := len(m.Coll.Environments) + 1
	leftW := (modalW - 2) * 35 / 100
	if leftW < 18 {
		leftW = 18
	}

	if msg.Button == tea.MouseButtonWheelUp {
		if m.EnvModalFocusPane == "vars" {
			if m.EnvModalVarIdx > 0 {
				m.EnvModalVarIdx--
			}
		} else {
			if m.EnvModalSelectedIdx > 0 {
				m.EnvModalSelectedIdx--
			}
		}
		return *m, nil
	}
	if msg.Button == tea.MouseButtonWheelDown {
		if m.EnvModalFocusPane == "vars" {
			varKeys := m.getSelectedEnvVarKeys()
			if m.EnvModalVarIdx < len(varKeys)-1 {
				m.EnvModalVarIdx++
			}
		} else {
			if m.EnvModalSelectedIdx < totalEnvs-1 {
				m.EnvModalSelectedIdx++
			}
		}
		return *m, nil
	}

	if msg.Action == tea.MouseActionPress && msg.Button == tea.MouseButtonLeft {
		if msg.X < startCol || msg.X >= startCol+modalW || msg.Y < startRow || msg.Y >= startRow+modalH {
			m.IsEnvModalOpen = false
			return *m, nil
		}

		relX := msg.X - startCol
		relY := msg.Y - startRow

		// Close button
		if relY <= 1 && relX >= modalW-14 {
			m.IsEnvModalOpen = false
			return *m, nil
		}

		// Left column (Envs)
		if relX <= leftW+1 {
			m.EnvModalFocusPane = "envs"
			if relY >= 2 && relY < modalH-2 {
				clickedEnvIdx := relY - 2
				if clickedEnvIdx >= 0 && clickedEnvIdx < totalEnvs {
					m.EnvModalSelectedIdx = clickedEnvIdx
					if clickedEnvIdx == 0 {
						m.Coll.ActiveEnvironment = ""
						m.StatusMsg = "Environment disabled (No Environment)"
					} else {
						chosen := m.Coll.Environments[clickedEnvIdx-1]
						m.Coll.ActiveEnvironment = chosen.Name
						m.StatusMsg = fmt.Sprintf("Environment switched to: [%s]", chosen.Name)
					}
					m.IsEnvModalOpen = false
					return *m, nil
				}
			}
		} else {
			// Right column (Vars)
			m.EnvModalFocusPane = "vars"
			varKeys := m.getSelectedEnvVarKeys()
			if relY >= 3 && relY < modalH-2 {
				clickedVarIdx := relY - 3
				if clickedVarIdx >= 0 && clickedVarIdx < len(varKeys) {
					m.EnvModalVarIdx = clickedVarIdx
					m.openVarEditor(m.getSelectedEnv(), varKeys[clickedVarIdx])
					return *m, nil
				}
			}
		}
	}
	return *m, nil
}

func (m *Model) openNewRequestPrompt() {
	m.IsNewReqPromptOpen = true
	m.NewReqStep = 0
	m.NewReqName = ""
	m.NewReqMethod = bru.MethodGet
	m.NewReqURL = "https://"
	m.StatusMsg = "New Request: enter details. [Tab] Next field  [Enter] Create  [Esc] Cancel"
}

func (m *Model) handleNewReqKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.IsNewReqPromptOpen = false
		m.StatusMsg = "Ready"
		return *m, nil

	case tea.KeyTab:
		m.NewReqStep = (m.NewReqStep + 1) % 3
		return *m, nil

	case tea.KeyShiftTab:
		m.NewReqStep = (m.NewReqStep + 2) % 3
		return *m, nil

	case tea.KeyEnter:
		if m.NewReqStep == 0 {
			if strings.TrimSpace(m.NewReqName) != "" {
				m.NewReqStep = 1
			}
			return *m, nil
		} else if m.NewReqStep == 1 {
			m.NewReqStep = 2
			return *m, nil
		} else {
			m.createNewRequest()
			m.IsNewReqPromptOpen = false
			return *m, nil
		}

	case tea.KeyLeft, tea.KeyRight:
		if m.NewReqStep == 1 {
			methods := []bru.HttpMethod{bru.MethodGet, bru.MethodPost, bru.MethodPut, bru.MethodPatch, bru.MethodDelete}
			idx := 0
			for i, meth := range methods {
				if meth == m.NewReqMethod {
					idx = i
					break
				}
			}
			if msg.Type == tea.KeyRight {
				m.NewReqMethod = methods[(idx+1)%len(methods)]
			} else {
				m.NewReqMethod = methods[(idx-1+len(methods))%len(methods)]
			}
			return *m, nil
		}

	case tea.KeyBackspace:
		if m.NewReqStep == 0 && len(m.NewReqName) > 0 {
			m.NewReqName = m.NewReqName[:len(m.NewReqName)-1]
		} else if m.NewReqStep == 2 && len(m.NewReqURL) > 0 {
			m.NewReqURL = m.NewReqURL[:len(m.NewReqURL)-1]
		}
		return *m, nil

	case tea.KeyRunes:
		ch := string(msg.Runes)
		if m.NewReqStep == 0 {
			m.NewReqName += ch
		} else if m.NewReqStep == 1 {
			switch strings.ToUpper(ch) {
			case "G":
				m.NewReqMethod = bru.MethodGet
			case "P":
				if m.NewReqMethod == bru.MethodPost {
					m.NewReqMethod = bru.MethodPut
				} else if m.NewReqMethod == bru.MethodPut {
					m.NewReqMethod = bru.MethodPatch
				} else {
					m.NewReqMethod = bru.MethodPost
				}
			case "D":
				m.NewReqMethod = bru.MethodDelete
			}
		} else if m.NewReqStep == 2 {
			m.NewReqURL += ch
		}
		return *m, nil
	}
	return *m, nil
}

func (m *Model) createNewRequest() {
	name := strings.TrimSpace(m.NewReqName)
	if name == "" {
		name = "New Request"
	}
	method := m.NewReqMethod
	if method == "" {
		method = bru.MethodGet
	}
	url := strings.TrimSpace(m.NewReqURL)

	targetDir := m.Coll.Path
	var targetFolder *bru.BrunoFolder

	if m.SelectedIdx >= 0 && m.SelectedIdx < len(m.VisibleItems) {
		it := m.VisibleItems[m.SelectedIdx]
		if it.Type == "folder" && it.Folder != nil {
			targetFolder = it.Folder
			if targetFolder.Path != "" {
				targetDir = targetFolder.Path
			}
		} else if it.Type == "request" && it.Request != nil && it.Request.FilePath != "" {
			targetDir = filepath.Dir(it.Request.FilePath)
			for _, f := range m.Coll.Folders {
				if f.Path == targetDir {
					targetFolder = f
					break
				}
			}
		}
	}

	slug := strings.ToLower(strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '_' || r == '-' {
			return r
		}
		if r == ' ' {
			return '-'
		}
		return -1
	}, name))
	if slug == "" {
		slug = "request"
	}

	filename := slug + ".bru"
	fullPath := filepath.Join(targetDir, filename)

	counter := 1
	for {
		if _, err := os.Stat(fullPath); os.IsNotExist(err) {
			break
		}
		filename = fmt.Sprintf("%s-%d.bru", slug, counter)
		fullPath = filepath.Join(targetDir, filename)
		counter++
	}

	newReq := &bru.BrunoRequest{
		ID:          strings.TrimSuffix(filename, ".bru"),
		Name:        name,
		Filename:    filename,
		FilePath:    fullPath,
		Method:      method,
		URL:         url,
		BodyType:    "json",
		BodyContent: "{\n  \n}",
		Headers:     []bru.BruHeader{},
		Params:      []bru.BruParam{},
	}

	raw := bru.SerializeRequest(newReq)
	if err := os.WriteFile(fullPath, []byte(raw), 0644); err != nil {
		m.StatusMsg = fmt.Sprintf("Error creating request file: %v", err)
		return
	}

	m.Coll.Requests = append(m.Coll.Requests, newReq)
	if targetFolder != nil {
		targetFolder.Requests = append(targetFolder.Requests, newReq)
	}

	m.rebuildTreeItems()

	for idx, item := range m.VisibleItems {
		if item.Type == "request" && item.Request != nil && item.Request.FilePath == fullPath {
			m.SelectedIdx = idx
			m.openRequestTab(item.Request)
			m.syncSidebarOffset()
			break
		}
	}

	m.StatusMsg = fmt.Sprintf("Created %s %s [%s]", method, name, filename)
}

func (m *Model) cycleMethod() {
	if m.SelectedRequest == nil {
		return
	}
	methods := []bru.HttpMethod{bru.MethodGet, bru.MethodPost, bru.MethodPut, bru.MethodPatch, bru.MethodDelete}
	idx := 0
	for i, meth := range methods {
		if meth == m.SelectedRequest.Method {
			idx = i
			break
		}
	}
	next := methods[(idx+1)%len(methods)]
	m.SelectedRequest.Method = next
	m.ModifiedRequests[m.SelectedRequest.ID] = true
	m.StatusMsg = fmt.Sprintf("Method changed to: %s", next)
}

// SetTheme selects a theme by name (case-insensitive). It reports whether the
// name matched a known theme.
func (m *Model) SetTheme(name string) bool {
	idx := theme.IndexByName(name)
	if idx < 0 {
		return false
	}
	m.ThemeIdx = idx
	m.Theme = theme.AllThemes[idx]
	return true
}

func (m *Model) cycleTheme() {
	m.ThemeIdx = (m.ThemeIdx + 1) % len(theme.AllThemes)
	m.Theme = theme.AllThemes[m.ThemeIdx]
	m.StatusMsg = fmt.Sprintf("Theme changed to: %s", m.Theme.Name)
	if m.OnThemeChange != nil {
		if err := m.OnThemeChange(m.Theme.Name); err != nil {
			m.StatusMsg = fmt.Sprintf("Theme changed to: %s (not saved: %v)", m.Theme.Name, err)
		}
	}
}

func (m *Model) saveCollectionBru() error {
	if m.Coll == nil || m.Coll.Path == "" {
		return nil
	}
	collBruPath := filepath.Join(m.Coll.Path, "collection.bru")
	raw := bru.SerializeCollectionBru(m.Coll)
	return os.WriteFile(collBruPath, []byte(raw), 0644)
}

func (m *Model) saveCurrentRequest() error {
	if m.SelectedRequest == nil || m.SelectedRequest.FilePath == "" {
		m.StatusMsg = "No request selected to save"
		return nil
	}
	raw := bru.SerializeRequest(m.SelectedRequest)
	err := os.WriteFile(m.SelectedRequest.FilePath, []byte(raw), 0644)
	if err != nil {
		m.StatusMsg = fmt.Sprintf("Save failed: %v", err)
		return err
	}
	delete(m.ModifiedRequests, m.SelectedRequest.ID)
	m.StatusMsg = fmt.Sprintf("Saved: %s", filepath.Base(m.SelectedRequest.FilePath))
	return nil
}

func (m *Model) getAutocompleteVariables() []AutocompleteCandidate {
	var list []AutocompleteCandidate
	seen := make(map[string]bool)

	dynamics := []string{"$uuid", "$guid", "guid", "uuid", "$timestamp", "timestamp", "$isoTimestamp", "$randomInt"}
	for _, d := range dynamics {
		list = append(list, AutocompleteCandidate{Name: d, Type: "dynamic", Val: "<dynamic>"})
		seen[d] = true
	}

	if m.Coll.ActiveEnvironment != "" {
		for _, env := range m.Coll.Environments {
			if env.Name == m.Coll.ActiveEnvironment {
				for _, k := range sortedKeys(env.Variables) {
					if !seen[k] && !env.IsSecret(k) {
						list = append(list, AutocompleteCandidate{Name: k, Type: "env", Val: env.Variables[k]})
						seen[k] = true
					}
				}
				for _, k := range env.SecretNames {
					if !seen[k] {
						list = append(list, AutocompleteCandidate{Name: k, Type: "secret", Val: "••••••"})
						seen[k] = true
					}
				}
			}
		}
	}

	runtimeKeys := make([]string, 0, len(m.Coll.RuntimeVariables))
	for k := range m.Coll.RuntimeVariables {
		runtimeKeys = append(runtimeKeys, k)
	}
	sort.Strings(runtimeKeys)
	for _, k := range runtimeKeys {
		if !seen[k] {
			list = append(list, AutocompleteCandidate{Name: k, Type: "runtime", Val: fmt.Sprintf("%v", m.Coll.RuntimeVariables[k])})
			seen[k] = true
		}
	}

	return list
}

func (m *Model) updateAutocomplete() {
	if !m.IsEditingURL {
		m.ACCandidates = nil
		m.ACSelectedIdx = 0
		return
	}

	beforeCursor := m.URLEditText[:m.URLCursor]
	idx := strings.LastIndex(beforeCursor, "{{")
	if idx == -1 {
		m.ACCandidates = nil
		m.ACSelectedIdx = 0
		return
	}

	if strings.Contains(beforeCursor[idx:], "}}") {
		m.ACCandidates = nil
		m.ACSelectedIdx = 0
		return
	}

	prefix := beforeCursor[idx+2:]
	for _, ch := range prefix {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '-' || ch == '$') {
			m.ACCandidates = nil
			m.ACSelectedIdx = 0
			return
		}
	}

	m.ACMatchPrefix = prefix
	m.ACMatchStart = idx + 2
	prefixLower := strings.ToLower(prefix)

	allVars := m.getAutocompleteVariables()
	var filtered []AutocompleteCandidate
	for _, v := range allVars {
		if strings.Contains(strings.ToLower(v.Name), prefixLower) {
			filtered = append(filtered, v)
			if len(filtered) >= 6 {
				break
			}
		}
	}

	m.ACCandidates = filtered
	if m.ACSelectedIdx >= len(m.ACCandidates) {
		if len(m.ACCandidates) > 0 {
			m.ACSelectedIdx = len(m.ACCandidates) - 1
		} else {
			m.ACSelectedIdx = 0
		}
	}
}

func (m *Model) acceptAutocomplete() {
	if len(m.ACCandidates) == 0 || m.ACSelectedIdx >= len(m.ACCandidates) {
		return
	}
	cand := m.ACCandidates[m.ACSelectedIdx]

	before := m.URLEditText[:m.ACMatchStart]
	after := m.URLEditText[m.URLCursor:]
	hasClosing := strings.HasPrefix(after, "}}")
	insertion := cand.Name
	if !hasClosing {
		insertion += "}}"
	}

	m.URLEditText = before + insertion + after
	m.URLCursor = len(before) + len(insertion)
	if hasClosing {
		m.URLCursor += 2
	}
	m.ACCandidates = nil
	m.ACSelectedIdx = 0
}

// baseView renders the screen without transient overlays (tooltips).
func (m Model) baseView() string {
	if m.Width <= 0 || m.Height <= 0 {
		return "Loading brui..."
	}

	sidebarW, contentW, bodyH, _, _ := m.layoutDimensions()

	header := m.renderHeader(m.Width, 5)
	statusBar := m.renderStatusBar(m.Width)

	sidebar := m.renderSidebar(sidebarW, bodyH)
	content := m.renderContent(contentW, bodyH)

	body := lipgloss.JoinHorizontal(lipgloss.Top, sidebar, content)
	screen := lipgloss.JoinVertical(lipgloss.Left, header, body, statusBar)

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

	return screen
}

// renderDogSprite draws the 9x6 Bruno pixel-art dog across 3 terminal rows.
// Solid pixels use cell backgrounds (" ") rather than full-block glyphs (█),
// and half-block transitions orient their background toward the adjacent
// same-color row so macOS terminals do not show dark horizontal line gaps.
func renderDogSprite() (string, string, string) {
	E := lipgloss.Color("#c97a2b")
	Y := lipgloss.Color("#f4aa42")
	K := lipgloss.Color("#11111b")
	R := lipgloss.Color("#ea5a47")

	dog1 := lipgloss.NewStyle().Foreground(E).Render("▄") +
		lipgloss.NewStyle().Background(E).Render(" ") +
		lipgloss.NewStyle().Background(Y).Render("     ") +
		lipgloss.NewStyle().Background(E).Render(" ") +
		lipgloss.NewStyle().Foreground(E).Render("▄")

	dog2 := lipgloss.NewStyle().Foreground(E).Render("▀") +
		lipgloss.NewStyle().Foreground(Y).Background(E).Render("▄") +
		lipgloss.NewStyle().Foreground(K).Background(Y).Render("▀") +
		lipgloss.NewStyle().Background(Y).Render(" ") +
		lipgloss.NewStyle().Foreground(K).Background(Y).Render("▄") +
		lipgloss.NewStyle().Background(Y).Render(" ") +
		lipgloss.NewStyle().Foreground(K).Background(Y).Render("▀") +
		lipgloss.NewStyle().Foreground(Y).Background(E).Render("▄") +
		lipgloss.NewStyle().Foreground(E).Render("▀")

	dog3 := "  " +
		lipgloss.NewStyle().Foreground(Y).Render("▀▀") +
		lipgloss.NewStyle().Background(R).Render(" ") +
		lipgloss.NewStyle().Foreground(Y).Render("▀▀") +
		"  "

	return dog1, dog2, dog3
}

func (m Model) renderHeader(width, height int) string {
	dog1, dog2, dog3 := renderDogSprite()

	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext))
	putStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Put)).Bold(true)
	optStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Success)).Bold(true)
	hintStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.BorderFocus))

	envName := m.Coll.ActiveEnvironment
	if envName == "" {
		envName = "None"
	}

	innerW := width - 2
	l1 := padAndPaint(fmt.Sprintf(" %s  %s %s", dog1, accent.Render("BRUI"), subtext.Render("- Bruno Terminal Client")), innerW, m.Theme.Fg, m.Theme.Bg)
	l2 := padAndPaint(fmt.Sprintf(" %s  %s %s   %s %s", dog2, subtext.Render("Collection [C]:"), putStyle.Render("["+m.Coll.Name+"]"), subtext.Render("Env [E]:"), optStyle.Render("["+envName+"]")), innerW, m.Theme.Fg, m.Theme.Bg)
	l3 := padAndPaint(fmt.Sprintf(" %s  %s", dog3, hintStyle.Render(m.headerHintText())), innerW, m.Theme.Fg, m.Theme.Bg)

	boxStyle := lipgloss.NewStyle().
		Width(width - 2).
		MaxWidth(width).
		Height(height - 2).
		MaxHeight(height).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.Border)).
		BorderBackground(lipgloss.Color(m.Theme.Bg)).
		Background(lipgloss.Color(m.Theme.Bg))

	return boxStyle.Render(strings.Join([]string{l1, l2, l3}, "\n"))
}

func (m Model) renderSidebar(width, height int) string {
	innerW := width - 2
	innerH := height - 2
	if innerH < 1 {
		innerH = 1
	}

	offset := m.sidebarViewOffset()
	var lines []string
	if m.Search != nil {
		lines = append(lines, m.searchBoxLine(innerW))
		innerH--
		if len(m.VisibleItems) == 0 {
			lines = append(lines, padAndPaint("  no matching requests", innerW, m.Theme.Subtext, m.Theme.Bg))
			innerH--
		}
	}

	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext))
	fStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Bold(true)

	for r := 0; r < innerH; r++ {
		idx := offset + r
		if idx >= len(m.VisibleItems) {
			lines = append(lines, padAndPaint("", innerW, m.Theme.Fg, m.Theme.Bg))
			continue
		}

		it := m.VisibleItems[idx]
		indent := strings.Repeat("  ", it.Depth)
		isSelected := (idx == m.SelectedIdx)

		var lineContent string
		if it.Type == "folder" {
			marker := "v"
			if !it.Expanded {
				marker = ">"
			}
			total := len(it.Folder.Requests) + len(it.Folder.Folders)
			fName := it.Folder.Name
			countStr := fmt.Sprintf(" (%d)", total)
			prefixLen := len(indent) + 2 + 1 // indent + "v " + "["
			suffixLen := 1 + len(countStr)   // "]" + countStr
			avail := innerW - prefixLen - suffixLen
			if avail < 0 {
				avail = 0
			}
			if len(fName) > avail {
				if avail > 1 {
					fName = fName[:avail-1] + "…"
				} else {
					fName = fName[:avail]
				}
			}

			if isSelected {
				mStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(lipgloss.Color(m.Theme.Selection)).Bold(true)
				sStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(lipgloss.Color(m.Theme.Selection))
				lineContent = fmt.Sprintf("%s%s [%s]%s", indent, mStyle.Render(marker), fName, sStyle.Render(countStr))
			} else {
				lineContent = fmt.Sprintf("%s%s [%s]%s", indent, fStyle.Render(marker), fName, subtext.Render(countStr))
			}
		} else {
			req := it.Request
			badgeColor := theme.MethodColor(string(req.Method), m.Theme)
			badgeText := fmt.Sprintf("%-4s", req.Method)
			name := req.Name
			modIndicator := ""
			if m.ModifiedRequests[req.ID] {
				modIndicator = " *"
			}
			prefixLen := len(indent) + 4 + 1
			avail := innerW - prefixLen - len(modIndicator)
			if avail < 0 {
				avail = 0
			}
			if len(name) > avail {
				if avail > 1 {
					name = name[:avail-1] + "…"
				} else {
					name = name[:avail]
				}
			}

			if isSelected {
				badge := lipgloss.NewStyle().
					Foreground(badgeColor).
					Background(lipgloss.Color(m.Theme.Selection)).
					Bold(true).
					Render(badgeText)
				lineContent = fmt.Sprintf("%s%s %s%s", indent, badge, name, modIndicator)
			} else {
				badge := lipgloss.NewStyle().
					Foreground(badgeColor).
					Bold(true).
					Render(badgeText)
				lineContent = fmt.Sprintf("%s%s %s%s", indent, badge, name, modIndicator)
			}
		}

		truncated := ansi.Truncate(lineContent, innerW, "")
		visW := ansi.StringWidth(truncated)
		padded := truncated
		if visW < innerW {
			padded += strings.Repeat(" ", innerW-visW)
		}

		if isSelected {
			lines = append(lines, paintLine(padded, m.Theme.SelectionFg, m.Theme.Selection))
		} else {
			lines = append(lines, paintLine(padded, m.Theme.Fg, m.Theme.Bg))
		}
	}

	boxStyle := lipgloss.NewStyle().
		Width(width - 2).
		MaxWidth(width).
		Height(height - 2).
		MaxHeight(height).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(lipgloss.Color(m.Theme.Bg)).
		Background(lipgloss.Color(m.Theme.Bg))

	return boxStyle.Render(strings.Join(lines, "\n"))
}

func (m Model) renderContent(width, height int) string {
	paneH := height - tabBarH
	if paneH < 2 {
		paneH = 2
	}
	reqH := paneH * 52 / 100
	respH := paneH - reqH

	tabBar := m.renderTabBar(width)
	reqPane := m.renderRequestPane(width, reqH)
	respPane := m.renderResponsePane(width, respH)

	return lipgloss.JoinVertical(lipgloss.Left, tabBar, reqPane, respPane)
}

func (m Model) renderRequestPane(width, height int) string {
	innerW := width - 2
	innerH := height - 2
	if innerH < 3 {
		innerH = 3
	}

	if m.SelectedRequest == nil {
		style := lipgloss.NewStyle().
			Width(width - 2).
			MaxWidth(width).
			Height(height - 2).
			MaxHeight(height).
			BorderStyle(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(m.Theme.Border)).
			BorderBackground(lipgloss.Color(m.Theme.Bg)).
			Background(lipgloss.Color(m.Theme.Bg)).
			Foreground(lipgloss.Color(m.Theme.Fg))
		return style.Render(padAndPaint(" No request selected", innerW, m.Theme.Fg, m.Theme.Bg))
	}

	req := m.SelectedRequest
	badgeColor := theme.MethodColor(string(req.Method), m.Theme)
	badge := lipgloss.NewStyle().Foreground(badgeColor).Bold(true).Render(fmt.Sprintf("[ %s ]", req.Method))

	var urlDisplay string
	if m.IsEditingURL {
		before, curChar, after := splitAtCursor(m.URLEditText, m.URLCursor)
		curBlock := lipgloss.NewStyle().
			Foreground(lipgloss.Color("#11111b")).
			Background(lipgloss.Color(m.Theme.Accent)).
			Bold(true).
			Render(curChar)
		urlDisplay = before + curBlock + after
	} else {
		urlDisplay = highlightVariables(req.URL, m.Theme)
	}

	line1 := padAndPaint(fmt.Sprintf(" %s  %s", badge, urlDisplay), innerW, m.Theme.Fg, m.Theme.Bg)

	tabs := []string{"Headers", "Params", "Body", "Auth", "Docs"}
	var tabStrs []string
	for i, t := range tabs {
		tl := strings.ToLower(t)
		if tl == m.ActiveTab {
			tabStrs = append(tabStrs, lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Bold(true).Render(fmt.Sprintf("[ %d:%s ]", i+1, t)))
		} else {
			tabStrs = append(tabStrs, lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Render(fmt.Sprintf("  %d:%s  ", i+1, t)))
		}
	}
	line2 := padAndPaint(" "+strings.Join(tabStrs, " "), innerW, m.Theme.Fg, m.Theme.Bg)

	var contentLines []string
	switch m.ActiveTab {
	case "headers":
		for _, h := range req.Headers {
			if h.Enabled {
				contentLines = append(contentLines, fmt.Sprintf(" %s: %s", lipgloss.NewStyle().Bold(true).Render(h.Name), h.Value))
			} else {
				sub := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext))
				contentLines = append(contentLines, sub.Render(fmt.Sprintf(" # %s: %s", h.Name, h.Value)))
			}
		}
		if len(req.Headers) == 0 {
			contentLines = append(contentLines, " (No headers)")
		}
	case "params":
		for _, p := range req.Params {
			name := p.Name
			if p.Type == bru.ParamTypePath {
				name = ":" + name
			}
			line := fmt.Sprintf(" %s = %s", lipgloss.NewStyle().Bold(true).Render(name), p.Value)
			if !p.Enabled {
				line = " # " + strings.TrimPrefix(line, " ")
			}
			contentLines = append(contentLines, line)
		}
		if len(req.Params) == 0 {
			contentLines = append(contentLines, " (No parameters)")
		}
	case "body":
		if req.BodyContent != "" {
			bodyRows := strings.Split(req.BodyContent, "\n")
			if strings.EqualFold(req.BodyType, "json") {
				bodyRows = highlightJSONText(req.BodyContent, m.Theme)
			}
			for _, br := range bodyRows {
				contentLines = append(contentLines, " "+br)
			}
		} else {
			contentLines = append(contentLines, " (Empty body)")
		}
	case "auth":
		if oauthLines := m.oauthAuthTabLines(req); oauthLines != nil {
			contentLines = append(contentLines, oauthLines...)
			break
		}
		contentLines = append(contentLines, fmt.Sprintf(" Auth Mode: [%s]", req.AuthType))
		if req.AuthBearerToken != "" {
			contentLines = append(contentLines, fmt.Sprintf(" Bearer Token: %s", highlightVariables(req.AuthBearerToken, m.Theme)))
		}
	case "docs":
		if req.Docs != "" {
			docRows := strings.Split(req.Docs, "\n")
			for _, dr := range docRows {
				contentLines = append(contentLines, " "+dr)
			}
		} else {
			contentLines = append(contentLines, " (No documentation)")
		}
	}

	bodyCapacity := innerH - 3
	if bodyCapacity < 0 {
		bodyCapacity = 0
	}

	var finalRows []string
	if m.IsEditingContent {
		editBanner := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Patch)).Bold(true).Render(fmt.Sprintf("── EDITING [%s] (Esc: Done, Ctrl+S: Save) ", strings.ToUpper(m.ActiveTab)))
		bannerLen := ansi.StringWidth(editBanner)
		trailingLen := innerW - bannerLen
		if trailingLen < 0 {
			trailingLen = 0
		}
		editSep := padAndPaint(editBanner+lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Render(strings.Repeat("─", trailingLen)), innerW, m.Theme.Fg, m.Theme.Bg)
		finalRows = append(finalRows, line1, line2, editSep)

		rawLines := strings.Split(m.ContentEditText, "\n")
		cur := m.ContentCursor
		curLine := 0
		curCol := 0
		charCount := 0
		for idx, l := range rawLines {
			lineLen := len(l)
			if cur >= charCount && cur <= charCount+lineLen {
				curLine = idx
				curCol = cur - charCount
				break
			}
			charCount += lineLen + 1
		}

		offset := m.ContentScroll
		if curLine < offset {
			offset = curLine
		} else if curLine >= offset+bodyCapacity {
			offset = curLine - bodyCapacity + 1
		}
		if offset < 0 {
			offset = 0
		}
		m.ContentScroll = offset

		for r := 0; r < bodyCapacity; r++ {
			idx := offset + r
			if idx < len(rawLines) {
				l := rawLines[idx]
				if idx == curLine {
					cBefore, cChar, cAfter := splitAtCursor(l, curCol)
					curBlock := lipgloss.NewStyle().
						Foreground(lipgloss.Color("#11111b")).
						Background(lipgloss.Color(m.Theme.Accent)).
						Bold(true).
						Render(cChar)
					renderedLine := " " + cBefore + curBlock + cAfter
					finalRows = append(finalRows, padAndPaint(renderedLine, innerW, m.Theme.Fg, m.Theme.Bg))
				} else {
					finalRows = append(finalRows, padAndPaint(" "+l, innerW, m.Theme.Fg, m.Theme.Bg))
				}
			} else {
				finalRows = append(finalRows, padAndPaint("", innerW, m.Theme.Fg, m.Theme.Bg))
			}
		}
	} else {
		hint := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Render("── [I] Edit Content ")
		hLen := ansi.StringWidth(hint)
		borderSt := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border))
		var normalSep string
		if expStart, _, _, _ := reqActionButtonRanges(innerW); expStart >= 0 {
			midLen := max(expStart-hLen, 0)
			btnStyle := lipgloss.NewStyle().
				Foreground(lipgloss.Color(m.Theme.Accent)).
				Background(lipgloss.Color(m.Theme.Surface)).
				Bold(true)
			actions := btnStyle.Render(reqExportCurlBtnLabel) +
				borderSt.Render("─") +
				btnStyle.Render(reqImportCurlBtnLabel) +
				borderSt.Render("──")
			normalSep = padAndPaint(hint+borderSt.Render(strings.Repeat("─", midLen))+actions, innerW, m.Theme.Fg, m.Theme.Bg)
		} else {
			trailingLen := max(innerW-hLen, 0)
			normalSep = padAndPaint(hint+borderSt.Render(strings.Repeat("─", trailingLen)), innerW, m.Theme.Fg, m.Theme.Bg)
		}
		finalRows = append(finalRows, line1, line2, normalSep)

		maxScroll := len(contentLines) - bodyCapacity
		if maxScroll < 0 {
			maxScroll = 0
		}
		if m.ReqScroll > maxScroll {
			m.ReqScroll = maxScroll
		}
		if m.ReqScroll < 0 {
			m.ReqScroll = 0
		}

		for r := 0; r < bodyCapacity; r++ {
			idx := m.ReqScroll + r
			if idx < len(contentLines) {
				finalRows = append(finalRows, padAndPaint(contentLines[idx], innerW, m.Theme.Fg, m.Theme.Bg))
			} else {
				finalRows = append(finalRows, padAndPaint("", innerW, m.Theme.Fg, m.Theme.Bg))
			}
		}
	}

	borderColor := m.Theme.Border
	if m.IsEditingContent {
		borderColor = m.Theme.BorderFocus
	}
	boxStyle := lipgloss.NewStyle().
		Width(width - 2).
		MaxWidth(width).
		Height(height - 2).
		MaxHeight(height).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(borderColor)).
		BorderBackground(lipgloss.Color(m.Theme.Bg)).
		Background(lipgloss.Color(m.Theme.Bg))

	return boxStyle.Render(strings.Join(finalRows, "\n"))
}

func (m Model) renderResponsePane(width, height int) string {
	innerW := width - 2
	innerH := height - 2
	if innerH < 2 {
		innerH = 2
	}

	line1 := m.respStatusPrefix() + "   " + strings.Join(m.respTabLabels(), " ")
	line1 = padAndPaint(line1, innerW, m.Theme.Fg, m.Theme.Bg)
	sepLine := padAndPaint(lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Render(strings.Repeat("─", innerW)), innerW, m.Theme.Fg, m.Theme.Bg)

	var contentLines []string
	switch {
	case m.isSelectedRequestSending() && m.ActiveRespTab != "console":
		contentLines = m.spinnerLines(innerW, max(innerH-2, 0))
	case m.ActiveRespTab == "console":
		contentLines = m.consoleLines()
	case m.ActiveRespTab == "cookies":
		contentLines = m.cookieLines(innerW)
	case m.SelectedRequest == nil && m.LastResponse == nil:
		contentLines = []string{" No request open. Select a request from the sidebar."}
	case m.LastResponse == nil:
		contentLines = []string{" Press [Space] or [Enter] to send the request."}
	case m.ActiveRespTab == "headers":
		// Sorted: map order is random and the view re-renders on every mouse move.
		for _, k := range sortedKeys(m.LastResponse.Headers) {
			contentLines = append(contentLines, fmt.Sprintf(" %s: %s", k, m.LastResponse.Headers[k]))
		}
	default:
		contentLines = m.responseBodyLines(innerW)
	}

	bodyCapacity := innerH - 2
	if bodyCapacity < 0 {
		bodyCapacity = 0
	}

	offset := m.RespScroll
	if offset > len(contentLines)-bodyCapacity && len(contentLines) > bodyCapacity {
		offset = len(contentLines) - bodyCapacity
	}
	if offset < 0 {
		offset = 0
	}

	var finalRows []string
	finalRows = append(finalRows, line1, sepLine)
	for r := 0; r < bodyCapacity; r++ {
		idx := offset + r
		if idx < len(contentLines) {
			finalRows = append(finalRows, padAndPaint(contentLines[idx], innerW, m.Theme.Fg, m.Theme.Bg))
		} else {
			finalRows = append(finalRows, padAndPaint("", innerW, m.Theme.Fg, m.Theme.Bg))
		}
	}

	boxStyle := lipgloss.NewStyle().
		Width(width - 2).
		MaxWidth(width).
		Height(height - 2).
		MaxHeight(height).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.Border)).
		BorderBackground(lipgloss.Color(m.Theme.Bg)).
		Background(lipgloss.Color(m.Theme.Bg))

	return boxStyle.Render(strings.Join(finalRows, "\n"))
}

func (m Model) renderStatusBar(width int) string {
	if len(m.ACCandidates) > 0 {
		t := m.Theme
		var cands []string
		for idx, cand := range m.ACCandidates {
			col := t.Put
			if cand.Type == "env" {
				col = t.Accent
			}
			label := fmt.Sprintf("{{%s}} (%s)", cand.Name, cand.Type)
			if idx == m.ACSelectedIdx {
				cands = append(cands, lipgloss.NewStyle().
					Background(lipgloss.Color(t.Selection)).
					Foreground(lipgloss.Color(t.SelectionFg)).
					Bold(true).
					Render(" "+label+" "))
			} else {
				cands = append(cands, lipgloss.NewStyle().
					Foreground(lipgloss.Color(col)).
					Render(" "+label+" "))
			}
		}
		acTitle := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Patch)).Bold(true).Render(" [Autocomplete] ")
		hints := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Subtext)).Render(" │ [Tab/Enter] Accept  [←/→] Select  [Esc] Cancel")
		return padAndPaint(acTitle+strings.Join(cands, "")+hints, width, m.Theme.Fg, m.Theme.Surface)
	}

	statusStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(m.Theme.Accent)).
		Bold(true)
	helpKeyStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(m.Theme.Patch)).
		Bold(true)
	helpTextStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color(m.Theme.Fg))

	helpBtn := " " + helpKeyStyle.Render("[?]") + helpTextStyle.Render(" Help ")
	btnW := ansi.StringWidth(helpBtn)

	maxStatusW := width - btnW - 2
	if maxStatusW < 0 {
		maxStatusW = 0
	}
	statusText := m.StatusMsg
	if maxStatusW > 0 && ansi.StringWidth(statusText) > maxStatusW {
		statusText = ansi.Truncate(statusText, maxStatusW, "…")
	} else if maxStatusW == 0 {
		statusText = ""
	}
	left := " " + statusStyle.Render(statusText)

	gap := width - ansi.StringWidth(left) - btnW
	if gap < 0 {
		gap = 0
	}
	barText := left + strings.Repeat(" ", gap) + helpBtn
	return padAndPaint(barText, width, m.Theme.Fg, m.Theme.Surface)
}

func (m *Model) headerHintText() string {
	switch {
	case m.IsHelpModalOpen:
		return "[Help]   [↑/↓] Scroll   [PgUp/PgDn] Page   [?/Esc] Close"
	case m.CollectionPicker != nil:
		return "[Collections]   [↑/↓] Select   [Enter] Open   [B/Tab] Browse   [P] Path   [Esc] Close"
	case m.CurlExport != nil:
		return "[Export cURL]   [C/Enter] Copy   [R/Tab] Resolved/Raw   [↑/↓] Scroll   [Esc] Close"
	case m.CurlImport != nil:
		return "[Import cURL]   Paste with Ctrl+Shift+V / Ctrl+V   [Enter] Import   [Tab] Name   [Esc] Cancel"
	case m.IsNewReqPromptOpen:
		if m.NewReqStep == 0 {
			return "[New Request]   [Enter] Next Step   [Esc] Cancel"
		} else if m.NewReqStep == 1 {
			return "[New Request]   [←/→] Method   [Enter] Next Step   [Esc] Cancel"
		}
		return "[New Request]   [Enter] Create Request   [Esc] Cancel"
	case m.IsEnvPromptOpen:
		return "[Environment Prompt]   [Enter] Save   [Esc] Cancel"
	case m.IsEnvModalOpen:
		if m.EnvModalFocusPane == "vars" {
			return "[Env Manager: Vars]   [↑/↓] Select   [Enter] Edit Value   [N] New Var   [X] Secret on/off   [D] Delete Var   [Tab] Envs Pane   [Esc] Close"
		}
		return "[Env Manager: Envs]   [↑/↓] Select   [Enter] Activate Env   [N] New Env   [Tab] Vars Pane   [Esc] Close"
	case m.IsEditingURL:
		return "[Editing URL]   [Enter] Apply URL   [Esc] Cancel   [Ctrl+S] Save   [Ctrl+R] Send   [Tab] Autocomplete"
	case m.IsEditingContent:
		return fmt.Sprintf("[Editing %s]   [Esc] Done Editing   [Ctrl+S] Save   [Ctrl+R] Send   [Enter] Newline   [Tab] Indent", strings.ToUpper(m.ActiveTab))
	case m.OAuthPrompt != nil && m.OAuthPrompt.Prompt.Automatic:
		return "[OAuth2 Login]   Waiting for the login window...   [Esc] Cancel"
	case m.OAuthPrompt != nil:
		return "[OAuth2 Login]   [Enter] Submit   [Ctrl+Y] Copy URL   [Ctrl+O] Reopen Browser   [Esc] Cancel"
	case m.Search != nil:
		return "[Search]   Type to filter   [↑/↓] Select   [Enter] Open   [Esc] Cancel"
	case m.IsSending:
		return "[Sending...]   [Esc] Cancel Request   [↑/↓] Select   [q] Quit"
	default:
		var extra []string
		if m.ActiveRespTab == "console" && len(m.ScriptLogs) > 0 {
			extra = append(extra, "[Ctrl+L] Clear Console")
		}
		if m.ActiveRespTab == "cookies" && len(bru.ActiveCookieJar().List()) > 0 {
			extra = append(extra, "[Ctrl+L] Delete All Cookies")
		}
		if m.SelectedRequest != nil && bru.EffectiveOAuth2(m.SelectedRequest, m.Coll) != nil {
			extra = append(extra, "[O] OAuth2 Token")
		}
		base := "[↑/↓] Select   [←/→] Fold   [/] Search   [Space] Send   [1-5] Tabs   [U] Edit URL   [E] Env   [S] Save   [q] Quit"
		if len(extra) > 0 {
			return strings.Join(extra, "   ") + "   " + base
		}
		return base
	}
}

func highlightVariables(text string, t theme.Theme) string {
	if text == "" {
		return ""
	}
	peach := lipgloss.NewStyle().Foreground(lipgloss.Color(t.Patch)).Bold(true)
	return varRegex.ReplaceAllStringFunc(text, func(m string) string {
		return peach.Render(m)
	})
}

func paintLine(s string, fg, bg string) string {
	if bg == "" && fg == "" {
		return s
	}
	st := lipgloss.NewStyle()
	if fg != "" {
		st = st.Foreground(lipgloss.Color(fg))
	}
	if bg != "" {
		st = st.Background(lipgloss.Color(bg))
	}
	sample := st.Render("\x00")
	idx := strings.IndexByte(sample, '\x00')
	if idx <= 0 {
		return s
	}
	seq := sample[:idx]
	replaced := strings.ReplaceAll(s, "\x1b[0m", "\x1b[0m"+seq)
	return seq + replaced + "\x1b[0m"
}

func padAndPaint(s string, w int, fg, bg string) string {
	if w <= 0 {
		return ""
	}
	truncated := ansi.Truncate(s, w, "")
	visW := ansi.StringWidth(truncated)
	if visW < w {
		truncated += strings.Repeat(" ", w-visW)
	}
	return paintLine(truncated, fg, bg)
}

func (m Model) renderEnvironmentModal() string {
	modalW := m.Width * 75 / 100
	if modalW < 54 {
		modalW = 54
	}
	if modalW > 95 {
		modalW = 95
	}
	maxH := m.Height - 8
	if maxH < 8 {
		maxH = 8
	}
	modalH := m.Height * 55 / 100
	if modalH < 10 {
		modalH = 10
	}
	if modalH > maxH {
		modalH = maxH
	}

	innerW := modalW - 2
	innerH := modalH - 2
	modalBg := lipgloss.Color(m.Theme.ModalBg)

	accent := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(modalBg)
	activeStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Success)).Background(modalBg).Bold(true)
	closeStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Delete)).Background(modalBg).Bold(true)

	activeName := m.Coll.ActiveEnvironment
	if activeName == "" {
		activeName = "None"
	}
	titleLeft := fmt.Sprintf(" %s  %s %s", accent.Render("ENVIRONMENT & VARIABLES MANAGER"), subtext.Render("Active:"), activeStyle.Render("["+activeName+"]"))
	closeBtn := closeStyle.Render("[Esc Close]")
	titleSpace := innerW - ansi.StringWidth(titleLeft) - ansi.StringWidth(closeBtn) - 1
	if titleSpace < 1 {
		titleSpace = 1
	}
	row0Text := titleLeft + strings.Repeat(" ", titleSpace) + closeBtn
	row0Text = ansi.Truncate(row0Text, innerW, "")
	visW0 := ansi.StringWidth(row0Text)
	if visW0 < innerW {
		row0Text += strings.Repeat(" ", innerW-visW0)
	}
	row0 := lipgloss.NewStyle().Background(modalBg).Render(row0Text)

	row1Text := strings.Repeat("─", innerW)
	row1 := lipgloss.NewStyle().Background(modalBg).Foreground(lipgloss.Color(m.Theme.Border)).Render(row1Text)

	leftW := innerW * 35 / 100
	if leftW < 18 {
		leftW = 18
	}
	rightW := innerW - leftW - 1

	contentH := innerH - 3
	if contentH < 1 {
		contentH = 1
	}

	type envItem struct {
		Name     string
		IsActive bool
		Env      *bru.BrunoEnvironment
	}
	var items []envItem
	items = append(items, envItem{Name: "No Environment", IsActive: (m.Coll.ActiveEnvironment == ""), Env: nil})
	for _, env := range m.Coll.Environments {
		items = append(items, envItem{Name: env.Name, IsActive: (m.Coll.ActiveEnvironment == env.Name), Env: env})
	}

	var leftLines []string
	for r := 0; r < contentH; r++ {
		if r < len(items) {
			it := items[r]
			activeTag := ""
			if it.IsActive {
				activeTag = " " + activeStyle.Render("[Active]")
			}
			label := it.Name
			maxLabel := leftW - ansi.StringWidth(activeTag) - 2
			if maxLabel < 1 {
				maxLabel = 1
			}
			if len(label) > maxLabel {
				label = label[:maxLabel-1] + "…"
			}
			rowText := " " + label + activeTag
			truncated := ansi.Truncate(rowText, leftW, "")
			visW := ansi.StringWidth(truncated)
			if visW < leftW {
				truncated += strings.Repeat(" ", leftW-visW)
			}

			if r == m.EnvModalSelectedIdx {
				sel := lipgloss.NewStyle().
					Background(lipgloss.Color(m.Theme.Selection)).
					Foreground(lipgloss.Color(m.Theme.SelectionFg)).
					Bold(true)
				leftLines = append(leftLines, sel.Render(truncated))
			} else {
				norm := lipgloss.NewStyle().
					Background(modalBg).
					Foreground(lipgloss.Color(m.Theme.Fg))
				leftLines = append(leftLines, norm.Render(truncated))
			}
		} else {
			leftLines = append(leftLines, lipgloss.NewStyle().Background(modalBg).Render(strings.Repeat(" ", leftW)))
		}
	}

	var rightLines []string
	var selectedEnv *bru.BrunoEnvironment
	if m.EnvModalSelectedIdx > 0 && m.EnvModalSelectedIdx <= len(m.Coll.Environments) {
		selectedEnv = m.Coll.Environments[m.EnvModalSelectedIdx-1]
	}

	var varKeys []string
	if selectedEnv != nil {
		varKeys = envVarKeys(selectedEnv)
	}

	if selectedEnv == nil {
		rightLines = append(rightLines, subtext.Render(" (No environment active - variables disabled)"))
	} else {
		var rHeader string
		if m.EnvModalFocusPane == "vars" {
			rHeader = accent.Render(fmt.Sprintf(" Variables in [%s] (%d) [*]:", selectedEnv.Name, len(varKeys)))
		} else {
			rHeader = subtext.Render(fmt.Sprintf(" Variables in [%s] (%d) [Tab]:", selectedEnv.Name, len(varKeys)))
		}
		rightLines = append(rightLines, rHeader)

		for _, k := range varKeys {
			if selectedEnv.IsSecret(k) {
				rightLines = append(rightLines, m.secretVarLine(selectedEnv, k, rightW))
				continue
			}
			line := fmt.Sprintf(" %s: %s", k, selectedEnv.Variables[k])
			rightLines = append(rightLines, ansi.Truncate(line, rightW, "…"))
		}
	}

	var finalRightLines []string
	for r := 0; r < contentH; r++ {
		if r < len(rightLines) {
			lineText := rightLines[r]
			truncated := ansi.Truncate(lineText, rightW, "")
			visW := ansi.StringWidth(truncated)
			if visW < rightW {
				truncated += strings.Repeat(" ", rightW-visW)
			}

			isVarSelected := (m.EnvModalFocusPane == "vars" && r > 0 && r-1 == m.EnvModalVarIdx)
			if isVarSelected {
				sel := lipgloss.NewStyle().
					Background(lipgloss.Color(m.Theme.Selection)).
					Foreground(lipgloss.Color(m.Theme.SelectionFg)).
					Bold(true)
				finalRightLines = append(finalRightLines, sel.Render(truncated))
			} else {
				norm := lipgloss.NewStyle().
					Background(modalBg).
					Foreground(lipgloss.Color(m.Theme.Fg))
				finalRightLines = append(finalRightLines, norm.Render(truncated))
			}
		} else {
			finalRightLines = append(finalRightLines, lipgloss.NewStyle().Background(modalBg).Render(strings.Repeat(" ", rightW)))
		}
	}

	sepCol := lipgloss.NewStyle().Background(modalBg).Foreground(lipgloss.Color(m.Theme.Border)).Render("│")
	var middleRows []string
	for r := 0; r < contentH; r++ {
		middleRows = append(middleRows, leftLines[r]+sepCol+finalRightLines[r])
	}

	var footer string
	if m.EnvModalFocusPane == "envs" {
		footer = "[Tab] Focus Vars  [↑/↓] Select  [Enter] Activate  [N] New Env  [Esc] Close"
	} else {
		footer = "[Tab] Envs  [↑/↓] Select  [Enter] Edit  [N] Add  [X] Secret on/off  [D] Del  [Esc] Close"
	}
	footerTruncated := ansi.Truncate(footer, innerW-2, "")
	visWFoot := ansi.StringWidth(footerTruncated)
	if visWFoot < innerW-2 {
		footerTruncated += strings.Repeat(" ", innerW-2-visWFoot)
	}
	var footerStyled string
	if m.EnvModalFocusPane == "envs" {
		footerStyled = subtext.Render(" " + footerTruncated + " ")
	} else {
		footerStyled = accent.Render(" " + footerTruncated + " ")
	}
	footerLine := lipgloss.NewStyle().Background(modalBg).Render(footerStyled)

	allModalRows := []string{row0, row1}
	allModalRows = append(allModalRows, middleRows...)
	allModalRows = append(allModalRows, footerLine)

	modalBoxStyle := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return modalBoxStyle.Render(strings.Join(allModalRows, "\n"))
}

func (m Model) renderPromptModal() string {
	modalW := 56
	if modalW > m.Width-4 {
		modalW = m.Width - 4
	}
	modalH := 8
	innerW := modalW - 2
	modalBg := lipgloss.Color(m.Theme.ModalBg)
	inputBg := lipgloss.Color(m.Theme.Surface)

	titleStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(modalBg)

	title := titleStyle.Render(" " + m.EnvPromptTitle)
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Background(modalBg).Render(strings.Repeat("─", innerW))

	before, curChar, after := splitAtCursor(m.EnvPromptText, m.EnvPromptCursor)
	masked := m.EnvPromptAction == "edit_secret" && !m.EnvPromptReveal
	if masked {
		before, after = maskSecret(before), maskSecret(after)
		if curChar != " " {
			curChar = "•"
		}
	}
	curBlock := lipgloss.NewStyle().
		Foreground(lipgloss.Color("#11111b")).
		Background(lipgloss.Color(m.Theme.Accent)).
		Bold(true).
		Render(curChar)
	inputContent := before + curBlock + after
	inputLine := lipgloss.NewStyle().
		Width(innerW - 4).
		MaxWidth(innerW - 4).
		Background(inputBg).
		Foreground(lipgloss.Color(m.Theme.Fg)).
		Render(" " + inputContent)

	inputBox := lipgloss.NewStyle().
		Width(innerW).
		MaxWidth(innerW).
		Background(modalBg).
		Render("  " + inputLine)

	footerText := " [Enter] Confirm   [Esc] Cancel"
	if m.EnvPromptAction == "edit_secret" {
		footerText = " [Enter] Save (encrypted, outside the collection)   [Ctrl+T] Show/Hide   [Esc] Cancel"
	}
	footer := subtext.Render(ansi.Truncate(footerText, innerW-2, "…"))
	footerLine := lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(" " + footer)

	lines := []string{
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(title),
		sep,
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(""),
		inputBox,
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(""),
		footerLine,
	}

	modalBoxStyle := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return modalBoxStyle.Render(strings.Join(lines, "\n"))
}

func (m Model) renderNewReqModal() string {
	modalW := 60
	if modalW > m.Width-4 {
		modalW = m.Width - 4
	}
	modalH := 12
	innerW := modalW - 2
	modalBg := lipgloss.Color(m.Theme.ModalBg)
	inputBg := lipgloss.Color(m.Theme.Surface)

	titleStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	subtext := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Subtext)).Background(modalBg)
	activeLabel := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Accent)).Background(modalBg).Bold(true)
	inactiveLabel := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Fg)).Background(modalBg)

	title := titleStyle.Render(" CREATE NEW REQUEST")
	sep := lipgloss.NewStyle().Foreground(lipgloss.Color(m.Theme.Border)).Background(modalBg).Render(strings.Repeat("─", innerW))

	// Step 0: Name
	nameLbl := inactiveLabel.Render(" Name:   ")
	if m.NewReqStep == 0 {
		nameLbl = activeLabel.Render(" Name: > ")
	}
	nameInp := lipgloss.NewStyle().Width(innerW - 14).MaxWidth(innerW - 14).Background(inputBg).Render(" " + m.NewReqName + "█")
	nameRow := lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(" " + nameLbl + nameInp)

	// Step 1: Method
	methLbl := inactiveLabel.Render(" Method: ")
	if m.NewReqStep == 1 {
		methLbl = activeLabel.Render(" Method:> ")
	}
	methods := []bru.HttpMethod{bru.MethodGet, bru.MethodPost, bru.MethodPut, bru.MethodPatch, bru.MethodDelete}
	var methBadges []string
	for _, meth := range methods {
		if meth == m.NewReqMethod {
			methBadges = append(methBadges, lipgloss.NewStyle().
				Foreground(lipgloss.Color("#11111b")).
				Background(theme.MethodColor(string(meth), m.Theme)).
				Bold(true).
				Render(fmt.Sprintf(" %s ", meth)))
		} else {
			methBadges = append(methBadges, lipgloss.NewStyle().
				Foreground(lipgloss.Color(m.Theme.Subtext)).
				Background(inputBg).
				Render(fmt.Sprintf(" %s ", meth)))
		}
	}
	methHint := ""
	if m.NewReqStep == 1 {
		methHint = " " + subtext.Render("[←/→ Cycle]")
	}
	methRow := lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(" " + methLbl + strings.Join(methBadges, " ") + methHint)

	// Step 2: URL
	urlLbl := inactiveLabel.Render(" URL:    ")
	if m.NewReqStep == 2 {
		urlLbl = activeLabel.Render(" URL:  > ")
	}
	urlInp := lipgloss.NewStyle().Width(innerW - 14).MaxWidth(innerW - 14).Background(inputBg).Render(" " + m.NewReqURL + "█")
	urlRow := lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(" " + urlLbl + urlInp)

	footer := subtext.Render(" [Tab] Next field   [Enter] Confirm/Create   [Esc] Cancel")
	footerLine := lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(" " + footer)

	lines := []string{
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(title),
		sep,
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(""),
		nameRow,
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(""),
		methRow,
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(""),
		urlRow,
		lipgloss.NewStyle().Width(innerW).MaxWidth(innerW).Background(modalBg).Render(""),
		footerLine,
	}

	modalBoxStyle := lipgloss.NewStyle().
		Width(modalW - 2).
		MaxWidth(modalW).
		Height(modalH - 2).
		MaxHeight(modalH).
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(m.Theme.BorderFocus)).
		BorderBackground(modalBg).
		Background(modalBg)

	return modalBoxStyle.Render(strings.Join(lines, "\n"))
}

func modalOrigin(screenW, screenH, modalW, modalH int) (startRow, startCol int) {
	startRow = (screenH - modalH) / 2
	if screenH >= 12 {
		availH := screenH - 6 // rows 5 to screenH-2 (between header and status bar)
		startRow = 5 + (availH-modalH)/2
		if startRow < 5 {
			startRow = 5
		}
		if startRow+modalH > screenH-1 {
			startRow = screenH - 1 - modalH
		}
	}
	if startRow < 0 {
		startRow = 0
	}

	startCol = (screenW - modalW) / 2
	if startCol < 0 {
		startCol = 0
	}
	return startRow, startCol
}

func overlayModal(base string, modal string, screenW, screenH int) string {
	modalLines := strings.Split(modal, "\n")

	modalH := len(modalLines)
	modalW := ansi.StringWidth(modalLines[0])
	startRow, startCol := modalOrigin(screenW, screenH, modalW, modalH)

	return overlayAt(base, modal, startRow, startCol, screenW)
}

// sortedKeys returns the keys of a string map in lexical order, for
// deterministic rendering.
func sortedKeys(mp map[string]string) []string {
	keys := make([]string, 0, len(mp))
	for k := range mp {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
