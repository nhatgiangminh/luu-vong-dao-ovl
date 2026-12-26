package item

import (
	"math"
	"sort"
	"strings"
)

const (
	// Maximum native modifiers pre-checked when Ctrl+Alt+C tier headers are available.
	maxSmartModsAdvanced = 4
	// Maximum native modifiers pre-checked for plain Ctrl+C snapshots without tier metadata.
	maxSmartModsPlain = 3

	// Minimum composite score required so low-tier or low-impact lines are not checked
	// just to pad out the selection cap.
	minScoreAdvanced = 34
	minScorePlain    = 22
)

type scoredMod struct {
	id    string
	tier  int
	score int
	index int
}

// SmartSelectMods picks up to 3-4 highest-value native modifiers for initial Gear Check Panel
// pre-selection (prioritizing Fractured, Tier 1/2 affixes per PoE2 Patch 0.2.1+ where Tier 1 = best,
// and high-value slot/meta stats). Socketed Mods (Runes/Soul Cores) and Implicits/Enchants are
// excluded so Trade2 searches focus on rolled affixes without over-constraining base types.
func SmartSelectMods(mods []Modifier, itemClass string, gearGroup GearGroup) map[string]bool {
	selected := make(map[string]bool)
	if len(mods) == 0 {
		return selected
	}

	// Step 1: Detect whether this Item Snapshot includes Ctrl+Alt+C tier headers on any candidate affix.
	hasTierInfo := false
	for _, m := range mods {
		if isSmartCandidate(m) && m.Tier > 0 {
			hasTierInfo = true
			break
		}
	}

	cls := strings.ToLower(strings.TrimSpace(itemClass))
	maxSelect := maxSmartModsPlain
	minScore := minScorePlain
	if hasTierInfo {
		maxSelect = maxSmartModsAdvanced
		minScore = minScoreAdvanced
	}

	// Step 2: Score every eligible rolled modifier using Fracture, Tier, and slot/meta stat signals.
	candidates := make([]scoredMod, 0, len(mods))
	for idx, m := range mods {
		if !isSmartCandidate(m) {
			continue
		}
		score := scoreModifier(m, cls, gearGroup)
		if score < minScore {
			continue
		}
		candidates = append(candidates, scoredMod{
			id:    m.ID,
			tier:  m.Tier,
			score: score,
			index: idx,
		})
	}

	// Step 3: Sort deterministically with a strict weak ordering:
	// score descending -> tier ascending (untiered ranked last) -> original clipboard index.
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		ri, rj := tierRank(candidates[i].tier), tierRank(candidates[j].tier)
		if ri != rj {
			return ri < rj
		}
		return candidates[i].index < candidates[j].index
	})

	// Step 4: Take up to the mode's cap (4 for advanced tiered snapshots, 3 for plain Ctrl+C).
	limit := len(candidates)
	if limit > maxSelect {
		limit = maxSelect
	}
	for i := 0; i < limit; i++ {
		selected[candidates[i].id] = true
	}
	return selected
}

func tierRank(tier int) int {
	if tier <= 0 {
		return math.MaxInt
	}
	return tier
}

// isSmartCandidate restricts Smart Mod Pre-Selection to rolled explicit, fractured, and desecrated
// affixes, strictly excluding Socketed Mods (Runes/Soul Cores), Implicits, and Enchants.
func isSmartCandidate(m Modifier) bool {
	return m.Kind == ModExplicit || m.Kind == ModFractured || m.Kind == ModDesecrated
}

// scoreModifier evaluates a single modifier line using PoE2 trade valuation heuristics.
func scoreModifier(m Modifier, itemClassLower string, gearGroup GearGroup) int {
	text := strings.ToLower(strings.TrimSpace(m.Text))

	// Block 0: Never auto-select negative rolls, drawback lines, Waystone monster/player debuffs,
	// or low-demand utility stats (unless the player's item has a Fractured affix).
	if m.Kind != ModFractured {
		if isNegativeOrMapDebuff(m, text) || isLowValueStat(text) {
			return 0
		}
	}

	score := 10 // Base score for any rolled explicit/fractured affix.

	// Block 1: Fractured affixes are top-priority anchors for crafting and trade comparisons.
	if m.Kind == ModFractured {
		score += 50
	}

	// Block 2: PoE2 Patch 0.2.1+ affix tier weighting (Tier 1 = best; Tier 4+ penalized so
	// low-tier filler rolls do not pad out the 4-mod cap when tier headers are present).
	switch {
	case m.Tier == 1:
		score += 40
	case m.Tier == 2:
		score += 25
	case m.Tier == 3:
		score += 8
	case m.Tier >= 4:
		score -= 15
	}

	// Block 3: Slot-specific and universal meta stat bonuses (skip for negative/debuff fractured lines).
	if !isNegativeOrMapDebuff(m, text) && !isLowValueStat(text) {
		score += metaStatScore(text, itemClassLower, gearGroup)
	}

	return score
}

func isNegativeOrMapDebuff(m Modifier, text string) bool {
	if m.Value != nil && *m.Value < 0 {
		return true
	}
	if strings.Contains(text, "reduced ") || strings.Contains(text, "less ") {
		return true
	}
	if strings.HasPrefix(text, "monsters ") || strings.HasPrefix(text, "players ") {
		return true
	}
	return false
}

func metaStatScore(text, itemClassLower string, gearGroup GearGroup) int {
	bonus := 0

	// Slot-specific chase stats (Boots Movement Speed, Spirit on Amulet/Sceptre/Body Armour).
	if strings.Contains(itemClassLower, "boot") && strings.Contains(text, "movement speed") {
		bonus += 35
	}
	if strings.Contains(text, "to spirit") {
		bonus += 26
	}

	// Universal top-tier build enablers (+Skill Levels, Item Rarity, Chaos/All Ele Res).
	if strings.Contains(text, "to level of all ") {
		bonus += 30
	}
	if strings.Contains(text, "increased rarity of items found") {
		bonus += 20
	}
	if strings.Contains(text, "to all elemental resistances") {
		bonus += 24
	} else if strings.Contains(text, "to chaos resistance") {
		bonus += 22
	} else if strings.Contains(text, "to fire resistance") ||
		strings.Contains(text, "to cold resistance") ||
		strings.Contains(text, "to lightning resistance") {
		bonus += 18
	}

	// Core defences: Life, Energy Shield, Armour, Evasion.
	if strings.Contains(text, "to maximum life") ||
		strings.Contains(text, "to maximum energy shield") ||
		strings.Contains(text, "increased maximum energy shield") ||
		strings.Contains(text, "increased energy shield") {
		bonus += 20
	} else if strings.Contains(text, "increased armour") || strings.Contains(text, "increased evasion") {
		bonus += 14
	}

	// Offensive multipliers: Speed, Crit, Flat Added Damage, Weapon/Offhand Spell scaling.
	if strings.Contains(text, "increased attack speed") ||
		strings.Contains(text, "increased cast speed") ||
		strings.Contains(text, "critical hit chance") ||
		strings.Contains(text, "critical damage bonus") ||
		strings.Contains(text, "increased spell damage") {
		bonus += 20
	}
	if strings.Contains(text, "adds ") && strings.Contains(text, "damage") {
		bonus += 18
	}
	if strings.Contains(text, "increased physical damage") ||
		strings.Contains(text, "increased elemental damage") ||
		(strings.Contains(text, "gain ") && strings.Contains(text, "as extra")) {
		isOffenseSlot := gearGroup == GearGroupWeapon ||
			strings.Contains(itemClassLower, "foci") ||
			strings.Contains(itemClassLower, "focus") ||
			strings.Contains(itemClassLower, "quiver")
		if isOffenseSlot {
			bonus += 24
		} else {
			bonus += 16
		}
	}

	// Secondary useful stats: Attributes and Mana.
	if strings.Contains(text, "to all attributes") {
		bonus += 16
	} else if strings.Contains(text, "to strength") ||
		strings.Contains(text, "to dexterity") ||
		strings.Contains(text, "to intelligence") ||
		strings.Contains(text, "to maximum mana") {
		bonus += 12
	}

	return bonus
}

func isLowValueStat(text string) bool {
	lowValue := []string{
		"light radius",
		"thorns",
		"stun threshold",
		"reduced attribute requirements",
		"life per second",
		"to accuracy rating",
		"life per enemy killed",
		"mana per enemy killed",
	}
	for _, needle := range lowValue {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}
