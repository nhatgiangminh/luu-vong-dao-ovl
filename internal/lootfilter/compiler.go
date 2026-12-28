package lootfilter

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const (
	// Chunk BaseType lists so generated lines stay compact and readable inside any PoE2 parser/editor.
	maxBaseTypesPerBlock = 40
)

// DefaultPoE2FilterDir resolves the active Path of Exile 2 filter directory
// (supporting Windows OneDrive Documents redirection via FOLDERID_Documents).
func DefaultPoE2FilterDir() (string, error) {
	docsDir, err := userDocumentsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(docsDir, "My Games", "Path of Exile 2"), nil
}

// DefaultOutputPath returns the canonical generated Dynamic Loot Filter path:
// <Documents>\My Games\Path of Exile 2\LuuVongDao_Dynamic.filter
func DefaultOutputPath() (string, error) {
	dir, err := DefaultPoE2FilterDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, OutputFileName), nil
}

// Compile generates a complete, syntactically valid PoE2 .filter file in strict top-to-bottom priority:
//  1. Generated header metadata
//  2. Enabled user Custom Rules (validated PoE2 blocks, verbatim top priority)
//  3. Economy Tiers (highest -> lowest, Show/Hide, Obsidian & Gold or user-customized styles)
//  4. Read-only Base Filter fallback content (appended untouched, BOM stripped)
func Compile(cfg Config, snap catalog.Snapshot, baseFilterContent string, now time.Time) (string, ClassificationResult, error) {
	cfg = cfg.Normalize()
	if now.IsZero() {
		now = time.Now().UTC()
	}

	// Validate all enabled Custom Rules upfront so one malformed block never produces a broken filter.
	for i, rule := range cfg.CustomRules {
		if !rule.Enabled {
			continue
		}
		block := strings.TrimSpace(cleanFilterText(rule.RawBlock))
		if block == "" {
			continue
		}
		if err := validateCustomRuleBlock(block); err != nil {
			label := rule.Name
			if label == "" {
				label = fmt.Sprintf("#%d", i+1)
			}
			return "", ClassificationResult{}, fmt.Errorf("invalid Custom Rule %q: %w", label, err)
		}
	}

	result := Classify(cfg, snap)

	var b strings.Builder

	// Section 0: Header metadata block.
	b.WriteString("# ============================================================================\n")
	b.WriteString("# Lưu Vong Đạo Overlay — Dynamic Loot Filter\n")
	league := strings.TrimSpace(snap.League)
	if league == "" {
		league = "Unknown"
	}
	source := strings.TrimSpace(snap.Source)
	if source == "" {
		source = "none"
	}
	b.WriteString(fmt.Sprintf("# League: %s | Price Catalog Source: %s\n", sanitizeComment(league), sanitizeComment(source)))
	if !snap.UpdatedAt.IsZero() {
		b.WriteString(fmt.Sprintf("# Catalog Updated: %s\n", snap.UpdatedAt.UTC().Format(time.RFC3339)))
	}
	b.WriteString(fmt.Sprintf("# Generated At: %s\n", now.UTC().Format(time.RFC3339)))
	b.WriteString("# Auto-generated file. Edit settings/overrides inside Lưu Vong Đạo Overlay.\n")
	b.WriteString("# ============================================================================\n\n")

	// Section 1: User Custom Rules (highest priority, emitted before all Economy Tiers).
	enabledCustom := 0
	for _, rule := range cfg.CustomRules {
		block := strings.TrimSpace(cleanFilterText(rule.RawBlock))
		if !rule.Enabled || block == "" {
			continue
		}
		if enabledCustom == 0 {
			b.WriteString("# ============================================================================\n")
			b.WriteString("# Section 1: User Custom Rules\n")
			b.WriteString("# ============================================================================\n\n")
		}
		enabledCustom++
		if rule.Name != "" {
			b.WriteString(fmt.Sprintf("# Custom Rule: %s\n", sanitizeComment(rule.Name)))
		}
		b.WriteString(block)
		b.WriteString("\n\n")
	}

	// Section 2: Economy Tiers (ordered highest -> lowest priority).
	b.WriteString("# ============================================================================\n")
	b.WriteString("# Section 2: Economy Tiers (Dynamic Price Catalog + Fixed-Pin Overrides)\n")
	b.WriteString("# ============================================================================\n\n")

	startRank := TierRank(cfg.LabelStartTier)
	for _, bucket := range result.Buckets {
		if len(bucket.StandardBases) == 0 && len(bucket.NormalBases) == 0 && len(bucket.UniqueBases) == 0 {
			continue
		}
		tier := bucket.Tier
		action := "Hide"
		if tier.Visible {
			action = "Show"
		}
		boxStyled := TierRank(tier.ID) >= startRank

		b.WriteString(fmt.Sprintf("# --- Economy Tier: %s (%s) ---\n", sanitizeComment(tier.Name), action))

		for _, chunk := range chunkStrings(bucket.StandardBases, maxBaseTypesPerBlock) {
			writeTierBlock(&b, tier, action, "Rarity != Unique", chunk, boxStyled)
		}
		// Emit non-Unique Precursor Tablets strictly under "Rarity Normal" so hiding cheap white
		// tablets never hides Magic or Rare rolled tablets (which fall through to the Base Filter).
		for _, chunk := range chunkStrings(bucket.NormalBases, maxBaseTypesPerBlock) {
			writeTierBlock(&b, tier, action, "Rarity Normal", chunk, boxStyled)
		}
		for _, chunk := range chunkStrings(bucket.UniqueBases, maxBaseTypesPerBlock) {
			writeTierBlock(&b, tier, action, "Rarity Unique", chunk, boxStyled)
		}
	}

	// Section 3: Read-only Base Filter fallback (UTF-8 BOM stripped so PoE2 parses cleanly;
	// optionally restyled in-memory by active Filter Theme without altering conditions or source files).
	baseClean := cleanFilterText(baseFilterContent)
	if strings.TrimSpace(baseClean) != "" {
		if cfg.ApplyThemeToBase {
			baseClean = RestyleBaseFilter(baseClean, cfg.ThemeID, cfg.LabelStartTier)
		}
		b.WriteString("# ============================================================================\n")
		b.WriteString("# Section 3: Base Filter (Read-Only Fallback)\n")
		b.WriteString("# ============================================================================\n\n")
		b.WriteString(baseClean)
		if !strings.HasSuffix(baseClean, "\n") {
			b.WriteString("\n")
		}
	}

	return b.String(), result, nil
}

// WriteAtomic validates outputPath (must be a named .filter file and never target OnlineFilters\)
// and writes content atomically via sibling temp file + rename so PoE2 never reads a half-written file.
func WriteAtomic(outputPath string, content string) error {
	cleanPath, err := ValidateOutputPath(outputPath)
	if err != nil {
		return err
	}
	return writeFileAtomic(cleanPath, ".lvd-filter-*.tmp", []byte(content))
}

// ValidateOutputPath enforces ADR 0005 write safety: output must be a named .filter file and
// must NEVER reside inside PoE2's read-only OnlineFilters directory (including relative paths,
// Windows trailing dot/space directory names, and symlinks/junctions).
func ValidateOutputPath(outputPath string) (string, error) {
	trimmed := strings.TrimSpace(outputPath)
	if trimmed == "" {
		return "", fmt.Errorf("output filter path is required")
	}

	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve absolute output path: %w", err)
	}
	base := filepath.Base(abs)
	if !strings.EqualFold(filepath.Ext(base), ".filter") || len(base) <= len(".filter") {
		return "", fmt.Errorf("output path %q must be a named .filter file", abs)
	}

	if hasOnlineFiltersSegment(abs) {
		return "", fmt.Errorf("refusing to write inside PoE2 read-only OnlineFilters directory: %q", abs)
	}

	// Resolve symlinks/junctions on the nearest existing ancestor directory and re-check the guard.
	if resolvedParent := resolveNearestExistingDir(filepath.Dir(abs)); resolvedParent != "" {
		if hasOnlineFiltersSegment(resolvedParent) {
			return "", fmt.Errorf("refusing to write through symlink/junction into OnlineFilters directory: %q", abs)
		}
	}

	return abs, nil
}

func hasOnlineFiltersSegment(p string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(p), "/") {
		// Windows strips trailing dots and spaces from path components.
		if strings.EqualFold(strings.TrimRight(seg, ". "), "OnlineFilters") {
			return true
		}
	}
	return false
}

func resolveNearestExistingDir(dir string) string {
	cur := filepath.Clean(dir)
	for {
		if _, err := os.Lstat(cur); err == nil {
			if realPath, err := resolveRealPath(cur); err == nil {
				return realPath
			}
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return ""
		}
		cur = parent
	}
}

// validateCustomRuleBlock verifies that the first non-empty, non-comment line starts with a valid
// exact-case PoE2 filter block keyword ("Show", "Hide", or "Minimal").
func validateCustomRuleBlock(block string) error {
	for _, rawLine := range strings.Split(block, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if hasPoEBlockKeyword(line, "Show") || hasPoEBlockKeyword(line, "Hide") || hasPoEBlockKeyword(line, "Minimal") {
			return nil
		}
		return fmt.Errorf("first directive must start with Show, Hide, or Minimal (got %q)", line)
	}
	return nil
}

func hasPoEBlockKeyword(line, keyword string) bool {
	if !strings.HasPrefix(line, keyword) {
		return false
	}
	if len(line) == len(keyword) {
		return true
	}
	next := line[len(keyword)]
	return next == ' ' || next == '\t' || next == '#'
}

func writeTierBlock(b *strings.Builder, tier EconomyTier, action, rarityCond string, bases []string, boxStyled bool) {
	b.WriteString(action)
	b.WriteByte('\n')
	b.WriteString("    ")
	b.WriteString(rarityCond)
	b.WriteByte('\n')
	b.WriteString("    BaseType ==")
	for _, base := range bases {
		b.WriteByte(' ')
		b.WriteString(quoteFilterString(base))
	}
	b.WriteByte('\n')

	// Always emit font size so hidden tiers remain cleanly scaled when the player holds Alt.
	b.WriteString(fmt.Sprintf("    SetFontSize %d\n", tier.FontSize))
	if boxStyled {
		b.WriteString(fmt.Sprintf("    SetTextColor %d %d %d %d\n", tier.TextColor.R, tier.TextColor.G, tier.TextColor.B, tier.TextColor.A))
		b.WriteString(fmt.Sprintf("    SetBorderColor %d %d %d %d\n", tier.BorderColor.R, tier.BorderColor.G, tier.BorderColor.B, tier.BorderColor.A))
		b.WriteString(fmt.Sprintf("    SetBackgroundColor %d %d %d %d\n", tier.BgColor.R, tier.BgColor.G, tier.BgColor.B, tier.BgColor.A))
	} else if tier.Visible {
		// Below Starting Tier: omit border & background for PoE2's native dark plate;
		// match text color to PlayEffect beam if present, otherwise let PoE2 render stock item-class text.
		if tc, ok := BeamTextColor(tier.BeamColor); ok {
			b.WriteString(fmt.Sprintf("    SetTextColor %d %d %d %d\n", tc.R, tc.G, tc.B, tc.A))
		}
	}

	// Only emit beams, minimap icons, and sounds on visible (Show) tiers — in PoE2, Hide still
	// plays alert sounds, beams, and minimap dots if those directives are present.
	if tier.Visible {
		if tier.BeamColor != "" {
			if tier.BeamTemp {
				b.WriteString(fmt.Sprintf("    PlayEffect %s Temp\n", tier.BeamColor))
			} else {
				b.WriteString(fmt.Sprintf("    PlayEffect %s\n", tier.BeamColor))
			}
		}
		if tier.MinimapIcon.Enabled {
			b.WriteString(fmt.Sprintf("    MinimapIcon %d %s %s\n", tier.MinimapIcon.Size, tier.MinimapIcon.Color, tier.MinimapIcon.Shape))
		}
		if tier.AlertSound.Enabled {
			if tier.AlertSound.CustomPath != "" {
				b.WriteString(fmt.Sprintf("    CustomAlertSound %s %d\n", quoteFilterString(tier.AlertSound.CustomPath), tier.AlertSound.Volume))
			} else {
				b.WriteString(fmt.Sprintf("    PlayAlertSound %d %d\n", tier.AlertSound.ID, tier.AlertSound.Volume))
			}
		}
	}
	b.WriteByte('\n')
}

func quoteFilterString(s string) string {
	// Strip quotes/newlines/nulls so item names can never break out of PoE2 double-quoted tokens.
	clean := sanitizeSingleLine(s)
	return `"` + clean + `"`
}

func sanitizeComment(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ", "\x00", "").Replace(strings.TrimSpace(s))
}

func chunkStrings(in []string, size int) [][]string {
	if len(in) == 0 || size <= 0 {
		return nil
	}
	chunks := make([][]string, 0, (len(in)+size-1)/size)
	for start := 0; start < len(in); start += size {
		end := start + size
		if end > len(in) {
			end = len(in)
		}
		chunks = append(chunks, in[start:end])
	}
	return chunks
}
