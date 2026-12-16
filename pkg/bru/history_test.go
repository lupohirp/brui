package bru

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRequestTimingIsRecorded(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/old" {
			http.Redirect(w, r, "/new", http.StatusFound)
			return
		}
		time.Sleep(20 * time.Millisecond)
		fmt.Fprint(w, `{"ok":true}`)
	}))
	defer srv.Close()
	coll := &BrunoCollection{RuntimeVariables: map[string]any{}}
	resp, err := ExecuteRequest(&BrunoRequest{Method: MethodGet, URL: srv.URL + "/old"}, coll)
	if err != nil {
		t.Fatal(err)
	}
	tm := resp.Timing
	if tm == nil {
		t.Fatal("no timing")
	}
	if tm.WaitMs < 15 || tm.TotalMs < tm.WaitMs || tm.Protocol != "HTTP/1.1" || tm.Redirects != 1 {
		t.Fatalf("unexpected timing: %+v", tm)
	}
	if !strings.HasSuffix(resp.URL, "/new") || tm.RemoteAddr == "" {
		t.Fatalf("final URL / remote address missing: %q %+v", resp.URL, tm)
	}
	if resp.DurationMs < 15 {
		t.Fatalf("duration should include the wait: %d", resp.DurationMs)
	}
}

func TestHistoryStore(t *testing.T) {
	dir := t.TempDir()
	h := NewHistoryStore(dir)
	for i := 0; i < MaxHistoryEntries+5; i++ {
		if err := h.Add("/coll", HistoryEntry{RequestName: fmt.Sprint(i), Response: &HTTPResponse{Status: 200, Body: "x"}}); err != nil {
			t.Fatal(err)
		}
	}
	list := h.List("/coll")
	if len(list) != MaxHistoryEntries || list[0].RequestName != fmt.Sprint(MaxHistoryEntries+4) {
		t.Fatalf("want newest first and capped: len=%d first=%s", len(list), list[0].RequestName)
	}
	if len(h.List("/other")) != 0 {
		t.Fatal("collections must not share history")
	}

	big := strings.Repeat("y", MaxHistoryBody+10)
	_ = h.Add("/coll", HistoryEntry{RequestName: "big", Response: &HTTPResponse{Body: big, IsJSON: true}})

	// A new store reads the file back; it is private to the user.
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 1 {
		t.Fatalf("want one history file, got %v", files)
	}
	if st, _ := os.Stat(files[0]); st.Mode().Perm() != 0o600 {
		t.Fatalf("history file mode %v", st.Mode().Perm())
	}
	got := NewHistoryStore(dir).List("/coll")
	if got[0].RequestName != "big" || !got[0].Truncated || len(got[0].Response.Body) != MaxHistoryBody {
		t.Fatalf("big body not truncated on disk: %+v", got[0].Truncated)
	}

	if err := h.Clear("/coll"); err != nil || len(NewHistoryStore(dir).List("/coll")) != 0 {
		t.Fatalf("clear failed: %v", err)
	}
}

func TestUndefinedURLVariableError(t *testing.T) {
	coll := &BrunoCollection{ActiveEnvironment: "staging", RuntimeVariables: map[string]any{},
		Environments: []*BrunoEnvironment{{Name: "staging", Variables: map[string]string{"OTHER": "x"}}}}
	_, err := ExecuteRequest(&BrunoRequest{Method: MethodPost, URL: "{{API_HOST}}/v1/users"}, coll)
	if err == nil || !strings.Contains(err.Error(), "{{API_HOST}}") || !strings.Contains(err.Error(), "environment staging") {
		t.Fatalf("want a clear error, got %v", err)
	}
}
