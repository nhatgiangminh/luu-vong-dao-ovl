package trade

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const maxSummaryListings = 10

// SecondaryValuation holds an optional supplementary rare-gear valuation estimate.
type SecondaryValuation struct {
	Source     string  `json:"source"`
	PriceText  string  `json:"priceText"`
	Confidence float64 `json:"confidence,omitempty"`
	Note       string  `json:"note,omitempty"`
}

// SecondaryValuationProvider defines an extensible hook for supplementary rare-gear valuation.
// TODO(v2): Integrate a trusted third-party ML rare-pricing provider as an opt-in secondary
// valuation source alongside live Official Trade2 Listing Summaries.
type SecondaryValuationProvider interface {
	Name() string
	Estimate(ctx context.Context, league string, input GearSearchInput) (*SecondaryValuation, error)
}

// SummaryListing is a single cleaned market listing displayed in Gear Check Panel.
type SummaryListing struct {
	PricePrimary  string `json:"pricePrimary"`
	OriginalPrice string `json:"originalPrice,omitempty"`
	Age           string `json:"age"`
	InstantBuyout bool   `json:"instantBuyout"`
	Account       string `json:"account,omitempty"`
	ItemLevel     int    `json:"itemLevel,omitempty"`
	Corrupted     bool   `json:"corrupted,omitempty"`
}

// ListingSummary summarizes live Official Trade2 listings after Instant Buyout prioritization,
// outlier trimming, and Display Currency conversion using Price Catalog rates.
type ListingSummary struct {
	SearchID          string              `json:"searchId"`
	SearchURL         string              `json:"searchUrl"`
	League            string              `json:"league"`
	TotalMatches      int                 `json:"totalMatches"`
	FetchedCount      int                 `json:"fetchedCount"`
	UnconvertedCount  int                 `json:"unconvertedCount,omitempty"`
	TrimmedOutliers   int                 `json:"trimmedOutliers"`
	InstantBuyoutOnly bool                `json:"instantBuyoutOnly"`
	Cached            bool                `json:"cached,omitempty"`
	MedianPrice       string              `json:"medianPrice,omitempty"`
	MedianSecondary   string              `json:"medianSecondary,omitempty"`
	PercentileBand    string              `json:"percentileBand,omitempty"`
	Currency          string              `json:"currency,omitempty"`
	Listings          []SummaryListing    `json:"listings"`
	SkippedMods       []string            `json:"skippedMods,omitempty"`
	SecondaryEstimate *SecondaryValuation `json:"secondaryEstimate,omitempty"`
}

type pricedListing struct {
	raw     RawListing
	exalted float64
}

// SummarizeListings prioritizes Instant Buyout / Merchant Tab listings, converts prices into
// Exalted via Price Catalog rates, trims extreme outliers, computes median + 25th-75th percentile
// band, and formats the top ~10 cleaned listings in the player's Display Currency.
func SummarizeListings(
	res SearchResult,
	rates catalog.Rates,
	displayCurrency string,
	extraCurrencyLookup func(currencyName string) (float64, bool),
	now time.Time,
) ListingSummary {
	summary := ListingSummary{
		SearchID:          res.SearchID,
		SearchURL:         res.SearchURL,
		League:            res.League,
		TotalMatches:      res.TotalMatches,
		FetchedCount:      len(res.Listings),
		InstantBuyoutOnly: res.InstantBuyoutOnly,
		SkippedMods:       res.SkippedMods,
		Listings:          []SummaryListing{},
	}

	if len(res.Listings) == 0 {
		return summary
	}

	// Step 1: Convert each listing price to Exalted-normalized value, skipping unconvertible rows.
	buyoutPool := make([]pricedListing, 0, len(res.Listings))
	allPool := make([]pricedListing, 0, len(res.Listings))
	for _, raw := range res.Listings {
		exVal, ok := CurrencyToExalted(raw.Amount, raw.Currency, rates, extraCurrencyLookup)
		if !ok || exVal <= 0 {
			continue
		}
		item := pricedListing{raw: raw, exalted: exVal}
		allPool = append(allPool, item)
		if raw.InstantBuyout {
			buyoutPool = append(buyoutPool, item)
		}
	}

	summary.UnconvertedCount = len(res.Listings) - len(allPool)

	// Step 2: Prioritize Instant Buyout / Merchant Tab listings when a meaningful pool exists;
	// otherwise use the full pool with Instant Buyout listings ordered first for equal prices.
	pool := allPool
	if len(buyoutPool) >= 3 || (len(buyoutPool) > 0 && len(buyoutPool) == len(allPool)) {
		pool = buyoutPool
		summary.InstantBuyoutOnly = true
	}
	if len(pool) == 0 {
		return summary
	}

	sort.SliceStable(pool, func(i, j int) bool {
		if math.Abs(pool[i].exalted-pool[j].exalted) < 1e-9 {
			return pool[i].raw.InstantBuyout && !pool[j].raw.InstantBuyout
		}
		return pool[i].exalted < pool[j].exalted
	})

	// Step 3: Trim extreme low price-fixers and absurd high troll listings before computing stats.
	cleaned, trimmedCount := trimPriceOutliers(pool)
	summary.TrimmedOutliers = trimmedCount

	values := make([]float64, len(cleaned))
	for i, item := range cleaned {
		values[i] = item.exalted
	}

	// Step 4: Compute median (50th) and interquartile band (25th-75th) in Display Currency.
	medianEx := percentileSorted(values, 0.50)
	p25Ex := percentileSorted(values, 0.25)
	p75Ex := percentileSorted(values, 0.75)

	medianFmt := catalog.FormatPrice(medianEx, rates, displayCurrency)
	bandFmt := catalog.FormatRange(p25Ex, p75Ex, rates, displayCurrency)

	summary.MedianPrice = medianFmt.Primary
	summary.MedianSecondary = medianFmt.Secondary
	summary.PercentileBand = bandFmt.Primary
	summary.Currency = medianFmt.Currency

	// Step 5: Format top ~10 cleaned listings (most recent / lowest priced) with human-readable age.
	limit := len(cleaned)
	if limit > maxSummaryListings {
		limit = maxSummaryListings
	}
	summary.Listings = make([]SummaryListing, 0, limit)
	for _, entry := range cleaned[:limit] {
		priceFmt := catalog.FormatPrice(entry.exalted, rates, displayCurrency)
		orig := formatOriginalCurrency(entry.raw.Amount, entry.raw.Currency)
		if strings.EqualFold(orig, priceFmt.Primary) {
			orig = ""
		}
		summary.Listings = append(summary.Listings, SummaryListing{
			PricePrimary:  priceFmt.Primary,
			OriginalPrice: orig,
			Age:           formatListingAge(entry.raw.IndexedAt, now),
			InstantBuyout: entry.raw.InstantBuyout,
			Account:       entry.raw.Account,
			ItemLevel:     entry.raw.ItemLevel,
			Corrupted:     entry.raw.Corrupted,
		})
	}
	return summary
}

// CurrencyToExalted converts an Official Trade2 currency slug + amount into Exalted Orbs
// using the synced Price Catalog cross-currency rates (with optional catalog name fallback).
func CurrencyToExalted(
	amount float64,
	currencySlug string,
	rates catalog.Rates,
	extraLookup func(currencyName string) (float64, bool),
) (float64, bool) {
	if math.IsNaN(amount) || math.IsInf(amount, 0) || amount <= 0 {
		return 0, false
	}

	slug := strings.ToLower(strings.TrimSpace(currencySlug))
	switch slug {
	case "exalted", "exa", "ex", "exalted-orb":
		return amount, true
	case "divine", "div", "divine-orb":
		if rates.ExaltedPerDivine > 0 {
			return amount * rates.ExaltedPerDivine, true
		}
		return 0, false
	case "chaos", "c", "chaos-orb":
		if rates.ExaltedPerChaos > 0 {
			return amount * rates.ExaltedPerChaos, true
		}
		return 0, false
	}

	// Fallback for secondary Trade2 currency slugs (e.g. annul, regal, alch, vaal, chance, mirror).
	if extraLookup != nil {
		if fullName := tradeCurrencySlugToName(slug); fullName != "" {
			if unitEx, ok := extraLookup(fullName); ok && unitEx > 0 {
				return amount * unitEx, true
			}
		}
	}
	return 0, false
}

// trimPriceOutliers removes extreme low price-fixers and absurd high troll listings from a
// price-sorted slice using IQR fencing + a 0.25x median floor, while preserving >= 3 items.
func trimPriceOutliers(sorted []pricedListing) ([]pricedListing, int) {
	n := len(sorted)
	if n <= 3 {
		return sorted, 0
	}

	vals := make([]float64, n)
	for i, p := range sorted {
		vals[i] = p.exalted
	}
	median := percentileSorted(vals, 0.50)

	var lowerFence, upperFence float64
	if n == 4 {
		// With 4 listings, only trim extreme 4x deviations so legitimate spread stays intact.
		lowerFence = median * 0.25
		upperFence = median * 4.0
	} else {
		q1 := percentileSorted(vals, 0.25)
		q3 := percentileSorted(vals, 0.75)
		iqr := q3 - q1

		if iqr == 0 {
			// When >= 50% of listings share the exact same round price (e.g. 50 ex or 1 div),
			// widen both lower and upper fences so legitimate slightly-cheaper listings are kept
			// while extreme price-fixers (< 40%) and trolls (> 250%) are still trimmed.
			lowerFence = q1 * 0.4
			upperFence = q3 * 2.5
		} else {
			lowerFence = q1 - 1.5*iqr
			// Even when IQR is wide, protect against blatant price-fixers listed below 25% of median.
			if minFloor := median * 0.25; lowerFence < minFloor {
				lowerFence = minFloor
			}
			upperFence = q3 + 1.5*iqr
		}
	}

	kept := make([]pricedListing, 0, n)
	for _, p := range sorted {
		if p.exalted >= lowerFence && p.exalted <= upperFence {
			kept = append(kept, p)
		}
	}
	// Never over-trim below 3 listings; fall back to the original sample if fencing was too aggressive.
	if len(kept) < 3 {
		return sorted, 0
	}
	return kept, n - len(kept)
}

// percentileSorted computes the linear-interpolated percentile p in [0, 1] on a non-empty sorted slice.
func percentileSorted(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	if len(sorted) == 1 {
		return sorted[0]
	}
	if p <= 0 {
		return sorted[0]
	}
	if p >= 1 {
		return sorted[len(sorted)-1]
	}
	pos := p * float64(len(sorted)-1)
	lo := int(math.Floor(pos))
	hi := int(math.Ceil(pos))
	if lo == hi {
		return sorted[lo]
	}
	frac := pos - float64(lo)
	return sorted[lo]*(1-frac) + sorted[hi]*frac
}

func formatListingAge(indexedAt, now time.Time) string {
	if indexedAt.IsZero() {
		return "unknown"
	}
	diff := now.Sub(indexedAt)
	if diff < time.Minute {
		return "just now"
	}
	if diff < time.Hour {
		return fmt.Sprintf("%dm ago", int(diff/time.Minute))
	}
	if diff < 24*time.Hour {
		return fmt.Sprintf("%dh ago", int(diff/time.Hour))
	}
	return fmt.Sprintf("%dd ago", int(diff/(24*time.Hour)))
}

func formatOriginalCurrency(amount float64, slug string) string {
	unit := slug
	switch slug {
	case "exalted", "exa", "exalted-orb":
		unit = "ex"
	case "divine", "divine-orb":
		unit = "div"
	case "chaos", "chaos-orb":
		unit = "chaos"
	}
	if math.Trunc(amount) == amount {
		return fmt.Sprintf("%.0f %s", amount, unit)
	}
	return fmt.Sprintf("%g %s", amount, unit)
}

func tradeCurrencySlugToName(slug string) string {
	switch slug {
	case "alch":
		return "Orb of Alchemy"
	case "annul":
		return "Orb of Annulment"
	case "aug":
		return "Orb of Augmentation"
	case "chance":
		return "Orb of Chance"
	case "regal":
		return "Regal Orb"
	case "transmute":
		return "Orb of Transmutation"
	case "vaal":
		return "Vaal Orb"
	case "mirror":
		return "Mirror of Kalandra"
	case "artificer":
		return "Artificer's Orb"
	case "gcp":
		return "Gemcutter's Prism"
	default:
		return ""
	}
}
