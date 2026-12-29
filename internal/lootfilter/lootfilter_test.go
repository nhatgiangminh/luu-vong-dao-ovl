package lootfilter

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

func sampleLootCatalog() catalog.Snapshot {
	return catalog.Snapshot{
		League:    "Dawn of the Hunt",
		Source:    "poe.ninja",
		UpdatedAt: time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC),
		Rates:     catalog.Rates{ExaltedPerDivine: 120, ExaltedPerChaos: 0.4},
		Entries: []catalog.Entry{
			{Name: "Divine Orb", Category: "Currency", ExaltedValue: 120},
			{Name: "Mirror of Kalandra", Category: "Currency", ExaltedValue: 60000},
			{Name: "Greater Jeweller's Orb", Category: "Currency", ExaltedValue: 35},
			{Name: "Chaos Orb", Category: "Currency", ExaltedValue: 6},
			{Name: "Exalted Orb", Category: "Currency", ExaltedValue: 1},
			{Name: "Orb of Alchemy", Category: "Currency", ExaltedValue: 0.25},
			{Name: "Orb of Transmutation", Category: "Currency", ExaltedValue: 0.05},
			// Uncut Gem with synthetic catalog level suffix must be skipped from literal BaseType rules.
			{Name: "Uncut Skill Gem (Level 20)", Category: "UncutGems", ExaltedValue: 180},
			// Non-unique catalog row carrying BaseType must stay Standard (aligned with catalog.Service).
			{Name: "Breach Precursor Tablet", BaseType: "Breach Precursor Tablet", Category: "Tablets", ExaltedValue: 0.3},
			// Unique sharing the exact same BaseType as the cheap Standard Tablet above!
			{Name: "Grand Breach Tablet", BaseType: "Breach Precursor Tablet", Category: "UniqueTablets", ExaltedValue: 400},
			// Shared Unique BaseType: Headhunter (jackpot) + Meginord's Girdle (trash) on "Heavy Belt" with mixed casing.
			{Name: "Headhunter", BaseType: "Heavy Belt", Category: "UniqueAccessories", ExaltedValue: 4800},
			{Name: "Meginord's Girdle", BaseType: "Heavy belt", Category: "UniqueAccessories", ExaltedValue: 0.3},
			// Multi-base Unique sharing one name ("Grand Spectrum" on Ruby/Emerald/Sapphire) plus a cheap Unique on Ruby.
			{Name: "Grand Spectrum", BaseType: "Ruby", Category: "UniqueJewels", ExaltedValue: 600},
			{Name: "Grand Spectrum", BaseType: "Emerald", Category: "UniqueJewels", ExaltedValue: 450},
			{Name: "Grand Spectrum", BaseType: "Sapphire", Category: "UniqueJewels", ExaltedValue: 500},
			{Name: "Trash Ruby Jewel", BaseType: "Ruby", Category: "UniqueJewels", ExaltedValue: 0.2},
			// Shared cheap Unique BaseType: both < 1 ex.
			{Name: "Cheap Ring A", BaseType: "Gold Ring", Category: "UniqueAccessories", ExaltedValue: 0.4},
			{Name: "Cheap Ring B", BaseType: "Gold Ring", Category: "UniqueAccessories", ExaltedValue: 0.2},
			// Single cheap Unique on its own base.
			{Name: "Trash Boots", BaseType: "Rough Greaves", Category: "UniqueArmours", ExaltedValue: 0.2},
			// Invalid NaN / Inf / negative entries must be ignored cleanly.
			{Name: "NaN Orb", Category: "Currency", ExaltedValue: math.NaN()},
			{Name: "Inf Orb", Category: "Currency", ExaltedValue: math.Inf(1)},
			{Name: "Neg Orb", Category: "Currency", ExaltedValue: -5},
		},
	}
}

func TestStore_DefaultsNormalizationAndNoSliceBleed(t *testing.T) {
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// First launch creates lootfilter.json with the 6-tier S-E Obsidian & Gold palette.
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load default: %v", err)
	}
	if len(cfg.Tiers) != 6 {
		t.Fatalf("expected 6 default S-E Obsidian & Gold tiers, got %d", len(cfg.Tiers))
	}
	if cfg.Tiers[0].ID != TierS || cfg.Tiers[0].Name != "S-Tier" || cfg.Tiers[0].BgColor != (RGBA{R: 245, G: 198, B: 66, A: 250}) || cfg.Tiers[0].FontSize != 45 {
		t.Fatalf("unexpected S-Tier default: %+v", cfg.Tiers[0])
	}
	if cfg.Tiers[1].ID != TierA || cfg.Tiers[1].TextColor != (RGBA{R: 94, G: 242, B: 200, A: 255}) {
		t.Fatalf("unexpected A-Tier default: %+v", cfg.Tiers[1])
	}
	if cfg.Tiers[4].ID != TierD || cfg.Tiers[4].Visible || cfg.Tiers[4].MinExalted != 0.2 || cfg.Tiers[4].FontSize != 30 {
		t.Fatalf("expected D-Tier default >= 0.2 ex Hide (30px), got %+v", cfg.Tiers[4])
	}
	if cfg.Tiers[5].ID != TierE || cfg.Tiers[5].Visible || cfg.Tiers[5].FontSize != 26 {
		t.Fatalf("expected E-Tier default Hide (26px), got %+v", cfg.Tiers[5])
	}

	// Mutate with out-of-range values, invalid directive tokens, valid/dangling overrides, and custom rule.
	cfg.Enabled = true
	cfg.Tiers[0].FontSize = 99
	cfg.Tiers[5].FontSize = 5
	cfg.Tiers[1].BgColor = RGBA{R: -10, G: 300, B: 26, A: 999}
	cfg.Tiers[1].BeamColor = "Yellow\nShow" // injection attempt must be stripped
	cfg.Tiers[1].MinimapIcon.Size = 9
	cfg.Tiers[1].MinimapIcon.Shape = "NotAShape"
	cfg.Tiers[1].AlertSound.Volume = 900
	cfg.Overrides["  Orb of Alchemy "] = TierA
	cfg.Overrides["dangling item"] = "tier_does_not_exist"
	cfg.CustomRules = []CustomRule{
		{ID: "r1", Name: "Always Show Mirrors", Enabled: true, RawBlock: "Show\n    BaseType == \"Mirror of Kalandra\""},
	}

	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if !reloaded.Enabled {
		t.Fatalf("expected Enabled=true to persist")
	}
	if reloaded.Tiers[0].FontSize != MaxFontSize || reloaded.Tiers[5].FontSize != MinFontSize {
		t.Fatalf("expected font sizes clamped to [%d, %d], got %d / %d", MinFontSize, MaxFontSize, reloaded.Tiers[0].FontSize, reloaded.Tiers[5].FontSize)
	}
	if reloaded.Tiers[1].BgColor != (RGBA{R: 0, G: 255, B: 26, A: 255}) {
		t.Fatalf("expected RGBA clamped to [0, 255], got %+v", reloaded.Tiers[1].BgColor)
	}
	if reloaded.Tiers[1].BeamColor != "" {
		t.Fatalf("expected invalid/injected BeamColor to be rejected, got %q", reloaded.Tiers[1].BeamColor)
	}
	if reloaded.Tiers[1].MinimapIcon.Size != MaxMinimapSize || reloaded.Tiers[1].MinimapIcon.Shape != "Circle" {
		t.Fatalf("expected MinimapIcon clamped/sanitized, got %+v", reloaded.Tiers[1].MinimapIcon)
	}
	if reloaded.Tiers[1].AlertSound.Volume != MaxAlertVolume {
		t.Fatalf("expected AlertSound.Volume clamped to %d, got %d", MaxAlertVolume, reloaded.Tiers[1].AlertSound.Volume)
	}
	if reloaded.Overrides["orb of alchemy"] != TierA {
		t.Fatalf("expected normalized Tier Override for orb of alchemy, got %v", reloaded.Overrides)
	}
	if _, exists := reloaded.Overrides["dangling item"]; exists {
		t.Fatalf("expected dangling override referencing unknown tier to be dropped")
	}

	// Partial/reordered tiers in lootfilter.json must NOT inherit ghost DefaultPalette()[0] fields.
	partialJSON := `{"enabled":true,"tiers":[{"id":"custom_low","name":"Custom Low","minExalted":0,"visible":false,"fontSize":24}]}`
	if err := os.WriteFile(store.Path(), []byte(partialJSON), 0o644); err != nil {
		t.Fatalf("write partial config: %v", err)
	}
	partialLoaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load partial config: %v", err)
	}
	if len(partialLoaded.Tiers) != 1 || partialLoaded.Tiers[0].UseDivineThreshold || partialLoaded.Tiers[0].BeamColor != "" || partialLoaded.Tiers[0].AlertSound.Enabled {
		t.Fatalf("DefaultPalette()[0] bled into saved custom tier: %+v", partialLoaded.Tiers)
	}
}

func TestClassify_ThresholdsFixedPinOverridesUniqueBaseSafetyAndTierCounts(t *testing.T) {
	cfg := DefaultConfig()
	// Pin cheap Orb of Alchemy (0.25 ex) up to A-Tier; pin Cheap Ring B (0.2 ex on Gold Ring) up to B-Tier.
	// Also pin Standard "Breach Precursor Tablet" (0.3 ex) to E-Tier: MUST NOT downgrade/hide Unique "Grand Breach Tablet"!
	cfg.Overrides["orb of alchemy"] = TierA
	cfg.Overrides["cheap ring b"] = TierB
	cfg.Overrides["breach precursor tablet"] = TierE

	snap := sampleLootCatalog()
	res := Classify(cfg, snap)

	bucketByID := make(map[string]TierBucket, len(res.Buckets))
	for _, b := range res.Buckets {
		bucketByID[b.Tier.ID] = b
	}

	// Standard currency thresholds + fixed-pin override preservation (6-tier S..E).
	assertContains(t, bucketByID[TierS].StandardBases, "Divine Orb")
	assertContains(t, bucketByID[TierS].StandardBases, "Mirror of Kalandra")
	assertContains(t, bucketByID[TierA].StandardBases, "Greater Jeweller's Orb")
	assertContains(t, bucketByID[TierA].StandardBases, "Orb of Alchemy")
	assertContains(t, bucketByID[TierB].StandardBases, "Chaos Orb")
	assertContains(t, bucketByID[TierC].StandardBases, "Exalted Orb")
	assertContains(t, bucketByID[TierE].StandardBases, "Orb of Transmutation")
	// Non-Unique Precursor Tablets route to NormalBases (emitted under "Rarity Normal" to protect Magic/Rare tablets).
	assertContains(t, bucketByID[TierE].NormalBases, "Breach Precursor Tablet")
	assertNotContains(t, bucketByID[TierE].StandardBases, "Breach Precursor Tablet")

	// Synthetic level-suffixed Uncut Gem and NaN/Inf/Neg items must NOT appear in any bucket.
	for _, b := range res.Buckets {
		for _, base := range b.StandardBases {
			if strings.Contains(base, "Uncut Skill Gem") || strings.Contains(base, "NaN") || strings.Contains(base, "Inf") || strings.Contains(base, "Neg") {
				t.Fatalf("unexpected entry leaked into bucket %s: %q", b.Tier.ID, base)
			}
		}
	}

	// Unique BaseType safety:
	// 1. Heavy Belt (Headhunter 4800 ex + Meginord's 0.3 ex, mixed casing) -> S-Tier with canonical "Heavy Belt".
	assertContains(t, bucketByID[TierS].UniqueBases, "Heavy Belt")
	assertNotContains(t, bucketByID[TierD].UniqueBases, "Heavy Belt")
	assertNotContains(t, bucketByID[TierE].UniqueBases, "Heavy Belt")
	// 2. Pinning Standard "Breach Precursor Tablet" to E-Tier must NOT hide Unique "Grand Breach Tablet" (400 ex -> S-Tier).
	assertContains(t, bucketByID[TierS].UniqueBases, "Breach Precursor Tablet")
	assertNotContains(t, bucketByID[TierE].UniqueBases, "Breach Precursor Tablet")
	// 2b. Multi-base Unique ("Grand Spectrum" on Ruby, Emerald, Sapphire) must protect ALL three bases in S-Tier
	// and never let Trash Ruby Jewel downgrade "Ruby" to D-Tier or E-Tier.
	for _, jewelBase := range []string{"Ruby", "Emerald", "Sapphire"} {
		assertContains(t, bucketByID[TierS].UniqueBases, jewelBase)
		assertNotContains(t, bucketByID[TierD].UniqueBases, jewelBase)
		assertNotContains(t, bucketByID[TierE].UniqueBases, jewelBase)
	}
	// 3. Pinning Cheap Ring B up to B-Tier promotes shared base "Gold Ring" to B-Tier.
	assertContains(t, bucketByID[TierB].UniqueBases, "Gold Ring")
	assertNotContains(t, bucketByID[TierD].UniqueBases, "Gold Ring")
	assertNotContains(t, bucketByID[TierE].UniqueBases, "Gold Ring")
	// 4. Unpinned single cheap Unique "Rough Greaves" (0.2 ex) lands in D-Tier (>= 0.2 ex, Hide by default).
	assertContains(t, bucketByID[TierD].UniqueBases, "Rough Greaves")

	// Verify TierCounts tallies classified Items accurately across all tiers.
	counted := make(map[string]int)
	for _, it := range res.Items {
		counted[it.EffectiveTierID]++
	}
	for id, want := range counted {
		if res.TierCounts[id] != want {
			t.Errorf("TierCounts[%s] = %d, want %d (matching res.Items)", id, res.TierCounts[id], want)
		}
	}

	// Verify ExaltedPerDivine == 0 / NaN falls back cleanly to tier.MinExalted (100 ex).
	noRateSnap := catalog.Snapshot{
		League: "Fresh",
		Rates:  catalog.Rates{ExaltedPerDivine: math.NaN()},
		Entries: []catalog.Entry{
			{Name: "Expensive Orb", Category: "Currency", ExaltedValue: 105},
			{Name: "Mid Orb", Category: "Currency", ExaltedValue: 50},
		},
	}
	noRateRes := Classify(DefaultConfig(), noRateSnap)
	assertContains(t, noRateRes.Buckets[0].StandardBases, "Expensive Orb")
	assertContains(t, noRateRes.Buckets[1].StandardBases, "Mid Orb")

	// Simulate league/price shift where Orb of Alchemy drops to 0.01 ex: fixed pin still holds until reset.
	snap2 := catalog.Snapshot{
		League: "Next League",
		Rates:  catalog.Rates{ExaltedPerDivine: 120},
		Entries: []catalog.Entry{
			{Name: "Orb of Alchemy", Category: "Currency", ExaltedValue: 0.01},
		},
	}
	res2 := Classify(cfg, snap2)
	if len(res2.Buckets[1].StandardBases) != 1 || res2.Buckets[1].StandardBases[0] != "Orb of Alchemy" {
		t.Fatalf("expected fixed-pin override to survive league/price change, got %+v", res2.Buckets[1].StandardBases)
	}
	delete(cfg.Overrides, "orb of alchemy")
	res3 := Classify(cfg, snap2)
	if len(res3.Buckets[5].StandardBases) != 1 || res3.Buckets[5].StandardBases[0] != "Orb of Alchemy" {
		t.Fatalf("expected reset-to-Auto to return Orb of Alchemy (0.01 ex) to E-Tier, got %+v", res3.Buckets[5].StandardBases)
	}
}

func TestCompileAndWriteAtomic_PoE2SyntaxHideSafetyBOMValidationAndPathGuards(t *testing.T) {
	cfg := DefaultConfig()
	cfg.Enabled = true
	// Switch High tier (which has beam, minimap icon, and sound enabled) to Hide -> must NOT emit them!
	cfg.Tiers[1].Visible = false
	cfg.Tiers[0].AlertSound.CustomPath = "sounds/divine.mp3"
	cfg.CustomRules = []CustomRule{
		{ID: "disabled", Name: "Disabled Rule", Enabled: false, RawBlock: "this is invalid but disabled"},
		{ID: "top", Name: "Always Show Waystones", Enabled: true, RawBlock: "# keep maps\nShow\n    Class == \"Waystones\"\n    SetFontSize 42"},
	}

	// Base filter prefixed with UTF-8 BOM and CRLF/bare CR must be cleaned cleanly.
	baseContent := "\uFEFFShow\r\n    Class == \"Currency\"\r    SetFontSize 30"
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)

	out, _, err := Compile(cfg, sampleLootCatalog(), baseContent, now)
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}

	// No BOM or raw CR should survive anywhere in the compiled .filter output.
	if strings.Contains(out, "\uFEFF") || strings.Contains(out, "\r") {
		t.Fatalf("compiled .filter still contains UTF-8 BOM or raw CR")
	}

	// Verify strict top-to-bottom priority: Custom Rules -> S-Tier -> A-Tier (Hide) -> ... -> D-Tier -> E-Tier -> Base Filter.
	idxCustom := strings.Index(out, "# Section 1: User Custom Rules")
	idxS := strings.Index(out, "# --- Economy Tier: S-Tier (Show) ---")
	idxA := strings.Index(out, "# --- Economy Tier: A-Tier (Hide) ---")
	idxD := strings.Index(out, "# --- Economy Tier: D-Tier (Hide) ---")
	idxE := strings.Index(out, "# --- Economy Tier: E-Tier (Hide) ---")
	idxBase := strings.Index(out, "# Section 3: Base Filter (Read-Only Fallback)")
	if !(idxCustom > 0 && idxCustom < idxS && idxS < idxA && idxA < idxD && idxD < idxE && idxE < idxBase) {
		t.Fatalf("incorrect section priority ordering: custom=%d s=%d a=%d d=%d e=%d base=%d", idxCustom, idxS, idxA, idxD, idxE, idxBase)
	}
	if strings.Contains(out, "Disabled Rule") {
		t.Fatalf("disabled custom rule must not be emitted")
	}

	// Check Rarity != Unique on Standard blocks, Rarity Normal on non-Unique Tablets, Rarity Unique on Unique blocks.
	for _, want := range []string{
		"Show\n    Rarity != Unique\n    BaseType == \"Divine Orb\" \"Mirror of Kalandra\"",
		"Hide\n    Rarity Normal\n    BaseType == \"Breach Precursor Tablet\"",
		"Show\n    Rarity Unique\n    BaseType == \"Breach Precursor Tablet\" \"Emerald\" \"Heavy Belt\" \"Ruby\" \"Sapphire\"",
		`SetBackgroundColor 245 198 66 250`,
		`SetTextColor 15 12 10 255`,
		`PlayEffect Yellow`,
		`MinimapIcon 0 Yellow Star`,
		`CustomAlertSound "sounds/divine.mp3" 300`,
		"Show\n    Class == \"Currency\"\n    SetFontSize 30\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("compiled .filter missing expected snippet:\n%s", want)
		}
	}

	// A-Tier was set to Hide: verify PlayEffect, MinimapIcon, and PlayAlertSound are NOT emitted in that section.
	idxB := strings.Index(out, "# --- Economy Tier: B-Tier (Show) ---")
	aSection := out[idxA:idxB]
	for _, forbidden := range []string{"PlayEffect", "MinimapIcon", "PlayAlertSound", "CustomAlertSound"} {
		if strings.Contains(aSection, forbidden) {
			t.Errorf("Hide tier must not emit %s, got:\n%s", forbidden, aSection)
		}
	}

	// Malformed enabled Custom Rule must fail Compile before writing a broken filter.
	badCfg := DefaultConfig()
	badCfg.CustomRules = []CustomRule{
		{ID: "bad", Name: "Missing Show", Enabled: true, RawBlock: "BaseType == \"Divine Orb\""},
	}
	if _, _, err := Compile(badCfg, sampleLootCatalog(), "", now); err == nil {
		t.Fatalf("expected Compile to reject malformed enabled Custom Rule")
	}

	// Verify chunking splits >40 bases into multiple valid blocks.
	manySnap := catalog.Snapshot{League: "Standard", Rates: catalog.Rates{ExaltedPerDivine: 100}}
	for i := 0; i < 45; i++ {
		manySnap.Entries = append(manySnap.Entries, catalog.Entry{
			Name:         fmt.Sprintf("Currency %02d", i),
			Category:     "Currency",
			ExaltedValue: 2,
		})
	}
	chunkedOut, _, err := Compile(DefaultConfig(), manySnap, "", now)
	if err != nil {
		t.Fatalf("Compile chunked: %v", err)
	}
	if gotBlocks := strings.Count(chunkedOut, "BaseType =="); gotBlocks != 2 {
		t.Fatalf("expected 45 bases to chunk into 2 BaseType blocks, got %d", gotBlocks)
	}

	// Atomic write succeeds for valid .filter path and leaves ZERO .tmp files behind.
	outDir := filepath.Join(t.TempDir(), "Path of Exile 2")
	target := filepath.Join(outDir, OutputFileName)
	if err := WriteAtomic(target, out); err != nil {
		t.Fatalf("WriteAtomic valid target: %v", err)
	}
	written, err := os.ReadFile(target)
	if err != nil || string(written) != out {
		t.Fatalf("written filter content mismatch (err=%v)", err)
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		t.Fatalf("ReadDir output dir: %v", err)
	}
	if len(entries) != 1 || entries[0].Name() != OutputFileName {
		t.Fatalf("expected only %s in output dir (no leftover temp files), got %v", OutputFileName, entries)
	}

	// Path guards reject empty stem, non-.filter, OnlineFilters, and Windows trailing-dot/space variants.
	tmpRoot := t.TempDir()
	for _, badPath := range []string{
		"",
		filepath.Join(tmpRoot, ".filter"),
		filepath.Join(tmpRoot, "not_a_filter.txt"),
		filepath.Join(tmpRoot, "OnlineFilters", "LuuVongDao_Dynamic.filter"),
		filepath.Join(tmpRoot, "onlinefilters", "sub", "test.filter"),
		filepath.Join(tmpRoot, "OnlineFilters.", "test.filter"),
		filepath.Join(tmpRoot, "OnlineFilters ", "test.filter"),
	} {
		if err := WriteAtomic(badPath, out); err == nil {
			t.Errorf("expected WriteAtomic(%q) to be rejected", badPath)
		}
	}

	// Verify symlink and (on Windows) dedicated NTFS directory junction pointing at OnlineFilters
	// are both blocked (directly inside the link and inside a not-yet-created nested subdirectory).
	onlineDir := filepath.Join(tmpRoot, "OnlineFilters")
	if err := os.MkdirAll(onlineDir, 0o755); err != nil {
		t.Fatalf("MkdirAll OnlineFilters: %v", err)
	}
	assertLinkBlocked := func(linkDir string) {
		for _, linkedTarget := range []string{
			filepath.Join(linkDir, "out.filter"),
			filepath.Join(linkDir, "nested", "out.filter"),
		} {
			if _, err := ValidateOutputPath(linkedTarget); err == nil {
				t.Errorf("expected ValidateOutputPath(%q) through link to OnlineFilters to be rejected", linkedTarget)
			}
		}
	}

	testedLink := false
	symlinkDir := filepath.Join(tmpRoot, "symlink_filters")
	if err := os.Symlink(onlineDir, symlinkDir); err == nil {
		testedLink = true
		assertLinkBlocked(symlinkDir)
	}
	if runtime.GOOS == "windows" {
		// Always exercise NTFS directory junctions on Windows even when Developer Mode allows os.Symlink.
		junctionDir := filepath.Join(tmpRoot, "junction_filters")
		if err := exec.Command("cmd", "/c", "mklink", "/J", junctionDir, onlineDir).Run(); err != nil {
			t.Fatalf("create NTFS junction: %v", err)
		}
		testedLink = true
		assertLinkBlocked(junctionDir)
	}
	if !testedLink {
		t.Skip("unable to create symlink in test environment")
	}
}

func assertContains(t *testing.T, list []string, want string) {
	t.Helper()
	for _, v := range list {
		if v == want {
			return
		}
	}
	t.Errorf("expected %q in %v", want, list)
}

func assertNotContains(t *testing.T, list []string, forbidden string) {
	t.Helper()
	for _, v := range list {
		if v == forbidden {
			t.Errorf("did not expect %q in %v", forbidden, list)
		}
	}
}

func TestClassifyAndCompile_14CategoriesDisabledTogglesAndNormalTablets(t *testing.T) {
	snap := catalog.Snapshot{
		League: "Conquerors of Wraeclast",
		Source: "poe.ninja",
		Rates:  catalog.Rates{ExaltedPerDivine: 100},
		Entries: []catalog.Entry{
			{Name: "Divine Orb", Category: "Currency", ExaltedValue: 100},
			{Name: "Breachstone", Category: "Fragments", ExaltedValue: 30},
			{Name: "Adaptive Catalyst", Category: "Breach", ExaltedValue: 10},
			{Name: "Essence of Battle", Category: "Essences", ExaltedValue: 8},
			{Name: "Iron Rune", Category: "Runes", ExaltedValue: 2},
			{Name: "Soul Core of Azcapa", Category: "SoulCores", ExaltedValue: 60},
			{Name: "Omen of Whittling", Category: "Ritual", ExaltedValue: 150},
			{Name: "Liquid Isolation", Category: "Delirium", ExaltedValue: 25},
			{Name: "Blazing Flux", Category: "Expedition", ExaltedValue: 6},
			{Name: "Bat Idol", Category: "Idols", ExaltedValue: 12},
			{Name: "Ancient Collarbone", Category: "Abyss", ExaltedValue: 40},
			{Name: "Uruk's Smelting", Category: "LineageSupportGems", ExaltedValue: 25},
			{Name: "Adaptive Alloy", Category: "Verisium", ExaltedValue: 15},
			{Name: "Bloodvial of Eldra", Category: "Forgemarks", ExaltedValue: 30},
			{Name: "Breach Tablet", BaseType: "Breach Tablet", Category: "PrecursorTablets", ExaltedValue: 0.5},
			{Name: "Headhunter", BaseType: "Heavy Belt", Category: "UniqueAccessories", ExaltedValue: 2000},
		},
	}

	// Step 1: Default config has all 14 category groups enabled; every item exports and Tablets emit Rarity Normal.
	cfg := DefaultConfig()
	compiledAll, classifiedAll, err := Compile(cfg, snap, "", time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Compile all categories failed: %v", err)
	}
	if len(classifiedAll.Items) != len(snap.Entries) {
		t.Fatalf("expected all %d items classified, got %d", len(snap.Entries), len(classifiedAll.Items))
	}
	for _, want := range []string{
		`"Liquid Isolation"`,
		`"Blazing Flux"`,
		`"Bat Idol"`,
		`"Ancient Collarbone"`,
		`"Uruk's Smelting"`,
		`"Adaptive Alloy"`,
		`"Bloodvial of Eldra"`,
		"Hide\n    Rarity Normal\n    BaseType == \"Breach Tablet\"",
		"Show\n    Rarity Unique\n    BaseType == \"Heavy Belt\"",
	} {
		if !strings.Contains(compiledAll, want) {
			t.Errorf("expected compiled filter to include %s", want)
		}
	}

	// Step 2: Disabling Uniques and Tablets (Normal) persists via Store and excludes them from compiled output.
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	cfg.DisabledCategories = []string{"uniques", catalog.GroupNormalTablets, "NotARealGroup", "Uniques"}
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save disabledCategories failed: %v", err)
	}
	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load disabledCategories failed: %v", err)
	}
	if len(reloaded.DisabledCategories) != 2 ||
		reloaded.DisabledCategories[0] != catalog.GroupNormalTablets ||
		reloaded.DisabledCategories[1] != catalog.GroupUniques {
		t.Fatalf("unexpected normalized DisabledCategories: %v", reloaded.DisabledCategories)
	}

	compiledFiltered, classifiedFiltered, err := Compile(reloaded, snap, "", time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatalf("Compile with disabled categories failed: %v", err)
	}
	if len(classifiedFiltered.Items) != len(snap.Entries)-2 {
		t.Fatalf("expected 2 disabled items excluded, got %d items", len(classifiedFiltered.Items))
	}
	if strings.Contains(compiledFiltered, `"Breach Tablet"`) || strings.Contains(compiledFiltered, `"Heavy Belt"`) {
		t.Fatalf("disabled category items leaked into compiled filter:\n%s", compiledFiltered)
	}
	if !strings.Contains(compiledFiltered, `"Uruk's Smelting"`) || !strings.Contains(compiledFiltered, `"Bat Idol"`) {
		t.Fatalf("enabled category items should remain in compiled filter")
	}
}

func TestBuiltInFilterThemes_ValidSyntaxAndNonDestructiveApply(t *testing.T) {
	themes := BuiltInThemes()
	if len(themes) != 3 {
		t.Fatalf("expected 3 built-in Filter Themes, got %d", len(themes))
	}

	// Step 1: Every built-in theme must have legal PoE2 styling bounds, 6 BasePreview swatches
	// (each carrying a canonical TierID), and compile cleanly.
	snap := sampleLootCatalog()
	now := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	for _, th := range themes {
		if len(th.Tiers) != 6 {
			t.Fatalf("theme %q expected 6 S-E tiers, got %d", th.ID, len(th.Tiers))
		}
		if len(th.BasePreview) != 6 {
			t.Fatalf("theme %q expected 6 BasePreview swatches, got %d", th.ID, len(th.BasePreview))
		}
		for _, sw := range th.BasePreview {
			if sw.Label == "" || sw.Category == "" || NormalizeLabelStartTier(sw.TierID) != sw.TierID {
				t.Errorf("theme %q has incomplete BasePreview swatch: %+v", th.ID, sw)
			}
		}
		cfg := DefaultConfig()
		cfg.ThemeID = th.ID
		cfg.Tiers = th.Tiers
		norm := cfg.Normalize()
		for i, tier := range norm.Tiers {
			if tier.FontSize != th.Tiers[i].FontSize || tier.BeamColor != th.Tiers[i].BeamColor ||
				tier.MinimapIcon != th.Tiers[i].MinimapIcon || tier.AlertSound != th.Tiers[i].AlertSound {
				t.Errorf("theme %q tier %q had out-of-bounds directives normalized away", th.ID, tier.ID)
			}
		}
		out, _, err := Compile(norm, snap, "", now)
		if err != nil {
			t.Fatalf("Compile theme %q failed: %v", th.ID, err)
		}
		if !strings.Contains(out, "SetBackgroundColor") || !strings.Contains(out, "PlayAlertSound") {
			t.Fatalf("theme %q compiled output missing expected directives", th.ID)
		}
	}

	// Step 2: Manager.ApplyTheme updates ThemeID and visual/audio style while preserving thresholds,
	// Show/Hide visibility, ApplyThemeToBase, DisabledCategories, Tier Overrides, BaseSource, and CustomRules.
	dir := t.TempDir()
	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	mgr, err := NewManager(store, nil, dir, filepath.Join(dir, OutputFileName), nil)
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	custom := DefaultConfig()
	custom.Enabled = true
	custom.LabelStartTier = TierA
	custom.ApplyThemeToBase = true
	custom.BaseSource = BaseSourceConfig{Mode: BaseModeNeverSink, NeverSinkPreset: "4-VERY-STRICT"}
	custom.Tiers[0].MinDivines = 2.5
	custom.Tiers[1].MinExalted = 35
	custom.Tiers[5].Visible = true // user flipped E-Tier -> Show
	custom.Overrides["exalted orb"] = TierB
	custom.DisabledCategories = []string{catalog.GroupUniques}
	custom.CustomRules = []CustomRule{{ID: "r1", Name: "Keep Maps", Enabled: true, RawBlock: "Show\n    Class == \"Waystones\""}}
	if _, err := mgr.SaveConfig(custom); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	applied, err := mgr.ApplyTheme(ThemeWraeclastClassic)
	if err != nil {
		t.Fatalf("ApplyTheme Wraeclast Classic+ failed: %v", err)
	}
	// Visual style switched to stock-authentic Wraeclast Classic+ while preserving LabelStartTier and ApplyThemeToBase.
	if applied.ThemeID != ThemeWraeclastClassic || applied.LabelStartTier != TierA || !applied.ApplyThemeToBase {
		t.Fatalf("expected ThemeID=%q LabelStartTier=%q ApplyThemeToBase=true, got %q / %q / %v", ThemeWraeclastClassic, TierA, applied.ThemeID, applied.LabelStartTier, applied.ApplyThemeToBase)
	}
	if applied.Tiers[0].BgColor != (RGBA{R: 255, G: 255, B: 255, A: 255}) ||
		applied.Tiers[0].TextColor != (RGBA{R: 204, G: 34, B: 110, A: 255}) ||
		applied.Tiers[0].BeamColor != "Pink" {
		t.Fatalf("expected stock-authentic Wraeclast Classic+ S-Tier style, got %+v", applied.Tiers[0])
	}
	if applied.Tiers[3].BorderColor.A != 0 || applied.Tiers[4].BorderColor.A != 0 || applied.Tiers[5].BorderColor.A != 0 {
		t.Fatalf("expected Wraeclast Classic+ C/D/E tiers to use borderless A=0, got C=%+v D=%+v E=%+v", applied.Tiers[3].BorderColor, applied.Tiers[4].BorderColor, applied.Tiers[5].BorderColor)
	}
	// Thresholds, visibility, overrides, disabled categories, base source, and custom rules MUST stay intact!
	if applied.Tiers[0].MinDivines != 2.5 || applied.Tiers[1].MinExalted != 35 || !applied.Tiers[5].Visible {
		t.Fatalf("ApplyTheme clobbered user thresholds or visibility: S=%+v A=%+v E=%+v", applied.Tiers[0], applied.Tiers[1], applied.Tiers[5])
	}
	if applied.Overrides["exalted orb"] != TierB ||
		len(applied.DisabledCategories) != 1 || applied.DisabledCategories[0] != catalog.GroupUniques ||
		applied.BaseSource.NeverSinkPreset != "4-VERY-STRICT" ||
		len(applied.CustomRules) != 1 {
		t.Fatalf("ApplyTheme clobbered non-style config fields: %+v", applied)
	}

	// Switch to Vaal Arcana and verify crimson/magenta/violet styling + unknown theme rejection.
	vaal, err := mgr.ApplyTheme(ThemeVaalArcana)
	if err != nil {
		t.Fatalf("ApplyTheme Vaal Arcana failed: %v", err)
	}
	if vaal.ThemeID != ThemeVaalArcana || vaal.Tiers[0].BgColor != (RGBA{R: 220, G: 38, B: 38, A: 252}) || vaal.Tiers[1].BeamColor != "Pink" || vaal.Tiers[2].BeamColor != "Purple" {
		t.Fatalf("unexpected Vaal Arcana palette: ThemeID=%q S=%+v A=%+v B=%+v", vaal.ThemeID, vaal.Tiers[0], vaal.Tiers[1], vaal.Tiers[2])
	}
	if _, err := mgr.ApplyTheme("nonexistent_theme"); err == nil {
		t.Fatalf("expected error for unknown theme ID")
	}

	// Step 3: ResetDefaultPalette restores ThemeID to obsidian_gold and LabelStartTier to tier_s
	// while preserving ApplyThemeToBase.
	resetCfg, err := mgr.ResetDefaultPalette()
	if err != nil {
		t.Fatalf("ResetDefaultPalette: %v", err)
	}
	if resetCfg.ThemeID != ThemeObsidianGold || resetCfg.LabelStartTier != TierS || !resetCfg.ApplyThemeToBase {
		t.Fatalf("expected ResetDefaultPalette to restore ThemeID=%q LabelStartTier=%q and keep ApplyThemeToBase=true, got %q / %q / %v", ThemeObsidianGold, TierS, resetCfg.ThemeID, resetCfg.LabelStartTier, resetCfg.ApplyThemeToBase)
	}
}

func TestRestyleBaseFilter_NonDestructiveSemanticsAndGuards(t *testing.T) {
	// Representative NeverSink PoE2 excerpt covering tagged rules, Continue decorators,
	// Hide layers, PlayEffect Temp, PlayEffect None, MinimapIcon -1, transparent BG, and untagged blocks.
	sampleBase := strings.Join([]string{
		"# Header comment stays untouched",
		"Show # $type->waystones $tier->high !maps_high",
		"    Class == \"Waystones\"",
		"    WaystoneTier >= 15",
		"    SetFontSize 44",
		"    SetTextColor 0 0 0 255 # inline comment",
		"    SetBorderColor 0 0 0 255",
		"    SetBackgroundColor 235 235 235 255",
		"    PlayAlertSound 5 300",
		"    PlayEffect White Temp",
		"    MinimapIcon 0 Red Square",
		"",
		"Show # $type->gold $tier->stack3 !gold_large",
		"    BaseType == \"Gold\"",
		"    StackSize >= 5000",
		"    SetFontSize 35",
		"    SetTextColor 235 200 110 255",
		"    SetBorderColor 235 200 110 200",
		"    SetBackgroundColor 20 20 0 220",
		"    PlayEffect Yellow Temp",
		"",
		"Show # $type->decorators->corrupted !exotics_corrupt",
		"    Corrupted True",
		"    SetBorderColor 210 0 0 255",
		"    Continue",
		"",
		"Show # $type->utility->reset !utility_decoremovernormal",
		"    Rarity Normal",
		"    SetBorderColor 0 0 0 0",
		"    PlayEffect None",
		"    MinimapIcon -1",
		"    Continue",
		"",
		"Hide # $type->hidelayer $tier->normal !utility_minimize",
		"    Rarity Normal",
		"    SetFontSize 18",
		"    SetTextColor 100 100 100 200",
		"    SetBackgroundColor 0 0 0 0",
		"",
		"Show # $type->waystones $tier->decomap1 !maps_deco1",
		"    WaystoneTier >= 15",
		"    Class == \"Waystones\"",
		"    SetFontSize 42",
		"    SetBorderColor 0 0 0 255",
		"    Continue",
		"",
		"Show # $type->special->alwaysshow $tier->any !exotics_dtier",
		"    AlwaysShow True",
		"    SetFontSize 40",
		"    SetTextColor 0 240 190 255",
		"    PlayEffect Blue Temp",
		"",
		"Show # Custom hand-written untagged rule",
		"    BaseType == \"Mirror of Kalandra\"",
		"    SetTextColor 12 34 56 255",
		"    SetBackgroundColor 78 90 12 255",
		"    PlayEffect Green",
		"",
	}, "\n")

	snap := sampleLootCatalog()
	now := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)

	// Step 1: ApplyThemeToBase=false (default) leaves Section 3 byte-for-byte identical to source.
	cfgOff := DefaultConfig()
	if cfgOff.ApplyThemeToBase {
		t.Fatalf("expected DefaultConfig().ApplyThemeToBase to be false")
	}
	if cfgOff.ThemeID != ThemeObsidianGold {
		t.Fatalf("expected DefaultConfig().ThemeID to be %q, got %q", ThemeObsidianGold, cfgOff.ThemeID)
	}
	cfgOff.ThemeID = ThemeWraeclastClassic
	outOff, _, err := Compile(cfgOff, snap, sampleBase, now)
	if err != nil {
		t.Fatalf("Compile ApplyThemeToBase=false: %v", err)
	}
	if !strings.Contains(outOff, sampleBase) {
		t.Fatalf("expected Section 3 untouched when ApplyThemeToBase=false")
	}

	// Step 2: ApplyThemeToBase=true with LabelStartTier=TierE (full box mode) restyles all tagged
	// blocks in-place while preserving conditions, SetFontSize, PlayAlertSound, Continue, Hide, and untagged blocks.
	cfgOn := DefaultConfig()
	cfgOn.ThemeID = ThemeWraeclastClassic
	cfgOn.LabelStartTier = TierE
	cfgOn.ApplyThemeToBase = true
	cfgOn.CustomRules = []CustomRule{{
		ID:       "user-custom",
		Name:     "Custom Stay Untouched",
		Enabled:  true,
		RawBlock: "Show # $type->waystones !maps_high\n    BaseType == \"Special Relic\"\n    SetTextColor 11 22 33 255",
	}}
	outOn, _, err := Compile(cfgOn, snap, sampleBase, now)
	if err != nil {
		t.Fatalf("Compile ApplyThemeToBase=true: %v", err)
	}

	// Section 1 Custom Rules MUST NEVER be restyled even if they contain NeverSink-like comment tags.
	if !strings.Contains(outOn, "    SetTextColor 11 22 33 255") {
		t.Fatalf("Section 1 Custom Rule was unexpectedly restyled")
	}

	// Tagged Waystone High block gets Wraeclast Classic+ colors, preserves inline comment, PlayEffect Temp,
	// MinimapIcon size (0) & shape (Square), SetFontSize 44, PlayAlertSound 5 300, and conditions.
	for _, want := range []string{
		"    Class == \"Waystones\"",
		"    WaystoneTier >= 15",
		"    SetFontSize 44",
		"    SetTextColor 255 255 255 255 # inline comment",
		"    SetBorderColor 235 235 235 235",
		"    SetBackgroundColor 6 6 6 238",
		"    PlayAlertSound 5 300",
		"    PlayEffect White Temp",
		"    MinimapIcon 0 White Square",
	} {
		if !strings.Contains(outOn, want) {
			t.Errorf("Wraeclast Classic+ Waystone block missing %q", want)
		}
	}

	// Gold large block in Wraeclast Classic+ turns off border (0 0 0 0) and uses dark translucent plate.
	for _, want := range []string{
		"    SetTextColor 235 212 152 255",
		"    SetBorderColor 0 0 0 0",
		"    SetBackgroundColor 0 0 0 215",
		"    PlayEffect Yellow Temp",
	} {
		if !strings.Contains(outOn, want) {
			t.Errorf("Wraeclast Classic+ Gold block missing %q", want)
		}
	}

	// Continue decorator (!exotics_corrupt) MUST keep ONLY SetBorderColor + Continue (zero injected directives).
	corruptStart := strings.Index(outOn, "Show # $type->decorators->corrupted !exotics_corrupt")
	corruptEnd := strings.Index(outOn, "Show # $type->utility->reset !utility_decoremovernormal")
	if corruptStart < 0 || corruptEnd <= corruptStart {
		t.Fatalf("could not locate corrupted decorator block")
	}
	corruptBlock := outOn[corruptStart:corruptEnd]
	if !strings.Contains(corruptBlock, "    SetBorderColor 220 48 48 235") || !strings.Contains(corruptBlock, "    Continue") {
		t.Errorf("unexpected corrupted decorator block:\n%s", corruptBlock)
	}
	for _, forbidden := range []string{"SetBackgroundColor", "SetTextColor", "PlayEffect", "MinimapIcon"} {
		if strings.Contains(corruptBlock, forbidden) {
			t.Errorf("Continue decorator unexpectedly gained injected %s:\n%s", forbidden, corruptBlock)
		}
	}

	// Decorator remover MUST preserve SetBorderColor 0 0 0 0, PlayEffect None, and MinimapIcon -1.
	resetStart := corruptEnd
	resetEnd := strings.Index(outOn, "Hide # $type->hidelayer")
	resetBlock := outOn[resetStart:resetEnd]
	for _, want := range []string{"    SetBorderColor 0 0 0 0", "    PlayEffect None", "    MinimapIcon -1", "    Continue"} {
		if !strings.Contains(resetBlock, want) {
			t.Errorf("decorator remover lost %q:\n%s", want, resetBlock)
		}
	}

	// Hide block MUST preserve transparent background (alpha 0) and NEVER gain beams/icons/sounds.
	hideStart := resetEnd
	hideEnd := strings.Index(outOn, "Show # $type->waystones $tier->decomap1 !maps_deco1")
	hideBlock := outOn[hideStart:hideEnd]
	if !strings.Contains(hideBlock, "    SetBackgroundColor 0 0 0 0") || !strings.Contains(hideBlock, "    SetTextColor 170 158 130 220") {
		t.Errorf("Hide block was not restyled cleanly:\n%s", hideBlock)
	}
	for _, forbidden := range []string{"PlayEffect", "MinimapIcon", "PlayAlertSound"} {
		if strings.Contains(hideBlock, forbidden) {
			t.Errorf("Hide block unexpectedly gained %s:\n%s", forbidden, hideBlock)
		}
	}

	// Waystone border decorator (!maps_deco1) matches Waystone High border (crisp white in Wraeclast Classic+),
	// and special->alwaysshow (which omits SetBackgroundColor) keeps bright text under Obsidian & Gold.
	if !strings.Contains(outOn[hideEnd:], "    SetBorderColor 235 235 235 235\n    Continue") {
		t.Errorf("expected !maps_deco1 to use Wraeclast Classic+ white Waystone border")
	}
	obsRestyled := RestyleBaseFilter(sampleBase, ThemeObsidianGold, TierE)
	if !strings.Contains(obsRestyled, "    AlwaysShow True\n    SetFontSize 40\n    SetTextColor 94 242 200 255\n    PlayEffect Cyan Temp") {
		t.Errorf("expected special->alwaysshow to keep bright cyan text under Obsidian & Gold:\n%s", obsRestyled)
	}

	// Untagged hand-written block in Section 3 MUST remain byte-for-byte untouched.
	for _, want := range []string{
		"    SetTextColor 12 34 56 255",
		"    SetBackgroundColor 78 90 12 255",
		"    PlayEffect Green",
	} {
		if !strings.Contains(outOn, want) {
			t.Errorf("untagged hand-written block was unexpectedly modified, missing %q", want)
		}
	}

	// Step 3: Built-in Minimal PoE2 template restyles cleanly under all 3 built-in themes.
	minBase := MinimalPoE2BaseFilter()
	for _, th := range []struct {
		id         string
		wantWayBg  string
		wantBeam   string
	}{
		{ThemeObsidianGold, "SetBackgroundColor 8 36 32 245", "PlayEffect Cyan"},
		{ThemeWraeclastClassic, "SetBackgroundColor 6 6 6 238", "PlayEffect White"},
		{ThemeVaalArcana, "SetBackgroundColor 43 13 30 245", "PlayEffect Pink"},
	} {
		restyled := RestyleBaseFilter(minBase, th.id, TierE)
		if !strings.Contains(restyled, th.wantWayBg) || !strings.Contains(restyled, th.wantBeam) {
			t.Errorf("MinimalPoE2BaseFilter restyled for %q missing %q or %q", th.id, th.wantWayBg, th.wantBeam)
		}
	}

	// Step 4: Legacy v1.2-v1.6 lootfilter.json (5-tier IDs tier_divine..tier_low) migrates cleanly:
	// resets Tiers to the active ThemeID's 6-tier S-E palette, remaps Overrides & LabelStartTier,
	// and preserves Enabled, AutoSync, ThemeID, ApplyThemeToBase, BaseSource, DisabledCategories, and CustomRules.
	legacyDir := t.TempDir()
	legacyJSON := `{
		"enabled": true,
		"autoSync": true,
		"themeId": "wraeclast_classic",
		"labelStartTier": "tier_high",
		"applyThemeToBase": true,
		"baseSource": {"mode": "neversink", "neversinkPreset": "3-STRICT"},
		"tiers": [
			{"id": "tier_divine", "name": "Divine+", "minExalted": 100, "visible": true, "fontSize": 45},
			{"id": "tier_high", "name": "High", "minExalted": 20, "visible": true, "fontSize": 41},
			{"id": "tier_valuable", "name": "Valuable", "minExalted": 5, "visible": true, "fontSize": 37},
			{"id": "tier_standard", "name": "Standard", "minExalted": 1, "visible": true, "fontSize": 33},
			{"id": "tier_low", "name": "Low", "minExalted": 0, "visible": false, "fontSize": 28}
		],
		"overrides": {
			"Orb of Alchemy": "tier_high",
			"Chaos Orb": "tier_valuable",
			"Scroll of Wisdom": "tier_low"
		},
		"disabledCategories": ["Uniques"],
		"customRules": [{"id": "c1", "name": "Keep Maps", "enabled": true, "rawBlock": "Show\n    Class == \"Waystones\""}]
	}`
	if err := os.WriteFile(filepath.Join(legacyDir, ConfigFileName), []byte(legacyJSON), 0o600); err != nil {
		t.Fatalf("write legacy config: %v", err)
	}
	legacyStore, err := NewStore(legacyDir)
	if err != nil {
		t.Fatalf("NewStore legacy: %v", err)
	}
	loaded, err := legacyStore.Load()
	if err != nil {
		t.Fatalf("Load legacy config: %v", err)
	}
	if loaded.ThemeID != ThemeWraeclastClassic || loaded.LabelStartTier != TierA || !loaded.ApplyThemeToBase {
		t.Fatalf("legacy migration theme/startTier mismatch: theme=%q start=%q applyBase=%v", loaded.ThemeID, loaded.LabelStartTier, loaded.ApplyThemeToBase)
	}
	if len(loaded.Tiers) != 6 || loaded.Tiers[0].ID != TierS || loaded.Tiers[4].ID != TierD || loaded.Tiers[5].ID != TierE {
		t.Fatalf("legacy migration expected 6 S-E tiers, got %d (%+v)", len(loaded.Tiers), loaded.Tiers)
	}
	if loaded.Tiers[0].BgColor != (RGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Fatalf("legacy migration should use active ThemeID (Wraeclast Classic+) 6-tier palette, got S-Tier=%+v", loaded.Tiers[0])
	}
	if loaded.Overrides["orb of alchemy"] != TierA || loaded.Overrides["chaos orb"] != TierB || loaded.Overrides["scroll of wisdom"] != TierE {
		t.Fatalf("legacy migration failed to remap Overrides cleanly: %+v", loaded.Overrides)
	}
	if loaded.BaseSource.NeverSinkPreset != "3-STRICT" || len(loaded.DisabledCategories) != 1 || len(loaded.CustomRules) != 1 {
		t.Fatalf("legacy migration clobbered BaseSource/DisabledCategories/CustomRules: %+v", loaded)
	}

	// Minimal legacy config omitting themeId, labelStartTier, and tiers defaults to obsidian_gold + tier_s + false.
	minimalDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(minimalDir, ConfigFileName), []byte(`{"enabled":true,"autoSync":true,"baseSource":{"mode":"minimal"}}`), 0o600); err != nil {
		t.Fatalf("write minimal legacy config: %v", err)
	}
	minStore, err := NewStore(minimalDir)
	if err != nil {
		t.Fatalf("NewStore minimal: %v", err)
	}
	minLoaded, err := minStore.Load()
	if err != nil {
		t.Fatalf("Load minimal legacy: %v", err)
	}
	if minLoaded.ThemeID != ThemeObsidianGold || minLoaded.LabelStartTier != TierS || minLoaded.ApplyThemeToBase || len(minLoaded.Tiers) != 6 {
		t.Fatalf("minimal legacy defaults mismatch: %+v", minLoaded)
	}
}

func TestStartingTier_EconomyAndBaseFilterMinimalStyling(t *testing.T) {
	snap := sampleLootCatalog()
	now := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	// Section 2 (Economy Tiers): default LabelStartTier=TierS styles ONLY S-Tier with border+bg.
	// A-Tier (Cyan beam) & B-Tier (Blue beam) emit beam-matched SetTextColor with NO border/bg.
	// C-Tier (no beam), D-Tier (Hide), & E-Tier (Hide) emit NO SetTextColor, NO border, and NO bg.
	cfg := DefaultConfig()
	if cfg.LabelStartTier != TierS {
		t.Fatalf("expected DefaultConfig().LabelStartTier=%q, got %q", TierS, cfg.LabelStartTier)
	}
	outS, _, err := Compile(cfg, snap, "", now)
	if err != nil {
		t.Fatalf("Compile default starting tier: %v", err)
	}

	sliceBetween := func(src, startMarker, endMarker string) string {
		s := strings.Index(src, startMarker)
		if s < 0 {
			t.Fatalf("missing marker %q", startMarker)
		}
		if endMarker == "" {
			return src[s:]
		}
		e := strings.Index(src[s:], endMarker)
		if e < 0 {
			t.Fatalf("missing end marker %q after %q", endMarker, startMarker)
		}
		return src[s : s+e]
	}

	sSec := sliceBetween(outS, "# --- Economy Tier: S-Tier (Show) ---", "# --- Economy Tier: A-Tier (Show) ---")
	aSec := sliceBetween(outS, "# --- Economy Tier: A-Tier (Show) ---", "# --- Economy Tier: B-Tier (Show) ---")
	bSec := sliceBetween(outS, "# --- Economy Tier: B-Tier (Show) ---", "# --- Economy Tier: C-Tier (Show) ---")
	cSec := sliceBetween(outS, "# --- Economy Tier: C-Tier (Show) ---", "# --- Economy Tier: D-Tier (Hide) ---")
	dSec := sliceBetween(outS, "# --- Economy Tier: D-Tier (Hide) ---", "# --- Economy Tier: E-Tier (Hide) ---")
	eSec := sliceBetween(outS, "# --- Economy Tier: E-Tier (Hide) ---", "")

	// S-Tier keeps full border + background + configured text.
	for _, want := range []string{"SetBackgroundColor 245 198 66 250", "SetBorderColor 255 250 230 255", "SetTextColor 15 12 10 255"} {
		if !strings.Contains(sSec, want) {
			t.Errorf("S-Tier missing %q:\n%s", want, sSec)
		}
	}
	// A-Tier (Cyan beam) & B-Tier (Blue beam) omit border/bg and match text color to beam.
	if !strings.Contains(aSec, "SetTextColor 84 224 216 255") || !strings.Contains(aSec, "PlayEffect Cyan") {
		t.Errorf("A-Tier below Starting Tier expected Cyan beam-matched text:\n%s", aSec)
	}
	if strings.Contains(aSec, "SetBorderColor") || strings.Contains(aSec, "SetBackgroundColor") {
		t.Errorf("A-Tier below Starting Tier must omit border/bg:\n%s", aSec)
	}
	if !strings.Contains(bSec, "SetTextColor 104 178 255 255") || !strings.Contains(bSec, "PlayEffect Blue") {
		t.Errorf("B-Tier below Starting Tier expected Blue beam-matched text:\n%s", bSec)
	}
	if strings.Contains(bSec, "SetBorderColor") || strings.Contains(bSec, "SetBackgroundColor") {
		t.Errorf("B-Tier below Starting Tier must omit border/bg:\n%s", bSec)
	}
	// C-Tier (no beam), D-Tier (Hide), & E-Tier (Hide) omit SetTextColor, SetBorderColor, SetBackgroundColor completely.
	for _, sec := range []struct {
		name string
		body string
	}{{"C-Tier", cSec}, {"D-Tier", dSec}, {"E-Tier", eSec}} {
		for _, forbidden := range []string{"SetTextColor", "SetBorderColor", "SetBackgroundColor"} {
			if strings.Contains(sec.body, forbidden) {
				t.Errorf("%s below Starting Tier (beamless/hidden) must omit %s:\n%s", sec.name, forbidden, sec.body)
			}
		}
	}

	// Sliding LabelStartTier down to TierA gives A-Tier its full box while B-Tier stays minimal.
	cfg.LabelStartTier = TierA
	outA, _, err := Compile(cfg, snap, "", now)
	if err != nil {
		t.Fatalf("Compile TierA: %v", err)
	}
	aBoxed := sliceBetween(outA, "# --- Economy Tier: A-Tier (Show) ---", "# --- Economy Tier: B-Tier (Show) ---")
	bMinimal := sliceBetween(outA, "# --- Economy Tier: B-Tier (Show) ---", "# --- Economy Tier: C-Tier (Show) ---")
	if !strings.Contains(aBoxed, "SetBackgroundColor 7 28 26 245") || !strings.Contains(aBoxed, "SetBorderColor 45 212 191 255") {
		t.Errorf("A-Tier at Starting Tier=A expected full box:\n%s", aBoxed)
	}
	if strings.Contains(bMinimal, "SetBackgroundColor") || strings.Contains(bMinimal, "SetBorderColor") {
		t.Errorf("B-Tier below Starting Tier=A must stay borderless/bg-less:\n%s", bMinimal)
	}

	// Section 3 (Base Filter Restyler): verify S / A / C / D / E tiers, Continue decorators,
	// !utility_decoremovermagic alpha-0 retention, trailing PlayEffect None, and Hide blocks.
	baseSample := strings.Join([]string{
		"Show # $type->currency !apex_mirror",
		"    BaseType == \"Mirror of Kalandra\"",
		"    SetFontSize 45",
		"    SetTextColor 255 0 0 255",
		"    SetBorderColor 255 0 0 255",
		"    SetBackgroundColor 255 255 255 255",
		"    PlayEffect Red",
		"",
		"Show # $type->waystones $tier->high !maps_high",
		"    Class == \"Waystones\"",
		"    SetFontSize 44",
		"    SetTextColor 0 0 0 255",
		"    SetBorderColor 0 0 0 255",
		"    SetBackgroundColor 235 235 235 255",
		"    PlayEffect White Temp",
		"",
		"Show # $type->currency $tier->c !currency_c",
		"    BaseType == \"Exalted Orb\"",
		"    SetFontSize 34",
		"    SetTextColor 200 200 200 255",
		"    SetBorderColor 150 150 150 200",
		"    SetBackgroundColor 20 20 20 220",
		"",
		"Show # $type->currency $tier->d !currency_d",
		"    BaseType == \"Orb of Alchemy\"",
		"    SetFontSize 30",
		"    SetTextColor 180 180 180 255",
		"    SetBackgroundColor 20 20 20 200",
		"",
		"Show # $type->decorators->corrupted !exotics_corrupt",
		"    Corrupted True",
		"    SetBorderColor 210 0 0 255",
		"    Continue",
		"",
		"Show # $type->utility->reset !utility_decoremovermagic",
		"    Rarity Magic",
		"    SetTextColor 136 136 255 255",
		"    SetBorderColor 0 0 0 0",
		"    SetBackgroundColor 20 20 0 240",
		"    PlayEffect None",
		"    MinimapIcon -1",
		"    Continue",
		"",
		"Show # $type->gold $tier->stack3 !gold_large",
		"    BaseType == \"Gold\"",
		"    SetTextColor 235 200 110 255",
		"    SetBackgroundColor 20 20 0 220",
		"    PlayEffect Yellow",
		"    PlayEffect None",
		"",
		"Hide # $type->hidelayer $tier->normal !utility_minimize",
		"    Rarity Normal",
		"    SetFontSize 18",
		"    SetTextColor 100 100 100 200",
		"    SetBackgroundColor 0 0 0 0",
		"    PlayEffect Grey",
		"",
	}, "\n")

	// Starting Tier = S-Tier: ONLY Apex stays boxed; A-Tier Waystone strips bg/border & gets White beam text;
	// beamless C/D blocks strip bg/border/text; Corrupted Continue strips SetBorderColor;
	// !utility_decoremovermagic keeps alpha-0 border & strips opaque bg/text; trailing PlayEffect None & Hide strip SetTextColor.
	resS := RestyleBaseFilter(baseSample, ThemeWraeclastClassic, TierS)
	apexBlock := sliceBetween(resS, "Show # $type->currency !apex_mirror", "Show # $type->waystones")
	wayBlock := sliceBetween(resS, "Show # $type->waystones", "Show # $type->currency $tier->c")
	curCBlock := sliceBetween(resS, "Show # $type->currency $tier->c", "Show # $type->currency $tier->d")
	curDBlock := sliceBetween(resS, "Show # $type->currency $tier->d", "Show # $type->decorators->corrupted")
	corruptBlock := sliceBetween(resS, "Show # $type->decorators->corrupted", "Show # $type->utility->reset")
	resetBlock := sliceBetween(resS, "Show # $type->utility->reset", "Show # $type->gold")
	mutedGoldBlock := sliceBetween(resS, "Show # $type->gold", "Hide # $type->hidelayer")
	hideBlock := sliceBetween(resS, "Hide # $type->hidelayer", "")

	if !strings.Contains(apexBlock, "SetBackgroundColor 255 255 255 255") || !strings.Contains(apexBlock, "SetBorderColor 255 255 255 255") {
		t.Errorf("Apex block at Starting Tier=S should keep full box:\n%s", apexBlock)
	}
	if strings.Contains(wayBlock, "SetBackgroundColor") || strings.Contains(wayBlock, "SetBorderColor") ||
		!strings.Contains(wayBlock, "SetTextColor 242 242 242 255") || !strings.Contains(wayBlock, "PlayEffect White Temp") {
		t.Errorf("Waystone High below Starting Tier=S expected stripped box + White beam text:\n%s", wayBlock)
	}
	for _, blk := range []string{curCBlock, curDBlock} {
		for _, forbidden := range []string{"SetBackgroundColor", "SetBorderColor", "SetTextColor"} {
			if strings.Contains(blk, forbidden) {
				t.Errorf("Beamless C/D currency below Starting Tier=S must omit %s:\n%s", forbidden, blk)
			}
		}
	}
	if strings.Contains(corruptBlock, "SetBorderColor") || !strings.Contains(corruptBlock, "    Continue") {
		t.Errorf("Corrupted Continue decorator below Starting Tier=S must strip SetBorderColor:\n%s", corruptBlock)
	}
	if !strings.Contains(resetBlock, "    SetBorderColor 0 0 0 0") || !strings.Contains(resetBlock, "    PlayEffect None") ||
		strings.Contains(resetBlock, "SetBackgroundColor") || strings.Contains(resetBlock, "SetTextColor") {
		t.Errorf("!utility_decoremovermagic must keep alpha-0 border reset and strip opaque bg/text:\n%s", resetBlock)
	}
	if strings.Contains(mutedGoldBlock, "SetTextColor") || strings.Contains(mutedGoldBlock, "SetBackgroundColor") {
		t.Errorf("Show block muted by final PlayEffect None must strip SetTextColor and SetBackgroundColor:\n%s", mutedGoldBlock)
	}
	if strings.Contains(hideBlock, "SetTextColor") || !strings.Contains(hideBlock, "    SetBackgroundColor 0 0 0 0") {
		t.Errorf("Hide block below Starting Tier must strip SetTextColor while preserving alpha-0 bg:\n%s", hideBlock)
	}

	// Sliding Starting Tier down to TierC boxes !currency_c (TierC) while keeping !currency_d (TierD) minimal!
	resC := RestyleBaseFilter(baseSample, ThemeObsidianGold, TierC)
	curCBoxed := sliceBetween(resC, "Show # $type->currency $tier->c", "Show # $type->currency $tier->d")
	curDMinimal := sliceBetween(resC, "Show # $type->currency $tier->d", "Show # $type->decorators->corrupted")
	if !strings.Contains(curCBoxed, "SetBackgroundColor 18 20 26 225") || !strings.Contains(curCBoxed, "SetBorderColor 180 154 114 215") {
		t.Errorf("!currency_c at Starting Tier=C should be boxed:\n%s", curCBoxed)
	}
	if strings.Contains(curDMinimal, "SetBackgroundColor") || strings.Contains(curDMinimal, "SetTextColor") {
		t.Errorf("!currency_d below Starting Tier=C must stay minimal:\n%s", curDMinimal)
	}

	// Invalid LabelStartTier normalizes cleanly to TierS; legacy IDs remap to S..E.
	if got := NormalizeLabelStartTier("not_a_tier"); got != TierS {
		t.Errorf("NormalizeLabelStartTier(invalid) = %q, want %q", got, TierS)
	}
	if got := NormalizeLabelStartTier("tier_low"); got != TierE {
		t.Errorf("NormalizeLabelStartTier(tier_low) = %q, want %q", got, TierE)
	}
}

func TestClassifyBaseBlockHeader_SixTierEconomyTags(t *testing.T) {
	cases := []struct {
		header   string
		wantRole baseStyleRole
		wantTier string
	}{
		{"Show # $type->xenotiering $tier->s !apex_stier", roleApex, TierS},
		{"Show # $type->currency $tier->a !currency_a", roleEconomyHigh, TierA},
		{"Show # $type->currency $tier->b !currency_b", roleEconomyMid, TierB},
		{"Show # $type->currency $tier->c !currency_c", roleEconomyC, TierC},
		{"Show # $type->currency $tier->d !currency_d", roleEconomyLow, TierD},
		{"Show # $type->currency $tier->e !currency_e", roleHideMuted, TierE},
		{"Show # $type->currency $tier->supplymagic !currency_supply2", roleHideMuted, TierE},
		{"Show # $type->fragments $tier->a !fragments_a", roleEconomyHigh, TierA},
		{"Show # $type->fragments $tier->b !fragments_b", roleEconomyMid, TierB},
		{"Show # $type->fragments $tier->c !fragments_c", roleEconomyC, TierC},
		{"Show # $type->fragments $tier->d !fragments_d", roleEconomyLow, TierD},
		{"Show # $type->xenotiering $tier->a !xeno_a", roleEconomyHigh, TierA},
		{"Show # $type->xenotiering $tier->b !xeno_b", roleEconomyMid, TierB},
		{"Show # $type->xenotiering $tier->c !xeno_c", roleEconomyC, TierC},
		{"Show # $type->xenotiering $tier->d !xeno_d", roleEconomyLow, TierD},
		{"Show # $type->xenotiering $tier->special", roleEconomyHigh, TierA},
	}

	for _, tc := range cases {
		role, ok := classifyBaseBlockHeader(tc.header)
		if !ok {
			t.Errorf("classifyBaseBlockHeader(%q) returned ok=false", tc.header)
			continue
		}
		if role != tc.wantRole || roleTierID(role) != tc.wantTier {
			t.Errorf("classifyBaseBlockHeader(%q) = (%q, tier %q), want (%q, tier %q)",
				tc.header, role, roleTierID(role), tc.wantRole, tc.wantTier)
		}
	}
}
