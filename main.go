//go:build windows

package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/assets"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/lootfilter"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/ocr"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/overlay"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/trade"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/win32"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var frontendAssets embed.FS

const (
	eventTooltipUpdate    = "tooltip:update"
	eventTooltipHide      = "tooltip:hide"
	eventGearUpdate       = "gear:update"
	eventGearHide         = "gear:hide"
	eventStatusUpdate     = "status:update"
	eventLootFilterUpdate = "lootfilter:update"
)

type statusPayload struct {
	Paused                bool           `json:"paused"`
	UnifiedHotkey         string         `json:"unifiedHotkey"`
	QuickCheckHotkey      string         `json:"quickCheckHotkey,omitempty"`
	GroundCheckHotkey     string         `json:"groundCheckHotkey"`
	League                string         `json:"league"`
	Leagues               []trade.League `json:"leagues,omitempty"`
	DisplayCurrency       string         `json:"displayCurrency"`
	ModTolerancePercent   float64        `json:"modTolerancePercent"`
	ModToleranceMode      string         `json:"modToleranceMode"`
	SmartPreselectMods    bool           `json:"smartPreselectMods"`
	CatalogRefreshMinutes int            `json:"catalogRefreshMinutes"`
	CatalogEntries        int            `json:"catalogEntries"`
	CatalogSource         string         `json:"catalogSource,omitempty"`
	CatalogUpdatedAt      string         `json:"catalogUpdatedAt,omitempty"`
	TradeStatsCount       int            `json:"tradeStatsCount"`
	TradeItemsCount       int            `json:"tradeItemsCount"`
	TradeUpdatedAt        string         `json:"tradeUpdatedAt,omitempty"`
	TradeSessionRequired  bool           `json:"tradeSessionRequired"`
	ConfigPath            string         `json:"configPath"`
}

type lootFilterStatePayload struct {
	League           string                        `json:"league"`
	CatalogCount     int                           `json:"catalogCount"`
	ExaltedPerDivine float64                       `json:"exaltedPerDivine"`
	CategoryGroups   []string                      `json:"categoryGroups"`
	Themes           []lootfilter.FilterTheme      `json:"themes"`
	Config           lootfilter.Config             `json:"config"`
	Status           lootfilter.Status             `json:"status"`
	Discovered       []lootfilter.DiscoveredFilter `json:"discovered"`
	NeverSinkPresets []lootfilter.NeverSinkPreset  `json:"neversinkPresets"`
	Items            []lootfilter.ClassifiedItem   `json:"items"`
}

// OverlayBindings exposes lightweight state queries and actions to the frontend UI.
type OverlayBindings struct {
	appCtx                context.Context
	svc                   *overlay.Service
	lootFilter            *lootfilter.Manager
	lootFilterInitErr     error
	configPath            string
	onStatusChanged       func()
	onLeagueChanged       func()
	triggerCatalogRefresh func()
	triggerTradeSync      func()
}

// Status returns the current overlay runtime status and persisted settings for the Settings window.
func (b *OverlayBindings) Status() statusPayload {
	cfg := b.svc.Config()
	count, updatedAt, source := b.svc.CatalogStatus()
	updatedStr := ""
	if !updatedAt.IsZero() {
		updatedStr = updatedAt.UTC().Format(time.RFC3339)
	}

	tradeStatus := b.svc.TradeMetadataStatus()
	tradeUpdatedStr := ""
	if !tradeStatus.UpdatedAt.IsZero() {
		tradeUpdatedStr = tradeStatus.UpdatedAt.UTC().Format(time.RFC3339)
	}

	return statusPayload{
		Paused:                b.svc.IsPaused(),
		UnifiedHotkey:         cfg.UnifiedHotkey,
		QuickCheckHotkey:      cfg.QuickCheckHotkey,
		GroundCheckHotkey:     cfg.GroundCheckHotkey,
		League:                cfg.League,
		Leagues:               tradeStatus.Leagues,
		DisplayCurrency:       cfg.DisplayCurrency,
		ModTolerancePercent:   cfg.ModTolerancePercent,
		ModToleranceMode:      cfg.ModToleranceMode,
		SmartPreselectMods:    cfg.SmartPreselectMods,
		CatalogRefreshMinutes: cfg.CatalogRefreshMinutes,
		CatalogEntries:        count,
		CatalogSource:         source,
		CatalogUpdatedAt:      updatedStr,
		TradeStatsCount:       tradeStatus.StatsCount,
		TradeItemsCount:       tradeStatus.ItemsCount,
		TradeUpdatedAt:        tradeUpdatedStr,
		TradeSessionRequired:  tradeStatus.SessionRequired,
		ConfigPath:            b.configPath,
	}
}

// UpdateSettings validates, live-applies (including OS hotkey re-registration and live
// Price Catalog interval updates), and persists Settings window changes.
func (b *OverlayBindings) UpdateSettings(update overlay.SettingsUpdate) (statusPayload, error) {
	res, err := b.svc.UpdateSettings(update)
	if err != nil {
		return statusPayload{}, err
	}
	if b.onStatusChanged != nil {
		b.onStatusChanged()
	}
	if res.LeagueChanged {
		if b.onLeagueChanged != nil {
			b.onLeagueChanged()
		}
		if b.triggerCatalogRefresh != nil {
			b.triggerCatalogRefresh()
		}
		if b.triggerTradeSync != nil {
			b.triggerTradeSync()
		}
	}
	return b.Status(), nil
}

// RefreshCatalog triggers an on-demand Price Catalog refresh for the active league.
func (b *OverlayBindings) RefreshCatalog() {
	if b.triggerCatalogRefresh != nil {
		b.triggerCatalogRefresh()
	}
}

// CloseGearPanel hides the Gear Check Panel and restores focus to Path of Exile 2 when requested.
func (b *OverlayBindings) CloseGearPanel(restoreFocus bool) {
	if err := b.svc.CloseGearPanel(restoreFocus); err != nil {
		log.Printf("close gear panel: %v", err)
	}
}

// OpenTradeBrowser shows and focuses the embedded WebView2 Trade Browser window.
func (b *OverlayBindings) OpenTradeBrowser() error {
	return b.svc.OpenTradeBrowser()
}

// SyncTradeMetadata triggers a Trade2 static metadata sync through the Trade Session transport.
func (b *OverlayBindings) SyncTradeMetadata() {
	if b.triggerTradeSync != nil {
		b.triggerTradeSync()
	}
}

// SetHotkeySuspended temporarily suspends OS global hotkeys while Settings records a new shortcut.
func (b *OverlayBindings) SetHotkeySuspended(suspended bool) error {
	return b.svc.SetHotkeySuspended(suspended)
}

// SearchGear runs an explicit live Official Trade2 search from Gear Check Panel and returns
// a cleaned Listing Summary converted into the player's Display Currency.
func (b *OverlayBindings) SearchGear(input trade.GearSearchInput) (trade.ListingSummary, error) {
	parent := b.appCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()

	summary, err := b.svc.SearchGear(ctx, input)
	if b.onStatusChanged != nil && (err == nil || trade.IsSessionRequired(err)) {
		b.onStatusChanged()
	}
	return summary, err
}

// OpenTradeWebURL opens the exact Official PoE2 Trade Web search URL in the user's default browser.
func (b *OverlayBindings) OpenTradeWebURL(rawURL string) error {
	return b.svc.OpenTradeWebURL(rawURL)
}

func (b *OverlayBindings) requireLootFilter() (*lootfilter.Manager, error) {
	if b.lootFilter != nil {
		return b.lootFilter, nil
	}
	if b.lootFilterInitErr != nil {
		return nil, fmt.Errorf("dynamic loot filter unavailable: %w", b.lootFilterInitErr)
	}
	return nil, fmt.Errorf("dynamic loot filter manager is not initialized")
}

// GetLootFilterState returns the current global Dynamic Loot Filter config, export status,
// discovered read-only base filters, NeverSink preset cache metadata, and active-league items.
func (b *OverlayBindings) GetLootFilterState() (lootFilterStatePayload, error) {
	mgr, err := b.requireLootFilter()
	if err != nil {
		return lootFilterStatePayload{}, err
	}
	cfg := mgr.Config()
	snap := b.svc.CatalogSnapshot()
	league := b.svc.Config().League
	if strings.TrimSpace(snap.League) == "" {
		snap.League = league
	}
	discovered, _ := mgr.DiscoverSources()
	if discovered == nil {
		discovered = []lootfilter.DiscoveredFilter{}
	}
	presets := mgr.ListNeverSinkPresets()
	if presets == nil {
		presets = []lootfilter.NeverSinkPreset{}
	}
	classified := lootfilter.Classify(cfg, snap)
	items := classified.Items
	if items == nil {
		items = []lootfilter.ClassifiedItem{}
	}

	categoryGroups := make([]string, len(catalog.AllFilterCategoryGroups))
	copy(categoryGroups, catalog.AllFilterCategoryGroups)

	return lootFilterStatePayload{
		League:           league,
		CatalogCount:     len(snap.Entries),
		ExaltedPerDivine: snap.Rates.ExaltedPerDivine,
		CategoryGroups:   categoryGroups,
		Themes:           lootfilter.BuiltInThemes(),
		Config:           cfg,
		Status:           mgr.Status(),
		Discovered:       discovered,
		NeverSinkPresets: presets,
		Items:            items,
	}, nil
}

// SaveLootFilterConfig validates and persists Dynamic Loot Filter settings atomically to lootfilter.json.
func (b *OverlayBindings) SaveLootFilterConfig(cfg lootfilter.Config) (lootFilterStatePayload, error) {
	mgr, err := b.requireLootFilter()
	if err != nil {
		return lootFilterStatePayload{}, err
	}
	if _, err := mgr.SaveConfig(cfg); err != nil {
		return lootFilterStatePayload{}, err
	}
	return b.GetLootFilterState()
}

// DownloadNeverSinkPreset downloads and caches an official NeverSink PoE2 strictness preset over HTTPS.
func (b *OverlayBindings) DownloadNeverSinkPreset(presetID string) (lootFilterStatePayload, error) {
	mgr, err := b.requireLootFilter()
	if err != nil {
		return lootFilterStatePayload{}, err
	}
	parent := b.appCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()

	if _, err := mgr.DownloadNeverSinkPreset(ctx, presetID); err != nil {
		return lootFilterStatePayload{}, err
	}
	return b.GetLootFilterState()
}

// SyncLootFilter compiles and atomically exports LuuVongDao_Dynamic.filter against the active league snapshot.
func (b *OverlayBindings) SyncLootFilter() (lootFilterStatePayload, error) {
	mgr, err := b.requireLootFilter()
	if err != nil {
		return lootFilterStatePayload{}, err
	}
	parent := b.appCtx
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()

	snap := b.svc.CatalogSnapshot()
	if strings.TrimSpace(snap.League) == "" {
		snap.League = b.svc.Config().League
	}
	if _, err := mgr.SyncAndExport(ctx, snap); err != nil {
		return lootFilterStatePayload{}, err
	}
	return b.GetLootFilterState()
}

// ResetLootFilterDefaults restores the 5 Economy Tiers to the signature Obsidian & Gold palette
// while preserving Base Filter source, Tier Overrides, and Custom Rules.
func (b *OverlayBindings) ResetLootFilterDefaults() (lootFilterStatePayload, error) {
	mgr, err := b.requireLootFilter()
	if err != nil {
		return lootFilterStatePayload{}, err
	}
	if _, err := mgr.ResetDefaultPalette(); err != nil {
		return lootFilterStatePayload{}, err
	}
	return b.GetLootFilterState()
}

const maxCopyTextBytes = 4096

// CopyText copies a short plain-text string (such as the generated .filter output path)
// to the Windows clipboard, rejecting empty, NUL-containing, or oversized inputs.
func (b *OverlayBindings) CopyText(text string) error {
	if text == "" {
		return fmt.Errorf("text to copy cannot be empty")
	}
	if len(text) > maxCopyTextBytes {
		return fmt.Errorf("text exceeds maximum clipboard copy length (%d bytes)", maxCopyTextBytes)
	}
	if strings.ContainsRune(text, '\x00') {
		return fmt.Errorf("text contains invalid NUL byte")
	}
	return (win32.ClipboardAdapter{}).WriteText(text)
}

type wailsHotkeyRegistrar struct {
	app *application.App
}

func (r wailsHotkeyRegistrar) Register(accelerator string, onTrigger func()) error {
	return r.app.GlobalShortcut.Register(accelerator, onTrigger)
}

func (r wailsHotkeyRegistrar) Unregister(accelerator string) error {
	return r.app.GlobalShortcut.Unregister(accelerator)
}

type wailsDesktop struct {
	mu            sync.Mutex
	tooltipWindow *application.WebviewWindow
	gearWindow    *application.WebviewWindow
	tradeWindow   *application.WebviewWindow
}

func (d *wailsDesktop) ForegroundWindow() uintptr {
	return win32.ForegroundWindow()
}

func (d *wailsDesktop) CursorPos() (overlay.Point, error) {
	x, y, err := win32.CursorPos()
	return overlay.Point{X: x, Y: y}, err
}

func (d *wailsDesktop) MonitorAt(pt overlay.Point) (overlay.MonitorInfo, error) {
	l, t, r, b, scale, err := win32.MonitorAt(pt.X, pt.Y)
	return overlay.MonitorInfo{
		WorkArea: overlay.Rect{Left: l, Top: t, Right: r, Bottom: b},
		DPIScale: scale,
	}, err
}

// dispatchWindowEvent sends an internal overlay event directly to targetWin only.
// Never broadcast internal state (Windows config paths, copied clipboard Item Snapshots)
// with app.Event.Emit / win.EmitEvent because Wails v3 broadcasts to every runtime-ready
// window, including the external Trade Browser window loading pathofexile.com / OAuth pages.
func dispatchWindowEvent(targetWin *application.WebviewWindow, name string, data any) {
	if targetWin == nil {
		return
	}
	targetWin.DispatchWailsEvent(&application.CustomEvent{
		Name:   name,
		Data:   data,
		Sender: targetWin.Name(),
	})
}

func (d *wailsDesktop) ShowTooltip(pos overlay.Point, size overlay.Size, payload overlay.TooltipPayload) error {
	d.mu.Lock()
	win := d.tooltipWindow
	d.mu.Unlock()
	if win == nil {
		return fmt.Errorf("tooltip window not initialized")
	}

	// Marshal Win32 and Wails window mutations onto the UI thread asynchronously so
	// background goroutines never block waiting on the UI thread while holding displayMu.
	application.InvokeAsync(func() {
		dispatchWindowEvent(win, eventTooltipUpdate, payload)
		win.SetPhysicalBounds(application.Rect{
			X:      pos.X,
			Y:      pos.Y,
			Width:  size.Width,
			Height: size.Height,
		})
		if hwnd := uintptr(win.NativeWindow()); hwnd != 0 {
			if err := win32.ShowNoActivate(hwnd); err != nil {
				log.Printf("show tooltip: %v", err)
			}
			return
		}
		// Fallback only if native HWND is not yet attached.
		win.Show()
	})
	return nil
}

func (d *wailsDesktop) HideTooltip() error {
	d.mu.Lock()
	win := d.tooltipWindow
	d.mu.Unlock()
	if win == nil {
		return nil
	}
	application.InvokeAsync(func() {
		dispatchWindowEvent(win, eventTooltipHide, nil)
		if hwnd := uintptr(win.NativeWindow()); hwnd != 0 {
			_ = win32.HideWindow(hwnd)
			return
		}
		win.Hide()
	})
	return nil
}

func (d *wailsDesktop) ShowGearPanel(pos overlay.Point, size overlay.Size, payload overlay.GearCheckPayload) error {
	d.mu.Lock()
	win := d.gearWindow
	d.mu.Unlock()
	if win == nil {
		return fmt.Errorf("gear check window not initialized")
	}

	application.InvokeAsync(func() {
		dispatchWindowEvent(win, eventGearUpdate, payload)
		win.SetPhysicalBounds(application.Rect{
			X:      pos.X,
			Y:      pos.Y,
			Width:  size.Width,
			Height: size.Height,
		})
		win.Show()
		win.Focus()
	})
	return nil
}

func (d *wailsDesktop) HideGearPanel(restoreHWND uintptr) error {
	d.mu.Lock()
	win := d.gearWindow
	d.mu.Unlock()
	if win == nil {
		return nil
	}
	application.InvokeAsync(func() {
		dispatchWindowEvent(win, eventGearHide, nil)
		// Restore foreground focus BEFORE hiding so Windows does not transfer foreground ownership
		// to an unrelated background window and lock out SetForegroundWindow.
		if restoreHWND != 0 {
			_ = win32.RestoreForegroundWindow(restoreHWND)
		}
		win.Hide()
	})
	return nil
}

func (d *wailsDesktop) OpenTradeBrowser() error {
	d.mu.Lock()
	win := d.tradeWindow
	d.mu.Unlock()
	if win == nil {
		return fmt.Errorf("trade browser window not initialized")
	}
	application.InvokeAsync(func() {
		if win.IsMinimised() {
			win.UnMinimise()
		}
		win.Show()
		win.Focus()
	})
	return nil
}

func (d *wailsDesktop) OpenExternalURL(rawURL string) error {
	trimmed := strings.TrimSpace(rawURL)
	if !trade.IsOfficialTradeWebURL(trimmed) {
		return fmt.Errorf("refusing to open non-official trade url %q", rawURL)
	}
	current := application.Get()
	if current == nil {
		return fmt.Errorf("wails application is not initialized")
	}
	return current.Browser.OpenURL(trimmed)
}

func (d *wailsDesktop) evalTradeJS(js string) error {
	d.mu.Lock()
	win := d.tradeWindow
	d.mu.Unlock()
	if win == nil {
		return fmt.Errorf("trade browser window not initialized")
	}
	win.ExecJS(js)
	return nil
}

func main() {
	// Step 1: Initialize config store, poe.ninja -> poe2scout fallback Price Catalog,
	// WebView2 Trade Session metadata service, and overlay service.
	store, err := config.NewStore("")
	if err != nil {
		log.Fatalf("init config store: %v", err)
	}

	appDataDir := filepath.Dir(store.Path())
	catalogProvider := catalog.NewFallbackProvider(
		catalog.NewPoeNinjaClient(nil, ""),
		catalog.NewPoe2ScoutClient(nil, ""),
	)
	priceCatalog := catalog.NewService(appDataDir, catalogProvider, nil)

	desktop := &wailsDesktop{}
	tradeBridge := trade.NewWebViewBridge(desktop.evalTradeJS)
	// Wrap the WebView2 Trade Session transport with dynamic X-Rate-Limit / Retry-After pacing
	// so both metadata sync and Gear Check searches respect Official Trade2 rate limits.
	tradeTransport := trade.NewRateLimitedTransport(tradeBridge, nil)
	tradeMeta := trade.NewMetadataService(appDataDir, tradeTransport, nil)

	svc, err := overlay.NewService(store, win32.ClipboardAdapter{}, desktop, overlay.RealClock(), priceCatalog, tradeMeta)
	if err != nil {
		log.Fatalf("init overlay service: %v", err)
	}

	distFS, err := fs.Sub(frontendAssets, "frontend/dist")
	if err != nil {
		log.Fatalf("embed frontend/dist: %v", err)
	}

	appCtx, cancelApp := context.WithCancel(context.Background())
	bindings := &OverlayBindings{appCtx: appCtx, svc: svc, configPath: store.Path()}

	var (
		tradeDebounceMu    sync.Mutex
		tradeDebounceTimer *time.Timer
	)
	stopTradeDebounce := func() {
		tradeDebounceMu.Lock()
		if tradeDebounceTimer != nil {
			tradeDebounceTimer.Stop()
			tradeDebounceTimer = nil
		}
		tradeDebounceMu.Unlock()
	}

	// Step 2: Configure Wails v3 application lifecycle, persistent WebView2 profile for
	// Trade Session cookies across restarts, and RawMessageHandler for Trade2 RPC replies.
	app := application.New(application.Options{
		Name:        "Lưu Vong Đạo Overlay",
		Description: "Lightweight Windows price-check overlay for Path of Exile 2",
		Icon:        assets.TrayIconPNG(),
		Services: []application.Service{
			application.NewService(bindings),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(distFS),
		},
		Windows: application.WindowsOptions{
			// Persist WebView2 cookies and login state under %APPDATA%\luu-vong-dao-ovl\webview2
			// so players stay signed in across app restarts without extracting POESESSID (ADR 0003).
			WebviewUserDataPath: filepath.Join(appDataDir, "webview2"),
		},
		RawMessageHandler: func(window application.Window, message string, originInfo *application.OriginInfo) {
			if window == nil || originInfo == nil {
				return
			}
			tradeBridge.HandleRawMessage(window.Name(), originInfo.Origin, originInfo.TopOrigin, message)
		},
		OnShutdown: func() {
			cancelApp()
			stopTradeDebounce()
			if current := application.Get(); current != nil {
				_ = current.GlobalShortcut.UnregisterAll()
			}
			svc.Close()
		},
	})

	cfg := svc.Config()

	// Step 3: Create the frameless, non-activating Quick Check Tooltip window off-screen
	// so WebView2 keeps its surface active, then hide only the HWND after navigation completes.
	tooltipWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:              "quick-check-tooltip",
		Title:             "Quick Check Tooltip",
		InitialPosition:   application.WindowXY,
		X:                 -32000,
		Y:                 -32000,
		Width:             cfg.TooltipWidth,
		Height:            cfg.TooltipHeight,
		Frameless:         true,
		AlwaysOnTop:       true,
		Hidden:            false,
		IgnoreMouseEvents: true,
		DisableResize:     true,
		BackgroundType:    application.BackgroundTypeTransparent,
		BackgroundColour:  application.NewRGBA(0, 0, 0, 0),
		URL:               "/?view=tooltip",
		Windows: application.WindowsWindow{
			HiddenOnTaskbar:                   true,
			DisableFramelessWindowDecorations: true,
			ExStyle:                           win32.TooltipExStyle(),
		},
	})
	tooltipWin.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			if hwnd := uintptr(tooltipWin.NativeWindow()); hwnd != 0 {
				_ = win32.ApplyTooltipStyles(hwnd)
				if !svc.IsTooltipVisible() {
					_ = win32.HideWindow(hwnd)
				}
			}
		})
	})
	desktop.mu.Lock()
	desktop.tooltipWindow = tooltipWin
	desktop.mu.Unlock()

	// Step 3b: Create the separate interactive Gear Check Panel window (hidden until Rare/Magic gear is checked).
	gearWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:          "gear-check-panel",
		Title:         "Gear Check",
		Width:         cfg.GearPanelWidth,
		Height:        cfg.GearPanelHeight,
		Frameless:     true,
		AlwaysOnTop:   true,
		Hidden:        true,
		DisableResize: false,
		URL:           "/?view=gear",
		Windows: application.WindowsWindow{
			HiddenOnTaskbar: true,
		},
	})
	gearWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		_ = svc.CloseGearPanel(true)
	})
	gearWin.OnWindowEvent(events.Windows.WindowInactive, func(*application.WindowEvent) {
		// Use WindowInactive (not WindowLostFocus, which also fires on WM_KILLFOCUS into WebView2)
		// so clicking outside closes the panel without closing on internal checkbox/input clicks.
		_ = svc.CloseGearPanel(false)
	})
	desktop.mu.Lock()
	desktop.gearWindow = gearWin
	desktop.mu.Unlock()

	// Step 4: Create the hidden Settings window (hides back to tray on close).
	settingsWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:   "settings",
		Title:  "Lưu Vong Đạo Overlay — Settings",
		Width:  560,
		Height: 640,
		Hidden: true,
		URL:    "/?view=settings",
	})
	settingsWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		// Always resume global hotkeys if the player closes Settings mid-recording.
		if err := svc.SetHotkeySuspended(false); err != nil {
			log.Printf("restore hotkeys on settings close: %v", err)
		}
		settingsWin.Hide()
	})
	// Step 4c: Create the dedicated hidden Dynamic Loot Filter window (opened from System Tray).
	lootFilterWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:   "loot-filter",
		Title:  "Lưu Vong Đạo Overlay — Dynamic Loot Filter",
		Width:  900,
		Height: 740,
		Hidden: true,
		URL:    "/?view=loot-filter",
	})
	lootFilterWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		lootFilterWin.Hide()
	})

	// Serialize Loot Filter UI pushes so concurrent triggers (e.g., catalog refresh
	// followed immediately by SetOnExported) never deliver a stale pre-export
	// snapshot after a newer export timestamp or error.
	var emitLootFilterMu sync.Mutex
	emitLootFilter := func() {
		emitLootFilterMu.Lock()
		defer emitLootFilterMu.Unlock()

		state, err := bindings.GetLootFilterState()
		if err != nil {
			return
		}
		application.InvokeAsync(func() {
			// Single-window dispatch only (never app.Event.Emit) so internal paths/config
			// are never broadcast to the external Trade Browser window.
			dispatchWindowEvent(lootFilterWin, eventLootFilterUpdate, state)
		})
	}
	bindings.onLeagueChanged = func() {
		go emitLootFilter()
	}

	emitStatus := func() {
		status := bindings.Status()
		application.InvokeAsync(func() {
			dispatchWindowEvent(settingsWin, eventStatusUpdate, status)
		})
	}
	bindings.onStatusChanged = emitStatus

	// Step 4b: Create the hidden embedded WebView2 Trade Browser window pointing to official PoE2 Trade.
	// Closing the window only hides it so the Trade Session and cookies remain active in memory and on disk.
	// Explicitly deny sensitive browser permissions because Wails v3 grants all permissions by default
	// when the Permissions map is empty — critical for a window that loads external web pages/OAuth flows.
	tradeWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:   trade.TradeBrowserWindowName,
		Title:  "Path of Exile 2 — Trade Browser",
		Width:  1100,
		Height: 780,
		Hidden: true,
		URL:    trade.OfficialTradeURL,
		Permissions: map[application.PermissionType]application.Permission{
			application.PermissionCamera:        application.PermissionDeny,
			application.PermissionMicrophone:    application.PermissionDeny,
			application.PermissionGeolocation:   application.PermissionDeny,
			application.PermissionNotifications: application.PermissionDeny,
			application.PermissionClipboardRead: application.PermissionDeny,
		},
	})
	tradeWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		tradeWin.Hide()
	})
	desktop.mu.Lock()
	desktop.tradeWindow = tradeWin
	desktop.mu.Unlock()

	// Attach the lazy pure-Go Win32 GDI + Windows.Media.Ocr Ground Check engine (0 MB RAM until invoked;
	// shut down cleanly when svc.Close() runs on app exit).
	svc.SetGroundOCR(ocr.NewEngine(win32.ScreenCapturer{}, ocr.NewWinRTRecognizer()))

	// Initialize the self-contained Dynamic Loot Filter manager and hook background atomic
	// filter regeneration into Price Catalog syncs (non-blocking, preserves Tier Overrides).
	if lfStore, err := lootfilter.NewStore(""); err != nil {
		bindings.lootFilterInitErr = err
		log.Printf("init lootfilter store: %v", err)
	} else if nsDownloader, err := lootfilter.NewNeverSinkDownloader("", nil); err != nil {
		bindings.lootFilterInitErr = err
		log.Printf("init neversink downloader: %v", err)
	} else if lfMgr, err := lootfilter.NewManager(lfStore, nsDownloader, "", "", nil); err != nil {
		bindings.lootFilterInitErr = err
		log.Printf("init lootfilter manager: %v", err)
	} else {
		bindings.lootFilter = lfMgr
		lfMgr.SetOnExported(func(st lootfilter.Status) {
			if st.LastError != "" {
				log.Printf("dynamic loot filter export failed: %s", st.LastError)
			} else {
				log.Printf("dynamic loot filter exported: path=%q league=%q base=%q", st.OutputPath, st.LastLeague, st.LastBaseSource)
			}
			go emitLootFilter()
		})
		svc.SetCatalogSyncHook(func(ctx context.Context, snap catalog.Snapshot) {
			lfMgr.OnCatalogRefreshed(ctx, snap)
		})
	}

	// Wire OS global shortcut registration into overlay.Service so live rebinding from
	// Settings and Pause/Resume stay synchronized with the active hotkeys.
	svc.SetHotkeyRegistrar(
		wailsHotkeyRegistrar{app: app},
		func() {
			go func() {
				ctx, cancel := context.WithTimeout(appCtx, 1*time.Second)
				defer cancel()
				if err := svc.HandleUnifiedHotkey(ctx); err != nil {
					log.Printf("unified hotkey error: %v", err)
				}
			}()
		},
		func() {
			go func() {
				ctx, cancel := context.WithTimeout(appCtx, 1*time.Second)
				defer cancel()
				if err := svc.HandleQuickCheckHotkey(ctx); err != nil {
					log.Printf("quick check hotkey error: %v", err)
				}
			}()
		},
		func() {
			go func() {
				// Allow 5s to accommodate ~400ms first-run WinRT worker cold start while
				// warm calls complete in ~50-80ms.
				ctx, cancel := context.WithTimeout(appCtx, 5*time.Second)
				defer cancel()
				if err := svc.HandleGroundCheckHotkey(ctx); err != nil {
					log.Printf("ground check hotkey error: %v", err)
				}
			}()
		},
	)

	// Step 5: Wire System Tray menu (Pause/Resume, Refresh Price Catalog, Settings, Quit).
	tray := app.SystemTray.New()
	tray.SetIcon(assets.TrayIconPNG())
	tray.SetTooltip("Lưu Vong Đạo Overlay")

	trayMenu := app.NewMenu()
	pauseItem := trayMenu.Add("Pause Hotkeys")
	pauseItem.OnClick(func(*application.Context) {
		paused, err := svc.TogglePaused()
		if err != nil {
			log.Printf("toggle pause: %v", err)
		}
		if paused {
			pauseItem.SetLabel("Resume Hotkeys")
			tray.SetTooltip("Lưu Vong Đạo Overlay (Paused)")
		} else {
			pauseItem.SetLabel("Pause Hotkeys")
			tray.SetTooltip("Lưu Vong Đạo Overlay")
		}
		trayMenu.Update()
		emitStatus()
	})

	refreshItem := trayMenu.Add("Refresh Price Catalog")
	var (
		refreshing     atomic.Bool
		refreshPending atomic.Bool
	)
	// Re-read refreshing inside the UI-thread callback so earlyDispatch ordering on startup
	// can never leave the menu item stuck disabled after a fast failure.
	syncRefreshMenuItem := func() {
		application.InvokeAsync(func() {
			if refreshing.Load() {
				refreshItem.SetLabel("Refreshing Price Catalog...")
				refreshItem.SetEnabled(false)
			} else {
				refreshItem.SetLabel("Refresh Price Catalog")
				refreshItem.SetEnabled(true)
			}
			trayMenu.Update()
		})
	}
	var triggerCatalogRefresh func()
	triggerCatalogRefresh = func() {
		// Coalesce overlapping triggers (e.g. switching leagues during an in-flight sync)
		// so the newly selected league is always fetched once the active request returns.
		refreshPending.Store(true)
		if !refreshing.CompareAndSwap(false, true) {
			return
		}
		syncRefreshMenuItem()

		go func() {
			defer func() {
				refreshing.Store(false)
				syncRefreshMenuItem()
				if refreshPending.Load() && appCtx.Err() == nil {
					triggerCatalogRefresh()
				}
			}()

			for refreshPending.Swap(false) {
				if appCtx.Err() != nil {
					return
				}
				ctx, cancel := context.WithTimeout(appCtx, 30*time.Second)
				snap, err := svc.RefreshCatalog(ctx)
				cancel()
				if err != nil {
					log.Printf("refresh price catalog: %v", err)
					continue
				}
				log.Printf("price catalog synced: source=%q league=%q entries=%d", snap.Source, snap.League, len(snap.Entries))
				emitStatus()
				go emitLootFilter()
			}
		}()
	}
	refreshItem.OnClick(func(*application.Context) {
		triggerCatalogRefresh()
	})
	bindings.triggerCatalogRefresh = triggerCatalogRefresh

	syncTradeItem := trayMenu.Add("Sync Trade Metadata")
	var (
		syncingTrade     atomic.Bool
		tradeSyncPending atomic.Bool
		tradeReadyOnce   sync.Once
	)
	syncTradeMenuItem := func() {
		application.InvokeAsync(func() {
			if syncingTrade.Load() {
				syncTradeItem.SetLabel("Syncing Trade Metadata...")
				syncTradeItem.SetEnabled(false)
			} else {
				syncTradeItem.SetLabel("Sync Trade Metadata")
				syncTradeItem.SetEnabled(true)
			}
			trayMenu.Update()
		})
	}
	var triggerTradeMetadataSync func()
	triggerTradeMetadataSync = func() {
		tradeSyncPending.Store(true)
		if !syncingTrade.CompareAndSwap(false, true) {
			return
		}
		syncTradeMenuItem()

		go func() {
			defer func() {
				syncingTrade.Store(false)
				syncTradeMenuItem()
				if tradeSyncPending.Load() && appCtx.Err() == nil {
					triggerTradeMetadataSync()
				}
			}()

			for tradeSyncPending.Swap(false) {
				if appCtx.Err() != nil {
					return
				}
				ctx, cancel := context.WithTimeout(appCtx, 30*time.Second)
				snap, err := svc.SyncTradeMetadata(ctx)
				cancel()
				if err != nil {
					if trade.IsSessionRequired(err) {
						log.Printf("trade metadata sync requires sign-in via Trade Browser: %v", err)
					} else {
						log.Printf("sync trade metadata: %v", err)
					}
					emitStatus()
					continue
				}
				log.Printf("trade2 metadata synced: leagues=%d stats=%d items=%d", len(snap.Leagues), len(snap.Stats), len(snap.Items))
				emitStatus()
			}
		}()
	}
	syncTradeItem.OnClick(func(*application.Context) {
		triggerTradeMetadataSync()
	})
	bindings.triggerTradeSync = triggerTradeMetadataSync

	// Wails v3 queues ExecJS calls until a window reports "wails:runtime:ready". Because the
	// Trade Browser loads external https://www.pathofexile.com/trade2 (without @wailsio/runtime),
	// mark it ready once on initial WebViewNavigationCompleted, then trailing-debounce auto-sync
	// so multi-hop Cloudflare/OAuth redirects settle before firing one metadata sync.
	tradeWin.OnWindowEvent(events.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		tradeReadyOnce.Do(func() {
			go func() {
				tradeWin.HandleMessage("wails:runtime:ready")
				tradeBridge.MarkReady()
			}()
		})

		metaStatus := svc.TradeMetadataStatus()
		if metaStatus.StatsCount > 0 && !metaStatus.SessionRequired {
			return
		}

		tradeDebounceMu.Lock()
		if tradeDebounceTimer != nil {
			tradeDebounceTimer.Stop()
		}
		tradeDebounceTimer = time.AfterFunc(1*time.Second, func() {
			if appCtx.Err() != nil {
				return
			}
			st := svc.TradeMetadataStatus()
			if st.StatsCount == 0 || st.SessionRequired {
				triggerTradeMetadataSync()
			}
		})
		tradeDebounceMu.Unlock()
	})

	trayMenu.Add("Open Trade Browser...").OnClick(func(*application.Context) {
		if err := svc.OpenTradeBrowser(); err != nil {
			log.Printf("open trade browser: %v", err)
		}
	})

	trayMenu.Add("Loot Filter...").OnClick(func(*application.Context) {
		go emitLootFilter()
		if lootFilterWin.IsMinimised() {
			lootFilterWin.UnMinimise()
		}
		lootFilterWin.Show()
		lootFilterWin.Focus()
	})
	trayMenu.Add("Settings...").OnClick(func(*application.Context) {
		emitStatus()
		if settingsWin.IsMinimised() {
			settingsWin.UnMinimise()
		}
		settingsWin.Show()
		settingsWin.Focus()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Quit").OnClick(func(*application.Context) {
		app.Quit()
	})
	tray.SetMenu(trayMenu)

	// Register OS global shortcuts only after Wails marks GlobalShortcut started (inside
	// ApplicationStarted) so startup OS conflicts return real errors instead of silently queueing.
	app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if err := svc.RegisterHotkeys(); err != nil {
			log.Printf("register initial hotkeys: %v", err)
		}
	})

	// Start periodic background Price Catalog sync (also handles initial sync when cache is empty/stale).
	svc.StartCatalogSync(appCtx, func(snap catalog.Snapshot, err error) {
		if err != nil {
			log.Printf("periodic price catalog sync failed: %v", err)
			return
		}
		log.Printf("price catalog synced: source=%q league=%q entries=%d", snap.Source, snap.League, len(snap.Entries))
		emitStatus()
		go emitLootFilter()
	})

	if err := app.Run(); err != nil {
		log.Fatalf("run app: %v", err)
	}
}
