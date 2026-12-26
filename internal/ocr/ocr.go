package ocr

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/catalog"
)

const (
	// DefaultCaptureWidth and DefaultCaptureHeight define the 100%-DPI baseline cursor crop
	// (560x140px) wide enough to avoid clipping long names or large font labels near edges.
	DefaultCaptureWidth  = 560
	DefaultCaptureHeight = 140

	maxDiagnosticRunes = 48
)

// ErrClosed is returned when Recognize is called after Close.
var ErrClosed = errors.New("ocr recognizer is closed")

// RecognizedLine carries a single OCR text line plus optional pixel BoundingRect coordinates
// within the image passed to RecognizePositioned.
type RecognizedLine struct {
	Text   string  `json:"text"`
	X      float64 `json:"x,omitempty"`
	Y      float64 `json:"y,omitempty"`
	Width  float64 `json:"w,omitempty"`
	Height float64 `json:"h,omitempty"`
	HasBox bool    `json:"hasBox,omitempty"`
}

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

// PositionedRecognizer is an optional extension implemented by OCR engines that also report
// per-line BoundingRect coordinates for cursor-center proximity ranking.
type PositionedRecognizer interface {
	RecognizePositioned(ctx context.Context, img image.Image) ([]RecognizedLine, error)
}

// Engine coordinates DPI-scaled cursor-region capture, adaptive contrast preprocessing,
// local OCR recognition (with polarity fallback and cursor-center ranking), and Price Catalog matching.
type Engine struct {
	capturer   Capturer
	recognizer Recognizer
	width      int
	height     int
}

// NewEngine wires capturer and recognizer with default 560x140px baseline cursor capture dimensions.
func NewEngine(capturer Capturer, recognizer Recognizer) *Engine {
	return &Engine{
		capturer:   capturer,
		recognizer: recognizer,
		width:      DefaultCaptureWidth,
		height:     DefaultCaptureHeight,
	}
}

// RecognizeCurrencyAt captures at 100% DPI around physical cursor coordinates (x, y) and matches
// recognized text strictly against eligible standardized entries in snap.
func (e *Engine) RecognizeCurrencyAt(ctx context.Context, x, y int, snap catalog.Snapshot) (MatchResult, error) {
	return e.RecognizeCurrencyAtWithScale(ctx, x, y, 1.0, snap)
}

// RecognizeCurrencyAtWithScale scales the capture box by monitor dpiScale around physical cursor
// coordinates (x, y), preprocesses for filter-agnostic contrast, and matches against snap.
func (e *Engine) RecognizeCurrencyAtWithScale(ctx context.Context, x, y int, dpiScale float64, snap catalog.Snapshot) (MatchResult, error) {
	if e == nil || e.capturer == nil || e.recognizer == nil {
		return MatchResult{}, fmt.Errorf("ground check OCR engine is not configured")
	}

	// Step 1: Scale baseline capture bounds by monitor DPI (clamping invalid/extreme scales safely).
	if dpiScale <= 0 || math.IsNaN(dpiScale) || math.IsInf(dpiScale, 0) {
		dpiScale = 1.0
	} else if dpiScale > 4.0 {
		dpiScale = 4.0
	}
	w := int(math.Round(float64(e.width) * dpiScale))
	h := int(math.Round(float64(e.height) * dpiScale))

	// Step 2: Capture screen patch centered on the cursor and run OCR matching.
	rawImg, err := e.capturer.CaptureAround(x, y, w, h)
	if err != nil {
		return MatchResult{}, fmt.Errorf("capture cursor region: %w", err)
	}
	return e.RecognizeCurrencyFromImage(ctx, rawImg, snap)
}

// RecognizeCurrencyFromImage preprocesses rawImg into polarity-ordered variants, runs OCR on
// the primary variant first, and tries the inverted polarity variant only on a miss.
// On a miss, DiagnosticText carries the center-most recognized raw text snippet for user feedback.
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

	// Step 1: Build primary and alternate polarity preprocessed 2x grayscale variants.
	primary, secondary := PrepareForOCR(rawImg)

	// Step 2: Run primary polarity pass and match with cursor-center proximity ranking.
	lines, err := e.recognizeLines(ctx, primary)
	if err != nil {
		return MatchResult{}, err
	}
	if res := MatchCurrencyPositioned(lines, primary.Bounds(), snap); res.Found {
		return res, nil
	}
	diag := bestDiagnosticSnippet(lines, primary.Bounds())

	// Step 3: On miss, run alternate polarity pass while ctx is still live.
	if secondary != nil && ctx.Err() == nil {
		altLines, altErr := e.recognizeLines(ctx, secondary)
		if altErr != nil {
			return MatchResult{}, altErr
		}
		if res := MatchCurrencyPositioned(altLines, secondary.Bounds(), snap); res.Found {
			return res, nil
		}
		if altDiag := bestDiagnosticSnippet(altLines, secondary.Bounds()); altDiag != "" {
			if diag == "" || len(altDiag) > len(diag) {
				diag = altDiag
			}
		}
	}

	return MatchResult{Found: false, DiagnosticText: diag}, nil
}

func (e *Engine) recognizeLines(ctx context.Context, img image.Image) ([]RecognizedLine, error) {
	if pr, ok := e.recognizer.(PositionedRecognizer); ok {
		return pr.RecognizePositioned(ctx, img)
	}
	plain, err := e.recognizer.Recognize(ctx, img)
	if err != nil {
		return nil, err
	}
	out := make([]RecognizedLine, 0, len(plain))
	for _, s := range plain {
		out = append(out, RecognizedLine{Text: s})
	}
	return out, nil
}

func bestDiagnosticSnippet(lines []RecognizedLine, bounds image.Rectangle) string {
	ordered := orderLinesByCenter(lines, bounds)
	for _, l := range ordered {
		clean := sanitizeDiagnosticText(l.Text)
		if clean != "" {
			return clean
		}
	}
	return ""
}

func sanitizeDiagnosticText(raw string) string {
	fields := strings.Fields(strings.TrimSpace(raw))
	if len(fields) == 0 {
		return ""
	}
	joined := strings.Join(fields, " ")
	runes := []rune(joined)
	if len(runes) > maxDiagnosticRunes {
		return string(runes[:maxDiagnosticRunes-1]) + "…"
	}
	return joined
}

// Close shuts down the underlying OCR recognizer cleanly.
func (e *Engine) Close() error {
	if e == nil || e.recognizer == nil {
		return nil
	}
	return e.recognizer.Close()
}
