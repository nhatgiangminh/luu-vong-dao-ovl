package overlay_test

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/color"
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
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/ocr"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/overlay"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/trade"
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

type gearShowCall struct {
	pos     overlay.Point
	size    overlay.Size
	payload overlay.GearCheckPayload
}

type fakeDesktop struct {
	mu             sync.Mutex
	cursor         overlay.Point
	workArea       overlay.Rect
	dpiScale       float64
	foregroundHWND uintptr
	shows          []showCall
	hideCount      int
	hideCh         chan struct{}
	gearShows         []gearShowCall
	gearHides         []uintptr
	tradeBrowserOpens int
	openedURLs        []string
}

func newFakeDesktop(cursor overlay.Point, workArea overlay.Rect) *fakeDesktop {
	return &fakeDesktop{
		cursor:         cursor,
		workArea:       workArea,
		dpiScale:       1.0,
		foregroundHWND: 0xBEEF,
		hideCh:         make(chan struct{}, 16),
	}
}

func (d *fakeDesktop) ForegroundWindow() uintptr {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.foregroundHWND
}

func (d *fakeDesktop) SetForegroundWindow(hwnd uintptr) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.foregroundHWND = hwnd
}

func (d *fakeDesktop) ShowGearPanel(pos overlay.Point, size overlay.Size, payload overlay.GearCheckPayload) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gearShows = append(d.gearShows, gearShowCall{pos: pos, size: size, payload: payload})
	return nil
}

func (d *fakeDesktop) HideGearPanel(restoreHWND uintptr) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.gearHides = append(d.gearHides, restoreHWND)
	return nil
}

func (d *fakeDesktop) OpenTradeBrowser() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.tradeBrowserOpens++
	return nil
}

func (d *fakeDesktop) tradeBrowserOpenCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.tradeBrowserOpens
}

func (d *fakeDesktop) OpenExternalURL(rawURL string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.openedURLs = append(d.openedURLs, rawURL)
	return nil
}

func (d *fakeDesktop) externalURLs() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]string, len(d.openedURLs))
	copy(out, d.openedURLs)
	return out
}

func (d *fakeDesktop) lastGearShow() gearShowCall {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.gearShows[len(d.gearShows)-1]
}

func (d *fakeDesktop) gearShowCount() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.gearShows)
}

func (d *fakeDesktop) gearHideCalls() []uintptr {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]uintptr, len(d.gearHides))
	copy(out, d.gearHides)
	return out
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

	// Saving custom settings persists across reloads, trims whitespace, preserves explicit 0% tolerance, and clamps unsafe values.
	cfg.UnifiedHotkey = " Alt+D "
	cfg.League = " Dawn of the Hunt "
	cfg.DisplayCurrency = "divine"
	cfg.ModTolerancePercent = 0
	cfg.ModToleranceMode = "symmetric"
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
	if reloaded.ModTolerancePercent != 0 || reloaded.ModToleranceMode != "symmetric" {
		t.Fatalf("expected explicit 0%% symmetric tolerance preserved, got pct=%v mode=%q", reloaded.ModTolerancePercent, reloaded.ModToleranceMode)
	}
	if reloaded.TooltipDismissRadiusPx < 20 {
		t.Fatalf("expected dismiss radius to clamp >= 20, got %d", reloaded.TooltipDismissRadiusPx)
	}

	// Out-of-range tolerance clamps cleanly to [0, 50]%.
	cfg.ModTolerancePercent = 99
	cfg.ModToleranceMode = "bogus"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save clamped tolerance: %v", err)
	}
	clamped, err := store.Load()
	if err != nil {
		t.Fatalf("Load clamped tolerance: %v", err)
	}
	if clamped.ModTolerancePercent != 50 || clamped.ModToleranceMode != "min" {
		t.Fatalf("expected tolerance clamped to 50/min, got pct=%v mode=%q", clamped.ModTolerancePercent, clamped.ModToleranceMode)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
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
	svc2, err := overlay.NewService(store, cb, desktop, newFakeClock(), reloadedCatalog, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), priceCatalog, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), priceCatalog, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), priceCatalog, nil)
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

	// Case B: Identified Rare ring named "Rune Band" must route to Gear Check Panel, not Quick Check Rune.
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
	if desktop.gearShowCount() != 1 || desktop.lastGearShow().payload.GearGroup != "Jewellery" {
		t.Fatalf("Rare Rune Band misrouted: gearShows=%d", desktop.gearShowCount())
	}

	// Case C: Equipment with Item Class "Rune Daggers" must route to Gear Check Panel, never as Rune.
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
	if desktop.gearShowCount() != 2 || desktop.lastGearShow().payload.GearGroup != "Weapon" {
		t.Fatalf("Rune Daggers misrouted: gearShows=%d group=%q", desktop.gearShowCount(), desktop.lastGearShow().payload.GearGroup)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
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

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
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

	// Case 2: Restart with a 65-minute-old cache (overdue for 60m default refresh)
	// triggers an immediate startup sync so users do not see false stale warnings shortly after launch.
	clk.Advance(65 * time.Minute)
	reloadedCatalog := catalog.NewService(dataDir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	svc2, err := overlay.NewService(store, cb, desktop, clk, reloadedCatalog, nil)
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

func TestGearCheckRoutesAllEightPoE2GearCategories(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cb := &fakeClipboard{captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 400, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	fixtures := []struct {
		name      string
		wantGroup string
		snapshot  string
	}{
		{"Weapon (Rare Quarterstaff)", "Weapon", identifiedRareGearSnapshot},
		{"Armour (Rare Body Armour)", "Armour", "Item Class: Body Armours\nRarity: Rare\nDread Coat\nExpert Hexer's Robe\n--------\nEnergy Shield: 350\n--------\nItem Level: 80\n--------\n+85 to Maximum Life\n"},
		{"Armour (Rare Focus / Foci)", "Armour", "Item Class: Foci\nRarity: Rare\nGrim Gaze\nExpert Plumed Focus\n--------\nEnergy Shield: 180\n--------\nRequires: Level 72, 134 Int\n--------\nItem Level: 80\n--------\n+2 to Level of all Spell Skills\n"},
		{"Jewellery (Magic Ring)", "Jewellery", "Item Class: Rings\nRarity: Magic\nSanguine Sapphire Ring of the Tempest\n--------\nItem Level: 75\n--------\n+25% to Cold Resistance (implicit)\n--------\n+60 to Maximum Life\n+35% to Lightning Resistance\n"},
		{"Charm (Magic Charm)", "Charm", "Item Class: Charms\nRarity: Magic\nChemist's Thawing Charm of Refilling\n--------\nItem Level: 78\n--------\n20% reduced Charges used\n"},
		{"Flask (Magic Life Flask)", "Flask", "Item Class: Life Flasks\nRarity: Magic\nBubbling Ultimate Life Flask of the Alchemist\n--------\nItem Level: 81\n--------\n25% increased Amount Recovered\n"},
		{"Jewel (Rare Jewel)", "Jewel", "Item Class: Jewels\nRarity: Rare\nMaelstrom Heart\nSapphire\n--------\nItem Level: 80\n--------\n14% increased Maximum Energy Shield\n+12% to All Elemental Resistances\n"},
		{"Waystone (Rare Waystone)", "Waystone", "Item Class: Waystones\nRarity: Rare\nBlighted Path\nWaystone (Tier 15)\n--------\nWaystone Tier: 15\n--------\nItem Level: 82\n--------\nMonsters deal 35% extra Physical Damage as Cold\n"},
		{"Precursor Tablet (Magic Tablet)", "Precursor Tablet", "Item Class: Tablet\nRarity: Magic\nBountiful Breach Precursor Tablet of the Hoard\n--------\nItem Level: 80\n--------\n12% increased Quantity of Items found in your Maps\n"},
	}

	for _, fx := range fixtures {
		t.Run(fx.name, func(t *testing.T) {
			cb.captureText = fx.snapshot
			if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
				t.Fatalf("HandleUnifiedHotkey: %v", err)
			}
			got := desktop.lastGearShow().payload
			if got.GearGroup != fx.wantGroup {
				t.Fatalf("gear group: got %q, want %q", got.GearGroup, fx.wantGroup)
			}
			if desktop.showCount() != 0 {
				t.Fatalf("expected gear item not to trigger Quick Check Tooltip")
			}
		})
	}
}

func TestGearCheckParsesAdvancedModsHybridsSocketedAndCtrlCFallback(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cfg, _ := store.Load()
	cfg.ModTolerancePercent = 5
	cfg.ModToleranceMode = "min"
	_ = store.Save(cfg)

	cb := &fakeClipboard{captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})
	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Ctrl+Alt+C advanced snapshot with Implicit, Enchant, Fractured, Hybrid Prefix, Suffix, and Socketed Runes.
	cb.captureText = `Item Class: Body Armours
Rarity: Rare
Viper Shell
Expert Studded Vest
--------
Quality: +20% (augmented)
Evasion Rating: 892 (augmented)
--------
Sockets: S S
--------
Requirements:
Level: 72
--------
Item Level: 82
--------
{ Enchant Modifier }
+15 to Spirit (enchant)
--------
{ Implicit Modifier }
+25(20-30) to Maximum Life (implicit)
--------
{ Rune Modifier }
20% increased Armour, Evasion and Energy Shield (rune)
--------
{ Fractured Prefix Modifier "Vigorous" (Tier: 1) }
+110(100-119) to Maximum Life (fractured)
{ Prefix Modifier "Phantom's" (Tier: 2) }
20(18-24)% increased Evasion Rating
+15(12-18) to Stun Threshold
{ Suffix Modifier "of the Tempest" (Tier: 2) }
+40(36-41)% to Lightning Resistance
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey advanced armour: %v", err)
	}

	got := desktop.lastGearShow().payload
	if got.ItemLevel != 82 || got.Sockets != 2 || got.Quality != 20 || got.Corrupted {
		t.Fatalf("unexpected metadata: iLvl=%d sockets=%d qual=%d corrupted=%v", got.ItemLevel, got.Sockets, got.Quality, got.Corrupted)
	}
	if got.DefaultCorruptedFilter != "no" {
		t.Fatalf("expected DefaultCorruptedFilter='no' for uncorrupted armour, got %q", got.DefaultCorruptedFilter)
	}

	// Normalized Evasion: 892 * (1.20/1.20) * (1.20/1.40) = 764.57 -> 765 (Socketed 20% rune excluded).
	if !got.NormalizedStats.HasArmourStats || got.NormalizedStats.Evasion != 765 {
		t.Fatalf("expected Normalized Evasion=765 (excl. rune), got %+v", got.NormalizedStats)
	}

	// Verify Socketed Mod separated and unchecked by default.
	if len(got.SocketedMods) != 1 || got.SocketedMods[0].Checked || got.SocketedMods[0].Text != "20% increased Armour, Evasion and Energy Shield" {
		t.Fatalf("unexpected socketed mods: %+v", got.SocketedMods)
	}

	// Verify 6 native mods: Enchant, Implicit, Fractured T1, 2 Hybrid Prefix T2 lines, Suffix T2.
	if len(got.NativeMods) != 6 {
		t.Fatalf("expected 6 native mod lines (including 2 split hybrid lines), got %d: %+v", len(got.NativeMods), got.NativeMods)
	}
	// Smart Mod Pre-Selection (default enabled in v1.2) pre-checks Fractured T1 Life, T2 Evasion,
	// and T2 Lightning Resistance while keeping Enchant/Implicit and Socketed Mods unchecked.
	if got.NativeMods[0].Checked || got.NativeMods[1].Checked {
		t.Fatalf("expected Enchant/Implicit mods to remain unchecked, got %+v / %+v", got.NativeMods[0], got.NativeMods[1])
	}
	if !got.NativeMods[2].Checked || !got.NativeMods[2].SmartDefault {
		t.Fatalf("expected Fractured T1 Life to be smart-preselected, got %+v", got.NativeMods[2])
	}
	if !got.NativeMods[5].Checked || !got.NativeMods[5].SmartDefault {
		t.Fatalf("expected T2 Lightning Resistance to be smart-preselected, got %+v", got.NativeMods[5])
	}

	// Disabling SmartPreselectMods via Settings leaves all mods unchecked on open while preserving SmartDefault.
	smartOff := false
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         cfg.UnifiedHotkey,
		League:                cfg.League,
		ModTolerancePercent:   cfg.ModTolerancePercent,
		ModToleranceMode:      cfg.ModToleranceMode,
		SmartPreselectMods:    &smartOff,
		DisplayCurrency:       cfg.DisplayCurrency,
		CatalogRefreshMinutes: cfg.CatalogRefreshMinutes,
	}); err != nil {
		t.Fatalf("UpdateSettings disable SmartPreselectMods: %v", err)
	}
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey with SmartPreselectMods=false: %v", err)
	}
	unchecked := desktop.lastGearShow().payload
	for _, m := range unchecked.NativeMods {
		if m.Checked {
			t.Fatalf("mod %q must be unchecked when SmartPreselectMods is disabled", m.Text)
		}
	}
	if !unchecked.NativeMods[2].SmartDefault {
		t.Fatalf("expected SmartDefault to remain true even when SmartPreselectMods is disabled")
	}

	// Check hybrid split on indices 3 & 4 ("Phantom's", Prefix, Tier 2, IsHybrid=true).
	if !got.NativeMods[3].IsHybrid || !got.NativeMods[4].IsHybrid || got.NativeMods[3].Tier != 2 || got.NativeMods[3].Affix != "Prefix" {
		t.Fatalf("hybrid modifier not split properly: %+v / %+v", got.NativeMods[3], got.NativeMods[4])
	}

	// Check Mod Roll Tolerance (5% min-only) on +40% Lightning Resistance -> Min=38, Max=nil.
	resMod := got.NativeMods[5]
	if resMod.Affix != "Suffix" || resMod.Tier != 2 || resMod.Min == nil || *resMod.Min != 38 || resMod.Max != nil {
		t.Fatalf("unexpected Lightning Res mod/tolerance: %+v", resMod)
	}

	// Plain Ctrl+C fallback (no "{ ... }" headers) still separates (rune) and (implicit) mods cleanly.
	cb.captureText = `Item Class: Rings
Rarity: Rare
Storm Coil
Topaz Ring
--------
Item Level: 79
--------
+28% to Lightning Resistance (implicit)
--------
+80 to Maximum Life
+36% to Fire Resistance
+12% to Cold Resistance (rune)
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey plain Ctrl+C fallback: %v", err)
	}
	plain := desktop.lastGearShow().payload
	if len(plain.NativeMods) != 3 || len(plain.SocketedMods) != 1 {
		t.Fatalf("Ctrl+C fallback mismatch: native=%d socketed=%d", len(plain.NativeMods), len(plain.SocketedMods))
	}

	// Real PoE2 Crossbow & Wand metadata (Requires:, Reload Time:, Grants Skill:) must not leak into modifiers.
	cb.captureText = `Item Class: Crossbows
Rarity: Rare
Dread Volley
Expert Bombard Crossbow
--------
Physical Damage: 120-200
Critical Hit Chance: 5.00%
Attacks per Second: 1.60
Reload Time: 0.80 seconds
--------
Requires: Level 67, 89 Str, 89 Dex
--------
Item Level: 80
--------
+32% to Cold Resistance
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Crossbow: %v", err)
	}
	xbow := desktop.lastGearShow().payload
	if len(xbow.NativeMods) != 1 || xbow.NativeMods[0].Text != "+32% to Cold Resistance" {
		t.Fatalf("Crossbow metadata leaked into NativeMods: %+v", xbow.NativeMods)
	}

	cb.captureText = `Item Class: Wands
Rarity: Rare
Gloom Spire
Siphoning Wand
--------
Requires: Level 61, 112 Int
--------
Grants Skill: Level 18 Power Siphon
--------
Item Level: 79
--------
+4 to Level of all Lightning Spell Skills
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Wand: %v", err)
	}
	wand := desktop.lastGearShow().payload
	if len(wand.NativeMods) != 1 || wand.NativeMods[0].Text != "+4 to Level of all Lightning Spell Skills" {
		t.Fatalf("Wand metadata leaked into NativeMods: %+v", wand.NativeMods)
	}

	// Quality Flask & Charm property lines (Recovers / Consumes / Lasts / Used when) must not leak into modifiers.
	cb.captureText = `Item Class: Life Flasks
Rarity: Magic
Bubbling Ultimate Life Flask of the Alchemist
--------
Quality: +20% (augmented)
Recovers 1104 (augmented) Life over 3 Seconds
Consumes 10 of 75 Charges on use
Currently has 75 Charges
--------
Requires: Level 60
--------
Item Level: 81
--------
25% increased Amount Recovered
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Quality Flask: %v", err)
	}
	flask := desktop.lastGearShow().payload
	if len(flask.NativeMods) != 1 || flask.NativeMods[0].Text != "25% increased Amount Recovered" {
		t.Fatalf("Quality Flask property lines leaked into NativeMods: %+v", flask.NativeMods)
	}

	cb.captureText = `Item Class: Charms
Rarity: Magic
Chemist's Thawing Charm of Refilling
--------
Quality: +20% (augmented)
Lasts 3.60 (augmented) Seconds
Consumes 40 of 80 Charges on use
Used when you become Frozen
--------
Item Level: 79
--------
20% reduced Charges used
--------
Used automatically when condition is met. Can only hold charges while in belt. Refill at Wells or by killing monsters.
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Quality Charm: %v", err)
	}
	charm := desktop.lastGearShow().payload
	if len(charm.NativeMods) != 1 || charm.NativeMods[0].Text != "20% reduced Charges used" {
		t.Fatalf("Quality Charm property/footer lines leaked into NativeMods: %+v", charm.NativeMods)
	}

	// Time-Lost Jewel "Radius: Medium" section must not leak into modifiers.
	cb.captureText = `Item Class: Jewels
Rarity: Rare
Maelstrom Heart
Time-Lost Sapphire
--------
Radius: Medium
--------
Item Level: 81
--------
14% increased Maximum Energy Shield
--------
Place into an allocated Jewel Socket on the Passive Skill Tree.
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Time-Lost Jewel: %v", err)
	}
	jewel := desktop.lastGearShow().payload
	if len(jewel.NativeMods) != 1 || jewel.NativeMods[0].Text != "14% increased Maximum Energy Shield" {
		t.Fatalf("Time-Lost Jewel Radius/footer leaked into NativeMods: %+v", jewel.NativeMods)
	}

	// Catalysed Ring ("Quality (Life Modifiers): +20% (augmented)") must not leak into modifiers.
	cb.captureText = `Item Class: Rings
Rarity: Rare
Blood Loop
Ruby Ring
--------
Quality (Life Modifiers): +20% (augmented)
--------
Item Level: 81
--------
+24% to Fire Resistance (implicit)
--------
+95 to Maximum Life
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Catalysed Ring: %v", err)
	}
	ring := desktop.lastGearShow().payload
	if len(ring.NativeMods) != 2 {
		t.Fatalf("Catalysed Quality line leaked into NativeMods: %+v", ring.NativeMods)
	}
}

func TestGearCheckWeaponNormalizedDPSCorruptedDefaultAndFocusReturn(t *testing.T) {
	store, _ := config.NewStore(t.TempDir())
	cfg, _ := store.Load()
	cfg.ModTolerancePercent = 5
	cfg.ModToleranceMode = "symmetric"
	_ = store.Save(cfg)

	cb := &fakeClipboard{captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})
	desktop.SetForegroundWindow(0xBEEF)

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Uncorrupted 0% Quality weapon with 100% native phys + 20% Iron Rune + 1-20 Lightning Rune.
	// Base phys = 100 -> displayed = 100 * 1.0 * 2.2 = 220; normalized @ 20% Q excl. rune = 100 * 1.2 * 2.0 = 240 -> pDPS = 360.0.
	// Displayed elem avg = 75, minus rune avg 10.5 = 64.5 -> eDPS = 96.75 (~96.8), TotalDPS = 456.8.
	cb.captureText = `Item Class: Quarterstaves
Rarity: Rare
Bramble Pillar
Gothic Quarterstaff
--------
Physical Damage: 220-220 (augmented)
Elemental Damage: 50-100 (augmented)
Attacks per Second: 1.50
--------
Sockets: S S
--------
Item Level: 81
--------
20% increased Physical Damage (rune)
Adds 1 to 20 Lightning Damage (rune)
--------
{ Prefix Modifier "Merciless" (Tier: 1) }
100% increased Physical Damage
{ Suffix Modifier "of the Tempest" (Tier: 2) }
+40% to Lightning Resistance
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey weapon: %v", err)
	}

	got := desktop.lastGearShow().payload
	if !got.NormalizedStats.HasWeaponStats || got.NormalizedStats.PDPS != 360.0 || got.NormalizedStats.EDPS != 96.8 || got.NormalizedStats.TotalDPS != 456.8 {
		t.Fatalf("unexpected weapon Normalized Gear Stats: %+v", got.NormalizedStats)
	}

	// Symmetric +/-5% tolerance on +40% Lightning Res -> Min=38, Max=42.
	resMod := got.NativeMods[1]
	if resMod.Min == nil || *resMod.Min != 38 || resMod.Max == nil || *resMod.Max != 42 {
		t.Fatalf("expected symmetric bounds [38, 42], got min=%v max=%v", resMod.Min, resMod.Max)
	}

	// Re-triggering hotkey while Gear Check Panel is already open (foreground is panel 0xCAFE)
	// must preserve the original PoE2 HWND (0xBEEF) for focus return.
	desktop.SetForegroundWindow(0xCAFE)
	cb.captureText = `Item Class: Body Armours
Rarity: Rare
Blight Shroud
Expert Robe
--------
Quality: +10% (augmented)
Energy Shield: 220 (augmented)
--------
Item Level: 80
--------
+50 to Maximum Life
--------
Corrupted
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey corrupted armour: %v", err)
	}
	corrupted := desktop.lastGearShow().payload
	if !corrupted.Corrupted || corrupted.DefaultCorruptedFilter != "any" {
		t.Fatalf("expected corrupted gear to default Corrupted filter to 'any', got corrupted=%v filter=%q", corrupted.Corrupted, corrupted.DefaultCorruptedFilter)
	}
	// Corrupted item keeps its 10% quality instead of pretending it can be raised to 20%.
	if corrupted.NormalizedStats.EnergyShield != 220 {
		t.Fatalf("corrupted armour quality should not be raised to 20%%: got ES=%d, want 220", corrupted.NormalizedStats.EnergyShield)
	}

	// Closing with restoreFocus=true (Esc / close button) returns focus to original PoE2 HWND 0xBEEF.
	if err := svc.CloseGearPanel(true); err != nil {
		t.Fatalf("CloseGearPanel(true): %v", err)
	}
	if svc.IsGearPanelOpen() {
		t.Fatal("expected Gear Check Panel closed")
	}
	hides := desktop.gearHideCalls()
	if len(hides) != 1 || hides[0] != 0xBEEF {
		t.Fatalf("expected HideGearPanel(0xBEEF), got %v", hides)
	}

	// Open again and close with restoreFocus=false (clicking outside) -> passes 0 so focus isn't yanked.
	desktop.SetForegroundWindow(0xBEEF)
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("re-open Gear Check: %v", err)
	}
	if err := svc.CloseGearPanel(false); err != nil {
		t.Fatalf("CloseGearPanel(false): %v", err)
	}
	hides = desktop.gearHideCalls()
	if len(hides) != 2 || hides[1] != 0 {
		t.Fatalf("expected HideGearPanel(0) on click-outside dismiss, got %v", hides)
	}

	// Non-local ES Recharge Rate mod must NOT inflate local % increased Energy Shield when stripping a Rune:
	// Base ES=400, Quality=+20%, Native 100% inc ES + 20% Iron Rune -> displayed 400*1.2*2.2 = 1056;
	// Normalized ES excl. rune = 1056 * (2.0/2.2) = 960 (NOT 972 from counting 30% ES Recharge Rate).
	cb.captureText = `Item Class: Body Armours
Rarity: Rare
Aegis Shroud
Expert Hexer's Robe
--------
Quality: +20% (augmented)
Energy Shield: 1056 (augmented)
--------
Item Level: 81
--------
20% increased Armour, Evasion and Energy Shield (rune)
--------
100% increased Energy Shield
30% increased Energy Shield Recharge Rate
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey ES recharge armour: %v", err)
	}
	if es := desktop.lastGearShow().payload.NormalizedStats.EnergyShield; es != 960 {
		t.Fatalf("non-local ES Recharge Rate skewed Normalized ES: got %d, want 960", es)
	}

	// Weapon with flat physical rune + attack speed rune + non-local ally AS mod + spell-only flat rune:
	// Non-local "Allies in your Presence have 20% increased Attack Speed" and "Adds 5 to 15 Cold Damage to Spells (rune)"
	// must NOT affect local APS or local eDPS normalization.
	// Base phys=90 + flat phys rune avg 10 = 100; Quality=+20%, no inc phys -> displayed phys=120;
	// Base APS=1.0, native 20% inc AS + 10% AS rune -> displayed APS=1.30;
	// Displayed elem 50-50 (avg 50) must stay untouched by the spell-only Cold rune -> eDPS = 50 * 1.20 = 60.0;
	// Normalized excl. runes: phys avg = (120/1.2 - 10)*1.2 = 108, APS = 1.30*(1.2/1.3) = 1.20 -> pDPS = 129.6, total = 189.6.
	cb.captureText = `Item Class: One Hand Maces
Rarity: Rare
Iron Crag
Expert Warhammer
--------
Quality: +20% (augmented)
Physical Damage: 120-120 (augmented)
Elemental Damage: 50-50 (augmented)
Attacks per Second: 1.30 (augmented)
--------
Item Level: 80
--------
Adds 5 to 15 Physical Damage (rune)
Adds 5 to 15 Cold Damage to Spells (rune)
10% increased Attack Speed (rune)
--------
20% increased Attack Speed
Allies in your Presence have 20% increased Attack Speed
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey flat phys + AS rune weapon: %v", err)
	}
	if gotWep := desktop.lastGearShow().payload.NormalizedStats; gotWep.PDPS != 129.6 || gotWep.EDPS != 60.0 || gotWep.TotalDPS != 189.6 {
		t.Fatalf("flat phys / AS / spell rune normalization wrong: got %+v, want pDPS=129.6 eDPS=60.0 total=189.6", gotWep)
	}

	// PoE2 split elemental weapon lines (Fire Damage / Cold Damage / Lightning Damage) compute eDPS and do not leak into mods.
	cb.captureText = `Item Class: Bows
Rarity: Rare
Tempest String
Expert Dualstring Bow
--------
Fire Damage: 20-40 (augmented)
Lightning Damage: 10-50 (augmented)
Attacks per Second: 1.50
--------
Item Level: 81
--------
+30% to Fire Resistance
`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey split elemental weapon: %v", err)
	}
	splitElem := desktop.lastGearShow().payload
	// Fire avg = 30, Lightning avg = 30 -> total elem avg = 60 -> eDPS = 60 * 1.50 = 90.0.
	if !splitElem.NormalizedStats.HasWeaponStats || splitElem.NormalizedStats.EDPS != 90.0 || splitElem.NormalizedStats.TotalDPS != 90.0 {
		t.Fatalf("split elemental weapon eDPS mismatch: got %+v, want eDPS=90.0", splitElem.NormalizedStats)
	}
	if len(splitElem.NativeMods) != 1 || splitElem.NativeMods[0].Text != "+30% to Fire Resistance" {
		t.Fatalf("split elemental weapon lines leaked into NativeMods: %+v", splitElem.NativeMods)
	}

	// Triggering Quick Check on a currency drop while Gear Check Panel is open must close the panel.
	cb.captureText = divineOrbSnapshot
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey Quick Check over open Gear Panel: %v", err)
	}
	if svc.IsGearPanelOpen() || !svc.IsTooltipVisible() {
		t.Fatalf("expected Gear Check Panel closed when Quick Check Tooltip opened (gearOpen=%v tooltipVisible=%v)", svc.IsGearPanelOpen(), svc.IsTooltipVisible())
	}
}

type fakeTradeTransport struct {
	mu       sync.Mutex
	requests []trade.Request
	handler  func(req trade.Request) (trade.Response, error)
}

func (f *fakeTradeTransport) Do(_ context.Context, req trade.Request) (trade.Response, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	h := f.handler
	f.mu.Unlock()
	return h(req)
}

func (f *fakeTradeTransport) setHandler(h func(req trade.Request) (trade.Response, error)) {
	f.mu.Lock()
	f.handler = h
	f.mu.Unlock()
}

func (f *fakeTradeTransport) recordedRequests() []trade.Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]trade.Request, len(f.requests))
	copy(out, f.requests)
	return out
}

func sampleTradeMetadataResponse(req trade.Request) (trade.Response, error) {
	headers := map[string]string{"content-type": "application/json"}
	switch req.Path {
	case trade.PathLeagues:
		return trade.Response{
			StatusCode: http.StatusOK,
			Headers:    headers,
			Body: []byte(`{
				"result": [
					{"id": "Dawn of the Hunt", "text": "Dawn of the Hunt", "realm": "poe2"},
					{"id": "Hardcore Dawn of the Hunt", "text": "Hardcore Dawn of the Hunt", "realm": "poe2"},
					{"id": "Standard", "text": "Standard", "realm": "poe2"}
				]
			}`),
		}, nil
	case trade.PathStats:
		return trade.Response{
			StatusCode: http.StatusOK,
			Headers:    headers,
			Body: []byte(`{
				"result": [
					{
						"label": "Explicit",
						"entries": [
							{"id": "explicit.stat_phys_adds", "text": "Adds # to # Physical Damage", "type": "explicit"},
							{"id": "explicit.stat_lightning_res", "text": "+#% to Lightning Resistance", "type": "explicit"}
						]
					},
					{
						"label": "Rune",
						"entries": [
							{"id": "rune.stat_inc_phys", "text": "#% increased Physical Damage", "type": "rune"}
						]
					}
				]
			}`),
		}, nil
	case trade.PathItems:
		return trade.Response{
			StatusCode: http.StatusOK,
			Headers:    headers,
			Body: []byte(`{
				"result": [
					{
						"label": "Weapons",
						"entries": [
							{"type": "Gothic Quarterstaff", "text": "Gothic Quarterstaff"}
						]
					}
				]
			}`),
		}, nil
	default:
		return trade.Response{StatusCode: http.StatusNotFound}, nil
	}
}

func setTestLeague(t *testing.T, svc *overlay.Service, league string) {
	t.Helper()
	cfg := svc.Config()
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         cfg.UnifiedHotkey,
		QuickCheckHotkey:      cfg.QuickCheckHotkey,
		League:                league,
		ModTolerancePercent:   cfg.ModTolerancePercent,
		ModToleranceMode:      cfg.ModToleranceMode,
		DisplayCurrency:       cfg.DisplayCurrency,
		CatalogRefreshMinutes: cfg.CatalogRefreshMinutes,
	}); err != nil {
		t.Fatalf("UpdateSettings(league=%q) failed: %v", league, err)
	}
}

func TestTradeMetadataSyncStartupHydrationAndActiveLeagueWiring(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Track which league the Price Catalog provider is asked to sync.
	var (
		mu             sync.Mutex
		catalogLeagues []string
	)
	catalogSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		catalogLeagues = append(catalogLeagues, r.URL.Query().Get("league"))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			_, _ = w.Write([]byte(`{
				"core": {"primary": "exalted", "rates": {"exalted": 1.0, "chaos": 2.0, "divine": 0.0083333333}},
				"items": [{"id": "divine", "name": "Divine Orb"}],
				"lines": [{"id": "divine", "primaryValue": 120}]
			}`))
			return
		}
		_, _ = w.Write([]byte(`{"lines": []}`))
	}))
	defer catalogSrv.Close()

	clk := newFakeClock()
	priceCatalog := catalog.NewService(dir, catalog.NewPoeNinjaClient(catalogSrv.Client(), catalogSrv.URL), clk.Now)
	transport := &fakeTradeTransport{handler: sampleTradeMetadataResponse}
	tradeMeta := trade.NewMetadataService(dir, transport, clk.Now)

	cb := &fakeClipboard{captureText: identifiedRareGearSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, tradeMeta)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Step 1: Sync Trade2 static metadata through the Trade Session transport.
	snap, err := svc.SyncTradeMetadata(context.Background())
	if err != nil {
		t.Fatalf("SyncTradeMetadata failed: %v", err)
	}
	if len(snap.Leagues) != 3 || len(snap.Stats) != 3 || len(snap.Items) != 1 {
		t.Fatalf("unexpected synced metadata snapshot: %+v", snap)
	}
	for _, r := range transport.recordedRequests() {
		if r.Headers["User-Agent"] != trade.UserAgent {
			t.Errorf("request %s missing descriptive User-Agent: got %q", r.Path, r.Headers["User-Agent"])
		}
	}
	if _, err := os.Stat(tradeMeta.CachePath()); err != nil {
		t.Fatalf("expected cached trade2_metadata.json on disk: %v", err)
	}

	// Step 2: Switch active league to a live league fetched from Trade2 metadata and verify
	// it drives both Price Catalog refreshes and Gear Check payloads.
	setTestLeague(t, svc, "Dawn of the Hunt")
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog for active league failed: %v", err)
	}
	mu.Lock()
	gotCatalogLeagues := append([]string(nil), catalogLeagues...)
	mu.Unlock()
	if len(gotCatalogLeagues) == 0 || gotCatalogLeagues[0] != "Dawn of the Hunt" {
		t.Fatalf("expected Price Catalog to query active league Dawn of the Hunt, got %v", gotCatalogLeagues)
	}

	// Step 3: Simulate app restart — a brand-new Service with an offline nil trade transport
	// must hydrate cached leagues, stat IDs, and base types from disk immediately at startup.
	restartedMeta := trade.NewMetadataService(dir, nil, clk.Now)
	restartedCatalog := catalog.NewService(dir, nil, clk.Now)
	svc2, err := overlay.NewService(store, cb, desktop, clk, restartedCatalog, restartedMeta)
	if err != nil {
		t.Fatalf("NewService (restart): %v", err)
	}
	defer svc2.Close()

	status := svc2.TradeMetadataStatus()
	if len(status.Leagues) != 3 || status.StatsCount != 3 || status.ItemsCount != 1 {
		t.Fatalf("expected startup hydration of cached Trade2 metadata, got %+v", status)
	}
	if svc2.Config().League != "Dawn of the Hunt" {
		t.Fatalf("expected persisted active league Dawn of the Hunt, got %q", svc2.Config().League)
	}
	if stat, ok := svc2.ResolveStatID(item.ModExplicit, "+40% to Lightning Resistance"); !ok || stat.ID != "explicit.stat_lightning_res" {
		t.Fatalf("expected hydrated ResolveStatID match, got (%+v, %v)", stat, ok)
	}
	if base, ok := svc2.LookupBaseType("Gothic Quarterstaff"); !ok || base.Category != "Weapons" {
		t.Fatalf("expected hydrated LookupBaseType match, got (%+v, %v)", base, ok)
	}

	// Trigger Gear Check on identified Rare gear and verify both active league and resolved StatIDs flow through.
	if err := svc2.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey on restarted service: %v", err)
	}
	gearPayload := desktop.lastGearShow().payload
	if gearPayload.League != "Dawn of the Hunt" {
		t.Fatalf("expected GearCheckPayload.League=Dawn of the Hunt, got %q", gearPayload.League)
	}
	if len(gearPayload.NativeMods) < 2 || gearPayload.NativeMods[0].StatID != "explicit.stat_phys_adds" || gearPayload.NativeMods[1].StatID != "explicit.stat_lightning_res" {
		t.Fatalf("expected resolved StatIDs on GearCheckPayload.NativeMods, got %+v", gearPayload.NativeMods)
	}
}

func TestTradeMetadataSessionRequiredSurfacesOn401And403(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	clk := newFakeClock()
	transport := &fakeTradeTransport{handler: sampleTradeMetadataResponse}
	tradeMeta := trade.NewMetadataService(dir, transport, clk.Now)
	cb := &fakeClipboard{}
	desktop := newFakeDesktop(overlay.Point{X: 200, Y: 200}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, tradeMeta)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Seed valid cached metadata first.
	if _, err := svc.SyncTradeMetadata(context.Background()); err != nil {
		t.Fatalf("initial SyncTradeMetadata: %v", err)
	}

	// Simulate 401 Unauthorized and 403 Forbidden from Trade2 transport.
	for _, code := range []int{http.StatusUnauthorized, http.StatusForbidden} {
		transport.setHandler(func(trade.Request) (trade.Response, error) {
			return trade.Response{StatusCode: code}, nil
		})

		_, err := svc.SyncTradeMetadata(context.Background())
		if !errors.Is(err, trade.ErrSessionRequired) {
			t.Fatalf("HTTP %d: expected trade.ErrSessionRequired, got %v", code, err)
		}
		var sessionErr *trade.SessionRequiredError
		if !errors.As(err, &sessionErr) || sessionErr.StatusCode != code {
			t.Fatalf("HTTP %d: expected *trade.SessionRequiredError with status %d, got %+v", code, code, sessionErr)
		}

		st := svc.TradeMetadataStatus()
		if !st.SessionRequired {
			t.Fatalf("HTTP %d: expected TradeMetadataStatus.SessionRequired=true", code)
		}
		if st.StatsCount != 3 || len(st.Leagues) != 3 {
			t.Fatalf("HTTP %d: expected existing cached metadata preserved, got %+v", code, st)
		}
	}

	// Recovery path opens the embedded WebView2 Trade Browser window via desktop adapter.
	if err := svc.OpenTradeBrowser(); err != nil {
		t.Fatalf("OpenTradeBrowser failed: %v", err)
	}
	if desktop.tradeBrowserOpenCount() != 1 {
		t.Fatalf("expected 1 OpenTradeBrowser call, got %d", desktop.tradeBrowserOpenCount())
	}

	// Once the user signs in and Trade2 responds 200 again, SessionRequired clears cleanly.
	transport.setHandler(sampleTradeMetadataResponse)
	if _, err := svc.SyncTradeMetadata(context.Background()); err != nil {
		t.Fatalf("recovery SyncTradeMetadata failed: %v", err)
	}
	if svc.TradeMetadataStatus().SessionRequired {
		t.Fatalf("expected SessionRequired=false after successful recovery sync")
	}
}

func TestLeagueSwitchDuringInFlightCatalogRefreshNeverClobbersActiveLeague(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			if r.URL.Query().Get("league") == "Standard" {
				select {
				case started <- struct{}{}:
				default:
				}
				<-release
			}
			_, _ = w.Write([]byte(`{
				"core": {"primary": "exalted", "rates": {"exalted": 1.0, "chaos": 2.0, "divine": 0.0083333333}},
				"items": [{"id": "divine", "name": "Divine Orb"}],
				"lines": [{"id": "divine", "primaryValue": 120}]
			}`))
			return
		}
		_, _ = w.Write([]byte(`{"lines": []}`))
	}))
	defer srv.Close()

	clk := newFakeClock()
	priceCatalog := catalog.NewService(dir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	cb := &fakeClipboard{captureText: divineOrbSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 200, Y: 200}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	// Start a catalog refresh for the initial league ("Standard") and pause it mid-flight.
	done := make(chan error, 1)
	go func() {
		_, err := svc.RefreshCatalog(context.Background())
		done <- err
	}()
	<-started

	// Switch active league to "Dawn of the Hunt" while "Standard" HTTP fetch is still in flight.
	setTestLeague(t, svc, "Dawn of the Hunt")

	// Release the in-flight "Standard" fetch and wait for it to finish.
	close(release)
	if err := <-done; err != nil {
		t.Fatalf("in-flight Standard RefreshCatalog failed: %v", err)
	}

	// In-memory Price Catalog must NOT have been overwritten by the stale "Standard" refresh.
	if count, _, _ := svc.CatalogStatus(); count != 0 {
		t.Fatalf("expected 0 in-memory entries for uncached Dawn of the Hunt, got %d (clobbered by Standard)", count)
	}

	// Switching to a league with a corrupt cache file must also clear previous in-memory entries.
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog for Dawn of the Hunt failed: %v", err)
	}
	if count, _, _ := svc.CatalogStatus(); count == 0 {
		t.Fatalf("expected Dawn of the Hunt catalog populated")
	}
	if err := os.WriteFile(priceCatalog.CachePath("Corrupt League"), []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write corrupt cache: %v", err)
	}
	setTestLeague(t, svc, "Corrupt League")
	if count, _, _ := svc.CatalogStatus(); count != 0 {
		t.Fatalf("expected corrupt league cache to clear previous league entries, got %d", count)
	}
}

type stubSecondaryValuator struct {
	est *trade.SecondaryValuation
}

func (s stubSecondaryValuator) Name() string { return "stub-v2-ml" }
func (s stubSecondaryValuator) Estimate(context.Context, string, trade.GearSearchInput) (*trade.SecondaryValuation, error) {
	return s.est, nil
}

func TestGearCheckSearchEndToEndSummaryCurrencyAndTradeWebURL(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	// Seed Price Catalog with Exalted/Chaos/Divine rates so Trade2 listings convert cleanly.
	catalogSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/poe2/api/economy/exchange/current/overview" && r.URL.Query().Get("type") == "Currency" {
			_, _ = w.Write([]byte(`{
				"core": {"primary": "exalted", "rates": {"exalted": 1.0, "chaos": 2.0, "divine": 0.0083333333}},
				"items": [{"id": "divine", "name": "Divine Orb"}],
				"lines": [{"id": "divine", "primaryValue": 120}]
			}`))
			return
		}
		_, _ = w.Write([]byte(`{"lines": []}`))
	}))
	defer catalogSrv.Close()

	clk := newFakeClock()
	now := clk.Now()
	priceCatalog := catalog.NewService(dir, catalog.NewPoeNinjaClient(catalogSrv.Client(), catalogSrv.URL), clk.Now)

	var lastSearchPayload trade.SearchPayload
	transport := &fakeTradeTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			switch {
			case req.Path == trade.PathLeagues || req.Path == trade.PathStats || req.Path == trade.PathItems:
				return sampleTradeMetadataResponse(req)
			case req.Path == "/api/trade2/search/poe2/Dawn%20of%20the%20Hunt":
				_ = json.Unmarshal(req.Body, &lastSearchPayload)
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers:    map[string]string{"content-type": "application/json"},
					Body:       []byte(`{"id":"search-xyz","result":["l1","l2","l3","l4","l5","l6"],"total":18}`),
				}, nil
			case req.Path == "/api/trade2/fetch/l1,l2,l3,l4,l5,l6?query=search-xyz&realm=poe2":
				body, _ := json.Marshal(map[string]any{
					"result": []map[string]any{
						{"id": "l1", "listing": map[string]any{"method": "securable", "indexed": now.Add(-5 * time.Minute).Format(time.RFC3339), "account": map[string]any{"name": "fixer"}, "price": map[string]any{"amount": 1, "currency": "exalted"}}, "item": map[string]any{"ilvl": 81}},
						{"id": "l2", "listing": map[string]any{"method": "securable", "indexed": now.Add(-12 * time.Minute).Format(time.RFC3339), "account": map[string]any{"name": "s1"}, "price": map[string]any{"amount": 100, "currency": "exalted"}}, "item": map[string]any{"ilvl": 81}},
						{"id": "l3", "listing": map[string]any{"method": "securable", "indexed": now.Add(-30 * time.Minute).Format(time.RFC3339), "account": map[string]any{"name": "s2"}, "price": map[string]any{"amount": 1, "currency": "divine"}}, "item": map[string]any{"ilvl": 82}},
						{"id": "l4", "listing": map[string]any{"method": "securable", "indexed": now.Add(-1 * time.Hour).Format(time.RFC3339), "account": map[string]any{"name": "s3"}, "price": map[string]any{"amount": 260, "currency": "chaos"}}, "item": map[string]any{"ilvl": 81}},
						{"id": "l5", "listing": map[string]any{"method": "securable", "indexed": now.Add(-2 * time.Hour).Format(time.RFC3339), "account": map[string]any{"name": "s4"}, "price": map[string]any{"amount": 140, "currency": "exalted"}}, "item": map[string]any{"ilvl": 82}},
						{"id": "l6", "listing": map[string]any{"method": "securable", "indexed": now.Add(-3 * time.Hour).Format(time.RFC3339), "account": map[string]any{"name": "troll"}, "price": map[string]any{"amount": 100, "currency": "divine"}}, "item": map[string]any{"ilvl": 81}},
					},
				})
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers:    map[string]string{"content-type": "application/json"},
					Body:       body,
				}, nil
			default:
				return trade.Response{StatusCode: http.StatusNotFound}, nil
			}
		},
	}

	tradeMeta := trade.NewMetadataService(dir, transport, clk.Now)
	cb := &fakeClipboard{}
	desktop := newFakeDesktop(overlay.Point{X: 200, Y: 200}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, tradeMeta)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if _, err := svc.SyncTradeMetadata(context.Background()); err != nil {
		t.Fatalf("SyncTradeMetadata: %v", err)
	}
	setTestLeague(t, svc, "Dawn of the Hunt")
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog: %v", err)
	}
	svc.SetSecondaryValuator(stubSecondaryValuator{
		est: &trade.SecondaryValuation{Source: "v2-ml-preview", PriceText: "1.1 div", Confidence: 0.84},
	})

	minRes := 38.0
	maxRes := 42.0
	minPDPS := 340.0
	iLvl := 81
	summary, err := svc.SearchGear(context.Background(), trade.GearSearchInput{
		BaseType:    "Gothic Quarterstaff",
		ItemClass:   "Quarterstaves",
		ItemLevel:   &iLvl,
		Corrupted:   "no",
		PhysicalDPS: &trade.BoundFilter{Min: &minPDPS},
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minRes, Max: &maxRes},
		},
	})
	if err != nil {
		t.Fatalf("SearchGear failed: %v", err)
	}

	// Verify mod-to-query mapping, outlier trimming, Display Currency conversion, and secondary hook.
	if len(lastSearchPayload.Query.Stats[0].Filters) != 1 || lastSearchPayload.Query.Stats[0].Filters[0].ID != "explicit.stat_lightning_res" {
		t.Fatalf("expected mapped explicit.stat_lightning_res in query, got %+v", lastSearchPayload.Query.Stats)
	}
	if summary.TrimmedOutliers != 2 {
		t.Fatalf("expected 2 outliers trimmed (1 ex fixer + 100 div troll), got %d", summary.TrimmedOutliers)
	}
	// Cleaned pool: [100 ex, 120 ex, 130 ex, 140 ex] -> median = 125 ex = 1.04 div.
	if summary.MedianPrice != "1.04 div" || summary.Currency != "divine" {
		t.Fatalf("unexpected ListingSummary median: %+v", summary)
	}
	if summary.PercentileBand == "" || len(summary.Listings) != 4 || summary.Listings[0].Age != "12m ago" {
		t.Fatalf("unexpected ListingSummary listings/band: %+v", summary)
	}
	if summary.SecondaryEstimate == nil || summary.SecondaryEstimate.Source != "v2-ml-preview" {
		t.Fatalf("expected optional SecondaryEstimate attached, got %+v", summary.SecondaryEstimate)
	}
	wantURL := "https://www.pathofexile.com/trade2/search/poe2/Dawn%20of%20the%20Hunt/search-xyz"
	if summary.SearchURL != wantURL {
		t.Fatalf("SearchURL = %q, want %q", summary.SearchURL, wantURL)
	}

	// Open on Trade Web validates official URL and delegates to desktop browser launcher.
	if err := svc.OpenTradeWebURL(summary.SearchURL); err != nil {
		t.Fatalf("OpenTradeWebURL failed: %v", err)
	}
	if urls := desktop.externalURLs(); len(urls) != 1 || urls[0] != wantURL {
		t.Fatalf("expected desktop OpenExternalURL(%q), got %v", wantURL, urls)
	}
	if err := svc.OpenTradeWebURL("https://evil.example/phish"); err == nil {
		t.Fatalf("expected OpenTradeWebURL to reject non-official URL")
	}

	// 401 from Trade2 search surfaces ErrSessionRequired and updates TradeMetadataStatus.
	transport.setHandler(func(trade.Request) (trade.Response, error) {
		return trade.Response{StatusCode: http.StatusUnauthorized}, nil
	})
	if _, err := svc.SearchGear(context.Background(), trade.GearSearchInput{ItemClass: "Quarterstaves"}); !errors.Is(err, trade.ErrSessionRequired) {
		t.Fatalf("expected ErrSessionRequired on 401 search, got %v", err)
	}
	if !svc.TradeMetadataStatus().SessionRequired {
		t.Fatalf("expected TradeMetadataStatus.SessionRequired=true after 401 SearchGear")
	}
}

func TestGearCheckQueryCacheRateLimitPacing429And403Recovery(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	clk := newFakeClock()
	var (
		mu             sync.Mutex
		searchCalls    int
		fetchCalls     int
		slept          []time.Duration
		forceStatus    int
		forceFetch429  bool
	)

	rawTransport := &fakeTradeTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			if req.Path == trade.PathLeagues || req.Path == trade.PathStats || req.Path == trade.PathItems {
				return sampleTradeMetadataResponse(req)
			}

			mu.Lock()
			statusOverride := forceStatus
			mu.Unlock()
			if statusOverride == http.StatusTooManyRequests {
				return trade.Response{
					StatusCode: http.StatusTooManyRequests,
					Headers: map[string]string{
						"retry-after":           "30",
						"x-rate-limit-rules":    "Ip",
						"x-rate-limit-ip":       "2:10:60",
						"x-rate-limit-ip-state": "3:10:30",
					},
				}, nil
			}
			if statusOverride == http.StatusForbidden {
				return trade.Response{StatusCode: http.StatusForbidden}, nil
			}

			now := clk.Now()
			if req.Method == http.MethodPost {
				mu.Lock()
				searchCalls++
				cur := searchCalls
				mu.Unlock()
				state := "1:10:0"
				if cur >= 2 {
					state = "2:10:0"
				}
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers: map[string]string{
						"content-type":          "application/json",
						"x-rate-limit-rules":    "Ip",
						"x-rate-limit-ip":       "2:10:60",
						"x-rate-limit-ip-state": state,
					},
					Body: []byte(`{"id":"q-cache-1","result":["l1"],"total":1}`),
				}, nil
			}

			mu.Lock()
			fetch429 := forceFetch429
			fetchCalls++
			mu.Unlock()
			if fetch429 {
				return trade.Response{
					StatusCode: http.StatusTooManyRequests,
					Headers: map[string]string{
						"retry-after":           "20",
						"x-rate-limit-rules":    "Ip",
						"x-rate-limit-ip":       "5:10:60",
						"x-rate-limit-ip-state": "6:10:20",
					},
				}, nil
			}
			body, _ := json.Marshal(map[string]any{
				"result": []map[string]any{
					{
						"id": "l1",
						"listing": map[string]any{
							"method":  "securable",
							"indexed": now.Add(-5 * time.Minute).Format(time.RFC3339),
							"account": map[string]any{"name": "s1"},
							"price":   map[string]any{"amount": 50, "currency": "exalted"},
						},
						"item": map[string]any{"ilvl": 81},
					},
				},
			})
			return trade.Response{
				StatusCode: http.StatusOK,
				Headers:    map[string]string{"content-type": "application/json"},
				Body:       body,
			}, nil
		},
	}

	limiter := trade.NewRateLimiter(clk.Now, func(_ context.Context, d time.Duration) error {
		mu.Lock()
		slept = append(slept, d)
		mu.Unlock()
		clk.Advance(d)
		return nil
	})
	rlTransport := trade.NewRateLimitedTransport(rawTransport, limiter)
	tradeMeta := trade.NewMetadataService(dir, rlTransport, clk.Now)

	cb := &fakeClipboard{captureText: identifiedRareGearSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 250, Y: 250}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, nil, tradeMeta)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if _, err := svc.SyncTradeMetadata(context.Background()); err != nil {
		t.Fatalf("SyncTradeMetadata: %v", err)
	}

	minRes := 38.0
	minPhys := 30.0
	query1 := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minRes},
			{Kind: item.ModExplicit, Text: "Adds 24 to 42 Physical Damage", Min: &minPhys},
		},
	}

	// Step 1: First search hits Trade2 API and caches the result.
	sum1, err := svc.SearchGear(context.Background(), query1)
	if err != nil {
		t.Fatalf("SearchGear #1 failed: %v", err)
	}
	if sum1.Cached || searchCalls != 1 || fetchCalls != 1 {
		t.Fatalf("expected live search #1, got cached=%v search=%d fetch=%d", sum1.Cached, searchCalls, fetchCalls)
	}

	// Step 2: Reordered identical filters 2 minutes later hit the 4-minute in-memory cache with 0 API calls,
	// while still reporting accurate per-query SkippedMods if an unresolved mod was also checked.
	clk.Advance(2 * time.Minute)
	query1Reordered := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "Adds 24 to 42 Physical Damage", Min: &minPhys},
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minRes},
			{Kind: item.ModExplicit, Text: "Unresolved Future Mod", Min: &minRes},
		},
	}
	sum2, err := svc.SearchGear(context.Background(), query1Reordered)
	if err != nil {
		t.Fatalf("SearchGear #2 (cache hit) failed: %v", err)
	}
	if !sum2.Cached || searchCalls != 1 || fetchCalls != 1 {
		t.Fatalf("expected cache hit with 0 new API calls, got cached=%v search=%d fetch=%d", sum2.Cached, searchCalls, fetchCalls)
	}
	if len(sum2.SkippedMods) != 1 || sum2.SkippedMods[0] != "Unresolved Future Mod" {
		t.Fatalf("expected per-query SkippedMods on cache hit, got %v", sum2.SkippedMods)
	}
	if len(sum2.Listings) != 1 || sum2.Listings[0].Age != "7m ago" {
		t.Fatalf("expected cached listing age refreshed to 7m ago, got %+v", sum2.Listings)
	}

	// Step 3: Advance past 4-minute TTL -> cache expires and triggers a fresh Trade2 search.
	clk.Advance(3 * time.Minute)
	sum3, err := svc.SearchGear(context.Background(), query1)
	if err != nil {
		t.Fatalf("SearchGear #3 (after TTL) failed: %v", err)
	}
	if sum3.Cached || searchCalls != 2 || fetchCalls != 2 {
		t.Fatalf("expected fresh search after TTL expiry, got cached=%v search=%d fetch=%d", sum3.Cached, searchCalls, fetchCalls)
	}

	// Step 4: Next distinct uncached search while 2/2 10s window is full proactively paces without 429.
	minResAlt := 35.0
	queryAlt := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minResAlt},
		},
	}
	if _, err := svc.SearchGear(context.Background(), queryAlt); err != nil {
		t.Fatalf("SearchGear #4 (paced) failed: %v", err)
	}
	mu.Lock()
	pacedCount := len(slept)
	mu.Unlock()
	if pacedCount == 0 {
		t.Fatalf("expected proactive pacing sleep from X-Rate-Limit-Ip-State 2:10:0")
	}

	// Step 5: HTTP 429 triggers RateLimitedError with zero blind retries and populates GearCheckPayload cooldown.
	mu.Lock()
	forceStatus = http.StatusTooManyRequests
	callsBefore429 := searchCalls
	mu.Unlock()

	minRes429 := 20.0
	query429 := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minRes429},
		},
	}
	_, err = svc.SearchGear(context.Background(), query429)
	var rlErr *trade.RateLimitedError
	if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 30 {
		t.Fatalf("expected 30s RateLimitedError on 429, got %v", err)
	}

	// 5 seconds later during cooldown: fails fast locally with 25s remaining and 0 outbound calls.
	clk.Advance(5 * time.Second)
	_, err = svc.SearchGear(context.Background(), query429)
	if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 25 {
		t.Fatalf("expected 25s fast-fail RateLimitedError during cooldown, got %v", err)
	}
	if searchCalls != callsBefore429 {
		t.Fatalf("expected zero blind retries on 429, got %d extra calls", searchCalls-callsBefore429)
	}

	// Reopening Gear Check Panel during cooldown carries RateLimitRetrySeconds=25 into UI payload.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey during cooldown: %v", err)
	}
	if gotRetry := desktop.lastGearShow().payload.RateLimitRetrySeconds; gotRetry != 25 {
		t.Fatalf("expected GearCheckPayload.RateLimitRetrySeconds=25, got %d", gotRetry)
	}

	// Step 6: A /fetch HTTP 429 lockout must short-circuit subsequent uncached searches BEFORE
	// firing any wasted POST /search calls, while still allowing cached searches to succeed.
	clk.Advance(26 * time.Second)
	mu.Lock()
	forceStatus = 0
	forceFetch429 = true
	mu.Unlock()

	minResFetch429 := 15.0
	queryFetch429 := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minResFetch429},
		},
	}
	_, err = svc.SearchGear(context.Background(), queryFetch429)
	if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 20 {
		t.Fatalf("expected 20s RateLimitedError on /fetch 429, got %v", err)
	}
	mu.Lock()
	searchCallsAfterFetch429 := searchCalls
	mu.Unlock()

	// Another distinct uncached search during the /fetch lockout must fail fast with 0 POST /search calls.
	minResBlocked := 10.0
	_, err = svc.SearchGear(context.Background(), trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: &minResBlocked},
		},
	})
	if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 20 {
		t.Fatalf("expected fast-fail 20s RateLimitedError during /fetch lockout, got %v", err)
	}
	mu.Lock()
	if searchCalls != searchCallsAfterFetch429 {
		t.Fatalf("expected 0 wasted POST /search calls during /fetch 429 lockout, got %d extra", searchCalls-searchCallsAfterFetch429)
	}
	mu.Unlock()

	// Step 7: After cooldown ends, HTTP 403 surfaces ErrSessionRequired and OpenTradeBrowser recovers.
	clk.Advance(21 * time.Second)
	mu.Lock()
	forceFetch429 = false
	forceStatus = http.StatusForbidden
	mu.Unlock()
	if _, err := svc.SearchGear(context.Background(), query429); !errors.Is(err, trade.ErrSessionRequired) {
		t.Fatalf("expected ErrSessionRequired on 403, got %v", err)
	}
	if err := svc.OpenTradeBrowser(); err != nil {
		t.Fatalf("OpenTradeBrowser failed: %v", err)
	}
	if desktop.tradeBrowserOpenCount() != 1 {
		t.Fatalf("expected OpenTradeBrowser called once, got %d", desktop.tradeBrowserOpenCount())
	}
}

type fakeHotkeyRegistrar struct {
	mu           sync.Mutex
	registered   map[string]func()
	conflictKeys map[string]error
}

func newFakeHotkeyRegistrar() *fakeHotkeyRegistrar {
	return &fakeHotkeyRegistrar{
		registered:   make(map[string]func()),
		conflictKeys: make(map[string]error),
	}
}

func (f *fakeHotkeyRegistrar) Register(accel string, fn func()) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err, blocked := f.conflictKeys[accel]; blocked {
		return err
	}
	if _, exists := f.registered[accel]; exists {
		return errors.New("hotkey already registered")
	}
	f.registered[accel] = fn
	return nil
}

func (f *fakeHotkeyRegistrar) Unregister(accel string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.registered, accel)
	return nil
}

func (f *fakeHotkeyRegistrar) has(accel string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.registered[accel]
	return ok
}

func TestSettingsLiveHotkeyRebindRollbackToleranceCurrencyIntervalAndPersistence(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	clk := newFakeClock()
	var hitCount atomic.Int32
	srv := newMockPoeNinjaServer(t, &hitCount)
	defer srv.Close()

	priceCatalog := catalog.NewService(dir, catalog.NewPoeNinjaClient(srv.Client(), srv.URL), clk.Now)
	cb := &fakeClipboard{captureText: identifiedRareGearSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 250, Y: 250}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})

	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	reg := newFakeHotkeyRegistrar()
	reg.conflictKeys["Alt+D"] = errors.New("already in use by another app")
	svc.SetHotkeyRegistrar(reg, func() {}, func() {}, func() {})
	if err := svc.RegisterHotkeys(); err != nil {
		t.Fatalf("RegisterHotkeys: %v", err)
	}
	if !reg.has("Ctrl+D") || !reg.has("Ctrl+Shift+D") {
		t.Fatalf("expected default Ctrl+D and Ctrl+Shift+D registered")
	}

	// Start periodic catalog sync so we can verify live refresh interval reset.
	syncCtx, cancelSync := context.WithCancel(context.Background())
	defer cancelSync()
	svc.StartCatalogSync(syncCtx, nil)
	// Wait for the initial ticker created on startup.
	select {
	case <-clk.tickCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial catalog sync ticker")
	}

	// Step 1: Reject self-conflicting hotkeys and reserved PoE2 Ctrl+C cleanly.
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+D",
		QuickCheckHotkey:      "ctrl+d",
		League:                "Standard",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err == nil {
		t.Fatalf("expected conflict error when UnifiedHotkey == QuickCheckHotkey")
	}
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+C",
		League:                "Standard",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err == nil {
		t.Fatalf("expected error for reserved PoE2 shortcut Ctrl+C")
	}

	// Step 2: OS registration conflict rolls back cleanly to Ctrl+D without mutating config.json.
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Alt+D",
		QuickCheckHotkey:      "F4",
		League:                "Dawn of the Hunt",
		ModTolerancePercent:   5,
		ModToleranceMode:      "symmetric",
		DisplayCurrency:       "chaos",
		CatalogRefreshMinutes: 15,
	}); err == nil {
		t.Fatalf("expected OS registration conflict error for Alt+D")
	}
	if !reg.has("Ctrl+D") || reg.has("Alt+D") || reg.has("F4") {
		t.Fatalf("expected rollback to Ctrl+D after conflict")
	}
	if svc.Config().UnifiedHotkey != "Ctrl+D" || svc.Config().League != "Standard" {
		t.Fatalf("config must remain unchanged after failed hotkey swap: %+v", svc.Config())
	}

	// Step 3: Valid Settings update live-rebinds hotkeys, switches league/tolerance/currency,
	// resets the running Price Catalog sync ticker, and persists to config.json.
	res, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "ctrl+shift+q",
		QuickCheckHotkey:      "alt+f2",
		League:                "Dawn of the Hunt",
		ModTolerancePercent:   5,
		ModToleranceMode:      "symmetric",
		DisplayCurrency:       "chaos",
		CatalogRefreshMinutes: 15,
	})
	if err != nil {
		t.Fatalf("UpdateSettings failed: %v", err)
	}
	if !res.LeagueChanged {
		t.Fatalf("expected LeagueChanged=true")
	}
	if reg.has("Ctrl+D") || !reg.has("Ctrl+Shift+Q") || !reg.has("Alt+F2") {
		t.Fatalf("expected live hotkey swap to Ctrl+Shift+Q + Alt+F2")
	}

	// Verify StartCatalogSync live-recreated its ticker for the new 15-minute interval.
	select {
	case <-clk.tickCh:
	case <-time.After(time.Second):
		t.Fatal("expected StartCatalogSync to create a new ticker when CatalogRefreshMinutes changed")
	}

	// Verify updated Mod Roll Tolerance defaults (5%, symmetric) immediately reflect in Gear Check Panel.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey after UpdateSettings: %v", err)
	}
	gear := desktop.lastGearShow().payload
	if gear.League != "Dawn of the Hunt" || gear.TolerancePercent != 5 || gear.ToleranceMode != "symmetric" {
		t.Fatalf("expected live Settings defaults on GearCheckPayload, got league=%q tol=%v mode=%q", gear.League, gear.TolerancePercent, gear.ToleranceMode)
	}
	// +36% to Lightning Resistance with symmetric +/-5% -> floor(34.2)=34, ceil(37.8)=38.
	if len(gear.NativeMods) < 2 || gear.NativeMods[1].Min == nil || *gear.NativeMods[1].Min != 34 || gear.NativeMods[1].Max == nil || *gear.NativeMods[1].Max != 38 {
		t.Fatalf("expected symmetric +/-5%% bounds [34,38] on +36%% Lightning Res, got %+v", gear.NativeMods)
	}

	// Verify dedicated Quick Check hotkey shows non-activating tooltip without opening Gear Check Panel.
	_ = svc.CloseGearPanel(false)
	if err := svc.HandleQuickCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleQuickCheckHotkey: %v", err)
	}
	if svc.IsGearPanelOpen() || !svc.IsTooltipVisible() {
		t.Fatalf("expected Quick Check hotkey to show tooltip only (gearOpen=%v tooltip=%v)", svc.IsGearPanelOpen(), svc.IsTooltipVisible())
	}

	// Verify SetHotkeySuspended temporarily unregisters and restores OS shortcuts without changing paused state,
	// and that UpdateSettings while suspended still enforces OS conflict checks and activates shortcuts.
	if err := svc.SetHotkeySuspended(true); err != nil {
		t.Fatalf("SetHotkeySuspended(true): %v", err)
	}
	if reg.has("Ctrl+Shift+Q") || reg.has("Alt+F2") || svc.IsPaused() {
		t.Fatalf("expected hotkeys suspended while IsPaused stays false")
	}
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Alt+D",
		QuickCheckHotkey:      "Alt+F2",
		League:                "Dawn of the Hunt",
		ModTolerancePercent:   5,
		ModToleranceMode:      "symmetric",
		DisplayCurrency:       "chaos",
		CatalogRefreshMinutes: 15,
	}); err == nil {
		t.Fatalf("expected UpdateSettings while suspended to still catch OS conflict for Alt+D")
	}
	// Failed save while suspended must restore the previous valid hotkeys cleanly.
	if !reg.has("Ctrl+Shift+Q") || !reg.has("Alt+F2") {
		t.Fatalf("expected previous valid hotkeys restored after failed save from suspended state")
	}
	// Repeating SetHotkeySuspended(false) when already unsuspended is a safe no-op.
	if err := svc.SetHotkeySuspended(false); err != nil {
		t.Fatalf("SetHotkeySuspended(false) no-op: %v", err)
	}

	// Verify Pause/Resume unregisters & re-registers the NEW rebound hotkeys, and rolls paused
	// back to true if an OS conflict prevents re-registration on resume.
	if err := svc.SetPaused(true); err != nil {
		t.Fatalf("SetPaused(true): %v", err)
	}
	if reg.has("Ctrl+Shift+Q") || reg.has("Alt+F2") {
		t.Fatalf("expected rebound hotkeys unregistered when paused")
	}
	reg.conflictKeys["Ctrl+Shift+Q"] = errors.New("stolen while paused")
	if paused, err := svc.TogglePaused(); err == nil || !paused || !svc.IsPaused() {
		t.Fatalf("expected resume conflict to keep paused=true, got paused=%v err=%v", paused, err)
	}
	delete(reg.conflictKeys, "Ctrl+Shift+Q")
	if paused, err := svc.TogglePaused(); err != nil || paused || !reg.has("Ctrl+Shift+Q") || !reg.has("Alt+F2") {
		t.Fatalf("expected resume after conflict cleared to re-register hotkeys, got paused=%v err=%v", paused, err)
	}

	// Step 4: Simulate app restart and confirm all persisted settings reload accurately from config.json.
	svc2, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, nil)
	if err != nil {
		t.Fatalf("NewService (restart): %v", err)
	}
	defer svc2.Close()
	reloaded := svc2.Config()
	if reloaded.UnifiedHotkey != "Ctrl+Shift+Q" ||
		reloaded.QuickCheckHotkey != "Alt+F2" ||
		reloaded.League != "Dawn of the Hunt" ||
		reloaded.ModTolerancePercent != 5 ||
		reloaded.ModToleranceMode != "symmetric" ||
		reloaded.DisplayCurrency != "chaos" ||
		reloaded.CatalogRefreshMinutes != 15 {
		t.Fatalf("reloaded config mismatch after restart: %+v", reloaded)
	}
}

func TestNormalizeHotkeyValidationRules(t *testing.T) {
	valid := map[string]string{
		"ctrl+d":       "Ctrl+D",
		"ctrl+shift+1": "Ctrl+Shift+1",
		"f4":           "F4",
		"alt+space":    "Alt+Space",
	}
	for raw, want := range valid {
		got, err := overlay.NormalizeHotkey(raw)
		if err != nil || got != want {
			t.Errorf("NormalizeHotkey(%q) = (%q, %v), want (%q, nil)", raw, got, err, want)
		}
	}

	for _, invalid := range []string{
		"",
		"d",
		"Ctrl+",
		"Meta+D",
		"Ctrl+Alt+C",
		"Ctrl+NotAKey",
		"Ctrl+Shift",
	} {
		if got, err := overlay.NormalizeHotkey(invalid); err == nil {
			t.Errorf("NormalizeHotkey(%q) unexpectedly succeeded with %q", invalid, got)
		}
	}
}

type fakeGroundCapturer struct {
	img   image.Image
	calls int
}

func (f *fakeGroundCapturer) CaptureAround(x, y, width, height int) (image.Image, error) {
	f.calls++
	return f.img, nil
}

type fakeGroundRecognizer struct {
	lines  []string
	err    error
	calls  int
	closed bool
}

func (f *fakeGroundRecognizer) Recognize(ctx context.Context, img image.Image) ([]string, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.lines, nil
}

func (f *fakeGroundRecognizer) Close() error {
	f.closed = true
	return nil
}

type staticGroundCatalogProvider struct {
	snap catalog.Snapshot
}

func (p staticGroundCatalogProvider) Fetch(ctx context.Context, league string) (catalog.Snapshot, error) {
	return p.snap, nil
}

func TestGroundCheckHotkeyFlowOCRBadgeIsolationAndLifecycle(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	clk := newFakeClock()
	provider := staticGroundCatalogProvider{
		snap: catalog.Snapshot{
			League:    "Standard",
			Source:    "poe.ninja",
			UpdatedAt: clk.Now(),
			Rates:     catalog.Rates{ExaltedPerDivine: 120, ExaltedPerChaos: 0.4},
			Entries: []catalog.Entry{
				{Name: "Exalted Orb", Category: "Currency", ExaltedValue: 1},
				{Name: "Divine Orb", Category: "Currency", ExaltedValue: 120},
			},
		},
	}
	priceCatalog := catalog.NewService(dir, provider, clk.Now)
	if _, err := priceCatalog.Refresh(context.Background(), "Standard"); err != nil {
		t.Fatalf("Refresh catalog: %v", err)
	}

	cb := &fakeClipboard{captureChg: false}
	desktop := newFakeDesktop(overlay.Point{X: 400, Y: 300}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})
	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	img := image.NewRGBA(image.Rect(0, 0, 64, 32))
	for y := 0; y < 32; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, color.RGBA{R: 10, G: 20, B: 20, A: 255})
		}
	}
	capturer := &fakeGroundCapturer{img: img}
	recognizer := &fakeGroundRecognizer{lines: []string{"3x EXALTED ORB"}}
	svc.SetGroundOCR(ocr.NewEngine(capturer, recognizer))

	reg := newFakeHotkeyRegistrar()
	svc.SetHotkeyRegistrar(reg, func() {}, func() {}, func() {})
	if err := svc.RegisterHotkeys(); err != nil {
		t.Fatalf("RegisterHotkeys: %v", err)
	}
	if !reg.has("Ctrl+Shift+D") {
		t.Fatalf("expected default Ground Check hotkey Ctrl+Shift+D registered")
	}

	// Invariant 1: Unified Hotkey (Ctrl+D) with unchanged clipboard MUST NOT fall back to OCR.
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey empty ground: %v", err)
	}
	if capturer.calls != 0 || recognizer.calls != 0 {
		t.Fatalf("Unified Hotkey must NEVER trigger OCR fallback (capture=%d ocr=%d)", capturer.calls, recognizer.calls)
	}

	// Step 2: Dedicated Ground Check hotkey prices stack + unit and sets SourceBadge="OCR".
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey match: %v", err)
	}
	tip := desktop.lastShow().payload
	if tip.SourceBadge != "OCR" || tip.Title != "Exalted Orb" || tip.PricePrimary != "3 ex" || tip.Subtitle != "Currency · Stack x3" {
		t.Fatalf("unexpected Ground Check tooltip payload: %+v", tip)
	}
	if tip.PriceSecondary != "Unit: 1 ex · ≈ 7.5 chaos" {
		t.Fatalf("expected stack unit breakdown, got %q", tip.PriceSecondary)
	}

	// Step 3: Unrecognized ground text shows concise non-blocking notice with OCR badge.
	recognizer.lines = []string{"MAP BOSS SLAIN"}
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey miss: %v", err)
	}
	missTip := desktop.lastShow().payload
	if missTip.SourceBadge != "OCR" || missTip.Subtitle != "No currency label detected" || missTip.PricePrimary != "" {
		t.Fatalf("unexpected miss tooltip payload: %+v", missTip)
	}

	// Step 4: Missing OCR language pack, timeout, canceled context, stale price, paused, and empty catalog.
	recognizer.err = errors.New("windows ocr: Windows.Media.Ocr engine unavailable (install English language pack)")
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey ocr error: %v", err)
	}
	errTip := desktop.lastShow().payload
	if errTip.SourceBadge != "OCR" || errTip.Note != "Windows OCR unavailable — install English language pack" {
		t.Fatalf("unexpected OCR error tooltip payload: %+v", errTip)
	}

	recognizer.err = context.DeadlineExceeded
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey timeout: %v", err)
	}
	if timeoutTip := desktop.lastShow().payload; timeoutTip.SourceBadge != "OCR" || timeoutTip.Note != "Ground Check timed out — try again" {
		t.Fatalf("unexpected timeout tooltip payload: %+v", timeoutTip)
	}

	showsBeforeCancel := desktop.showCount()
	recognizer.err = context.Canceled
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey canceled: %v", err)
	}
	if desktop.showCount() != showsBeforeCancel {
		t.Fatalf("canceled Ground Check must not flash an error tooltip")
	}

	// Advance clock past staleness threshold -> matched Ground Check carries StaleNotice + OCR badge.
	recognizer.err = nil
	recognizer.lines = []string{"DIVINE ORB"}
	clk.Advance(3 * time.Hour)
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey stale: %v", err)
	}
	if staleTip := desktop.lastShow().payload; staleTip.SourceBadge != "OCR" || staleTip.StaleNotice == "" {
		t.Fatalf("expected stale Ground Check tooltip with OCR badge + StaleNotice, got %+v", staleTip)
	}

	// Paused service ignores Ground Check hotkey without capturing or showing tooltip.
	if err := svc.SetPaused(true); err != nil {
		t.Fatalf("SetPaused(true): %v", err)
	}
	callsBeforePaused := capturer.calls
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey paused: %v", err)
	}
	if capturer.calls != callsBeforePaused {
		t.Fatalf("paused Ground Check must not capture")
	}
	if err := svc.SetPaused(false); err != nil {
		t.Fatalf("SetPaused(false): %v", err)
	}

	// Empty catalog short-circuits before capturing/spawning OCR worker.
	emptyCatalog := catalog.NewService(t.TempDir(), provider, clk.Now)
	emptySvc, err := overlay.NewService(store, cb, desktop, clk, emptyCatalog, nil)
	if err != nil {
		t.Fatalf("NewService empty catalog: %v", err)
	}
	emptyCap := &fakeGroundCapturer{img: img}
	emptyRec := &fakeGroundRecognizer{lines: []string{"DIVINE ORB"}}
	emptySvc.SetGroundOCR(ocr.NewEngine(emptyCap, emptyRec))
	if err := emptySvc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey empty catalog: %v", err)
	}
	if emptyCap.calls != 0 || emptyRec.calls != 0 {
		t.Fatalf("empty catalog must not invoke capture/OCR (cap=%d rec=%d)", emptyCap.calls, emptyRec.calls)
	}
	if emptyTip := desktop.lastShow().payload; emptyTip.SourceBadge != "OCR" || emptyTip.Subtitle != "Price Catalog empty" {
		t.Fatalf("unexpected empty catalog Ground Check tooltip: %+v", emptyTip)
	}
	emptySvc.Close()

	// Step 5: Startup conflict on Ctrl+Shift+D keeps Ctrl+D active; UpdateSettings rolls back on
	// 3rd-hotkey OS conflict and preserves suspended state on rejected omitted-GroundCheck conflict.
	startupReg := newFakeHotkeyRegistrar()
	startupReg.conflictKeys["Ctrl+Shift+D"] = errors.New("held by another app")
	startupSvc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
	if err != nil {
		t.Fatalf("NewService startup conflict: %v", err)
	}
	startupSvc.SetHotkeyRegistrar(startupReg, func() {}, func() {}, func() {})
	if err := startupSvc.RegisterHotkeys(); err == nil {
		t.Fatalf("expected RegisterHotkeys error when Ctrl+Shift+D conflicts")
	}
	if !startupReg.has("Ctrl+D") || startupReg.has("Ctrl+Shift+D") {
		t.Fatalf("expected Ctrl+D to remain active when optional Ctrl+Shift+D fails at startup")
	}
	// Pause -> Resume with optional Ctrl+Shift+D still conflicted must resume Active with Ctrl+D working.
	if err := startupSvc.SetPaused(true); err != nil {
		t.Fatalf("startupSvc.SetPaused(true): %v", err)
	}
	if err := startupSvc.SetPaused(false); err == nil {
		t.Fatalf("expected partial-conflict error on resume when Ctrl+Shift+D is held")
	}
	if startupSvc.IsPaused() || !startupReg.has("Ctrl+D") || startupReg.has("Ctrl+Shift+D") {
		t.Fatalf("expected resume to stay Active with Ctrl+D registered despite Ctrl+Shift+D conflict (paused=%v)", startupSvc.IsPaused())
	}
	startupSvc.Close()

	// OS registration conflict on 3rd hotkey rolls back Unified + QuickCheck cleanly.
	reg.conflictKeys["Alt+G"] = errors.New("occupied")
	badGround := "Alt+G"
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+Q",
		QuickCheckHotkey:      "F4",
		GroundCheckHotkey:     &badGround,
		League:                "Standard",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err == nil {
		t.Fatalf("expected OS conflict error on 3rd hotkey Alt+G")
	}
	if !reg.has("Ctrl+D") || !reg.has("Ctrl+Shift+D") || reg.has("Ctrl+Q") || reg.has("F4") {
		t.Fatalf("expected full rollback to Ctrl+D + Ctrl+Shift+D after 3rd hotkey conflict")
	}

	// Omitting GroundCheckHotkey while suspended and colliding with saved Ctrl+Shift+D must keep
	// hotkeysSuspended=true so SetHotkeySuspended(false) restores all shortcuts cleanly.
	if err := svc.SetHotkeySuspended(true); err != nil {
		t.Fatalf("SetHotkeySuspended(true): %v", err)
	}
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+Shift+D",
		League:                "Standard",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err == nil {
		t.Fatalf("expected conflict error when UnifiedHotkey collides with preserved GroundCheckHotkey")
	}
	if err := svc.SetHotkeySuspended(false); err != nil {
		t.Fatalf("SetHotkeySuspended(false) after rejected save: %v", err)
	}
	if !reg.has("Ctrl+D") || !reg.has("Ctrl+Shift+D") {
		t.Fatalf("expected hotkeys restored by SetHotkeySuspended(false) after rejected omitted-ground conflict")
	}

	// Clearing GroundCheckHotkey unregisters Ctrl+Shift+D and persists empty.
	clearedGround := ""
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+D",
		GroundCheckHotkey:     &clearedGround,
		League:                "Standard",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err != nil {
		t.Fatalf("UpdateSettings clear GroundCheckHotkey: %v", err)
	}
	if reg.has("Ctrl+Shift+D") || svc.Config().GroundCheckHotkey != "" {
		t.Fatalf("expected cleared GroundCheckHotkey unregistered and persisted empty")
	}

	// Step 6: Closing Service shuts down the attached lazy OCR recognizer cleanly.
	svc.Close()
	if !recognizer.closed {
		t.Fatalf("expected Service.Close() to close attached ground OCR recognizer")
	}
}

type leagueSwitchingProvider struct {
	mu      sync.Mutex
	byKey   map[string]catalog.Snapshot
	blockCh chan struct{}
	started chan string
}

func (p *leagueSwitchingProvider) Fetch(ctx context.Context, league string) (catalog.Snapshot, error) {
	if p.started != nil {
		select {
		case p.started <- league:
		default:
		}
	}
	if p.blockCh != nil {
		select {
		case <-p.blockCh:
		case <-ctx.Done():
			return catalog.Snapshot{}, ctx.Err()
		}
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if snap, ok := p.byKey[league]; ok {
		return snap, nil
	}
	return catalog.Snapshot{}, errors.New("offline")
}

func TestCatalogSyncHook_TriggersOnRefreshLeagueSwitchStartupCoalescesAndCancelsOnClose(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}

	clk := newFakeClock()
	stdSnap := catalog.Snapshot{
		League: "Standard",
		Source: "poe.ninja",
		Rates:  catalog.Rates{ExaltedPerDivine: 120},
		Entries: []catalog.Entry{
			{Name: "Divine Orb", Category: "Currency", ExaltedValue: 120},
		},
	}
	dawnSnap := catalog.Snapshot{
		League: "Dawn of the Hunt",
		Source: "poe.ninja",
		Rates:  catalog.Rates{ExaltedPerDivine: 150},
		Entries: []catalog.Entry{
			{Name: "Divine Orb", Category: "Currency", ExaltedValue: 150},
		},
	}
	provider := &leagueSwitchingProvider{
		byKey: map[string]catalog.Snapshot{
			"Standard":         stdSnap,
			"Dawn of the Hunt": dawnSnap,
		},
	}
	priceCatalog := catalog.NewService(dir, provider, clk.Now)
	// Pre-populate Dawn of the Hunt on disk so switching leagues loads cached entries immediately.
	if _, err := priceCatalog.Refresh(context.Background(), "Dawn of the Hunt"); err != nil {
		t.Fatalf("seed Dawn cache: %v", err)
	}
	if _, err := priceCatalog.Refresh(context.Background(), "Standard"); err != nil {
		t.Fatalf("seed Standard cache: %v", err)
	}

	cb := &fakeClipboard{}
	desktop := newFakeDesktop(overlay.Point{X: 200, Y: 200}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})
	svc, err := overlay.NewService(store, cb, desktop, clk, priceCatalog, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}

	// Step 1: Startup with fresh cached catalog fires the sync hook cleanly via StartCatalogSync.
	hookCh := make(chan catalog.Snapshot, 8)
	svc.SetCatalogSyncHook(func(ctx context.Context, snap catalog.Snapshot) {
		hookCh <- snap
	})
	syncCtx, cancelSync := context.WithCancel(context.Background())
	defer cancelSync()
	svc.StartCatalogSync(syncCtx, nil)

	select {
	case got := <-hookCh:
		if got.League != "Standard" || len(got.Entries) != 1 {
			t.Fatalf("expected fresh-cache startup hook for Standard, got %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for fresh-cache startup catalog sync hook")
	}

	// Step 2: Switching leagues via UpdateSettings notifies hook immediately from cached new league.
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+D",
		League:                "Dawn of the Hunt",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err != nil {
		t.Fatalf("UpdateSettings switch league: %v", err)
	}
	select {
	case got := <-hookCh:
		if got.League != "Dawn of the Hunt" {
			t.Fatalf("expected league-switch hook for Dawn of the Hunt, got %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for league-switch catalog sync hook")
	}

	// Step 3: Verify coalescing — while hook #1 blocks on releaseHook, two rapid RefreshCatalog
	// calls with updated rates coalesce so only the latest snapshot runs once after releaseHook closes.
	hook1Started := make(chan struct{}, 1)
	releaseHook1 := make(chan struct{})
	coalescedCh := make(chan catalog.Snapshot, 4)
	var hookCalls atomic.Int32
	svc.SetCatalogSyncHook(func(ctx context.Context, snap catalog.Snapshot) {
		n := hookCalls.Add(1)
		if n == 1 {
			hook1Started <- struct{}{}
			select {
			case <-releaseHook1:
			case <-ctx.Done():
			}
			return
		}
		coalescedCh <- snap
	})

	start := time.Now()
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog #1: %v", err)
	}
	if time.Since(start) > time.Second {
		t.Fatalf("RefreshCatalog blocked on slow catalog sync hook (%v)", time.Since(start))
	}
	select {
	case <-hook1Started:
	case <-time.After(2 * time.Second):
		t.Fatalf("slow hook #1 did not start")
	}

	// Queue two updates while hook #1 is busy: 160 ex then 175 ex -> only latest (175 ex) should run once.
	provider.mu.Lock()
	dawnSnap.Rates.ExaltedPerDivine = 160
	provider.byKey["Dawn of the Hunt"] = dawnSnap
	provider.mu.Unlock()
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog #2: %v", err)
	}
	provider.mu.Lock()
	dawnSnap.Rates.ExaltedPerDivine = 175
	provider.byKey["Dawn of the Hunt"] = dawnSnap
	provider.mu.Unlock()
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog #3: %v", err)
	}

	close(releaseHook1)
	select {
	case got := <-coalescedCh:
		if got.Rates.ExaltedPerDivine != 175 {
			t.Fatalf("expected coalesced hook to receive latest rate 175, got %v", got.Rates.ExaltedPerDivine)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for coalesced hook")
	}
	if hookCalls.Load() != 2 {
		t.Fatalf("expected exactly 2 hook invocations (initial + 1 coalesced), got %d", hookCalls.Load())
	}

	// Step 4: Stale in-flight refresh for old league must NOT invoke hook after switching to uncached league.
	staleCh := make(chan catalog.Snapshot, 2)
	svc.SetCatalogSyncHook(func(ctx context.Context, snap catalog.Snapshot) {
		staleCh <- snap
	})
	provider.mu.Lock()
	provider.blockCh = make(chan struct{})
	provider.started = make(chan string, 2)
	provider.mu.Unlock()

	refreshDone := make(chan error, 1)
	go func() {
		_, err := svc.RefreshCatalog(context.Background())
		refreshDone <- err
	}()
	select {
	case lg := <-provider.started:
		if lg != "Dawn of the Hunt" {
			t.Fatalf("expected in-flight refresh for Dawn of the Hunt, got %q", lg)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("in-flight refresh did not start")
	}

	// Switch to uncached "Hardcore" while Dawn refresh is still blocked, then unblock Dawn refresh.
	if _, err := svc.UpdateSettings(overlay.SettingsUpdate{
		UnifiedHotkey:         "Ctrl+D",
		League:                "Hardcore",
		ModTolerancePercent:   10,
		ModToleranceMode:      "min",
		DisplayCurrency:       "auto",
		CatalogRefreshMinutes: 20,
	}); err != nil {
		t.Fatalf("UpdateSettings to Hardcore: %v", err)
	}
	close(provider.blockCh)
	if err := <-refreshDone; err != nil {
		t.Fatalf("in-flight Dawn refresh failed: %v", err)
	}
	select {
	case leaked := <-staleCh:
		t.Fatalf("stale-league refresh leaked into catalog sync hook: %+v", leaked)
	case <-time.After(100 * time.Millisecond):
	}

	// Step 5: Slow hook cancels cleanly on Service.Close().
	provider.mu.Lock()
	provider.blockCh = nil
	provider.started = nil
	provider.byKey["Hardcore"] = catalog.Snapshot{
		League:  "Hardcore",
		Source:  "poe.ninja",
		Rates:   catalog.Rates{ExaltedPerDivine: 100},
		Entries: []catalog.Entry{{Name: "Divine Orb", Category: "Currency", ExaltedValue: 100}},
	}
	provider.mu.Unlock()

	hookEntered := make(chan struct{}, 1)
	hookCanceled := make(chan struct{}, 1)
	svc.SetCatalogSyncHook(func(ctx context.Context, snap catalog.Snapshot) {
		hookEntered <- struct{}{}
		<-ctx.Done()
		hookCanceled <- struct{}{}
	})
	if _, err := svc.RefreshCatalog(context.Background()); err != nil {
		t.Fatalf("RefreshCatalog Hardcore: %v", err)
	}
	select {
	case <-hookEntered:
	case <-time.After(2 * time.Second):
		t.Fatalf("slow Hardcore hook did not start")
	}
	svc.Close()
	select {
	case <-hookCanceled:
	case <-time.After(2 * time.Second):
		t.Fatalf("expected Service.Close() to cancel slow catalog sync hook")
	}

	// Step 6: Offline stale-cache startup fallback still triggers hook with cached RAM snapshot.
	offlineDir := t.TempDir()
	offlineStore, err := config.NewStore(offlineDir)
	if err != nil {
		t.Fatalf("NewStore offline: %v", err)
	}
	offlineClk := newFakeClock()
	seedCat := catalog.NewService(offlineDir, staticGroundCatalogProvider{snap: stdSnap}, offlineClk.Now)
	if _, err := seedCat.Refresh(context.Background(), "Standard"); err != nil {
		t.Fatalf("seed offline cache: %v", err)
	}
	// Advance clock past refresh interval so StartCatalogSync attempts a startup refresh and fails offline.
	offlineClk.Advance(2 * time.Hour)
	failingProvider := &leagueSwitchingProvider{byKey: map[string]catalog.Snapshot{}}
	offlineCat := catalog.NewService(offlineDir, failingProvider, offlineClk.Now)
	offlineSvc, err := overlay.NewService(offlineStore, cb, desktop, offlineClk, offlineCat, nil)
	if err != nil {
		t.Fatalf("NewService offline: %v", err)
	}
	defer offlineSvc.Close()

	offlineHookCh := make(chan catalog.Snapshot, 2)
	offlineSvc.SetCatalogSyncHook(func(ctx context.Context, snap catalog.Snapshot) {
		offlineHookCh <- snap
	})
	offSyncCtx, offCancel := context.WithCancel(context.Background())
	defer offCancel()
	offlineSvc.StartCatalogSync(offSyncCtx, nil)
	select {
	case got := <-offlineHookCh:
		if got.League != "Standard" || len(got.Entries) != 1 {
			t.Fatalf("unexpected offline fallback startup hook snapshot: %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("expected offline stale-cache startup fallback to trigger catalog sync hook")
	}
}

func TestGearCheckSlotAwareLocalAugmentAndDesecratedStats(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	tr := &fakeTradeTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			headers := map[string]string{"content-type": "application/json"}
			switch req.Path {
			case trade.PathLeagues:
				return trade.Response{StatusCode: http.StatusOK, Headers: headers, Body: []byte(`{"result":[{"id":"Standard","text":"Standard","realm":"poe2"}]}`)}, nil
			case trade.PathItems:
				return trade.Response{StatusCode: http.StatusOK, Headers: headers, Body: []byte(`{"result":[{"label":"Armour","entries":[{"type":"Assassin Garb","text":"Assassin Garb"}]}]}`)}, nil
			case trade.PathStats:
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers:    headers,
					Body: []byte(`{
						"result": [
							{
								"label": "Explicit",
								"entries": [
									{"id": "explicit.stat_ev_pct_global", "text": "#% increased Evasion Rating", "type": "explicit"},
									{"id": "explicit.stat_ev_pct_local", "text": "#% increased Evasion Rating (Local)", "type": "explicit"},
									{"id": "explicit.stat_ar_global", "text": "# to Armour", "type": "explicit"},
									{"id": "explicit.stat_ar_local", "text": "# to Armour (Local)", "type": "explicit"}
								]
							},
							{
								"label": "Desecrated",
								"entries": [
									{"id": "desecrated.stat_ar_local", "text": "# to Armour (Local)", "type": "desecrated"},
									{"id": "desecrated.stat_ar_global", "text": "# to Armour", "type": "desecrated"}
								]
							},
							{
								"label": "Augment",
								"entries": [
									{"id": "rune.stat_ev_local", "text": "# to Evasion Rating (Local)", "type": "augment"}
								]
							}
						]
					}`),
				}, nil
			default:
				return trade.Response{StatusCode: http.StatusNotFound}, nil
			}
		},
	}

	tradeMeta := trade.NewMetadataService(dir, tr, nil)
	if _, err := tradeMeta.Sync(context.Background()); err != nil {
		t.Fatalf("tradeMeta.Sync failed: %v", err)
	}

	armourSnapshot := `Item Class: Body Armours
Rarity: Rare
Dusk Shroud
Assassin Garb
--------
Evasion Rating: 850 (augmented)
--------
Item Level: 82
--------
{ Rune Modifier }
+40 to Evasion Rating (rune)
--------
{ Prefix Modifier "Phantom" (Tier: 1) }
92(80-100)% increased Evasion Rating
{ Desecrated Prefix Modifier "Blighted" (Tier: 2) }
+110(90-120) to Armour (desecrated)`

	cb := &fakeClipboard{captureText: armourSnapshot, captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Left: 0, Top: 0, Right: 1920, Bottom: 1080})
	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), nil, tradeMeta)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey armour failed: %v", err)
	}

	gp := desktop.lastGearShow().payload
	if len(gp.NativeMods) != 2 {
		t.Fatalf("expected 2 native mods, got %+v", gp.NativeMods)
	}
	if gp.NativeMods[0].StatID != "explicit.stat_ev_pct_local" {
		t.Fatalf("expected local evasion stat ID on Body Armour, got %q", gp.NativeMods[0].StatID)
	}
	if gp.NativeMods[1].Kind != item.ModDesecrated || gp.NativeMods[1].StatID != "desecrated.stat_ar_local" || !gp.NativeMods[1].Checked {
		t.Fatalf("expected desecrated local armour mod pre-selected, got %+v", gp.NativeMods[1])
	}
	if len(gp.SocketedMods) != 1 || gp.SocketedMods[0].StatID != "rune.stat_ev_local" || gp.SocketedMods[0].Checked {
		t.Fatalf("expected augment local rune stat ID unchecked, got %+v", gp.SocketedMods)
	}

	// Same flat Armour modifier on a Ring must resolve to the global stat ID (not Local).
	cb.captureText = `Item Class: Rings
Rarity: Rare
Storm Coil
Sapphire Ring
--------
Item Level: 80
--------
{ Prefix Modifier "Armoured" (Tier: 2) }
+110(90-120) to Armour`
	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey ring failed: %v", err)
	}
	ringPayload := desktop.lastGearShow().payload
	if len(ringPayload.NativeMods) != 1 || ringPayload.NativeMods[0].StatID != "explicit.stat_ar_global" {
		t.Fatalf("expected global armour stat ID on Ring, got %+v", ringPayload.NativeMods)
	}
}

func TestQuickCheckNormalTabletAndNewPoE2StandardizedCategories(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	cfg, _ := store.Load()
	cfg.League = "Conquerors of Wraeclast"
	if err := store.Save(cfg); err != nil {
		t.Fatalf("store.Save failed: %v", err)
	}

	snap := catalog.Snapshot{
		League: "Conquerors of Wraeclast",
		Source: "poe.ninja",
		Rates:  catalog.Rates{ExaltedPerDivine: 100, ExaltedPerChaos: 2},
		Entries: []catalog.Entry{
			{Name: "Breach Tablet", BaseType: "Breach Tablet", Category: "PrecursorTablets", ExaltedValue: 8},
			{Name: "Uruk's Smelting", Category: "LineageSupportGems", ExaltedValue: 25},
			{Name: "Bat Idol", Category: "Idols", ExaltedValue: 12},
			{Name: "Ancient Concentrated Liquid Isolation", Category: "Delirium", ExaltedValue: 50},
			{Name: "Blazing Flux", Category: "Expedition", ExaltedValue: 10},
			{Name: "Ancient Collarbone", Category: "Abyss", ExaltedValue: 40},
			{Name: "Adaptive Alloy", Category: "Verisium", ExaltedValue: 15},
			{Name: "Bloodvial of Eldra", Category: "Forgemarks", ExaltedValue: 30},
		},
	}

	cat := catalog.NewService(dir, staticGroundCatalogProvider{snap: snap}, nil)
	if _, err := cat.Refresh(context.Background(), "Conquerors of Wraeclast"); err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}

	cb := &fakeClipboard{captureChg: true}
	desktop := newFakeDesktop(overlay.Point{X: 300, Y: 300}, overlay.Rect{Right: 1920, Bottom: 1080})
	svc, err := overlay.NewService(store, cb, desktop, newFakeClock(), cat, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Close()

	// Step 1: Normal Precursor Tablet (both new and legacy names) + all 7 new standardized categories route to Quick Check.
	quickCases := []struct {
		name      string
		clipboard string
		wantPrice string
	}{
		{"normal breach tablet", "Item Class: Tablet\nRarity: Normal\nBreach Tablet\n", "8 ex"},
		{"normal legacy precursor tablet", "Item Class: Precursor Tablets\nRarity: Normal\nBreach Precursor Tablet\n", "8 ex"},
		{"lineage support gem", "Item Class: Support Gems\nRarity: Gem\nUruk's Smelting\n--------\nLineage, Physical\n", "25 ex"},
		{"normal idol", "Item Class: Augment\nRarity: Normal\nBat Idol\n", "12 ex"},
		{"delirium liquid", "Item Class: Stackable Currency\nRarity: Currency\nAncient Concentrated Liquid Isolation\n", "50 ex"},
		{"expedition flux", "Item Class: Stackable Currency\nRarity: Currency\nBlazing Flux\n", "10 ex"},
		{"abyss bone", "Item Class: Stackable Currency\nRarity: Currency\nAncient Collarbone\n", "40 ex"},
		{"verisium alloy", "Item Class: Stackable Currency\nRarity: Currency\nAdaptive Alloy\n", "15 ex"},
		{"forgemark bloodvial", "Item Class: Stackable Currency\nRarity: Currency\nBloodvial of Eldra\n", "30 ex"},
	}

	for _, tc := range quickCases {
		t.Run(tc.name, func(t *testing.T) {
			cb.captureText = tc.clipboard
			prevGearShows := desktop.gearShowCount()
			if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
				t.Fatalf("HandleUnifiedHotkey failed: %v", err)
			}
			if desktop.gearShowCount() != prevGearShows {
				t.Fatalf("expected Quick Check Tooltip, but Gear Check Panel opened")
			}
			got := desktop.lastShow().payload
			if got.PricePrimary != tc.wantPrice {
				t.Fatalf("PricePrimary = %q (note=%q), want %q", got.PricePrimary, got.Note, tc.wantPrice)
			}
		})
	}

	// Step 2: Magic and Rare Precursor Tablets must still route to Gear Check Panel.
	for _, rarity := range []string{"Magic", "Rare"} {
		cb.captureText = "Item Class: Tablet\nRarity: " + rarity + "\nBountiful Breach Tablet\nBreach Tablet\n--------\nItem Level: 80\n--------\n10% increased Quantity of Items found in your Maps\n"
		prevGear := desktop.gearShowCount()
		if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
			t.Fatalf("HandleUnifiedHotkey %s tablet failed: %v", rarity, err)
		}
		if desktop.gearShowCount() != prevGear+1 {
			t.Fatalf("expected %s tablet to open Gear Check Panel", rarity)
		}
		if desktop.lastGearShow().payload.GearGroup != string(item.GearGroupPrecursorTablet) {
			t.Fatalf("expected GearGroup Precursor Tablet, got %q", desktop.lastGearShow().payload.GearGroup)
		}
	}
}

type fakePositionedRecognizer struct {
	lines []ocr.RecognizedLine
}

func (f *fakePositionedRecognizer) Recognize(_ context.Context, _ image.Image) ([]string, error) {
	out := make([]string, 0, len(f.lines))
	for _, l := range f.lines {
		out = append(out, l.Text)
	}
	return out, nil
}

func (f *fakePositionedRecognizer) RecognizePositioned(_ context.Context, _ image.Image) ([]ocr.RecognizedLine, error) {
	return f.lines, nil
}

func (f *fakePositionedRecognizer) Close() error { return nil }

type recordingGroundCapturer struct {
	img        image.Image
	lastWidth  int
	lastHeight int
}

func (c *recordingGroundCapturer) CaptureAround(_, _, width, height int) (image.Image, error) {
	c.lastWidth, c.lastHeight = width, height
	return c.img, nil
}

func TestGroundCheckDPIScaleCenterPriorityLineageGemAndMissDiagnostic(t *testing.T) {
	dir := t.TempDir()
	store, err := config.NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if cfg := store.Path(); cfg == "" {
		t.Fatal("expected config path")
	}
	loadedCfg, err := store.Load()
	if err != nil {
		t.Fatalf("Load default config failed: %v", err)
	}
	if loadedCfg.CatalogRefreshMinutes != 60 {
		t.Fatalf("expected default CatalogRefreshMinutes=60, got %d", loadedCfg.CatalogRefreshMinutes)
	}

	snap := catalog.Snapshot{
		League: "Standard",
		Source: "poe.ninja",
		Rates:  catalog.Rates{ExaltedPerDivine: 100, ExaltedPerChaos: 2},
		Entries: []catalog.Entry{
			{Name: "Orb of Transmutation", Category: "Currency", ExaltedValue: 0.05},
			{Name: "Uruk's Smelting", Category: "LineageSupportGems", ExaltedValue: 25},
			{Name: "Breach Tablet", BaseType: "Breach Tablet", Category: "PrecursorTablets", ExaltedValue: 8},
		},
	}
	cat := catalog.NewService(dir, staticGroundCatalogProvider{snap: snap}, nil)
	if _, err := cat.Refresh(context.Background(), "Standard"); err != nil {
		t.Fatalf("Refresh failed: %v", err)
	}

	crop := image.NewRGBA(image.Rect(0, 0, 560, 140))
	for y := 0; y < 140; y++ {
		for x := 0; x < 560; x++ {
			crop.Set(x, y, color.RGBA{R: 20, G: 20, B: 20, A: 255})
		}
	}
	capturer := &recordingGroundCapturer{img: crop}
	rec := &fakePositionedRecognizer{
		lines: []ocr.RecognizedLine{
			{Text: "ORB OF TRANSMUTATION", X: 300, Y: 10, Width: 400, Height: 28, HasBox: true},
			{Text: "I URUK'S SMELTING I", X: 360, Y: 126, Width: 400, Height: 28, HasBox: true},
		},
	}

	desktop := newFakeDesktop(overlay.Point{X: 1200, Y: 700}, overlay.Rect{Right: 2560, Bottom: 1440})
	desktop.dpiScale = 1.5
	svc, err := overlay.NewService(store, &fakeClipboard{}, desktop, newFakeClock(), cat, nil)
	if err != nil {
		t.Fatalf("NewService failed: %v", err)
	}
	defer svc.Close()
	svc.SetGroundOCR(ocr.NewEngine(capturer, rec))

	// Step 1: Center-most Lineage Support Gem wins over distant currency, using 1.5x DPI-scaled 840x210 capture.
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey hit failed: %v", err)
	}
	if capturer.lastWidth != 840 || capturer.lastHeight != 210 {
		t.Fatalf("expected 1.5x DPI capture 840x210, got %dx%d", capturer.lastWidth, capturer.lastHeight)
	}
	tip := desktop.lastShow().payload
	if tip.SourceBadge != "OCR" || tip.Title != "Uruk's Smelting" || tip.PricePrimary != "25 ex" {
		t.Fatalf("expected OCR match for Uruk's Smelting (25 ex), got %+v", tip)
	}

	// Step 2: Miss on excluded Precursor Tablet surfaces concise raw OCR text diagnostic.
	rec.lines = []ocr.RecognizedLine{{Text: "BREACH TABLET", X: 400, Y: 126, Width: 300, Height: 28, HasBox: true}}
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey tablet miss failed: %v", err)
	}
	missText := desktop.lastShow().payload
	if missText.SourceBadge != "OCR" || missText.Note != `OCR read: "BREACH TABLET" — not in eligible catalog` {
		t.Fatalf("expected diagnostic miss note for BREACH TABLET, got %+v", missText)
	}

	// Step 3: Miss with zero detected text reports "No text detected near cursor".
	rec.lines = nil
	if err := svc.HandleGroundCheckHotkey(context.Background()); err != nil {
		t.Fatalf("HandleGroundCheckHotkey empty miss failed: %v", err)
	}
	missEmpty := desktop.lastShow().payload
	if missEmpty.Note != "No text detected near cursor" {
		t.Fatalf("expected empty diagnostic note, got %+v", missEmpty)
	}
}
