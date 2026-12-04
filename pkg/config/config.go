// Package config persists user preferences (e.g. the selected theme) across
// sessions in $XDG_CONFIG_HOME/brui/config.json (~/.config/brui/config.json).
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

const maxRecentCollections = 20

type Config struct {
	Theme string `json:"theme,omitempty"`
	// Insecure disables TLS certificate verification (same as --insecure).
	Insecure bool `json:"insecure,omitempty"`
	// RecentCollections stores the most recently opened collection paths,
	// newest first.
	RecentCollections []string `json:"recent_collections,omitempty"`
}

// AddRecentCollection records path at the front of RecentCollections,
// deduplicating and capping the list length.
func (c *Config) AddRecentCollection(path string) {
	if path == "" {
		return
	}
	clean := filepath.Clean(path)
	if abs, err := filepath.Abs(clean); err == nil {
		clean = abs
	}
	next := make([]string, 0, len(c.RecentCollections)+1)
	next = append(next, clean)
	for _, p := range c.RecentCollections {
		if filepath.Clean(p) == clean {
			continue
		}
		next = append(next, p)
		if len(next) >= maxRecentCollections {
			break
		}
	}
	c.RecentCollections = next
}

// Path returns the location of the config file. BRUI_CONFIG overrides it.
func Path() (string, error) {
	if p := os.Getenv("BRUI_CONFIG"); p != "" {
		return p, nil
	}
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "brui", "config.json"), nil
}

// Load reads the config file. A missing file yields an empty Config and no error.
func Load() (Config, error) {
	var c Config
	p, err := Path()
	if err != nil {
		return c, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(data, &c)
	return c, err
}

// Save writes the config file atomically, creating the directory if needed.
func Save(c Config) error {
	p, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}
