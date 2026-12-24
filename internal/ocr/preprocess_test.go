package ocr

import (
	"image"
	"image/color"
	"testing"
)

func TestPrepareForOCR_AdaptivePolarityAndUpscale(t *testing.T) {
	t.Run("dark background with bright text inverts to dark-on-light primary", func(t *testing.T) {
		// Simulates Obsidian & Gold T2 (#071C1A bg with #5EF2C8 text strip).
		src := image.NewRGBA(image.Rect(0, 0, 200, 60))
		bg := color.RGBA{R: 7, G: 28, B: 26, A: 255}
		fg := color.RGBA{R: 94, G: 242, B: 200, A: 255}
		fillRect(src, src.Bounds(), bg)
		fillRect(src, image.Rect(60, 24, 140, 32), fg)

		primary, secondary := PrepareForOCR(src)
		if primary.Bounds().Dx() != 400 || primary.Bounds().Dy() != 120 {
			t.Fatalf("expected 2x upscale 400x120, got %v", primary.Bounds())
		}
		if secondary.Bounds() != primary.Bounds() {
			t.Fatalf("secondary bounds %v != primary %v", secondary.Bounds(), primary.Bounds())
		}

		// Background corner in primary should now be bright (>= 230), text pixel dark (<= 30).
		bgPix := primary.GrayAt(10, 10).Y
		fgPix := primary.GrayAt(200, 56).Y
		if bgPix < 230 || fgPix > 30 {
			t.Fatalf("expected inverted high-contrast primary (bright bg, dark text), got bg=%d fg=%d", bgPix, fgPix)
		}
		// Secondary should have opposite polarity.
		if secondary.GrayAt(10, 10).Y > 30 {
			t.Fatalf("expected dark background on secondary polarity, got %d", secondary.GrayAt(10, 10).Y)
		}
	})

	t.Run("bright gold plate with dark text keeps normal dark-on-light primary", func(t *testing.T) {
		// Simulates Obsidian & Gold T1 (#F5C642 bg with #0F0C0A text strip).
		src := image.NewRGBA(image.Rect(0, 0, 200, 60))
		bg := color.RGBA{R: 245, G: 198, B: 66, A: 255}
		fg := color.RGBA{R: 15, G: 12, B: 10, A: 255}
		fillRect(src, src.Bounds(), bg)
		fillRect(src, image.Rect(60, 24, 140, 32), fg)

		primary, _ := PrepareForOCR(src)
		bgPix := primary.GrayAt(10, 10).Y
		fgPix := primary.GrayAt(200, 56).Y
		if bgPix < 230 || fgPix > 30 {
			t.Fatalf("expected normal high-contrast primary (bright bg, dark text), got bg=%d fg=%d", bgPix, fgPix)
		}
	})

	t.Run("preserves thin short label text (<2% pixels) alongside a third border/floor luminance", func(t *testing.T) {
		// 420x90 = 37,800 pixels:
		// - 36,000 px bright plate at lum ~180
		// - 1,300 px brighter border at lum ~220
		// - 400 px (~1.06%) dark text strokes at lum ~15
		src := image.NewRGBA(image.Rect(0, 0, 420, 90))
		plate := color.RGBA{R: 180, G: 180, B: 180, A: 255}
		border := color.RGBA{R: 220, G: 220, B: 220, A: 255}
		text := color.RGBA{R: 15, G: 15, B: 15, A: 255}
		fillRect(src, src.Bounds(), plate)
		fillRect(src, image.Rect(0, 0, 420, 4), border)     // 1,680 px brighter border
		fillRect(src, image.Rect(160, 40, 260, 44), text)   // 400 px (~1.06%) thin text

		primary, _ := PrepareForOCR(src)
		platePix := primary.GrayAt(200, 30).Y
		textPix := primary.GrayAt(420, 84).Y
		if platePix < 150 || textPix > 40 {
			t.Fatalf("thin text was clipped away: plate=%d text=%d", platePix, textPix)
		}
	})

	t.Run("handles sub-image with non-zero Bounds().Min", func(t *testing.T) {
		full := image.NewRGBA(image.Rect(0, 0, 100, 60))
		fillRect(full, full.Bounds(), color.RGBA{R: 10, G: 10, B: 10, A: 255})
		fillRect(full, image.Rect(30, 20, 70, 30), color.RGBA{R: 240, G: 240, B: 240, A: 255})
		sub := full.SubImage(image.Rect(20, 10, 80, 50))

		primary, _ := PrepareForOCR(sub)
		if primary.Bounds().Min != (image.Point{X: 0, Y: 0}) || primary.Bounds().Dx() != 120 || primary.Bounds().Dy() != 80 {
			t.Fatalf("expected 0-based 2x upscaled sub-image 120x80, got %v", primary.Bounds())
		}
		// Inside sub-image, (30,20) maps to (10,10) -> 2x (20,20) and must invert to dark text.
		if px := primary.GrayAt(24, 24).Y; px > 40 {
			t.Fatalf("expected inverted dark text from sub-image, got %d", px)
		}
	})

	t.Run("nil or empty image returns empty gray safely", func(t *testing.T) {
		p, s := PrepareForOCR(nil)
		if !p.Bounds().Empty() || !s.Bounds().Empty() {
			t.Fatalf("expected empty bounds for nil input, got %v / %v", p.Bounds(), s.Bounds())
		}
	})
}

func fillRect(img *image.RGBA, r image.Rectangle, c color.RGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetRGBA(x, y, c)
		}
	}
}
