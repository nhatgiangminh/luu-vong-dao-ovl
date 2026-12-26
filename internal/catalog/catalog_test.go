package catalog_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
)

func TestPoeNinjaFetchesAllNewCategoriesAndFiltersNormalTabletsOnly(t *testing.T) {
	var (
		mu             sync.Mutex
		fetchedExch    = make(map[string]bool)
		fetchedStash   = make(map[string]bool)
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		typ := r.URL.Query().Get("type")

		switch r.URL.Path {
		case "/poe2/api/economy/exchange/current/overview":
			mu.Lock()
			fetchedExch[typ] = true
			mu.Unlock()

			switch typ {
			case "Currency":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core": map[string]any{"primary": "divine", "rates": map[string]float64{"exalted": 100, "chaos": 50}},
					"items": []map[string]string{
						{"id": "divine", "name": "Divine Orb"},
						{"id": "exalted", "name": "Exalted Orb"},
					},
					"lines": []map[string]any{
						{"id": "divine", "primaryValue": 1.0},
						{"id": "exalted", "primaryValue": 0.01},
					},
				})
			case "Delirium":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "liq-iso", "name": "Ancient Concentrated Liquid Isolation"}},
					"lines": []map[string]any{{"id": "liq-iso", "primaryValue": 0.5}},
				})
			case "Expedition":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "flux", "name": "Blazing Flux"}},
					"lines": []map[string]any{{"id": "flux", "primaryValue": 0.1}},
				})
			case "Idols":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "bat-idol", "name": "Bat Idol"}},
					"lines": []map[string]any{{"id": "bat-idol", "primaryValue": 0.2}},
				})
			case "Abyss":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "collarbone", "name": "Ancient Collarbone"}},
					"lines": []map[string]any{{"id": "collarbone", "primaryValue": 0.4}},
				})
			case "LineageSupportGems":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "uruk", "name": "Uruk's Smelting"}},
					"lines": []map[string]any{{"id": "uruk", "primaryValue": 0.25}},
				})
			case "Verisium":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "alloy", "name": "Adaptive Alloy"}},
					"lines": []map[string]any{{"id": "alloy", "primaryValue": 0.15}},
				})
			case "Forgemarks":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "divine"},
					"items": []map[string]string{{"id": "vial", "name": "Bloodvial of Eldra"}},
					"lines": []map[string]any{{"id": "vial", "primaryValue": 0.3}},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"core": map[string]any{"primary": "divine"}, "items": []any{}, "lines": []any{}})
			}

		case "/poe2/api/economy/stash/current/item/overview":
			mu.Lock()
			fetchedStash[typ] = true
			mu.Unlock()

			switch typ {
			case "PrecursorTablets":
				// Includes Normal, Magic, and Rare rows for the same tablet base; only "-normal" may survive.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"lines": []map[string]any{
						{"name": "Breach Tablet", "baseType": "Breach Tablet", "detailsId": "breach-tablet-breach-tablet-normal", "primaryValue": 0.08},
						{"name": "Breach Tablet", "baseType": "Breach Tablet", "detailsId": "breach-tablet-breach-tablet-magic", "primaryValue": 0.02},
						{"name": "Breach Tablet", "baseType": "Breach Tablet", "detailsId": "breach-tablet-breach-tablet-rare", "primaryValue": 0.50},
					},
				})
			case "UniqueTablets":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"lines": []map[string]any{
						{"name": "Wraeclast Besieged", "baseType": "Breach Tablet", "primaryValue": 2.0},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	svc := catalog.NewService(t.TempDir(), catalog.NewPoeNinjaClient(srv.Client(), srv.URL), nil)
	snap, err := svc.Refresh(context.Background(), "Conquerors of Wraeclast")
	if err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}

	// Verify all 7 new Exchange types + PrecursorTablets stash type were requested.
	for _, want := range []string{"Delirium", "Expedition", "Idols", "Abyss", "LineageSupportGems", "Verisium", "Forgemarks"} {
		if !fetchedExch[want] {
			t.Errorf("expected poe.ninja exchange overview %q to be fetched", want)
		}
	}
	if !fetchedStash["PrecursorTablets"] {
		t.Errorf("expected poe.ninja stash overview PrecursorTablets to be fetched")
	}

	// Verify Breach Tablet resolves strictly to the single -normal price (0.08 * 100 = 8 ex, no Magic/Rare range).
	normalTablet := item.Parse("Item Class: Tablet\nRarity: Normal\nBreach Tablet\n")
	if normalTablet.Category != item.CategoryTablet || !normalTablet.IsStandardized() {
		t.Fatalf("expected Normal Breach Tablet -> CategoryTablet, got %+v", normalTablet)
	}
	gotNormal := svc.Lookup(normalTablet)
	if !gotNormal.Found || gotNormal.UnitExalted != 8 || gotNormal.MinExalted != gotNormal.MaxExalted {
		t.Fatalf("expected exact normal tablet price 8 ex, got %+v", gotNormal)
	}

	// Verify legacy "Breach Precursor Tablet" naming also resolves via alias fallback.
	legacyTablet := item.Parse("Item Class: Precursor Tablets\nRarity: Normal\nBreach Precursor Tablet\n")
	gotLegacy := svc.Lookup(legacyTablet)
	if !gotLegacy.Found || gotLegacy.UnitExalted != 8 {
		t.Fatalf("expected legacy Normal Breach Precursor Tablet -> 8 ex, got %+v", gotLegacy)
	}

	// Verify Unidentified Unique Breach Tablet still resolves to Wraeclast Besieged (200 ex), never white tablet price.
	unidUniqueTablet := item.Parse("Item Class: Tablet\nRarity: Unique\nBreach Tablet\n--------\nUnidentified\n")
	gotUnique := svc.Lookup(unidUniqueTablet)
	if !gotUnique.Found || gotUnique.Name != "Wraeclast Besieged" || gotUnique.UnitExalted != 200 {
		t.Fatalf("expected unidentified unique Breach Tablet -> Wraeclast Besieged (200 ex), got %+v", gotUnique)
	}

	// Verify every newly added category produced a priced entry.
	byCat := make(map[string]int)
	for _, e := range snap.Entries {
		byCat[e.Category]++
	}
	for _, cat := range []string{"Delirium", "Expedition", "Idols", "Abyss", "LineageSupportGems", "Verisium", "Forgemarks", "PrecursorTablets"} {
		if byCat[cat] == 0 {
			t.Errorf("expected at least 1 entry for category %q", cat)
		}
	}
}

func TestPoe2ScoutNormalizesCategoriesToCanonicalTaxonomy(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"CategoryApiId": "currency", "Text": "Exalted Orb", "CurrentPrice": 1.0},
			{"CategoryApiId": "currency", "Text": "Divine Orb", "CurrentPrice": 100.0},
			{"CategoryApiId": "ultimatum", "Text": "Soul Core of Tacati", "CurrentPrice": 12.0},
			{"CategoryApiId": "idol", "Text": "Primate Idol", "CurrentPrice": 15.0},
			{"CategoryApiId": "lineagesupportgems", "Text": "Uruk's Smelting", "CurrentPrice": 25.0},
			{"CategoryApiId": "delirium", "Text": "Distilled Guilt", "CurrentPrice": 4.0},
			{"CategoryApiId": "expedition", "Text": "Exotic Coinage", "CurrentPrice": 2.0},
			{"CategoryApiId": "abyss", "Text": "Ancient Jawbone", "CurrentPrice": 30.0},
			{"CategoryApiId": "verisium", "Text": "Verisium", "CurrentPrice": 5.0},
			{"CategoryApiId": "forgemarks", "Text": "Crimson Iron", "CurrentPrice": 6.0},
			{"CategoryApiId": "waystones", "Text": "Breach Precursor Tablet", "CurrentPrice": 7.0},
			{"CategoryApiId": "map", "Name": "The Grand Project", "Type": "Irradiated Tablet", "CurrentPrice": 1500.0},
		})
	}))
	defer srv.Close()

	client := catalog.NewPoe2ScoutClient(srv.Client(), srv.URL)
	snap, err := client.Fetch(context.Background(), "Conquerors of Wraeclast")
	if err != nil {
		t.Fatalf("poe2scout Fetch failed: %v", err)
	}

	gotCat := make(map[string]string, len(snap.Entries))
	for _, e := range snap.Entries {
		gotCat[e.Name] = e.Category
	}

	want := map[string]struct {
		cat   string
		group string
	}{
		"Soul Core of Tacati":     {"SoulCores", catalog.GroupSoulCores},
		"Primate Idol":            {"Idols", catalog.GroupIdols},
		"Uruk's Smelting":         {"LineageSupportGems", catalog.GroupLineageGems},
		"Distilled Guilt":         {"Delirium", catalog.GroupDelirium},
		"Exotic Coinage":          {"Expedition", catalog.GroupExpedition},
		"Ancient Jawbone":         {"Abyss", catalog.GroupAbyss},
		"Verisium":                {"Verisium", catalog.GroupVerisiumForgemarks},
		"Crimson Iron":            {"Forgemarks", catalog.GroupVerisiumForgemarks},
		"Breach Precursor Tablet": {"PrecursorTablets", catalog.GroupNormalTablets},
		"The Grand Project":       {"UniqueTablets", catalog.GroupUniques},
	}

	for name, expected := range want {
		cat, ok := gotCat[name]
		if !ok || cat != expected.cat {
			t.Errorf("poe2scout category for %q = %q (ok=%v), want %q", name, cat, ok, expected.cat)
			continue
		}
		if grp := catalog.CategoryGroup(cat); grp != expected.group {
			t.Errorf("CategoryGroup(%q) = %q, want %q", cat, grp, expected.group)
		}
	}
}
