package ocr

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestHelperOCRWorkerProcess acts as a deterministic mock subprocess for ProcessRecognizer tests.
func TestHelperOCRWorkerProcess(t *testing.T) {
	mode := os.Getenv("GO_WANT_OCR_HELPER_PROCESS")
	if mode == "" {
		return
	}
	defer os.Exit(0)

	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 0, 16*1024), maxWorkerResponseBytes)
	calls := 0
	pidStr := strconv.Itoa(os.Getpid())

	for scanner.Scan() {
		calls++
		switch mode {
		case "echo-pid":
			resp, _ := json.Marshal(workerResponse{Lines: []string{"PID:" + pidStr, "CALL:" + strconv.Itoa(calls)}})
			fmt.Println(string(resp))
		case "crash-on-second":
			if calls == 2 {
				os.Exit(2)
			}
			resp, _ := json.Marshal(workerResponse{Lines: []string{"EXALTED ORB", "PID:" + pidStr}})
			fmt.Println(string(resp))
		case "hang":
			time.Sleep(10 * time.Second)
		case "slow-then-fast":
			if calls == 1 {
				time.Sleep(250 * time.Millisecond)
			}
			resp, _ := json.Marshal(workerResponse{Lines: []string{"PID:" + pidStr, "CALL:" + strconv.Itoa(calls)}})
			fmt.Println(string(resp))
		case "error":
			resp, _ := json.Marshal(workerResponse{Err: "language pack missing"})
			fmt.Println(string(resp))
		}
	}
}

func helperCmdFactory(mode string) func() *exec.Cmd {
	return func() *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestHelperOCRWorkerProcess$")
		cmd.Env = append(os.Environ(), "GO_WANT_OCR_HELPER_PROCESS="+mode)
		return cmd
	}
}

func tinyImage() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	fillRect(img, img.Bounds(), color.RGBA{R: 20, G: 20, B: 20, A: 255})
	return img
}

func TestProcessRecognizer_LazyStartWarmReuseAndClose(t *testing.T) {
	rec := NewProcessRecognizer(helperCmdFactory("echo-pid"))
	defer func() { _ = rec.Close() }()

	if rec.Running() {
		t.Fatalf("expected lazy worker NOT to start in constructor")
	}

	lines1, err := rec.Recognize(context.Background(), tinyImage())
	if err != nil {
		t.Fatalf("first Recognize failed: %v", err)
	}
	if !rec.Running() {
		t.Fatalf("expected worker to stay warm after first Recognize")
	}

	lines2, err := rec.Recognize(context.Background(), tinyImage())
	if err != nil {
		t.Fatalf("second Recognize failed: %v", err)
	}
	if len(lines1) < 2 || len(lines2) < 2 || lines1[0] != lines2[0] || lines2[1] != "CALL:2" {
		t.Fatalf("expected warm worker reuse with same PID, got call1=%v call2=%v", lines1, lines2)
	}

	if err := rec.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if rec.Running() {
		t.Fatalf("expected worker stopped after Close")
	}
	if _, err := rec.Recognize(context.Background(), tinyImage()); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed after Close, got %v", err)
	}
}

func TestProcessRecognizer_RecoversFromWorkerCrash(t *testing.T) {
	rec := NewProcessRecognizer(helperCmdFactory("crash-on-second"))
	defer func() { _ = rec.Close() }()

	lines1, err := rec.Recognize(context.Background(), tinyImage())
	if err != nil {
		t.Fatalf("call 1 failed: %v", err)
	}

	// Call 2 causes the first worker to exit unexpectedly; ProcessRecognizer must restart cleanly.
	lines2, err := rec.Recognize(context.Background(), tinyImage())
	if err != nil {
		t.Fatalf("call 2 should recover after crash, got err: %v", err)
	}
	if len(lines1) < 2 || len(lines2) < 2 || lines1[1] == lines2[1] {
		t.Fatalf("expected fresh worker PID after crash recovery, got %v -> %v", lines1, lines2)
	}
}

func TestProcessRecognizer_TimeoutKillsHungWorker(t *testing.T) {
	rec := NewProcessRecognizer(helperCmdFactory("hang"))
	defer func() { _ = rec.Close() }()

	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	start := time.Now()
	_, err := rec.Recognize(ctx, tinyImage())
	elapsed := time.Since(start)

	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected context.DeadlineExceeded, got %v", err)
	}
	if elapsed > 3*time.Second {
		t.Fatalf("timeout took too long (%v), worker kill may have stalled", elapsed)
	}
	if rec.Running() {
		t.Fatalf("expected hung worker to be terminated on timeout")
	}
}

func TestProcessRecognizer_CloseInterruptsInFlightRecognize(t *testing.T) {
	rec := NewProcessRecognizer(helperCmdFactory("hang"))
	defer func() { _ = rec.Close() }()

	errCh := make(chan error, 1)
	go func() {
		_, err := rec.Recognize(context.Background(), tinyImage())
		errCh <- err
	}()

	// Wait briefly until the worker subprocess is actually running.
	deadline := time.Now().Add(2 * time.Second)
	for !rec.Running() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !rec.Running() {
		t.Fatalf("expected hanging worker to start")
	}

	start := time.Now()
	if err := rec.Close(); err != nil {
		t.Fatalf("Close failed: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("Close blocked too long (%v) on in-flight Recognize", time.Since(start))
	}

	select {
	case err := <-errCh:
		if !errors.Is(err, ErrClosed) {
			t.Fatalf("expected in-flight Recognize to return ErrClosed, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("in-flight Recognize did not unblock after Close")
	}
}

func TestProcessRecognizer_ExpiredQueuedWaiterDoesNotKillWarmWorker(t *testing.T) {
	rec := NewProcessRecognizer(helperCmdFactory("slow-then-fast"))
	defer func() { _ = rec.Close() }()

	firstCh := make(chan []string, 1)
	firstErrCh := make(chan error, 1)
	go func() {
		lines, err := rec.Recognize(context.Background(), tinyImage())
		firstCh <- lines
		firstErrCh <- err
	}()

	// Let caller 1 acquire callMu and start the warm worker.
	time.Sleep(40 * time.Millisecond)

	// Caller 2's deadline expires while waiting on callMu; it must return DeadlineExceeded
	// WITHOUT killing the healthy warm worker.
	shortCtx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err2 := rec.Recognize(shortCtx, tinyImage())
	if !errors.Is(err2, context.DeadlineExceeded) {
		t.Fatalf("expected DeadlineExceeded for queued caller, got %v", err2)
	}

	lines1 := <-firstCh
	if err1 := <-firstErrCh; err1 != nil {
		t.Fatalf("first Recognize failed: %v", err1)
	}

	// Caller 3 should still reuse the exact same warm worker PID.
	lines3, err3 := rec.Recognize(context.Background(), tinyImage())
	if err3 != nil {
		t.Fatalf("third Recognize failed: %v", err3)
	}
	if len(lines1) == 0 || len(lines3) == 0 || lines1[0] != lines3[0] {
		t.Fatalf("expected warm worker PID to survive expired queued waiter, got %v -> %v", lines1, lines3)
	}
}

func TestProcessRecognizer_SurfacesWorkerError(t *testing.T) {
	rec := NewProcessRecognizer(helperCmdFactory("error"))
	defer func() { _ = rec.Close() }()

	_, err := rec.Recognize(context.Background(), tinyImage())
	if err == nil || !strings.Contains(err.Error(), "language pack missing") {
		t.Fatalf("expected worker error message, got %v", err)
	}
}

type fakeCapturer struct {
	img image.Image
	err error
}

func (f fakeCapturer) CaptureAround(x, y, width, height int) (image.Image, error) {
	return f.img, f.err
}

type sequenceRecognizer struct {
	responses [][]string
	calls     int
	closed    bool
}

func (s *sequenceRecognizer) Recognize(ctx context.Context, img image.Image) ([]string, error) {
	idx := s.calls
	s.calls++
	if idx < len(s.responses) {
		return s.responses[idx], nil
	}
	return nil, nil
}

func (s *sequenceRecognizer) Close() error {
	s.closed = true
	return nil
}

func TestEngine_RecognizeCurrencyAt_PolarityFallback(t *testing.T) {
	rec := &sequenceRecognizer{
		responses: [][]string{
			{"UNRELATED NOISE"},   // Primary polarity misses
			{"2x DIVINE ORB"},     // Secondary polarity hits
		},
	}
	eng := NewEngine(fakeCapturer{img: tinyImage()}, rec)

	res, err := eng.RecognizeCurrencyAt(context.Background(), 500, 300, sampleCatalog())
	if err != nil {
		t.Fatalf("RecognizeCurrencyAt: %v", err)
	}
	if !res.Found || res.Entry.Name != "Divine Orb" || res.StackSize != 2 {
		t.Fatalf("expected fallback match 2x Divine Orb, got %+v", res)
	}
	if rec.calls != 2 {
		t.Fatalf("expected 2 OCR calls (primary miss + secondary fallback), got %d", rec.calls)
	}

	if err := eng.Close(); err != nil || !rec.closed {
		t.Fatalf("expected Close to propagate to recognizer")
	}
}

func TestEngine_RecognizeCurrencyFromImage_SkipsWorkerOnEmptyCatalog(t *testing.T) {
	rec := &sequenceRecognizer{
		responses: [][]string{{"DIVINE ORB"}},
	}
	eng := NewEngine(fakeCapturer{img: tinyImage()}, rec)

	res, err := eng.RecognizeCurrencyFromImage(context.Background(), tinyImage(), sampleCatalogEmpty())
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if res.Found {
		t.Fatalf("expected Found=false on empty catalog")
	}
	if rec.calls != 0 {
		t.Fatalf("expected 0 OCR calls when Price Catalog is empty, got %d", rec.calls)
	}
}

type recordingCapturer struct {
	img                  image.Image
	gotX, gotY, gotW, gotH int
}

func (c *recordingCapturer) CaptureAround(x, y, width, height int) (image.Image, error) {
	c.gotX, c.gotY, c.gotW, c.gotH = x, y, width, height
	return c.img, nil
}

func TestEngine_RecognizeCurrencyAtWithScaleAndMissDiagnostic(t *testing.T) {
	cap := &recordingCapturer{img: tinyImage()}
	rec := &sequenceRecognizer{
		responses: [][]string{
			{"BREACH TABLET"},
			{"BREACH TABLET"},
		},
	}
	eng := NewEngine(cap, rec)

	res, err := eng.RecognizeCurrencyAtWithScale(context.Background(), 1200, 700, 1.5, sampleCatalog())
	if err != nil {
		t.Fatalf("RecognizeCurrencyAtWithScale failed: %v", err)
	}
	if cap.gotW != 840 || cap.gotH != 210 {
		t.Fatalf("expected 1.5x DPI-scaled capture 840x210, got %dx%d", cap.gotW, cap.gotH)
	}
	if res.Found || res.DiagnosticText != "BREACH TABLET" {
		t.Fatalf("expected miss with DiagnosticText=%q, got %+v", "BREACH TABLET", res)
	}
}
