//go:build windows

package win32

import (
	"fmt"
	"image"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	gdi32 = windows.NewLazySystemDLL("gdi32.dll")

	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")

	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procBitBlt                 = gdi32.NewProc("BitBlt")
	procGetDIBits              = gdi32.NewProc("GetDIBits")
)

const (
	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79

	// SRCCOPY copies visible desktop composition without CAPTUREBLT so our own
	// WS_EX_LAYERED click-through tooltip cannot obscure the underlying game label.
	srcCopy       = 0x00CC0020
	biRGB         = 0
	dibRGBColors  = 0
	maxCaptureDim = 4096
)

// bitmapInfoHeader mirrors Win32 BITMAPINFOHEADER (40 bytes).
type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

// Assert at compile time that bitmapInfoHeader matches Win32 sizeof(BITMAPINFOHEADER) == 40.
var _ [40]byte = [unsafe.Sizeof(bitmapInfoHeader{})]byte{}

// ScreenCapturer implements ocr.Capturer using pure-Go Win32 GDI BitBlt.
type ScreenCapturer struct{}

// CaptureAround grabs a width x height RGBA image centered on physical cursor coordinates (x, y),
// clamped cleanly inside the Windows virtual desktop across multi-monitor layouts.
func (ScreenCapturer) CaptureAround(x, y, width, height int) (image.Image, error) {
	return CaptureCursorRegion(x, y, width, height)
}

// VirtualScreenBounds returns the Windows virtual desktop origin and dimensions in physical pixels.
func VirtualScreenBounds() (left, top, width, height int) {
	l, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	t, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	w, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	h, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	return int(int32(l)), int(int32(t)), int(int32(w)), int(int32(h))
}

// CaptureCursorRegion captures a width x height region around (centerX, centerY), clamped
// to the virtual desktop so cursor positions near monitor edges never fail or read out of bounds.
func CaptureCursorRegion(centerX, centerY, width, height int) (*image.RGBA, error) {
	if width <= 0 {
		width = DefaultGroundCaptureWidth
	}
	if height <= 0 {
		height = DefaultGroundCaptureHeight
	}
	vLeft, vTop, vWidth, vHeight := VirtualScreenBounds()
	rect := ClampCaptureRect(centerX, centerY, width, height, vLeft, vTop, vWidth, vHeight)
	if rect.Empty() {
		return nil, fmt.Errorf("virtual screen bounds unavailable (%dx%d)", vWidth, vHeight)
	}
	return CaptureRect(rect)
}

// CaptureRect captures the given virtual-desktop pixel rectangle via Win32 GDI BitBlt + GetDIBits.
// All acquired GDI handles (DC, memory DC, bitmap, previous selection) are released deterministically.
func CaptureRect(rect image.Rectangle) (*image.RGBA, error) {
	w := rect.Dx()
	h := rect.Dy()
	if w <= 0 || h <= 0 || w > maxCaptureDim || h > maxCaptureDim {
		return nil, fmt.Errorf("invalid capture dimensions %dx%d", w, h)
	}

	// Step 1: Acquire desktop DC and compatible memory DC + bitmap.
	screenDC, _, err := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, fmt.Errorf("GetDC(0): %w", err)
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, err := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, fmt.Errorf("CreateCompatibleDC: %w", err)
	}
	defer procDeleteDC.Call(memDC)

	hBitmap, _, err := procCreateCompatibleBitmap.Call(screenDC, uintptr(w), uintptr(h))
	if hBitmap == 0 {
		return nil, fmt.Errorf("CreateCompatibleBitmap(%dx%d): %w", w, h, err)
	}
	defer procDeleteObject.Call(hBitmap)

	oldObj, _, err := procSelectObject.Call(memDC, hBitmap)
	if oldObj == 0 {
		return nil, fmt.Errorf("SelectObject: %w", err)
	}

	// Step 2: Copy screen pixels into the offscreen memory DC, then immediately deselect hBitmap
	// because Win32 GetDIBits requires the bitmap not to be selected into any DC.
	r, _, callErr := procBitBlt.Call(
		memDC,
		0, 0,
		uintptr(w), uintptr(h),
		screenDC,
		uintptr(int32(rect.Min.X)), uintptr(int32(rect.Min.Y)),
		srcCopy,
	)
	procSelectObject.Call(memDC, oldObj)
	if r == 0 {
		return nil, fmt.Errorf("BitBlt(%v): %w", rect, callErr)
	}

	// Step 3: Read top-down 32-bit BGRA pixels into a Go buffer and swizzle to RGBA.
	hdr := bitmapInfoHeader{
		BiSize:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
		BiWidth:       int32(w),
		BiHeight:      -int32(h), // Negative height requests top-down scanline order.
		BiPlanes:      1,
		BiBitCount:    32,
		BiCompression: biRGB,
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	lines, _, callErr := procGetDIBits.Call(
		memDC,
		hBitmap,
		0,
		uintptr(h),
		uintptr(unsafe.Pointer(&img.Pix[0])),
		uintptr(unsafe.Pointer(&hdr)),
		dibRGBColors,
	)
	if int(lines) != h {
		return nil, fmt.Errorf("GetDIBits copied %d/%d scanlines: %w", lines, h, callErr)
	}

	// Convert Win32 BGRA pixel order to Go image.RGBA (forcing opaque alpha = 255).
	pix := img.Pix
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+2] = pix[i+2], pix[i]
		pix[i+3] = 255
	}
	return img, nil
}
