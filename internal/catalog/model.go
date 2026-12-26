package catalog

import (
	"strings"
	"time"
)

// Canonical user-facing category group identifiers shared across Price Catalog and Dynamic Loot Filter.
const (
	GroupCurrency            = "Currency"
	GroupFragmentsAndBreach  = "Fragments & Breach"
	GroupEssences            = "Essences"
	GroupRunes               = "Runes"
	GroupSoulCores           = "Soul Cores"
	GroupRitual              = "Ritual"
	GroupDelirium            = "Delirium"
	GroupExpedition          = "Expedition"
	GroupIdols               = "Idols"
	GroupAbyss               = "Abyss"
	GroupLineageGems         = "Lineage Gems"
	GroupVerisiumForgemarks  = "Verisium & Forgemarks"
	GroupNormalTablets       = "Tablets (Normal)"
	GroupUniques             = "Uniques"
	GroupUncutGems           = "Uncut Gems"
)

// AllFilterCategoryGroups defines the canonical display order of the 14 Dynamic Loot Filter groups.
var AllFilterCategoryGroups = []string{
	GroupCurrency,
	GroupFragmentsAndBreach,
	GroupEssences,
	GroupRunes,
	GroupSoulCores,
	GroupRitual,
	GroupDelirium,
	GroupExpedition,
	GroupIdols,
	GroupAbyss,
	GroupLineageGems,
	GroupVerisiumForgemarks,
	GroupNormalTablets,
	GroupUniques,
}

// NormalizeCategory maps raw provider category identifiers (poe.ninja overview types or
// poe2scout CategoryApiId values) onto a single canonical Price Catalog category name.
func NormalizeCategory(raw string, isUnique bool, itemName, baseType string) string {
	trimmed := strings.TrimSpace(raw)
	lower := strings.ToLower(trimmed)
	nameLower := strings.ToLower(strings.TrimSpace(itemName))
	baseLower := strings.ToLower(strings.TrimSpace(baseType))

	// Step 1: Preserve or attach the "Unique" prefix for Unique items so lookup and loot filter
	// consistently recognize them as Unique entries across both poe.ninja and poe2scout.
	if isUnique || strings.HasPrefix(lower, "unique") {
		if strings.HasPrefix(lower, "unique") {
			return trimmed
		}
		switch lower {
		case "armour", "armours":
			return "UniqueArmours"
		case "weapon", "weapons":
			return "UniqueWeapons"
		case "accessory", "accessories":
			return "UniqueAccessories"
		case "flask", "flasks":
			return "UniqueFlasks"
		case "jewel", "jewels":
			return "UniqueJewels"
		case "charm", "charms":
			return "UniqueCharms"
		case "map", "tablet", "tablets":
			if strings.Contains(nameLower, "tablet") || strings.Contains(baseLower, "tablet") {
				return "UniqueTablets"
			}
			return "UniqueMaps"
		default:
			if trimmed == "" {
				return "Unique"
			}
			return "Unique" + trimmed
		}
	}

	// Step 2: Detect non-Unique Precursor Tablets even when a provider groups them under maps/waystones.
	if strings.HasSuffix(nameLower, " tablet") || nameLower == "tablet" || lower == "precursortablets" || lower == "tablets" || lower == "tablet" {
		return "PrecursorTablets"
	}

	// Step 3: Map provider-specific non-Unique category aliases onto canonical poe.ninja names.
	switch lower {
	case "", "currency":
		return "Currency"
	case "fragments", "fragment", "vaultkeys", "incursion", "sanctum", "vaal":
		return "Fragments"
	case "breach":
		return "Breach"
	case "essences", "essence":
		return "Essences"
	case "runes", "rune", "talismans", "talisman":
		return "Runes"
	case "soulcores", "soulcore", "ultimatum":
		return "SoulCores"
	case "ritual":
		return "Ritual"
	case "delirium":
		return "Delirium"
	case "expedition":
		return "Expedition"
	case "idols", "idol":
		return "Idols"
	case "abyss":
		return "Abyss"
	case "lineagesupportgems":
		return "LineageSupportGems"
	case "verisium":
		return "Verisium"
	case "forgemarks":
		return "Forgemarks"
	case "uncutgems":
		return "UncutGems"
	default:
		return trimmed
	}
}

// CategoryGroup maps any canonical or legacy Price Catalog Entry.Category to one of the
// 14 user-facing Dynamic Loot Filter category groups (or GroupUncutGems for uncut gems).
func CategoryGroup(category string) string {
	lower := strings.ToLower(strings.TrimSpace(category))
	if strings.HasPrefix(lower, "unique") {
		return GroupUniques
	}
	switch lower {
	case "fragments", "fragment", "breach", "vaultkeys", "incursion", "sanctum", "vaal":
		return GroupFragmentsAndBreach
	case "essences", "essence":
		return GroupEssences
	case "runes", "rune", "talismans", "talisman":
		return GroupRunes
	case "soulcores", "soulcore", "ultimatum":
		return GroupSoulCores
	case "ritual":
		return GroupRitual
	case "delirium":
		return GroupDelirium
	case "expedition":
		return GroupExpedition
	case "idols", "idol":
		return GroupIdols
	case "abyss":
		return GroupAbyss
	case "lineagesupportgems":
		return GroupLineageGems
	case "verisium", "forgemarks":
		return GroupVerisiumForgemarks
	case "precursortablets", "tablets", "tablet":
		return GroupNormalTablets
	case "uncutgems":
		return GroupUncutGems
	default:
		return GroupCurrency
	}
}

// Rates stores cross-currency conversion ratios normalized to Exalted Orbs.
type Rates struct {
	ExaltedPerDivine float64 `json:"exaltedPerDivine"`
	ExaltedPerChaos  float64 `json:"exaltedPerChaos"`
}

// Entry represents one standardized item valuation inside the local Price Catalog.
type Entry struct {
	Name         string  `json:"name"`
	BaseType     string  `json:"baseType,omitempty"`
	Category     string  `json:"category"`
	ExaltedValue float64 `json:"exaltedValue"`
}

// Snapshot is the persisted, provider-agnostic Price Catalog for a single league.
type Snapshot struct {
	League    string    `json:"league"`
	Source    string    `json:"source"`
	UpdatedAt time.Time `json:"updatedAt"`
	Rates     Rates     `json:"rates"`
	Entries   []Entry   `json:"entries"`
}

// LookupResult describes an in-memory Quick Check valuation against the Price Catalog.
type LookupResult struct {
	Found          bool
	Name           string
	UnitExalted    float64
	TotalExalted   float64
	StackSize      int
	MatchedByBase  bool
	MinExalted     float64
	MaxExalted     float64
	BaseCandidates int
}
