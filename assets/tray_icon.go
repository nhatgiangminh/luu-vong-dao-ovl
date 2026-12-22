package assets

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"sync"
)

var (
	trayOnce sync.Once
	trayPNG  []byte
)

// TrayIconPNG returns a minimal 32x32 PNG icon for the Windows System Tray.
func TrayIconPNG() []byte {
	trayOnce.Do(func() {
		const size = 32
		img := image.NewNRGBA(image.Rect(0, 0, size, size))
		cx, cy := float64(size-1)/2, float64(size-1)/2

		for y := range size {
			for x := range size {
				dx := float64(x) - cx
				dy := float64(y) - cy
				distSq := dx*dx + dy*dy

				switch {
				case distSq <= 10.5*10.5:
					img.SetNRGBA(x, y, color.NRGBA{R: 217, G: 155, B: 56, A: 255}) // warm PoE gold core
				case distSq <= 13.5*13.5:
					img.SetNRGBA(x, y, color.NRGBA{R: 48, G: 32, B: 18, A: 255}) // dark bronze rim
				}
			}
		}

		var buf bytes.Buffer
		_ = png.Encode(&buf, img)
		trayPNG = buf.Bytes()
	})
	return trayPNG
}
