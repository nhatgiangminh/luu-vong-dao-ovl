//go:build windows

package main

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log"
	"sync"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/assets"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/overlay"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/win32"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var frontendAssets embed.FS

const (
	eventTooltipUpdate = "tooltip:update"
	eventTooltipHide   = "tooltip:hide"
	eventStatusUpdate  = "status:update"
)

type statusPayload struct {
	Paused        bool   `json:"paused"`
	UnifiedHotkey string `json:"unifiedHotkey"`
	ConfigPath    string `json:"configPath"`
}

// OverlayBindings exposes lightweight state queries to the frontend UI.
type OverlayBindings struct {
	svc        *overlay.Service
	configPath string
}

// Status returns the current overlay runtime status for the Settings placeholder.
func (b *OverlayBindings) Status() statusPayload {
	return statusPayload{
		Paused:        b.svc.IsPaused(),
		UnifiedHotkey: b.svc.Config().UnifiedHotkey,
		ConfigPath:    b.configPath,
	}
}

type wailsDesktop struct {
	mu            sync.Mutex
	tooltipWindow *application.WebviewWindow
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
		win.EmitEvent(eventTooltipUpdate, payload)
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
		win.EmitEvent(eventTooltipHide)
		if hwnd := uintptr(win.NativeWindow()); hwnd != 0 {
			_ = win32.HideWindow(hwnd)
			return
		}
		win.Hide()
	})
	return nil
}

func main() {
	store, err := config.NewStore("")
	if err != nil {
		log.Fatalf("init config store: %v", err)
	}

	desktop := &wailsDesktop{}
	svc, err := overlay.NewService(store, win32.ClipboardAdapter{}, desktop, overlay.RealClock())
	if err != nil {
		log.Fatalf("init overlay service: %v", err)
	}

	distFS, err := fs.Sub(frontendAssets, "frontend/dist")
	if err != nil {
		log.Fatalf("embed frontend/dist: %v", err)
	}

	bindings := &OverlayBindings{svc: svc, configPath: store.Path()}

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
		OnShutdown: func() {
			if current := application.Get(); current != nil {
				_ = current.GlobalShortcut.UnregisterAll()
			}
			svc.Close()
		},
	})

	cfg := svc.Config()

	// Start visible off-screen so WebView2 keeps its surface active (Hidden: true calls chromium.Hide()),
	// then hide only the HWND once navigation finishes.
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

	settingsWin := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:   "settings",
		Title:  "Lưu Vong Đạo Overlay — Settings",
		Width:  460,
		Height: 300,
		Hidden: true,
		URL:    "/?view=settings",
	})
	settingsWin.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		settingsWin.Hide()
	})

	registerUnifiedHotkey := func() {
		if err := app.GlobalShortcut.Register(cfg.UnifiedHotkey, func() {
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), 1*time.Second)
				defer cancel()
				if err := svc.HandleUnifiedHotkey(ctx); err != nil {
					log.Printf("unified hotkey error: %v", err)
				}
			}()
		}); err != nil {
			log.Printf("register unified hotkey %q: %v", cfg.UnifiedHotkey, err)
		}
	}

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
			if err := app.GlobalShortcut.Unregister(cfg.UnifiedHotkey); err != nil {
				log.Printf("unregister unified hotkey %q: %v", cfg.UnifiedHotkey, err)
			}
			pauseItem.SetLabel("Resume Hotkeys")
			tray.SetTooltip("Lưu Vong Đạo Overlay (Paused)")
		} else {
			registerUnifiedHotkey()
			pauseItem.SetLabel("Pause Hotkeys")
			tray.SetTooltip("Lưu Vong Đạo Overlay")
		}
		trayMenu.Update()
		app.Event.Emit(eventStatusUpdate, bindings.Status())
	})

	trayMenu.Add("Settings...").OnClick(func(*application.Context) {
		settingsWin.EmitEvent(eventStatusUpdate, bindings.Status())
		settingsWin.Show()
		settingsWin.Focus()
	})
	trayMenu.AddSeparator()
	trayMenu.Add("Quit").OnClick(func(*application.Context) {
		app.Quit()
	})
	tray.SetMenu(trayMenu)

	registerUnifiedHotkey()

	if err := app.Run(); err != nil {
		log.Fatalf("run app: %v", err)
	}
}
