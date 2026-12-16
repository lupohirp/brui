package bru

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Response history: the last responses of each collection, newest first,
// kept in a 0600 file in the user cache directory (like OAuth2 tokens).

const (
	MaxHistoryEntries = 100
	MaxHistoryBody    = 256 << 10 // bodies are cut to this size on disk
)

type HistoryEntry struct {
	Time        time.Time     `json:"time"`
	RequestName string        `json:"requestName"`
	RequestFile string        `json:"requestFile,omitempty"`
	Method      string        `json:"method"`
	URL         string        `json:"url"`
	Response    *HTTPResponse `json:"response"`
	Truncated   bool          `json:"truncated,omitempty"`
}

type HistoryStore struct {
	mu      sync.Mutex
	dir     string // "" = in memory only
	loaded  map[string]bool
	entries map[string][]HistoryEntry // collection path -> entries
}

// NewHistoryStore keeps history files in dir; an empty dir keeps it in memory.
func NewHistoryStore(dir string) *HistoryStore {
	return &HistoryStore{dir: dir, loaded: map[string]bool{}, entries: map[string][]HistoryEntry{}}
}

// DefaultHistoryDir is <user cache dir>/brui/history.
func DefaultHistoryDir() string {
	dir, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "brui", "history")
}

func (h *HistoryStore) file(collPath string) string {
	if h.dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(collPath))
	return filepath.Join(h.dir, hex.EncodeToString(sum[:12])+".json")
}

func (h *HistoryStore) load(collPath string) {
	if h.loaded[collPath] {
		return
	}
	h.loaded[collPath] = true
	f := h.file(collPath)
	if f == "" {
		return
	}
	data, err := os.ReadFile(f)
	if err != nil {
		return
	}
	var list []HistoryEntry
	if json.Unmarshal(data, &list) == nil {
		h.entries[collPath] = list
	}
}

// List returns the collection's history, newest first.
func (h *HistoryStore) List(collPath string) []HistoryEntry {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.load(collPath)
	return append([]HistoryEntry(nil), h.entries[collPath]...)
}

// Add records a response and saves the collection's history.
func (h *HistoryStore) Add(collPath string, e HistoryEntry) error {
	if h == nil || e.Response == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.load(collPath)
	if len(e.Response.Body) > MaxHistoryBody {
		cp := *e.Response
		cp.Body = cp.Body[:MaxHistoryBody]
		cp.IsJSON = false
		e.Response = &cp
		e.Truncated = true
	}
	list := append([]HistoryEntry{e}, h.entries[collPath]...)
	if len(list) > MaxHistoryEntries {
		list = list[:MaxHistoryEntries]
	}
	h.entries[collPath] = list
	return h.save(collPath)
}

// Clear deletes the collection's history.
func (h *HistoryStore) Clear(collPath string) error {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.loaded[collPath] = true
	delete(h.entries, collPath)
	if f := h.file(collPath); f != "" {
		if err := os.Remove(f); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

func (h *HistoryStore) save(collPath string) error {
	f := h.file(collPath)
	if f == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(h.entries[collPath])
	if err != nil {
		return err
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}
