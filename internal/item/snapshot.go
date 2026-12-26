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
	CategoryUnknown    Category = "Unknown"
	CategoryCurrency   Category = "Currency"
	CategoryFragment   Category = "Fragment"
	CategoryRune       Category = "Rune"
	CategorySoulCore   Category = "Soul Core"
	CategoryEssence    Category = "Essence"
	CategoryCatalyst   Category = "Catalyst"
	CategoryOmen       Category = "Omen"
	CategoryIdol       Category = "Idol"
	CategoryTablet   Category = "Precursor Tablet"
	CategoryUncutGem Category = "Uncut Gem"
	CategoryGem      Category = "Gem"
	CategoryUnique   Category = "Unique"
	CategoryGear       Category = "Gear"
)

// GearGroup identifies the PoE2 gear family for Gear Check Panel display and stat normalization.
type GearGroup string

const (
	GearGroupNone            GearGroup = ""
	GearGroupWeapon          GearGroup = "Weapon"
	GearGroupArmour          GearGroup = "Armour"
	GearGroupJewellery       GearGroup = "Jewellery"
	GearGroupCharm           GearGroup = "Charm"
	GearGroupFlask           GearGroup = "Flask"
	GearGroupJewel           GearGroup = "Jewel"
	GearGroupWaystone        GearGroup = "Waystone"
	GearGroupPrecursorTablet GearGroup = "Precursor Tablet"
)

// Snapshot is the normalized representation of a Path of Exile 2 English clipboard Item Snapshot.
type Snapshot struct {
	Raw             string
	ItemClass       string
	Rarity          Rarity
	Name            string
	BaseType        string
	Category        Category
	GearGroup       GearGroup
	StackSize       int
	GemLevel        int
	ItemLevel       int
	Quality         int
	Sockets         int
	Unidentified    bool
	Corrupted       bool
	NativeMods      []Modifier
	SocketedMods    []Modifier
	NormalizedStats NormalizedStats
}

// IsGearCheckable reports whether this item is identified Rare or Magic gear that should
// route automatically to the interactive Gear Check Panel.
func (s Snapshot) IsGearCheckable() bool {
	if s.Unidentified || s.Category != CategoryGear {
		return false
	}
	return s.Rarity == RarityRare || s.Rarity == RarityMagic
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
		CategoryEssence, CategoryCatalyst, CategoryOmen, CategoryIdol,
		CategoryTablet, CategoryUncutGem, CategoryGem, CategoryUnique:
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

	// Step 1: Normalize CRLF line endings and split the clipboard payload into PoE's "--------" sections.
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")
	sections := splitSections(normalized)
	if len(sections) == 0 {
		return snap
	}

	// Step 2: Parse header section (Item Class, Rarity, Name, and optional BaseType).
	parseHeader(sections[0], &snap)

	// Step 3: Scan remaining sections for stack/gem/item metadata, raw weapon/armour stats, and modifiers.
	var rawStats rawGearProperties
	for _, sec := range sections[1:] {
		parseBodySection(sec, &snap, &rawStats)
	}

	// Step 4: Classify high-level item category and gear group once all metadata flags are known.
	snap.Category = classifyCategory(snap)
	if snap.Category == CategoryGear {
		snap.GearGroup = ClassifyGearGroup(snap.ItemClass, snap.BaseType)
		// Parse modifiers and compute 20% Quality Normalized Gear Stats (excluding Socketed Mods).
		if snap.IsGearCheckable() {
			snap.NativeMods, snap.SocketedMods = parseModifiers(sections[1:])
			snap.NormalizedStats = computeNormalizedStats(rawStats, snap)
		}
	}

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

func parseBodySection(lines []string, snap *Snapshot, rawStats *rawGearProperties) {
	// Skip Requirements sections so character "Level: N" requirements never overwrite GemLevel.
	if len(lines) > 0 && lines[0] == "Requirements:" {
		return
	}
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
		case strings.HasPrefix(line, "Quality:"):
			if n := parseLeadingInt(strings.TrimPrefix(line, "Quality:")); n > 0 {
				snap.Quality = n
			}
		case strings.HasPrefix(line, "Sockets:"):
			snap.Sockets = countSockets(strings.TrimPrefix(line, "Sockets:"))
		default:
			parseRawStatLine(line, rawStats)
		}
	}
}

// parseLeadingInt parses the first integer token from strings like " +14% (augmented)", " 1,250/5,000", or " 19".
func parseLeadingInt(raw string) int {
	trimmed := strings.TrimSpace(raw)
	trimmed = strings.TrimPrefix(trimmed, "+")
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

func countSockets(raw string) int {
	count := 0
	for _, r := range raw {
		if (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z') {
			count++
		}
	}
	return count
}

func classifyCategory(snap Snapshot) Category {
	cls := strings.ToLower(snap.ItemClass)
	name := strings.ToLower(snap.Name)

	// Step 1: Uncut Gems, Support/Lineage Gems, and Uniques take precedence over equipment item classes.
	if strings.Contains(cls, "uncut") || strings.HasPrefix(name, "uncut ") {
		return CategoryUncutGem
	}
	if snap.Rarity == RarityGem || strings.Contains(cls, "support gem") {
		return CategoryGem
	}
	if snap.Rarity == RarityUnique {
		return CategoryUnique
	}

	// Step 2: Explicit non-equipment Item Classes (fragments, omens, socketables, idols) win even on
	// Rare/Magic items such as Expedition Logbooks or Inscribed Ultimatums.
	if strings.Contains(cls, "fragment") || strings.Contains(cls, "pinnacle key") ||
		strings.Contains(cls, "breachstone") || strings.Contains(cls, "logbook") ||
		strings.Contains(cls, "inscribed ultimatum") {
		return CategoryFragment
	}
	if strings.Contains(cls, "omen") {
		return CategoryOmen
	}
	if strings.Contains(cls, "idol") {
		return CategoryIdol
	}
	// Match exact class names so equipment classes like "Rune Daggers" fall through to Gear.
	if cls == "soul core" || cls == "soul cores" {
		return CategorySoulCore
	}
	if cls == "rune" || cls == "runes" {
		return CategoryRune
	}

	// Step 3: Rare/Magic gear (including Magic/Rare Precursor Tablets with rolled modifiers) must route
	// to Gear Check before currency/socketable name checks. Normal (white) Precursor Tablets and Normal
	// standardized drops (fragments, idols) route to Quick Check instead of Gear.
	if snap.Rarity == RarityRare || snap.Rarity == RarityMagic {
		return CategoryGear
	}
	if snap.Rarity == RarityNormal && !strings.Contains(cls, "currency") && !strings.Contains(cls, "socketable") && !strings.Contains(cls, "augment") {
		if strings.Contains(cls, "tablet") || strings.HasSuffix(name, " tablet") {
			return CategoryTablet
		}
		if strings.HasSuffix(name, " idol") {
			return CategoryIdol
		}
		// Normal-rarity fragments without a fragment Item Class still match known fragment names.
		if strings.Contains(name, "splinter") || strings.Contains(name, "simulacrum") || strings.Contains(name, "crisis fragment") {
			return CategoryFragment
		}
		return CategoryGear
	}

	// Step 4: Sub-classify currency, socketable, and augment drops by item name (covering Delirium,
	// Expedition, Abyss, Verisium, Forgemarks, Idols, Essences, Catalysts, Runes, Soul Cores, Omens).
	if strings.Contains(name, "soul core") {
		return CategorySoulCore
	}
	if strings.Contains(name, "rune") {
		return CategoryRune
	}
	if strings.HasPrefix(name, "omen of ") {
		return CategoryOmen
	}
	if strings.Contains(name, "essence of ") || strings.HasPrefix(name, "greater essence") ||
		strings.HasPrefix(name, "lesser essence") || strings.HasPrefix(name, "perfect essence") {
		return CategoryEssence
	}
	if strings.Contains(name, "catalyst") {
		return CategoryCatalyst
	}
	if strings.HasSuffix(name, " idol") {
		return CategoryIdol
	}
	if strings.Contains(name, "splinter") || strings.Contains(name, "simulacrum") || strings.Contains(name, "crisis fragment") {
		return CategoryFragment
	}

	if snap.Rarity == RarityCurrency || strings.Contains(cls, "currency") || strings.Contains(cls, "socketable") || strings.Contains(cls, "augment") {
		return CategoryCurrency
	}
	return CategoryUnknown
}

// ClassifyGearGroup maps PoE2 Item Class (and BaseType fallback) to one of the 8 supported gear families.
func ClassifyGearGroup(itemClass, baseType string) GearGroup {
	cls := strings.ToLower(strings.TrimSpace(itemClass))
	base := strings.ToLower(strings.TrimSpace(baseType))

	switch {
	case strings.Contains(cls, "waystone") || cls == "maps" || strings.Contains(base, "waystone"):
		return GearGroupWaystone
	case strings.Contains(cls, "tablet") || strings.Contains(base, "precursor tablet"):
		return GearGroupPrecursorTablet
	case strings.Contains(cls, "charm") || strings.Contains(base, "charm"):
		return GearGroupCharm
	case strings.Contains(cls, "flask") || strings.Contains(base, "flask"):
		return GearGroupFlask
	case strings.Contains(cls, "jewel") || strings.Contains(base, "jewel"):
		return GearGroupJewel
	case strings.Contains(cls, "ring") || strings.Contains(cls, "amulet") || strings.Contains(cls, "belt"):
		return GearGroupJewellery
	case strings.Contains(cls, "armour") || strings.Contains(cls, "helmet") ||
		strings.Contains(cls, "glove") || strings.Contains(cls, "boot") ||
		strings.Contains(cls, "shield") || strings.Contains(cls, "buckler") ||
		strings.Contains(cls, "focus") || strings.Contains(cls, "foci"):
		return GearGroupArmour
	case strings.Contains(cls, "sword") || strings.Contains(cls, "axe") ||
		strings.Contains(cls, "mace") || strings.Contains(cls, "bow") ||
		strings.Contains(cls, "crossbow") || strings.Contains(cls, "quartersta") ||
		strings.Contains(cls, "staff") || strings.Contains(cls, "staves") ||
		strings.Contains(cls, "wand") || strings.Contains(cls, "sceptre") ||
		strings.Contains(cls, "dagger") || strings.Contains(cls, "claw") ||
		strings.Contains(cls, "spear") || strings.Contains(cls, "flail") ||
		strings.Contains(cls, "quiver"):
		return GearGroupWeapon
	default:
		return GearGroupNone
	}
}
