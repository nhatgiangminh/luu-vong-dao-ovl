//go:build windows

package win32

import (
	"context"
	"fmt"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	shcore   = windows.NewLazySystemDLL("shcore.dll")

	procGetWindowLongPtrW          = user32.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW          = user32.NewProc("SetWindowLongPtrW")
	procSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	procSetWindowPos               = user32.NewProc("SetWindowPos")
	procShowWindow                 = user32.NewProc("ShowWindow")
	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	procIsWindow                   = user32.NewProc("IsWindow")
	procGetCursorPos               = user32.NewProc("GetCursorPos")
	procMonitorFromPoint           = user32.NewProc("MonitorFromPoint")
	procGetMonitorInfoW            = user32.NewProc("GetMonitorInfoW")
	procSendInput                  = user32.NewProc("SendInput")
	procGetAsyncKeyState           = user32.NewProc("GetAsyncKeyState")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")

	procGetDpiForMonitor = shcore.NewProc("GetDpiForMonitor")

	procGlobalAlloc   = kernel32.NewProc("GlobalAlloc")
	procGlobalLock    = kernel32.NewProc("GlobalLock")
	procGlobalUnlock  = kernel32.NewProc("GlobalUnlock")
	procGlobalFree    = kernel32.NewProc("GlobalFree")
	procLstrlenW      = kernel32.NewProc("lstrlenW")
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")
	procSetLastError  = kernel32.NewProc("SetLastError")
)

const (
	gwlExStyle = ^uintptr(19) // -20 (GWL_EXSTYLE)

	wsExTransparent = 0x00000020
	wsExToolWindow  = 0x00000080
	wsExTopmost     = 0x00000008
	wsExLayered     = 0x00080000
	wsExNoActivate  = 0x08000000

	hwndTopmost = ^uintptr(0) // -1 (HWND_TOPMOST)

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoActivate   = 0x0010
	swpFrameChanged = 0x0020
	swpShowWindow   = 0x0040
	swpNoOwnerZ     = 0x0200

	swHide   = 0
	lwaAlpha = 0x00000002

	monitorDefaultToNearest = 2
	mdtEffectiveDPI         = 0
	standardDPI             = 96.0

	cfUnicodeText = 13
	gmemMoveable  = 0x0002

	inputKeyboard        = 1
	keyeventfExtendedKey = 0x0001
	keyeventfUp          = 0x0002

	vkLShift   = 0xA0
	vkRShift   = 0xA1
	vkLControl = 0xA2
	vkRControl = 0xA3
	vkLMenu    = 0xA4 // Left Alt
	vkRMenu    = 0xA5 // Right Alt (extended)
	vkLWin     = 0x5B // extended
	vkRWin     = 0x5C // extended
	vkC        = 0x43
)

type point struct {
	X int32
	Y int32
}

type rect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor rect
	RcWork    rect
	DwFlags   uint32
}

// keyboardInput matches Win32 INPUT on windows/amd64 (40 bytes).
type keyboardInput struct {
	Type        uint32
	_           uint32
	WVk         uint16
	WScan       uint16
	DwFlags     uint32
	Time        uint32
	_           uint32
	DwExtraInfo uintptr
	_           [8]byte // pad union to sizeof(MOUSEINPUT) = 32 bytes
}

// Assert at compile time that keyboardInput matches Win32 sizeof(INPUT) == 40 on amd64.
var _ [40]byte = [unsafe.Sizeof(keyboardInput{})]byte{}

// TooltipExStyle returns the Win32 extended styles for a non-activating, click-through overlay.
func TooltipExStyle() int {
	return wsExNoActivate | wsExTransparent | wsExToolWindow | wsExTopmost | wsExLayered
}

// ApplyTooltipStyles enforces WS_EX_NOACTIVATE, WS_EX_TRANSPARENT, WS_EX_TOOLWINDOW,
// WS_EX_TOPMOST, and WS_EX_LAYERED on hwnd so the tooltip never steals focus or clicks.
func ApplyTooltipStyles(hwnd uintptr) error {
	if hwnd == 0 {
		return fmt.Errorf("invalid window handle")
	}
	cur, _, _ := procGetWindowLongPtrW.Call(hwnd, gwlExStyle)
	desired := cur | uintptr(TooltipExStyle())
	procSetLastError.Call(0)
	prev, _, callErr := procSetWindowLongPtrW.Call(hwnd, gwlExStyle, desired)
	if prev == 0 && callErr != nil && callErr != syscall.Errno(0) {
		return fmt.Errorf("SetWindowLongPtrW: %w", callErr)
	}
	// WS_EX_LAYERED windows render invisible until alpha attributes are initialized.
	if r, _, callErr := procSetLayeredWindowAttributes.Call(hwnd, 0, 255, lwaAlpha); r == 0 {
		return fmt.Errorf("SetLayeredWindowAttributes: %w", callErr)
	}
	r, _, callErr := procSetWindowPos.Call(
		hwnd,
		0,
		0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpNoActivate|swpFrameChanged,
	)
	if r == 0 {
		return fmt.Errorf("SetWindowPos(frame): %w", callErr)
	}
	return nil
}

// ShowNoActivate enforces tooltip extended styles and reveals hwnd topmost without
// activating it or modifying bounds (caller sets physical bounds via Wails first so
// WM_DPICHANGED respects ignoreDPIChangeResizing).
func ShowNoActivate(hwnd uintptr) error {
	if err := ApplyTooltipStyles(hwnd); err != nil {
		return err
	}
	r, _, callErr := procSetWindowPos.Call(
		hwnd,
		hwndTopmost,
		0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoActivate|swpShowWindow|swpNoOwnerZ,
	)
	if r == 0 {
		return fmt.Errorf("SetWindowPos(show): %w", callErr)
	}
	return nil
}

// HideWindow hides hwnd without changing foreground focus.
func HideWindow(hwnd uintptr) error {
	if hwnd == 0 {
		return nil
	}
	procShowWindow.Call(hwnd, swHide)
	return nil
}

// ForegroundWindow returns the HWND currently holding user focus (typically Path of Exile 2).
func ForegroundWindow() uintptr {
	hwnd, _, _ := procGetForegroundWindow.Call()
	return hwnd
}

// RestoreForegroundWindow returns keyboard/mouse focus to a previously captured HWND
// if it still exists (used when closing the interactive Gear Check Panel).
func RestoreForegroundWindow(hwnd uintptr) error {
	if hwnd == 0 {
		return nil
	}
	valid, _, _ := procIsWindow.Call(hwnd)
	if valid == 0 {
		return nil
	}
	procSetForegroundWindow.Call(hwnd)
	return nil
}

// CursorPos returns the current screen cursor coordinates.
func CursorPos() (int, int, error) {
	var pt point
	r, _, err := procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, fmt.Errorf("GetCursorPos: %w", err)
	}
	return int(pt.X), int(pt.Y), nil
}

// MonitorAt returns the monitor work area (physical pixels) and effective DPI scale containing (x, y).
func MonitorAt(x, y int) (left, top, right, bottom int, dpiScale float64, err error) {
	// MonitorFromPoint takes POINT by value packed into a single 64-bit register on amd64.
	packed := uintptr(uint32(int32(x))) | (uintptr(uint32(int32(y))) << 32)
	hmon, _, _ := procMonitorFromPoint.Call(packed, monitorDefaultToNearest)
	if hmon == 0 {
		return 0, 0, 0, 0, 1.0, fmt.Errorf("MonitorFromPoint returned null")
	}
	var mi monitorInfo
	mi.CbSize = uint32(unsafe.Sizeof(mi))
	r, _, callErr := procGetMonitorInfoW.Call(hmon, uintptr(unsafe.Pointer(&mi)))
	if r == 0 {
		return 0, 0, 0, 0, 1.0, fmt.Errorf("GetMonitorInfoW: %w", callErr)
	}

	dpiScale = 1.0
	if procGetDpiForMonitor.Find() == nil {
		var dpiX, dpiY uint32
		hr, _, _ := procGetDpiForMonitor.Call(
			hmon,
			mdtEffectiveDPI,
			uintptr(unsafe.Pointer(&dpiX)),
			uintptr(unsafe.Pointer(&dpiY)),
		)
		if hr == 0 && dpiX > 0 {
			dpiScale = float64(dpiX) / standardDPI
		}
	}
	return int(mi.RcWork.Left), int(mi.RcWork.Top), int(mi.RcWork.Right), int(mi.RcWork.Bottom), dpiScale, nil
}

// ClipboardAdapter implements overlay.Clipboard using Win32 APIs.
type ClipboardAdapter struct{}

// ReadText reads CF_UNICODETEXT from the Windows clipboard.
func (ClipboardAdapter) ReadText() (string, bool, error) {
	avail, _, _ := procIsClipboardFormatAvailable.Call(cfUnicodeText)
	if avail == 0 {
		return "", false, nil
	}
	if err := openClipboardWithRetry(); err != nil {
		return "", false, err
	}
	defer procCloseClipboard.Call()

	hMem, _, err := procGetClipboardData.Call(cfUnicodeText)
	if hMem == 0 {
		return "", false, fmt.Errorf("GetClipboardData: %w", err)
	}
	ptr, _, err := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return "", false, fmt.Errorf("GlobalLock: %w", err)
	}
	defer procGlobalUnlock.Call(hMem)

	n, _, _ := procLstrlenW.Call(ptr)
	if n == 0 {
		return "", true, nil
	}
	buf := make([]uint16, n)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, n*2)
	return windows.UTF16ToString(buf), true, nil
}

// WriteText writes text as CF_UNICODETEXT to the Windows clipboard.
func (ClipboardAdapter) WriteText(text string) error {
	utf16, err := windows.UTF16FromString(text)
	if err != nil {
		return fmt.Errorf("encode utf16: %w", err)
	}
	byteLen := uintptr(len(utf16) * 2)

	if err := openClipboardWithRetry(); err != nil {
		return err
	}
	defer procCloseClipboard.Call()

	r, _, callErr := procEmptyClipboard.Call()
	if r == 0 {
		return fmt.Errorf("EmptyClipboard: %w", callErr)
	}

	hMem, _, callErr := procGlobalAlloc.Call(gmemMoveable, byteLen)
	if hMem == 0 {
		return fmt.Errorf("GlobalAlloc: %w", callErr)
	}
	ptr, _, callErr := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return fmt.Errorf("GlobalLock: %w", callErr)
	}

	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&utf16[0])), byteLen)
	procGlobalUnlock.Call(hMem)

	res, _, callErr := procSetClipboardData.Call(cfUnicodeText, hMem)
	if res == 0 {
		// Only free hMem if SetClipboardData failed; on success OS owns it.
		procGlobalFree.Call(hMem)
		return fmt.Errorf("SetClipboardData: %w", callErr)
	}
	return nil
}

// CaptureItemSnapshot sends Ctrl+Alt+C (falling back to Ctrl+C) and waits for
// the Windows clipboard sequence number to advance before reading the text.
func (c ClipboardAdapter) CaptureItemSnapshot(ctx context.Context) (string, bool, error) {
	seqBefore := clipboardSequence()

	if err := sendCopyCombo(true); err != nil {
		return "", false, err
	}
	changed, err := waitForClipboardChange(ctx, seqBefore, 200*time.Millisecond)
	if err != nil {
		return "", false, err
	}

	if !changed {
		if err := sendCopyCombo(false); err != nil {
			return "", false, err
		}
		changed, err = waitForClipboardChange(ctx, seqBefore, 150*time.Millisecond)
		if err != nil {
			return "", false, err
		}
	}

	if !changed {
		return "", false, nil
	}
	text, _, err := c.ReadText()
	if err != nil {
		return "", true, err
	}
	return text, true, nil
}

func openClipboardWithRetry() error {
	var lastErr error
	for range 6 {
		r, _, err := procOpenClipboard.Call(0)
		if r != 0 {
			return nil
		}
		lastErr = err
		time.Sleep(10 * time.Millisecond)
	}
	return fmt.Errorf("OpenClipboard: %w", lastErr)
}

func clipboardSequence() uint32 {
	r, _, _ := procGetClipboardSequenceNumber.Call()
	return uint32(r)
}

func waitForClipboardChange(ctx context.Context, seqBefore uint32, maxWait time.Duration) (bool, error) {
	deadline := time.Now().Add(maxWait)
	for {
		if clipboardSequence() != seqBefore {
			return true, nil
		}
		if time.Now().After(deadline) {
			return false, nil
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func isKeyDown(vk uint16) bool {
	state, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
	return state&0x8000 != 0
}

func sendCopyCombo(withAlt bool) error {
	lctrlHeld := isKeyDown(vkLControl)
	rctrlHeld := isKeyDown(vkRControl)
	laltHeld := isKeyDown(vkLMenu)
	raltHeld := isKeyDown(vkRMenu)
	lshiftHeld := isKeyDown(vkLShift)
	rshiftHeld := isKeyDown(vkRShift)
	lwinHeld := isKeyDown(vkLWin)
	rwinHeld := isKeyDown(vkRWin)

	ctrlHeld := lctrlHeld || rctrlHeld
	altHeld := laltHeld || raltHeld

	var inputs []keyboardInput
	// Release only conflicting held physical modifiers (left/right separately) and
	// never inject unmatched key-down events so no modifier can get stuck down.
	if lshiftHeld {
		inputs = append(inputs, keyEvent(vkLShift, true))
	}
	if rshiftHeld {
		inputs = append(inputs, keyEvent(vkRShift, true))
	}
	if lwinHeld {
		inputs = append(inputs, keyEvent(vkLWin, true))
	}
	if rwinHeld {
		inputs = append(inputs, keyEvent(vkRWin, true))
	}
	if !withAlt {
		if laltHeld {
			inputs = append(inputs, keyEvent(vkLMenu, true))
		}
		if raltHeld {
			inputs = append(inputs, keyEvent(vkRMenu, true))
		}
	}

	pressedCtrl := !ctrlHeld
	pressedAlt := withAlt && !altHeld
	if pressedCtrl {
		inputs = append(inputs, keyEvent(vkLControl, false))
	}
	if pressedAlt {
		inputs = append(inputs, keyEvent(vkLMenu, false))
	}

	inputs = append(inputs, keyEvent(vkC, false))
	inputs = append(inputs, keyEvent(vkC, true))

	if pressedAlt {
		inputs = append(inputs, keyEvent(vkLMenu, true))
	}
	if pressedCtrl {
		inputs = append(inputs, keyEvent(vkLControl, true))
	}

	sent, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		unsafe.Sizeof(inputs[0]),
	)
	if int(sent) != len(inputs) {
		return fmt.Errorf("SendInput sent %d/%d events: %w", sent, len(inputs), err)
	}
	return nil
}

func keyEvent(vk uint16, up bool) keyboardInput {
	var flags uint32
	switch vk {
	case vkRControl, vkRMenu, vkLWin, vkRWin:
		flags |= keyeventfExtendedKey
	}
	if up {
		flags |= keyeventfUp
	}
	return keyboardInput{
		Type:    inputKeyboard,
		WVk:     vk,
		DwFlags: flags,
	}
}
