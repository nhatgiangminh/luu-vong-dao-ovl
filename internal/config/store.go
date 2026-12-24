package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
)

const (
	AppDirName = "luu-vong-dao-ovl"
	fileName   = "config.json"

	DefaultUnifiedHotkey         = "Ctrl+D"
	DefaultGroundCheckHotkey     = "Ctrl+Shift+D"
	DefaultLeague                = "Standard"
	DefaultDisplayCurrency       = "auto"
	DefaultCatalogRefreshMinutes = 20
	DefaultModTolerancePercent   = 10.0
	DefaultModToleranceMode      = "min"
	DefaultSmartPreselectMods    = true
	DefaultTooltipTimeoutMs      = 4000
	DefaultDismissRadiusPx       = 80
	DefaultTooltipWidth          = 320
	DefaultTooltipHeight         = 124
	DefaultGearPanelWidth        = 460
	DefaultGearPanelHeight       = 560
	minCatalogRefreshMinutes     = 5
	maxCatalogRefreshMinutes     = 240
	maxModTolerancePercent       = 50.0
	minTooltipTimeoutMs          = 500
	maxTooltipTimeoutMs          = 30000
	minDismissRadiusPx           = 20
	maxDismissRadiusPx           = 600
	minTooltipWidth              = 180
	minTooltipHeight             = 64
	minGearPanelWidth            = 360
	minGearPanelHeight           = 360
)

// Config holds user-persisted overlay settings.
type Config struct {
	UnifiedHotkey          string  `json:"unifiedHotkey"`
	QuickCheckHotkey       string  `json:"quickCheckHotkey,omitempty"`
	GroundCheckHotkey      string  `json:"groundCheckHotkey"`
	League                 string  `json:"league"`
	DisplayCurrency        string  `json:"displayCurrency"`
	CatalogRefreshMinutes  int     `json:"catalogRefreshMinutes"`
	ModTolerancePercent    float64 `json:"modTolerancePercent"`
	ModToleranceMode       string  `json:"modToleranceMode"`
	SmartPreselectMods     bool    `json:"smartPreselectMods"`
	TooltipTimeoutMs       int     `json:"tooltipTimeoutMs"`
	TooltipDismissRadiusPx int     `json:"tooltipDismissRadiusPx"`
	TooltipWidth           int     `json:"tooltipWidth"`
	TooltipHeight          int     `json:"tooltipHeight"`
	GearPanelWidth         int     `json:"gearPanelWidth"`
	GearPanelHeight        int     `json:"gearPanelHeight"`
}

// DefaultConfig returns safe initial defaults for first launch.
func DefaultConfig() Config {
	return Config{
		UnifiedHotkey:          DefaultUnifiedHotkey,
		GroundCheckHotkey:      DefaultGroundCheckHotkey,
		League:                 DefaultLeague,
		DisplayCurrency:        DefaultDisplayCurrency,
		CatalogRefreshMinutes:  DefaultCatalogRefreshMinutes,
		ModTolerancePercent:    DefaultModTolerancePercent,
		ModToleranceMode:       DefaultModToleranceMode,
		SmartPreselectMods:     DefaultSmartPreselectMods,
		TooltipTimeoutMs:       DefaultTooltipTimeoutMs,
		TooltipDismissRadiusPx: DefaultDismissRadiusPx,
		TooltipWidth:           DefaultTooltipWidth,
		TooltipHeight:          DefaultTooltipHeight,
		GearPanelWidth:         DefaultGearPanelWidth,
		GearPanelHeight:        DefaultGearPanelHeight,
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
	c.QuickCheckHotkey = strings.TrimSpace(c.QuickCheckHotkey)
	if strings.EqualFold(c.QuickCheckHotkey, c.UnifiedHotkey) {
		c.QuickCheckHotkey = ""
	}
	// Preserve empty GroundCheckHotkey as intentionally disabled; only clear collisions.
	c.GroundCheckHotkey = strings.TrimSpace(c.GroundCheckHotkey)
	if c.GroundCheckHotkey != "" &&
		(strings.EqualFold(c.GroundCheckHotkey, c.UnifiedHotkey) ||
			(c.QuickCheckHotkey != "" && strings.EqualFold(c.GroundCheckHotkey, c.QuickCheckHotkey))) {
		c.GroundCheckHotkey = ""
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

	// Normalize Mod Roll Tolerance mode and clamp percentage to [0, 50]%.
	switch strings.ToLower(strings.TrimSpace(c.ModToleranceMode)) {
	case "min", "symmetric":
		c.ModToleranceMode = strings.ToLower(strings.TrimSpace(c.ModToleranceMode))
	default:
		c.ModToleranceMode = def.ModToleranceMode
	}
	if math.IsNaN(c.ModTolerancePercent) || math.IsInf(c.ModTolerancePercent, 0) {
		c.ModTolerancePercent = def.ModTolerancePercent
	} else if c.ModTolerancePercent < 0 {
		c.ModTolerancePercent = 0
	} else if c.ModTolerancePercent > maxModTolerancePercent {
		c.ModTolerancePercent = maxModTolerancePercent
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
	if c.GearPanelWidth < minGearPanelWidth {
		c.GearPanelWidth = def.GearPanelWidth
	}
	if c.GearPanelHeight < minGearPanelHeight {
		c.GearPanelHeight = def.GearPanelHeight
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

	// Seed defaults before unmarshaling so missing fields in older configs keep defaults
	// while explicit 0 values (such as 0% Mod Roll Tolerance) are preserved.
	cfg := DefaultConfig()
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
