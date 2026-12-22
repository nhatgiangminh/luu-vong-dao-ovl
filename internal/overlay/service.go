package overlay

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
)

const (
	defaultCursorOffsetX  = 18
	defaultCursorOffsetY  = 18
	cursorPollInterval    = 100 * time.Millisecond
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
	Title      string    `json:"title"`
	Subtitle   string    `json:"subtitle"`
	Snapshot   string    `json:"snapshot"`
	CapturedAt time.Time `json:"capturedAt"`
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

// Desktop abstracts cursor/monitor queries and Quick Check Tooltip display.
type Desktop interface {
	CursorPos() (Point, error)
	MonitorAt(pt Point) (MonitorInfo, error)
	ShowTooltip(pos Point, size Size, payload TooltipPayload) error
	HideTooltip() error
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

func (realClock) Now() time.Time                  { return time.Now() }
func (realClock) NewTimer(d time.Duration) Timer  { return realTimer{time.NewTimer(d)} }
func (realClock) NewTicker(d time.Duration) Ticker { return realTicker{time.NewTicker(d)} }

type realTimer struct{ t *time.Timer }

func (r realTimer) C() <-chan time.Time { return r.t.C }
func (r realTimer) Stop() bool          { return r.t.Stop() }

type realTicker struct{ t *time.Ticker }

func (r realTicker) C() <-chan time.Time { return r.t.C }
func (r realTicker) Stop()               { r.t.Stop() }

// Service is the primary application seam coordinating hotkey capture,
// clipboard preservation, and Quick Check Tooltip lifecycle.
type Service struct {
	store     *config.Store
	clipboard Clipboard
	desktop   Desktop
	clock     Clock

	captureMu sync.Mutex
	displayMu sync.Mutex // always acquired before mu to serialize ShowTooltip and HideTooltip

	mu          sync.Mutex
	cfg         config.Config
	paused      bool
	closed      bool
	visible     bool
	generation  uint64
	cancelWatch context.CancelFunc
	wg          sync.WaitGroup
}

// NewService initializes Service and loads persisted user configuration.
func NewService(store *config.Store, clipboard Clipboard, desktop Desktop, clock Clock) (*Service, error) {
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

	return &Service{
		store:     store,
		clipboard: clipboard,
		desktop:   desktop,
		clock:     clock,
		cfg:       cfg,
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

// SetPaused updates paused state and hides any visible tooltip when pausing.
func (s *Service) SetPaused(paused bool) error {
	s.mu.Lock()
	s.paused = paused
	shouldHide := paused && s.visible
	s.mu.Unlock()

	if shouldHide {
		return s.HideTooltip()
	}
	return nil
}

// TogglePaused flips paused state and returns the new value.
func (s *Service) TogglePaused() (bool, error) {
	s.mu.Lock()
	next := !s.paused
	s.mu.Unlock()
	if err := s.SetPaused(next); err != nil {
		return next, err
	}
	return next, nil
}

// HandleUnifiedHotkey captures an Item Snapshot while preserving prior clipboard
// text, then shows the Quick Check Tooltip clamped inside the active monitor.
func (s *Service) HandleUnifiedHotkey(ctx context.Context) error {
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

	// shortcut: v1 restores text clipboard only; non-text clipboard formats (images/files) return ok=false, err=nil
	prevText, hadPrev, readErr := s.clipboard.ReadText()
	if readErr != nil {
		return fmt.Errorf("backup clipboard: %w", readErr)
	}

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
	tooltipSize := Size{
		Width:  scalePx(cfg.TooltipWidth, scale),
		Height: scalePx(cfg.TooltipHeight, scale),
	}
	offset := Point{
		X: scalePx(defaultCursorOffsetX, scale),
		Y: scalePx(defaultCursorOffsetY, scale),
	}
	dismissRadius := scalePx(cfg.TooltipDismissRadiusPx, scale)
	pos := ClampTooltipPosition(cursor, tooltipSize, mon.WorkArea, offset)
	payload := buildTooltipPayload(snapshot, s.clock.Now())

	s.displayMu.Lock()
	s.mu.Lock()
	if s.closed || s.paused {
		s.mu.Unlock()
		s.displayMu.Unlock()
		return restoreErr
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
	s.mu.Unlock()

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

	return restoreErr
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

// Close marks the service closed, hides any active tooltip, and waits for watchers.
func (s *Service) Close() {
	s.displayMu.Lock()
	s.mu.Lock()
	s.closed = true
	if s.cancelWatch != nil {
		s.cancelWatch()
		s.cancelWatch = nil
	}
	wasVisible := s.visible
	s.visible = false
	s.generation++
	s.mu.Unlock()

	if wasVisible {
		_ = s.desktop.HideTooltip()
	}
	s.displayMu.Unlock()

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

func buildTooltipPayload(snapshot string, now time.Time) TooltipPayload {
	title := "Item Snapshot"
	subtitle := "Captured via Unified Hotkey"

	lines := strings.Split(strings.ReplaceAll(snapshot, "\r\n", "\n"), "\n")
	var meaningful []string
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "--------") {
			continue
		}
		if strings.HasPrefix(line, "Item Class:") || strings.HasPrefix(line, "Rarity:") {
			if strings.HasPrefix(line, "Rarity:") {
				subtitle = line
			}
			continue
		}
		meaningful = append(meaningful, line)
		if len(meaningful) >= 2 {
			break
		}
	}
	if len(meaningful) > 0 {
		title = meaningful[0]
	}
	if len(meaningful) > 1 && subtitle == "Captured via Unified Hotkey" {
		subtitle = meaningful[1]
	}

	return TooltipPayload{
		Title:      title,
		Subtitle:   subtitle,
		Snapshot:   snapshot,
		CapturedAt: now,
	}
}
