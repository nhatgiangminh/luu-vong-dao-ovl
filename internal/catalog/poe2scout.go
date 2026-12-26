package catalog

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultPoe2ScoutBaseURL = "https://api.poe2scout.com"
	poe2ScoutRealm          = "poe2"
)

// Poe2ScoutClient fetches the full unpaginated PoE2 item valuation list from
// api.poe2scout.com as the secondary Price Catalog fallback when poe.ninja fails.
type Poe2ScoutClient struct {
	httpClient *http.Client
	baseURL    string
}

// NewPoe2ScoutClient constructs a poe2scout provider with safe HTTP defaults.
func NewPoe2ScoutClient(httpClient *http.Client, baseURL string) *Poe2ScoutClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: perRequestTimeout}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultPoe2ScoutBaseURL
	}
	return &Poe2ScoutClient{
		httpClient: httpClient,
		baseURL:    strings.TrimRight(baseURL, "/"),
	}
}

// scoutItem matches the fields returned by GET /{realm}/Leagues/{league}/Items.
// Currencies carry their display name in Text (Name/Type are null); Uniques carry
// their Unique name in Name and their base item type in Type.
type scoutItem struct {
	CategoryApiId string  `json:"CategoryApiId"`
	Name          string  `json:"Name"`
	Text          string  `json:"Text"`
	Type          string  `json:"Type"`
	CurrentPrice  float64 `json:"CurrentPrice"`
}

// Fetch downloads GET /poe2/Leagues/{league}/Items in a single request and normalizes
// all currencies, commodities, uncut gems, and uniques into Exalted Orbs.
func (c *Poe2ScoutClient) Fetch(ctx context.Context, league string) (Snapshot, error) {
	if strings.TrimSpace(league) == "" {
		return Snapshot{}, fmt.Errorf("league is required")
	}

	endpoint := fmt.Sprintf("%s/%s/Leagues/%s/Items", c.baseURL, poe2ScoutRealm, url.PathEscape(league))

	var rawItems []scoutItem
	if err := fetchJSON(ctx, c.httpClient, endpoint, &rawItems); err != nil {
		return Snapshot{}, fmt.Errorf("fetch poe2scout items for %q: %w", league, err)
	}

	// Step 1: Detect the Exalted Orb benchmark price so all entries normalize cleanly to Exalted Orbs
	// even if poe2scout quotes a league in a different base denomination.
	exaltedBase := 1.0
	for _, it := range rawItems {
		if strings.EqualFold(scoutDisplayName(it), "exalted orb") && it.CurrentPrice > 0 {
			exaltedBase = it.CurrentPrice
			break
		}
	}

	// Step 2: Convert every priced item into our normalized Price Catalog Entry model and
	// collect Divine/Chaos cross-currency rates.
	var (
		rates   Rates
		entries []Entry
	)
	for _, it := range rawItems {
		name := scoutDisplayName(it)
		if name == "" || it.CurrentPrice <= 0 {
			continue
		}

		exVal := it.CurrentPrice / exaltedBase
		baseType := strings.TrimSpace(it.Type)

		// Uniques on poe2scout populate both Name and Type (e.g., Name="Astramentis", Type="Stellar Amulet").
		// Normalize every provider category onto our canonical taxonomy so Quick Check, Ground Check,
		// and Dynamic Loot Filter behave identically under poe.ninja and poe2scout failover.
		isUnique := strings.TrimSpace(it.Name) != "" && baseType != ""
		category := NormalizeCategory(it.CategoryApiId, isUnique, name, baseType)
		// Exclude non-tablet Waystones (out of scope for flat Price Catalog pricing) so they never
		// leak into Currency or Dynamic Loot Filter buckets during poe2scout failover.
		if strings.EqualFold(category, "waystones") {
			continue
		}

		switch strings.ToLower(name) {
		case "divine orb":
			if rates.ExaltedPerDivine == 0 {
				rates.ExaltedPerDivine = exVal
			}
		case "chaos orb":
			if rates.ExaltedPerChaos == 0 {
				rates.ExaltedPerChaos = exVal
			}
		}

		entries = append(entries, Entry{
			Name:         name,
			BaseType:     baseType,
			Category:     category,
			ExaltedValue: exVal,
		})
	}

	if len(entries) == 0 {
		return Snapshot{}, fmt.Errorf("poe2scout items for %q returned no usable price lines", league)
	}

	// Pin Exalted Orb = 1.0 and ensure benchmark currencies exist in the index.
	entries = ensureBenchmarkCurrencies(entries, rates)

	return Snapshot{
		League:    league,
		Source:    "poe2scout",
		UpdatedAt: time.Now().UTC(),
		Rates:     rates,
		Entries:   entries,
	}, nil
}

func scoutDisplayName(it scoutItem) string {
	if s := strings.TrimSpace(it.Name); s != "" {
		return s
	}
	return strings.TrimSpace(it.Text)
}
