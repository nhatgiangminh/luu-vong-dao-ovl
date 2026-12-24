package ocr

import (
	"testing"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

func sampleCatalogEmpty() catalog.Snapshot {
	return catalog.Snapshot{League: "Dawn of the Hunt"}
}

func sampleCatalog() catalog.Snapshot {
	return catalog.Snapshot{
		League: "Dawn of the Hunt",
		Source: "poe.ninja",
		Rates:  catalog.Rates{ExaltedPerDivine: 120, ExaltedPerChaos: 0.4},
		Entries: []catalog.Entry{
			{Name: "Divine Orb", Category: "Currency", ExaltedValue: 120},
			{Name: "Exalted Orb", Category: "Currency", ExaltedValue: 1},
			{Name: "Chaos Orb", Category: "Currency", ExaltedValue: 0.4},
			{Name: "Greater Jeweller's Orb", Category: "Currency", ExaltedValue: 38},
			{Name: "Breach Splinter", Category: "Fragments", ExaltedValue: 0.25},
			{Name: "Iron Rune", Category: "Runes", ExaltedValue: 0.5},
			{Name: "Soul Core of Azcapa", Category: "SoulCores", ExaltedValue: 95},
			{Name: "Greater Essence of Haste", Category: "Essences", ExaltedValue: 14},
			{Name: "Greater Essence of Flame", Category: "Essences", ExaltedValue: 6},
			{Name: "Omen of Whittling", Category: "Ritual", ExaltedValue: 260},
			{Name: "Flesh Catalyst", Category: "Breach", ExaltedValue: 0.8},
			{Name: "Distilled Isolation", Category: "Delirium", ExaltedValue: 45},
			// Must be strictly excluded from Ground Check OCR:
			{Name: "Headhunter", BaseType: "Heavy Belt", Category: "UniqueAccessories", ExaltedValue: 4800},
			{Name: "Astramentis", BaseType: "Stellar Amulet", Category: "UniqueAccessories", ExaltedValue: 9500},
			{Name: "Uncut Skill Gem (Level 20)", Category: "UncutGems", ExaltedValue: 180},
			{Name: "Gothic Quarterstaff", Category: "Weapon", ExaltedValue: 10},
		},
	}
}

func TestParseStackAndLabel(t *testing.T) {
	tests := []struct {
		raw       string
		wantStack int
		wantLabel string
	}{
		{"3x Exalted Orb", 3, "Exalted Orb"},
		{"12× Chaos Orb", 12, "Chaos Orb"},
		{"4 x Breach Splinter", 4, "Breach Splinter"},
		{"x5 Iron Rune", 5, "Iron Rune"},
		{"12 Chaos Orb", 12, "Chaos Orb"},
		{"1,250 Breach Splinter", 1250, "Breach Splinter"},
		{"  [Divine Orb]  ", 1, "Divine Orb"},
		{"   ", 1, ""},
	}

	for _, tc := range tests {
		stack, label := ParseStackAndLabel(tc.raw)
		if stack != tc.wantStack || label != tc.wantLabel {
			t.Errorf("ParseStackAndLabel(%q) = (%d, %q), want (%d, %q)", tc.raw, stack, label, tc.wantStack, tc.wantLabel)
		}
	}
}

func TestIsGroundCheckEligible(t *testing.T) {
	eligible := []catalog.Entry{
		{Name: "Divine Orb", Category: "Currency", ExaltedValue: 120},
		{Name: "Breachstone", Category: "Fragments", ExaltedValue: 50},
		{Name: "Iron Rune", Category: "Runes", ExaltedValue: 1},
		{Name: "Soul Core of Azcapa", Category: "SoulCores", ExaltedValue: 95},
		{Name: "Omen of Whittling", Category: "Ritual", ExaltedValue: 260},
		{Name: "Distilled Isolation", Category: "Delirium", ExaltedValue: 45},
		{Name: "Future League Orb", Category: "EventCurrency", ExaltedValue: 10},
	}
	for _, e := range eligible {
		if !IsGroundCheckEligible(e) {
			t.Errorf("expected %+v to be eligible", e)
		}
	}

	excluded := []catalog.Entry{
		{Name: "Headhunter", BaseType: "Heavy Belt", Category: "UniqueAccessories", ExaltedValue: 4800},
		{Name: "Unique No Base", Category: "UniqueWeapons", ExaltedValue: 50},
		{Name: "Uncut Skill Gem (Level 20)", Category: "UncutGems", ExaltedValue: 180},
		{Name: "Rare Body", Category: "Armour", ExaltedValue: 10},
		{Name: "Zero Price Orb", Category: "Currency", ExaltedValue: 0},
	}
	for _, e := range excluded {
		if IsGroundCheckEligible(e) {
			t.Errorf("expected %+v to be excluded", e)
		}
	}
}

func TestMatchCurrency(t *testing.T) {
	snap := sampleCatalog()

	t.Run("exact match with stack prefix", func(t *testing.T) {
		res := MatchCurrency([]string{"3x EXALTED ORB"}, snap)
		if !res.Found || !res.Exact || res.Entry.Name != "Exalted Orb" || res.StackSize != 3 {
			t.Fatalf("unexpected result: %+v", res)
		}
	})

	t.Run("multi-line wrapped currency label", func(t *testing.T) {
		res := MatchCurrency([]string{"GREATER JEWELLER’S", "ORB"}, snap)
		if !res.Found || !res.Exact || res.Entry.Name != "Greater Jeweller's Orb" {
			t.Fatalf("unexpected wrapped match: %+v", res)
		}
	})

	t.Run("split-line stack prefix preserves stack count", func(t *testing.T) {
		res := MatchCurrency([]string{"3x", "EXALTED ORB"}, snap)
		if !res.Found || !res.Exact || res.Entry.Name != "Exalted Orb" || res.StackSize != 3 {
			t.Fatalf("expected split-line 3x Exalted Orb, got %+v", res)
		}
	})

	t.Run("OCR confusable characters including interior pipe match cleanly", func(t *testing.T) {
		for _, raw := range []string{"Exa1ted 0rb", "D|v|ne Orb", "|Exa|ted Orb|"} {
			res := MatchCurrency([]string{raw}, snap)
			if !res.Found {
				t.Errorf("expected confusable match for %q, got miss", raw)
			}
		}
	})

	t.Run("UTF-8 multi-byte OCR noise respects rune lengths", func(t *testing.T) {
		shortNonASCII := catalog.Snapshot{
			Entries: []catalog.Entry{
				{Name: "Regal", Category: "Currency", ExaltedValue: 1},
			},
		}
		if res := MatchCurrency([]string{"äöü"}, shortNonASCII); res.Found {
			t.Fatalf("expected 3-rune non-ASCII noise to be rejected by minFuzzyLabelLen, got %+v", res)
		}
	})

	t.Run("bounded fuzzy match tolerates minor OCR noise", func(t *testing.T) {
		res := MatchCurrency([]string{"Omen of Whittllng"}, snap)
		if !res.Found || res.Entry.Name != "Omen of Whittling" || res.Distance > 2 {
			t.Fatalf("expected Omen of Whittling fuzzy match, got %+v", res)
		}
	})

	t.Run("excludes Uniques, Gems, Gear, and unrelated screen text", func(t *testing.T) {
		nonMatches := [][]string{
			{"HEADHUNTER"},
			{"ASTRAMENTIS"},
			{"HEAVY BELT"},
			{"UNCUT SKILL GEM (LEVEL 20)"},
			{"GOTHIC QUARTERSTAFF"},
			{"MAP BOSS SLAIN"},
			{"1240 / 2500"},
			{"ORB"},
		}
		for _, lines := range nonMatches {
			res := MatchCurrency(lines, snap)
			if res.Found {
				t.Errorf("expected no match for %v, got %+v", lines, res)
			}
		}
	})

	t.Run("rejects ambiguous fuzzy tie", func(t *testing.T) {
		// Equidistant between "Greater Essence of Haste" and "Greater Essence of Flame" (both differ by 3+ or 2).
		tieSnap := catalog.Snapshot{
			Entries: []catalog.Entry{
				{Name: "Essence of Fire", Category: "Essences", ExaltedValue: 5},
				{Name: "Essence of Mire", Category: "Essences", ExaltedValue: 10},
			},
		}
		res := MatchCurrency([]string{"Essence of Dire"}, tieSnap)
		if res.Found {
			t.Fatalf("expected ambiguous tie to be rejected, got %+v", res)
		}
	})
}
