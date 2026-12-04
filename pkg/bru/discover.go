package bru

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// KnownCollection represents a Bruno collection discovered from brui's recent
// list or from Bruno's desktop app state.
type KnownCollection struct {
	Name   string
	Path   string
	Source string // "recent" or "bruno"
}

// EmptyCollection returns a valid placeholder collection used before the user
// picks a real collection (e.g. when launched from a desktop launcher).
func EmptyCollection() *BrunoCollection {
	return &BrunoCollection{
		Name:               "No Collection",
		Folders:            []*BrunoFolder{},
		Requests:           []*BrunoRequest{},
		Environments:       []*BrunoEnvironment{},
		RuntimeVariables:   make(map[string]any),
		CollectionHeaders:  []BruHeader{},
		CollectionAuthType: "none",
	}
}

// HasCollectionMarker reports whether dir contains bruno.json or collection.bru.
func HasCollectionMarker(dir string) bool {
	if _, err := os.Stat(filepath.Join(dir, "bruno.json")); err == nil {
		return true
	}
	if _, err := os.Stat(filepath.Join(dir, "collection.bru")); err == nil {
		return true
	}
	return false
}

// IsCollectionDir reports whether dir looks like a Bruno collection (contains
// bruno.json, collection.bru, or at least one .bru file directly inside).
func IsCollectionDir(dir string) bool {
	if HasCollectionMarker(dir) {
		return true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".bru") {
			return true
		}
	}
	return false
}

// CollectionDisplayName reads the collection name from bruno.json or
// collection.bru, falling back to the directory's base name.
func CollectionDisplayName(dir string) string {
	if data, err := os.ReadFile(filepath.Join(dir, "bruno.json")); err == nil {
		var bj struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(data, &bj) == nil && strings.TrimSpace(bj.Name) != "" {
			return strings.TrimSpace(bj.Name)
		}
	}
	if data, err := os.ReadFile(filepath.Join(dir, "collection.bru")); err == nil {
		for _, b := range ParseBruBlocks(string(data)) {
			if b.key() == "meta" {
				for _, line := range b.Content {
					if k, v := parseKeyValue(line); k == "name" && v != "" {
						return v
					}
				}
			}
		}
	}
	return filepath.Base(dir)
}

// BrunoStatePath returns the path to Bruno desktop's ui-state-snapshot.json.
// BRUI_BRUNO_STATE overrides it (useful for tests).
func BrunoStatePath() string {
	if p := os.Getenv("BRUI_BRUNO_STATE"); p != "" {
		return p
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "bruno", "ui-state-snapshot.json")
}

// DiscoverBrunoCollections reads collection paths registered in the Bruno
// desktop app's state file, returning unique existing directories in order.
func DiscoverBrunoCollections() []string {
	statePath := BrunoStatePath()
	if statePath == "" {
		return nil
	}
	data, err := os.ReadFile(statePath)
	if err != nil {
		return nil
	}
	var snap struct {
		Collections []struct {
			Pathname string `json:"pathname"`
		} `json:"collections"`
		LastOpenedCollections []string `json:"lastOpenedCollections"`
	}
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil
	}

	seen := map[string]bool{}
	var out []string
	add := func(p string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if seen[clean] {
			return
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			return
		}
		seen[clean] = true
		out = append(out, clean)
	}
	for _, c := range snap.Collections {
		add(c.Pathname)
	}
	for _, p := range snap.LastOpenedCollections {
		add(p)
	}
	return out
}

// MergeKnownCollections combines brui's recent collections and Bruno's
// discovered collections, deduplicating by path and skipping missing folders.
func MergeKnownCollections(recent, bruno []string) []KnownCollection {
	seen := map[string]bool{}
	var out []KnownCollection
	add := func(p, src string) {
		p = strings.TrimSpace(p)
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		if abs, err := filepath.Abs(clean); err == nil {
			clean = abs
		}
		if seen[clean] {
			return
		}
		info, err := os.Stat(clean)
		if err != nil || !info.IsDir() {
			return
		}
		seen[clean] = true
		out = append(out, KnownCollection{
			Name:   CollectionDisplayName(clean),
			Path:   clean,
			Source: src,
		})
	}
	for _, p := range recent {
		add(p, "recent")
	}
	for _, p := range bruno {
		add(p, "bruno")
	}
	return out
}
