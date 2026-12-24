//go:build windows

package win32

import (
	"image"
	"testing"
)

func TestCaptureCursorRegion_WindowsGDISmoke(t *testing.T) {
	vLeft, vTop, vWidth, vHeight := VirtualScreenBounds()
	if vWidth <= 0 || vHeight <= 0 {
		t.Skipf("no active virtual desktop in current session (%dx%d)", vWidth, vHeight)
	}

	cx := vLeft + vWidth/2
	cy := vTop + vHeight/2

	var capturer ScreenCapturer
	raw, err := capturer.CaptureAround(cx, cy, 64, 32)
	if err != nil {
		t.Fatalf("ScreenCapturer.CaptureAround failed: %v", err)
	}
	rgba, ok := raw.(*image.RGBA)
	if !ok {
		t.Fatalf("expected *image.RGBA from ScreenCapturer, got %T", raw)
	}
	if rgba.Bounds().Dx() != 64 || rgba.Bounds().Dy() != 32 {
		t.Fatalf("expected 64x32 capture, got %v", rgba.Bounds())
	}

	// Verify BGRA -> RGBA conversion forced opaque alpha across the entire buffer.
	for i := 3; i < len(rgba.Pix); i += 4 {
		if rgba.Pix[i] != 255 {
			t.Fatalf("expected opaque alpha=255 at byte %d, got %d", i, rgba.Pix[i])
		}
	}
}
