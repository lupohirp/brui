package config

import (
	"path/filepath"
	"testing"
)

func TestLoadMissingReturnsEmpty(t *testing.T) {
	t.Setenv("BRUI_CONFIG", filepath.Join(t.TempDir(), "nope", "config.json"))
	c, err := Load()
	if err != nil || c.Theme != "" {
		t.Fatalf("want empty config, got %+v err=%v", c, err)
	}
}

func TestSaveLoadRoundTrip(t *testing.T) {
	t.Setenv("BRUI_CONFIG", filepath.Join(t.TempDir(), "sub", "config.json"))
	c := Config{Theme: "Dracula"}
	c.AddRecentCollection("/tmp/coll-a")
	c.AddRecentCollection("/tmp/coll-b")
	c.AddRecentCollection("/tmp/coll-a") // moves back to front without duplicating
	if err := Save(c); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil || got.Theme != "Dracula" {
		t.Fatalf("want Dracula, got %+v err=%v", got, err)
	}
	if len(got.RecentCollections) != 2 || got.RecentCollections[0] != "/tmp/coll-a" || got.RecentCollections[1] != "/tmp/coll-b" {
		t.Fatalf("recent collections mismatch: %+v", got.RecentCollections)
	}
}
