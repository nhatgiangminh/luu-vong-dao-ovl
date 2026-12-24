package config

import (
	"os"
	"testing"
)

func TestStore_SmartPreselectModsDefaultAndPersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Legacy v1 config.json without smartPreselectMods must default to true.
	legacyJSON := `{"unifiedHotkey":"Ctrl+D","league":"Standard","displayCurrency":"auto","catalogRefreshMinutes":20,"modTolerancePercent":10,"modToleranceMode":"min"}`
	if err := os.WriteFile(store.Path(), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}

	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load legacy: %v", err)
	}
	if !loaded.SmartPreselectMods {
		t.Fatalf("expected missing smartPreselectMods to default to true")
	}

	// Explicit false must persist cleanly across Save -> Load.
	loaded.SmartPreselectMods = false
	if err := store.Save(loaded); err != nil {
		t.Fatalf("Save false: %v", err)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load reloaded: %v", err)
	}
	if reloaded.SmartPreselectMods {
		t.Fatalf("expected smartPreselectMods=false to persist across reload")
	}
}
