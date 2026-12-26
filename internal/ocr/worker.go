package ocr

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
)

const (
	maxWorkerResponseBytes = 1 << 20 // 1 MiB safety cap on a single OCR JSON response line
	maxStderrTailBytes     = 4096    // Keep only the latest 4 KiB of worker stderr across long sessions
	maxStderrSummaryRunes  = 240
)

type workerRequest struct {
	B64 string `json:"b64"`
}

type workerResponse struct {
	Lines []string         `json:"lines"`
	Boxes []RecognizedLine `json:"boxes,omitempty"`
	Err   string           `json:"err,omitempty"`
}

// cappedTailBuffer is a concurrency-safe writer that retains at most capBytes of the
// most recent bytes written (used for persistent worker stderr so long sessions cannot leak RAM).
type cappedTailBuffer struct {
	mu  sync.Mutex
	buf []byte
	cap int
}

func newCappedTailBuffer(capBytes int) *cappedTailBuffer {
	return &cappedTailBuffer{cap: capBytes}
}

func (b *cappedTailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(p) >= b.cap {
		b.buf = append(b.buf[:0], p[len(p)-b.cap:]...)
		return len(p), nil
	}
	b.buf = append(b.buf, p...)
	if len(b.buf) > b.cap {
		copy(b.buf, b.buf[len(b.buf)-b.cap:])
		b.buf = b.buf[:b.cap]
	}
	return len(p), nil
}

func (b *cappedTailBuffer) Summary() string {
	b.mu.Lock()
	raw := string(b.buf)
	b.mu.Unlock()
	msg := strings.TrimSpace(raw)
	runes := []rune(msg)
	if len(runes) > maxStderrSummaryRunes {
		msg = string(runes[len(runes)-maxStderrSummaryRunes:])
	}
	return msg
}

// ProcessRecognizer supervises a lazily spawned persistent subprocess that reads
// line-delimited JSON requests {"b64":"<png>"} on stdin and writes {"lines":[...],"err":""}
// on stdout. Used by the Windows PowerShell WinRT OCR backend and testable cross-platform.
type ProcessRecognizer struct {
	cmdFactory func() *exec.Cmd

	// callMu serializes Recognize requests and final process reaping.
	callMu sync.Mutex

	// stateMu is held only briefly to coordinate Close() interrupting an in-flight call
	// without deadlocking on callMu.
	stateMu sync.Mutex
	closed  bool
	closeCh chan struct{}
	proc    *os.Process

	// Owned exclusively while holding callMu.
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout *bufio.Scanner
	stderr *cappedTailBuffer
}

// NewProcessRecognizer creates a lazy worker supervisor without starting any process yet.
func NewProcessRecognizer(cmdFactory func() *exec.Cmd) *ProcessRecognizer {
	return &ProcessRecognizer{
		cmdFactory: cmdFactory,
		closeCh:    make(chan struct{}),
	}
}

// Recognize encodes img as PNG and sends it to the persistent worker, starting it lazily
// on first use and restarting transparently if a previous worker exited unexpectedly.
func (r *ProcessRecognizer) Recognize(ctx context.Context, img image.Image) ([]string, error) {
	positioned, err := r.RecognizePositioned(ctx, img)
	if err != nil {
		return nil, err
	}
	lines := make([]string, 0, len(positioned))
	for _, p := range positioned {
		lines = append(lines, p.Text)
	}
	return lines, nil
}

// RecognizePositioned encodes img as PNG and returns recognized text lines along with
// per-line BoundingRect geometry when emitted by the worker.
func (r *ProcessRecognizer) RecognizePositioned(ctx context.Context, img image.Image) ([]RecognizedLine, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if img == nil || img.Bounds().Empty() {
		return nil, fmt.Errorf("empty image for OCR")
	}

	// Step 1: Encode PNG before acquiring callMu so slow encoding never blocks Close().
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return nil, fmt.Errorf("encode OCR PNG: %w", err)
	}
	reqBytes, err := json.Marshal(workerRequest{
		B64: base64.StdEncoding.EncodeToString(pngBuf.Bytes()),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal OCR request: %w", err)
	}
	reqBytes = append(reqBytes, '\n')

	r.callMu.Lock()
	defer r.callMu.Unlock()

	// Step 2: Re-check closed state and ctx deadline AFTER acquiring callMu so a caller whose
	// deadline expired while queued never touches or kills a healthy warm worker.
	if r.isClosed() {
		return nil, ErrClosed
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	// Step 3: Attempt once; if an already-warm worker died mid-idle (broken pipe/EOF), restart once cleanly.
	wasWarm := r.cmd != nil
	lines, err := r.callLocked(ctx, reqBytes)
	if err != nil && wasWarm && !r.isClosed() && ctx.Err() == nil && isTransportCrash(err) {
		r.stopLocked()
		return r.callLocked(ctx, reqBytes)
	}
	return lines, err
}

// Close interrupts any in-flight Recognize call immediately by killing the active subprocess
// and closing closeCh, then waits for clean reaping and rejects all future Recognize calls.
func (r *ProcessRecognizer) Close() error {
	r.stateMu.Lock()
	if !r.closed {
		r.closed = true
		close(r.closeCh)
	}
	proc := r.proc
	r.stateMu.Unlock()

	if proc != nil {
		_ = proc.Kill()
	}

	r.callMu.Lock()
	r.stopLocked()
	r.callMu.Unlock()
	return nil
}

// Running reports whether a worker subprocess is currently active (primarily for diagnostics/tests).
func (r *ProcessRecognizer) Running() bool {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.proc != nil
}

func (r *ProcessRecognizer) isClosed() bool {
	r.stateMu.Lock()
	defer r.stateMu.Unlock()
	return r.closed
}

func (r *ProcessRecognizer) ensureStartedLocked() error {
	if r.cmd != nil {
		return nil
	}
	if r.isClosed() {
		return ErrClosed
	}
	if r.cmdFactory == nil {
		return fmt.Errorf("ocr worker factory is not configured")
	}

	cmd := r.cmdFactory()
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("open ocr worker stdin: %w", err)
	}
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return fmt.Errorf("open ocr worker stdout: %w", err)
	}
	stderrBuf := newCappedTailBuffer(maxStderrTailBytes)
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return fmt.Errorf("start ocr worker: %w", err)
	}

	scanner := bufio.NewScanner(stdoutPipe)
	scanner.Buffer(make([]byte, 0, 16*1024), maxWorkerResponseBytes)

	r.cmd = cmd
	r.stdin = stdin
	r.stdout = scanner
	r.stderr = stderrBuf

	r.stateMu.Lock()
	if r.closed {
		// Close() raced with cmd.Start(); kill and reap immediately.
		r.stateMu.Unlock()
		r.stopLocked()
		return ErrClosed
	}
	r.proc = cmd.Process
	r.stateMu.Unlock()
	return nil
}

type readOutcome struct {
	line string
	err  error
}

type transportError struct {
	err error
}

func (e transportError) Error() string { return e.err.Error() }
func (e transportError) Unwrap() error { return e.err }

func isTransportCrash(err error) bool {
	var te transportError
	return errors.As(err, &te)
}

func (r *ProcessRecognizer) callLocked(ctx context.Context, reqBytes []byte) ([]RecognizedLine, error) {
	if err := r.ensureStartedLocked(); err != nil {
		return nil, err
	}

	// Write request and await one JSON response line in a child goroutine so ctx timeouts
	// or Close() can abort promptly by terminating the stuck worker process.
	done := make(chan readOutcome, 1)
	stdin := r.stdin
	scanner := r.stdout

	go func() {
		if _, err := stdin.Write(reqBytes); err != nil {
			done <- readOutcome{err: transportError{fmt.Errorf("write ocr request: %w", err)}}
			return
		}
		if !scanner.Scan() {
			scanErr := scanner.Err()
			if scanErr == nil {
				scanErr = io.EOF
			}
			done <- readOutcome{err: transportError{fmt.Errorf("read ocr response: %w", scanErr)}}
			return
		}
		done <- readOutcome{line: scanner.Text()}
	}()

	select {
	case <-r.closeCh:
		r.stopLocked()
		<-done
		return nil, ErrClosed
	case <-ctx.Done():
		// Kill the worker so the blocked goroutine unblocks immediately without leaking.
		r.stopLocked()
		<-done
		return nil, ctx.Err()
	case out := <-done:
		if out.err != nil {
			stderrBuf := r.stderr
			// Stop and Wait() BEFORE reading stderr so os/exec's stderr copy goroutine has exited cleanly.
			r.stopLocked()
			if r.isClosed() {
				return nil, ErrClosed
			}
			if stderrBuf != nil {
				if stderrMsg := stderrBuf.Summary(); stderrMsg != "" {
					return nil, transportError{fmt.Errorf("%w (stderr: %s)", out.err, stderrMsg)}
				}
			}
			return nil, out.err
		}

		var resp workerResponse
		if err := json.Unmarshal([]byte(strings.TrimSpace(out.line)), &resp); err != nil {
			r.stopLocked()
			return nil, fmt.Errorf("decode ocr worker response: %w", err)
		}
		if resp.Err != "" {
			return nil, fmt.Errorf("windows ocr: %s", resp.Err)
		}
		if len(resp.Boxes) > 0 {
			return resp.Boxes, nil
		}
		outLines := make([]RecognizedLine, 0, len(resp.Lines))
		for _, s := range resp.Lines {
			outLines = append(outLines, RecognizedLine{Text: s})
		}
		return outLines, nil
	}
}

func (r *ProcessRecognizer) stopLocked() {
	r.stateMu.Lock()
	r.proc = nil
	r.stateMu.Unlock()

	if r.stdin != nil {
		_ = r.stdin.Close()
		r.stdin = nil
	}
	if r.cmd != nil {
		if r.cmd.Process != nil {
			_ = r.cmd.Process.Kill()
		}
		_ = r.cmd.Wait()
		r.cmd = nil
	}
	r.stdout = nil
	r.stderr = nil
}
