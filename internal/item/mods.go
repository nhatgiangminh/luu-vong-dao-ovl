package item

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
)

// ModKind classifies the source slot of a modifier line on gear.
type ModKind string

const (
	ModExplicit   ModKind = "explicit"
	ModImplicit   ModKind = "implicit"
	ModEnchant    ModKind = "enchant"
	ModFractured  ModKind = "fractured"
	ModDesecrated ModKind = "desecrated"
	ModSocketed   ModKind = "socketed"
)

// AffixType indicates whether an explicit/fractured modifier is a Prefix or Suffix.
type AffixType string

const (
	AffixUnknown AffixType = ""
	AffixPrefix  AffixType = "Prefix"
	AffixSuffix  AffixType = "Suffix"
)

// Modifier represents a single parsed stat line (splitting hybrid affixes into one entry per line).
type Modifier struct {
	ID        string    `json:"id"`
	Kind      ModKind   `json:"kind"`
	Affix     AffixType `json:"affix,omitempty"`
	AffixName string    `json:"affixName,omitempty"`
	Tier      int       `json:"tier,omitempty"`
	IsHybrid  bool      `json:"isHybrid,omitempty"`
	Text      string    `json:"text"`
	Value     *float64  `json:"value,omitempty"`
	IsFloat   bool      `json:"isFloat,omitempty"`
}

var (
	// Matches Ctrl+Alt+C advanced headers such as:
	// { Prefix Modifier "Flaring" (Tier: 1) — Damage, Physical }
	// { Suffix Modifier "of the Tempest" (Tier: 2) }
	// { Implicit Modifier } / { Fractured Prefix Modifier "Vigorous" (Tier: 1) } / { Rune Modifier }
	advHeaderRe = regexp.MustCompile(`^\{\s*(.+?)\s*\}$`)
	advNameRe   = regexp.MustCompile(`"([^"]+)"`)
	advTierRe   = regexp.MustCompile(`\(Tier:\s*(\d+)\)`)

	// Strips Ctrl+Alt+C roll-range annotations like "+98(80-100)" or "24 (20-28)" -> "+98" / "24".
	rollRangeRe = regexp.MustCompile(`([+-]?\d+(?:\.\d+)?)\s*\([+-]?\d+(?:\.\d+)?-[+-]?\d+(?:\.\d+)?\)`)

	// Extracts numbers from cleaned mod text for numeric roll valuation.
	numberTokenRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)
)

// parseModifiers extracts native (explicit, implicit, enchant, fractured) and socketed
// (rune / soul core) modifiers from all body sections of an Item Snapshot.
// Supports both Ctrl+Alt+C (with "{ ... }" advanced metadata headers) and plain Ctrl+C text.
func parseModifiers(sections [][]string) (native []Modifier, socketed []Modifier) {
	idSeq := 0
	nextID := func() string {
		idSeq++
		return fmt.Sprintf("mod-%d", idSeq)
	}

	for _, sec := range sections {
		if isNonModifierSection(sec) {
			continue
		}

		// Step 1: Group lines inside this section under their Ctrl+Alt+C header (if present),
		// or treat each plain line as a standalone Ctrl+C modifier fallback.
		var (
			curHeader     *advancedHeader
			curGroupLines []string
		)
		flushGroup := func() {
			if len(curGroupLines) == 0 {
				return
			}
			isHybrid := curHeader != nil && len(curGroupLines) > 1
			for _, rawLine := range curGroupLines {
				mod, ok := buildModifier(nextID(), rawLine, curHeader, isHybrid)
				if !ok {
					continue
				}
				if mod.Kind == ModSocketed {
					socketed = append(socketed, mod)
				} else {
					native = append(native, mod)
				}
			}
			curGroupLines = nil
		}

		for _, line := range sec {
			if hdr, ok := parseAdvancedHeader(line); ok {
				flushGroup()
				curHeader = &hdr
				continue
			}
			// Skip inline reminder text lines inside Ctrl+Alt+C blocks (e.g., "(unmet)" or parenthetical help).
			if isReminderLine(line) {
				continue
			}
			if curHeader != nil {
				curGroupLines = append(curGroupLines, line)
				continue
			}
			// Plain Ctrl+C fallback (no advanced header preceding this line).
			mod, ok := buildModifier(nextID(), line, nil, false)
			if !ok {
				continue
			}
			if mod.Kind == ModSocketed {
				socketed = append(socketed, mod)
			} else {
				native = append(native, mod)
			}
		}
		flushGroup()
	}

	return native, socketed
}

type advancedHeader struct {
	kind      ModKind
	affix     AffixType
	affixName string
	tier      int
}

func parseAdvancedHeader(line string) (advancedHeader, bool) {
	m := advHeaderRe.FindStringSubmatch(line)
	if len(m) != 2 {
		return advancedHeader{}, false
	}
	body := m[1]
	lower := strings.ToLower(body)

	hdr := advancedHeader{kind: ModExplicit}
	switch {
	case strings.Contains(lower, "rune") || strings.Contains(lower, "soul core"):
		hdr.kind = ModSocketed
	case strings.Contains(lower, "fractured"):
		hdr.kind = ModFractured
	case strings.Contains(lower, "desecrated"):
		hdr.kind = ModDesecrated
	case strings.Contains(lower, "enchant"):
		hdr.kind = ModEnchant
	case strings.Contains(lower, "implicit"):
		hdr.kind = ModImplicit
	}

	if strings.Contains(lower, "prefix") {
		hdr.affix = AffixPrefix
	} else if strings.Contains(lower, "suffix") {
		hdr.affix = AffixSuffix
	}

	if nm := advNameRe.FindStringSubmatch(body); len(nm) == 2 {
		hdr.affixName = nm[1]
	}
	if tm := advTierRe.FindStringSubmatch(body); len(tm) == 2 {
		if n, err := strconv.Atoi(tm[1]); err == nil {
			hdr.tier = n
		}
	}
	return hdr, true
}

func buildModifier(id, rawLine string, hdr *advancedHeader, isHybrid bool) (Modifier, bool) {
	line := strings.TrimSpace(rawLine)
	if line == "" || isMetadataLine(line) {
		return Modifier{}, false
	}

	kind := ModExplicit
	if hdr != nil {
		kind = hdr.kind
	}

	// Trailing PoE2 tags like "(rune)", "(implicit)", "(enchant)", "(fractured)" override kind
	// and are stripped from display/matching text.
	line, tagKind := stripTrailingModTag(line)
	if tagKind != "" {
		kind = tagKind
	}

	// Strip Ctrl+Alt+C inline roll ranges so "+98(80-100) to Maximum Life" becomes "+98 to Maximum Life".
	cleanText := strings.TrimSpace(rollRangeRe.ReplaceAllString(line, "$1"))
	if cleanText == "" {
		return Modifier{}, false
	}

	val, isFloat := extractModNumericValue(cleanText)

	mod := Modifier{
		ID:       id,
		Kind:     kind,
		IsHybrid: isHybrid,
		Text:     cleanText,
		Value:    val,
		IsFloat:  isFloat,
	}
	if hdr != nil {
		mod.Affix = hdr.affix
		mod.AffixName = hdr.affixName
		mod.Tier = hdr.tier
	}
	return mod, true
}

func stripTrailingModTag(line string) (string, ModKind) {
	lower := strings.ToLower(line)
	tags := []struct {
		suffix string
		kind   ModKind
	}{
		{"(rune)", ModSocketed},
		{"(soul core)", ModSocketed},
		{"(implicit)", ModImplicit},
		{"(enchant)", ModEnchant},
		{"(fractured)", ModFractured},
		{"(desecrated)", ModDesecrated},
	}
	for _, t := range tags {
		if strings.HasSuffix(lower, t.suffix) {
			return strings.TrimSpace(line[:len(line)-len(t.suffix)]), t.kind
		}
	}
	return line, ""
}

// extractModNumericValue reads the rolled numeric value from a cleaned modifier line.
// For two-number damage ranges ("Adds 24 to 42 Physical Damage"), returns the midpoint (33).
func extractModNumericValue(text string) (*float64, bool) {
	matches := numberTokenRe.FindAllString(text, -1)
	if len(matches) == 0 {
		return nil, false
	}

	isFloat := false
	nums := make([]float64, 0, len(matches))
	for _, tok := range matches {
		if strings.Contains(tok, ".") {
			isFloat = true
		}
		v, err := strconv.ParseFloat(tok, 64)
		if err != nil {
			continue
		}
		nums = append(nums, v)
	}
	if len(nums) == 0 {
		return nil, false
	}

	// Average two-number "X to Y" damage ranges; otherwise take the first numeric stat roll.
	val := nums[0]
	if len(nums) == 2 && strings.Contains(strings.ToLower(text), " to ") && strings.Contains(strings.ToLower(text), "adds ") {
		val = (nums[0] + nums[1]) / 2.0
		if math.Trunc(val) != val {
			isFloat = true
		}
	}
	return &val, isFloat
}

// ApplyTolerance computes effective min and optional max search bounds from a modifier's rolled value.
// Mode "min" relaxes only the lower bound (leaving max nil); mode "symmetric" sets both min and max.
func ApplyTolerance(value float64, isFloat bool, tolerancePct float64, mode string) (minVal *float64, maxVal *float64) {
	if tolerancePct < 0 {
		tolerancePct = 0
	}
	delta := math.Abs(value) * (tolerancePct / 100.0)

	rawMin := value - delta
	roundedMin := roundBound(rawMin, isFloat, false)
	minVal = &roundedMin

	if strings.EqualFold(strings.TrimSpace(mode), "symmetric") {
		rawMax := value + delta
		roundedMax := roundBound(rawMax, isFloat, true)
		maxVal = &roundedMax
	}
	return minVal, maxVal
}

func roundBound(v float64, isFloat bool, isUpper bool) float64 {
	if isFloat {
		return math.Round(v*100) / 100
	}
	// Avoid floating-point artifacts like 38.00000000000001 -> 39 or 37.99999999999999 -> 37.
	if math.Abs(v-math.Round(v)) < 1e-9 {
		return math.Round(v)
	}
	if isUpper {
		return math.Ceil(v)
	}
	return math.Floor(v)
}

// isNonModifierSection identifies PoE2 clipboard blocks that contain item metadata,
// base properties, requirements, sockets, or usage instructions rather than item modifiers.
func isNonModifierSection(lines []string) bool {
	if len(lines) == 0 {
		return true
	}
	first := lines[0]

	// Any section containing a Ctrl+Alt+C "{ ... }" header is guaranteed to be a modifier section.
	for _, l := range lines {
		if advHeaderRe.MatchString(l) {
			return false
		}
	}

	// Sections starting with explicit metadata/property headers or flags.
	if first == "Requirements:" || first == "Corrupted" || first == "Unidentified" || first == "Mirrored" {
		return true
	}
	if strings.HasPrefix(first, "Item Level:") || strings.HasPrefix(first, "Sockets:") ||
		strings.HasPrefix(first, "Note:") || strings.HasPrefix(first, "Place into ") ||
		strings.HasPrefix(first, "Right click ") || strings.HasPrefix(first, "Can be used in ") ||
		strings.HasPrefix(first, "Travel to ") || strings.HasPrefix(first, "Recovers ") ||
		strings.HasPrefix(first, "Consumes ") || strings.HasPrefix(first, "Used when ") ||
		strings.HasPrefix(first, "Used automatically ") || strings.HasPrefix(first, "Radius:") ||
		strings.HasPrefix(first, "Lasts ") || strings.HasPrefix(first, "Waystone Tier:") ||
		strings.HasPrefix(first, "Area Level:") || strings.HasPrefix(first, "Monster Level:") ||
		strings.HasPrefix(first, "Limited to:") {
		return true
	}

	// Property sections consist entirely of "Key: Value" lines (Quality, Physical Damage, Armour, etc.).
	allMeta := true
	for _, l := range lines {
		if !isMetadataLine(l) {
			allMeta = false
			break
		}
	}
	return allMeta
}

func isMetadataLine(line string) bool {
	prefixes := []string{
		"Quality:", "Quality (", "Physical Damage:", "Elemental Damage:",
		"Fire Damage:", "Cold Damage:", "Lightning Damage:", "Chaos Damage:",
		"Critical Hit Chance:", "Attacks per Second:", "Reload Time:", "Weapon Range:",
		"Grants Skill:", "Armour:", "Evasion Rating:", "Energy Shield:", "Block chance:",
		"Spirit:", "Item Level:", "Sockets:", "Requirements:", "Requires:", "Level:",
		"Str:", "Dex:", "Int:", "Strength:", "Dexterity:", "Intelligence:",
		"Waystone Tier:", "Waystone Drop Chance:", "Monster Pack Size:",
		"Magic Monsters:", "Rare Monsters:", "Item Rarity:", "Item Quantity:",
		"Remaining Uses:", "Charm Slots:", "Charges:", "Currently has ",
		"Recovers ", "Consumes ", "Used when ", "Used automatically ", "Lasts ",
		"Radius:", "Note:",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(line, p) {
			return true
		}
	}
	return line == "Corrupted" || line == "Unidentified" || line == "Mirrored" || line == "Two Handed"
}

func isReminderLine(line string) bool {
	return strings.HasPrefix(line, "(") && strings.HasSuffix(line, ")")
}
