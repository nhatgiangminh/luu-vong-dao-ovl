//go:build windows

package ocr

import (
	"encoding/base64"
	"os/exec"
	"syscall"
	"unicode/utf16"
)

const createNoWindow = 0x08000000

// winRTOcrWorkerScript runs inside a lazily started hidden Windows PowerShell 5.1 process.
// It initializes Windows.Media.Ocr.OcrEngine once and loops over line-delimited JSON requests
// {"b64":"<png>"} on stdin, decoding images purely in memory via InMemoryRandomAccessStream
// (zero temp files) and writing {"lines":[...],"err":""} to stdout.
const winRTOcrWorkerScript = `
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
[Console]::InputEncoding = [System.Text.UTF8Encoding]::new($false)
[Console]::OutputEncoding = [System.Text.UTF8Encoding]::new($false)

Add-Type -AssemblyName System.Runtime.WindowsRuntime
$asTaskGeneric = ([System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object {
  $_.Name -eq 'AsTask' -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation' + [char]96 + '1'
})[0]
function Await-WinRT($op, $resultType) {
  $netTask = $asTaskGeneric.MakeGenericMethod($resultType).Invoke($null, @($op))
  $netTask.Wait(-1) | Out-Null
  return $netTask.Result
}

[void][Windows.Media.Ocr.OcrEngine, Windows.Foundation, ContentType=WindowsRuntime]
[void][Windows.Globalization.Language, Windows.Foundation, ContentType=WindowsRuntime]
[void][Windows.Graphics.Imaging.BitmapDecoder, Windows.Foundation, ContentType=WindowsRuntime]
[void][Windows.Graphics.Imaging.SoftwareBitmap, Windows.Foundation, ContentType=WindowsRuntime]
[void][Windows.Storage.Streams.InMemoryRandomAccessStream, Windows.Foundation, ContentType=WindowsRuntime]
[void][Windows.Storage.Streams.DataWriter, Windows.Foundation, ContentType=WindowsRuntime]

$engine = $null
try {
  $lang = [Windows.Globalization.Language]::new('en-US')
  $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromLanguage($lang)
} catch {}
if ($null -eq $engine) {
  $engine = [Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
}

while ($true) {
  $rawLine = [Console]::In.ReadLine()
  if ($null -eq $rawLine) { break }
  $trimmed = $rawLine.Trim()
  if ($trimmed -eq '') { continue }

  try {
    if ($null -eq $engine) {
      throw 'Windows.Media.Ocr engine unavailable (install English language pack)'
    }
    $req = ConvertFrom-Json -InputObject $trimmed
    $bytes = [Convert]::FromBase64String($req.b64)

    $ras = [Windows.Storage.Streams.InMemoryRandomAccessStream]::new()
    try {
      $writer = [Windows.Storage.Streams.DataWriter]::new($ras.GetOutputStreamAt(0))
      try {
        $writer.WriteBytes($bytes)
        Await-WinRT ($writer.StoreAsync()) ([uint32]) | Out-Null
        $writer.DetachStream() | Out-Null
      } finally {
        $writer.Dispose()
      }
      $ras.Seek(0)

      $decoder = Await-WinRT ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($ras)) ([Windows.Graphics.Imaging.BitmapDecoder])
      $sb = Await-WinRT ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
      try {
        $ocrRes = Await-WinRT ($engine.RecognizeAsync($sb)) ([Windows.Media.Ocr.OcrResult])
        $lines = @()
        $boxes = @()
        foreach ($l in $ocrRes.Lines) {
          if ($null -ne $l -and -not [string]::IsNullOrWhiteSpace($l.Text)) {
            $txt = [string]$l.Text
            $lines += $txt
            $hasBox = $false
            $minX = [double]::PositiveInfinity
            $minY = [double]::PositiveInfinity
            $maxX = [double]::NegativeInfinity
            $maxY = [double]::NegativeInfinity
            foreach ($w in $l.Words) {
              if ($null -ne $w) {
                $r = $w.BoundingRect
                if ($r.X -lt $minX) { $minX = [double]$r.X }
                if ($r.Y -lt $minY) { $minY = [double]$r.Y }
                if (($r.X + $r.Width) -gt $maxX) { $maxX = [double]($r.X + $r.Width) }
                if (($r.Y + $r.Height) -gt $maxY) { $maxY = [double]($r.Y + $r.Height) }
                $hasBox = $true
              }
            }
            if ($hasBox) {
              $boxes += @{ text = $txt; x = $minX; y = $minY; w = ($maxX - $minX); h = ($maxY - $minY); hasBox = $true }
            } else {
              $boxes += @{ text = $txt; hasBox = $false }
            }
          }
        }
      } finally {
        $sb.Dispose()
      }
    } finally {
      $ras.Dispose()
    }

    $resp = ConvertTo-Json -Compress -InputObject @{ lines = @($lines); boxes = @($boxes); err = '' }
    [Console]::Out.WriteLine($resp)
    [Console]::Out.Flush()
  } catch {
    $msg = $_.Exception.Message
    if ([string]::IsNullOrWhiteSpace($msg)) { $msg = [string]$_ }
    $resp = ConvertTo-Json -Compress -InputObject @{ lines = @(); err = $msg }
    [Console]::Out.WriteLine($resp)
    [Console]::Out.Flush()
  }
}
`

// NewWinRTRecognizer returns a lazy Recognizer backed by Windows 10/11 native Windows.Media.Ocr.
// No subprocess is launched until the first Recognize call, consuming 0 MB RAM if unused.
func NewWinRTRecognizer() *ProcessRecognizer {
	encoded := encodePowerShellUTF16LE(winRTOcrWorkerScript)
	return NewProcessRecognizer(func() *exec.Cmd {
		cmd := exec.Command(
			"powershell.exe",
			"-NoProfile",
			"-NonInteractive",
			"-OutputFormat", "Text",
			"-EncodedCommand", encoded,
		)
		cmd.SysProcAttr = &syscall.SysProcAttr{
			HideWindow:    true,
			CreationFlags: createNoWindow,
		}
		return cmd
	})
}

func encodePowerShellUTF16LE(script string) string {
	u16 := utf16.Encode([]rune(script))
	buf := make([]byte, len(u16)*2)
	for i, code := range u16 {
		buf[i*2] = byte(code)
		buf[i*2+1] = byte(code >> 8)
	}
	return base64.StdEncoding.EncodeToString(buf)
}
