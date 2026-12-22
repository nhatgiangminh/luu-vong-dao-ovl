package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultPoeNinjaBaseURL = "https://poe.ninja"
	defaultUserAgent       = "luu-vong-dao-ovl/0.1 (+https://github.com/nhatgiangminh/luu-vong-dao-ovl)"
	maxOverviewBodyBytes   = 16 << 20 // 16 MiB defensive cap per overview response
	perRequestTimeout      = 8 * time.Second
	maxConcurrentFetches   = 4
)

// Provider fetches a normalized Price Catalog snapshot from an upstream market source.
// Kept behind an interface so Ticket #4 can plug in poe2scout fallback cleanly.
type Provider interface {
	Fetch(ctx context.Context, league string) (Snapshot, error)
}

var (
	secondaryExchangeTypes = []string{
		"Fragments",
		"Runes",
		"SoulCores",
		"Essences",
		"Ritual",
		"Breach",
		"UncutGems",
	}
	poeNinjaStashTypes = []string{
		"UniqueWeapons",
		"UniqueArmours",
		"UniqueAccessories",
		"UniqueFlasks",
		"UniqueJewels",
		"UniqueCharms",
		"UniqueTablets",
	}
)

// PoeNinjaClient fetches PoE2 exchange and stash overviews from poe.ninja.
type PoeNinjaClient struct {
	httpClient *http.Client
	baseURL    string
	now        func() time.Time
}

// NewPoeNinjaClient constructs a poe.ninja provider with safe HTTP defaults.
func NewPoeNinjaClient(httpClient *http.Client, baseURL string) *PoeNinjaClient {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: perRequestTimeout}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultPoeNinjaBaseURL
	}
	return &PoeNinjaClient{
		httpClient: httpClient,
		baseURL:    strings.TrimRight(baseURL, "/"),
		now:        time.Now,
	}
}

type exchangeOverviewResp struct {
	Core  exchangeCore    `json:"core"`
	Lines []exchangeLine  `json:"lines"`
	Items json.RawMessage `json:"items"`
}

type exchangeCore struct {
	Primary string             `json:"primary"`
	Rates   map[string]float64 `json:"rates"`
}

type exchangeLine struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	PrimaryValue float64 `json:"primaryValue"`
}

type exchangeItemMeta struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type stashOverviewResp struct {
	Lines []stashLine `json:"lines"`
}

type stashLine struct {
	Name         string  `json:"name"`
	BaseType     string  `json:"baseType"`
	ExaltedValue float64 `json:"exaltedValue"`
	DivineValue  float64 `json:"divineValue"`
	ChaosValue   float64 `json:"chaosValue"`
	PrimaryValue float64 `json:"primaryValue"`
}

// Fetch downloads the core Currency overview first to establish conversion rates, then
// fetches the remaining exchange and stash overviews concurrently with bounded parallelism.
// Fails if Currency fails or zero real entries are returned so a partial outage never wipes
// an existing local Price Catalog.
func (c *PoeNinjaClient) Fetch(ctx context.Context, league string) (Snapshot, error) {
	if strings.TrimSpace(league) == "" {
		return Snapshot{}, fmt.Errorf("league is required")
	}

	// Step 1: Fetch core Currency overview first — it is mandatory because it provides
	// the Exalted/Divine/Chaos cross-rates needed to normalize every other category.
	currencyEndpoint := c.exchangeURL(league, "Currency")
	var currencyPayload exchangeOverviewResp
	if err := c.getJSON(ctx, currencyEndpoint, &currencyPayload); err != nil {
		return Snapshot{}, fmt.Errorf("fetch poe.ninja Currency overview for %q: %w", league, err)
	}

	var rates Rates
	currencyNames := decodeExchangeItemNames(currencyPayload.Items)
	currencyExPerPrimary := extractRatesFromExchange(currencyPayload, currencyNames, &rates)
	primaryUnit := strings.ToLower(strings.TrimSpace(currencyPayload.Core.Primary))

	var entries []Entry
	if currencyExPerPrimary > 0 {
		entries = appendExchangeEntries(entries, "Currency", currencyPayload.Lines, currencyNames, currencyExPerPrimary)
	}
	if len(entries) == 0 {
		return Snapshot{}, fmt.Errorf("poe.ninja Currency overview for %q returned no usable price lines", league)
	}

	// Step 2: Fetch remaining exchange and stash overviews concurrently (bounded to 4 workers)
	// with per-request timeouts so 1-2 slow categories cannot stall or abort the entire sync.
	type fetchResult struct {
		entries []Entry
	}
	totalSecondary := len(secondaryExchangeTypes) + len(poeNinjaStashTypes)
	results := make([]fetchResult, totalSecondary)
	sem := make(chan struct{}, maxConcurrentFetches)
	var wg sync.WaitGroup

	// Dispatch secondary exchange categories.
	for i, overviewType := range secondaryExchangeTypes {
		idx, cat := i, overviewType
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			var payload exchangeOverviewResp
			if err := c.getJSON(ctx, c.exchangeURL(league, cat), &payload); err != nil {
				return
			}
			itemNames := decodeExchangeItemNames(payload.Items)
			// Work on a local copy of rates to stay lock-free; Currency already populated cross-rates.
			localRates := rates
			exPerPrimary := extractRatesFromExchange(payload, itemNames, &localRates)
			if exPerPrimary <= 0 {
				return
			}
			results[idx].entries = appendExchangeEntries(nil, cat, payload.Lines, itemNames, exPerPrimary)
		}()
	}

	// Dispatch stash categories (Uniques, Jewels, Charms, Tablets).
	offset := len(secondaryExchangeTypes)
	for i, overviewType := range poeNinjaStashTypes {
		idx, cat := offset+i, overviewType
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				return
			}

			var payload stashOverviewResp
			if err := c.getJSON(ctx, c.stashURL(league, cat), &payload); err != nil {
				return
			}
			var out []Entry
			for _, line := range payload.Lines {
				name := strings.TrimSpace(line.Name)
				if name == "" {
					continue
				}
				exVal := resolveStashExaltedValue(line, rates, primaryUnit)
				if exVal <= 0 {
					continue
				}
				out = append(out, Entry{
					Name:         name,
					BaseType:     strings.TrimSpace(line.BaseType),
					Category:     cat,
					ExaltedValue: exVal,
				})
			}
			results[idx].entries = out
		}()
	}

	wg.Wait()
	if ctx.Err() != nil {
		return Snapshot{}, ctx.Err()
	}

	// Merge worker results in deterministic category order.
	for _, r := range results {
		entries = append(entries, r.entries...)
	}

	// Ensure benchmark currencies exist in the index after verifying real entries were fetched.
	entries = ensureBenchmarkCurrencies(entries, rates)

	return Snapshot{
		League:    league,
		Source:    "poe.ninja",
		UpdatedAt: c.now().UTC(),
		Rates:     rates,
		Entries:   entries,
	}, nil
}

func (c *PoeNinjaClient) exchangeURL(league, overviewType string) string {
	return fmt.Sprintf(
		"%s/poe2/api/economy/exchange/current/overview?league=%s&type=%s",
		c.baseURL, url.QueryEscape(league), url.QueryEscape(overviewType),
	)
}

func (c *PoeNinjaClient) stashURL(league, overviewType string) string {
	return fmt.Sprintf(
		"%s/poe2/api/economy/stash/current/item/overview?league=%s&type=%s",
		c.baseURL, url.QueryEscape(league), url.QueryEscape(overviewType),
	)
}

func (c *PoeNinjaClient) getJSON(ctx context.Context, endpoint string, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, perRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("http get %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d for %s", resp.StatusCode, endpoint)
	}

	limited := io.LimitReader(resp.Body, maxOverviewBodyBytes)
	if err := json.NewDecoder(limited).Decode(out); err != nil {
		return fmt.Errorf("decode %s: %w", endpoint, err)
	}
	return nil
}

func appendExchangeEntries(dst []Entry, category string, lines []exchangeLine, itemNames map[string]string, exPerPrimary float64) []Entry {
	for _, line := range lines {
		name := resolveExchangeLineName(line, itemNames)
		if name == "" || line.PrimaryValue <= 0 {
			continue
		}
		dst = append(dst, Entry{
			Name:         name,
			Category:     category,
			ExaltedValue: line.PrimaryValue * exPerPrimary,
		})
	}
	return dst
}

// decodeExchangeItemNames defensively supports both array and map encodings of poe.ninja's "items" field.
func decodeExchangeItemNames(raw json.RawMessage) map[string]string {
	names := make(map[string]string)
	if len(raw) == 0 {
		return names
	}

	// Attempt array form first: [{"id": "divine", "name": "Divine Orb"}, ...].
	var list []exchangeItemMeta
	if err := json.Unmarshal(raw, &list); err == nil {
		for _, item := range list {
			if item.ID != "" && item.Name != "" {
				names[item.ID] = item.Name
			}
		}
		return names
	}

	// Fallback to map form: {"divine": {"id": "divine", "name": "Divine Orb"}}.
	var dict map[string]exchangeItemMeta
	if err := json.Unmarshal(raw, &dict); err == nil {
		for k, item := range dict {
			if item.Name != "" {
				names[k] = item.Name
				if item.ID != "" {
					names[item.ID] = item.Name
				}
			}
		}
	}
	return names
}

func resolveExchangeLineName(line exchangeLine, itemNames map[string]string) string {
	if name := strings.TrimSpace(line.Name); name != "" {
		return name
	}
	if name := strings.TrimSpace(itemNames[line.ID]); name != "" {
		return name
	}
	return ""
}

// extractRatesFromExchange updates cross-currency rates and returns how many Exalted Orbs
// equal 1 unit of payload.Core.Primary (returning 0 if a non-Exalted primary cannot be converted).
func extractRatesFromExchange(payload exchangeOverviewResp, itemNames map[string]string, rates *Rates) float64 {
	primary := strings.ToLower(strings.TrimSpace(payload.Core.Primary))

	// Read direct rates from core.rates (expressed as units of target currency per 1 primary currency).
	exRate := lookupRate(payload.Core.Rates, "exalted")
	divRate := lookupRate(payload.Core.Rates, "divine")
	chaosRate := lookupRate(payload.Core.Rates, "chaos")

	// Also inspect line entries for Divine Orb, Exalted Orb, and Chaos Orb as a fallback.
	var divineInPrimary, exaltedInPrimary, chaosInPrimary float64
	for _, line := range payload.Lines {
		if line.PrimaryValue <= 0 {
			continue
		}
		switch strings.ToLower(resolveExchangeLineName(line, itemNames)) {
		case "divine orb":
			divineInPrimary = line.PrimaryValue
		case "exalted orb":
			exaltedInPrimary = line.PrimaryValue
		case "chaos orb":
			chaosInPrimary = line.PrimaryValue
		}
	}

	// Step 1: Resolve how many Exalted Orbs equal 1 unit of this overview's primary currency.
	var exPerPrimary float64
	switch primary {
	case "divine":
		if exRate > 0 {
			exPerPrimary = exRate
		} else if exaltedInPrimary > 0 {
			exPerPrimary = 1.0 / exaltedInPrimary
		} else if rates.ExaltedPerDivine > 0 {
			// Follow-up overview omitted core.rates; reuse rate learned from Currency overview.
			exPerPrimary = rates.ExaltedPerDivine
		}
		if exPerPrimary > 0 && rates.ExaltedPerDivine == 0 {
			rates.ExaltedPerDivine = exPerPrimary
		}
	case "chaos":
		if exRate > 0 {
			exPerPrimary = exRate
		} else if exaltedInPrimary > 0 {
			exPerPrimary = 1.0 / exaltedInPrimary
		} else if rates.ExaltedPerChaos > 0 {
			exPerPrimary = rates.ExaltedPerChaos
		}
		if exPerPrimary > 0 && rates.ExaltedPerChaos == 0 {
			rates.ExaltedPerChaos = exPerPrimary
		}
	default: // "exalted" or unspecified
		exPerPrimary = 1.0
	}

	if exPerPrimary <= 0 {
		return 0
	}

	// Step 2: Populate any missing Divine/Chaos rates in Exalted Orbs regardless of primary currency.
	if rates.ExaltedPerDivine == 0 {
		if divineInPrimary > 0 {
			rates.ExaltedPerDivine = divineInPrimary * exPerPrimary
		} else if divRate > 0 {
			rates.ExaltedPerDivine = exPerPrimary / divRate
		}
	}
	if rates.ExaltedPerChaos == 0 {
		if chaosInPrimary > 0 {
			rates.ExaltedPerChaos = chaosInPrimary * exPerPrimary
		} else if chaosRate > 0 {
			rates.ExaltedPerChaos = exPerPrimary / chaosRate
		}
	}
	return exPerPrimary
}

func lookupRate(m map[string]float64, key string) float64 {
	for k, v := range m {
		if strings.EqualFold(k, key) && v > 0 {
			return v
		}
	}
	return 0
}

func resolveStashExaltedValue(line stashLine, rates Rates, primaryUnit string) float64 {
	if line.ExaltedValue > 0 {
		return line.ExaltedValue
	}
	if line.DivineValue > 0 && rates.ExaltedPerDivine > 0 {
		return line.DivineValue * rates.ExaltedPerDivine
	}
	if line.ChaosValue > 0 && rates.ExaltedPerChaos > 0 {
		return line.ChaosValue * rates.ExaltedPerChaos
	}
	if line.PrimaryValue > 0 {
		switch primaryUnit {
		case "divine":
			if rates.ExaltedPerDivine > 0 {
				return line.PrimaryValue * rates.ExaltedPerDivine
			}
		case "chaos":
			if rates.ExaltedPerChaos > 0 {
				return line.PrimaryValue * rates.ExaltedPerChaos
			}
		default:
			return line.PrimaryValue
		}
	}
	return 0
}

func ensureBenchmarkCurrencies(entries []Entry, rates Rates) []Entry {
	has := make(map[string]bool, len(entries))
	for i := range entries {
		key := strings.ToLower(entries[i].Name)
		has[key] = true
		// Pin Exalted Orb to exact 1.0 so rounded poe.ninja primaryValues (e.g., 0.0083 * 120 = 0.996)
		// or IEEE-754 drift never drop 1 Exalted Orb below 1.0 ex or skew stack totals.
		if key == "exalted orb" {
			entries[i].ExaltedValue = 1.0
		}
	}
	if !has["exalted orb"] {
		entries = append(entries, Entry{Name: "Exalted Orb", Category: "Currency", ExaltedValue: 1.0})
	}
	if !has["divine orb"] && rates.ExaltedPerDivine > 0 {
		entries = append(entries, Entry{Name: "Divine Orb", Category: "Currency", ExaltedValue: rates.ExaltedPerDivine})
	}
	if !has["chaos orb"] && rates.ExaltedPerChaos > 0 {
		entries = append(entries, Entry{Name: "Chaos Orb", Category: "Currency", ExaltedValue: rates.ExaltedPerChaos})
	}
	return entries
}
