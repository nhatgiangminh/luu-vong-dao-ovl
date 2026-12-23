package trade_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/trade"
)

type manualClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *manualClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *manualClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

func TestRateLimiterPacesFromHeadersWithLatencyAndMultiWindowRules(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	var slept []time.Duration
	limiter := trade.NewRateLimiter(clk.Now, func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		clk.Advance(d)
		return nil
	})

	callCount := 0
	inner := &stubTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			callCount++
			// Simulate 500ms network round-trip latency so Observe runs after Acquire.
			clk.Advance(500 * time.Millisecond)

			ipState := "1:10:0,1:60:0"
			acctState := "1:10:0"
			if callCount == 2 {
				ipState = "2:10:0,2:60:0"
				acctState = "2:10:0"
			}
			return trade.Response{
				StatusCode: http.StatusOK,
				Headers: map[string]string{
					"x-rate-limit-rules":         "Account,Ip",
					"x-rate-limit-account":       "2:10:60",
					"x-rate-limit-account-state": acctState,
					"x-rate-limit-ip":            "2:10:60,3:60:300",
					"x-rate-limit-ip-state":      ipState,
					"content-type":               "application/json",
				},
				Body: []byte(`{"id":"q1","result":[],"total":0}`),
			}, nil
		},
	}

	rlTransport := trade.NewRateLimitedTransport(inner, limiter)

	// Hit 1: starts t=0s, finishes t=0.5s.
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 1 failed: %v", err)
	}
	// Hit 2: starts t=2.5s, finishes t=3.0s -> 2/2 in 10s window.
	clk.Advance(2 * time.Second)
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 2 failed: %v", err)
	}
	if len(slept) != 0 {
		t.Fatalf("expected no pacing sleep before hitting limit, got %v", slept)
	}

	// Hit 3 at t=4.0s: Hit 1 finished at t=0.5s (not t=0s), so pacing must wait 6.5s until t=10.5s!
	clk.Advance(1 * time.Second)
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 3 failed: %v", err)
	}
	if len(slept) != 1 || slept[0] != 6500*time.Millisecond {
		t.Fatalf("expected 6.5s latency-aware pacing sleep, got %v", slept)
	}
	if callCount != 3 {
		t.Fatalf("expected 3 total requests, got %d", callCount)
	}
}

func TestRateLimiterReconcilesExternalHitsChronologicallyAndRespectsContextDeadline(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	var slept []time.Duration
	limiter := trade.NewRateLimiter(clk.Now, func(_ context.Context, d time.Duration) error {
		slept = append(slept, d)
		clk.Advance(d)
		return nil
	})

	call := 0
	inner := &stubTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			call++
			// Call 1 at t=0s: server reports 1/3.
			// Call 2 at t=2s: Trade Browser made an extra hit in parallel, so server reports 3/3 in 60s window!
			state := "1:60:0"
			if call == 2 {
				state = "3:60:0"
			}
			return trade.Response{
				StatusCode: http.StatusOK,
				Headers: map[string]string{
					"x-rate-limit-rules":    "Ip",
					"x-rate-limit-ip":       "3:60:300",
					"x-rate-limit-ip-state": state,
				},
				Body: []byte(`{"result":[]}`),
			}, nil
		},
	}

	rlTransport := trade.NewRateLimitedTransport(inner, limiter)

	// Hit 1 at t=0s, Hit 2 at t=2s (server reports 3/3 -> synthetic hit appended at t=2s, preserving oldest hit at t=0s).
	_, _ = rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
	clk.Advance(2 * time.Second)
	_, _ = rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})

	// At t=3s, oldest hit is at t=0s -> need 57s. With a 25s ctx deadline, Acquire must fail fast
	// with *RateLimitedError(57s) instead of hanging for 25s!
	clk.Advance(1 * time.Second)
	ctx, cancel := context.WithDeadline(context.Background(), clk.Now().Add(25*time.Second))
	defer cancel()
	_, err := rlTransport.Do(ctx, trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
	var rlErr *trade.RateLimitedError
	if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 57 {
		t.Fatalf("expected fast-fail 57s RateLimitedError when wait exceeds deadline, got %v", err)
	}
	if len(slept) != 0 {
		t.Fatalf("expected 0 sleeps when wait exceeds deadline, got %v", slept)
	}

	// Without a tight deadline, Hit 3 sleeps exactly 57s (oldest hit at t=0s + 60s - t=3s).
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 3 failed: %v", err)
	}
	if len(slept) != 1 || slept[0] != 57*time.Second {
		t.Fatalf("expected 57s sleep preserving oldest hit at t=0s, got %v", slept)
	}
}

func TestRateLimiterPreservesInFlightReservationOnConcurrentOverlap(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	var (
		mu    sync.Mutex
		slept []time.Duration
	)
	limiter := trade.NewRateLimiter(clk.Now, func(_ context.Context, d time.Duration) error {
		mu.Lock()
		slept = append(slept, d)
		mu.Unlock()
		clk.Advance(d)
		return nil
	})

	req1Started := make(chan struct{})
	req1Release := make(chan struct{})
	req2Started := make(chan struct{})
	req2Release := make(chan struct{})

	var callMu sync.Mutex
	calls := 0
	inner := &stubTransport{
		handler: func(req trade.Request) (trade.Response, error) {
			callMu.Lock()
			calls++
			idx := calls
			callMu.Unlock()

			// Call 0 seeds the 2:10:60 window (0/2 after 11s).
			if idx == 1 {
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers: map[string]string{
						"x-rate-limit-rules":    "Ip",
						"x-rate-limit-ip":       "2:10:60",
						"x-rate-limit-ip-state": "1:10:0",
					},
					Body: []byte(`{"result":[]}`),
				}, nil
			}
			if idx == 2 {
				close(req1Started)
				<-req1Release
				// Search 1 returns serverHits=1 while Search 2 is still in flight!
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers: map[string]string{
						"x-rate-limit-rules":    "Ip",
						"x-rate-limit-ip":       "2:10:60",
						"x-rate-limit-ip-state": "1:10:0",
					},
					Body: []byte(`{"result":[]}`),
				}, nil
			}
			if idx == 3 {
				close(req2Started)
				<-req2Release
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers: map[string]string{
						"x-rate-limit-rules":    "Ip",
						"x-rate-limit-ip":       "2:10:60",
						"x-rate-limit-ip-state": "2:10:0",
					},
					Body: []byte(`{"result":[]}`),
				}, nil
			}
			return trade.Response{StatusCode: http.StatusOK, Body: []byte(`{"result":[]}`)}, nil
		},
	}

	rlTransport := trade.NewRateLimitedTransport(inner, limiter)

	// Seed window rule, then advance 11s so window is empty (0/2).
	_, _ = rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
	clk.Advance(11 * time.Second)

	// Launch overlapping Search 1 and Search 2 concurrently.
	done1 := make(chan error, 1)
	done2 := make(chan error, 1)
	go func() {
		_, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
		done1 <- err
	}()
	<-req1Started
	go func() {
		_, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
		done2 <- err
	}()
	<-req2Started

	// Finish Search 1 (reporting 1:10:0) while Search 2 is STILL in flight.
	close(req1Release)
	if err := <-done1; err != nil {
		t.Fatalf("search 1 failed: %v", err)
	}

	// A 3rd rapid search MUST still pace because Search 2's in-flight reservation was preserved!
	done3 := make(chan error, 1)
	go func() {
		_, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
		done3 <- err
	}()
	close(req2Release)
	if err := <-done2; err != nil {
		t.Fatalf("search 2 failed: %v", err)
	}
	if err := <-done3; err != nil {
		t.Fatalf("search 3 failed: %v", err)
	}

	mu.Lock()
	gotSlept := append([]time.Duration(nil), slept...)
	mu.Unlock()
	if len(gotSlept) == 0 {
		t.Fatalf("expected search 3 to pace after overlapping search 1 & search 2 filled 2/2 window")
	}
}

func TestRateLimiterHTTP429VariantsAndBucketIsolation(t *testing.T) {
	t.Run("integer Retry-After, zero blind retries, and recovery", func(t *testing.T) {
		clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
		limiter := trade.NewRateLimiter(clk.Now, func(context.Context, time.Duration) error {
			t.Fatalf("must not sleep during HTTP 429 lockout")
			return nil
		})

		calls := 0
		inner := &stubTransport{
			handler: func(req trade.Request) (trade.Response, error) {
				if req.Method == http.MethodGet {
					return trade.Response{
						StatusCode: http.StatusOK,
						Headers:    map[string]string{"content-type": "application/json"},
						Body:       []byte(`{"result":[]}`),
					}, nil
				}
				calls++
				if calls == 1 {
					return trade.Response{
						StatusCode: http.StatusTooManyRequests,
						Headers: map[string]string{
							"retry-after":           "45",
							"x-rate-limit-rules":    "Ip",
							"x-rate-limit-ip":       "5:10:60",
							"x-rate-limit-ip-state": "6:10:45",
						},
					}, nil
				}
				return trade.Response{
					StatusCode: http.StatusOK,
					Headers:    map[string]string{"content-type": "application/json"},
					Body:       []byte(`{"id":"q-ok","result":["id-1"],"total":1}`),
				}, nil
			},
		}

		rlTransport := trade.NewRateLimitedTransport(inner, limiter)
		client := trade.NewSearchClient(rlTransport, nil)

		_, err := client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"})
		var rlErr *trade.RateLimitedError
		if !errors.As(err, &rlErr) || !trade.IsRateLimited(err) || rlErr.RetrySeconds() != 45 {
			t.Fatalf("expected 45s *RateLimitedError on 429, got %v", err)
		}
		if calls != 1 {
			t.Fatalf("expected 1 outbound call (zero blind retries), got %d", calls)
		}

		// 10 seconds later, Search fails fast locally with 35s remaining and ZERO calls to inner transport.
		clk.Advance(10 * time.Second)
		_, err = client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"})
		if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 35 || calls != 1 || limiter.RetryAfterSeconds() != 35 {
			t.Fatalf("expected fast fail 35s with 0 extra calls, got err=%v calls=%d retry=%d", err, calls, limiter.RetryAfterSeconds())
		}

		// After cooldown ends, Search resumes cleanly.
		clk.Advance(36 * time.Second)
		if _, err := client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"}); err != nil {
			t.Fatalf("expected search recovery after cooldown, got %v", err)
		}
		if calls != 2 {
			t.Fatalf("expected 2 total calls after cooldown recovery, got %d", calls)
		}
	})

	t.Run("HTTP-date Retry-After uses limiter clock", func(t *testing.T) {
		clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
		limiter := trade.NewRateLimiter(clk.Now, nil)
		httpDate := clk.Now().Add(22 * time.Second).Format(http.TimeFormat)

		rlTransport := trade.NewRateLimitedTransport(&stubTransport{
			handler: func(trade.Request) (trade.Response, error) {
				return trade.Response{
					StatusCode: http.StatusTooManyRequests,
					Headers:    map[string]string{"retry-after": httpDate},
				}, nil
			},
		}, limiter)

		_, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"})
		var rlErr *trade.RateLimitedError
		if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 22 {
			t.Fatalf("expected 22s from HTTP-date Retry-After via fake clock, got %v", err)
		}
	})

	t.Run("429 without Retry-After falls back to 60s and metadata 429 does not block Gear Check", func(t *testing.T) {
		clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
		limiter := trade.NewRateLimiter(clk.Now, nil)
		rlTransport := trade.NewRateLimitedTransport(&stubTransport{
			handler: func(trade.Request) (trade.Response, error) {
				return trade.Response{StatusCode: http.StatusTooManyRequests}, nil
			},
		}, limiter)

		_, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodGet, Path: trade.PathLeagues})
		var rlErr *trade.RateLimitedError
		if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 60 {
			t.Fatalf("expected default 60s cooldown on headerless 429, got %v", err)
		}
		// Metadata 429 must NOT disable Gear Check's RetryAfterSeconds().
		if got := limiter.RetryAfterSeconds(); got != 0 {
			t.Fatalf("expected metadata 429 to keep Gear Check RetryAfterSeconds()==0, got %d", got)
		}
	})
}

func TestQueryCacheCanonicalKeySkippedModsAndTTLExpiry(t *testing.T) {
	clk := &manualClock{now: time.Date(2026, 12, 23, 15, 0, 0, 0, time.UTC)}
	dir := t.TempDir()
	meta := trade.NewMetadataService(dir, &stubTransport{handler: sampleMetadataHandler}, clk.Now)
	if _, err := meta.Sync(context.Background()); err != nil {
		t.Fatalf("meta.Sync: %v", err)
	}

	// Reversed modifier order must generate the exact same normalized cache signature.
	inputA := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: f64Ptr(38)},
			{Kind: item.ModExplicit, Text: "Adds 24 to 42 Physical Damage", Min: f64Ptr(30)},
		},
	}
	inputB := trade.GearSearchInput{
		ItemClass: "Quarterstaves",
		Corrupted: "no",
		Stats: []trade.StatFilterInput{
			{Kind: item.ModExplicit, Text: "Adds 24 to 42 Physical Damage", Min: f64Ptr(30)},
			{Kind: item.ModExplicit, Text: "+40% to Lightning Resistance", Min: f64Ptr(38)},
			{Kind: item.ModExplicit, Text: "Unresolved Future Mod", Min: f64Ptr(5)},
		},
	}

	keyA, skippedA, err := trade.BuildQueryCacheKey("Dawn of the Hunt", inputA, meta)
	if err != nil {
		t.Fatalf("BuildQueryCacheKey A: %v", err)
	}
	keyB, skippedB, err := trade.BuildQueryCacheKey("dawn of the hunt ", inputB, meta)
	if err != nil {
		t.Fatalf("BuildQueryCacheKey B: %v", err)
	}
	if keyA != keyB {
		t.Fatalf("expected identical canonical keys for reordered mods:\nA=%s\nB=%s", keyA, keyB)
	}
	if len(skippedA) != 0 || len(skippedB) != 1 || skippedB[0] != "Unresolved Future Mod" {
		t.Fatalf("expected per-query skippedMods preserved: A=%v B=%v", skippedA, skippedB)
	}

	cache := trade.NewQueryCache(4*time.Minute, clk.Now)
	cache.Set(keyA, trade.SearchResult{SearchID: "q-cached", TotalMatches: 7}, nil)

	// Hit at 3m59s.
	clk.Advance(3*time.Minute + 59*time.Second)
	if hit, ok := cache.Get(keyB); !ok || hit.Result.SearchID != "q-cached" {
		t.Fatalf("expected cache hit within TTL, got (%+v, %v)", hit, ok)
	}

	// Expired at 4m00s.
	clk.Advance(1 * time.Second)
	if _, ok := cache.Get(keyB); ok {
		t.Fatalf("expected cache miss after 4-minute TTL expiry")
	}
}
