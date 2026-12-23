package trade

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
)

const rpcMessageType = "lvd:trade-rpc"

// rpcResponseEnvelope is posted back from the embedded WebView2 Trade Browser via
// window.chrome.webview.postMessage(...) once a same-origin fetch() finishes.
type rpcResponseEnvelope struct {
	Type        string            `json:"type"`
	ID          string            `json:"id"`
	Status      int               `json:"status"`
	Headers     map[string]string `json:"headers,omitempty"`
	Body        string            `json:"body,omitempty"`
	WrongOrigin bool              `json:"wrongOrigin,omitempty"`
	Error       string            `json:"error,omitempty"`
}

// WebViewBridge implements Transport by executing same-origin fetch() calls inside the
// embedded WebView2 Trade Browser window and correlating replies from Wails's RawMessageHandler.
// Keeping this protocol in pure Go makes origin checks, timeouts, and error mapping unit-testable.
type WebViewBridge struct {
	windowName string
	eval       func(js string) error

	readyOnce sync.Once
	readyCh   chan struct{}

	mu      sync.Mutex
	pending map[string]chan rpcResponseEnvelope
}

// NewWebViewBridge creates a Trade Session transport bound to a WebView2 JS evaluator.
func NewWebViewBridge(eval func(js string) error) *WebViewBridge {
	return &WebViewBridge{
		windowName: TradeBrowserWindowName,
		eval:       eval,
		readyCh:    make(chan struct{}),
		pending:    make(map[string]chan rpcResponseEnvelope),
	}
}

// MarkReady signals that the Trade Browser has completed its initial navigation and can run JS.
func (b *WebViewBridge) MarkReady() {
	b.readyOnce.Do(func() {
		close(b.readyCh)
	})
}

// HandleRawMessage processes messages received from Wails's application.Options.RawMessageHandler.
// Returns true when the message belonged to this Trade Session RPC channel.
func (b *WebViewBridge) HandleRawMessage(windowName, origin, topOrigin, message string) bool {
	if windowName != b.windowName {
		return false
	}

	// Only accept top-level main-frame messages (blocks embedded iframes from posting RPC replies).
	if origin == "" || origin != topOrigin {
		return false
	}

	var env rpcResponseEnvelope
	if err := json.Unmarshal([]byte(message), &env); err != nil {
		return false
	}
	if env.Type != rpcMessageType || env.ID == "" {
		return false
	}

	// Enforce origin boundary: only https://www.pathofexile.com may deliver API response payloads.
	// If the user is temporarily on an external OAuth page (e.g. Steam), only fail-closed
	// wrongOrigin notices are honored so the request surfaces SessionRequired without hanging.
	if !ValidateOrigin(origin) {
		if !env.WrongOrigin {
			return false
		}
		env = rpcResponseEnvelope{
			Type:        rpcMessageType,
			ID:          env.ID,
			WrongOrigin: true,
		}
	}

	b.mu.Lock()
	ch, ok := b.pending[env.ID]
	if ok {
		delete(b.pending, env.ID)
	}
	b.mu.Unlock()

	if !ok {
		return true
	}
	ch <- env
	return true
}

// Do executes req inside the embedded Trade Browser using credentials:"include" so WebView2's
// native TLS fingerprint, cookies, and Cloudflare clearance are preserved automatically.
func (b *WebViewBridge) Do(ctx context.Context, req Request) (Response, error) {
	if b.eval == nil {
		return Response{}, fmt.Errorf("trade browser evaluator is not initialized")
	}
	if !isAllowedTradeAPIPath(req.Path) {
		return Response{}, fmt.Errorf("disallowed trade api path %q", req.Path)
	}

	// Wait until the hidden Trade Browser finishes its initial navigation, respecting ctx cancellation.
	select {
	case <-b.readyCh:
	case <-ctx.Done():
		return Response{}, fmt.Errorf("wait for trade browser ready: %w", ctx.Err())
	}

	id, err := newRequestID()
	if err != nil {
		return Response{}, fmt.Errorf("generate trade rpc id: %w", err)
	}

	method := req.Method
	if method == "" {
		method = http.MethodGet
	}

	// Strip forbidden Fetch API headers (such as User-Agent) in the browser JS call so Chromium
	// never throws or strips credentials, while preserving Accept/Content-Type/X-Requested-With.
	jsHeaders := make(map[string]string, len(req.Headers)+1)
	for k, v := range req.Headers {
		if strings.EqualFold(k, "User-Agent") {
			continue
		}
		jsHeaders[k] = v
	}
	if _, ok := jsHeaders["X-Requested-With"]; !ok {
		jsHeaders["X-Requested-With"] = "XMLHttpRequest"
	}

	script, err := buildFetchScript(id, method, req.Path, jsHeaders, string(req.Body))
	if err != nil {
		return Response{}, fmt.Errorf("build trade fetch script: %w", err)
	}

	replyCh := make(chan rpcResponseEnvelope, 1)
	b.mu.Lock()
	b.pending[id] = replyCh
	b.mu.Unlock()

	defer func() {
		b.mu.Lock()
		delete(b.pending, id)
		b.mu.Unlock()
	}()

	if err := b.eval(script); err != nil {
		return Response{}, fmt.Errorf("eval trade browser fetch: %w", err)
	}

	select {
	case <-ctx.Done():
		return Response{}, ctx.Err()
	case env := <-replyCh:
		if env.WrongOrigin {
			return Response{}, &SessionRequiredError{
				Reason: "trade browser is not on pathofexile.com — open Trade Browser to sign in",
			}
		}
		if env.Error != "" {
			return Response{}, fmt.Errorf("trade browser fetch failed: %s", env.Error)
		}
		return Response{
			StatusCode: env.Status,
			Headers:    env.Headers,
			Body:       []byte(env.Body),
		}, nil
	}
}

// buildFetchScript constructs a self-contained async JS IIFE that checks origin, invokes
// same-origin fetch() with credentials:"include", and posts back status + key headers + body.
func buildFetchScript(id, method, path string, headers map[string]string, body string) (string, error) {
	payload := struct {
		Type    string            `json:"type"`
		ID      string            `json:"id"`
		Origin  string            `json:"origin"`
		Method  string            `json:"method"`
		Path    string            `json:"path"`
		Headers map[string]string `json:"headers"`
		Body    string            `json:"body"`
	}{
		Type:    rpcMessageType,
		ID:      id,
		Origin:  OfficialTradeBaseURL,
		Method:  method,
		Path:    path,
		Headers: headers,
		Body:    body,
	}

	rawCfg, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	// Capture Content-Type plus GGG rate-limit/retry headers (ready for Gear Check & rate limiter).
	return fmt.Sprintf(`(async () => {
  const cfg = %s;
  const post = (msg) => {
    if (window.chrome && window.chrome.webview && typeof window.chrome.webview.postMessage === "function") {
      window.chrome.webview.postMessage(JSON.stringify(msg));
    }
  };
  try {
    if (window.location.origin !== cfg.origin) {
      post({ type: cfg.type, id: cfg.id, wrongOrigin: true });
      return;
    }
    const init = {
      method: cfg.method,
      credentials: "include",
      headers: cfg.headers || {},
    };
    if (cfg.body && cfg.method !== "GET" && cfg.method !== "HEAD") {
      init.body = cfg.body;
    }
    const res = await fetch(cfg.path, init);
    const body = await res.text();
    const outHeaders = {};
    res.headers.forEach((value, key) => {
      const lower = key.toLowerCase();
      if (lower === "content-type" || lower === "retry-after" || lower.startsWith("x-rate-limit")) {
        outHeaders[lower] = value;
      }
    });
    post({
      type: cfg.type,
      id: cfg.id,
      status: res.status,
      headers: outHeaders,
      body: body,
    });
  } catch (err) {
    post({
      type: cfg.type,
      id: cfg.id,
      error: err && err.message ? String(err.message) : String(err),
    });
  }
})();`, string(rawCfg)), nil
}

func newRequestID() (string, error) {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}
