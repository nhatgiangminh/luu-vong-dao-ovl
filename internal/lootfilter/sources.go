package lootfilter

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const (
	// MaxBaseFilterBytes caps read-only base filter files at 10 MiB to protect RAM
	// against oversized or corrupted files.
	MaxBaseFilterBytes = 10 << 20
)

// DiscoveredFilter describes a read-only .filter file found in PoE2's local folder
// or PoE2's cached OnlineFilters\ directory (GGG server-followed filters).
type DiscoveredFilter struct {
	Name      string    `json:"name"`
	Path      string    `json:"path"`
	Online    bool      `json:"online"`
	SizeBytes int64     `json:"sizeBytes"`
	ModTime   time.Time `json:"modTime"`
}

// DiscoverBaseFilters scans PoE2's read-only OnlineFilters\ cache and local root *.filter
// files (strictly excluding our own generated LuuVongDao_Dynamic.filter output file and
// any symlink/alias resolving to it). Missing directories return an empty slice cleanly.
func DiscoverBaseFilters(poe2Dir string) ([]DiscoveredFilter, error) {
	poe2Dir = strings.TrimSpace(poe2Dir)
	if poe2Dir == "" {
		return nil, fmt.Errorf("PoE2 filter directory is required")
	}

	var found []DiscoveredFilter

	// Step 1: Scan PoE2's read-only OnlineFilters\ directory (GGG server-followed filters).
	onlineDir := filepath.Join(poe2Dir, "OnlineFilters")
	onlineEntries, err := scanFilterDir(onlineDir, true)
	if err != nil {
		return nil, err
	}
	found = append(found, onlineEntries...)

	// Step 2: Scan local *.filter files in the PoE2 root directory, excluding our own output file.
	localEntries, err := scanFilterDir(poe2Dir, false)
	if err != nil {
		return nil, err
	}
	found = append(found, localEntries...)

	// Step 3: Sort deterministically — Online / Followed filters first, then alphabetical by Name.
	sort.Slice(found, func(i, j int) bool {
		if found[i].Online != found[j].Online {
			return found[i].Online
		}
		li, lj := strings.ToLower(found[i].Name), strings.ToLower(found[j].Name)
		if li != lj {
			return li < lj
		}
		return found[i].Path < found[j].Path
	})
	return found, nil
}

func scanFilterDir(dir string, online bool) ([]DiscoveredFilter, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, fmt.Errorf("read filter directory %q: %w", dir, err)
	}

	out := make([]DiscoveredFilter, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !isNamedFilterFile(name) || strings.EqualFold(name, OutputFileName) {
			continue
		}

		fullPath := filepath.Join(dir, name)
		info, err := os.Stat(fullPath)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		// Reject symlinks/8.3 aliases resolving to LuuVongDao_Dynamic.filter so discovery never lists our own output.
		if realPath, err := resolveRealPath(fullPath); err == nil {
			if strings.EqualFold(filepath.Base(realPath), OutputFileName) {
				continue
			}
		}

		out = append(out, DiscoveredFilter{
			Name:      name,
			Path:      fullPath,
			Online:    online,
			SizeBytes: info.Size(),
			ModTime:   info.ModTime().UTC(),
		})
	}
	return out, nil
}

// ReadBaseFilterFile reads a read-only local .filter file (including OnlineFilters\ cache files)
// with strict extension, regular-file (blocking directories and Windows device names like CON.filter),
// symlink/8.3 self-recursion, and 10 MiB size-cap validation.
func ReadBaseFilterFile(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", fmt.Errorf("base filter path is required")
	}

	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve base filter path: %w", err)
	}
	base := filepath.Base(abs)
	if !isNamedFilterFile(base) {
		return "", fmt.Errorf("base filter %q must be a named .filter file", abs)
	}
	if strings.EqualFold(base, OutputFileName) {
		return "", fmt.Errorf("cannot use generated output %q as its own base filter", OutputFileName)
	}
	if realPath, err := resolveRealPath(abs); err == nil {
		if strings.EqualFold(filepath.Base(realPath), OutputFileName) {
			return "", fmt.Errorf("cannot use alias %q pointing to generated output %q as base filter", abs, OutputFileName)
		}
	}

	// Stat before opening so special non-regular files/devices are rejected before any read blocks.
	statInfo, err := os.Stat(abs)
	if err != nil {
		return "", fmt.Errorf("stat base filter %q: %w", abs, err)
	}
	if !statInfo.Mode().IsRegular() {
		return "", fmt.Errorf("base filter path %q is not a regular file", abs)
	}

	f, err := os.Open(abs)
	if err != nil {
		return "", fmt.Errorf("open base filter %q: %w", abs, err)
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("stat open base filter %q: %w", abs, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("base filter path %q is not a regular file", abs)
	}

	// Enforce the 10 MiB ceiling during read (not just Stat) so growing files cannot exceed memory bounds.
	data, err := io.ReadAll(io.LimitReader(f, MaxBaseFilterBytes+1))
	if err != nil {
		return "", fmt.Errorf("read base filter %q: %w", abs, err)
	}
	if len(data) > MaxBaseFilterBytes {
		return "", fmt.Errorf("base filter %q exceeds maximum allowed size (%d bytes)", abs, MaxBaseFilterBytes)
	}
	return string(data), nil
}

func isNamedFilterFile(base string) bool {
	return strings.EqualFold(filepath.Ext(base), ".filter") && len(base) > len(".filter")
}

// MinimalPoE2BaseFilter returns a clean, syntactically valid PoE2 0.2+ fallback filter covering
// Gold, Waystones, Tablets, Skill/Support/Uncut Gems, Uniques, Currency/Augments/Fragments/Omens,
// and Rare/Magic gear so Dynamic Loot Filter loads cleanly in Path of Exile 2 with zero external files.
func MinimalPoE2BaseFilter() string {
	return `# Built-in Minimal PoE2 Base Filter (Lưu Vong Đạo Overlay)

Show # $type->gold $tier->stack3
    BaseType == "Gold"
    StackSize >= 500
    SetFontSize 34
    SetTextColor 245 208 118 255
    SetBorderColor 180 140 60 220
    SetBackgroundColor 18 16 12 220

Show # $type->gold $tier->stack1
    BaseType == "Gold"
    SetFontSize 28
    SetTextColor 220 190 120 235
    SetBackgroundColor 14 14 16 190

Show # $type->waystones $tier->high
    Class == "Waystones"
    WaystoneTier >= 11
    SetFontSize 40
    SetTextColor 94 242 200 255
    SetBorderColor 45 212 191 255
    SetBackgroundColor 7 28 26 240
    PlayEffect Cyan
    MinimapIcon 1 Cyan Square

Show # $type->waystones $tier->regular
    Class == "Waystones"
    SetFontSize 35
    SetTextColor 226 232 240 255
    SetBorderColor 148 163 184 220
    SetBackgroundColor 18 20 26 225
    MinimapIcon 2 White Square

Show # $type->fragments->generic
    Class == "Tablet"
    SetFontSize 38
    SetTextColor 125 211 252 255
    SetBorderColor 56 189 248 255
    SetBackgroundColor 12 20 38 240
    PlayEffect Blue
    MinimapIcon 1 Blue Hexagon

Show # $type->gems->uncut
    BaseType "Uncut Skill Gem" "Uncut Spirit Gem" "Uncut Support Gem"
    SetFontSize 36
    SetTextColor 103 232 249 255
    SetBorderColor 34 211 238 220
    SetBackgroundColor 10 24 30 235
    MinimapIcon 2 Cyan Triangle

Show # $type->gems
    Class == "Skill Gems" "Support Gems"
    SetFontSize 36
    SetTextColor 103 232 249 255
    SetBorderColor 34 211 238 220
    SetBackgroundColor 10 24 30 235
    MinimapIcon 2 Cyan Triangle

Show # $type->uniques $tier->t2
    Rarity Unique
    SetFontSize 38
    SetTextColor 251 146 60 255
    SetBorderColor 234 88 12 240
    SetBackgroundColor 28 14 8 240
    PlayEffect Orange
    MinimapIcon 1 Orange Star

Show # $type->currency
    Class "Stackable Currency" "Augment" "Map Fragments" "Pinnacle Keys" "Omen"
    SetFontSize 33
    SetTextColor 226 232 240 255
    SetBorderColor 180 154 114 215
    SetBackgroundColor 18 20 26 225

Show # $type->ut->rare
    Rarity Rare
    SetFontSize 32
    SetTextColor 253 224 71 255
    SetBorderColor 161 98 7 200
    SetBackgroundColor 18 18 22 215

Show # $type->ut->magic
    Rarity Magic
    SetFontSize 28
    SetTextColor 147 197 253 235
    SetBackgroundColor 14 16 22 185

Show
    SetFontSize 26
`
}
