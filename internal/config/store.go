package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	AppDirName = "luu-vong-dao-ovl"
	fileName   = "config.json"

	DefaultUnifiedHotkey     = "Ctrl+D"
	DefaultTooltipTimeoutMs  = 4000
	DefaultDismissRadiusPx   = 80
	DefaultTooltipWidth      = 320
	DefaultTooltipHeight     = 112
	minTooltipTimeoutMs      = 500
	maxTooltipTimeoutMs      = 30000
	minDismissRadiusPx       = 20
	maxDismissRadiusPx       = 600
	minTooltipWidth          = 180
	minTooltipHeight         = 64
)

// Config holds user-persisted overlay settings.
type Config struct {
	UnifiedHotkey          string `json:"unifiedHotkey"`
	TooltipTimeoutMs       int    `json:"tooltipTimeoutMs"`
	TooltipDismissRadiusPx int    `json:"tooltipDismissRadiusPx"`
	TooltipWidth           int    `json:"tooltipWidth"`
	TooltipHeight          int    `json:"tooltipHeight"`
}

// DefaultConfig returns safe initial defaults for first launch.
func DefaultConfig() Config {
	return Config{
		UnifiedHotkey:          DefaultUnifiedHotkey,
		TooltipTimeoutMs:       DefaultTooltipTimeoutMs,
		TooltipDismissRadiusPx: DefaultDismissRadiusPx,
		TooltipWidth:           DefaultTooltipWidth,
		TooltipHeight:          DefaultTooltipHeight,
	}
}

// Normalize fills missing fields and clamps out-of-range numeric values.
func (c Config) Normalize() Config {
	def := DefaultConfig()
	if c.UnifiedHotkey == "" {
		c.UnifiedHotkey = def.UnifiedHotkey
	}
	if c.TooltipTimeoutMs == 0 {
		c.TooltipTimeoutMs = def.TooltipTimeoutMs
	} else if c.TooltipTimeoutMs < minTooltipTimeoutMs {
		c.TooltipTimeoutMs = minTooltipTimeoutMs
	} else if c.TooltipTimeoutMs > maxTooltipTimeoutMs {
		c.TooltipTimeoutMs = maxTooltipTimeoutMs
	}

	if c.TooltipDismissRadiusPx == 0 {
		c.TooltipDismissRadiusPx = def.TooltipDismissRadiusPx
	} else if c.TooltipDismissRadiusPx < minDismissRadiusPx {
		c.TooltipDismissRadiusPx = minDismissRadiusPx
	} else if c.TooltipDismissRadiusPx > maxDismissRadiusPx {
		c.TooltipDismissRadiusPx = maxDismissRadiusPx
	}

	if c.TooltipWidth < minTooltipWidth {
		c.TooltipWidth = def.TooltipWidth
	}
	if c.TooltipHeight < minTooltipHeight {
		c.TooltipHeight = def.TooltipHeight
	}
	return c
}

// Store persists Config as JSON in the application data directory.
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
		dir = filepath.Join(base, AppDirName)
	}
	return &Store{dir: dir}, nil
}

// Dir returns the directory containing config.json.
func (s *Store) Dir() string {
	return s.dir
}

// Path returns the full path to config.json.
func (s *Store) Path() string {
	return filepath.Join(s.dir, fileName)
}

// Load reads config.json, creating it with safe defaults on first launch.
func (s *Store) Load() (Config, error) {
	data, err := os.ReadFile(s.Path())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			cfg := DefaultConfig()
			if saveErr := s.Save(cfg); saveErr != nil {
				return cfg, fmt.Errorf("write default config: %w", saveErr)
			}
			return cfg, nil
		}
		return Config{}, fmt.Errorf("read config: %w", err)
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return Config{}, fmt.Errorf("parse config: %w", err)
	}
	return cfg.Normalize(), nil
}

// Save writes cfg atomically so an interrupted write never corrupts config.json.
func (s *Store) Save(cfg Config) error {
	cfg = cfg.Normalize()
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return fmt.Errorf("create config dir: %w", err)
	}
	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode config: %w", err)
	}
	encoded = append(encoded, '\n')

	tmp, err := os.CreateTemp(s.dir, "config-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp config: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmp.Write(encoded); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write temp config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temp config: %w", err)
	}
	if err := os.Rename(tmpPath, s.Path()); err != nil {
		return fmt.Errorf("replace config file: %w", err)
	}
	cleanup = false
	return nil
}
