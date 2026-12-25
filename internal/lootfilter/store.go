package lootfilter

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
)

// Store persists the global Dynamic Loot Filter Config atomically in lootfilter.json.
type Store struct {
	dir string
}

// NewStore creates a Store targeting dir, or %APPDATA%\luu-vong-dao-ovl when dir is empty.
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("resolve user config dir: %w", err)
		}
		dir = filepath.Join(base, config.AppDirName)
	}
	return &Store{dir: dir}, nil
}

// Path returns the full path to lootfilter.json.
func (s *Store) Path() string {
	return filepath.Join(s.dir, ConfigFileName)
}

// Load reads lootfilter.json, creating it with Obsidian & Gold defaults on first launch.
func (s *Store) Load() (Config, error) {
	data, err := os.ReadFile(s.Path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg := DefaultConfig()
			if saveErr := s.Save(cfg); saveErr != nil {
				return cfg, fmt.Errorf("write default lootfilter config: %w", saveErr)
			}
			return cfg, nil
		}
		return Config{}, fmt.Errorf("read lootfilter config: %w", err)
	}

	// Seed top-level scalar defaults before unmarshaling, but clear Tiers so Go's json.Unmarshal
	// never reuses DefaultPalette() slice slots in place and bleeds ghost fields into saved tiers.
	cfg := DefaultConfig()
	cfg.Tiers = nil
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse lootfilter config: %w", err)
	}
	return cfg.Normalize(), nil
}

// Save writes cfg atomically via temp file + rename so interrupted writes never corrupt lootfilter.json.
func (s *Store) Save(cfg Config) error {
	cfg = cfg.Normalize()
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode lootfilter config: %w", err)
	}
	encoded = append(encoded, '\n')
	return writeFileAtomic(s.Path(), "lootfilter-*.tmp", encoded)
}

// writeFileAtomic writes data to a sibling temp file in the target directory and atomically
// renames it into place so readers never observe a half-written file.
func writeFileAtomic(targetPath, tmpPattern string, data []byte) error {
	dir := filepath.Dir(targetPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %q: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, tmpPattern)
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("replace file %q: %w", targetPath, err)
	}
	cleanup = false
	return nil
}
