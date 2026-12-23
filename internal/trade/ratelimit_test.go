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

func TestRateLimiterPacesFromHeadersWithoutLockout(t *testing.T) {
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
			state := "1:10:0"
			if callCount == 2 {
				state = "2:10:0"
			}
			return trade.Response{
				StatusCode: http.StatusOK,
				Headers: map[string]string{
					"x-rate-limit-rules":    "Ip",
					"x-rate-limit-ip":       "2:10:60",
					"x-rate-limit-ip-state": state,
					"content-type":          "application/json",
				},
				Body: []byte(`{"id":"q1","result":[],"total":0}`),
			}, nil
		},
	}

	rlTransport := trade.NewRateLimitedTransport(inner, limiter)

	// Hit 1 at t=0s and Hit 2 at t=2s fill the 2-per-10s window without sleeping.
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 1 failed: %v", err)
	}
	clk.Advance(2 * time.Second)
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 2 failed: %v", err)
	}
	if len(slept) != 0 {
		t.Fatalf("expected no pacing sleep before hitting limit, got %v", slept)
	}

	// Hit 3 at t=3s must proactively pace 7s (until Hit 1 at t=0s ages out of the 10s window).
	clk.Advance(1 * time.Second)
	if _, err := rlTransport.Do(context.Background(), trade.Request{Method: http.MethodPost, Path: "/api/trade2/search/poe2/Standard"}); err != nil {
		t.Fatalf("req 3 failed: %v", err)
	}
	if len(slept) != 1 || slept[0] != 7*time.Second {
		t.Fatalf("expected single 7s pacing sleep, got %v", slept)
	}
	if callCount != 3 {
		t.Fatalf("expected 3 total requests, got %d", callCount)
	}
}

func TestRateLimiterFailsFastOnHTTP429WithoutBlindRetries(t *testing.T) {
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

	// First search receives HTTP 429 -> surfaces *RateLimitedError with 45s countdown and zero retries.
	_, err := client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"})
	var rlErr *trade.RateLimitedError
	if !errors.As(err, &rlErr) || !trade.IsRateLimited(err) {
		t.Fatalf("expected *RateLimitedError on 429, got %v", err)
	}
	if rlErr.RetrySeconds() != 45 {
		t.Fatalf("expected 45s retry countdown, got %d", rlErr.RetrySeconds())
	}
	if calls != 1 {
		t.Fatalf("expected 1 outbound call (zero blind retries), got %d", calls)
	}

	// 10 seconds later, Search fails fast locally with 35s remaining and ZERO calls to inner transport.
	clk.Advance(10 * time.Second)
	_, err = client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"})
	if !errors.As(err, &rlErr) || rlErr.RetrySeconds() != 35 {
		t.Fatalf("expected fast fail with 35s remaining, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 0 outbound calls during 429 cooldown, got total %d", calls)
	}
	if limiter.RetryAfterSeconds() != 35 {
		t.Fatalf("expected limiter.RetryAfterSeconds()=35, got %d", limiter.RetryAfterSeconds())
	}

	// After the 45s cooldown ends, Search resumes cleanly.
	clk.Advance(36 * time.Second)
	if _, err := client.Search(context.Background(), "Standard", trade.GearSearchInput{ItemClass: "Rings"}); err != nil {
		t.Fatalf("expected search to succeed after cooldown, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 total calls after cooldown recovery, got %d", calls)
	}
}

func TestQueryCacheCanonicalKeyAndTTLExpiry(t *testing.T) {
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
		},
	}

	keyA, err := trade.BuildQueryCacheKey("Dawn of the Hunt", inputA, meta)
	if err != nil {
		t.Fatalf("BuildQueryCacheKey A: %v", err)
	}
	keyB, err := trade.BuildQueryCacheKey("dawn of the hunt ", inputB, meta)
	if err != nil {
		t.Fatalf("BuildQueryCacheKey B: %v", err)
	}
	if keyA != keyB {
		t.Fatalf("expected identical canonical keys for reordered mods:\nA=%s\nB=%s", keyA, keyB)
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
