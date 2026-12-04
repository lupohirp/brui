package bru

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestIsCollectionDirAndDisplayName(t *testing.T) {
	empty := t.TempDir()
	if IsCollectionDir(empty) {
		t.Fatal("empty directory should not be detected as a collection")
	}

	withJSON := t.TempDir()
	if err := os.WriteFile(filepath.Join(withJSON, "bruno.json"), []byte(`{"name":"My API"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsCollectionDir(withJSON) || !HasCollectionMarker(withJSON) {
		t.Fatal("directory with bruno.json should be detected as a collection")
	}
	if got := CollectionDisplayName(withJSON); got != "My API" {
		t.Fatalf("want My API, got %q", got)
	}

	withBru := t.TempDir()
	if err := os.WriteFile(filepath.Join(withBru, "ping.bru"), []byte("meta {\n  name: Ping\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !IsCollectionDir(withBru) {
		t.Fatal("directory with a .bru file should be detected as a collection")
	}
}

func TestDiscoverAndMergeKnownCollections(t *testing.T) {
	collA := t.TempDir()
	collB := t.TempDir()
	_ = os.WriteFile(filepath.Join(collA, "bruno.json"), []byte(`{"name":"Alpha"}`), 0o644)
	_ = os.WriteFile(filepath.Join(collB, "bruno.json"), []byte(`{"name":"Beta"}`), 0o644)

	statePath := filepath.Join(t.TempDir(), "ui-state-snapshot.json")
	payload, _ := json.Marshal(map[string]any{
		"collections": []map[string]string{
			{"pathname": collA},
			{"pathname": collB},
			{"pathname": filepath.Join(t.TempDir(), "does-not-exist")},
		},
	})
	if err := os.WriteFile(statePath, payload, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BRUI_BRUNO_STATE", statePath)

	brunoColls := DiscoverBrunoCollections()
	if len(brunoColls) != 2 {
		t.Fatalf("expected 2 discovered collections, got %v", brunoColls)
	}

	merged := MergeKnownCollections([]string{collB}, brunoColls)
	if len(merged) != 2 {
		t.Fatalf("expected 2 merged collections, got %+v", merged)
	}
	if merged[0].Path != collB || merged[0].Name != "Beta" || merged[0].Source != "recent" {
		t.Fatalf("first entry should be recent Beta, got %+v", merged[0])
	}
	if merged[1].Path != collA || merged[1].Name != "Alpha" || merged[1].Source != "bruno" {
		t.Fatalf("second entry should be bruno Alpha, got %+v", merged[1])
	}
}
