package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	AppDirName = "luu-vong-dao-ovl"
	fileName   = "config.json"

	DefaultUnifiedHotkey         = "Ctrl+D"
	DefaultLeague                = "Standard"
	DefaultDisplayCurrency       = "auto"
	DefaultCatalogRefreshMinutes = 20
	DefaultTooltipTimeoutMs      = 4000
	DefaultDismissRadiusPx       = 80
	DefaultTooltipWidth          = 320
	DefaultTooltipHeight         = 124
	minCatalogRefreshMinutes     = 5
	maxCatalogRefreshMinutes     = 240
	minTooltipTimeoutMs          = 500
	maxTooltipTimeoutMs     = 30000
	minDismissRadiusPx      = 20
	maxDismissRadiusPx      = 600
	minTooltipWidth         = 180
	minTooltipHeight        = 64
)

// Config holds user-persisted overlay settings.
type Config struct {
	UnifiedHotkey          string `json:"unifiedHotkey"`
	League                 string `json:"league"`
	DisplayCurrency        string `json:"displayCurrency"`
	CatalogRefreshMinutes  int    `json:"catalogRefreshMinutes"`
	TooltipTimeoutMs       int    `json:"tooltipTimeoutMs"`
	TooltipDismissRadiusPx int    `json:"tooltipDismissRadiusPx"`
	TooltipWidth           int    `json:"tooltipWidth"`
	TooltipHeight          int    `json:"tooltipHeight"`
}

// DefaultConfig returns safe initial defaults for first launch.
func DefaultConfig() Config {
	return Config{
		UnifiedHotkey:          DefaultUnifiedHotkey,
		League:                 DefaultLeague,
		DisplayCurrency:        DefaultDisplayCurrency,
		CatalogRefreshMinutes:  DefaultCatalogRefreshMinutes,
		TooltipTimeoutMs:       DefaultTooltipTimeoutMs,
		TooltipDismissRadiusPx: DefaultDismissRadiusPx,
		TooltipWidth:           DefaultTooltipWidth,
		TooltipHeight:          DefaultTooltipHeight,
	}
}

// Normalize fills missing fields and clamps out-of-range numeric values.
func (c Config) Normalize() Config {
	def := DefaultConfig()

	// Trim and fill missing string fields, and enforce supported Display Currency options.
	c.UnifiedHotkey = strings.TrimSpace(c.UnifiedHotkey)
	if c.UnifiedHotkey == "" {
		c.UnifiedHotkey = def.UnifiedHotkey
	}
	c.League = strings.TrimSpace(c.League)
	if c.League == "" {
		c.League = def.League
	}
	switch strings.ToLower(strings.TrimSpace(c.DisplayCurrency)) {
	case "auto", "chaos", "exalted", "divine":
		c.DisplayCurrency = strings.ToLower(strings.TrimSpace(c.DisplayCurrency))
	default:
		c.DisplayCurrency = def.DisplayCurrency
	}

	// Clamp timing and geometry fields so corrupted config files cannot break overlay UX.
	if c.CatalogRefreshMinutes == 0 {
		c.CatalogRefreshMinutes = def.CatalogRefreshMinutes
	} else if c.CatalogRefreshMinutes < minCatalogRefreshMinutes {
		c.CatalogRefreshMinutes = minCatalogRefreshMinutes
	} else if c.CatalogRefreshMinutes > maxCatalogRefreshMinutes {
		c.CatalogRefreshMinutes = maxCatalogRefreshMinutes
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

	// Write to a sibling temp file first, then atomically replace config.json.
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
