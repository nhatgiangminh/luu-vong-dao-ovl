//go:build windows

package ocr

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/png"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
)

// renderWindowsFontLabel draws a realistic PoE2 Obsidian & Gold T2 style label
// (dark obsidian background #071C1A with bright jade text #5EF2C8) using Windows GDI+ TrueType rendering.
func renderWindowsFontLabel(t *testing.T, label string) image.Image {
	t.Helper()
	script := `
Add-Type -AssemblyName System.Drawing
$bmp = New-Object System.Drawing.Bitmap(420, 90)
$g = [System.Drawing.Graphics]::FromImage($bmp)
$g.TextRenderingHint = [System.Drawing.Text.TextRenderingHint]::AntiAliasGridFit
$g.Clear([System.Drawing.Color]::FromArgb(255, 7, 28, 26))
$font = New-Object System.Drawing.Font('Segoe UI', 22, [System.Drawing.FontStyle]::Bold)
$brush = New-Object System.Drawing.SolidBrush([System.Drawing.Color]::FromArgb(255, 94, 242, 200))
$g.DrawString('` + label + `', $font, $brush, 28, 24)
$brush.Dispose(); $font.Dispose(); $g.Dispose()
$ms = New-Object System.IO.MemoryStream
$bmp.Save($ms, [System.Drawing.Imaging.ImageFormat]::Png)
$bytes = $ms.ToArray()
$ms.Dispose(); $bmp.Dispose()
[Console]::Out.Write([Convert]::ToBase64String($bytes))
`
	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-EncodedCommand", encodePowerShellUTF16LE(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("render test label PNG: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	if err != nil {
		t.Fatalf("decode test label PNG base64: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode test label PNG: %v", err)
	}
	return img
}

func TestWinRTRecognizer_EndToEndObsidianLabelAndLifecycle(t *testing.T) {
	rec := NewWinRTRecognizer()
	defer func() { _ = rec.Close() }()

	if rec.Running() {
		t.Fatalf("WinRT worker must start lazily only on first Recognize call")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Call 1: Full Engine pipeline on a realistic dark-background / jade-text Obsidian & Gold label.
	rawLabel := renderWindowsFontLabel(t, "12 EXALTED ORB")
	eng := NewEngine(fakeCapturer{img: rawLabel}, rec)
	match, err := eng.RecognizeCurrencyAt(ctx, 200, 200, sampleCatalog())
	if err != nil {
		t.Fatalf("End-to-end WinRT RecognizeCurrencyAt failed: %v", err)
	}
	if !rec.Running() {
		t.Fatalf("expected WinRT worker to remain warm after first call")
	}
	if !match.Found || match.Entry.Name != "Exalted Orb" || match.StackSize != 12 {
		t.Fatalf("expected 12 Exalted Orb match from real Windows.Media.Ocr, got %+v", match)
	}

	// Call 2: Blank white image on warm worker returns zero lines cleanly.
	blank := image.NewGray(image.Rect(0, 0, 120, 40))
	for i := range blank.Pix {
		blank.Pix[i] = 255
	}
	blankLines, err := rec.Recognize(ctx, blank)
	if err != nil {
		t.Fatalf("WinRT Recognize blank image failed: %v", err)
	}
	if len(blankLines) != 0 {
		t.Fatalf("expected 0 lines on blank white image, got %v", blankLines)
	}

	if err := rec.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if rec.Running() {
		t.Fatalf("expected WinRT worker stopped after Close")
	}
}
