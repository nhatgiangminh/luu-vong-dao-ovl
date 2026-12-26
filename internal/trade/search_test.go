package trade_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/trade"
)

func f64Ptr(v float64) *float64 { return &v }
func intPtr(v int) *int         { return &v }

func TestBuildSearchPayloadMapsModsNormalizedStatsAndMetadata(t *testing.T) {
	dir := t.TempDir()
	meta := trade.NewMetadataService(dir, &stubTransport{handler: sampleMetadataHandler}, nil)
	if _, err := meta.Sync(context.Background()); err != nil {
		t.Fatalf("meta.Sync failed: %v", err)
	}

	input := trade.GearSearchInput{
		BaseType:      "Gothic Quarterstaff",
		MatchBaseType: true,
		ItemClass:     "Quarterstaves",
		ItemLevel:     intPtr(81),
		Sockets:       intPtr(2),
		Corrupted:     "no",
		TotalDPS:      &trade.BoundFilter{Min: f64Ptr(420)},
		PhysicalDPS:   &trade.BoundFilter{Min: f64Ptr(320), Max: f64Ptr(450)},
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: f64Ptr(38), Max: f64Ptr(42)},
			{Kind: item.ModExplicit, Text: "Some Unknown Future Mod", Min: f64Ptr(10)},
		},
	}

	payload, skipped, err := trade.BuildSearchPayload(input, meta, trade.StatusSecurable)
	if err != nil {
		t.Fatalf("BuildSearchPayload failed: %v", err)
	}
	if payload.Query.Status.Option != trade.StatusSecurable {
		t.Fatalf("expected securable status, got %q", payload.Query.Status.Option)
	}
	if payload.Query.Type != "Gothic Quarterstaff" {
		t.Fatalf("expected BaseType Gothic Quarterstaff, got %q", payload.Query.Type)
	}
	if payload.Query.Filters.TypeFilters.Filters.Category.Option != "weapon.warstaff" {
		t.Fatalf("expected weapon.warstaff category, got %+v", payload.Query.Filters.TypeFilters)
	}
	if payload.Query.Filters.TypeFilters.Filters.Rarity.Option != "nonunique" {
		t.Fatalf("expected nonunique rarity, got %+v", payload.Query.Filters.TypeFilters)
	}
	if payload.Query.Filters.EquipmentFilters == nil ||
		*payload.Query.Filters.EquipmentFilters.Filters.DPS.Min != 420 ||
		*payload.Query.Filters.EquipmentFilters.Filters.PDPS.Min != 320 ||
		*payload.Query.Filters.EquipmentFilters.Filters.PDPS.Max != 450 ||
		*payload.Query.Filters.EquipmentFilters.Filters.RuneSockets.Min != 2 {
		t.Fatalf("unexpected equipment_filters: %+v", payload.Query.Filters.EquipmentFilters)
	}
	if payload.Query.Filters.MiscFilters == nil ||
		*payload.Query.Filters.MiscFilters.Filters.ItemLevel.Min != 81 ||
		payload.Query.Filters.MiscFilters.Filters.Corrupted.Option != "false" {
		t.Fatalf("unexpected misc_filters: %+v", payload.Query.Filters.MiscFilters)
	}
	if len(payload.Query.Stats) != 1 || len(payload.Query.Stats[0].Filters) != 1 {
		t.Fatalf("expected 1 resolved stat filter, got %+v", payload.Query.Stats)
	}
	gotStat := payload.Query.Stats[0].Filters[0]
	if gotStat.ID != "explicit.stat_lightning_res" || *gotStat.Value.Min != 38 || *gotStat.Value.Max != 42 {
		t.Fatalf("unexpected stat filter entry: %+v", gotStat)
	}
	if len(skipped) != 1 || skipped[0] != "Some Unknown Future Mod" {
		t.Fatalf("expected 1 skipped mod, got %v", skipped)
	}

	// Reject inverted min > max bounds cleanly.
	invalid := trade.GearSearchInput{
		Stats: []trade.StatFilterInput{
			{StatID: "explicit.stat_lightning_res", Text: "Lightning Res", Min: f64Ptr(50), Max: f64Ptr(30)},
		},
	}
	if _, _, err := trade.BuildSearchPayload(invalid, meta, trade.StatusSecurable); err == nil {
		t.Fatalf("expected error for min > max bound")
	}

	// Unresolved checked modifiers must still fail even when default Corrupted:"no" is set.
	allUnresolved := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "Completely Unknown Mod"},
		},
	}
	if _, _, err := trade.BuildSearchPayload(allUnresolved, meta, trade.StatusSecurable); err == nil {
		t.Fatalf("expected unresolved-mods error even when Corrupted:no is set")
	}

	// Magic item with MatchBaseType extracts canonical base type ("Sapphire Ring") from affix-decorated title,
	// and omits query.type when no canonical base matches rather than sending the raw Magic title.
	magicKnown := trade.GearSearchInput{
		Rarity:        "Magic",
		ItemClass:     "Rings",
		BaseType:      "Sanguine Sapphire Ring of the Tempest",
		MatchBaseType: true,
	}
	magicPayload, _, err := trade.BuildSearchPayload(magicKnown, meta, trade.StatusSecurable)
	if err != nil {
		t.Fatalf("BuildSearchPayload magic known base failed: %v", err)
	}
	if magicPayload.Query.Type != "Sapphire Ring" {
		t.Fatalf("expected canonical Magic base type Sapphire Ring, got %q", magicPayload.Query.Type)
	}

	magicUnknown := trade.GearSearchInput{
		Rarity:        "Magic",
		ItemClass:     "Rings",
		BaseType:      "Arcane Unlisted Band of Speed",
		MatchBaseType: true,
	}
	magicUnknownPayload, _, err := trade.BuildSearchPayload(magicUnknown, meta, trade.StatusSecurable)
	if err != nil {
		t.Fatalf("BuildSearchPayload magic unknown base failed: %v", err)
	}
	if magicUnknownPayload.Query.Type != "" {
		t.Fatalf("expected empty query.type for unmapped Magic title, got %q", magicUnknownPayload.Query.Type)
	}

	// Prefix containing base name as a substring ("Blistering Ring") must still match standalone word "Ring".
	magicSubstr := trade.GearSearchInput{
		Rarity:        "Magic",
		ItemClass:     "Rings",
		BaseType:      "Blistering Ring",
		MatchBaseType: true,
	}
	magicSubstrPayload, _, err := trade.BuildSearchPayload(magicSubstr, meta, trade.StatusSecurable)
	if err != nil {
		t.Fatalf("BuildSearchPayload Blistering Ring failed: %v", err)
	}
	if magicSubstrPayload.Query.Type != "Ring" {
		t.Fatalf("expected Blistering Ring -> Ring, got %q", magicSubstrPayload.Query.Type)
	}

	// Polarity-swapped reduced/less mods mapped to increased/more Trade2 stats negate and swap bounds.
	polarityInput := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "12% reduced Attribute Requirements", Min: f64Ptr(10)},
			{StatID: "explicit.stat_attr_req", Kind: item.ModExplicit, Text: "12% reduced Attribute Requirements", Min: f64Ptr(10), Max: f64Ptr(14)},
		},
	}
	polarityPayload, _, err := trade.BuildSearchPayload(polarityInput, meta, trade.StatusSecurable)
	if err != nil {
		t.Fatalf("BuildSearchPayload polarity swap failed: %v", err)
	}
	filters := polarityPayload.Query.Stats[0].Filters
	if len(filters) != 2 {
		t.Fatalf("expected 2 polarity-swapped filters, got %+v", filters)
	}
	if filters[0].Value.Min != nil || filters[0].Value.Max == nil || *filters[0].Value.Max != -10 {
		t.Fatalf("expected min:10 -> max:-10, got %+v", filters[0].Value)
	}
	if filters[1].Value.Min == nil || *filters[1].Value.Min != -14 || filters[1].Value.Max == nil || *filters[1].Value.Max != -10 {
		t.Fatalf("expected [10,14] -> [-14,-10], got %+v", filters[1].Value)
	}
}

func TestSearchClientBatchesFetchAndFallsBackFromSecurable(t *testing.T) {
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)

	t.Run("batches 15 IDs into 10 + 5 fetch calls", func(t *testing.T) {
		var fetchBatchSizes []int
		tr := &stubTransport{
			handler: func(req trade.Request) (trade.Response, error) {
				if req.Headers["User-Agent"] != trade.UserAgent {
					t.Errorf("missing User-Agent on %s", req.Path)
				}
				switch {
				case strings.HasPrefix(req.Path, "/api/trade2/search/poe2/"):
					ids := make([]string, 15)
					for i := range ids {
						ids[i] = fmt.Sprintf("id-%d", i+1)
					}
					body, _ := json.Marshal(map[string]any{"id": "q-15", "result": ids, "total": 42})
					return trade.Response{StatusCode: http.StatusOK, Body: body}, nil
				case strings.HasPrefix(req.Path, "/api/trade2/fetch/"):
					idPart := strings.TrimPrefix(req.Path, "/api/trade2/fetch/")
					idPart = strings.Split(idPart, "?")[0]
					ids := strings.Split(idPart, ",")
					fetchBatchSizes = append(fetchBatchSizes, len(ids))
					results := make([]map[string]any, 0, len(ids))
					for _, id := range ids {
						results = append(results, map[string]any{
							"id": id,
							"listing": map[string]any{
								"method":  "securable",
								"indexed": now.Add(-10 * time.Minute).Format(time.RFC3339),
								"account": map[string]any{"name": "seller_" + id},
								"price":   map[string]any{"amount": 50, "currency": "exalted"},
							},
							"item": map[string]any{"name": "Bramble Pillar", "baseType": "Gothic Quarterstaff", "ilvl": 81},
						})
					}
					body, _ := json.Marshal(map[string]any{"result": results})
					return trade.Response{StatusCode: http.StatusOK, Body: body}, nil
				default:
					return trade.Response{StatusCode: http.StatusNotFound}, nil
				}
			},
		}

		client := trade.NewSearchClient(tr, nil)
		res, err := client.Search(context.Background(), "Dawn of the Hunt", trade.GearSearchInput{ItemClass: "Quarterstaves"})
		if err != nil {
			t.Fatalf("Search failed: %v", err)
		}
		if len(fetchBatchSizes) != 2 || fetchBatchSizes[0] != 10 || fetchBatchSizes[1] != 5 {
			t.Fatalf("expected batched fetch sizes [10 5], got %v", fetchBatchSizes)
		}
		if len(res.Listings) != 15 || !res.InstantBuyoutOnly || res.TotalMatches != 42 {
			t.Fatalf("unexpected SearchResult: listings=%d buyoutOnly=%v total=%d", len(res.Listings), res.InstantBuyoutOnly, res.TotalMatches)
		}
		wantURL := "https://www.pathofexile.com/trade2/search/poe2/Dawn%20of%20the%20Hunt/q-15"
		if res.SearchURL != wantURL {
			t.Fatalf("SearchURL = %q, want %q", res.SearchURL, wantURL)
		}
	})

	t.Run("falls back to available when securable returns 0", func(t *testing.T) {
		var seenStatuses []string
		tr := &stubTransport{
			handler: func(req trade.Request) (trade.Response, error) {
				if strings.HasPrefix(req.Path, "/api/trade2/search/poe2/") {
					var p trade.SearchPayload
					_ = json.Unmarshal(req.Body, &p)
					seenStatuses = append(seenStatuses, p.Query.Status.Option)
					if p.Query.Status.Option == trade.StatusSecurable {
						return trade.Response{StatusCode: http.StatusOK, Body: []byte(`{"id":"q-empty","result":[],"total":0}`)}, nil
					}
					return trade.Response{StatusCode: http.StatusOK, Body: []byte(`{"id":"q-fallback","result":["id-1"],"total":1}`)}, nil
				}
				return trade.Response{
					StatusCode: http.StatusOK,
					Body: []byte(`{"result":[{"id":"id-1","listing":{"indexed":"2026-12-23T13:30:00Z","account":{"name":"w1"},"price":{"amount":2,"currency":"divine"}},"item":{"baseType":"Breach Ring","ilvl":82}}]}`),
				}, nil
			},
		}

		client := trade.NewSearchClient(tr, nil)
		res, err := client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"})
		if err != nil {
			t.Fatalf("Search fallback failed: %v", err)
		}
		if len(seenStatuses) != 2 || seenStatuses[0] != trade.StatusSecurable || seenStatuses[1] != trade.StatusAvailable {
			t.Fatalf("expected securable -> available fallback, got %v", seenStatuses)
		}
		if res.InstantBuyoutOnly || res.SearchID != "q-fallback" || len(res.Listings) != 1 {
			t.Fatalf("unexpected fallback result: %+v", res)
		}
	})
}

func TestSummarizeListingsPrioritizesBuyoutTrimsOutliersAndConvertsCurrency(t *testing.T) {
	now := time.Date(2026, 12, 23, 14, 0, 0, 0, time.UTC)
	rates := catalog.Rates{
		ExaltedPerDivine: 120,
		ExaltedPerChaos:  0.5, // 2 chaos per 1 exalted
	}
	extra := func(name string) (float64, bool) {
		if name == "Orb of Annulment" {
			return 20, true
		}
		return 0, false
	}

	// 12 Instant Buyout listings (including 1 low price-fixer at 1 ex and 1 extreme high troll at 500 div)
	// plus 2 whisper-only listings that should be ignored because Instant Buyout pool has >= 3 entries.
	listings := []trade.RawListing{
		{ID: "fixer", Amount: 1, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-2 * time.Minute)},
		{ID: "b1", Amount: 100, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-5 * time.Minute)},
		{ID: "b2", Amount: 220, Currency: "chaos", InstantBuyout: true, IndexedAt: now.Add(-15 * time.Minute)}, // 110 ex
		{ID: "b3", Amount: 1, Currency: "divine", InstantBuyout: true, IndexedAt: now.Add(-45 * time.Minute)},   // 120 ex
		{ID: "b4", Amount: 6, Currency: "annul", InstantBuyout: true, IndexedAt: now.Add(-2 * time.Hour)},       // 120 ex
		{ID: "b5", Amount: 125, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-3 * time.Hour)},
		{ID: "b6", Amount: 130, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-4 * time.Hour)},
		{ID: "b7", Amount: 135, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-5 * time.Hour)},
		{ID: "b8", Amount: 140, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-6 * time.Hour)},
		{ID: "b9", Amount: 145, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-26 * time.Hour)},
		{ID: "b10", Amount: 150, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-72 * time.Hour)},
		{ID: "troll", Amount: 500, Currency: "divine", InstantBuyout: true, IndexedAt: now.Add(-1 * time.Minute)},
		{ID: "whisper1", Amount: 5, Currency: "exalted", InstantBuyout: false, IndexedAt: now.Add(-1 * time.Minute)},
		{ID: "whisper2", Amount: 5, Currency: "exalted", InstantBuyout: false, IndexedAt: now.Add(-1 * time.Minute)},
	}

	res := trade.SearchResult{
		SearchID:     "q-val",
		SearchURL:    trade.TradeWebSearchURL("Dawn of the Hunt", "q-val"),
		League:       "Dawn of the Hunt",
		TotalMatches: 14,
		Listings:     listings,
	}

	// Auto Display Currency: median is 127.5 ex -> >= 120 ex -> formatted in Divine ("1.06 div").
	summary := trade.SummarizeListings(res, rates, "auto", extra, now)
	if !summary.InstantBuyoutOnly {
		t.Fatalf("expected InstantBuyoutOnly=true when buyout pool has >=3 entries")
	}
	if summary.TrimmedOutliers != 2 {
		t.Fatalf("expected 2 trimmed outliers (1 ex fixer + 500 div troll), got %d", summary.TrimmedOutliers)
	}
	if summary.MedianPrice != "1.06 div" || summary.Currency != "divine" {
		t.Fatalf("unexpected median in auto currency: primary=%q currency=%q", summary.MedianPrice, summary.Currency)
	}
	if summary.PercentileBand == "" || !strings.Contains(summary.PercentileBand, "–") {
		t.Fatalf("expected 25th-75th percentile band, got %q", summary.PercentileBand)
	}
	if len(summary.Listings) != 10 {
		t.Fatalf("expected top 10 cleaned listings, got %d", len(summary.Listings))
	}
	if summary.Listings[0].Age != "5m ago" {
		t.Fatalf("expected first cleaned listing (100 ex) age 5m ago, got %q", summary.Listings[0].Age)
	}
	if summary.Listings[9].Age != "3d ago" {
		t.Fatalf("expected 10th cleaned listing (150 ex) age 3d ago, got %q", summary.Listings[9].Age)
	}

	// Chaos Display Currency preference converts median cleanly to Chaos Orbs (127.5 / 0.5 = 255 chaos).
	chaosSummary := trade.SummarizeListings(res, rates, "chaos", extra, now)
	if chaosSummary.MedianPrice != "255 chaos" || chaosSummary.Currency != "chaos" {
		t.Fatalf("unexpected chaos display currency median: %+v", chaosSummary)
	}

	// Flat market (IQR == 0): legitimate slightly-cheaper listing (45 ex) must be kept alongside 50 ex cluster,
	// while a blatant price-fixer (5 ex) and troll (500 ex) are still trimmed.
	flatRes := trade.SearchResult{
		SearchID:     "q-flat",
		SearchURL:    trade.TradeWebSearchURL("Standard", "q-flat"),
		League:       "Standard",
		TotalMatches: 9,
		Listings: []trade.RawListing{
			{ID: "f0", Amount: 5, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-1 * time.Minute)},
			{ID: "f1", Amount: 45, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-2 * time.Minute)},
			{ID: "f2", Amount: 50, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-3 * time.Minute)},
			{ID: "f3", Amount: 50, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-4 * time.Minute)},
			{ID: "f4", Amount: 50, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-5 * time.Minute)},
			{ID: "f5", Amount: 50, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-6 * time.Minute)},
			{ID: "f6", Amount: 50, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-7 * time.Minute)},
			{ID: "f7", Amount: 55, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-8 * time.Minute)},
			{ID: "f8", Amount: 500, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-9 * time.Minute)},
		},
	}
	flatSummary := trade.SummarizeListings(flatRes, rates, "exalted", nil, now)
	if flatSummary.TrimmedOutliers != 2 || len(flatSummary.Listings) != 7 || flatSummary.Listings[0].PricePrimary != "45 ex" {
		t.Fatalf("flat market over-trimmed legitimate cheaper buyout: trimmed=%d listings=%+v", flatSummary.TrimmedOutliers, flatSummary.Listings)
	}

	// Missing exchange rates (unsynced Price Catalog): Divine listings are reported in UnconvertedCount
	// rather than silently vanishing behind a lone Exalted listing.
	mixedRes := trade.SearchResult{
		SearchID:     "q-mixed",
		SearchURL:    trade.TradeWebSearchURL("Standard", "q-mixed"),
		League:       "Standard",
		TotalMatches: 3,
		Listings: []trade.RawListing{
			{ID: "m1", Amount: 5, Currency: "exalted", InstantBuyout: true, IndexedAt: now.Add(-1 * time.Minute)},
			{ID: "m2", Amount: 2, Currency: "divine", InstantBuyout: true, IndexedAt: now.Add(-2 * time.Minute)},
			{ID: "m3", Amount: 3, Currency: "divine", InstantBuyout: true, IndexedAt: now.Add(-3 * time.Minute)},
		},
	}
	mixedSummary := trade.SummarizeListings(mixedRes, catalog.Rates{}, "auto", nil, now)
	if mixedSummary.UnconvertedCount != 2 || len(mixedSummary.Listings) != 1 {
		t.Fatalf("expected UnconvertedCount=2 with unsynced rates, got %+v", mixedSummary)
	}
}

func TestIsOfficialTradeWebURL(t *testing.T) {
	valid := trade.TradeWebSearchURL("Dawn of the Hunt", "AbC123_xy")
	if !trade.IsOfficialTradeWebURL(valid) {
		t.Fatalf("expected valid official trade url: %q", valid)
	}
	for _, bad := range []string{
		"",
		"http://www.pathofexile.com/trade2/search/poe2/Standard/abc",
		"https://evil.example/trade2/search/poe2/Standard/abc",
		"https://user@www.pathofexile.com/trade2/search/poe2/Standard/abc",
		"https://www.pathofexile.com/trade2/search/poe2/../account",
		"https://www.pathofexile.com/trade2/search/poe2/Standard/abc?extra=1",
		"https://www.pathofexile.com/trade2/search/poe2/Standard/abc#frag",
		"https://www.pathofexile.com/trade2/search/poe2/Standard/",
		"https://www.pathofexile.com/trade2/search/poe2/Dawn of the Hunt/abc",
		"file:///C:/Windows/System32/cmd.exe",
	} {
		if trade.IsOfficialTradeWebURL(bad) {
			t.Errorf("expected IsOfficialTradeWebURL(%q) = false", bad)
		}
	}
}

func TestResolveStatIDForSlotAndSearchPayload(t *testing.T) {
	meta := trade.NewMetadataService(t.TempDir(), &stubTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			headers := map[string]string{"content-type": "application/json"}
			switch req.Path {
			case trade.PathLeagues:
				return trade.Response{StatusCode: http.StatusOK, Headers: headers, Body: []byte(`{"result":[{"id":"Standard","text":"Standard","realm":"poe2"}]}`)}, nil
			case trade.PathItems:
				return trade.Response{StatusCode: http.StatusOK, Headers: headers, Body: []byte(`{"result":[{"label":"Armour","entries":[{"type":"Silk Robe","text":"Silk Robe"}]}]}`)}, nil
			case trade.PathStats:
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers:    headers,
					Body: []byte(`{
						"result": [
							{
								"label": "Explicit",
								"entries": [
									{"id": "explicit.stat_ar_global", "text": "# to Armour", "type": "explicit"},
									{"id": "explicit.stat_ar_local", "text": "# to Armour (Local)", "type": "explicit"},
									{"id": "explicit.stat_ar_pct_global", "text": "#% increased Armour", "type": "explicit"},
									{"id": "explicit.stat_ar_pct_local", "text": "#% increased Armour (Local)", "type": "explicit"},
									{"id": "explicit.stat_ev_global", "text": "# to Evasion Rating", "type": "explicit"},
									{"id": "explicit.stat_ev_local", "text": "# to Evasion Rating (Local)", "type": "explicit"},
									{"id": "explicit.stat_ev_pct_global", "text": "#% increased Evasion Rating", "type": "explicit"},
									{"id": "explicit.stat_ev_pct_local", "text": "#% increased Evasion Rating (Local)", "type": "explicit"},
									{"id": "explicit.stat_es_global", "text": "# to maximum Energy Shield", "type": "explicit"},
									{"id": "explicit.stat_es_local", "text": "# to maximum Energy Shield (Local)", "type": "explicit"},
									{"id": "explicit.stat_block_global", "text": "#% increased Block chance", "type": "explicit"},
									{"id": "explicit.stat_block_local", "text": "#% increased Block chance (Local)", "type": "explicit"},
									{"id": "explicit.stat_as_global", "text": "#% increased Attack Speed", "type": "explicit"},
									{"id": "explicit.stat_as_local", "text": "#% increased Attack Speed (Local)", "type": "explicit"},
									{"id": "explicit.stat_acc_global", "text": "# to Accuracy Rating", "type": "explicit"},
									{"id": "explicit.stat_acc_local", "text": "# to Accuracy Rating (Local)", "type": "explicit"},
									{"id": "explicit.stat_mana_kill_global", "text": "Recover #% of maximum Mana on Kill", "type": "explicit"},
									{"id": "explicit.stat_mana_kill_jewel", "text": "Recover #% of maximum Mana on Kill (Jewel)", "type": "explicit"},
									{"id": "explicit.stat_dur_charm", "text": "#% increased Duration (Charm)", "type": "explicit"},
									{"id": "explicit.stat_dur_flask", "text": "#% increased Duration (Flask)", "type": "explicit"},
									{"id": "explicit.stat_charm_slot_global", "text": "# Charm Slot (Global)", "type": "explicit"},
									{"id": "explicit.forgemark_weapon", "text": "Forgemark (Weapons)", "type": "explicit"},
									{"id": "explicit.forgemark_armour", "text": "Forgemark (Armour)", "type": "explicit"},
									{"id": "explicit.forgemark_jewellery", "text": "Forgemark (Jewellery)", "type": "explicit"}
								]
							},
							{
								"label": "Implicit",
								"entries": [
									{"id": "implicit.stat_cull_local", "text": "Culling Strike (Local)", "type": "implicit"}
								]
							},
							{
								"label": "Augment",
								"entries": [
									{"id": "rune.stat_ar_local", "text": "# to Armour (Local)", "type": "augment"},
									{"id": "rune.stat_as_local", "text": "#% increased Attack Speed (Local)", "type": "augment"}
								]
							},
							{
								"label": "Desecrated",
								"entries": [
									{"id": "desecrated.stat_ev_pct_local", "text": "#% increased Evasion Rating (Local)", "type": "desecrated"},
									{"id": "desecrated.stat_ev_pct_global", "text": "#% increased Evasion Rating", "type": "desecrated"}
								]
							}
						]
					}`),
				}, nil
			default:
				return trade.Response{StatusCode: http.StatusNotFound}, nil
			}
		},
	}, nil)
	if _, err := meta.Sync(context.Background()); err != nil {
		t.Fatalf("meta.Sync failed: %v", err)
	}

	cases := []struct {
		name      string
		kind      item.ModKind
		text      string
		gearGroup item.GearGroup
		itemClass string
		wantID    string
	}{
		{"armour flat armour -> local", item.ModExplicit, "+120 to Armour", item.GearGroupArmour, "Body Armours", "explicit.stat_ar_local"},
		{"armour inc armour -> local", item.ModExplicit, "75% increased Armour", item.GearGroupArmour, "Body Armours", "explicit.stat_ar_pct_local"},
		{"armour flat evasion -> local", item.ModExplicit, "+140 to Evasion Rating", item.GearGroupArmour, "Boots", "explicit.stat_ev_local"},
		{"armour inc evasion -> local", item.ModExplicit, "88% increased Evasion Rating", item.GearGroupArmour, "Body Armours", "explicit.stat_ev_pct_local"},
		{"armour flat es -> local", item.ModExplicit, "+90 to maximum Energy Shield", item.GearGroupArmour, "Helmets", "explicit.stat_es_local"},
		{"shield block -> local", item.ModExplicit, "22% increased Block chance", item.GearGroupArmour, "Shields", "explicit.stat_block_local"},
		{"gloves attack speed stays global", item.ModExplicit, "12% increased Attack Speed", item.GearGroupArmour, "Gloves", "explicit.stat_as_global"},
		{"gloves accuracy stays global", item.ModExplicit, "+150 to Accuracy Rating", item.GearGroupArmour, "Gloves", "explicit.stat_acc_global"},
		{"weapon attack speed -> local", item.ModExplicit, "18% increased Attack Speed", item.GearGroupWeapon, "Quarterstaves", "explicit.stat_as_local"},
		{"weapon reduced attack speed -> local", item.ModExplicit, "10% reduced Attack Speed", item.GearGroupWeapon, "Two Hand Maces", "explicit.stat_as_local"},
		{"weapon accuracy -> local", item.ModExplicit, "+210 to Accuracy Rating", item.GearGroupWeapon, "Bows", "explicit.stat_acc_local"},
		{"weapon culling strike implicit -> local", item.ModImplicit, "Culling Strike", item.GearGroupWeapon, "One Hand Axes", "implicit.stat_cull_local"},
		{"quiver attack speed stays global", item.ModExplicit, "10% increased Attack Speed", item.GearGroupWeapon, "Quivers", "explicit.stat_as_global"},
		{"quiver accuracy stays global", item.ModExplicit, "+180 to Accuracy Rating", item.GearGroupWeapon, "Quivers", "explicit.stat_acc_global"},
		{"ring flat armour stays global", item.ModExplicit, "+120 to Armour", item.GearGroupJewellery, "Rings", "explicit.stat_ar_global"},
		{"belt charm slot -> global tag", item.ModExplicit, "+1 Charm Slot", item.GearGroupJewellery, "Belts", "explicit.stat_charm_slot_global"},
		{"jewel mana on kill -> jewel tag", item.ModExplicit, "Recover 2% of maximum Mana on Kill", item.GearGroupJewel, "Jewels", "explicit.stat_mana_kill_jewel"},
		{"charm duration -> charm tag", item.ModExplicit, "15% increased Duration", item.GearGroupCharm, "Charms", "explicit.stat_dur_charm"},
		{"flask duration -> flask tag", item.ModExplicit, "20% increased Duration", item.GearGroupFlask, "Life Flasks", "explicit.stat_dur_flask"},
		{"forgemark weapon", item.ModExplicit, "Forgemark", item.GearGroupWeapon, "Bows", "explicit.forgemark_weapon"},
		{"forgemark armour", item.ModExplicit, "Forgemark", item.GearGroupArmour, "Body Armours", "explicit.forgemark_armour"},
		{"forgemark jewellery", item.ModExplicit, "Forgemark", item.GearGroupJewellery, "Rings", "explicit.forgemark_jewellery"},
		{"socketed armour rune prefers augment local", item.ModSocketed, "+50 to Armour", item.GearGroupArmour, "Body Armours", "rune.stat_ar_local"},
		{"socketed weapon rune prefers augment local", item.ModSocketed, "5% increased Attack Speed", item.GearGroupWeapon, "Bows", "rune.stat_as_local"},
		{"desecrated armour evasion prefers desecrated local", item.ModDesecrated, "40% increased Evasion Rating", item.GearGroupArmour, "Body Armours", "desecrated.stat_ev_pct_local"},
		{"desecrated ring evasion prefers desecrated global", item.ModDesecrated, "20% increased Evasion Rating", item.GearGroupJewellery, "Rings", "desecrated.stat_ev_pct_global"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := meta.ResolveStatIDForSlot(tc.kind, tc.text, tc.gearGroup, tc.itemClass)
			if !ok || got.ID != tc.wantID {
				t.Fatalf("ResolveStatIDForSlot(%q, %q, %q, %q) = (%+v, %v), want %q",
					tc.kind, tc.text, tc.gearGroup, tc.itemClass, got, ok, tc.wantID)
			}
		})
	}

	// Verify BuildSearchPayload resolves slot-aware (Local) IDs even when GearGroup is omitted
	// (deriving from ItemClass) and negates bounds for polarity-swapped local mods.
	payload, skipped, err := trade.BuildSearchPayload(trade.GearSearchInput{
		ItemClass: "Body Armours",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "88% increased Evasion Rating", Min: f64Ptr(80)},
			{Kind: item.ModDesecrated, Text: "40% increased Evasion Rating", Min: f64Ptr(36)},
		},
	}, meta, trade.StatusSecurable)
	if err != nil || len(skipped) != 0 {
		t.Fatalf("BuildSearchPayload armour failed: err=%v skipped=%v", err, skipped)
	}
	gotFilters := payload.Query.Stats[0].Filters
	if len(gotFilters) != 2 || gotFilters[0].ID != "explicit.stat_ev_pct_local" || gotFilters[1].ID != "desecrated.stat_ev_pct_local" {
		t.Fatalf("unexpected armour search stat filters: %+v", gotFilters)
	}

	weaponPayload, weaponSkipped, err := trade.BuildSearchPayload(trade.GearSearchInput{
		ItemClass: "Two Hand Maces",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "10% reduced Attack Speed", Min: f64Ptr(9)},
		},
	}, meta, trade.StatusSecurable)
	if err != nil || len(weaponSkipped) != 0 {
		t.Fatalf("BuildSearchPayload reduced local attack speed failed: err=%v skipped=%v", err, weaponSkipped)
	}
	wFilters := weaponPayload.Query.Stats[0].Filters
	if len(wFilters) != 1 || wFilters[0].ID != "explicit.stat_as_local" || wFilters[0].Value == nil || wFilters[0].Value.Max == nil || *wFilters[0].Value.Max != -9 {
		t.Fatalf("expected polarity-negated local attack speed max:-9, got %+v", wFilters)
	}
}
