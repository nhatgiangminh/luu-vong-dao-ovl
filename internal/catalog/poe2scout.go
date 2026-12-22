package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	defaultPoe2ScoutBaseURL = "https://api.poe2scout.com"
	poe2ScoutRealm          = "poe2"
)

// Poe2ScoutClient fetches PoE2 currency and unique valuations from api.poe2scout.com
// as the secondary Price Catalog fallback when poe.ninja is unreachable.
type Poe2ScoutClient struct {
	httpClient *http.Client
	baseURL    string
	now        func() time.Time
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
		now:        time.Now,
	}
}

type scoutItem struct {
	ID           string  `json:"id"`
	APIID        string  `json:"apiId"`
	Name         string  `json:"name"`
	Text         string  `json:"text"`
	BaseType     string  `json:"baseType"`
	Type         string  `json:"type"`
	Category     string  `json:"category"`
	CurrentPrice float64 `json:"currentPrice"`
	Price        float64 `json:"price"`
	Value        float64 `json:"value"`
	ExaltedValue float64 `json:"exaltedValue"`
	DivineValue  float64 `json:"divineValue"`
	ChaosValue   float64 `json:"chaosValue"`
}

type scoutCategoryGroup struct {
	Category  string      `json:"category"`
	GroupName string      `json:"groupName"`
	Items     []scoutItem `json:"items"`
}

// Fetch downloads Currencies/ByCategory (mandatory) and Uniques/ByCategory (best-effort)
// from poe2scout and normalizes all valuations into Exalted Orbs.
func (c *Poe2ScoutClient) Fetch(ctx context.Context, league string) (Snapshot, error) {
	if strings.TrimSpace(league) == "" {
		return Snapshot{}, fmt.Errorf("league is required")
	}

	escapedLeague := url.PathEscape(league)

	// Step 1: Fetch Currencies/ByCategory first; fail the sync if currencies are unavailable
	// so a partial outage never overwrites a working local Price Catalog.
	currencyEndpoint := fmt.Sprintf("%s/%s/Leagues/%s/Currencies/ByCategory", c.baseURL, poe2ScoutRealm, escapedLeague)
	rawCurrencies, err := c.getRawJSON(ctx, currencyEndpoint)
	if err != nil {
		return Snapshot{}, fmt.Errorf("fetch poe2scout currencies for %q: %w", league, err)
	}
	currencyGroups, err := decodeScoutGroups(rawCurrencies, "Currency")
	if err != nil {
		return Snapshot{}, fmt.Errorf("decode poe2scout currencies for %q: %w", league, err)
	}

	// Extract Divine and Chaos rates (expressed in Exalted Orbs) from the currency items.
	var rates Rates
	for _, g := range currencyGroups {
		for _, it := range g.Items {
			price := scoutExaltedBasePrice(it)
			if price <= 0 {
				continue
			}
			switch strings.ToLower(scoutItemName(it)) {
			case "divine orb":
				if rates.ExaltedPerDivine == 0 {
					rates.ExaltedPerDivine = price
				}
			case "chaos orb":
				if rates.ExaltedPerChaos == 0 {
					rates.ExaltedPerChaos = price
				}
			}
		}
	}

	var entries []Entry
	for _, g := range currencyGroups {
		cat := scoutGroupName(g, "Currency")
		for _, it := range g.Items {
			name := scoutItemName(it)
			price := resolveScoutPrice(it, rates)
			if name == "" || price <= 0 {
				continue
			}
			entries = append(entries, Entry{
				Name:         name,
				Category:     cat,
				ExaltedValue: price,
			})
		}
	}
	if len(entries) == 0 {
		return Snapshot{}, fmt.Errorf("poe2scout currencies for %q returned no usable price lines", league)
	}

	// Step 2: Best-effort fetch of Uniques/ByCategory; keep currency data if Uniques transiently fail.
	uniqueEndpoint := fmt.Sprintf("%s/%s/Leagues/%s/Uniques/ByCategory", c.baseURL, poe2ScoutRealm, escapedLeague)
	if rawUniques, err := c.getRawJSON(ctx, uniqueEndpoint); err == nil {
		if uniqueGroups, decErr := decodeScoutGroups(rawUniques, "Unique"); decErr == nil {
			for _, g := range uniqueGroups {
				cat := normalizeScoutUniqueCategory(scoutGroupName(g, "Unique"))
				for _, it := range g.Items {
					name := scoutItemName(it)
					price := resolveScoutPrice(it, rates)
					if name == "" || price <= 0 {
						continue
					}
					entries = append(entries, Entry{
						Name:         name,
						BaseType:     scoutItemBaseType(it),
						Category:     cat,
						ExaltedValue: price,
					})
				}
			}
		}
	}

	if ctx.Err() != nil {
		return Snapshot{}, ctx.Err()
	}

	// Pin Exalted Orb = 1.0 and ensure benchmark currencies are always present.
	entries = ensureBenchmarkCurrencies(entries, rates)

	return Snapshot{
		League:    league,
		Source:    "poe2scout",
		UpdatedAt: c.now().UTC(),
		Rates:     rates,
		Entries:   entries,
	}, nil
}

func (c *Poe2ScoutClient) getRawJSON(ctx context.Context, endpoint string) (json.RawMessage, error) {
	reqCtx, cancel := context.WithTimeout(ctx, perRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("http get %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status %d for %s", resp.StatusCode, endpoint)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxOverviewBodyBytes))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", endpoint, err)
	}
	if !json.Valid(data) {
		return nil, fmt.Errorf("invalid json payload from %s", endpoint)
	}
	return json.RawMessage(data), nil
}

// decodeScoutGroups defensively handles the JSON shapes used by poe2scout endpoints:
// 1. Array of category groups: [{"category":"Currency","items":[...]}]
// 2. Flat array of items: [{"text":"Divine Orb","currentPrice":120}]
// 3. Wrapped object: {"categories":[...]} or {"items":[...]}
// 4. Category-keyed dictionary: {"Currency":[...], "Fragments":[...]}
func decodeScoutGroups(raw json.RawMessage, defaultCategory string) ([]scoutCategoryGroup, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil, fmt.Errorf("empty payload")
	}

	if strings.HasPrefix(trimmed, "[") {
		var groups []scoutCategoryGroup
		if err := json.Unmarshal(raw, &groups); err == nil {
			for _, g := range groups {
				if len(g.Items) > 0 {
					return groups, nil
				}
			}
		}
		var flat []scoutItem
		if err := json.Unmarshal(raw, &flat); err == nil {
			return []scoutCategoryGroup{{Category: defaultCategory, Items: flat}}, nil
		}
		return nil, fmt.Errorf("unrecognized array shape")
	}

	var wrapped struct {
		Categories []scoutCategoryGroup `json:"categories"`
		Items      []scoutItem          `json:"items"`
	}
	if err := json.Unmarshal(raw, &wrapped); err == nil {
		if len(wrapped.Categories) > 0 {
			return wrapped.Categories, nil
		}
		if len(wrapped.Items) > 0 {
			return []scoutCategoryGroup{{Category: defaultCategory, Items: wrapped.Items}}, nil
		}
	}

	var byCat map[string][]scoutItem
	if err := json.Unmarshal(raw, &byCat); err == nil && len(byCat) > 0 {
		out := make([]scoutCategoryGroup, 0, len(byCat))
		for k, items := range byCat {
			out = append(out, scoutCategoryGroup{Category: k, Items: items})
		}
		return out, nil
	}

	return nil, fmt.Errorf("unrecognized object shape")
}

func scoutGroupName(g scoutCategoryGroup, fallback string) string {
	if s := strings.TrimSpace(g.Category); s != "" {
		return s
	}
	if s := strings.TrimSpace(g.GroupName); s != "" {
		return s
	}
	return fallback
}

// normalizeScoutUniqueCategory ensures Unique entries carry a "Unique" prefix so
// catalog.Service indexes them in uniquesByBase for unidentified Unique lookups.
func normalizeScoutUniqueCategory(cat string) string {
	if strings.HasPrefix(strings.ToLower(cat), "unique") {
		return cat
	}
	return "Unique" + cat
}

func scoutItemName(it scoutItem) string {
	if s := strings.TrimSpace(it.Name); s != "" {
		return s
	}
	return strings.TrimSpace(it.Text)
}

func scoutItemBaseType(it scoutItem) string {
	if s := strings.TrimSpace(it.BaseType); s != "" {
		return s
	}
	return strings.TrimSpace(it.Type)
}

func scoutExaltedBasePrice(it scoutItem) float64 {
	switch {
	case it.ExaltedValue > 0:
		return it.ExaltedValue
	case it.CurrentPrice > 0:
		return it.CurrentPrice
	case it.Price > 0:
		return it.Price
	case it.Value > 0:
		return it.Value
	default:
		return 0
	}
}

func resolveScoutPrice(it scoutItem, rates Rates) float64 {
	if v := scoutExaltedBasePrice(it); v > 0 {
		return v
	}
	if it.DivineValue > 0 && rates.ExaltedPerDivine > 0 {
		return it.DivineValue * rates.ExaltedPerDivine
	}
	if it.ChaosValue > 0 && rates.ExaltedPerChaos > 0 {
		return it.ChaosValue * rates.ExaltedPerChaos
	}
	return 0
}
