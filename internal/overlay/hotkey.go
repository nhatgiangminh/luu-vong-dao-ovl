package overlay

import (
	"fmt"
	"strings"
)

// supportedWinShortcutKeys mirrors Wails v3 Windows global_shortcut_windows.go winKeyCodes
// so invalid accelerators are caught before attempting OS hotkey registration.
var supportedWinShortcutKeys = map[string]string{
	"a": "A", "b": "B", "c": "C", "d": "D", "e": "E", "f": "F",
	"g": "G", "h": "H", "i": "I", "j": "J", "k": "K", "l": "L",
	"m": "M", "n": "N", "o": "O", "p": "P", "q": "Q", "r": "R",
	"s": "S", "t": "T", "u": "U", "v": "V", "w": "W", "x": "X",
	"y": "Y", "z": "Z",
	"0": "0", "1": "1", "2": "2", "3": "3", "4": "4",
	"5": "5", "6": "6", "7": "7", "8": "8", "9": "9",
	";": ";", "=": "=", ",": ",", "-": "-", ".": ".", "/": "/",
	"`": "`", "[": "[", "\\": "\\", "]": "]", "'": "'",
	"backspace": "Backspace", "tab": "Tab", "space": "Space",
	"page up": "Page Up", "page down": "Page Down",
	"end": "End", "home": "Home",
	"left": "Left", "up": "Up", "right": "Right", "down": "Down",
	"delete": "Delete",
	"f1": "F1", "f2": "F2", "f3": "F3", "f4": "F4", "f5": "F5", "f6": "F6",
	"f7": "F7", "f8": "F8", "f9": "F9", "f10": "F10", "f11": "F11", "f12": "F12",
	"f13": "F13", "f14": "F14", "f15": "F15", "f16": "F16", "f17": "F17", "f18": "F18",
	"f19": "F19", "f20": "F20", "f21": "F21", "f22": "F22", "f23": "F23", "f24": "F24",
}

// NormalizeHotkey validates and canonicalizes a Windows global shortcut string
// (e.g. "ctrl+shift+d" -> "Ctrl+Shift+D", "f4" -> "F4") into Wails v3 accelerator format.
func NormalizeHotkey(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", fmt.Errorf("shortcut cannot be empty")
	}

	parts := strings.Split(trimmed, "+")
	var (
		hasCtrl  bool
		hasAlt   bool
		hasShift bool
		mainKey  string
	)

	for _, part := range parts {
		token := strings.TrimSpace(part)
		if token == "" {
			return "", fmt.Errorf("malformed shortcut %q", raw)
		}
		lower := strings.ToLower(token)
		switch lower {
		case "ctrl", "control", "cmdorctrl":
			hasCtrl = true
		case "alt", "option":
			hasAlt = true
		case "shift":
			hasShift = true
		case "meta", "super", "win", "cmd", "command":
			return "", fmt.Errorf("Windows/Super modifier is not recommended for game hotkeys")
		default:
			if mainKey != "" {
				return "", fmt.Errorf("shortcut %q must contain only one primary key", raw)
			}
			canon, ok := supportedWinShortcutKeys[lower]
			if !ok {
				return "", fmt.Errorf("unsupported key %q in shortcut %q", token, raw)
			}
			mainKey = canon
		}
	}

	if mainKey == "" {
		return "", fmt.Errorf("shortcut %q must include a non-modifier key", raw)
	}

	// Require at least one modifier for non-function keys so normal typing in PoE2 chat isn't hijacked.
	isFunctionKey := strings.HasPrefix(mainKey, "F") && len(mainKey) >= 2
	if !hasCtrl && !hasAlt && !hasShift && !isFunctionKey {
		return "", fmt.Errorf("shortcut %q must include Ctrl, Alt, or Shift (or use a Function key F1-F24)", raw)
	}

	out := make([]string, 0, 4)
	if hasCtrl {
		out = append(out, "Ctrl")
	}
	if hasAlt {
		out = append(out, "Alt")
	}
	if hasShift {
		out = append(out, "Shift")
	}
	out = append(out, mainKey)
	canonical := strings.Join(out, "+")

	// Protect Path of Exile 2's own clipboard copy shortcuts from self-conflict.
	if canonical == "Ctrl+C" || canonical == "Ctrl+Alt+C" {
		return "", fmt.Errorf("%s is reserved by Path of Exile 2 for copying item text", canonical)
	}
	return canonical, nil
}
