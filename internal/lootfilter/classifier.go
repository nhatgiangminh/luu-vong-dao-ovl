package lootfilter

import (
	"math"
	"regexp"
	"sort"
	"strings"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

// ClassifiedItem describes how a single catalog item was assigned to an Economy Tier
// (used by both the compiler and the Loot Filter UI's Tier Override pinner).
type ClassifiedItem struct {
	Key             string  `json:"key"`
	Name            string  `json:"name"`
	BaseType        string  `json:"baseType,omitempty"`
	Category        string  `json:"category"`
	CategoryGroup   string  `json:"categoryGroup,omitempty"`
	IsUnique        bool    `json:"isUnique"`
	ExaltedValue    float64 `json:"exaltedValue"`
	AutoTierID      string  `json:"autoTierId"`
	EffectiveTierID string  `json:"effectiveTierId"`
	Pinned          bool    `json:"pinned"`
	PinnedTierID    string  `json:"pinnedTierId,omitempty"`
}

// TierBucket collects the deterministic BaseType lists emitted for a single Economy Tier.
// StandardBases compile under "Rarity != Unique", NormalBases (non-Unique Precursor Tablets)
// compile strictly under "Rarity Normal", and UniqueBases compile under "Rarity Unique".
type TierBucket struct {
	Tier          EconomyTier
	StandardBases []string
	NormalBases   []string
	UniqueBases   []string
}

// ClassificationResult is the output of classifying a read-only catalog.Snapshot against Config.
// TierCounts tallies classified Items per EffectiveTierID (matching the Items slice).
type ClassificationResult struct {
	Buckets    []TierBucket
	Items      []ClassifiedItem
	TierCounts map[string]int
}

// Matches catalog-only synthetic gem level suffixes like "Uncut Skill Gem (Level 20)"
// which are not valid literal BaseType names on the ground in PoE2 .filter files.
var gemLevelSuffixRe = regexp.MustCompile(`\s*\(Level\s+\d+\)\s*$`)

// Classify maps a read-only Price Catalog snapshot into ordered Economy Tier buckets.
//
// Invariants (ADR 0005):
//  1. Fixed-pin Tier Overrides in cfg.Overrides always take precedence over live catalog prices
//     across every catalog refresh and league switch until explicitly reset to Auto.
//  2. Unique items sharing a BaseType (unidentified on the ground) are grouped by BaseType and
//     assigned the highest-priority tier across all candidate Uniques on that base (considering
//     both MaxExalted and any pinned Tier Override) so jackpot Uniques are never hidden.
func Classify(cfg Config, snap catalog.Snapshot) ClassificationResult {
	cfg = cfg.Normalize()

	tierRank := make(map[string]int, len(cfg.Tiers))
	buckets := make([]TierBucket, len(cfg.Tiers))
	tierCounts := make(map[string]int, len(cfg.Tiers))
	for i, t := range cfg.Tiers {
		tierRank[t.ID] = i
		buckets[i] = TierBucket{Tier: t}
		tierCounts[t.ID] = 0
	}

	// Step 1: Partition entries into standardized non-Unique drops (splitting Normal-only Tablets
	// so Magic/Rare rolled Tablets fall through to the Base Filter) and Unique items,
	// deduplicating multi-variant catalog rows by taking the highest ExaltedValue per item.
	type stdAgg struct {
		name          string
		category      string
		categoryGroup string
		normalOnly    bool
		maxEx         float64
	}
	type uniqueAgg struct {
		key      string
		name     string
		baseType string
		category string
		maxEx    float64
	}

	type uniqueDedupKey struct {
		itemKey string
		baseKey string
	}

	stdByKey := make(map[string]*stdAgg)
	uniquesByItemAndBase := make(map[uniqueDedupKey]*uniqueAgg)

	for _, entry := range snap.Entries {
		name := strings.TrimSpace(entry.Name)
		if name == "" || !isValidPositiveFloat(entry.ExaltedValue) {
			continue
		}

		// Skip level-suffixed catalog entries (Uncut Gems, Thaumaturgic Flux (Level N)) because
		// PoE2 ground filters cannot match "(Level N)" inside literal BaseType directives.
		catLower := strings.ToLower(strings.TrimSpace(entry.Category))
		if strings.Contains(catLower, "uncutgem") || gemLevelSuffixRe.MatchString(name) {
			continue
		}

		group := catalog.CategoryGroup(entry.Category)
		// Respect user-disabled category groups so disabled groups delegate cleanly to Base Filter.
		if !cfg.IsCategoryGroupEnabled(group) {
			continue
		}

		if isUniqueCatalogEntry(entry) {
			base := strings.TrimSpace(entry.BaseType)
			if base == "" {
				// Cannot safely emit a Rarity Unique BaseType rule without knowing its ground BaseType.
				continue
			}
			itemKey := NormalizeItemKey(name)
			dedupKey := uniqueDedupKey{itemKey: itemKey, baseKey: NormalizeItemKey(base)}
			if existing, ok := uniquesByItemAndBase[dedupKey]; ok {
				if entry.ExaltedValue > existing.maxEx {
					existing.maxEx = entry.ExaltedValue
				}
				if base < existing.baseType {
					existing.baseType = base
				}
				continue
			}
			uniquesByItemAndBase[dedupKey] = &uniqueAgg{
				key:      itemKey,
				name:     name,
				baseType: base,
				category: strings.TrimSpace(entry.Category),
				maxEx:    entry.ExaltedValue,
			}
			continue
		}

		// Standardized non-Unique drop (Currency, Fragments, Breach, Essences, Runes, Soul Cores,
		// Ritual, Delirium, Expedition, Idols, Abyss, Lineage Gems, Verisium, Forgemarks, Normal Tablets).
		itemKey := NormalizeItemKey(name)
		normalOnly := group == catalog.GroupNormalTablets
		if existing, ok := stdByKey[itemKey]; ok {
			if entry.ExaltedValue > existing.maxEx {
				existing.maxEx = entry.ExaltedValue
			}
			if normalOnly {
				existing.normalOnly = true
			}
			continue
		}
		stdByKey[itemKey] = &stdAgg{
			name:          name,
			category:      strings.TrimSpace(entry.Category),
			categoryGroup: group,
			normalOnly:    normalOnly,
			maxEx:         entry.ExaltedValue,
		}
	}

	items := make([]ClassifiedItem, 0, len(stdByKey)+len(uniquesByItemAndBase))

	// Step 2: Classify every standardized non-Unique drop (Fixed-Pin Override -> Price Threshold).
	for key, agg := range stdByKey {
		autoTierID := classifyPrice(agg.maxEx, cfg.Tiers, snap.Rates)
		effTierID := autoTierID
		pinned := false
		pinnedTierID := ""

		if overrideID, ok := cfg.Overrides[key]; ok {
			if _, valid := tierRank[overrideID]; valid {
				effTierID = overrideID
				pinned = true
				pinnedTierID = overrideID
			}
		}

		rank := tierRank[effTierID]
		if agg.normalOnly {
			buckets[rank].NormalBases = append(buckets[rank].NormalBases, agg.name)
		} else {
			buckets[rank].StandardBases = append(buckets[rank].StandardBases, agg.name)
		}
		tierCounts[effTierID]++

		items = append(items, ClassifiedItem{
			Key:             key,
			Name:            agg.name,
			Category:        agg.category,
			CategoryGroup:   agg.categoryGroup,
			IsUnique:        false,
			ExaltedValue:    agg.maxEx,
			AutoTierID:      autoTierID,
			EffectiveTierID: effTierID,
			Pinned:          pinned,
			PinnedTierID:    pinnedTierID,
		})
	}

	// Step 3: Group Uniques by ground BaseType so shared bases ALWAYS take the highest-priority
	// tier across all candidate Uniques on that base (MaxExalted + any pinned Tier Override).
	type baseGroup struct {
		baseType string
		members  []*uniqueAgg
	}
	groupsByBase := make(map[string]*baseGroup)

	for _, u := range uniquesByItemAndBase {
		baseKey := NormalizeItemKey(u.baseType)
		grp, ok := groupsByBase[baseKey]
		if !ok {
			grp = &baseGroup{baseType: u.baseType}
			groupsByBase[baseKey] = grp
		} else if u.baseType < grp.baseType {
			// Pick canonical BaseType casing deterministically independent of map iteration order.
			grp.baseType = u.baseType
		}
		grp.members = append(grp.members, u)
	}

	for baseKey, grp := range groupsByBase {
		bestRank := len(cfg.Tiers) - 1

		// Allow an explicit base-key override to PROMOTE a Unique base only when that key is NOT
		// already a Standard item override (so pinning e.g. Standard "Diamond" or "Breach Precursor
		// Tablet" to Hide can never interfere with Uniques sharing the same BaseType).
		if _, collidesWithStd := stdByKey[baseKey]; !collidesWithStd {
			if basePinID, ok := cfg.Overrides[baseKey]; ok {
				if r, valid := tierRank[basePinID]; valid && r < bestRank {
					bestRank = r
				}
			}
		}

		// Evaluate each Unique on this BaseType independently; individual item-name overrides
		// (u.key) are honored while the group keeps the highest-priority (lowest index) rank so
		// no jackpot Unique on a shared base can ever be downgraded or hidden.
		memberResults := make([]ClassifiedItem, 0, len(grp.members))
		for _, u := range grp.members {
			autoTierID := classifyPrice(u.maxEx, cfg.Tiers, snap.Rates)
			indTierID := autoTierID
			pinned := false
			pinnedTierID := ""

			if overrideID, ok := cfg.Overrides[u.key]; ok {
				if _, valid := tierRank[overrideID]; valid {
					indTierID = overrideID
					pinned = true
					pinnedTierID = overrideID
				}
			}

			if r := tierRank[indTierID]; r < bestRank {
				bestRank = r
			}

			memberResults = append(memberResults, ClassifiedItem{
				Key:             u.key,
				Name:            u.name,
				BaseType:        grp.baseType,
				Category:        u.category,
				CategoryGroup:   catalog.GroupUniques,
				IsUnique:        true,
				ExaltedValue:    u.maxEx,
				AutoTierID:      autoTierID,
				EffectiveTierID: indTierID, // Updated below to reflect shared-base protection.
				Pinned:          pinned,
				PinnedTierID:    pinnedTierID,
			})
		}

		// Assign the shared BaseType to the highest-priority tier across all candidate Uniques.
		groupTierID := cfg.Tiers[bestRank].ID
		buckets[bestRank].UniqueBases = append(buckets[bestRank].UniqueBases, grp.baseType)
		tierCounts[groupTierID] += len(memberResults)

		for i := range memberResults {
			memberResults[i].EffectiveTierID = groupTierID
			items = append(items, memberResults[i])
		}
	}

	// Step 4: Sort bucket base lists and UI items deterministically for stable .filter diffs.
	for i := range buckets {
		sort.Strings(buckets[i].StandardBases)
		sort.Strings(buckets[i].NormalBases)
		sort.Strings(buckets[i].UniqueBases)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ExaltedValue != items[j].ExaltedValue {
			return items[i].ExaltedValue > items[j].ExaltedValue
		}
		if items[i].Key != items[j].Key {
			return items[i].Key < items[j].Key
		}
		return items[i].BaseType < items[j].BaseType
	})

	return ClassificationResult{
		Buckets:    buckets,
		Items:      items,
		TierCounts: tierCounts,
	}
}

func isValidPositiveFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0) && v > 0
}

// isUniqueCatalogEntry aligns strictly with internal/catalog/store.go: entries are Unique
// iff their Category carries the "Unique" prefix.
func isUniqueCatalogEntry(entry catalog.Entry) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(entry.Category)), "unique")
}

// classifyPrice returns the ID of the highest-priority tier whose effective Exalted threshold
// is met by exaltedValue, falling back to the lowest tier when below all thresholds.
func classifyPrice(exaltedValue float64, tiers []EconomyTier, rates catalog.Rates) string {
	for _, t := range tiers {
		if exaltedValue >= t.EffectiveMinExalted(rates) {
			return t.ID
		}
	}
	return tiers[len(tiers)-1].ID
}
