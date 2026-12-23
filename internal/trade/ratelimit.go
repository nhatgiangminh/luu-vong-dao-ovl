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
// or a rule penalty/window wait exceeds the request budget. Callers must NOT blindly retry.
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

// rateWindow tracks one (maxHits, period) rule tuple reported by GGG headers alongside
// chronological (oldest-first) request timestamps for proactive pacing before hitting a lockout.
type rateWindow struct {
	maxHits int
	period  time.Duration
	hits    []time.Time
}

type bucketState struct {
	blockedUntil time.Time
	inFlight     int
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

// acquire checks whether bucket is in an active 429 penalty lockout (failing fast with
// *RateLimitedError) or whether any tracked X-Rate-Limit window is at capacity (proactively
// pacing until the oldest hit rolls off the window before reserving a slot).
func (l *RateLimiter) acquire(ctx context.Context, bucket string) (time.Time, error) {
	for {
		l.mu.Lock()
		now := l.now()
		st := l.bucketLocked(bucket)

		// Step 1: Never sleep or blindly retry during an active HTTP 429 / penalty lockout.
		if now.Before(st.blockedUntil) {
			remaining := st.blockedUntil.Sub(now)
			retryAt := st.blockedUntil
			l.mu.Unlock()
			return time.Time{}, &RateLimitedError{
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
			st.inFlight++
			l.mu.Unlock()
			return now, nil
		}

		// Step 4: If the required pacing wait would exceed the caller's deadline (e.g. a 60s/300s
		// GGG window against a 25s search timeout), fail fast with a live countdown error instead
		// of freezing the UI until context deadline exceeded.
		if deadline, ok := ctx.Deadline(); ok && now.Add(wait).After(deadline) {
			l.mu.Unlock()
			return time.Time{}, &RateLimitedError{
				RetryAfter: wait,
				RetryAt:    now.Add(wait),
				StatusCode: http.StatusTooManyRequests,
			}
		}
		l.mu.Unlock()

		// Release lock while pacing so concurrent buckets or UI status queries never stall.
		if err := l.sleep(ctx, wait); err != nil {
			return time.Time{}, err
		}
	}
}

// releaseInFlight decrements the in-flight counter when the underlying transport fails before
// returning a response (so concurrent reconciliation never stays permanently suppressed).
func (l *RateLimiter) releaseInFlight(bucket string) {
	l.mu.Lock()
	if st := l.buckets[bucket]; st != nil && st.inFlight > 0 {
		st.inFlight--
	}
	l.mu.Unlock()
}

// observe updates window timestamps (sliding reservedAt forward to response arrival time
// so network latency cannot cause premature pacing wakeups) and returns any active 429 lockout.
func (l *RateLimiter) observe(bucket string, resp Response, reservedAt time.Time) (time.Time, time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()

	st := l.bucketLocked(bucket)
	if st.inFlight > 0 {
		st.inFlight--
	}
	// Do not shrink w.hits while sibling requests are still in flight (their server-side hits
	// may not be counted in this response's X-Rate-Limit-*-State yet).
	allowShrink := st.inFlight == 0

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
					period: time.Duration(state.periodSec) * time.Second,
				}
				st.windows[key] = w
			}
			// Match corresponding limit tuple by same period (or positional index fallback).
			if lim, ok := findMatchingLimit(limits, state.periodSec, i); ok {
				w.maxHits = lim.hits
			}
			w.period = time.Duration(state.periodSec) * time.Second

			// Replace the pre-flight reservation timestamp with response arrival time so
			// network latency never causes the next paced request to fire before GGG's window resets.
			if !reservedAt.IsZero() {
				refreshReservedHit(w, reservedAt, now)
			}
			pruneWindowHits(w, now)
			reconcileWindowHits(w, state.hits, now, allowShrink)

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
		retryAfter := parseRetryAfter(resp.Header("Retry-After"), now)
		if maxPenalty > retryAfter {
			retryAfter = maxPenalty
		}
		if retryAfter <= 0 {
			retryAfter = defaultRateLimitCooldown
		}
		until := now.Add(retryAfter)
		if until.After(st.blockedUntil) {
			st.blockedUntil = until
		}
		return now, st.blockedUntil, true
	}

	if maxPenalty > 0 {
		until := now.Add(maxPenalty)
		if until.After(st.blockedUntil) {
			st.blockedUntil = until
		}
	}
	return now, st.blockedUntil, false
}

// GearCheckCooldown returns a *RateLimitedError if either the "search" or "fetch" bucket
// is currently in an active HTTP 429 lockout (nil otherwise). Used to short-circuit uncached
// Gear Check searches before wasting a POST /search call during a /fetch cooldown.
func (l *RateLimiter) GearCheckCooldown() *RateLimitedError {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	var (
		maxRem  time.Duration
		retryAt time.Time
	)
	for _, name := range []string{"search", "fetch"} {
		st := l.buckets[name]
		if st != nil && now.Before(st.blockedUntil) {
			if rem := st.blockedUntil.Sub(now); rem > maxRem {
				maxRem = rem
				retryAt = st.blockedUntil
			}
		}
	}
	if maxRem <= 0 {
		return nil
	}
	return &RateLimitedError{
		RetryAfter: maxRem,
		RetryAt:    retryAt,
		StatusCode: http.StatusTooManyRequests,
	}
}

// RetryAfterSeconds returns the longest remaining 429 cooldown across Gear Check buckets
// ("search" and "fetch"), ignoring unrelated "metadata" sync lockouts.
func (l *RateLimiter) RetryAfterSeconds() int {
	if err := l.GearCheckCooldown(); err != nil {
		return err.RetrySeconds()
	}
	return 0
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

// Do enforces rate-limit pacing / active 429 cooldown before calling the underlying transport,
// updates rate-limit state from the returned headers, and returns *RateLimitedError directly
// on HTTP 429 using the limiter's clock so UI countdowns match backend lockout state.
func (t *RateLimitedTransport) Do(ctx context.Context, req Request) (Response, error) {
	if t.inner == nil {
		return Response{}, fmt.Errorf("underlying trade transport is not configured")
	}
	bucket := rateLimitBucketForPath(req.Path)
	reservedAt, err := t.limiter.acquire(ctx, bucket)
	if err != nil {
		return Response{}, err
	}
	resp, err := t.inner.Do(ctx, req)
	if err != nil {
		t.limiter.releaseInFlight(bucket)
		return Response{}, err
	}
	now, blockedUntil, is429 := t.limiter.observe(bucket, resp, reservedAt)
	if is429 {
		return Response{}, &RateLimitedError{
			RetryAfter: blockedUntil.Sub(now),
			RetryAt:    blockedUntil,
			StatusCode: http.StatusTooManyRequests,
		}
	}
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

// rateLimitCooldownFromResponse is used by decodeTradeJSON when a caller invokes an unwrapped
// transport directly without RateLimitedTransport.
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

// refreshReservedHit moves the pre-flight reservedAt timestamp to response arrival time (now)
// while keeping w.hits in chronological oldest-first order.
func refreshReservedHit(w *rateWindow, reservedAt, now time.Time) {
	for i, ts := range w.hits {
		if ts.Equal(reservedAt) {
			copy(w.hits[i:], w.hits[i+1:])
			w.hits[len(w.hits)-1] = now
			return
		}
	}
}

func reconcileWindowHits(w *rateWindow, serverHits int, now time.Time, allowShrink bool) {
	if serverHits < 0 {
		return
	}
	if len(w.hits) < serverHits {
		// Server knows about extra hits (e.g. from Trade Browser or prior session); append
		// synthetic timestamps at now so w.hits stays strictly chronological (oldest-first).
		missing := serverHits - len(w.hits)
		padded := make([]time.Time, missing)
		for i := range padded {
			padded[i] = now
		}
		w.hits = append(w.hits, padded...)
	} else if allowShrink && len(w.hits) > serverHits {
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
