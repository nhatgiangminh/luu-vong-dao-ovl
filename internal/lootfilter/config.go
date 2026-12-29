package lootfilter

import (
	"math"
	"strings"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const (
	ConfigFileName = "lootfilter.json"
	OutputFileName = "LuuVongDao_Dynamic.filter"

	// Path of Exile 2 .filter directive bounds.
	MinFontSize    = 18
	MaxFontSize    = 45
	MinMinimapSize = 0
	MaxMinimapSize = 2
	MinAlertID     = 1
	MaxAlertID     = 16
	MinAlertVolume = 0
	MaxAlertVolume = 300

	// Canonical Economy Tier identifiers (6-tier S-E scale aligned 1-to-1 with NeverSink PoE2).
	TierS = "tier_s"
	TierA = "tier_a"
	TierB = "tier_b"
	TierC = "tier_c"
	TierD = "tier_d"
	TierE = "tier_e"

	// Supported read-only Base Filter source modes (ADR 0005).
	BaseModeDetected  = "detected"
	BaseModeNeverSink = "neversink"
	BaseModeCustom    = "custom"
	BaseModeMinimal   = "minimal"

	DefaultNeverSinkPreset = "2-SEMI-STRICT"

	// Canonical built-in Filter Theme identifiers.
	ThemeObsidianGold     = "obsidian_gold"
	ThemeWraeclastClassic = "wraeclast_classic"
	ThemeVaalArcana       = "vaal_arcana"
)

var (
	// Valid PoE2 PlayEffect and MinimapIcon color tokens.
	validFilterColors = map[string]string{
		"red":    "Red",
		"green":  "Green",
		"blue":   "Blue",
		"brown":  "Brown",
		"white":  "White",
		"yellow": "Yellow",
		"cyan":   "Cyan",
		"grey":   "Grey",
		"orange": "Orange",
		"pink":   "Pink",
		"purple": "Purple",
	}

	// Valid PoE2 MinimapIcon shape tokens.
	validMinimapShapes = map[string]string{
		"circle":          "Circle",
		"diamond":         "Diamond",
		"hexagon":         "Hexagon",
		"square":          "Square",
		"star":            "Star",
		"triangle":        "Triangle",
		"cross":           "Cross",
		"moon":            "Moon",
		"raindrop":        "Raindrop",
		"kite":            "Kite",
		"pentagon":        "Pentagon",
		"upsidedownhouse": "UpsideDownHouse",
	}
)

// RGBA stores a PoE2 .filter color with channels clamped to [0, 255].
type RGBA struct {
	R int `json:"r"`
	G int `json:"g"`
	B int `json:"b"`
	A int `json:"a"`
}

// Clamp restricts all four color channels into the valid PoE2 [0, 255] range.
func (c RGBA) Clamp() RGBA {
	return RGBA{
		R: clampInt(c.R, 0, 255),
		G: clampInt(c.G, 0, 255),
		B: clampInt(c.B, 0, 255),
		A: clampInt(c.A, 0, 255),
	}
}

// MinimapIcon configures the PoE2 MinimapIcon directive for an Economy Tier.
type MinimapIcon struct {
	Enabled bool   `json:"enabled"`
	Size    int    `json:"size"`
	Color   string `json:"color"`
	Shape   string `json:"shape"`
}

// AlertSound configures the PoE2 PlayAlertSound or CustomAlertSound directive.
type AlertSound struct {
	Enabled    bool   `json:"enabled"`
	ID         int    `json:"id"`
	Volume     int    `json:"volume"`
	CustomPath string `json:"customPath,omitempty"`
}

// EconomyTier defines one price threshold bucket, Show/Hide visibility, and label styling.
type EconomyTier struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	MinExalted         float64     `json:"minExalted"`
	UseDivineThreshold bool        `json:"useDivineThreshold"`
	MinDivines         float64     `json:"minDivines,omitempty"`
	Visible            bool        `json:"visible"`
	FontSize           int         `json:"fontSize"`
	TextColor          RGBA        `json:"textColor"`
	BorderColor        RGBA        `json:"borderColor"`
	BgColor            RGBA        `json:"bgColor"`
	BeamColor          string      `json:"beamColor"`
	BeamTemp           bool        `json:"beamTemp,omitempty"`
	MinimapIcon        MinimapIcon `json:"minimapIcon"`
	AlertSound         AlertSound  `json:"alertSound"`
}

// EffectiveMinExalted returns this tier's threshold converted into Exalted Orbs using active league rates.
// When UseDivineThreshold is set and ExaltedPerDivine is unavailable (<= 0, NaN, or Inf), falls back to MinExalted.
func (t EconomyTier) EffectiveMinExalted(rates catalog.Rates) float64 {
	if t.UseDivineThreshold {
		divs := t.MinDivines
		if math.IsNaN(divs) || math.IsInf(divs, 0) || divs <= 0 {
			divs = 1
		}
		if !math.IsNaN(rates.ExaltedPerDivine) && !math.IsInf(rates.ExaltedPerDivine, 0) && rates.ExaltedPerDivine > 0 {
			return divs * rates.ExaltedPerDivine
		}
	}
	if t.MinExalted < 0 || math.IsNaN(t.MinExalted) || math.IsInf(t.MinExalted, 0) {
		return 0
	}
	return t.MinExalted
}

// BaseSourceConfig records which read-only Base Filter source is appended below Economy Tiers.
type BaseSourceConfig struct {
	Mode            string `json:"mode"`
	Path            string `json:"path,omitempty"`
	NeverSinkPreset string `json:"neversinkPreset,omitempty"`
}

// CustomRule holds a top-priority user-defined PoE2 .filter rule block.
type CustomRule struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	RawBlock string `json:"rawBlock"`
}

// Config holds the user's global Dynamic Loot Filter configuration persisted in lootfilter.json.
// Settings and Tier Overrides are shared across leagues while item prices track the active league.
type Config struct {
	Enabled            bool              `json:"enabled"`
	AutoSync           bool              `json:"autoSync"`
	ThemeID            string            `json:"themeId,omitempty"`
	LabelStartTier     string            `json:"labelStartTier,omitempty"`
	ApplyThemeToBase   bool              `json:"applyThemeToBase"`
	BaseSource         BaseSourceConfig  `json:"baseSource"`
	Tiers              []EconomyTier     `json:"tiers"`
	Overrides          map[string]string `json:"overrides"`
	DisabledCategories []string          `json:"disabledCategories,omitempty"`
	CustomRules        []CustomRule      `json:"customRules"`
}

// IsCategoryGroupEnabled reports whether the given canonical category group participates
// in Economy Tier generation (all 14 groups default to enabled when omitted from DisabledCategories).
func (c Config) IsCategoryGroupEnabled(group string) bool {
	target := strings.TrimSpace(group)
	if target == "" {
		return true
	}
	for _, disabled := range c.DisabledCategories {
		if strings.EqualFold(strings.TrimSpace(disabled), target) {
			return false
		}
	}
	return true
}

// BasePreviewSwatch describes one representative Base Filter ground label preview for the UI.
type BasePreviewSwatch struct {
	Label       string `json:"label"`
	Category    string `json:"category"`
	TierID      string `json:"tierId"`
	BgColor     RGBA   `json:"bgColor"`
	TextColor   RGBA   `json:"textColor"`
	BorderColor RGBA   `json:"borderColor"`
	BeamColor   string `json:"beamColor,omitempty"`
}

// FilterTheme bundles a named visual and audio preset for Economy Tiers (and optional
// non-destructive Base Filter restyling) without altering thresholds, visibility, or Tier Overrides.
type FilterTheme struct {
	ID          string              `json:"id"`
	Name        string              `json:"name"`
	Description string              `json:"description"`
	Tiers       []EconomyTier       `json:"tiers"`
	BasePreview []BasePreviewSwatch `json:"basePreview,omitempty"`
}

// DefaultPalette returns the signature "Lưu Vong Đạo — Obsidian & Gold" 6-tier (S-E) palette
// designed for WCAG AAA contrast across dark, fiery, and bright PoE2 map biomes.
func DefaultPalette() []EconomyTier {
	return []EconomyTier{
		{
			ID:                 TierS,
			Name:               "S-Tier",
			MinExalted:         100,
			UseDivineThreshold: true,
			MinDivines:         1,
			Visible:            true,
			FontSize:           45,
			BgColor:            RGBA{R: 245, G: 198, B: 66, A: 250},
			TextColor:          RGBA{R: 15, G: 12, B: 10, A: 255},
			BorderColor:        RGBA{R: 255, G: 250, B: 230, A: 255},
			BeamColor:          "Yellow",
			MinimapIcon:        MinimapIcon{Enabled: true, Size: 0, Color: "Yellow", Shape: "Star"},
			AlertSound:         AlertSound{Enabled: true, ID: 6, Volume: 300},
		},
		{
			ID:          TierA,
			Name:        "A-Tier",
			MinExalted:  20,
			Visible:     true,
			FontSize:    41,
			BgColor:     RGBA{R: 7, G: 28, B: 26, A: 245},
			TextColor:   RGBA{R: 94, G: 242, B: 200, A: 255},
			BorderColor: RGBA{R: 45, G: 212, B: 191, A: 255},
			BeamColor:   "Cyan",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 0, Color: "Cyan", Shape: "Diamond"},
			AlertSound:  AlertSound{Enabled: true, ID: 1, Volume: 260},
		},
		{
			ID:          TierB,
			Name:        "B-Tier",
			MinExalted:  5,
			Visible:     true,
			FontSize:    37,
			BgColor:     RGBA{R: 12, G: 20, B: 38, A: 240},
			TextColor:   RGBA{R: 125, G: 211, B: 252, A: 255},
			BorderColor: RGBA{R: 56, G: 189, B: 248, A: 255},
			BeamColor:   "Blue",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 1, Color: "Blue", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: true, ID: 2, Volume: 200},
		},
		{
			ID:          TierC,
			Name:        "C-Tier",
			MinExalted:  1,
			Visible:     true,
			FontSize:    33,
			BgColor:     RGBA{R: 18, G: 20, B: 26, A: 225},
			TextColor:   RGBA{R: 226, G: 232, B: 240, A: 255},
			BorderColor: RGBA{R: 180, G: 154, B: 114, A: 215},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 2, Color: "White", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 150},
		},
		{
			ID:          TierD,
			Name:        "D-Tier",
			MinExalted:  0.2,
			Visible:     false, // Default Hide (0.2-1 ex); easy 1-click toggle to Show early league.
			FontSize:    30,
			BgColor:     RGBA{R: 15, G: 17, B: 22, A: 205},
			TextColor:   RGBA{R: 186, G: 196, B: 210, A: 245},
			BorderColor: RGBA{R: 110, G: 122, B: 138, A: 185},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: false, Size: 2, Color: "Grey", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 100},
		},
		{
			ID:          TierE,
			Name:        "E-Tier",
			MinExalted:  0,
			Visible:     false, // Default Hide (< 0.2 ex); still readable when holding Alt.
			FontSize:    26,
			BgColor:     RGBA{R: 12, G: 14, B: 18, A: 180},
			TextColor:   RGBA{R: 148, G: 163, B: 184, A: 235},
			BorderColor: RGBA{R: 71, G: 85, B: 105, A: 160},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: false, Size: 2, Color: "Grey", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 100},
		},
	}
}

// WraeclastClassicPalette returns the stock-authentic Path of Exile 2 classic 6-tier (S-E) theme:
// pure white + vivid crimson-magenta plate strictly for S-Tier / Apex drops, and near-black
// translucent plates with bright category-colored text & matching PlayEffect beams for A-E.
func WraeclastClassicPalette() []EconomyTier {
	return []EconomyTier{
		{
			ID:                 TierS,
			Name:               "S-Tier",
			MinExalted:         100,
			UseDivineThreshold: true,
			MinDivines:         1,
			Visible:            true,
			FontSize:           45,
			BgColor:            RGBA{R: 255, G: 255, B: 255, A: 255},
			TextColor:          RGBA{R: 204, G: 34, B: 110, A: 255},
			BorderColor:        RGBA{R: 255, G: 255, B: 255, A: 255},
			BeamColor:          "Pink",
			MinimapIcon:        MinimapIcon{Enabled: true, Size: 0, Color: "Pink", Shape: "Star"},
			AlertSound:         AlertSound{Enabled: true, ID: 6, Volume: 300},
		},
		{
			ID:          TierA,
			Name:        "A-Tier",
			MinExalted:  20,
			Visible:     true,
			FontSize:    41,
			BgColor:     RGBA{R: 12, G: 6, B: 8, A: 238},
			TextColor:   RGBA{R: 224, G: 72, B: 72, A: 255},
			BorderColor: RGBA{R: 176, G: 36, B: 48, A: 230},
			BeamColor:   "Red",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 0, Color: "Red", Shape: "Diamond"},
			AlertSound:  AlertSound{Enabled: true, ID: 1, Volume: 260},
		},
		{
			ID:          TierB,
			Name:        "B-Tier",
			MinExalted:  5,
			Visible:     true,
			FontSize:    37,
			BgColor:     RGBA{R: 8, G: 8, B: 8, A: 230},
			TextColor:   RGBA{R: 240, G: 196, B: 68, A: 255},
			BorderColor: RGBA{R: 168, G: 132, B: 42, A: 190},
			BeamColor:   "Yellow",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 1, Color: "Yellow", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: true, ID: 2, Volume: 200},
		},
		{
			ID:          TierC,
			Name:        "C-Tier",
			MinExalted:  1,
			Visible:     true,
			FontSize:    33,
			BgColor:     RGBA{R: 6, G: 8, B: 10, A: 220},
			TextColor:   RGBA{R: 142, G: 214, B: 222, A: 255},
			BorderColor: RGBA{R: 0, G: 0, B: 0, A: 0},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 2, Color: "Cyan", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 150},
		},
		{
			ID:          TierD,
			Name:        "D-Tier",
			MinExalted:  0.2,
			Visible:     false,
			FontSize:    30,
			BgColor:     RGBA{R: 4, G: 4, B: 6, A: 205},
			TextColor:   RGBA{R: 205, G: 192, B: 160, A: 245},
			BorderColor: RGBA{R: 0, G: 0, B: 0, A: 0},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: false, Size: 2, Color: "Grey", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 100},
		},
		{
			ID:          TierE,
			Name:        "E-Tier",
			MinExalted:  0,
			Visible:     false,
			FontSize:    26,
			BgColor:     RGBA{R: 0, G: 0, B: 0, A: 190},
			TextColor:   RGBA{R: 170, G: 158, B: 130, A: 235},
			BorderColor: RGBA{R: 0, G: 0, B: 0, A: 0},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: false, Size: 2, Color: "Grey", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 100},
		},
	}
}

// VaalArcanaPalette returns a high-contrast crimson, magenta, and deep violet 6-tier (S-E) palette
// distinct from both Obsidian & Gold and Wraeclast Classic+.
func VaalArcanaPalette() []EconomyTier {
	return []EconomyTier{
		{
			ID:                 TierS,
			Name:               "S-Tier",
			MinExalted:         100,
			UseDivineThreshold: true,
			MinDivines:         1,
			Visible:            true,
			FontSize:           45,
			BgColor:            RGBA{R: 220, G: 38, B: 38, A: 252},
			TextColor:          RGBA{R: 255, G: 251, B: 235, A: 255},
			BorderColor:        RGBA{R: 253, G: 224, B: 71, A: 255},
			BeamColor:          "Red",
			MinimapIcon:        MinimapIcon{Enabled: true, Size: 0, Color: "Red", Shape: "Star"},
			AlertSound:         AlertSound{Enabled: true, ID: 6, Volume: 300},
		},
		{
			ID:          TierA,
			Name:        "A-Tier",
			MinExalted:  20,
			Visible:     true,
			FontSize:    41,
			BgColor:     RGBA{R: 36, G: 11, B: 54, A: 245},
			TextColor:   RGBA{R: 244, G: 114, B: 182, A: 255},
			BorderColor: RGBA{R: 236, G: 72, B: 153, A: 255},
			BeamColor:   "Pink",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 0, Color: "Pink", Shape: "Diamond"},
			AlertSound:  AlertSound{Enabled: true, ID: 1, Volume: 260},
		},
		{
			ID:          TierB,
			Name:        "B-Tier",
			MinExalted:  5,
			Visible:     true,
			FontSize:    37,
			BgColor:     RGBA{R: 23, G: 16, B: 54, A: 240},
			TextColor:   RGBA{R: 192, G: 132, B: 252, A: 255},
			BorderColor: RGBA{R: 168, G: 85, B: 247, A: 255},
			BeamColor:   "Purple",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 1, Color: "Purple", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: true, ID: 2, Volume: 200},
		},
		{
			ID:          TierC,
			Name:        "C-Tier",
			MinExalted:  1,
			Visible:     true,
			FontSize:    33,
			BgColor:     RGBA{R: 22, G: 20, B: 32, A: 225},
			TextColor:   RGBA{R: 226, G: 232, B: 240, A: 255},
			BorderColor: RGBA{R: 100, G: 116, B: 139, A: 220},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: true, Size: 2, Color: "White", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 150},
		},
		{
			ID:          TierD,
			Name:        "D-Tier",
			MinExalted:  0.2,
			Visible:     false,
			FontSize:    30,
			BgColor:     RGBA{R: 18, G: 16, B: 26, A: 200},
			TextColor:   RGBA{R: 182, G: 176, B: 202, A: 240},
			BorderColor: RGBA{R: 84, G: 80, B: 108, A: 185},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: false, Size: 2, Color: "Grey", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 100},
		},
		{
			ID:          TierE,
			Name:        "E-Tier",
			MinExalted:  0,
			Visible:     false,
			FontSize:    26,
			BgColor:     RGBA{R: 15, G: 14, B: 20, A: 175},
			TextColor:   RGBA{R: 139, G: 135, B: 158, A: 230},
			BorderColor: RGBA{R: 68, G: 64, B: 88, A: 165},
			BeamColor:   "",
			MinimapIcon: MinimapIcon{Enabled: false, Size: 2, Color: "Grey", Shape: "Circle"},
			AlertSound:  AlertSound{Enabled: false, ID: 1, Volume: 100},
		},
	}
}

// PaletteForTheme returns the canonical 6-tier Economy Tier palette for themeID.
func PaletteForTheme(themeID string) []EconomyTier {
	switch NormalizeThemeID(themeID) {
	case ThemeWraeclastClassic:
		return WraeclastClassicPalette()
	case ThemeVaalArcana:
		return VaalArcanaPalette()
	default:
		return DefaultPalette()
	}
}

// BuiltInThemes returns all 3 selectable built-in Filter Themes in canonical display order.
func BuiltInThemes() []FilterTheme {
	return []FilterTheme{
		{
			ID:          ThemeObsidianGold,
			Name:        "Obsidian & Gold",
			Description: "Signature high-contrast gold, jade, and cobalt on obsidian.",
			Tiers:       DefaultPalette(),
			BasePreview: basePreviewForTheme(ThemeObsidianGold),
		},
		{
			ID:          ThemeWraeclastClassic,
			Name:        "Wraeclast Classic+",
			Description: "Stock-authentic dark translucent plates with vivid colored text, matching beams, and pure-white Divine+.",
			Tiers:       WraeclastClassicPalette(),
			BasePreview: basePreviewForTheme(ThemeWraeclastClassic),
		},
		{
			ID:          ThemeVaalArcana,
			Name:        "Vaal Arcana",
			Description: "High-visibility crimson, magenta, and deep violet endgame palette.",
			Tiers:       VaalArcanaPalette(),
			BasePreview: basePreviewForTheme(ThemeVaalArcana),
		},
	}
}

// NormalizeThemeID maps a raw theme identifier onto a valid built-in Filter Theme ID,
// defaulting to ThemeObsidianGold when empty or unrecognized.
func NormalizeThemeID(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case ThemeWraeclastClassic:
		return ThemeWraeclastClassic
	case ThemeVaalArcana:
		return ThemeVaalArcana
	default:
		return ThemeObsidianGold
	}
}

// legacyTierIDAliases migrates pre-v1.7 5-tier IDs onto the canonical 6-tier S-E scale.
var legacyTierIDAliases = map[string]string{
	"tier_divine":   TierS,
	"tier_high":     TierA,
	"tier_valuable": TierB,
	"tier_standard": TierC,
	"tier_low":      TierE,
}

func migrateTierID(raw string) (string, bool) {
	trimmed := strings.TrimSpace(raw)
	if mapped, ok := legacyTierIDAliases[strings.ToLower(trimmed)]; ok {
		return mapped, true
	}
	return trimmed, false
}

// NormalizeLabelStartTier maps a raw Starting Tier identifier (including legacy v1.6 IDs)
// onto one of the 6 canonical Economy Tier IDs, defaulting to TierS.
func NormalizeLabelStartTier(raw string) string {
	migrated, _ := migrateTierID(raw)
	switch strings.ToLower(migrated) {
	case TierE:
		return TierE
	case TierD:
		return TierD
	case TierC:
		return TierC
	case TierB:
		return TierB
	case TierA:
		return TierA
	default:
		return TierS
	}
}

// TierRank returns the ascending priority rank [0..5] for canonical Economy Tiers
// (E=0, D=1, C=2, B=3, A=4, S=5). Unknown custom IDs return 5 so user-invented tier IDs
// retain full styling rather than losing configured boxes silently.
func TierRank(tierID string) int {
	migrated, _ := migrateTierID(tierID)
	switch strings.ToLower(migrated) {
	case TierE:
		return 0
	case TierD:
		return 1
	case TierC:
		return 2
	case TierB:
		return 3
	case TierA:
		return 4
	default:
		return 5
	}
}

// beamTextColors maps all 11 canonical PoE2 PlayEffect color tokens to crisp, high-contrast
// ground-label text RGB values for stock-plate tiers below LabelStartTier.
var beamTextColors = map[string]RGBA{
	"Red":    {R: 232, G: 76, B: 76, A: 255},
	"Green":  {R: 82, G: 218, B: 118, A: 255},
	"Blue":   {R: 104, G: 178, B: 255, A: 255},
	"Brown":  {R: 214, G: 158, B: 98, A: 255},
	"White":  {R: 242, G: 242, B: 242, A: 255},
	"Yellow": {R: 242, G: 198, B: 72, A: 255},
	"Cyan":   {R: 84, G: 224, B: 216, A: 255},
	"Grey":   {R: 176, G: 184, B: 196, A: 255},
	"Orange": {R: 245, G: 152, B: 66, A: 255},
	"Pink":   {R: 244, G: 114, B: 182, A: 255},
	"Purple": {R: 196, G: 132, B: 252, A: 255},
}

// BeamTextColor resolves a PoE2 PlayEffect beam color token to its matching text RGBA.
func BeamTextColor(beamColor string) (RGBA, bool) {
	tok := canonicalColor(beamColor)
	if tok == "" {
		return RGBA{}, false
	}
	c, ok := beamTextColors[tok]
	return c, ok
}

// ApplyThemeStyles copies only visual and audio styling (colors, font size, beam, minimap icon,
// alert sound) from the named Filter Theme onto matching tier IDs, preserving each tier's
// thresholds, Name, and Show/Hide visibility untouched.
func ApplyThemeStyles(tiers []EconomyTier, themeID string) ([]EconomyTier, bool) {
	// Step 1: Locate the requested built-in Filter Theme by canonical ID.
	var themeTiers []EconomyTier
	key := strings.ToLower(strings.TrimSpace(themeID))
	for _, th := range BuiltInThemes() {
		if th.ID == key {
			themeTiers = th.Tiers
			break
		}
	}
	if len(themeTiers) == 0 {
		return nil, false
	}
	if len(tiers) == 0 {
		return themeTiers, true
	}

	// Step 2: Index theme styles by tier ID and merge visual/audio fields only.
	byID := make(map[string]EconomyTier, len(themeTiers))
	for _, st := range themeTiers {
		byID[st.ID] = st
	}

	out := make([]EconomyTier, len(tiers))
	for i, cur := range tiers {
		if styled, ok := byID[cur.ID]; ok {
			cur.FontSize = styled.FontSize
			cur.TextColor = styled.TextColor
			cur.BorderColor = styled.BorderColor
			cur.BgColor = styled.BgColor
			cur.BeamColor = styled.BeamColor
			cur.BeamTemp = styled.BeamTemp
			cur.MinimapIcon = styled.MinimapIcon
			cur.AlertSound = styled.AlertSound
		}
		out[i] = cur
	}
	return out, true
}

// DefaultConfig returns a safe initial configuration using the Obsidian & Gold 6-tier S-E palette.
func DefaultConfig() Config {
	return Config{
		Enabled:          false,
		AutoSync:         true,
		ThemeID:          ThemeObsidianGold,
		LabelStartTier:   TierS,
		ApplyThemeToBase: false,
		BaseSource: BaseSourceConfig{
			Mode:            BaseModeMinimal,
			NeverSinkPreset: DefaultNeverSinkPreset,
		},
		Tiers:              DefaultPalette(),
		Overrides:          make(map[string]string),
		DisabledCategories: []string{},
		CustomRules:        []CustomRule{},
	}
}

// Normalize clamps all numeric fields, validates PoE2 color/shape tokens to prevent
// invalid directive injection, migrates legacy v1.2-v1.6 5-tier configs cleanly onto
// the 6-tier S-E palette for the active theme, and drops dangling Tier Overrides.
func (c Config) Normalize() Config {
	// Step 0: Canonicalize active Filter Theme ID and Starting Tier (preserving ApplyThemeToBase as-is).
	c.ThemeID = NormalizeThemeID(c.ThemeID)
	c.LabelStartTier = NormalizeLabelStartTier(c.LabelStartTier)

	// Step 1: Validate base filter source configuration.
	switch strings.ToLower(strings.TrimSpace(c.BaseSource.Mode)) {
	case BaseModeDetected, BaseModeNeverSink, BaseModeCustom, BaseModeMinimal:
		c.BaseSource.Mode = strings.ToLower(strings.TrimSpace(c.BaseSource.Mode))
	default:
		c.BaseSource.Mode = BaseModeMinimal
	}
	c.BaseSource.Path = strings.TrimSpace(c.BaseSource.Path)
	c.BaseSource.NeverSinkPreset = strings.TrimSpace(c.BaseSource.NeverSinkPreset)
	if c.BaseSource.NeverSinkPreset == "" {
		c.BaseSource.NeverSinkPreset = DefaultNeverSinkPreset
	}

	// Step 2: Normalize Economy Tiers. Empty configs or legacy 5-tier configs (tier_divine..tier_low)
	// reset cleanly to the active theme's canonical 6-tier S-E palette while Overrides, LabelStartTier,
	// BaseSource, DisabledCategories, and CustomRules are preserved below.
	hasLegacyTiers := false
	for _, t := range c.Tiers {
		if _, legacy := migrateTierID(t.ID); legacy {
			hasLegacyTiers = true
			break
		}
	}
	if len(c.Tiers) == 0 || hasLegacyTiers {
		c.Tiers = PaletteForTheme(c.ThemeID)
	} else {
		cleaned := make([]EconomyTier, 0, len(c.Tiers))
		seenIDs := make(map[string]struct{}, len(c.Tiers))
		for _, t := range c.Tiers {
			t = normalizeTier(t)
			if t.ID == "" {
				continue
			}
			if _, dup := seenIDs[t.ID]; dup {
				continue
			}
			seenIDs[t.ID] = struct{}{}
			cleaned = append(cleaned, t)
		}
		if len(cleaned) == 0 {
			c.Tiers = PaletteForTheme(c.ThemeID)
		} else {
			c.Tiers = cleaned
		}
	}

	validTierIDs := make(map[string]struct{}, len(c.Tiers))
	for _, t := range c.Tiers {
		validTierIDs[t.ID] = struct{}{}
	}

	// Step 3: Normalize Fixed-Pin Tier Overrides (keys lowercased, legacy tier IDs remapped, dangling IDs dropped).
	normOverrides := make(map[string]string, len(c.Overrides))
	for rawKey, rawTierID := range c.Overrides {
		key := NormalizeItemKey(rawKey)
		tid, _ := migrateTierID(rawTierID)
		if key == "" {
			continue
		}
		if _, ok := validTierIDs[tid]; !ok {
			continue
		}
		normOverrides[key] = tid
	}
	c.Overrides = normOverrides

	// Step 4: Normalize DisabledCategories against the canonical 14 category groups in deterministic order.
	if len(c.DisabledCategories) == 0 {
		c.DisabledCategories = []string{}
	} else {
		disabledSet := make(map[string]struct{}, len(c.DisabledCategories))
		for _, raw := range c.DisabledCategories {
			key := strings.ToLower(strings.TrimSpace(raw))
			if key != "" {
				disabledSet[key] = struct{}{}
			}
		}
		normDisabled := make([]string, 0, len(disabledSet))
		for _, canonical := range catalog.AllFilterCategoryGroups {
			if _, off := disabledSet[strings.ToLower(canonical)]; off {
				normDisabled = append(normDisabled, canonical)
			}
		}
		c.DisabledCategories = normDisabled
	}

	// Step 5: Normalize user Custom Rules (preserving order, stripping BOM/CR/nulls).
	if c.CustomRules == nil {
		c.CustomRules = []CustomRule{}
	} else {
		normRules := make([]CustomRule, 0, len(c.CustomRules))
		for _, r := range c.CustomRules {
			r.ID = strings.TrimSpace(r.ID)
			r.Name = strings.TrimSpace(r.Name)
			r.RawBlock = cleanFilterText(r.RawBlock)
			normRules = append(normRules, r)
		}
		c.CustomRules = normRules
	}

	return c
}

// NormalizeItemKey canonicalizes an item or BaseType name for case-insensitive Tier Override lookups.
func NormalizeItemKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func normalizeTier(t EconomyTier) EconomyTier {
	t.ID = strings.TrimSpace(t.ID)
	t.Name = strings.TrimSpace(t.Name)
	if t.Name == "" {
		t.Name = t.ID
	}
	if math.IsNaN(t.MinExalted) || math.IsInf(t.MinExalted, 0) || t.MinExalted < 0 {
		t.MinExalted = 0
	}
	if math.IsNaN(t.MinDivines) || math.IsInf(t.MinDivines, 0) || t.MinDivines < 0 {
		t.MinDivines = 0
	}
	if t.UseDivineThreshold && t.MinDivines == 0 {
		t.MinDivines = 1
	}

	t.FontSize = clampInt(t.FontSize, MinFontSize, MaxFontSize)
	t.TextColor = t.TextColor.Clamp()
	t.BorderColor = t.BorderColor.Clamp()
	t.BgColor = t.BgColor.Clamp()

	// Validate PoE2 beam & minimap tokens against the strict allowlist.
	t.BeamColor = canonicalColor(t.BeamColor)
	t.MinimapIcon.Size = clampInt(t.MinimapIcon.Size, MinMinimapSize, MaxMinimapSize)
	if c := canonicalColor(t.MinimapIcon.Color); c != "" {
		t.MinimapIcon.Color = c
	} else {
		t.MinimapIcon.Color = "White"
	}
	if s := canonicalShape(t.MinimapIcon.Shape); s != "" {
		t.MinimapIcon.Shape = s
	} else {
		t.MinimapIcon.Shape = "Circle"
	}

	t.AlertSound.ID = clampInt(t.AlertSound.ID, MinAlertID, MaxAlertID)
	t.AlertSound.Volume = clampInt(t.AlertSound.Volume, MinAlertVolume, MaxAlertVolume)
	t.AlertSound.CustomPath = sanitizeSingleLine(t.AlertSound.CustomPath)
	return t
}

func canonicalColor(raw string) string {
	return validFilterColors[strings.ToLower(strings.TrimSpace(raw))]
}

func canonicalShape(raw string) string {
	return validMinimapShapes[strings.ToLower(strings.TrimSpace(raw))]
}

var (
	singleLineSanitizer = strings.NewReplacer("\r", "", "\n", "", "\x00", "", "\"", "")
	filterTextCleaner   = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "")
)

func sanitizeSingleLine(s string) string {
	return singleLineSanitizer.Replace(strings.TrimSpace(s))
}

func cleanFilterText(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	return filterTextCleaner.Replace(s)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
