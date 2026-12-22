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
	defaultPoeNinjaBaseURL = "https://poe.ninja"
	defaultUserAgent       = "luu-vong-dao-ovl/0.1 (+https://github.com/nhatgiangminh/luu-vong-dao-ovl)"
	maxOverviewBodyBytes   = 16 << 20 // 16 MiB defensive cap per overview response
)

// Provider fetches a normalized Price Catalog snapshot from an upstream market source.
// Kept behind an interface so Ticket #4 can plug in poe2scout fallback cleanly.
type Provider interface {
	Fetch(ctx context.Context, league string) (Snapshot, error)
}

var (
	poeNinjaExchangeTypes = []string{
		"Currency",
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
		httpClient = &http.Client{Timeout: 15 * time.Second}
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

// Fetch downloads all configured PoE2 exchange and stash overviews for league and
// normalizes every item valuation into Exalted Orbs.
func (c *PoeNinjaClient) Fetch(ctx context.Context, league string) (Snapshot, error) {
	if strings.TrimSpace(league) == "" {
		return Snapshot{}, fmt.Errorf("league is required")
	}

	var (
		entries       []Entry
		rates         Rates
		primaryUnit   string
		successCount  int
		lastErr       error
	)

	// Step 1: Fetch exchange overviews (Currency first so cross-currency rates are known early).
	for _, overviewType := range poeNinjaExchangeTypes {
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		endpoint := fmt.Sprintf(
			"%s/poe2/api/economy/exchange/current/overview?league=%s&type=%s",
			c.baseURL, url.QueryEscape(league), url.QueryEscape(overviewType),
		)

		var payload exchangeOverviewResp
		if err := c.getJSON(ctx, endpoint, &payload); err != nil {
			lastErr = err
			continue
		}
		successCount++

		// Resolve cross-currency conversion ratios from the Currency core block.
		itemNames := decodeExchangeItemNames(payload.Items)
		exPerPrimary := extractRatesFromExchange(payload, itemNames, &rates)
		if overviewType == "Currency" && payload.Core.Primary != "" {
			primaryUnit = strings.ToLower(payload.Core.Primary)
		}

		for _, line := range payload.Lines {
			name := resolveExchangeLineName(line, itemNames)
			if name == "" || line.PrimaryValue <= 0 {
				continue
			}
			entries = append(entries, Entry{
				Name:         name,
				Category:     overviewType,
				ExaltedValue: line.PrimaryValue * exPerPrimary,
			})
		}
	}

	// Ensure core benchmark currencies always resolve cleanly even when poe.ninja omits the
	// primary reference currency from its own lines array.
	entries = ensureBenchmarkCurrencies(entries, rates)

	// Step 2: Fetch stash overviews for Unique equipment, jewels, charms, and tablets.
	for _, overviewType := range poeNinjaStashTypes {
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		endpoint := fmt.Sprintf(
			"%s/poe2/api/economy/stash/current/item/overview?league=%s&type=%s",
			c.baseURL, url.QueryEscape(league), url.QueryEscape(overviewType),
		)

		var payload stashOverviewResp
		if err := c.getJSON(ctx, endpoint, &payload); err != nil {
			lastErr = err
			continue
		}
		successCount++

		for _, line := range payload.Lines {
			name := strings.TrimSpace(line.Name)
			if name == "" {
				continue
			}
			exVal := resolveStashExaltedValue(line, rates, primaryUnit)
			if exVal <= 0 {
				continue
			}
			entries = append(entries, Entry{
				Name:         name,
				BaseType:     strings.TrimSpace(line.BaseType),
				Category:     overviewType,
				ExaltedValue: exVal,
			})
		}
	}

	if successCount == 0 {
		if lastErr == nil {
			lastErr = fmt.Errorf("no overviews returned")
		}
		return Snapshot{}, fmt.Errorf("fetch poe.ninja catalog for %q: %w", league, lastErr)
	}

	return Snapshot{
		League:    league,
		Source:    "poe.ninja",
		UpdatedAt: c.now().UTC(),
		Rates:     rates,
		Entries:   entries,
	}, nil
}

func (c *PoeNinjaClient) getJSON(ctx context.Context, endpoint string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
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
// equal 1 unit of payload.Core.Primary (defaulting to 1.0 when primary is Exalted or unknown).
func extractRatesFromExchange(payload exchangeOverviewResp, itemNames map[string]string, rates *Rates) float64 {
	primary := strings.ToLower(strings.TrimSpace(payload.Core.Primary))

	// Read direct values from core.rates if present (poe.ninja expresses rates relative to primary).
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

	// Determine how many Exalted Orbs equal 1 primary currency unit.
	exPerPrimary := 1.0
	switch primary {
	case "divine":
		if exRate > 0 {
			exPerPrimary = exRate
		} else if exaltedInPrimary > 0 {
			exPerPrimary = 1.0 / exaltedInPrimary
		}
		if exPerPrimary > 0 && rates.ExaltedPerDivine == 0 {
			rates.ExaltedPerDivine = exPerPrimary
		}
	case "chaos":
		if exRate > 0 {
			exPerPrimary = exRate
		} else if exaltedInPrimary > 0 {
			exPerPrimary = 1.0 / exaltedInPrimary
		}
		if exPerPrimary > 0 && rates.ExaltedPerChaos == 0 {
			rates.ExaltedPerChaos = exPerPrimary
		}
	default: // "exalted" or unspecified
		exPerPrimary = 1.0
	}

	// Populate missing Divine and Chaos ratios expressed in Exalted Orbs.
	if rates.ExaltedPerDivine == 0 {
		if divineInPrimary > 0 {
			rates.ExaltedPerDivine = divineInPrimary * exPerPrimary
		} else if divRate > 0 && primary == "exalted" {
			// core.rates["divine"] is how many divines equal 1 primary (exalted), so invert it.
			rates.ExaltedPerDivine = 1.0 / divRate
		}
	}
	if rates.ExaltedPerChaos == 0 {
		if chaosInPrimary > 0 {
			rates.ExaltedPerChaos = chaosInPrimary * exPerPrimary
		} else if chaosRate > 0 && primary == "exalted" {
			rates.ExaltedPerChaos = 1.0 / chaosRate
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
	for _, e := range entries {
		has[strings.ToLower(e.Name)] = true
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
