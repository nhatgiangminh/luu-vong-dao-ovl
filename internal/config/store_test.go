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

func TestStore_GroundCheckHotkeyDefaultClearAndConflict(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Legacy v1 config.json without groundCheckHotkey defaults to Ctrl+Shift+D.
	legacyJSON := `{"unifiedHotkey":"Ctrl+D","league":"Standard"}`
	if err := os.WriteFile(store.Path(), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	loaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load legacy: %v", err)
	}
	if loaded.GroundCheckHotkey != DefaultGroundCheckHotkey {
		t.Fatalf("expected default GroundCheckHotkey %q, got %q", DefaultGroundCheckHotkey, loaded.GroundCheckHotkey)
	}

	// Clearing GroundCheckHotkey to "" persists as intentionally disabled across reload.
	loaded.GroundCheckHotkey = ""
	if err := store.Save(loaded); err != nil {
		t.Fatalf("Save cleared hotkey: %v", err)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load cleared hotkey: %v", err)
	}
	if reloaded.GroundCheckHotkey != "" {
		t.Fatalf("expected cleared GroundCheckHotkey to stay empty, got %q", reloaded.GroundCheckHotkey)
	}

	// Normalize strips GroundCheckHotkey if it collides with UnifiedHotkey.
	conflict := DefaultConfig()
	conflict.GroundCheckHotkey = "ctrl+d"
	if norm := conflict.Normalize(); norm.GroundCheckHotkey != "" {
		t.Fatalf("expected colliding GroundCheckHotkey to be cleared, got %q", norm.GroundCheckHotkey)
	}
}
