package overlay_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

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
		timerCh: make(chan *fakeTimer, 8),
		tickCh:  make(chan *fakeTicker, 8),
	}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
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
	if cfg.UnifiedHotkey != config.DefaultUnifiedHotkey {
		t.Fatalf("got hotkey %q, want %q", cfg.UnifiedHotkey, config.DefaultUnifiedHotkey)
	}
	if _, err := os.Stat(store.Path()); err != nil {
		t.Fatalf("expected config file to exist at %s: %v", store.Path(), err)
	}

	// Saving custom settings persists across reloads and clamps unsafe values.
	cfg.UnifiedHotkey = "Alt+D"
	cfg.TooltipTimeoutMs = 2500
	cfg.TooltipDismissRadiusPx = 10 // below minimum; should clamp on save/load
	if err := store.Save(cfg); err != nil {
		t.Fatalf("Save: %v", err)
	}

	reloaded, err := store.Load()
	if err != nil {
		t.Fatalf("Load reloaded: %v", err)
	}
	if reloaded.UnifiedHotkey != "Alt+D" || reloaded.TooltipTimeoutMs != 2500 {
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

	svc, err := overlay.NewService(store, cb, desktop, clk)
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock())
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock())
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

	svc, err := overlay.NewService(store, cb, desktop, clk)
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

	svc, err := overlay.NewService(store, cb, desktop, clk)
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

	svc, err := overlay.NewService(store, cb, desktop, clk)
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
	size := overlay.Size{Width: 320, Height: 112}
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
	if pos.X != 1900-18-320 || pos.Y != 1020-18-112 {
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock())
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

	svc, err := overlay.NewService(store, cb, desktop, newFakeClock())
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

	svc, err := overlay.NewService(store, cb, desktop, clk)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	defer svc.Close()

	if err := svc.HandleUnifiedHotkey(context.Background()); err != nil {
		t.Fatalf("HandleUnifiedHotkey: %v", err)
	}

	call := desktop.lastShow()
	if call.size.Width != 640 || call.size.Height != 224 {
		t.Fatalf("expected 200%% DPI physical size 640x224, got %+v", call.size)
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
