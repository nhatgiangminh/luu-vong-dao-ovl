package item

import (
	"strconv"
	"strings"
)

// Rarity reflects the Path of Exile 2 item rarity line in an Item Snapshot.
type Rarity string

const (
	RarityUnknown  Rarity = ""
	RarityNormal   Rarity = "Normal"
	RarityMagic    Rarity = "Magic"
	RarityRare     Rarity = "Rare"
	RarityUnique   Rarity = "Unique"
	RarityCurrency Rarity = "Currency"
	RarityGem      Rarity = "Gem"
)

// Category classifies a parsed Item Snapshot for routing between Quick Check and Gear Check.
type Category string

const (
	CategoryUnknown  Category = "Unknown"
	CategoryCurrency Category = "Currency"
	CategoryFragment Category = "Fragment"
	CategoryRune     Category = "Rune"
	CategorySoulCore Category = "Soul Core"
	CategoryEssence  Category = "Essence"
	CategoryCatalyst Category = "Catalyst"
	CategoryOmen     Category = "Omen"
	CategoryUncutGem Category = "Uncut Gem"
	CategoryUnique   Category = "Unique"
	CategoryGear     Category = "Gear"
)

// Snapshot is the normalized representation of a Path of Exile 2 English clipboard Item Snapshot.
type Snapshot struct {
	Raw          string
	ItemClass    string
	Rarity       Rarity
	Name         string
	BaseType     string
	Category     Category
	StackSize    int
	GemLevel     int
	ItemLevel    int
	Unidentified bool
	Corrupted    bool
}

// IsStandardized reports whether this item should route to Quick Check (local Price Catalog)
// instead of mod-based Gear Check. Unidentified drops are always standardized because they
// expose no explicit modifiers yet.
func (s Snapshot) IsStandardized() bool {
	if s.Unidentified {
		return true
	}
	switch s.Category {
	case CategoryCurrency, CategoryFragment, CategoryRune, CategorySoulCore,
		CategoryEssence, CategoryCatalyst, CategoryOmen, CategoryUncutGem, CategoryUnique:
		return true
	default:
		return false
	}
}

// Parse decodes raw Path of Exile 2 English clipboard text from either Ctrl+Alt+C
// (advanced mod descriptions) or Ctrl+C (standard copy) into a Snapshot.
func Parse(raw string) Snapshot {
	snap := Snapshot{
		Raw:       raw,
		Category:  CategoryUnknown,
		StackSize: 1,
	}

	// Normalize CRLF line endings and split the clipboard payload into PoE's "--------" sections.
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	sections := splitSections(normalized)
	if len(sections) == 0 {
		return snap
	}

	// Parse header section (Item Class, Rarity, Name, and optional BaseType).
	parseHeader(sections[0], &snap)

	// Scan remaining sections for stack size, gem/item level, Unidentified, and Corrupted markers.
	for _, sec := range sections[1:] {
		parseBodySection(sec, &snap)
	}

	// Determine high-level item category after all flags (especially Unidentified and Rarity) are known.
	snap.Category = classifyCategory(snap)
	return snap
}

func splitSections(text string) [][]string {
	var sections [][]string
	var cur []string
	for _, rawLine := range strings.Split(text, "\n") {
		line := strings.TrimSpace(rawLine)
		if line == "" {
			continue
		}
		if isSectionDivider(line) {
			if len(cur) > 0 {
				sections = append(sections, cur)
				cur = nil
			}
			continue
		}
		cur = append(cur, line)
	}
	if len(cur) > 0 {
		sections = append(sections, cur)
	}
	return sections
}

func isSectionDivider(line string) bool {
	return len(line) >= 4 && strings.Trim(line, "-") == ""
}

func parseHeader(lines []string, snap *Snapshot) {
	var titleLines []string
	for _, line := range lines {
		switch {
		case strings.HasPrefix(line, "Item Class:"):
			snap.ItemClass = strings.TrimSpace(strings.TrimPrefix(line, "Item Class:"))
		case strings.HasPrefix(line, "Rarity:"):
			snap.Rarity = parseRarity(strings.TrimSpace(strings.TrimPrefix(line, "Rarity:")))
		case strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}"):
			// Ignore Ctrl+Alt+C advanced metadata blocks in the header if present.
			continue
		default:
			titleLines = append(titleLines, line)
		}
	}

	if len(titleLines) == 0 {
		return
	}

	// Identified Unique and Rare items carry Name on line 1 and BaseType on line 2.
	if len(titleLines) >= 2 && (snap.Rarity == RarityUnique || snap.Rarity == RarityRare) {
		snap.Name = titleLines[0]
		snap.BaseType = titleLines[1]
		return
	}
	snap.Name = titleLines[0]
	snap.BaseType = titleLines[0]
}

func parseRarity(val string) Rarity {
	switch strings.ToLower(val) {
	case "normal":
		return RarityNormal
	case "magic":
		return RarityMagic
	case "rare":
		return RarityRare
	case "unique":
		return RarityUnique
	case "currency":
		return RarityCurrency
	case "gem":
		return RarityGem
	default:
		return RarityUnknown
	}
}

func parseBodySection(lines []string, snap *Snapshot) {
	for _, line := range lines {
		switch {
		case line == "Unidentified":
			snap.Unidentified = true
		case line == "Corrupted":
			snap.Corrupted = true
		case strings.HasPrefix(line, "Stack Size:"):
			if n := parseLeadingInt(strings.TrimPrefix(line, "Stack Size:")); n > 0 {
				snap.StackSize = n
			}
		case strings.HasPrefix(line, "Level:"):
			if n := parseLeadingInt(strings.TrimPrefix(line, "Level:")); n > 0 {
				snap.GemLevel = n
			}
		case strings.HasPrefix(line, "Item Level:"):
			if n := parseLeadingInt(strings.TrimPrefix(line, "Item Level:")); n > 0 {
				snap.ItemLevel = n
			}
		}
	}
}

// parseLeadingInt parses the first numeric token from strings like " 12/20", " 1,250/5,000", or " 19 (Max)".
func parseLeadingInt(raw string) int {
	trimmed := strings.TrimSpace(raw)
	var digits strings.Builder
	for _, r := range trimmed {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		} else if r == ',' {
			continue
		} else {
			break
		}
	}
	if digits.Len() == 0 {
		return 0
	}
	n, err := strconv.Atoi(digits.String())
	if err != nil {
		return 0
	}
	return n
}

func classifyCategory(snap Snapshot) Category {
	cls := strings.ToLower(snap.ItemClass)
	name := strings.ToLower(snap.Name)

	// Uncut Skill/Support/Spirit Gems can appear with Rarity: Currency or Rarity: Gem in PoE2.
	if strings.Contains(cls, "uncut") || strings.HasPrefix(name, "uncut ") {
		return CategoryUncutGem
	}

	// Unique rarity takes precedence over equipment item classes (Weapons, Armour, Jewellery, etc.).
	if snap.Rarity == RarityUnique {
		return CategoryUnique
	}

	// Socketable items (Runes and Soul Cores).
	if strings.Contains(name, "soul core") || strings.Contains(cls, "soul core") {
		return CategorySoulCore
	}
	if strings.Contains(name, "rune") || strings.Contains(cls, "rune") {
		return CategoryRune
	}

	// Omens, Essences, Catalysts, and Fragments often share the Stackable Currency rarity/class.
	if strings.Contains(cls, "omen") || strings.HasPrefix(name, "omen of ") {
		return CategoryOmen
	}
	if strings.Contains(name, "essence of ") || strings.HasPrefix(name, "greater essence") || strings.HasPrefix(name, "lesser essence") || strings.HasPrefix(name, "perfect essence") {
		return CategoryEssence
	}
	if strings.Contains(name, "catalyst") {
		return CategoryCatalyst
	}
	if strings.Contains(cls, "fragment") || strings.Contains(cls, "pinnacle key") ||
		strings.Contains(cls, "breachstone") || strings.Contains(cls, "logbook") ||
		strings.Contains(cls, "inscribed ultimatum") || strings.Contains(name, "splinter") ||
		strings.Contains(name, "simulacrum") || strings.Contains(name, "crisis fragment") {
		return CategoryFragment
	}

	if snap.Rarity == RarityCurrency || strings.Contains(cls, "currency") {
		return CategoryCurrency
	}

	// Identified or unidentified equipment / waystones / tablets / jewels / charms / flasks.
	if snap.Rarity == RarityRare || snap.Rarity == RarityMagic || snap.Rarity == RarityNormal {
		return CategoryGear
	}
	return CategoryUnknown
}
