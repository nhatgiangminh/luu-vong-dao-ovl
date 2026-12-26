package overlay

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/ocr"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/trade"
)

const (
	defaultCursorOffsetX = 18
	defaultCursorOffsetY = 18
	cursorPollInterval   = 100 * time.Millisecond
	minStaleThreshold    = 1 * time.Hour
)

// Point represents a screen coordinate in physical pixels.
type Point struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// Size represents a window dimension in pixels.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Rect represents a monitor work area in screen coordinates.
type Rect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Right  int `json:"right"`
	Bottom int `json:"bottom"`
}

// TooltipPayload is emitted to the Quick Check Tooltip UI.
type TooltipPayload struct {
	Title          string    `json:"title"`
	Subtitle       string    `json:"subtitle"`
	SourceBadge    string    `json:"sourceBadge,omitempty"`
	PricePrimary   string    `json:"pricePrimary,omitempty"`
	PriceSecondary string    `json:"priceSecondary,omitempty"`
	Currency       string    `json:"currency,omitempty"`
	StaleNotice    string    `json:"staleNotice,omitempty"`
	Note           string    `json:"note,omitempty"`
	Snapshot       string    `json:"snapshot"`
	CapturedAt     time.Time `json:"capturedAt"`
}

// GearModFilter pairs a parsed PoE2 modifier with its initial Mod Roll Tolerance bounds
// and optional resolved Official Trade2 stat ID from cached static metadata.
type GearModFilter struct {
	ID        string         `json:"id"`
	StatID    string         `json:"statId,omitempty"`
	Kind      item.ModKind   `json:"kind"`
	Affix     item.AffixType `json:"affix,omitempty"`
	AffixName string         `json:"affixName,omitempty"`
	Tier      int            `json:"tier,omitempty"`
	IsHybrid  bool           `json:"isHybrid,omitempty"`
	Text      string         `json:"text"`
	Value     *float64       `json:"value,omitempty"`
	IsFloat   bool           `json:"isFloat,omitempty"`
	Min          *float64       `json:"min,omitempty"`
	Max          *float64       `json:"max,omitempty"`
	Checked      bool           `json:"checked"`
	SmartDefault bool           `json:"smartDefault,omitempty"`
}

// GearCheckPayload is emitted to the interactive Gear Check Panel when identified Rare/Magic gear is captured.
type GearCheckPayload struct {
	League                 string               `json:"league"`
	Title                  string               `json:"title"`
	BaseType               string               `json:"baseType"`
	Rarity                 string               `json:"rarity"`
	ItemClass              string               `json:"itemClass"`
	GearGroup              string               `json:"gearGroup"`
	ItemLevel              int                  `json:"itemLevel"`
	Sockets                int                  `json:"sockets"`
	Quality                int                  `json:"quality"`
	Corrupted              bool                 `json:"corrupted"`
	DefaultCorruptedFilter string               `json:"defaultCorruptedFilter"`
	NormalizedStats        item.NormalizedStats `json:"normalizedStats"`
	NativeMods             []GearModFilter      `json:"nativeMods"`
	SocketedMods           []GearModFilter      `json:"socketedMods"`
	TolerancePercent       float64              `json:"tolerancePercent"`
	ToleranceMode          string               `json:"toleranceMode"`
	RateLimitRetrySeconds  int                  `json:"rateLimitRetrySeconds,omitempty"`
	CapturedAt             time.Time            `json:"capturedAt"`
}

// TradeMetadataStatus summarizes synced Official Trade2 static metadata and Trade Session health.
type TradeMetadataStatus struct {
	Leagues         []trade.League `json:"leagues"`
	StatsCount      int            `json:"statsCount"`
	ItemsCount      int            `json:"itemsCount"`
	UpdatedAt       time.Time      `json:"updatedAt,omitempty"`
	SessionRequired bool           `json:"sessionRequired"`
}

// Clipboard abstracts OS clipboard reading, writing, and simulated item copy.
type Clipboard interface {
	ReadText() (text string, ok bool, err error)
	WriteText(text string) error
	CaptureItemSnapshot(ctx context.Context) (snapshot string, changed bool, err error)
}

// MonitorInfo describes a monitor's usable work area in physical pixels and its DPI scale.
type MonitorInfo struct {
	WorkArea Rect    `json:"workArea"`
	DPIScale float64 `json:"dpiScale"`
}

// Desktop abstracts cursor/monitor queries, foreground focus handoff, and overlay windows.
type Desktop interface {
	CursorPos() (Point, error)
	MonitorAt(pt Point) (MonitorInfo, error)
	ForegroundWindow() uintptr
	ShowTooltip(pos Point, size Size, payload TooltipPayload) error
	HideTooltip() error
	ShowGearPanel(pos Point, size Size, payload GearCheckPayload) error
	HideGearPanel(restoreHWND uintptr) error
	OpenTradeBrowser() error
	OpenExternalURL(rawURL string) error
}

// HotkeyRegistrar manages OS-level global shortcut registration for live hotkey rebinding.
type HotkeyRegistrar interface {
	Register(accelerator string, onTrigger func()) error
	Unregister(accelerator string) error
}

// SettingsUpdate captures user-editable preferences submitted from the Settings window.
type SettingsUpdate struct {
	UnifiedHotkey         string  `json:"unifiedHotkey"`
	QuickCheckHotkey      string  `json:"quickCheckHotkey"`
	GroundCheckHotkey     *string `json:"groundCheckHotkey,omitempty"`
	League                string  `json:"league"`
	ModTolerancePercent   float64 `json:"modTolerancePercent"`
	ModToleranceMode      string  `json:"modToleranceMode"`
	SmartPreselectMods    *bool   `json:"smartPreselectMods,omitempty"`
	DisplayCurrency       string  `json:"displayCurrency"`
	CatalogRefreshMinutes int     `json:"catalogRefreshMinutes"`
}

// SettingsUpdateResult reports the persisted config and whether active League changed.
type SettingsUpdateResult struct {
	Config        config.Config `json:"config"`
	LeagueChanged bool          `json:"leagueChanged"`
}

// Timer is a stoppable one-shot timer used for tooltip auto-dismiss.
type Timer interface {
	C() <-chan time.Time
	Stop() bool
}

// Ticker is a stoppable periodic ticker used while a tooltip is visible.
type Ticker interface {
	C() <-chan time.Time
	Stop()
}

// Clock abstracts time so tests control dismiss timers deterministically.
type Clock interface {
	Now() time.Time
	NewTimer(d time.Duration) Timer
	NewTicker(d time.Duration) Ticker
}

type realClock struct{}

// RealClock returns a Clock backed by the standard time package.
func RealClock() Clock { return realClock{} }

func (realClock) Now() time.Time                   { return time.Now() }
func (realClock) NewTimer(d time.Duration) Timer   { return realTimer{time.NewTimer(d)} }
func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time { return r.t.C }
func (r realTimer) Stop() bool          { return r.t.Stop() }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

// Service is the primary application seam coordinating hotkey capture,
// clipboard preservation, Quick Check valuation, Trade2 metadata sync, and window lifecycle.
type Service struct {
	store        *config.Store
	clipboard    Clipboard
	desktop      Desktop
	clock        Clock
	catalog      *catalog.Service
	tradeMeta    *trade.MetadataService
	tradeSearch  *trade.SearchClient
	tradeLimiter *trade.RateLimiter
	queryCache   *trade.QueryCache

	captureMu sync.Mutex
	configMu  sync.Mutex // serializes persisted config mutations and live hotkey swaps
	displayMu sync.Mutex // always acquired before mu to serialize ShowTooltip and HideTooltip

	mu                   sync.Mutex
	cfg                  config.Config
	paused               bool
	hotkeysSuspended     bool
	closed               bool
	visible              bool
	gearOpen             bool
	gearPrevHWND         uintptr
	tradeSessionRequired bool
	secondaryValuator    trade.SecondaryValuationProvider
	hotkeys              HotkeyRegistrar
	onUnifiedTrigger     func()
	onQuickCheckTrigger  func()
	onGroundCheckTrigger func()
	registeredUnified    string
	registeredQuick      string
	registeredGround     string
	groundOCR            *ocr.Engine
	catalogSyncHook      func(context.Context, catalog.Snapshot)
	hookRunning          bool
	hookPending          bool
	hookSnap             catalog.Snapshot
	cancelHook           context.CancelFunc
	syncResetCh          chan struct{}
	generation           uint64
	cancelWatch          context.CancelFunc
	cancelSync           context.CancelFunc
	wg                   sync.WaitGroup
}

// NewService initializes Service, loads persisted user configuration, and hydrates
// any cached local Price Catalog and Trade2 static metadata into memory.
func NewService(
	store *config.Store,
	clipboard Clipboard,
	desktop Desktop,
	clock Clock,
	priceCatalog *catalog.Service,
	tradeMeta *trade.MetadataService,
) (*Service, error) {
	if store == nil {
		return nil, fmt.Errorf("config store is required")
	}
	if clipboard == nil {
		return nil, fmt.Errorf("clipboard adapter is required")
	}
	if desktop == nil {
		return nil, fmt.Errorf("desktop adapter is required")
	}
	if clock == nil {
		clock = RealClock()
	}

	cfg, err := store.Load()
	if err != nil {
		return nil, fmt.Errorf("load config: %w", err)
	}

	// Hydrate cached Price Catalog and Trade2 static metadata into RAM on startup; ignore
	// corrupt cache files so the app still launches and recovers cleanly on the next sync.
	if priceCatalog != nil {
		_ = priceCatalog.LoadCached(cfg.League)
	}
	var (
		tradeSearch  *trade.SearchClient
		tradeLimiter *trade.RateLimiter
	)
	if tradeMeta != nil {
		_ = tradeMeta.LoadCached()
		if tr := tradeMeta.Transport(); tr != nil {
			if rl, ok := tr.(*trade.RateLimitedTransport); ok {
				tradeLimiter = rl.Limiter()
			}
			tradeSearch = trade.NewSearchClient(tr, tradeMeta)
		}
	}

	return &Service{
		store:        store,
		clipboard:    clipboard,
		desktop:      desktop,
		clock:        clock,
		catalog:      priceCatalog,
		tradeMeta:    tradeMeta,
		tradeSearch:  tradeSearch,
		tradeLimiter: tradeLimiter,
		queryCache:   trade.NewQueryCache(trade.DefaultQueryCacheTTL, clock.Now),
		syncResetCh:  make(chan struct{}, 1),
		cfg:          cfg,
	}, nil
}

// Config returns the active configuration snapshot.
func (s *Service) Config() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// IsPaused reports whether hotkey processing is currently paused.
func (s *Service) IsPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.paused
}

// IsTooltipVisible reports whether the Quick Check Tooltip is currently shown.
func (s *Service) IsTooltipVisible() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.visible
}

// IsGearPanelOpen reports whether the interactive Gear Check Panel is currently open.
func (s *Service) IsGearPanelOpen() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.gearOpen
}

// RefreshCatalog fetches and persists the latest Price Catalog for the active league
// and notifies any registered non-blocking background hook (e.g. Dynamic Loot Filter auto-sync).
func (s *Service) RefreshCatalog(ctx context.Context) (catalog.Snapshot, error) {
	if s.catalog == nil {
		return catalog.Snapshot{}, fmt.Errorf("price catalog is not configured")
	}
	targetLeague := s.Config().League
	snap, err := s.catalog.Refresh(ctx, targetLeague)
	// Only notify background hooks if the league did not change while this HTTP fetch was in flight.
	if err == nil && strings.EqualFold(targetLeague, s.Config().League) {
		s.notifyCatalogSynced(snap)
	}
	return snap, err
}

// SetCatalogSyncHook wires an asynchronous background callback invoked whenever the active
// Price Catalog updates (startup, periodic sync, manual refresh, or cached league switch).
// Overlapping updates are coalesced so only the latest snapshot is exported without blocking hotkeys.
func (s *Service) SetCatalogSyncHook(fn func(context.Context, catalog.Snapshot)) {
	s.mu.Lock()
	s.catalogSyncHook = fn
	s.mu.Unlock()
}

func (s *Service) notifyCatalogSynced(snap catalog.Snapshot) {
	if len(snap.Entries) == 0 {
		return
	}

	s.mu.Lock()
	if s.closed || s.catalogSyncHook == nil {
		s.mu.Unlock()
		return
	}
	// Reject stale-league snapshots atomically under s.mu so an in-flight refresh from a
	// previous league can never overwrite the active league's Dynamic Loot Filter.
	if snap.League != "" && !strings.EqualFold(strings.TrimSpace(snap.League), strings.TrimSpace(s.cfg.League)) {
		s.mu.Unlock()
		return
	}
	s.hookSnap = snap
	s.hookPending = true
	if s.hookRunning {
		s.mu.Unlock()
		return
	}
	s.hookRunning = true
	hookCtx, cancel := context.WithCancel(context.Background())
	s.cancelHook = cancel
	s.wg.Add(1)
	s.mu.Unlock()

	go func() {
		defer s.wg.Done()
		for {
			s.mu.Lock()
			if s.closed || !s.hookPending || s.catalogSyncHook == nil {
				s.hookRunning = false
				s.hookPending = false
				if s.cancelHook != nil {
					s.cancelHook()
					s.cancelHook = nil
				}
				s.mu.Unlock()
				return
			}
			nextSnap := s.hookSnap
			s.hookPending = false
			fn := s.catalogSyncHook
			activeLeague := s.cfg.League
			s.mu.Unlock()

			// Skip queued snapshots whose league became stale before the worker popped them.
			if nextSnap.League != "" && !strings.EqualFold(strings.TrimSpace(nextSnap.League), strings.TrimSpace(activeLeague)) {
				continue
			}

			callCtx, callCancel := context.WithTimeout(hookCtx, 30*time.Second)
			fn(callCtx, nextSnap)
			callCancel()
		}
	}()
}

// CatalogStatus reports the loaded entry count, last update timestamp, and upstream source.
func (s *Service) CatalogStatus() (int, time.Time, string) {
	if s.catalog == nil {
		return 0, time.Time{}, ""
	}
	return s.catalog.EntryCount(), s.catalog.UpdatedAt(), s.catalog.Source()
}

// CatalogSnapshot returns a read-only copy of the active league's Price Catalog snapshot.
func (s *Service) CatalogSnapshot() catalog.Snapshot {
	if s.catalog == nil {
		return catalog.Snapshot{}
	}
	return s.catalog.Snapshot()
}

// OpenTradeBrowser opens the embedded WebView2 Trade Browser window on https://www.pathofexile.com/trade2
// so the user can establish or refresh their Trade Session natively (ADR 0003).
func (s *Service) OpenTradeBrowser() error {
	return s.desktop.OpenTradeBrowser()
}

// SyncTradeMetadata fetches Official Trade2 /data/leagues, /data/stats, and /data/items
// through the Trade Session transport and updates local cache + in-memory lookup tables.
// When the transport returns HTTP 401/403 or a Cloudflare/login page, it records
// SessionRequired in application state and returns the wrapped trade.ErrSessionRequired error.
func (s *Service) SyncTradeMetadata(ctx context.Context) (trade.MetadataSnapshot, error) {
	if s.tradeMeta == nil {
		return trade.MetadataSnapshot{}, fmt.Errorf("trade metadata service is not configured")
	}

	snap, err := s.tradeMeta.Sync(ctx)
	if err != nil {
		if trade.IsSessionRequired(err) {
			s.mu.Lock()
			s.tradeSessionRequired = true
			s.mu.Unlock()
		}
		return trade.MetadataSnapshot{}, err
	}

	s.mu.Lock()
	s.tradeSessionRequired = false
	s.mu.Unlock()
	return snap, nil
}

// Leagues returns the active live PoE2 leagues synced from Trade2 metadata,
// falling back to the currently configured league before the first sync completes.
func (s *Service) Leagues() []trade.League {
	if s.tradeMeta != nil {
		if leagues := s.tradeMeta.Leagues(); len(leagues) > 0 {
			return leagues
		}
	}
	active := s.Config().League
	return []trade.League{{ID: active, Text: active, Realm: "poe2"}}
}

// TradeMetadataStatus reports synced leagues, indexed stat/item counts, last update time,
// and whether the user needs to sign in via the embedded Trade Browser.
func (s *Service) TradeMetadataStatus() TradeMetadataStatus {
	s.mu.Lock()
	sessionRequired := s.tradeSessionRequired
	s.mu.Unlock()

	status := TradeMetadataStatus{
		Leagues:         s.Leagues(),
		SessionRequired: sessionRequired,
	}
	if s.tradeMeta != nil {
		status.StatsCount = s.tradeMeta.StatsCount()
		status.ItemsCount = s.tradeMeta.ItemsCount()
		status.UpdatedAt = s.tradeMeta.UpdatedAt()
	}
	return status
}

// ResolveStatID maps a parsed modifier line and slot kind to its Official Trade2 stat ID in O(1) time.
func (s *Service) ResolveStatID(kind item.ModKind, modText string) (trade.StatEntry, bool) {
	if s.tradeMeta == nil {
		return trade.StatEntry{}, false
	}
	return s.tradeMeta.ResolveStatID(kind, modText)
}

// LookupBaseType resolves a PoE2 item base type from cached Trade2 /data/items metadata.
func (s *Service) LookupBaseType(baseType string) (trade.ItemEntry, bool) {
	if s.tradeMeta == nil {
		return trade.ItemEntry{}, false
	}
	return s.tradeMeta.LookupBaseType(baseType)
}

// SetSecondaryValuator registers an optional secondary rare-gear valuation provider
// (e.g. future v2 third-party ML rare pricing) alongside Official Trade2 Listing Summaries.
func (s *Service) SetSecondaryValuator(provider trade.SecondaryValuationProvider) {
	s.mu.Lock()
	s.secondaryValuator = provider
	s.mu.Unlock()
}

// SearchGear runs an explicit live Official Trade2 /search + batched /fetch query routed through
// the Trade Session (or serves an identical normalized query from the in-memory 4-minute cache),
// prioritizes Instant Buyout / Merchant Tab listings, trims extreme outliers, and formats the
// Listing Summary into the player's configured Display Currency.
func (s *Service) SearchGear(ctx context.Context, input trade.GearSearchInput) (trade.ListingSummary, error) {
	if s.tradeSearch == nil {
		return trade.ListingSummary{}, fmt.Errorf("trade search client is not configured")
	}

	s.mu.Lock()
	cfg := s.cfg
	secondary := s.secondaryValuator
	s.mu.Unlock()

	league := strings.TrimSpace(input.League)
	if league == "" {
		league = cfg.League
	}

	// Step 1: Check the in-memory 4-minute TTL query cache before touching the Trade2 API.
	cacheKey, currentSkippedMods, keyErr := trade.BuildQueryCacheKey(league, input, s.tradeMeta)
	if keyErr != nil {
		return trade.ListingSummary{}, keyErr
	}

	var (
		res          trade.SearchResult
		secondaryEst *trade.SecondaryValuation
		fromCache    bool
	)
	if s.queryCache != nil {
		if hit, ok := s.queryCache.Get(cacheKey); ok {
			res = hit.Result
			// Always report unresolved modifiers for THIS query rather than the cached query's warnings.
			res.SkippedMods = currentSkippedMods
			secondaryEst = hit.SecondaryEstimate
			fromCache = true
		}
	}

	// Step 2: On cache miss, short-circuit immediately if either search or fetch is in an active
	// 429 cooldown (prevents wasting POST /search during a /fetch lockout), then execute live search.
	if !fromCache {
		if s.tradeLimiter != nil {
			if cooldownErr := s.tradeLimiter.GearCheckCooldown(); cooldownErr != nil {
				return trade.ListingSummary{}, cooldownErr
			}
		}

		var err error
		res, err = s.tradeSearch.Search(ctx, league, input)
		if err != nil {
			if trade.IsSessionRequired(err) {
				s.mu.Lock()
				s.tradeSessionRequired = true
				s.mu.Unlock()
			}
			return trade.ListingSummary{}, err
		}

		s.mu.Lock()
		s.tradeSessionRequired = false
		s.mu.Unlock()

		// Query optional secondary valuation provider best-effort without failing the primary summary.
		if secondary != nil {
			if est, estErr := secondary.Estimate(ctx, league, input); estErr == nil && est != nil {
				secondaryEst = est
			}
		}

		if s.queryCache != nil {
			s.queryCache.Set(cacheKey, res, secondaryEst)
		}
	}

	// Step 3: Convert listing prices using live Price Catalog rates and O(1) currency fallback.
	// Re-summarizing on cache hits keeps listing ages fresh and honors Display Currency changes.
	var (
		rates       catalog.Rates
		extraLookup func(string) (float64, bool)
	)
	if s.catalog != nil {
		rates = s.catalog.Rates()
		extraLookup = func(currencyName string) (float64, bool) {
			lookup := s.catalog.Lookup(item.Snapshot{
				Name:      currencyName,
				Category:  item.CategoryCurrency,
				StackSize: 1,
			})
			if !lookup.Found || lookup.UnitExalted <= 0 {
				return 0, false
			}
			return lookup.UnitExalted, true
		}
	}

	summary := trade.SummarizeListings(res, rates, cfg.DisplayCurrency, extraLookup, s.clock.Now())
	summary.Cached = fromCache
	summary.SecondaryEstimate = secondaryEst
	return summary, nil
}

// OpenTradeWebURL validates that rawURL targets the official PoE2 Trade Web search path
// before opening it in the user's default browser.
func (s *Service) OpenTradeWebURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !trade.IsOfficialTradeWebURL(trimmed) {
		return fmt.Errorf("refusing to open non-official trade url %q", rawURL)
	}
	return s.desktop.OpenExternalURL(trimmed)
}

// StartCatalogSync starts periodic background Price Catalog refreshes on the configured
// refresh interval without blocking UI or hotkey responsiveness. Calling it more than once
// is a no-op; Close stops the background loop cleanly.
func (s *Service) StartCatalogSync(parentCtx context.Context, onRefreshed func(catalog.Snapshot, error)) {
	if s.catalog == nil {
		return
	}

	s.mu.Lock()
	if s.closed || s.cancelSync != nil {
		s.mu.Unlock()
		return
	}
	cfg := s.cfg
	syncCtx, cancel := context.WithCancel(parentCtx)
	s.cancelSync = cancel
	s.wg.Add(1)
	s.mu.Unlock()

	interval := time.Duration(cfg.CatalogRefreshMinutes) * time.Minute

	go func() {
		defer s.wg.Done()

		// Trigger an immediate sync on startup if no catalog is loaded or the cached snapshot
		// is already older than the refresh interval (preventing false stale badges after restarts).
		// When the startup cache is already fresh — or an offline startup refresh fails while a
		// cached snapshot is loaded in RAM — still notify background hooks (e.g. loot filter).
		count, updatedAt, _ := s.CatalogStatus()
		if count == 0 || isCatalogStale(updatedAt, s.clock.Now(), interval) {
			if !s.runPeriodicRefresh(syncCtx, onRefreshed) {
				if snap := s.catalog.Snapshot(); len(snap.Entries) > 0 {
					s.notifyCatalogSynced(snap)
				}
			}
		} else if snap := s.catalog.Snapshot(); len(snap.Entries) > 0 {
			s.notifyCatalogSynced(snap)
		}

		ticker := s.clock.NewTicker(interval)
		defer func() {
			ticker.Stop()
		}()

		for {
			select {
			case <-syncCtx.Done():
				return
			case <-s.syncResetCh:
				// Live-apply updated CatalogRefreshMinutes without restarting the app.
				nextInterval := time.Duration(s.Config().CatalogRefreshMinutes) * time.Minute
				if nextInterval != interval {
					ticker.Stop()
					interval = nextInterval
					ticker = s.clock.NewTicker(interval)
				}
			case <-ticker.C():
				s.runPeriodicRefresh(syncCtx, onRefreshed)
			}
		}
	}()
}

func (s *Service) runPeriodicRefresh(ctx context.Context, onRefreshed func(catalog.Snapshot, error)) bool {
	reqCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	snap, err := s.RefreshCatalog(reqCtx)
	if onRefreshed != nil {
		onRefreshed(snap, err)
	}
	return err == nil
}

// SetGroundOCR attaches the optional on-demand Ground Check OCR engine.
// When closed via Service.Close(), the engine's lazy OCR worker is shut down cleanly.
func (s *Service) SetGroundOCR(engine *ocr.Engine) {
	s.mu.Lock()
	s.groundOCR = engine
	s.mu.Unlock()
}

// SetHotkeyRegistrar wires the OS global shortcut registrar and callbacks so Pause/Resume
// and live Settings hotkey rebinding stay synchronized with the active config.
func (s *Service) SetHotkeyRegistrar(reg HotkeyRegistrar, onUnified, onQuickCheck, onGroundCheck func()) {
	s.configMu.Lock()
	defer s.configMu.Unlock()
	s.mu.Lock()
	s.hotkeys = reg
	s.onUnifiedTrigger = onUnified
	s.onQuickCheckTrigger = onQuickCheck
	s.onGroundCheckTrigger = onGroundCheck
	s.mu.Unlock()
}

// RegisterHotkeys registers each configured shortcut independently on startup so an OS conflict
// on an optional shortcut (such as Ground Check Ctrl+Shift+D) never disables Unified Hotkey.
func (s *Service) RegisterHotkeys() error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	s.mu.Lock()
	cfg := s.cfg
	paused := s.paused
	suspended := s.hotkeysSuspended
	s.mu.Unlock()
	if paused || suspended {
		return nil
	}
	return s.syncHotkeysLocked(cfg.UnifiedHotkey, cfg.QuickCheckHotkey, cfg.GroundCheckHotkey, false)
}

// SetHotkeySuspended temporarily unregisters OS global shortcuts while the Settings window is
// recording a new key combo (without altering the user's Paused state), then restores them.
func (s *Service) SetHotkeySuspended(suspended bool) error {
	s.configMu.Lock()
	defer s.configMu.Unlock()

	s.mu.Lock()
	if s.hotkeysSuspended == suspended {
		s.mu.Unlock()
		return nil
	}
	s.hotkeysSuspended = suspended
	paused := s.paused
	cfg := s.cfg
	s.mu.Unlock()

	if suspended {
		return s.unregisterHotkeysLocked()
	}
	if paused {
		return nil
	}
	return s.syncHotkeysLocked(cfg.UnifiedHotkey, cfg.QuickCheckHotkey, cfg.GroundCheckHotkey, false)
}

// UpdateSettings validates, live-applies (including atomic hotkey re-registration with rollback
// on conflict and live catalog sync interval reset), and persists user settings to config.json.
func (s *Service) UpdateSettings(update SettingsUpdate) (SettingsUpdateResult, error) {
	// Step 1: Validate all user-facing preferences before mutating OS hotkeys or config.json.
	unified, err := NormalizeHotkey(update.UnifiedHotkey)
	if err != nil {
		return SettingsUpdateResult{}, fmt.Errorf("invalid Unified Hotkey: %w", err)
	}
	quick := ""
	if strings.TrimSpace(update.QuickCheckHotkey) != "" {
		quick, err = NormalizeHotkey(update.QuickCheckHotkey)
		if err != nil {
			return SettingsUpdateResult{}, fmt.Errorf("invalid Quick Check Hotkey: %w", err)
		}
		if strings.EqualFold(unified, quick) {
			return SettingsUpdateResult{}, fmt.Errorf("hotkey conflict: Unified Hotkey and Quick Check Hotkey cannot both be %s", unified)
		}
	}

	var (
		hasGroundUpdate bool
		ground          string
	)
	if update.GroundCheckHotkey != nil {
		hasGroundUpdate = true
		if strings.TrimSpace(*update.GroundCheckHotkey) != "" {
			ground, err = NormalizeHotkey(*update.GroundCheckHotkey)
			if err != nil {
				return SettingsUpdateResult{}, fmt.Errorf("invalid Ground Check Hotkey: %w", err)
			}
			if strings.EqualFold(unified, ground) {
				return SettingsUpdateResult{}, fmt.Errorf("hotkey conflict: Unified Hotkey and Ground Check Hotkey cannot both be %s", unified)
			}
			if quick != "" && strings.EqualFold(quick, ground) {
				return SettingsUpdateResult{}, fmt.Errorf("hotkey conflict: Quick Check Hotkey and Ground Check Hotkey cannot both be %s", quick)
			}
		}
	}

	league := strings.TrimSpace(update.League)
	if league == "" {
		return SettingsUpdateResult{}, fmt.Errorf("league name cannot be empty")
	}

	displayCurrency := strings.ToLower(strings.TrimSpace(update.DisplayCurrency))
	switch displayCurrency {
	case "auto", "chaos", "exalted", "divine":
	default:
		return SettingsUpdateResult{}, fmt.Errorf("unsupported display currency %q", update.DisplayCurrency)
	}

	toleranceMode := strings.ToLower(strings.TrimSpace(update.ModToleranceMode))
	switch toleranceMode {
	case "min", "symmetric":
	default:
		return SettingsUpdateResult{}, fmt.Errorf("unsupported Mod Roll Tolerance mode %q", update.ModToleranceMode)
	}

	if math.IsNaN(update.ModTolerancePercent) || math.IsInf(update.ModTolerancePercent, 0) ||
		update.ModTolerancePercent < 0 || update.ModTolerancePercent > 50 {
		return SettingsUpdateResult{}, fmt.Errorf("Mod Roll Tolerance must be between 0%% and 50%%")
	}

	if update.CatalogRefreshMinutes < 5 || update.CatalogRefreshMinutes > 240 {
		return SettingsUpdateResult{}, fmt.Errorf("Price Catalog refresh interval must be between 5 and 240 minutes")
	}

	// Step 2: Serialize config + OS hotkey updates so concurrent saves never race.
	s.configMu.Lock()
	defer s.configMu.Unlock()

	s.mu.Lock()
	prevCfg := s.cfg
	paused := s.paused
	wasSuspended := s.hotkeysSuspended
	regUnified := s.registeredUnified
	regQuick := s.registeredQuick
	regGround := s.registeredGround
	s.mu.Unlock()

	// Preserve existing GroundCheckHotkey when caller omits it, and validate 3-way uniqueness
	// BEFORE clearing hotkeysSuspended so a rejected save never strands suspended shortcuts.
	effectiveGround := prevCfg.GroundCheckHotkey
	if hasGroundUpdate {
		effectiveGround = ground
	} else if effectiveGround != "" {
		if strings.EqualFold(unified, effectiveGround) {
			return SettingsUpdateResult{}, fmt.Errorf("hotkey conflict: Unified Hotkey and Ground Check Hotkey cannot both be %s", unified)
		}
		if quick != "" && strings.EqualFold(quick, effectiveGround) {
			return SettingsUpdateResult{}, fmt.Errorf("hotkey conflict: Quick Check Hotkey and Ground Check Hotkey cannot both be %s", quick)
		}
	}

	s.mu.Lock()
	s.hotkeysSuspended = false
	s.mu.Unlock()

	nextCfg := prevCfg
	nextCfg.UnifiedHotkey = unified
	nextCfg.QuickCheckHotkey = quick
	nextCfg.GroundCheckHotkey = effectiveGround
	nextCfg.League = league
	nextCfg.DisplayCurrency = displayCurrency
	nextCfg.ModToleranceMode = toleranceMode
	nextCfg.ModTolerancePercent = update.ModTolerancePercent
	if update.SmartPreselectMods != nil {
		nextCfg.SmartPreselectMods = *update.SmartPreselectMods
	}
	nextCfg.CatalogRefreshMinutes = update.CatalogRefreshMinutes
	nextCfg = nextCfg.Normalize()

	// Compare against actually registered OS shortcuts (and re-apply if hotkeys were suspended
	// during recording) so saving ALWAYS enforces OS conflict checks and activates shortcuts.
	needsHotkeyApply := !paused && (wasSuspended ||
		!strings.EqualFold(regUnified, nextCfg.UnifiedHotkey) ||
		!strings.EqualFold(regQuick, nextCfg.QuickCheckHotkey) ||
		!strings.EqualFold(regGround, nextCfg.GroundCheckHotkey))

	// Step 3: Live re-register global hotkeys BEFORE persisting so OS conflicts abort cleanly.
	if needsHotkeyApply {
		if err := s.syncHotkeysLocked(nextCfg.UnifiedHotkey, nextCfg.QuickCheckHotkey, nextCfg.GroundCheckHotkey, true); err != nil {
			// Restore previous saved shortcuts if hotkeys were suspended prior to this failed save.
			if wasSuspended && regUnified == "" && regQuick == "" && regGround == "" {
				_ = s.syncHotkeysLocked(prevCfg.UnifiedHotkey, prevCfg.QuickCheckHotkey, prevCfg.GroundCheckHotkey, false)
			}
			return SettingsUpdateResult{}, err
		}
	}

	// Step 4: Persist atomically to config.json; roll back hotkeys if disk save fails.
	if err := s.store.Save(nextCfg); err != nil {
		if needsHotkeyApply {
			rollbackUnified, rollbackQuick, rollbackGround := regUnified, regQuick, regGround
			if wasSuspended && rollbackUnified == "" && rollbackQuick == "" && rollbackGround == "" {
				rollbackUnified, rollbackQuick, rollbackGround = prevCfg.UnifiedHotkey, prevCfg.QuickCheckHotkey, prevCfg.GroundCheckHotkey
			}
			_ = s.syncHotkeysLocked(rollbackUnified, rollbackQuick, rollbackGround, false)
		}
		return SettingsUpdateResult{}, fmt.Errorf("save settings: %w", err)
	}

	leagueChanged := !strings.EqualFold(prevCfg.League, nextCfg.League)
	s.mu.Lock()
	s.cfg = nextCfg
	if leagueChanged {
		// Drop any pending hook snapshot belonging to the old league atomically with the league switch.
		s.hookPending = false
	}
	s.mu.Unlock()

	if leagueChanged && s.catalog != nil {
		_ = s.catalog.LoadCached(nextCfg.League)
		if snap := s.catalog.Snapshot(); len(snap.Entries) > 0 {
			s.notifyCatalogSynced(snap)
		}
	}

	if prevCfg.CatalogRefreshMinutes != nextCfg.CatalogRefreshMinutes {
		select {
		case s.syncResetCh <- struct{}{}:
		default:
		}
	}

	return SettingsUpdateResult{
		Config:        nextCfg,
		LeagueChanged: leagueChanged,
	}, nil
}

type hotkeySlot struct {
	label string
	key   string
	fn    func()
}

// syncHotkeysLocked swaps OS global shortcuts across all 3 slots (Unified, Quick Check, Ground Check).
// When atomicRollback is true (Settings save), any conflict unregisters newly applied slots and
// restores the previous set; when false (startup / unsuspend / resume), each slot is registered
// independently so an external conflict on an optional shortcut never kills Unified Hotkey.
func (s *Service) syncHotkeysLocked(unified, quick, ground string, atomicRollback bool) error {
	s.mu.Lock()
	reg := s.hotkeys
	oldSlots := [3]hotkeySlot{
		{"Unified Hotkey", s.registeredUnified, s.onUnifiedTrigger},
		{"Quick Check Hotkey", s.registeredQuick, s.onQuickCheckTrigger},
		{"Ground Check Hotkey", s.registeredGround, s.onGroundCheckTrigger},
	}
	newSlots := [3]hotkeySlot{
		{"Unified Hotkey", unified, s.onUnifiedTrigger},
		{"Quick Check Hotkey", quick, s.onQuickCheckTrigger},
		{"Ground Check Hotkey", ground, s.onGroundCheckTrigger},
	}
	s.mu.Unlock()

	if reg == nil {
		return nil
	}

	// Unregister old shortcuts first so swapping keys between slots never self-conflicts.
	for _, slot := range oldSlots {
		if slot.key != "" {
			_ = reg.Unregister(slot.key)
		}
	}

	var (
		applied  [3]string
		firstErr error
	)
	for i, slot := range newSlots {
		if slot.key == "" || slot.fn == nil {
			continue
		}
		if err := reg.Register(slot.key, slot.fn); err != nil {
			wrapped := fmt.Errorf("register %s %q failed (may conflict with another app): %w", slot.label, slot.key, err)
			if atomicRollback {
				for j := i - 1; j >= 0; j-- {
					if applied[j] != "" {
						_ = reg.Unregister(applied[j])
					}
				}
				var restored [3]string
				for j, old := range oldSlots {
					if old.key != "" && old.fn != nil {
						if rErr := reg.Register(old.key, old.fn); rErr == nil {
							restored[j] = old.key
						}
					}
				}
				s.mu.Lock()
				s.registeredUnified, s.registeredQuick, s.registeredGround = restored[0], restored[1], restored[2]
				s.mu.Unlock()
				return wrapped
			}
			if firstErr == nil {
				firstErr = wrapped
			}
			continue
		}
		applied[i] = slot.key
	}

	s.mu.Lock()
	s.registeredUnified, s.registeredQuick, s.registeredGround = applied[0], applied[1], applied[2]
	s.mu.Unlock()
	return firstErr
}

func (s *Service) unregisterHotkeysLocked() error {
	s.mu.Lock()
	reg := s.hotkeys
	oldUnified := s.registeredUnified
	oldQuick := s.registeredQuick
	oldGround := s.registeredGround
	s.registeredUnified = ""
	s.registeredQuick = ""
	s.registeredGround = ""
	s.mu.Unlock()

	if reg == nil {
		return nil
	}
	var firstErr error
	for _, key := range []string{oldUnified, oldQuick, oldGround} {
		if key == "" {
			continue
		}
		if err := reg.Unregister(key); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SetPaused updates paused state, unregisters/re-registers global hotkeys when a registrar is
// wired (rolling paused back to true if OS re-registration fails on resume), and hides active windows.
func (s *Service) SetPaused(paused bool) error {
	s.configMu.Lock()
	s.mu.Lock()
	prevPaused := s.paused
	suspended := s.hotkeysSuspended
	cfg := s.cfg
	shouldHideTooltip := paused && s.visible
	shouldHideGear := paused && s.gearOpen
	s.paused = paused
	s.mu.Unlock()

	var firstErr error
	if paused {
		firstErr = s.unregisterHotkeysLocked()
	} else if !suspended {
		if err := s.syncHotkeysLocked(cfg.UnifiedHotkey, cfg.QuickCheckHotkey, cfg.GroundCheckHotkey, false); err != nil {
			firstErr = err
			// Only roll back paused state if the required Unified Hotkey itself failed to register;
			// an external conflict on an optional shortcut (e.g. Ctrl+Shift+D) leaves Ctrl+D active.
			s.mu.Lock()
			unifiedMissing := s.hotkeys != nil && cfg.UnifiedHotkey != "" && s.onUnifiedTrigger != nil && s.registeredUnified == ""
			s.mu.Unlock()
			if unifiedMissing {
				_ = s.unregisterHotkeysLocked()
				s.mu.Lock()
				s.paused = prevPaused
				s.mu.Unlock()
			}
		}
	}
	s.configMu.Unlock()

	if shouldHideTooltip {
		if err := s.HideTooltip(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if shouldHideGear {
		if err := s.CloseGearPanel(false); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// TogglePaused flips paused state and returns the actual resulting paused value.
func (s *Service) TogglePaused() (bool, error) {
	s.mu.Lock()
	next := !s.paused
	s.mu.Unlock()
	if err := s.SetPaused(next); err != nil {
		return s.IsPaused(), err
	}
	return s.IsPaused(), nil
}

// HandleUnifiedHotkey captures an Item Snapshot while preserving prior clipboard
// text, routes Rare/Magic gear to Gear Check Panel, and routes standardized drops
// to the non-activating Quick Check Tooltip clamped inside the active monitor.
func (s *Service) HandleUnifiedHotkey(ctx context.Context) error {
	return s.handleHotkeyCapture(ctx, true)
}

// HandleQuickCheckHotkey captures an Item Snapshot and always displays the non-activating
// Quick Check Tooltip without ever opening the interactive Gear Check Panel.
func (s *Service) HandleQuickCheckHotkey(ctx context.Context) error {
	return s.handleHotkeyCapture(ctx, false)
}

// HandleGroundCheckHotkey triggers on-demand local OCR around the cursor for currency &
// league consumable ground labels and renders the valuation in Quick Check Tooltip with
// an explicit "OCR" badge. Never triggered automatically by Unified Hotkey (ADR 0004).
func (s *Service) HandleGroundCheckHotkey(ctx context.Context) error {
	if !s.captureMu.TryLock() {
		return nil
	}
	defer s.captureMu.Unlock()

	s.mu.Lock()
	if s.closed || s.paused {
		s.mu.Unlock()
		return nil
	}
	cfg := s.cfg
	groundOCR := s.groundOCR
	s.mu.Unlock()

	cursor, err := s.desktop.CursorPos()
	if err != nil {
		return fmt.Errorf("read cursor position: %w", err)
	}
	mon, err := s.desktop.MonitorAt(cursor)
	if err != nil {
		return fmt.Errorf("read monitor info: %w", err)
	}

	now := s.clock.Now()
	var (
		payload TooltipPayload
		snap    catalog.Snapshot
	)
	if s.catalog != nil {
		snap = s.catalog.Snapshot()
	}

	switch {
	case groundOCR == nil:
		payload = TooltipPayload{
			Title:       "Ground Check",
			Subtitle:    "OCR unavailable",
			SourceBadge: "OCR",
			Note:        "Ground Check OCR engine is not configured",
			CapturedAt:  now,
		}
	case len(snap.Entries) == 0:
		payload = TooltipPayload{
			Title:       "Ground Check",
			Subtitle:    "Price Catalog empty",
			SourceBadge: "OCR",
			Note:        "Price Catalog not synced yet — use Refresh Price Catalog in tray",
			CapturedAt:  now,
		}
	default:
		match, ocrErr := groundOCR.RecognizeCurrencyAtWithScale(ctx, cursor.X, cursor.Y, mon.DPIScale, snap)
		if ocrErr != nil {
			if errors.Is(ocrErr, ocr.ErrClosed) || errors.Is(ocrErr, context.Canceled) {
				return nil
			}
			note := "Windows OCR unavailable"
			if errors.Is(ocrErr, context.DeadlineExceeded) {
				note = "Ground Check timed out — try again"
			} else if strings.Contains(strings.ToLower(ocrErr.Error()), "language pack") {
				note = "Windows OCR unavailable — install English language pack"
			}
			payload = TooltipPayload{
				Title:       "Ground Check",
				Subtitle:    "OCR error",
				SourceBadge: "OCR",
				Note:        note,
				CapturedAt:  now,
			}
		} else {
			payload = buildGroundCheckPayload(match, snap, cfg, now)
		}
	}

	return s.showTooltip(cfg, cursor, mon, payload)
}

func (s *Service) handleHotkeyCapture(ctx context.Context, allowGearPanel bool) error {
	// Prevent overlapping hotkey presses from racing on the shared OS clipboard.
	if !s.captureMu.TryLock() {
		return nil
	}
	defer s.captureMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	paused := s.paused
	cfg := s.cfg
	s.mu.Unlock()
	if paused {
		return nil
	}

	// Capture foreground HWND (typically Path of Exile 2) before any overlay window takes focus.
	prevForeground := s.desktop.ForegroundWindow()

	// Step 1: Back up current clipboard text before triggering simulated copy.
	// shortcut: v1 restores text clipboard only; non-text clipboard formats (images/files) return ok=false, err=nil
	prevText, hadPrev, readErr := s.clipboard.ReadText()
	if readErr != nil {
		return fmt.Errorf("backup clipboard: %w", readErr)
	}

	// Step 2: Capture the Item Snapshot and always restore backed-up text if clipboard changed.
	snapshot, changed, captureErr := s.clipboard.CaptureItemSnapshot(ctx)
	var restoreErr error
	if hadPrev && changed {
		restoreErr = s.clipboard.WriteText(prevText)
	}
	if captureErr != nil {
		return fmt.Errorf("capture item snapshot: %w", captureErr)
	}
	if !changed || strings.TrimSpace(snapshot) == "" {
		return restoreErr
	}

	// Step 3: Resolve cursor monitor bounds and DPI scale.
	cursor, err := s.desktop.CursorPos()
	if err != nil {
		return fmt.Errorf("read cursor position: %w", err)
	}
	mon, err := s.desktop.MonitorAt(cursor)
	if err != nil {
		return fmt.Errorf("read monitor info: %w", err)
	}

	scale := mon.DPIScale
	if scale <= 0 {
		scale = 1.0
	}
	offset := Point{
		X: scalePx(defaultCursorOffsetX, scale),
		Y: scalePx(defaultCursorOffsetY, scale),
	}

	// Step 4: Parse the Item Snapshot and route identified Rare/Magic gear to Gear Check Panel
	// when invoked via Unified Hotkey, or standardized drops to Quick Check Tooltip.
	parsed := item.Parse(snapshot)
	if allowGearPanel && parsed.IsGearCheckable() {
		if err := s.openGearPanel(parsed, cfg, cursor, mon.WorkArea, scale, offset, prevForeground); err != nil {
			return err
		}
		return restoreErr
	}

	payload := buildTooltipPayload(parsed, cfg, s.catalog, s.clock.Now())
	if err := s.showTooltip(cfg, cursor, mon, payload); err != nil {
		return err
	}
	return restoreErr
}

// showTooltip displays payload in the non-activating, click-through Quick Check Tooltip
// anchored near cursor and arms the auto-dismiss timer + cursor movement watcher.
func (s *Service) showTooltip(cfg config.Config, cursor Point, mon MonitorInfo, payload TooltipPayload) error {
	scale := mon.DPIScale
	if scale <= 0 {
		scale = 1.0
	}
	offset := Point{
		X: scalePx(defaultCursorOffsetX, scale),
		Y: scalePx(defaultCursorOffsetY, scale),
	}
	tooltipSize := Size{
		Width:  scalePx(cfg.TooltipWidth, scale),
		Height: scalePx(cfg.TooltipHeight, scale),
	}
	dismissRadius := scalePx(cfg.TooltipDismissRadiusPx, scale)
	pos := ClampTooltipPosition(cursor, tooltipSize, mon.WorkArea, offset)

	// Serialize tooltip visibility updates with HideTooltip/Close to prevent stuck windows.
	s.displayMu.Lock()
	s.mu.Lock()
	if s.closed || s.paused {
		s.mu.Unlock()
		s.displayMu.Unlock()
		return nil
	}
	if s.cancelWatch != nil {
		s.cancelWatch()
		s.cancelWatch = nil
	}
	s.generation++
	gen := s.generation
	watchCtx, cancel := context.WithCancel(context.Background())
	s.cancelWatch = cancel
	s.visible = true
	// Ensure an open Gear Check Panel never stays stacked underneath a Quick Check Tooltip.
	hideGear := s.gearOpen
	s.gearOpen = false
	s.gearPrevHWND = 0
	s.mu.Unlock()

	if hideGear {
		_ = s.desktop.HideGearPanel(0)
	}

	if err := s.desktop.ShowTooltip(pos, tooltipSize, payload); err != nil {
		s.mu.Lock()
		if s.generation == gen {
			s.visible = false
			if s.cancelWatch != nil {
				s.cancelWatch()
				s.cancelWatch = nil
			}
		}
		s.mu.Unlock()
		s.displayMu.Unlock()
		return fmt.Errorf("show tooltip: %w", err)
	}

	s.mu.Lock()
	s.wg.Add(1)
	s.mu.Unlock()
	s.displayMu.Unlock()

	go s.watchAutoDismiss(watchCtx, gen, cursor, time.Duration(cfg.TooltipTimeoutMs)*time.Millisecond, dismissRadius)
	return nil
}

// openGearPanel hides any active Quick Check Tooltip and opens the interactive Gear Check Panel
// without firing any Trade2 API request.
func (s *Service) openGearPanel(
	parsed item.Snapshot,
	cfg config.Config,
	cursor Point,
	workArea Rect,
	dpiScale float64,
	offset Point,
	prevForeground uintptr,
) error {
	panelSize := Size{
		Width:  scalePx(cfg.GearPanelWidth, dpiScale),
		Height: scalePx(cfg.GearPanelHeight, dpiScale),
	}
	pos := ClampTooltipPosition(cursor, panelSize, workArea, offset)
	retrySec := 0
	if s.tradeLimiter != nil {
		retrySec = s.tradeLimiter.RetryAfterSeconds()
	}
	payload := buildGearCheckPayload(parsed, cfg, s.tradeMeta, retrySec, s.clock.Now())

	s.displayMu.Lock()
	defer s.displayMu.Unlock()

	s.mu.Lock()
	if s.closed || s.paused {
		s.mu.Unlock()
		return nil
	}
	// Cancel any active Quick Check Tooltip so both windows are never stacked together.
	if s.cancelWatch != nil {
		s.cancelWatch()
		s.cancelWatch = nil
	}
	hideTooltip := s.visible
	s.visible = false
	s.generation++
	// Preserve the original game HWND if the player re-triggers Gear Check while the panel is already open.
	if !s.gearOpen && prevForeground != 0 {
		s.gearPrevHWND = prevForeground
	}
	s.gearOpen = true
	s.mu.Unlock()

	if hideTooltip {
		_ = s.desktop.HideTooltip()
	}
	if err := s.desktop.ShowGearPanel(pos, panelSize, payload); err != nil {
		s.mu.Lock()
		s.gearOpen = false
		s.gearPrevHWND = 0
		s.mu.Unlock()
		return fmt.Errorf("show gear check panel: %w", err)
	}
	return nil
}

// CloseGearPanel hides the Gear Check Panel and, when restoreFocus is true (Esc / close button),
// restores foreground focus to the previously focused Path of Exile 2 window.
func (s *Service) CloseGearPanel(restoreFocus bool) error {
	s.displayMu.Lock()
	defer s.displayMu.Unlock()

	s.mu.Lock()
	if !s.gearOpen {
		s.mu.Unlock()
		return nil
	}
	s.gearOpen = false
	var targetHWND uintptr
	if restoreFocus {
		targetHWND = s.gearPrevHWND
	}
	s.gearPrevHWND = 0
	s.mu.Unlock()

	return s.desktop.HideGearPanel(targetHWND)
}

// HideTooltip hides the Quick Check Tooltip and stops any active dismiss watcher.
func (s *Service) HideTooltip() error {
	s.displayMu.Lock()
	defer s.displayMu.Unlock()

	s.mu.Lock()
	if s.cancelWatch != nil {
		s.cancelWatch()
		s.cancelWatch = nil
	}
	wasVisible := s.visible
	s.visible = false
	s.generation++
	s.mu.Unlock()

	if !wasVisible {
		return nil
	}
	return s.desktop.HideTooltip()
}

// Close marks the service closed, stops background sync, hides any active tooltip, and waits for watchers.
func (s *Service) Close() {
	s.displayMu.Lock()
	s.mu.Lock()
	s.closed = true
	if s.cancelWatch != nil {
		s.cancelWatch()
		s.cancelWatch = nil
	}
	if s.cancelSync != nil {
		s.cancelSync()
		s.cancelSync = nil
	}
	if s.cancelHook != nil {
		s.cancelHook()
		s.cancelHook = nil
	}
	wasVisible := s.visible
	wasGearOpen := s.gearOpen
	groundOCR := s.groundOCR
	s.visible = false
	s.gearOpen = false
	s.gearPrevHWND = 0
	s.generation++
	s.mu.Unlock()

	if wasVisible {
		_ = s.desktop.HideTooltip()
	}
	if wasGearOpen {
		_ = s.desktop.HideGearPanel(0)
	}
	s.displayMu.Unlock()

	// Close the lazy OCR subprocess outside displayMu so reaping never stalls UI window hiding.
	if groundOCR != nil {
		_ = groundOCR.Close()
	}

	s.wg.Wait()
}

func (s *Service) watchAutoDismiss(ctx context.Context, gen uint64, anchor Point, timeout time.Duration, radiusPx int) {
	defer s.wg.Done()

	timer := s.clock.NewTimer(timeout)
	defer timer.Stop()

	ticker := s.clock.NewTicker(cursorPollInterval)
	defer ticker.Stop()

	radiusSq := radiusPx * radiusPx

	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C():
			s.dismissGeneration(gen)
			return
		case <-ticker.C():
			pos, err := s.desktop.CursorPos()
			if err != nil {
				continue
			}
			dx := pos.X - anchor.X
			dy := pos.Y - anchor.Y
			if dx*dx+dy*dy > radiusSq {
				s.dismissGeneration(gen)
				return
			}
		}
	}
}

func (s *Service) dismissGeneration(gen uint64) {
	s.displayMu.Lock()
	defer s.displayMu.Unlock()

	s.mu.Lock()
	if s.generation != gen || !s.visible {
		s.mu.Unlock()
		return
	}
	s.visible = false
	if s.cancelWatch != nil {
		s.cancelWatch()
		s.cancelWatch = nil
	}
	s.mu.Unlock()

	_ = s.desktop.HideTooltip()
}

func scalePx(logicalPx int, dpiScale float64) int {
	return int(math.Round(float64(logicalPx) * dpiScale))
}

// ClampTooltipPosition places the tooltip near cursor, flipping left/up when it
// would overflow the monitor's right/bottom edge and clamping inside workArea.
func ClampTooltipPosition(cursor Point, size Size, workArea Rect, offset Point) Point {
	x := cursor.X + offset.X
	y := cursor.Y + offset.Y

	if x+size.Width > workArea.Right {
		x = cursor.X - offset.X - size.Width
	}
	if y+size.Height > workArea.Bottom {
		y = cursor.Y - offset.Y - size.Height
	}

	maxX := workArea.Right - size.Width
	if maxX < workArea.Left {
		maxX = workArea.Left
	}
	if x < workArea.Left {
		x = workArea.Left
	} else if x > maxX {
		x = maxX
	}

	maxY := workArea.Bottom - size.Height
	if maxY < workArea.Top {
		maxY = workArea.Top
	}
	if y < workArea.Top {
		y = workArea.Top
	} else if y > maxY {
		y = maxY
	}

	return Point{X: x, Y: y}
}

func buildTooltipPayload(parsed item.Snapshot, cfg config.Config, cat *catalog.Service, now time.Time) TooltipPayload {
	title := parsed.Name
	if title == "" {
		title = "Item Snapshot"
	}

	payload := TooltipPayload{
		Title:      title,
		Subtitle:   formatItemSubtitle(parsed),
		Snapshot:   parsed.Raw,
		CapturedAt: now,
	}

	// Rare/Magic gear triggered via the dedicated Quick Check shortcut points the user to Unified Hotkey.
	if parsed.IsGearCheckable() {
		payload.Note = fmt.Sprintf("Rare/Magic gear — press %s for Gear Check", cfg.UnifiedHotkey)
		return payload
	}

	// Normal white gear items are neither standardized drops nor mod-bearing Gear Check items.
	if !parsed.IsStandardized() {
		payload.Note = "Normal base item — no modifiers to search"
		return payload
	}

	// Standardized drop: perform instant in-memory Price Catalog valuation.
	if cat == nil || cat.EntryCount() == 0 {
		payload.Note = "Price Catalog not synced yet — use Refresh Price Catalog in tray"
		return payload
	}

	res := cat.Lookup(parsed)
	if !res.Found {
		payload.Note = "Not found in Price Catalog"
		return payload
	}

	rates := cat.Rates()
	// Attach a visible stale-price badge whenever the served snapshot is older than the threshold.
	payload.StaleNotice = formatStaleNotice(cat.UpdatedAt(), now, staleThresholdFor(cfg))

	// Unidentified Unique matching multiple distinct Uniques on the same BaseType shows a range.
	if res.MatchedByBase && res.BaseCandidates > 1 {
		band := catalog.FormatRange(res.MinExalted, res.MaxExalted, rates, cfg.DisplayCurrency)
		payload.PricePrimary = band.Primary
		payload.PriceSecondary = fmt.Sprintf("%d uniques share this base", res.BaseCandidates)
		payload.Currency = band.Currency
		return payload
	}

	// Unidentified Unique with a single distinct Unique resolves directly to that Unique's name.
	if res.MatchedByBase && res.BaseCandidates == 1 {
		payload.Title = res.Name
		payload.Subtitle = fmt.Sprintf("Unidentified Unique · %s", parsed.BaseType)
	}

	// Multi-variant item (identified or unidentified) shows its full min–max price band.
	if res.MaxExalted > res.MinExalted {
		band := catalog.FormatRange(res.MinExalted, res.MaxExalted, rates, cfg.DisplayCurrency)
		payload.PricePrimary = band.Primary
		payload.PriceSecondary = "Multiple variants"
		payload.Currency = band.Currency
		return payload
	}

	totalFmt := catalog.FormatPrice(res.TotalExalted, rates, cfg.DisplayCurrency)
	payload.PricePrimary = totalFmt.Primary
	payload.Currency = totalFmt.Currency
	payload.PriceSecondary = formatSecondaryPrice(res.StackSize, res.UnitExalted, totalFmt, rates, cfg.DisplayCurrency)

	return payload
}

// formatSecondaryPrice renders the per-unit breakdown for stacks and/or cross-currency equivalent.
func formatSecondaryPrice(stack int, unitExalted float64, totalFmt catalog.FormattedPrice, rates catalog.Rates, displayCurrency string) string {
	if stack > 1 {
		unitFmt := catalog.FormatPrice(unitExalted, rates, displayCurrency)
		if totalFmt.Secondary != "" {
			return fmt.Sprintf("Unit: %s · ≈ %s", unitFmt.Primary, totalFmt.Secondary)
		}
		return fmt.Sprintf("Unit: %s", unitFmt.Primary)
	}
	if totalFmt.Secondary != "" {
		return "≈ " + totalFmt.Secondary
	}
	return ""
}

func formatItemSubtitle(parsed item.Snapshot) string {
	switch {
	case parsed.Unidentified && parsed.Category == item.CategoryUnique:
		return "Unidentified Unique"
	case parsed.Unidentified && parsed.Rarity != item.RarityUnknown:
		return fmt.Sprintf("Unidentified %s", parsed.Rarity)
	case parsed.StackSize > 1 && parsed.Category != item.CategoryUnknown:
		return fmt.Sprintf("%s · Stack x%d", parsed.Category, parsed.StackSize)
	case parsed.Category == item.CategoryUnique && parsed.BaseType != "" && parsed.BaseType != parsed.Name:
		return fmt.Sprintf("Unique · %s", parsed.BaseType)
	case parsed.Category == item.CategoryUncutGem && parsed.GemLevel > 0:
		return fmt.Sprintf("Uncut Gem · Level %d", parsed.GemLevel)
	case parsed.Category != item.CategoryUnknown:
		return string(parsed.Category)
	case parsed.Rarity != item.RarityUnknown:
		return "Rarity: " + string(parsed.Rarity)
	default:
		return "Captured via Unified Hotkey"
	}
}

// staleThresholdFor derives the staleness window from the configured refresh interval
// (at least 1 hour, or 2x refresh interval for longer user intervals).
func staleThresholdFor(cfg config.Config) time.Duration {
	threshold := 2 * time.Duration(cfg.CatalogRefreshMinutes) * time.Minute
	if threshold < minStaleThreshold {
		return minStaleThreshold
	}
	return threshold
}

func isCatalogStale(updatedAt, now time.Time, threshold time.Duration) bool {
	if updatedAt.IsZero() {
		return false
	}
	return now.Sub(updatedAt) >= threshold
}

func buildGearCheckPayload(parsed item.Snapshot, cfg config.Config, tradeMeta *trade.MetadataService, rateLimitRetrySec int, now time.Time) GearCheckPayload {
	corruptedDefault := "no"
	if parsed.Corrupted {
		corruptedDefault = "any"
	}

	title := parsed.Name
	if title == "" {
		title = parsed.BaseType
	}

	// Compute Smart Mod Pre-Selection strictly on native modifiers; Socketed Mods are never pre-checked.
	// Opening Gear Check Panel still never auto-queries Official Trade2.
	smartSelected := item.SmartSelectMods(parsed.NativeMods, parsed.ItemClass, parsed.GearGroup)

	return GearCheckPayload{
		League:                 cfg.League,
		Title:                  title,
		BaseType:               parsed.BaseType,
		Rarity:                 string(parsed.Rarity),
		ItemClass:              parsed.ItemClass,
		GearGroup:              string(parsed.GearGroup),
		ItemLevel:              parsed.ItemLevel,
		Sockets:                parsed.Sockets,
		Quality:                parsed.Quality,
		Corrupted:              parsed.Corrupted,
		DefaultCorruptedFilter: corruptedDefault,
		NormalizedStats:        parsed.NormalizedStats,
		NativeMods:             buildGearModFilters(parsed.NativeMods, parsed.GearGroup, parsed.ItemClass, cfg.ModTolerancePercent, cfg.ModToleranceMode, tradeMeta, smartSelected, cfg.SmartPreselectMods),
		SocketedMods:           buildGearModFilters(parsed.SocketedMods, parsed.GearGroup, parsed.ItemClass, cfg.ModTolerancePercent, cfg.ModToleranceMode, tradeMeta, nil, false),
		TolerancePercent:       cfg.ModTolerancePercent,
		ToleranceMode:          cfg.ModToleranceMode,
		RateLimitRetrySeconds:  rateLimitRetrySec,
		CapturedAt:             now,
	}
}

func buildGearModFilters(mods []item.Modifier, gearGroup item.GearGroup, itemClass string, tolerancePct float64, mode string, tradeMeta *trade.MetadataService, smartSelected map[string]bool, applySmart bool) []GearModFilter {
	out := make([]GearModFilter, 0, len(mods))
	for _, m := range mods {
		isSmart := smartSelected != nil && smartSelected[m.ID]
		f := GearModFilter{
			ID:           m.ID,
			Kind:         m.Kind,
			Affix:        m.Affix,
			AffixName:    m.AffixName,
			Tier:         m.Tier,
			IsHybrid:     m.IsHybrid,
			Text:         m.Text,
			Value:        m.Value,
			IsFloat:      m.IsFloat,
			SmartDefault: isSmart,
			Checked:      applySmart && isSmart,
		}
		if tradeMeta != nil {
			if stat, ok := tradeMeta.ResolveStatIDForSlot(m.Kind, m.Text, gearGroup, itemClass); ok {
				f.StatID = stat.ID
			}
		}
		if m.Value != nil {
			f.Min, f.Max = item.ApplyTolerance(*m.Value, m.IsFloat, tolerancePct, mode)
		}
		out = append(out, f)
	}
	return out
}

// buildGroundCheckPayload formats a Ground Check OCR match into a Quick Check Tooltip payload
// carrying an explicit "OCR" badge, stack total + unit breakdown, and staleness warning.
func buildGroundCheckPayload(match ocr.MatchResult, snap catalog.Snapshot, cfg config.Config, now time.Time) TooltipPayload {
	if !match.Found {
		note := "No text detected near cursor"
		if diag := strings.TrimSpace(match.DiagnosticText); diag != "" {
			note = fmt.Sprintf("OCR read: %q — not in eligible catalog", diag)
		}
		return TooltipPayload{
			Title:       "Ground Check",
			Subtitle:    "No currency label detected",
			SourceBadge: "OCR",
			Note:        note,
			CapturedAt:  now,
		}
	}

	stack := match.StackSize
	if stack <= 0 {
		stack = 1
	}
	category := strings.TrimSpace(match.Entry.Category)
	if category == "" {
		category = "Currency"
	}
	subtitle := category
	if stack > 1 {
		subtitle = fmt.Sprintf("%s · Stack x%d", category, stack)
	}

	unitEx := match.Entry.ExaltedValue
	totalEx := unitEx * float64(stack)
	totalFmt := catalog.FormatPrice(totalEx, snap.Rates, cfg.DisplayCurrency)

	return TooltipPayload{
		Title:          match.Entry.Name,
		Subtitle:       subtitle,
		SourceBadge:    "OCR",
		PricePrimary:   totalFmt.Primary,
		PriceSecondary: formatSecondaryPrice(stack, unitEx, totalFmt, snap.Rates, cfg.DisplayCurrency),
		Currency:       totalFmt.Currency,
		StaleNotice:    formatStaleNotice(snap.UpdatedAt, now, staleThresholdFor(cfg)),
		Snapshot:       match.RawText,
		CapturedAt:     now,
	}
}

// formatStaleNotice returns a human-readable badge like "Stale price (updated 2h ago)"
// when updatedAt is older than threshold (always >= 1h), or "" when fresh.
func formatStaleNotice(updatedAt, now time.Time, threshold time.Duration) string {
	if !isCatalogStale(updatedAt, now, threshold) {
		return ""
	}
	hours := int(now.Sub(updatedAt) / time.Hour)
	return fmt.Sprintf("Stale price (updated %dh ago)", hours)
}
