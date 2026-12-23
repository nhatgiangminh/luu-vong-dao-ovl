package trade

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

const (
	// OfficialTradeBaseURL is the exact origin allowed to execute authenticated Trade2 API calls.
	OfficialTradeBaseURL = "https://www.pathofexile.com"

	// OfficialTradeURL is the landing page loaded inside the embedded WebView2 Trade Browser.
	OfficialTradeURL = "https://www.pathofexile.com/trade2"

	// TradeBrowserWindowName identifies the dedicated WebView2 window owning the Trade Session.
	TradeBrowserWindowName = "trade-browser"

	// UserAgent identifies this client on Official Trade2 API requests.
	UserAgent = "luu-vong-dao-ovl/0.1 (+https://github.com/nhatgiangminh/luu-vong-dao-ovl)"

	// PathLeagues, PathStats, and PathItems are Official PoE2 Trade2 static metadata endpoints.
	PathLeagues = "/api/trade2/data/leagues"
	PathStats   = "/api/trade2/data/stats"
	PathItems   = "/api/trade2/data/items"

	// maxResponseBodyBytes bounds buffered Trade2 API responses to prevent runaway allocations.
	maxResponseBodyBytes = 16 << 20
)

// ErrSessionRequired signals that the Official Trade2 API rejected the request because the user
// must sign in or complete Cloudflare verification inside the embedded Trade Browser (ADR 0003).
var ErrSessionRequired = errors.New("trade session required")

// SessionRequiredError wraps ErrSessionRequired with HTTP status and human-readable context
// so callers can check errors.Is(err, trade.ErrSessionRequired) and surface recovery UX.
type SessionRequiredError struct {
	StatusCode int
	Reason     string
}

func (e *SessionRequiredError) Error() string {
	switch {
	case e.StatusCode > 0 && e.Reason != "":
		return fmt.Sprintf("trade session required (HTTP %d: %s)", e.StatusCode, e.Reason)
	case e.StatusCode > 0:
		return fmt.Sprintf("trade session required (HTTP %d)", e.StatusCode)
	case e.Reason != "":
		return fmt.Sprintf("trade session required (%s)", e.Reason)
	default:
		return ErrSessionRequired.Error()
	}
}

func (e *SessionRequiredError) Unwrap() error {
	return ErrSessionRequired
}

// IsSessionRequired reports whether err represents a missing or expired Trade Session.
func IsSessionRequired(err error) bool {
	return errors.Is(err, ErrSessionRequired)
}

// Request describes an HTTP call routed through the Trade Session transport.
type Request struct {
	Method  string
	Path    string
	Headers map[string]string
	Body    []byte
}

// Response captures the HTTP status, normalized response headers, and body returned by Transport.
type Response struct {
	StatusCode int
	Headers    map[string]string
	Body       []byte
}

// Header returns a response header value using case-insensitive key lookup.
func (r Response) Header(name string) string {
	if len(r.Headers) == 0 {
		return ""
	}
	if v, ok := r.Headers[name]; ok {
		return v
	}
	lower := strings.ToLower(name)
	for k, v := range r.Headers {
		if strings.ToLower(k) == lower {
			return v
		}
	}
	return ""
}

// Transport executes Official Trade2 API requests through the user's Trade Session
// (in production: the embedded WebView2 Trade Browser; in tests: a deterministic fake).
type Transport interface {
	Do(ctx context.Context, req Request) (Response, error)
}

// ValidateOrigin returns true only when rawURL belongs strictly to https://www.pathofexile.com.
func ValidateOrigin(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Scheme, "https") && strings.EqualFold(u.Host, "www.pathofexile.com")
}

// isAllowedTradeAPIPath restricts transport calls to relative Official Trade2 API paths
// so the authenticated Trade Session can never be redirected to arbitrary hosts or routes.
func isAllowedTradeAPIPath(path string) bool {
	if !strings.HasPrefix(path, "/api/trade2/") {
		return false
	}
	if strings.Contains(path, "://") || strings.Contains(path, "\\") || strings.Contains(path, "..") {
		return false
	}
	return true
}
