package win32

import "image"

// DefaultGroundCaptureWidth and DefaultGroundCaptureHeight define the logical 100%-DPI
// cursor-centered screen region (560x140px) grabbed during on-demand Ground Check OCR.
const (
	DefaultGroundCaptureWidth  = 560
	DefaultGroundCaptureHeight = 140
)

// ClampCaptureRect computes a width x height capture rectangle centered on (centerX, centerY)
// and clamps it safely inside the virtual desktop bounds [vLeft, vLeft+vWidth) x [vTop, vTop+vHeight).
// Supports multi-monitor desktops with negative left/top coordinates.
func ClampCaptureRect(centerX, centerY, width, height, vLeft, vTop, vWidth, vHeight int) image.Rectangle {
	if width <= 0 || height <= 0 || vWidth <= 0 || vHeight <= 0 {
		return image.Rectangle{}
	}

	// Shrink requested dimensions if they exceed the entire virtual desktop.
	if width > vWidth {
		width = vWidth
	}
	if height > vHeight {
		height = vHeight
	}

	vRight := vLeft + vWidth
	vBottom := vTop + vHeight

	left := centerX - width/2
	top := centerY - height/2

	if left < vLeft {
		left = vLeft
	} else if left+width > vRight {
		left = vRight - width
	}

	if top < vTop {
		top = vTop
	} else if top+height > vBottom {
		top = vBottom - height
	}

	return image.Rect(left, top, left+width, top+height)
}
