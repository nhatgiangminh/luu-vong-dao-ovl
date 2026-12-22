package overlay_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/overlay"
)

const divineOrbSnapshot = `Item Class: Stackable Currency
Rarity: Currency
Divine Orb
--------
Stack Size: 1/20
--------
Randomises the values of the random modifiers on an item
`

const exaltedStackSnapshot = `Item Class: Stackable Currency
Rarity: Currency
Exalted Orb
--------
Stack Size: 150/20
--------
Augments a rare item with a new random modifier
`

const subExaltedCurrencySnapshot = `Item Class: Stackable Currency
Rarity: Currency
Orb of Augmentation
--------
Stack Size: 1/30
--------
Augments a magic item with a new random modifier
`

const breachstoneSnapshot = `Item Class: Map Fragments
Rarity: Normal
Breachstone
--------
Open a portal to the Twisted Domain
`

const ironRuneSnapshot = `Item Class: Socketable
Rarity: Currency
Iron Rune
--------
Stack Size: 4/10
--------
Martial Weapon: 20% increased Physical Damage
`

const soulCoreSnapshot = `Item Class: Socketable
Rarity: Currency
Soul Core of Azcapa
--------
Stack Size: 1/10
--------
Martial Weapon: +15 to Spirit
`

const essenceSnapshot = `Item Class: Stackable Currency
Rarity: Currency
Greater Essence of Torment
--------
Stack Size: 2/10
--------
Upgrades a magic item to a rare item with one guaranteed Lightning modifier
`

const catalystSnapshot = `Item Class: Stackable Currency
Rarity: Currency
Flesh Catalyst
--------
Stack Size: 10/10
--------
Adds quality that enhances Life modifiers on a ring or amulet
`

const omenSnapshot = `Item Class: Omen
Rarity: Currency
Omen of Whittling
--------
While this item is active in your inventory your next Chaos Orb will remove the lowest level modifier
`

const uncutGemSnapshot = `Item Class: Uncut Skill Gems
Rarity: Currency
Uncut Skill Gem
--------
Level: 20
--------
Right click to engrave a Skill Gem
`

const identifiedUniqueAdvancedSnapshot = `Item Class: Amulets
Rarity: Unique
Astramentis
Stellar Amulet
--------
Requirements:
Level: 24
--------
Item Level: 81
--------
{ Implicit Modifier }
+7 to all Attributes (implicit)
--------
{ Explicit Modifier }
+98(80-100) to all Attributes
`

const unidentifiedSharedUniqueSnapshot = `Item Class: Amulets
Rarity: Unique
Stellar Amulet
--------
Item Level: 79
--------
Unidentified
`

const unidentifiedSingleUniqueSnapshot = `Item Class: Belts
Rarity: Unique
Utility Belt
--------
Item Level: 80
--------
Unidentified
`

const unidentifiedRareSnapshot = `Item Class: Rings
Rarity: Rare
Breach Ring
--------
Item Level: 82
--------
Unidentified
`

const identifiedRareGearSnapshot = `Item Class: Quarterstaves
Rarity: Rare
Bramble Pillar
Gothic Quarterstaff
--------
Item Level: 81
--------
{ Prefix Modifier "Flaring" (Tier: 1) }
Adds 24 to 42 Physical Damage
{ Suffix Modifier "of the Tempest" (Tier: 2) }
+36% to Lightning Resistance
`

type fakeClipboard struct {
	mu           sync.Mutex
	text         string
	hasText      bool
	readErr      error
	captureText  string
	captureChg   bool
	captureErr   error
	captureCalls int
	writeCalls   []string
	onCapture    func()
}

func (f *fakeClipboard) ReadText() (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.readErr != nil {
		return "", false, f.readErr
	}
	return f.text, f.hasText, nil
}

func (f *fakeClipboard) WriteText(text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.text = text
	f.hasText = true
	f.writeCalls = append(f.writeCalls, text)
	return nil
}

func (f *fakeClipboard) CaptureItemSnapshot(context.Context) (string, bool, error) {
	f.mu.Lock()
	f.captureCalls++
	hook := f.onCapture
	f.mu.Unlock()

	if hook != nil {
		hook()
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if f.captureChg {
		f.text = f.captureText
		f.hasText = true
	}
	return f.captureText, f.captureChg, f.captureErr
}

type showCall struct {
	pos     overlay.Point
	size    overlay.Size
	payload overlay.TooltipPayload
}

type fakeDesktop struct {
	mu        sync.Mutex
	cursor    overlay.Point
	workArea  overlay.Rect
	dpiScale  float64
	shows     []showCall
	hideCount int
	hideCh    chan struct{}
}

func newFakeDesktop(cursor overlay.Point, workArea overlay.Rect) *fakeDesktop {
	return &fakeDesktop{
		cursor:   cursor,
		workArea: workArea,
		dpiScale: 1.0,
		hideCh:   make(chan struct{}, 16),
	}
}

func (d *fakeDesktop) CursorPos() (overlay.Point, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.cursor, nil
}

func (d *fakeDesktop) SetCursor(pt overlay.Point) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.cursor = pt
}

func (d *fakeDesktop) MonitorAt(overlay.Point) (overlay.MonitorInfo, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return overlay.MonitorInfo{
		WorkArea: d.workArea,
		DPIScale: d.dpiScale,
	}, nil
}

func (d *fakeDesktop) ShowTooltip(pos overlay.Point, size overlay.Size, payload overlay.TooltipPayload) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.shows = append(d.shows, showCall{pos: pos, size: size, payload: payload})
	return nil
}

func (d *fakeDesktop) HideTooltip() error {
	d.mu.Lock()
	d.hideCount++
	d.mu.Unlock()
	select {
	case d.hideCh <- struct{}{}:
	default:
	}
	return nil
}

func (d *fakeDesktop) lastShow() showCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.shows[len(d.shows)-1]
}

func (d *fakeDesktop) showCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.shows)
}

func (d *fakeDesktop) hides() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.hideCount
}

type fakeTimer struct {
	ch      chan time.Time
	stopped bool
	mu      sync.Mutex
}

func (t *fakeTimer) C() <-chan time.Time { return t.ch }
func (t *fakeTimer) Stop() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}
func (t *fakeTimer) fire(now time.Time) {
	t.mu.Lock()
	stopped := t.stopped
	t.mu.Unlock()
	if !stopped {
		select {
		case t.ch <- now:
		default:
		}
	}
}

type fakeTicker struct {
	ch      chan time.Time
	stopped bool
	mu      sync.Mutex
}

func (t *fakeTicker) C() <-chan time.Time { return t.ch }
func (t *fakeTicker) Stop() {
	t.mu.Lock()
	t.stopped = true
	t.mu.Unlock()
}
func (t *fakeTicker) tick(now time.Time) {
	t.mu.Lock()
	stopped := t.stopped
	t.mu.Unlock()
	if !stopped {
		select {
		case t.ch <- now:
		default:
		}
	}
}

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	timers  []*fakeTimer
	tickers []*fakeTicker
	timerCh chan *fakeTimer
	tickCh  chan *fakeTicker
}

func newFakeClock() *fakeClock {
	return &fakeClock{
		now:     time.Date(2026, 12, 22, 16, 0, 0, 0, time.UTC),
		timerCh: make(chan *fakeTimer, 32),
		tickCh:  make(chan *fakeTicker, 32),
	}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func (c *fakeClock) NewTimer(time.Duration) overlay.Timer {
	t := &fakeTimer{ch: make(chan time.Time, 1)}
	c.mu.Lock()
	c.timers = append(c.timers, t)
	c.mu.Unlock()
	c.timerCh <- t
	return t
}

func (c *fakeClock) NewTicker(time.Duration) overlay.Ticker {
	t := &fakeTicker{ch: make(chan time.Time, 4)}
	c.mu.Lock()
	c.tickers = append(c.tickers, t)
	c.mu.Unlock()
	c.tickCh <- t
	return t
}

func waitHide(t *testing.T, d *fakeDesktop) {
	t.Helper()
	select {
	case <-d.hideCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tooltip to hide")
	}
}

func newMockPoeNinjaServer(t *testing.T, hitCounter *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hitCounter != nil {
			hitCounter.Add(1)
		}
		w.Header().Set("Content-Type", "application/json")
		overviewType := r.URL.Query().Get("type")

		switch r.URL.Path {
		case "/poe2/api/economy/exchange/current/overview":
			switch overviewType {
			case "Currency":
				// Array form of "items" with Exalted as primary reference currency.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core": map[string]any{
						"primary": "exalted",
						"rates": map[string]float64{
							"exalted": 1.0,
							"chaos":   2.0,       // 2 chaos per 1 exalted -> 0.5 ex per chaos
							"divine":  1.0 / 120, // 120 ex per divine
						},
					},
					"items": []map[string]string{
						{"id": "divine", "name": "Divine Orb"},
						{"id": "chaos", "name": "Chaos Orb"},
						{"id": "aug", "name": "Orb of Augmentation"},
					},
					"lines": []map[string]any{
						{"id": "divine", "primaryValue": 120.0},
						{"id": "chaos", "primaryValue": 0.5},
						{"id": "aug", "primaryValue": 0.4}, // 0.8 chaos (< 1 ex)
					},
				})
			case "Fragments":
				// Map form of "items" to verify defensive decoding of both poe.ninja shapes.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core": map[string]any{"primary": "exalted"},
					"items": map[string]any{
						"breachstone": map[string]string{"id": "breachstone", "name": "Breachstone"},
					},
					"lines": []map[string]any{
						{"id": "breachstone", "primaryValue": 45.0},
					},
				})
			case "Runes":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "exalted"},
					"items": []map[string]string{{"id": "iron-rune", "name": "Iron Rune"}},
					"lines": []map[string]any{{"id": "iron-rune", "primaryValue": 2.0}},
				})
			case "SoulCores":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "exalted"},
					"items": []map[string]string{{"id": "azcapa", "name": "Soul Core of Azcapa"}},
					"lines": []map[string]any{{"id": "azcapa", "primaryValue": 96.0}}, // 0.8 div -> ex with div equiv
				})
			case "Essences":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "exalted"},
					"items": []map[string]string{{"id": "greater-torment", "name": "Greater Essence of Torment"}},
					"lines": []map[string]any{{"id": "greater-torment", "primaryValue": 15.0}},
				})
			case "Breach":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "exalted"},
					"items": []map[string]string{{"id": "flesh-catalyst", "name": "Flesh Catalyst"}},
					"lines": []map[string]any{{"id": "flesh-catalyst", "primaryValue": 1.5}},
				})
			case "Ritual":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "exalted"},
					"items": []map[string]string{{"id": "whittling", "name": "Omen of Whittling"}},
					"lines": []map[string]any{{"id": "whittling", "primaryValue": 240.0}},
				})
			case "UncutGems":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"core":  map[string]any{"primary": "exalted"},
					"items": []map[string]string{{"id": "uncut-skill-20", "name": "Uncut Skill Gem (Level 20)"}},
					"lines": []map[string]any{{"id": "uncut-skill-20", "primaryValue": 180.0}},
				})
			default:
				w.WriteHeader(http.StatusNotFound)
			}

		case "/poe2/api/economy/stash/current/item/overview":
			switch overviewType {
			case "UniqueAccessories":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"lines": []map[string]any{
						{"name": "Astramentis", "baseType": "Stellar Amulet", "divineValue": 85.0, "exaltedValue": 10200.0},
						{"name": "Fixation of Yix", "baseType": "Stellar Amulet", "exaltedValue": 5.0},
						// Omit exaltedValue to exercise divineValue -> Exalted fallback.
						{"name": "Ingenuity", "baseType": "Utility Belt", "divineValue": 12.0},
						// Exercise chaosValue -> Exalted fallback (40 chaos * 0.5 ex/chaos = 20 ex).
						{"name": "Thief's Torment", "baseType": "Emerald Ring", "chaosValue": 40.0},
						// Exercise primaryValue -> Exalted fallback (primary is exalted = 35 ex).
						{"name": "Ming's Heart", "baseType": "Amethyst Ring", "primaryValue": 35.0},
					},
				})
			case "UniqueJewels":
				// Multi-variant rows sharing the exact same Unique name and BaseType.
				_ = json.NewEncoder(w).Encode(map[string]any{
					"lines": []map[string]any{
						{"name": "Against the Darkness", "baseType": "Time-Lost Diamond", "divineValue": 2.0},
						{"name": "Against the Darkness", "baseType": "Time-Lost Diamond", "divineValue": 15.0},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
			}

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestConfigPersistenceAndDefaults(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "luu-vong-dao-ovl")
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// First launch writes and returns safe defaults.
	cfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load default: %v", err)
	}
	if cfg.UnifiedHotkey != config.DefaultUnifiedHotkey || cfg.League != config.DefaultLeague || cfg.DisplayCurrency != "auto" {
		t.Fatalf("unexpected default config: %+v", cfg)
	}
	if _, err := os.Stat(store.Path()); err != nil {
		t.Fatalf("expected config file to exist at %s: %v", store.Path(), err)
	}

	// Saving custom settings persists across reloads, trims whitespace, and clamps unsafe values.
	cfg.UnifiedHotkey = " Alt+D "
	cfg.League = " Dawn of the Hunt "
	cfg.DisplayCurrency = "divine"
	cfg.TooltipTimeoutMs = 2500
	cfg.TooltipDismissRadiusPx = 10 // below minimum; should clamp on save/load
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load reloaded: %v", err)
	}
	if reloaded.UnifiedHotkey != "Alt+D" || reloaded.League != "Dawn of the Hunt" || reloaded.DisplayCurrency != "divine" {
		t.Fatalf("unexpected reloaded config: %+v", reloaded)
	}
	if reloaded.TooltipDismissRadiusPx < 20 {
		t.Fatalf("expected dismiss radius to clamp >= 20, got %d", reloaded.TooltipDismissRadiusPx)
	}

	// Malformed JSON returns an explicit error instead of silently clobbering user data.
	if err := os.WriteFile(store.Path(), []byte("{broken json"), 0o644); err != nil {
		t.Fatalf("write broken json: %v", err)
	}
	if _, err := store.Load(); err == nil {
		t.Fatal("expected error for malformed JSON config")
	}
}

func TestQuickCheckEndToEndStandardizedDropsViaPoeNinja(t *testing.T) {
	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)

	var serverHits atomic.Int32
	srv := newMockPoeNinjaServer(t, &serverHits)
	defer srv.Close()

	// Step 1: Sync Price Catalog from mocked poe.ninja and verify disk persistence.
	clk := newFakeClock()
	priceCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	cb := &fakeClipboard{text: "prior user text", hasText: true, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 400, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	snap, err := svc.RefreshCatalog(context.Background())
	if err != nil {
		t.Fatalf("RefreshCatalog: %v", err)
	}
	if snap.Source != "poe.ninja" || len(snap.Entries) < 10 {
		t.Fatalf("unexpected catalog snapshot: source=%q entries=%d", snap.Source, len(snap.Entries))
	}
	if _, err := os.Stat(priceCatalog.CachePath(snap.League)); err != nil {
		t.Fatalf("expected persisted catalog JSON on disk: %v", err)
	}

	// Step 2: Boot a fresh Service with a nil provider to prove startup hydrates from
	// disk JSON and Quick Check resolves locally with zero network requests.
	serverHits.Store(0)
	reloadedCatalog := catalog.NewService(dataDir, nil, clk.Now)
	svc2, err := overlay.NewService(store, cb, desktop, newFakeClock(), reloadedCatalog)
	if err != nil {
		t.Fatalf("NewService reloaded: %v", err)
	}
	defer svc2.Close()

	if count, updatedAt, source := svc2.CatalogStatus(); count < 10 || updatedAt.IsZero() || source != "poe.ninja" {
		t.Fatalf("expected hydrated catalog at startup, got count=%d updatedAt=%v source=%q", count, updatedAt, source)
	}

	cases := []struct {
		name              string
		snapshot          string
		wantTitle         string
		wantPricePrimary  string
		wantPriceSecond   string
		wantNoteNonEmpty  bool
	}{
		{
			name:             "Divine Orb (1x)",
			snapshot:         divineOrbSnapshot,
			wantTitle:        "Divine Orb",
			wantPricePrimary: "1 div",
			wantPriceSecond:  "≈ 120 ex",
		},
		{
			name:             "Exalted Orb stack converts to Divine with unit breakdown",
			snapshot:         exaltedStackSnapshot,
			wantTitle:        "Exalted Orb",
			wantPricePrimary: "1.25 div",
			wantPriceSecond:  "Unit: 1 ex · ≈ 150 ex",
		},
		{
			name:             "Sub-Exalted currency auto-converts to Chaos",
			snapshot:         subExaltedCurrencySnapshot,
			wantTitle:        "Orb of Augmentation",
			wantPricePrimary: "0.8 chaos",
			wantPriceSecond:  "≈ 0.4 ex",
		},
		{
			name:             "Map Fragment (Breachstone)",
			snapshot:         breachstoneSnapshot,
			wantTitle:        "Breachstone",
			wantPricePrimary: "45 ex",
			wantPriceSecond:  "≈ 90 chaos",
		},
		{
			name:             "Rune stack (4x Iron Rune)",
			snapshot:         ironRuneSnapshot,
			wantTitle:        "Iron Rune",
			wantPricePrimary: "8 ex",
			wantPriceSecond:  "Unit: 2 ex · ≈ 16 chaos",
		},
		{
			name:             "Soul Core approaching 1 Divine shows Divine equivalent",
			snapshot:         soulCoreSnapshot,
			wantTitle:        "Soul Core of Azcapa",
			wantPricePrimary: "96 ex",
			wantPriceSecond:  "≈ 0.8 div",
		},
		{
			name:             "Essence stack (2x Greater Essence)",
			snapshot:         essenceSnapshot,
			wantTitle:        "Greater Essence of Torment",
			wantPricePrimary: "30 ex",
			wantPriceSecond:  "Unit: 15 ex · ≈ 60 chaos",
		},
		{
			name:             "Catalyst stack (10x Flesh Catalyst)",
			snapshot:         catalystSnapshot,
			wantTitle:        "Flesh Catalyst",
			wantPricePrimary: "15 ex",
			wantPriceSecond:  "Unit: 1.5 ex · ≈ 30 chaos",
		},
		{
			name:             "Omen converts to Divine",
			snapshot:         omenSnapshot,
			wantTitle:        "Omen of Whittling",
			wantPricePrimary: "2 div",
			wantPriceSecond:  "≈ 240 ex",
		},
		{
			name:             "Uncut Skill Gem matches Level 20 price",
			snapshot:         uncutGemSnapshot,
			wantTitle:        "Uncut Skill Gem",
			wantPricePrimary: "1.5 div",
			wantPriceSecond:  "≈ 180 ex",
		},
		{
			name:             "Identified Unique (Ctrl+Alt+C advanced text)",
			snapshot:         identifiedUniqueAdvancedSnapshot,
			wantTitle:        "Astramentis",
			wantPricePrimary: "85 div",
			wantPriceSecond:  "≈ 10200 ex",
		},
		{
			name:             "Unidentified Unique sharing BaseType shows min-max band",
			snapshot:         unidentifiedSharedUniqueSnapshot,
			wantTitle:        "Stellar Amulet",
			wantPricePrimary: "5 ex – 85 div",
			wantPriceSecond:  "2 uniques share this base",
		},
		{
			name:             "Unidentified Unique with single candidate resolves exact name",
			snapshot:         unidentifiedSingleUniqueSnapshot,
			wantTitle:        "Ingenuity",
			wantPricePrimary: "12 div",
			wantPriceSecond:  "≈ 1440 ex",
		},
		{
			name: "Stash chaosValue fallback resolves identified Unique",
			snapshot: `Item Class: Rings
Rarity: Unique
Thief's Torment
Emerald Ring
`,
			wantTitle:        "Thief's Torment",
			wantPricePrimary: "20 ex",
			wantPriceSecond:  "≈ 40 chaos",
		},
		{
			name: "Stash primaryValue fallback resolves identified Unique",
			snapshot: `Item Class: Rings
Rarity: Unique
Ming's Heart
Amethyst Ring
`,
			wantTitle:        "Ming's Heart",
			wantPricePrimary: "35 ex",
			wantPriceSecond:  "≈ 70 chaos",
		},
		{
			name: "Unidentified Unique with multiple variants keeps exact Unique name and shows variant band",
			snapshot: `Item Class: Jewels
Rarity: Unique
Time-Lost Diamond
--------
Unidentified
`,
			wantTitle:        "Against the Darkness",
			wantPricePrimary: "2 div – 15 div",
			wantPriceSecond:  "Multiple variants",
		},
		{
			name: "Identified Unique with multiple variants shows full variant price band",
			snapshot: `Item Class: Jewels
Rarity: Unique
Against the Darkness
Time-Lost Diamond
--------
Item Level: 82
`,
			wantTitle:        "Against the Darkness",
			wantPricePrimary: "2 div – 15 div",
			wantPriceSecond:  "Multiple variants",
		},
		{
			name:             "Unidentified Rare drop routes to Quick Check with not-found note",
			snapshot:         unidentifiedRareSnapshot,
			wantTitle:        "Breach Ring",
			wantPricePrimary: "",
			wantNoteNonEmpty: true,
		},
		{
			name:             "Identified Rare gear routes away from Quick Check catalog pricing",
			snapshot:         identifiedRareGearSnapshot,
			wantTitle:        "Bramble Pillar",
			wantPricePrimary: "",
			wantNoteNonEmpty: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cb.mu.Lock()
			cb.captureText = tc.snapshot
			cb.mu.Unlock()

			start := time.Now()
			if err := svc2.HandleUnifiedHotkey(context.Background()); err != nil {
				t.Fatalf("HandleUnifiedHotkey: %v", err)
			}
			elapsed := time.Since(start)
			if elapsed > 10*time.Millisecond {
				t.Fatalf("Quick Check exceeded 10ms budget: %v", elapsed)
			}

			got := desktop.lastShow().payload
			if got.Title != tc.wantTitle {
				t.Errorf("title: got %q, want %q", got.Title, tc.wantTitle)
			}
			if got.PricePrimary != tc.wantPricePrimary {
				t.Errorf("pricePrimary: got %q, want %q", got.PricePrimary, tc.wantPricePrimary)
			}
			if tc.wantPriceSecond != "" && got.PriceSecondary != tc.wantPriceSecond {
				t.Errorf("priceSecondary: got %q, want %q", got.PriceSecondary, tc.wantPriceSecond)
			}
			if tc.wantNoteNonEmpty && got.Note == "" {
				t.Errorf("expected non-empty note for %s, got empty", tc.name)
			}
		})
	}

	if hits := serverHits.Load(); hits != 0 {
		t.Fatalf("expected 0 network calls during Quick Check lookups, got %d", hits)
	}
}

func TestDisplayCurrencyOverrides(t *testing.T) {
	rates := catalog.Rates{ExaltedPerDivine: 120, ExaltedPerChaos: 0.5}

	gotChaos := catalog.FormatPrice(30, rates, "chaos")
	if gotChaos.Primary != "60 chaos" || gotChaos.Secondary != "30 ex" {
		t.Fatalf("chaos override: got %+v", gotChaos)
	}

	gotDivine := catalog.FormatPrice(60, rates, "divine")
	if gotDivine.Primary != "0.5 div" || gotDivine.Secondary != "60 ex" {
		t.Fatalf("divine override: got %+v", gotDivine)
	}

	gotExalted := catalog.FormatPrice(240, rates, "exalted")
	if gotExalted.Primary != "240 ex" || gotExalted.Secondary != "2 div" {
		t.Fatalf("exalted override: got %+v", gotExalted)
	}

	// Tiny positive values must render as "<0.01" rather than misleading "0".
	gotTinyDiv := catalog.FormatPrice(0.5, rates, "divine")
	if gotTinyDiv.Primary != "<0.01 div" {
		t.Fatalf("tiny divine value: got %+v, want Primary='<0.01 div'", gotTinyDiv)
	}
	gotTinyEx := catalog.FormatPrice(0.004, rates, "auto")
	if gotTinyEx.Primary != "<0.01 ex" {
		t.Fatalf("tiny exalted value: got %+v, want Primary='<0.01 ex'", gotTinyEx)
	}

	// Ranges whose rounded bounds match must collapse to a single value (no "100 ex – 100 ex").
	gotCollapsed := catalog.FormatRange(100.1, 100.4, rates, "exalted")
	if gotCollapsed.Primary != "100 ex" {
		t.Fatalf("collapsed range: got %+v, want Primary='100 ex'", gotCollapsed)
	}
}

func TestUnifiedHotkeyCapturesSnapshotRestoresClipboardAndShowsTooltip(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{
		text:        "user previous clipboard text",
		hasText:     true,
		captureText: divineOrbSnapshot,
		captureChg:  true,
	}
	desktop := newFakeDesktop(
		overlay.Point{X: 400, Y: 300},
		overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
	)
	clk := newFakeClock()

	svc, err := overlay.NewService(store, cb, desktop, clk, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}

	// Prior clipboard text must be restored immediately after capture.
	if got, ok, _ := cb.ReadText(); !ok || got != "user previous clipboard text" {
		t.Fatalf("clipboard not restored: got %q (ok=%v)", got, ok)
	}

	if desktop.showCount() != 1 {
		t.Fatalf("expected 1 ShowTooltip call, got %d", desktop.showCount())
	}
	call := desktop.lastShow()
	if call.payload.Title != "Divine Orb" {
		t.Fatalf("expected tooltip title Divine Orb, got %q", call.payload.Title)
	}
	if call.pos.X != 418 || call.pos.Y != 318 {
		t.Fatalf("unexpected tooltip pos: %+v", call.pos)
	}

	// Auto-dismiss when timeout fires.
	timer := <-clk.timerCh
	timer.fire(clk.Now().Add(4 * time.Second))
	waitHide(t, desktop)

	if svc.IsTooltipVisible() {
		t.Fatal("expected tooltip to be hidden after timeout")
	}
}

func TestClipboardRestoredEvenWhenCaptureErrorsAfterMutation(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{
		text:        "keep me safe",
		hasText:     true,
		captureChg:  true,
		captureText: "partial garbage",
		captureErr:  errors.New("transient read failure"),
	}
	desktop := newFakeDesktop(overlay.Point{X: 100, Y: 100}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err == nil {
		t.Fatal("expected capture error to surface")
	}
	if got, _, _ := cb.ReadText(); got != "keep me safe" {
		t.Fatalf("clipboard not restored on error: got %q", got)
	}
	if desktop.showCount() != 0 {
		t.Fatalf("tooltip should not appear on capture error")
	}
}

func TestNoItemUnderCursorDoesNotShowTooltipOrTouchClipboard(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{
		text:       "existing text",
		hasText:    true,
		captureChg: false,
	}
	desktop := newFakeDesktop(overlay.Point{X: 500, Y: 500}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}
	if desktop.showCount() != 0 {
		t.Fatalf("expected 0 tooltip shows when clipboard unchanged, got %d", desktop.showCount())
	}
	if len(cb.writeCalls) != 0 {
		t.Fatalf("expected 0 clipboard writes when clipboard unchanged, got %d", len(cb.writeCalls))
	}
}

func TestPauseIgnoresHotkeyAndHidesVisibleTooltip(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{
		text:        "prior",
		hasText:     true,
		captureText: divineOrbSnapshot,
		captureChg:  true,
	}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})
	clk := newFakeClock()

	svc, err := overlay.NewService(store, cb, desktop, clk, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Show once while active.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}
	<-clk.timerCh
	<-clk.tickCh

	// Pausing hides the visible tooltip immediately.
	paused, err := svc.TogglePaused()
	if err != nil || !paused {
		t.Fatalf("TogglePaused: got (%v, %v), want (true, nil)", paused, err)
	}
	if desktop.hides() != 1 || svc.IsTooltipVisible() {
		t.Fatalf("expected tooltip hidden immediately on pause")
	}

	// While paused, hotkey is a complete no-op.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey while paused: %v", err)
	}
	if cb.captureCalls != 1 {
		t.Fatalf("expected capture not to run while paused, got %d calls", cb.captureCalls)
	}

	// Resuming re-enables hotkey capture.
	paused, err = svc.TogglePaused()
	if err != nil || paused {
		t.Fatalf("TogglePaused resume: got (%v, %v), want (false, nil)", paused, err)
	}
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey after resume: %v", err)
	}
	if cb.captureCalls != 2 || desktop.showCount() != 2 {
		t.Fatalf("expected capture and tooltip to work after resume")
	}
}

func TestTooltipDismissesWhenCursorMovesBeyondRadius(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 500, Y: 500}, overlay.Rect{Right: 1920, Bottom: 1080})
	clk := newFakeClock()

	svc, err := overlay.NewService(store, cb, desktop, clk, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}
	<-clk.timerCh
	ticker := <-clk.tickCh

	// Small movement inside default 80px radius keeps tooltip visible.
	desktop.SetCursor(overlay.Point{X: 540, Y: 530}) // dist = 50px <= 80px
	ticker.tick(clk.Now())
	if !svc.IsTooltipVisible() {
		t.Fatal("tooltip dismissed prematurely within radius")
	}

	// Moving beyond 80px dismisses tooltip.
	desktop.SetCursor(overlay.Point{X: 590, Y: 500}) // dist = 90px > 80px
	ticker.tick(clk.Now())
	waitHide(t, desktop)
	if svc.IsTooltipVisible() {
		t.Fatal("expected tooltip hidden after cursor moved outside radius")
	}
}

func TestReplacingTooltipCancelsPreviousDismissTimer(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})
	clk := newFakeClock()

	svc, err := overlay.NewService(store, cb, desktop, clk, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("first hotkey: %v", err)
	}
	firstTimer := <-clk.timerCh
	<-clk.tickCh

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("second hotkey: %v", err)
	}
	secondTimer := <-clk.timerCh
	<-clk.tickCh

	// Firing the stale first timer must NOT hide the second tooltip.
	firstTimer.fire(clk.Now().Add(4 * time.Second))
	if !svc.IsTooltipVisible() || desktop.hides() != 0 {
		t.Fatal("stale timer hid replacement tooltip")
	}

	// Second timer hides it cleanly.
	secondTimer.fire(clk.Now().Add(8 * time.Second))
	waitHide(t, desktop)
}

func TestTooltipClampingNearEdgesAndNegativeMonitorCoords(t *testing.T) {
	size := overlay.Size{Width: 320, Height: 124}
	offset := overlay.Point{X: 18, Y: 18}

	// Bottom-right corner flips left and up to remain inside monitor work area.
	pos := overlay.ClampTooltipPosition(
		overlay.Point{X: 1900, Y: 1020},
		size,
		overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1040},
		offset,
	)
	if pos.X+size.Width > 1920 || pos.Y+size.Height > 1040 || pos.X < 0 || pos.Y < 0 {
		t.Fatalf("tooltip overflowed primary monitor: %+v", pos)
	}
	if pos.X != 1900-18-320 || pos.Y != 1020-18-124 {
		t.Fatalf("expected flipped position near bottom-right, got %+v", pos)
	}

	// Secondary monitor located to the left (negative X coordinates).
	leftMon := overlay.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1040}
	posLeft := overlay.ClampTooltipPosition(overlay.Point{X: -50, Y: 20}, size, leftMon, offset)
	if posLeft.X < leftMon.Left || posLeft.X+size.Width > leftMon.Right {
		t.Fatalf("tooltip overflowed left monitor: %+v", posLeft)
	}
}

func TestClipboardBackupErrorAbortsCaptureWithoutMutation(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{
		text:        "important user text",
		hasText:     true,
		readErr:     errors.New("clipboard locked by another process"),
		captureText: divineOrbSnapshot,
		captureChg:  true,
	}
	desktop := newFakeDesktop(overlay.Point{X: 200, Y: 200}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err == nil {
		t.Fatal("expected error when clipboard backup fails")
	}
	if cb.captureCalls != 0 {
		t.Fatalf("expected CaptureItemSnapshot not to run on backup failure, got %d calls", cb.captureCalls)
	}
	if desktop.showCount() != 0 {
		t.Fatal("expected no tooltip on backup failure")
	}
}

func TestPauseDuringInFlightCaptureSuppressesTooltip(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{
		text:        "prior text",
		hasText:     true,
		captureText: divineOrbSnapshot,
		captureChg:  true,
	}
	desktop := newFakeDesktop(overlay.Point{X: 400, Y: 400}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	cb.onCapture = func() {
		_ = svc.SetPaused(true)
	}

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}
	if desktop.showCount() != 0 || svc.IsTooltipVisible() {
		t.Fatal("tooltip should not appear when paused mid-capture")
	}
	if got, _, _ := cb.ReadText(); got != "prior text" {
		t.Fatalf("expected clipboard still restored on mid-capture pause, got %q", got)
	}
}

func TestHighDPIScalesTooltipSizeOffsetAndDismissRadius(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(
		overlay.Point{X: 1000, Y: 1000},
		overlay.Rect{Left: 0, Top: 0, Right: 3840, Bottom: 2160},
	)
	desktop.dpiScale = 2.0
	clk := newFakeClock()

	svc, err := overlay.NewService(store, cb, desktop, clk, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}

	call := desktop.lastShow()
	if call.size.Width != 640 || call.size.Height != 248 {
		t.Fatalf("expected 200%% DPI physical size 640x248, got %+v", call.size)
	}
	if call.pos.X != 1036 || call.pos.Y != 1036 {
		t.Fatalf("expected 200%% DPI offset (+36,+36), got %+v", call.pos)
	}

	<-clk.timerCh
	ticker := <-clk.tickCh

	// 120 physical px is within 160px scaled dismiss radius (80 DIP * 2.0), so tooltip stays visible.
	desktop.SetCursor(overlay.Point{X: 1120, Y: 1000})
	ticker.tick(clk.Now())
	if !svc.IsTooltipVisible() {
		t.Fatal("tooltip dismissed prematurely at 120px on 200% DPI (scaled radius 160px)")
	}

	// 170 physical px exceeds 160px scaled radius and dismisses tooltip.
	desktop.SetCursor(overlay.Point{X: 1170, Y: 1000})
	ticker.tick(clk.Now())
	waitHide(t, desktop)
}

func TestPoeNinjaDivinePrimaryNormalizesFollowUpOverviews(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/poe2/api/economy/exchange/current/overview" {
			_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
			return
		}
		switch r.URL.Query().Get("type") {
		case "Currency":
			// Primary is Divine; 1 Divine = 120 Exalted = 240 Chaos -> 1 Chaos = 0.5 Exalted.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"core": map[string]any{
					"primary": "divine",
					"rates": map[string]float64{
						"exalted": 120.0,
						"chaos":   240.0,
					},
				},
				"items": []map[string]string{
					{"id": "exalted", "name": "Exalted Orb"},
					{"id": "chaos", "name": "Chaos Orb"},
				},
				"lines": []map[string]any{
					// Rounded primaryValue (0.0083 * 120 = 0.996) verifies Exalted Orb is pinned to exact 1.0 ex.
					{"id": "exalted", "primaryValue": 0.0083},
					{"id": "chaos", "primaryValue": 1.0 / 240.0},
				},
			})
		case "Fragments":
			// Follow-up overview uses primary: "divine" WITHOUT repeating core.rates.
			_ = json.NewEncoder(w).Encode(map[string]any{
				"core":  map[string]any{"primary": "divine"},
				"items": []map[string]string{{"id": "breachstone", "name": "Breachstone"}},
				"lines": []map[string]any{{"id": "breachstone", "primaryValue": 0.5}}, // 0.5 div = 60 ex
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	priceCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), nil)
	cb := &fakeClipboard{captureText: breachstoneSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog: %v", err)
	}
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}

	got := desktop.lastShow().payload
	if got.PricePrimary != "60 ex" || got.PriceSecondary != "≈ 120 chaos" {
		t.Fatalf("expected 60 ex (≈ 120 chaos) from primary=divine follow-up overview, got primary=%q secondary=%q", got.PricePrimary, got.PriceSecondary)
	}

	// Verify 1x Exalted Orb stays exact "1 ex" (not rounded down to Chaos) despite 0.0083 JSON rounding.
	cb.captureText = `Item Class: Stackable Currency
Rarity: Currency
Exalted Orb
--------
Stack Size: 1/20
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey 1x Exalted: %v", err)
	}
	if gotEx := desktop.lastShow().payload; gotEx.PricePrimary != "1 ex" {
		t.Fatalf("expected 1x Exalted Orb pinned to '1 ex', got primary=%q secondary=%q", gotEx.PricePrimary, gotEx.PriceSecondary)
	}
}

func TestPartialOutageRefreshKeepsExistingCachedCatalogIntact(t *testing.T) {
	var failCurrency atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			if failCurrency.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"core":  map[string]any{"primary": "exalted", "rates": map[string]float64{"divine": 1.0 / 120}},
				"items": []map[string]string{{"id": "divine", "name": "Divine Orb"}},
				"lines": []map[string]any{{"id": "divine", "primaryValue": 120.0}},
			})
			return
		}
		// Stash endpoints return empty 200 OK even during the Currency outage.
		_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	priceCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), nil)
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Initial sync succeeds and caches Divine Orb = 120 ex.
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("initial RefreshCatalog: %v", err)
	}

	// Simulate partial outage where Currency returns 503 while stash returns empty 200 OK.
	failCurrency.Store(true)
	if _, err := svc.RefreshCatalog(context.Background()); err == nil {
		t.Fatal("expected RefreshCatalog to fail when Currency overview fails")
	}

	// Working in-memory and persisted catalog must remain intact.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey after failed refresh: %v", err)
	}
	if got := desktop.lastShow().payload.PricePrimary; got != "1 div" {
		t.Fatalf("expected existing catalog valuation '1 div' preserved, got %q", got)
	}

	// Confirm disk cache was not wiped either by loading into a fresh catalog instance.
	reloaded := catalog.NewService(dataDir, nil, nil)
	if err := reloaded.LoadCached("Standard"); err != nil {
		t.Fatalf("LoadCached after failed refresh: %v", err)
	}
	if reloaded.EntryCount() < 2 {
		t.Fatalf("expected persisted catalog preserved on disk, got %d entries", reloaded.EntryCount())
	}
}

func TestParserEdgeCasesRequirementsLevelAndRareNameCollisions(t *testing.T) {
	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	srv := newMockPoeNinjaServer(t, nil)
	defer srv.Close()

	priceCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), nil)
	cb := &fakeClipboard{captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog: %v", err)
	}

	// Case A: Uncut Skill Gem with Requirements: Level: 72 after gem Level: 20 must keep GemLevel=20.
	cb.captureText = `Item Class: Uncut Skill Gems
Rarity: Currency
Uncut Skill Gem
--------
Level: 20
--------
Requirements:
Level: 72
--------
Right click to engrave a Skill Gem
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey uncut gem with requirements: %v", err)
	}
	gotGem := desktop.lastShow().payload
	if gotGem.PricePrimary != "1.5 div" || gotGem.Subtitle != "Uncut Gem · Level 20" {
		t.Fatalf("Requirements Level overwrote GemLevel: got subtitle=%q price=%q", gotGem.Subtitle, gotGem.PricePrimary)
	}

	// Case B: Identified Rare ring named "Rune Band" must route as Gear, not Rune.
	cb.captureText = `Item Class: Rings
Rarity: Rare
Rune Band
Iron Ring
--------
Item Level: 78
--------
+40 to Maximum Life
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Rune Band: %v", err)
	}
	gotRare := desktop.lastShow().payload
	if gotRare.Subtitle != "Gear" || gotRare.PricePrimary != "" {
		t.Fatalf("Rare Rune Band misclassified: got subtitle=%q price=%q note=%q", gotRare.Subtitle, gotRare.PricePrimary, gotRare.Note)
	}

	// Case C: Equipment with Item Class "Rune Daggers" must route as Gear, never as Rune.
	cb.captureText = `Item Class: Rune Daggers
Rarity: Rare
Blight Fang
Imperial Skean
--------
Item Level: 80
--------
+2 to Level of all Spell Skills
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Rune Daggers: %v", err)
	}
	gotDagger := desktop.lastShow().payload
	if gotDagger.Subtitle != "Gear" || gotDagger.PricePrimary != "" {
		t.Fatalf("Rune Daggers misclassified: got subtitle=%q price=%q note=%q", gotDagger.Subtitle, gotDagger.PricePrimary, gotDagger.Note)
	}
}

func TestCatalogFailoverToPoe2ScoutAndDualOutageStaleBadge(t *testing.T) {
	var ninjaDown atomic.Bool
	var scoutDown atomic.Bool

	ninjaSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ninjaDown.Load() {
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"core":  map[string]any{"primary": "exalted", "rates": map[string]float64{"divine": 1.0 / 120, "chaos": 2.0}},
				"items": []map[string]string{{"id": "divine", "name": "Divine Orb"}},
				"lines": []map[string]any{{"id": "divine", "primaryValue": 120.0}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
	}))
	defer ninjaSrv.Close()

	scoutSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scoutDown.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/poe2/Leagues/Standard/Items" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		// Match the live api.poe2scout.com /Items unpaginated JSON array shape.
		_ = json.NewEncoder(w).Encode([]map[string]any{
			{"CategoryApiId": "currency", "Text": "Exalted Orb", "Name": nil, "Type": nil, "CurrentPrice": 1.0},
			{"CategoryApiId": "currency", "Text": "Divine Orb", "Name": nil, "Type": nil, "CurrentPrice": 150.0},
			{"CategoryApiId": "currency", "Text": "Chaos Orb", "Name": nil, "Type": nil, "CurrentPrice": 0.5},
			{"CategoryApiId": "accessory", "Text": "Astramentis Stellar Amulet", "Name": "Astramentis", "Type": "Stellar Amulet", "CurrentPrice": 9000.0},
			{"CategoryApiId": "accessory", "Text": "Fixation of Yix Stellar Amulet", "Name": "Fixation of Yix", "Type": "Stellar Amulet", "CurrentPrice": 15.0},
		})
	}))
	defer scoutSrv.Close()

	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	clk := newFakeClock()
	provider := catalog.NewFallbackProvider(
		catalog.NewPoeNinjaClient(ninjaSrv.Client(), ninjaSrv.URL),
		catalog.NewPoe2ScoutClient(scoutSrv.Client(), scoutSrv.URL),
	)
	priceCatalog := catalog.NewService(dataDir, provider, clk.Now)
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// 1. Primary poe.ninja succeeds with fresh data (no stale badge).
	snap, err := svc.RefreshCatalog(context.Background())
	if err != nil || snap.Source != "poe.ninja" {
		t.Fatalf("expected primary poe.ninja sync, got source=%q err=%v", snap.Source, err)
	}
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey primary: %v", err)
	}
	gotPrimary := desktop.lastShow().payload
	if gotPrimary.PricePrimary != "1 div" || gotPrimary.PriceSecondary != "≈ 120 ex" || gotPrimary.StaleNotice != "" {
		t.Fatalf("unexpected primary payload: %+v", gotPrimary)
	}

	// 2. Primary poe.ninja goes down -> automatic failover to poe2scout (Divine = 150 ex + Uniques).
	ninjaDown.Store(true)
	snap, err = svc.RefreshCatalog(context.Background())
	if err != nil || snap.Source != "poe2scout" {
		t.Fatalf("expected poe2scout failover, got source=%q err=%v", snap.Source, err)
	}
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey scout currency: %v", err)
	}
	if gotScout := desktop.lastShow().payload; gotScout.PriceSecondary != "≈ 150 ex" || gotScout.StaleNotice != "" {
		t.Fatalf("expected fresh poe2scout rate (≈ 150 ex), got %+v", gotScout)
	}

	// Verify poe2scout Unique normalized into the same Price Catalog model (identified AND unidentified base lookup).
	cb.captureText = identifiedUniqueAdvancedSnapshot
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey scout unique: %v", err)
	}
	if gotUnique := desktop.lastShow().payload; gotUnique.PricePrimary != "60 div" {
		t.Fatalf("expected Astramentis = 60 div (9000 / 150) via poe2scout, got %+v", gotUnique)
	}

	cb.captureText = unidentifiedSharedUniqueSnapshot
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey scout unidentified unique: %v", err)
	}
	if gotUnid := desktop.lastShow().payload; gotUnid.PricePrimary != "15 ex – 60 div" || gotUnid.PriceSecondary != "2 uniques share this base" {
		t.Fatalf("expected unidentified Stellar Amulet band via poe2scout, got primary=%q secondary=%q", gotUnid.PricePrimary, gotUnid.PriceSecondary)
	}

	// 3. Dual outage + clock advances 2 hours -> cached prices keep working with visible Stale badge.
	scoutDown.Store(true)
	clk.Advance(2 * time.Hour)
	if _, err := svc.RefreshCatalog(context.Background()); err == nil {
		t.Fatal("expected error when both poe.ninja and poe2scout are down")
	}

	cb.captureText = divineOrbSnapshot
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey stale fallback: %v", err)
	}
	gotStale := desktop.lastShow().payload
	if gotStale.PricePrimary != "1 div" || gotStale.StaleNotice != "Stale price (updated 2h ago)" {
		t.Fatalf("expected cached '1 div' with stale badge 'Stale price (updated 2h ago)', got price=%q stale=%q", gotStale.PricePrimary, gotStale.StaleNotice)
	}

	// 4. Upstream recovers -> refresh clears stale badge.
	ninjaDown.Store(false)
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("recovery RefreshCatalog: %v", err)
	}
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey after recovery: %v", err)
	}
	if gotRecovered := desktop.lastShow().payload; gotRecovered.StaleNotice != "" || gotRecovered.PriceSecondary != "≈ 120 ex" {
		t.Fatalf("expected stale badge cleared after recovery, got %+v", gotRecovered)
	}
}

func TestPeriodicBackgroundCatalogSyncRunsOnConfiguredInterval(t *testing.T) {
	var price atomic.Int64
	price.Store(100)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			val := float64(price.Load())
			_ = json.NewEncoder(w).Encode(map[string]any{
				"core":  map[string]any{"primary": "exalted", "rates": map[string]float64{"divine": 1.0 / val}},
				"items": []map[string]string{{"id": "divine", "name": "Divine Orb"}},
				"lines": []map[string]any{{"id": "divine", "primaryValue": val}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
	}))
	defer srv.Close()

	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	clk := newFakeClock()
	priceCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Seed initial snapshot so StartCatalogSync registers the periodic ticker cleanly.
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("initial RefreshCatalog: %v", err)
	}

	refreshedCh := make(chan catalog.Snapshot, 4)
	svc.StartCatalogSync(context.Background(), func(snap catalog.Snapshot, err error) {
		if err == nil {
			refreshedCh <- snap
		}
	})

	// Wait for periodic sync ticker to register, then update upstream price and trigger one tick.
	syncTicker := <-clk.tickCh
	price.Store(140)
	clk.Advance(20 * time.Minute)
	syncTicker.tick(clk.Now())

	select {
	case <-refreshedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for periodic catalog sync tick")
	}

	// Quick Check immediately reflects the updated background-synced rate.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey after periodic sync: %v", err)
	}
	if got := desktop.lastShow().payload; got.PriceSecondary != "≈ 140 ex" {
		t.Fatalf("expected updated periodic price '≈ 140 ex', got %+v", got)
	}
}

func TestStartCatalogSyncRunsImmediatelyWhenCacheEmptyOrStale(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"core":  map[string]any{"primary": "exalted", "rates": map[string]float64{"divine": 1.0 / 130}},
				"items": []map[string]string{{"id": "divine", "name": "Divine Orb"}},
				"lines": []map[string]any{{"id": "divine", "primaryValue": 130.0}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"lines": []any{}})
	}))
	defer srv.Close()

	// Case 1: Empty cache on first launch triggers immediate startup sync without waiting for a tick.
	dataDir := t.TempDir()
	store, _ := config.NewStore(dataDir)
	clk := newFakeClock()
	priceCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	syncedCh := make(chan catalog.Snapshot, 2)
	svc.StartCatalogSync(context.Background(), func(snap catalog.Snapshot, err error) {
		if err == nil {
			syncedCh <- snap
		}
	})

	select {
	case snap := <-syncedCh:
		if len(snap.Entries) == 0 {
			t.Fatal("expected populated snapshot from immediate startup sync")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate startup sync on empty cache")
	}

	// Case 2: Restart with a 45-minute-old cache (overdue for 20m refresh, before 1h stale threshold)
	// triggers an immediate startup sync so users do not see false stale warnings shortly after launch.
	clk.Advance(45 * time.Minute)
	reloadedCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	svc2, err := overlay.NewService(store, cb, desktop, clk, reloadedCatalog)
	if err != nil {
		t.Fatalf("NewService stale restart: %v", err)
	}
	defer svc2.Close()

	staleSyncedCh := make(chan catalog.Snapshot, 2)
	svc2.StartCatalogSync(context.Background(), func(snap catalog.Snapshot, err error) {
		if err == nil {
			staleSyncedCh <- snap
		}
	})

	select {
	case <-staleSyncedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for immediate startup sync on stale cache")
	}
}
