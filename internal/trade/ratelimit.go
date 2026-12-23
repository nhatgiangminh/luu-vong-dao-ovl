package trade

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// defaultRateLimitCooldown is used only when Trade2 returns HTTP 429 without Retry-After
	// or an active penalty value in X-Rate-Limit-*-State.
	defaultRateLimitCooldown = 60 * time.Second
)

// ErrRateLimited signals that the Official Trade2 API rate-limited this client (HTTP 429)
// or a rule penalty is currently active. Callers must NOT blindly retry during cooldown.
var ErrRateLimited = errors.New("trade2 rate limited")

// RateLimitedError wraps ErrRateLimited with the remaining cooldown duration so UI layers
// can render a live "Rate limited: retry in Xs" countdown without sending extra requests.
type RateLimitedError struct {
	RetryAfter time.Duration
	RetryAt    time.Time
	StatusCode int
}

// RetrySeconds returns the remaining cooldown rounded up to whole seconds (at least 1).
func (e *RateLimitedError) RetrySeconds() int {
	secs := int(math.Ceil(e.RetryAfter.Seconds()))
	if secs < 1 {
		return 1
	}
	return secs
}

func (e *RateLimitedError) Error() string {
	return fmt.Sprintf("trade2 rate limited: retry in %ds", e.RetrySeconds())
}

func (e *RateLimitedError) Unwrap() error {
	return ErrRateLimited
}

// IsRateLimited reports whether err represents an HTTP 429 / rate-limit cooldown block.
func IsRateLimited(err error) bool {
	return errors.Is(err, ErrRateLimited)
}

// rateWindow tracks one (maxHits, periodSec, penaltySec) rule tuple reported by GGG headers
// alongside reconciled request timestamps for proactive pacing before hitting a lockout.
type rateWindow struct {
	rule    string
	maxHits int
	period  time.Duration
	penalty time.Duration
	hits    []time.Time
}

type bucketState struct {
	blockedUntil time.Time
	windows      map[string]*rateWindow // keyed by "<rule>:<periodSec>"
}

// RateLimiter parses GGG X-Rate-Limit-Rules, X-Rate-Limit-<Rule>, X-Rate-Limit-<Rule>-State,
// and Retry-After headers per Trade2 endpoint pool (search / fetch / metadata), pacing outbound
// requests proactively and failing fast (zero blind retries) during active HTTP 429 lockouts.
type RateLimiter struct {
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) error

	mu      sync.Mutex
	buckets map[string]*bucketState
}

// NewRateLimiter creates a dynamic Trade2 rate limiter. Injectable now/sleep hooks allow
// deterministic zero-latency tests without real wall-clock sleeps.
func NewRateLimiter(now func() time.Time, sleep func(ctx context.Context, d time.Duration) error) *RateLimiter {
	if now == nil {
		now = time.Now
	}
	if sleep == nil {
		sleep = defaultSleep
	}
	return &RateLimiter{
		now:     now,
		sleep:   sleep,
		buckets: make(map[string]*bucketState),
	}
}

// Acquire checks whether bucket is in an active 429 penalty lockout (failing fast with
// *RateLimitedError) or whether any tracked X-Rate-Limit window is at capacity (proactively
// pacing until the oldest hit rolls off the window before reserving a slot).
func (l *RateLimiter) Acquire(ctx context.Context, bucket string) error {
	for {
		l.mu.Lock()
		now := l.now()
		st := l.bucketLocked(bucket)

		// Step 1: Never sleep or blindly retry during an active HTTP 429 / penalty lockout.
		if now.Before(st.blockedUntil) {
			remaining := st.blockedUntil.Sub(now)
			retryAt := st.blockedUntil
			l.mu.Unlock()
			return &RateLimitedError{
				RetryAfter: remaining,
				RetryAt:    retryAt,
				StatusCode: http.StatusTooManyRequests,
			}
		}

		// Step 2: Check all tracked rule windows and compute the longest required pacing delay.
		var wait time.Duration
		for _, w := range st.windows {
			pruneWindowHits(w, now)
			if w.maxHits > 0 && len(w.hits) >= w.maxHits {
				need := windowWaitDuration(w, now)
				if need > wait {
					wait = need
				}
			}
		}

		// Step 3: If all windows have headroom, reserve a hit timestamp immediately and proceed.
		if wait <= 0 {
			for _, w := range st.windows {
				w.hits = append(w.hits, now)
			}
			l.mu.Unlock()
			return nil
		}
		l.mu.Unlock()

		// Release lock while pacing so concurrent buckets or UI status queries never stall.
		if err := l.sleep(ctx, wait); err != nil {
			return err
		}
	}
}

// Observe ingests Trade2 response headers (X-Rate-Limit-Rules, X-Rate-Limit-*-State,
// Retry-After) and HTTP 429 status to update per-bucket windows and lockout timers.
func (l *RateLimiter) Observe(bucket string, resp Response) {
	now := l.now()

	l.mu.Lock()
	defer l.mu.Unlock()

	st := l.bucketLocked(bucket)

	// Step 1: Parse all rule limit/state pairs reported by GGG Trade2 headers.
	rules := parseRateLimitRules(resp)
	var maxPenalty time.Duration
	for _, rule := range rules {
		limits := parseTriples(resp.Header("X-Rate-Limit-" + rule))
		states := parseTriples(resp.Header("X-Rate-Limit-" + rule + "-State"))

		for i, state := range states {
			if state.periodSec <= 0 {
				continue
			}
			key := fmt.Sprintf("%s:%d", strings.ToLower(rule), state.periodSec)
			w := st.windows[key]
			if w == nil {
				w = &rateWindow{
					rule:   strings.ToLower(rule),
					period: time.Duration(state.periodSec) * time.Second,
				}
				st.windows[key] = w
			}
			// Match corresponding limit tuple by same period (or positional index fallback).
			if lim, ok := findMatchingLimit(limits, state.periodSec, i); ok {
				w.maxHits = lim.hits
				w.penalty = time.Duration(lim.penaltySec) * time.Second
			}
			w.period = time.Duration(state.periodSec) * time.Second
			pruneWindowHits(w, now)
			reconcileWindowHits(w, state.hits, now)

			if state.penaltySec > 0 {
				pen := time.Duration(state.penaltySec) * time.Second
				if pen > maxPenalty {
					maxPenalty = pen
				}
			}
		}
	}

	// Step 2: Record explicit cooldown on HTTP 429 or any active server penalty.
	if resp.StatusCode == http.StatusTooManyRequests {
		retryAfter := rateLimitCooldownFromResponse(resp, now)
		if maxPenalty > retryAfter {
			retryAfter = maxPenalty
		}
		until := now.Add(retryAfter)
		if until.After(st.blockedUntil) {
			st.blockedUntil = until
		}
	} else if maxPenalty > 0 {
		until := now.Add(maxPenalty)
		if until.After(st.blockedUntil) {
			st.blockedUntil = until
		}
	}
}

// RetryAfterSeconds returns the longest remaining 429 cooldown across search/fetch buckets
// (0 when no lockout is active) so Gear Check Panel can show an active countdown on reopen.
func (l *RateLimiter) RetryAfterSeconds() int {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	var maxRem time.Duration
	for _, st := range l.buckets {
		if now.Before(st.blockedUntil) {
			if rem := st.blockedUntil.Sub(now); rem > maxRem {
				maxRem = rem
			}
		}
	}
	if maxRem <= 0 {
		return 0
	}
	secs := int(math.Ceil(maxRem.Seconds()))
	if secs < 1 {
		return 1
	}
	return secs
}

func (l *RateLimiter) bucketLocked(name string) *bucketState {
	st := l.buckets[name]
	if st == nil {
		st = &bucketState{
			windows: make(map[string]*rateWindow),
		}
		l.buckets[name] = st
	}
	return st
}

// RateLimitedTransport wraps any Trade Session Transport with dynamic header-driven pacing
// and strict HTTP 429 cooldown enforcement (zero blind retries).
type RateLimitedTransport struct {
	inner   Transport
	limiter *RateLimiter
}

// NewRateLimitedTransport wraps inner with limiter. If limiter is nil, a default RateLimiter is created.
func NewRateLimitedTransport(inner Transport, limiter *RateLimiter) *RateLimitedTransport {
	if limiter == nil {
		limiter = NewRateLimiter(nil, nil)
	}
	return &RateLimitedTransport{
		inner:   inner,
		limiter: limiter,
	}
}

// Limiter returns the underlying RateLimiter for cooldown inspection.
func (t *RateLimitedTransport) Limiter() *RateLimiter {
	return t.limiter
}

// Do enforces rate-limit pacing / active 429 cooldown before calling the underlying transport
// and updates rate-limit state from the returned headers.
func (t *RateLimitedTransport) Do(ctx context.Context, req Request) (Response, error) {
	if t.inner == nil {
		return Response{}, fmt.Errorf("underlying trade transport is not configured")
	}
	bucket := rateLimitBucketForPath(req.Path)
	if err := t.limiter.Acquire(ctx, bucket); err != nil {
		return Response{}, err
	}
	resp, err := t.inner.Do(ctx, req)
	if err != nil {
		return Response{}, err
	}
	t.limiter.Observe(bucket, resp)
	return resp, nil
}

func rateLimitBucketForPath(path string) string {
	switch {
	case strings.HasPrefix(path, "/api/trade2/search/"):
		return "search"
	case strings.HasPrefix(path, "/api/trade2/fetch/"):
		return "fetch"
	default:
		return "metadata"
	}
}

type rateTriple struct {
	hits       int
	periodSec  int
	penaltySec int
}

func parseRateLimitRules(resp Response) []string {
	raw := strings.TrimSpace(resp.Header("X-Rate-Limit-Rules"))
	seen := make(map[string]struct{})
	var rules []string
	add := func(r string) {
		r = strings.TrimSpace(r)
		if r == "" {
			return
		}
		lower := strings.ToLower(r)
		if _, dup := seen[lower]; dup {
			return
		}
		seen[lower] = struct{}{}
		rules = append(rules, r)
	}

	if raw != "" {
		for _, part := range strings.Split(raw, ",") {
			add(part)
		}
	}

	// Also pick up any X-Rate-Limit-<Rule>-State headers even if X-Rate-Limit-Rules was omitted.
	for k := range resp.Headers {
		lower := strings.ToLower(strings.TrimSpace(k))
		if strings.HasPrefix(lower, "x-rate-limit-") && strings.HasSuffix(lower, "-state") {
			rule := strings.TrimSuffix(strings.TrimPrefix(lower, "x-rate-limit-"), "-state")
			if rule != "" && rule != "rules" && rule != "policy" {
				add(rule)
			}
		}
	}
	return rules
}

func parseTriples(raw string) []rateTriple {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	parts := strings.Split(raw, ",")
	out := make([]rateTriple, 0, len(parts))
	for _, p := range parts {
		fields := strings.Split(strings.TrimSpace(p), ":")
		if len(fields) != 3 {
			continue
		}
		hits, err1 := strconv.Atoi(strings.TrimSpace(fields[0]))
		period, err2 := strconv.Atoi(strings.TrimSpace(fields[1]))
		penalty, err3 := strconv.Atoi(strings.TrimSpace(fields[2]))
		if err1 != nil || err2 != nil || err3 != nil || period <= 0 {
			continue
		}
		out = append(out, rateTriple{hits: hits, periodSec: period, penaltySec: penalty})
	}
	return out
}

func findMatchingLimit(limits []rateTriple, periodSec int, idx int) (rateTriple, bool) {
	for _, lim := range limits {
		if lim.periodSec == periodSec {
			return lim, true
		}
	}
	if idx >= 0 && idx < len(limits) {
		return limits[idx], true
	}
	return rateTriple{}, false
}

// parseRetryAfter supports both integer-seconds and HTTP-date Retry-After headers.
func parseRetryAfter(raw string, now time.Time) time.Duration {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0
	}
	if secs, err := strconv.Atoi(trimmed); err == nil && secs > 0 {
		return time.Duration(secs) * time.Second
	}
	if ts, err := http.ParseTime(trimmed); err == nil && ts.After(now) {
		return ts.Sub(now)
	}
	return 0
}

// rateLimitCooldownFromResponse derives the 429 cooldown from Retry-After and any active
// penalty seconds inside X-Rate-Limit-*-State headers, defaulting to defaultRateLimitCooldown.
func rateLimitCooldownFromResponse(resp Response, now time.Time) time.Duration {
	cooldown := parseRetryAfter(resp.Header("Retry-After"), now)
	for _, rule := range parseRateLimitRules(resp) {
		for _, state := range parseTriples(resp.Header("X-Rate-Limit-" + rule + "-State")) {
			if state.penaltySec > 0 {
				if pen := time.Duration(state.penaltySec) * time.Second; pen > cooldown {
					cooldown = pen
				}
			}
		}
	}
	if cooldown <= 0 {
		return defaultRateLimitCooldown
	}
	return cooldown
}

func reconcileWindowHits(w *rateWindow, serverHits int, now time.Time) {
	if serverHits < 0 {
		return
	}
	if len(w.hits) < serverHits {
		// Server knows about prior hits (e.g. before our process started); prepend synthetic
		// timestamps at now so pacing holds until that window rolls over cleanly.
		missing := serverHits - len(w.hits)
		padded := make([]time.Time, missing, serverHits)
		for i := range padded {
			padded[i] = now
		}
		w.hits = append(padded, w.hits...)
	} else if len(w.hits) > serverHits {
		// Server window rolled ahead of local tracking; drop oldest excess hits.
		w.hits = w.hits[len(w.hits)-serverHits:]
	}
}

func pruneWindowHits(w *rateWindow, now time.Time) {
	if len(w.hits) == 0 {
		return
	}
	cutoff := now.Add(-w.period)
	keep := 0
	for _, ts := range w.hits {
		if ts.After(cutoff) {
			w.hits[keep] = ts
			keep++
		}
	}
	w.hits = w.hits[:keep]
}

func windowWaitDuration(w *rateWindow, now time.Time) time.Duration {
	if len(w.hits) >= w.maxHits && w.maxHits > 0 {
		oldest := w.hits[len(w.hits)-w.maxHits]
		if wait := oldest.Add(w.period).Sub(now); wait > 0 {
			return wait
		}
	}
	return time.Second
}

func defaultSleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
