package lootfilter

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

// Status summarizes the Dynamic Loot Filter's latest background or manual export outcome.
type Status struct {
	OutputPath     string         `json:"outputPath"`
	PoE2Dir        string         `json:"poe2Dir"`
	LastExportedAt time.Time      `json:"lastExportedAt,omitzero"`
	LastLeague     string         `json:"lastLeague,omitempty"`
	LastBaseSource string         `json:"lastBaseSource,omitempty"`
	LastError      string         `json:"lastError,omitempty"`
	TierCounts     map[string]int `json:"tierCounts,omitempty"`
}

// ExportResult combines the updated Status and full item classification from a SyncAndExport run.
type ExportResult struct {
	Status         Status               `json:"status"`
	Classification ClassificationResult `json:"classification"`
}

// Manager coordinates global lootfilter.json persistence, read-only Base Filter resolution,
// NeverSink preset caching, and serialized atomic regeneration of LuuVongDao_Dynamic.filter.
type Manager struct {
	store      *Store
	neversink  *NeverSinkDownloader
	poe2Dir    string
	outputPath string
	now        func() time.Time

	// configMu serializes SaveConfig and ResetDefaultPalette read-modify-write disk saves;
	// exportMu serializes disk writes and catalog-triggered regenerations on LuuVongDao_Dynamic.filter.
	configMu sync.Mutex
	exportMu sync.Mutex

	mu         sync.RWMutex
	cfg        Config
	status     Status
	onExported func(Status)
}

// NewManager initializes Manager, resolving default PoE2 filter paths when omitted and loading lootfilter.json.
func NewManager(store *Store, neversink *NeverSinkDownloader, poe2Dir, outputPath string, now func() time.Time) (*Manager, error) {
	if store == nil {
		return nil, fmt.Errorf("lootfilter store is required")
	}
	if now == nil {
		now = time.Now
	}
	if strings.TrimSpace(poe2Dir) == "" {
		var err error
		poe2Dir, err = DefaultPoE2FilterDir()
		if err != nil {
			return nil, err
		}
	}
	if strings.TrimSpace(outputPath) == "" {
		outputPath = filepath.Join(poe2Dir, OutputFileName)
	}
	validOutput, err := ValidateOutputPath(outputPath)
	if err != nil {
		return nil, fmt.Errorf("invalid lootfilter output path: %w", err)
	}

	cfg, err := store.Load()
	if err != nil {
		return nil, fmt.Errorf("load lootfilter config: %w", err)
	}

	return &Manager{
		store:      store,
		neversink:  neversink,
		poe2Dir:    poe2Dir,
		outputPath: validOutput,
		now:        now,
		cfg:        cfg,
		status: Status{
			OutputPath: validOutput,
			PoE2Dir:    poe2Dir,
		},
	}, nil
}

// SetOnExported registers an optional callback invoked after every background or manual export.
func (m *Manager) SetOnExported(fn func(Status)) {
	m.mu.Lock()
	m.onExported = fn
	m.mu.Unlock()
}

// Config returns a deep-enough snapshot of the active lootfilter Config for safe read access.
func (m *Manager) Config() Config {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneConfig(m.cfg)
}

// Status returns a snapshot of the latest export status and item tier counts.
func (m *Manager) Status() Status {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneStatus(m.status)
}

// SaveConfig validates, normalizes, and persists cfg atomically to lootfilter.json.
func (m *Manager) SaveConfig(cfg Config) (Config, error) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	return m.saveConfigLocked(cfg)
}

// ResetDefaultPalette resets the 5 Economy Tiers back to "Lưu Vong Đạo — Obsidian & Gold"
// (along with ThemeID and LabelStartTier defaults) while preserving Enabled/AutoSync,
// ApplyThemeToBase, BaseSource, DisabledCategories, Tier Overrides, and Custom Rules.
func (m *Manager) ResetDefaultPalette() (Config, error) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	cfg := m.Config()
	cfg.ThemeID = ThemeObsidianGold
	cfg.LabelStartTier = TierDivine
	cfg.Tiers = DefaultPalette()
	return m.saveConfigLocked(cfg)
}

// ApplyTheme applies visual and audio styling from a built-in Filter Theme onto existing Economy Tiers
// and records ThemeID while preserving thresholds, Show/Hide visibility, ApplyThemeToBase,
// DisabledCategories, Tier Overrides, BaseSource, and Custom Rules.
func (m *Manager) ApplyTheme(themeID string) (Config, error) {
	m.configMu.Lock()
	defer m.configMu.Unlock()
	cfg := m.Config()
	styled, ok := ApplyThemeStyles(cfg.Tiers, themeID)
	if !ok {
		return Config{}, fmt.Errorf("unknown filter theme %q", themeID)
	}
	cfg.ThemeID = NormalizeThemeID(themeID)
	cfg.Tiers = styled
	return m.saveConfigLocked(cfg)
}

func (m *Manager) saveConfigLocked(cfg Config) (Config, error) {
	cfg = cfg.Normalize()
	if err := m.store.Save(cfg); err != nil {
		return Config{}, err
	}
	m.mu.Lock()
	m.cfg = cloneConfig(cfg)
	m.mu.Unlock()
	return cloneConfig(cfg), nil
}

// DiscoverSources returns all read-only OnlineFilters\ and local *.filter candidates in PoE2's folder.
func (m *Manager) DiscoverSources() ([]DiscoveredFilter, error) {
	return DiscoverBaseFilters(m.poe2Dir)
}

// ListNeverSinkPresets returns all 7 official NeverSink PoE2 presets with local cache metadata.
func (m *Manager) ListNeverSinkPresets() []NeverSinkPreset {
	if m.neversink == nil {
		return nil
	}
	return m.neversink.ListPresets()
}

// DownloadNeverSinkPreset fetches a fresh copy of presetID from the allowlisted NeverSink repo
// and updates the local offline cache under %APPDATA%\luu-vong-dao-ovl\filters\neversink\.
func (m *Manager) DownloadNeverSinkPreset(ctx context.Context, presetID string) (NeverSinkPreset, error) {
	if m.neversink == nil {
		return NeverSinkPreset{}, fmt.Errorf("NeverSink downloader is not configured")
	}
	if _, err := m.neversink.Download(ctx, presetID); err != nil {
		return NeverSinkPreset{}, err
	}
	for _, p := range m.neversink.ListPresets() {
		if strings.EqualFold(p.ID, strings.TrimSpace(presetID)) {
			return p, nil
		}
	}
	return NeverSinkPreset{}, fmt.Errorf("preset %q downloaded but not found in catalog", presetID)
}

// OnCatalogRefreshed is the background hook triggered whenever Price Catalog finishes syncing.
// It regenerates LuuVongDao_Dynamic.filter atomically when Enabled && AutoSync are true,
// preserving all Tier Overrides and Custom Rules without ever blocking overlay hotkeys.
func (m *Manager) OnCatalogRefreshed(ctx context.Context, snap catalog.Snapshot) {
	cfg := m.Config()
	if !cfg.Enabled || !cfg.AutoSync || len(snap.Entries) == 0 {
		return
	}
	_, _ = m.SyncAndExport(ctx, snap)
}

// SyncAndExport resolves the configured read-only Base Filter, compiles Economy Tiers + Tier Overrides +
// Custom Rules against snap, and writes LuuVongDao_Dynamic.filter atomically.
func (m *Manager) SyncAndExport(ctx context.Context, snap catalog.Snapshot) (ExportResult, error) {
	m.exportMu.Lock()
	defer m.exportMu.Unlock()

	cfg := m.Config()
	now := m.now().UTC()

	// Step 1: Load read-only Base Filter content from the selected source without mutating it.
	baseContent, sourceLabel, err := m.resolveBaseFilter(ctx, cfg.BaseSource)
	if err != nil {
		st := m.recordError(err)
		return ExportResult{Status: st}, err
	}

	// Step 2: Compile Custom Rules -> Economy Tiers -> Base Filter in strict PoE2 priority order.
	compiled, classification, err := Compile(cfg, snap, baseContent, now)
	if err != nil {
		st := m.recordError(err)
		return ExportResult{Status: st}, err
	}

	// Step 3: Write atomically ONLY to our dedicated output file (never to source or OnlineFilters\).
	if err := WriteAtomic(m.outputPath, compiled); err != nil {
		st := m.recordError(err)
		return ExportResult{Status: st}, err
	}

	m.mu.Lock()
	m.status = Status{
		OutputPath:     m.outputPath,
		PoE2Dir:        m.poe2Dir,
		LastExportedAt: now,
		LastLeague:     strings.TrimSpace(snap.League),
		LastBaseSource: sourceLabel,
		LastError:      "",
		TierCounts:     copyIntMap(classification.TierCounts),
	}
	st := cloneStatus(m.status)
	cb := m.onExported
	m.mu.Unlock()

	if cb != nil {
		cb(st)
	}
	return ExportResult{
		Status:         st,
		Classification: classification,
	}, nil
}

func (m *Manager) resolveBaseFilter(ctx context.Context, src BaseSourceConfig) (content string, label string, err error) {
	switch src.Mode {
	case BaseModeMinimal:
		return MinimalPoE2BaseFilter(), "Built-in Minimal PoE2", nil

	case BaseModeDetected, BaseModeCustom:
		if strings.TrimSpace(src.Path) == "" {
			return "", "", fmt.Errorf("no base filter file selected for mode %q", src.Mode)
		}
		// Prevent self-recursion even via symlinks, NTFS junctions, 8.3 aliases, or hardlinks.
		if absSrc, absErr := filepath.Abs(src.Path); absErr == nil {
			if strings.EqualFold(absSrc, m.outputPath) {
				return "", "", fmt.Errorf("base filter path cannot point to generated output %q", OutputFileName)
			}
			realSrc, srcRealErr := resolveRealPath(absSrc)
			realOut, outRealErr := resolveRealPath(m.outputPath)
			if srcRealErr == nil && outRealErr == nil && strings.EqualFold(realSrc, realOut) {
				return "", "", fmt.Errorf("base filter path resolves to generated output %q", OutputFileName)
			}
			if srcInfo, err1 := os.Stat(absSrc); err1 == nil {
				if outInfo, err2 := os.Stat(m.outputPath); err2 == nil && os.SameFile(srcInfo, outInfo) {
					return "", "", fmt.Errorf("base filter file is identical to generated output %q", OutputFileName)
				}
			}
		}
		text, readErr := ReadBaseFilterFile(src.Path)
		if readErr != nil {
			return "", "", readErr
		}
		return text, filepath.Base(src.Path), nil

	case BaseModeNeverSink:
		if m.neversink == nil {
			return "", "", fmt.Errorf("NeverSink downloader is not configured")
		}
		preset := src.NeverSinkPreset
		if preset == "" {
			preset = DefaultNeverSinkPreset
		}
		// Prefer offline local cache so periodic catalog refreshes work even without GitHub access.
		if cached, ok, loadErr := m.neversink.LoadCached(preset); loadErr != nil {
			return "", "", loadErr
		} else if ok {
			return cached, "NeverSink " + preset, nil
		}
		downloaded, dlErr := m.neversink.Download(ctx, preset)
		if dlErr != nil {
			return "", "", dlErr
		}
		return downloaded, "NeverSink " + preset, nil

	default:
		return MinimalPoE2BaseFilter(), "Built-in Minimal PoE2", nil
	}
}

func (m *Manager) recordError(err error) Status {
	m.mu.Lock()
	m.status.LastError = err.Error()
	st := cloneStatus(m.status)
	cb := m.onExported
	m.mu.Unlock()
	if cb != nil {
		cb(st)
	}
	return st
}

func cloneConfig(cfg Config) Config {
	cp := cfg
	if cfg.Tiers != nil {
		cp.Tiers = make([]EconomyTier, len(cfg.Tiers))
		copy(cp.Tiers, cfg.Tiers)
	}
	if cfg.Overrides != nil {
		cp.Overrides = make(map[string]string, len(cfg.Overrides))
		for k, v := range cfg.Overrides {
			cp.Overrides[k] = v
		}
	}
	if cfg.DisabledCategories != nil {
		cp.DisabledCategories = make([]string, len(cfg.DisabledCategories))
		copy(cp.DisabledCategories, cfg.DisabledCategories)
	}
	if cfg.CustomRules != nil {
		cp.CustomRules = make([]CustomRule, len(cfg.CustomRules))
		copy(cp.CustomRules, cfg.CustomRules)
	}
	return cp
}

func cloneStatus(st Status) Status {
	cp := st
	cp.TierCounts = copyIntMap(st.TierCounts)
	return cp
}

func copyIntMap(in map[string]int) map[string]int {
	if in == nil {
		return nil
	}
	out := make(map[string]int, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}
