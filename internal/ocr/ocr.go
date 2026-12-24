package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const (
	// DefaultCaptureWidth and DefaultCaptureHeight match the cursor-centered crop
	// size (~420x90px) for single PoE2 ground drop labels.
	DefaultCaptureWidth  = 420
	DefaultCaptureHeight = 90
)

// ErrClosed is returned when Recognize is called after Close.
var ErrClosed = errors.New("ocr recognizer is closed")

// Capturer grabs a screen region centered on physical cursor coordinates (x, y).
// Kept behind a small interface so Windows GDI BitBlt can be mocked in tests or
// swapped for another capture backend without modifying OCR logic.
type Capturer interface {
	CaptureAround(x, y, width, height int) (image.Image, error)
}

// Recognizer extracts text lines from an image via a local OCR engine.
type Recognizer interface {
	Recognize(ctx context.Context, img image.Image) ([]string, error)
	Close() error
}

// Engine coordinates cursor-region capture, adaptive contrast preprocessing,
// local OCR recognition (with polarity fallback), and Price Catalog currency matching.
type Engine struct {
	capturer   Capturer
	recognizer Recognizer
	width      int
	height     int
}

// NewEngine wires capturer and recognizer with default 420x90px cursor capture dimensions.
func NewEngine(capturer Capturer, recognizer Recognizer) *Engine {
	return &Engine{
		capturer:   capturer,
		recognizer: recognizer,
		width:      DefaultCaptureWidth,
		height:     DefaultCaptureHeight,
	}
}

// RecognizeCurrencyAt captures around physical cursor coordinates (x, y), preprocesses the
// label for high-contrast OCR regardless of custom loot filter colors, and matches recognized
// text strictly against eligible currency & league consumable entries in snap.
func (e *Engine) RecognizeCurrencyAt(ctx context.Context, x, y int, snap catalog.Snapshot) (MatchResult, error) {
	if e == nil || e.capturer == nil || e.recognizer == nil {
		return MatchResult{}, fmt.Errorf("ground check OCR engine is not configured")
	}

	rawImg, err := e.capturer.CaptureAround(x, y, e.width, e.height)
	if err != nil {
		return MatchResult{}, fmt.Errorf("capture cursor region: %w", err)
	}
	return e.RecognizeCurrencyFromImage(ctx, rawImg, snap)
}

// RecognizeCurrencyFromImage preprocesses rawImg into polarity-ordered variants, runs OCR on
// the primary variant first, and tries the inverted polarity variant only on a miss.
func (e *Engine) RecognizeCurrencyFromImage(ctx context.Context, rawImg image.Image, snap catalog.Snapshot) (MatchResult, error) {
	if e == nil || e.recognizer == nil {
		return MatchResult{}, fmt.Errorf("ocr recognizer is not configured")
	}
	if rawImg == nil || rawImg.Bounds().Empty() {
		return MatchResult{}, fmt.Errorf("empty capture image")
	}
	// Short-circuit before preprocessing or cold-starting the OCR worker if no catalog entries exist.
	if len(snap.Entries) == 0 {
		return MatchResult{Found: false}, nil
	}

	primary, secondary := PrepareForOCR(rawImg)

	lines, err := e.recognizer.Recognize(ctx, primary)
	if err != nil {
		return MatchResult{}, err
	}
	if res := MatchCurrency(lines, snap); res.Found {
		return res, nil
	}

	// Only run the alternate polarity pass if primary yielded no catalog match and ctx is still live.
	if secondary != nil && ctx.Err() == nil {
		altLines, altErr := e.recognizer.Recognize(ctx, secondary)
		if altErr != nil {
			return MatchResult{}, altErr
		}
		if res := MatchCurrency(altLines, snap); res.Found {
			return res, nil
		}
	}

	return MatchResult{Found: false}, nil
}

// Close shuts down the underlying OCR recognizer cleanly.
func (e *Engine) Close() error {
	if e == nil || e.recognizer == nil {
		return nil
	}
	return e.recognizer.Close()
}
