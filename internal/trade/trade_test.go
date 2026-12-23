package trade_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/item"
	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/trade"
)

type stubTransport struct {
	mu       sync.Mutex
	requests []trade.Request
	handler  func(req trade.Request) (trade.Response, error)
}

func (s *stubTransport) Do(_ context.Context, req trade.Request) (trade.Response, error) {
	s.mu.Lock()
	s.requests = append(s.requests, req)
	s.mu.Unlock()
	return s.handler(req)
}

func (s *stubTransport) recordedRequests() []trade.Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]trade.Request, len(s.requests))
	copy(out, s.requests)
	return out
}

func sampleMetadataHandler(req trade.Request) (trade.Response, error) {
	headers := map[string]string{"content-type": "application/json"}
	switch req.Path {
	case trade.PathLeagues:
		return trade.Response{
			StatusCode: http.StatusOK,
			Headers:    headers,
			Body: []byte(`{
				"result": [
					{"id": "Dawn of the Hunt", "text": "Dawn of the Hunt", "realm": "poe2"},
					{"id": "Standard", "text": "Standard", "realm": "poe2"},
					{"id": "Settlers", "text": "Settlers", "realm": "pc"}
				]
			}`),
		}, nil
	case trade.PathStats:
		return trade.Response{
			StatusCode: http.StatusOK,
			Headers:    headers,
			Body: []byte(`{
				"result": [
					{
						"label": "Explicit",
						"entries": [
							{"id": "explicit.stat_lightning_res", "text": "+#% to Lightning Resistance", "type": "explicit"},
							{"id": "explicit.stat_fire_res", "text": "+#% to Fire Resistance", "type": "explicit"},
							{"id": "explicit.stat_phys_dmg", "text": "Adds # to # Physical Damage", "type": "explicit"},
							{"id": "explicit.stat_attr_req", "text": "#% increased Attribute Requirements", "type": "explicit"},
							{"id": "explicit.stat_inc_phys", "text": "#% increased Physical Damage", "type": "explicit"}
						]
					},
					{
						"label": "Implicit",
						"entries": [
							{"id": "implicit.stat_all_attr", "text": "+# to all Attributes", "type": "implicit"}
						]
					},
					{
						"label": "Rune",
						"entries": [
							{"id": "rune.stat_inc_phys", "text": "#% increased Physical Damage", "type": "rune"},
							{"id": "rune.stat_fire_res", "text": "#% to Fire Resistance", "type": "rune"}
						]
					},
					{
						"label": "Sanctum",
						"entries": [
							{"id": "sanctum.stat_fire_res", "text": "#% to Fire Resistance", "type": "sanctum"}
						]
					}
				]
			}`),
		}, nil
	case trade.PathItems:
		return trade.Response{
			StatusCode: http.StatusOK,
			Headers:    headers,
			Body: []byte(`{
				"result": [
					{
						"label": "Weapons",
						"entries": [
							{"name": "Pillar of the Caged God", "type": "Gothic Quarterstaff", "text": "Pillar of the Caged God Gothic Quarterstaff", "flags": {"unique": true}},
							{"type": "Gothic Quarterstaff", "text": "Gothic Quarterstaff"}
						]
					},
					{
						"label": "Accessories",
						"entries": [
							{"type": "Ring", "text": "Ring"},
							{"type": "Sapphire Ring", "text": "Sapphire Ring"}
						]
					}
				]
			}`),
		}, nil
	default:
		return trade.Response{StatusCode: http.StatusNotFound}, nil
	}
}

func TestMetadataSyncCachesHydratesAndResolvesStats(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	tr := &stubTransport{handler: sampleMetadataHandler}

	svc := trade.NewMetadataService(dir, tr, func() time.Time { return now })
	snap, err := svc.Sync(context.Background())
	if err != nil {
		t.Fatalf("Sync failed: %v", err)
	}

	// Verify all three static metadata endpoints were fetched with our descriptive User-Agent.
	reqs := tr.recordedRequests()
	if len(reqs) != 3 {
		t.Fatalf("expected 3 metadata requests, got %d", len(reqs))
	}
	for _, r := range reqs {
		if r.Headers["User-Agent"] != trade.UserAgent {
			t.Errorf("request %s missing descriptive User-Agent: got %q", r.Path, r.Headers["User-Agent"])
		}
	}

	// Non-poe2 realms ("pc") should be filtered out.
	if len(snap.Leagues) != 2 || snap.Leagues[0].ID != "Dawn of the Hunt" || snap.Leagues[1].ID != "Standard" {
		t.Fatalf("unexpected filtered leagues: %+v", snap.Leagues)
	}

	// Verify JSON file was written on disk and hydrates cleanly into a new offline MetadataService.
	if _, err := os.Stat(svc.CachePath()); err != nil {
		t.Fatalf("expected cache file %s: %v", svc.CachePath(), err)
	}
	hydrated := trade.NewMetadataService(dir, nil, nil)
	if err := hydrated.LoadCached(); err != nil {
		t.Fatalf("LoadCached failed: %v", err)
	}
	if hydrated.StatsCount() != len(snap.Stats) || hydrated.ItemsCount() != len(snap.Items) {
		t.Fatalf("hydrated counts mismatch: stats=%d items=%d", hydrated.StatsCount(), hydrated.ItemsCount())
	}

	// Verify O(1) modifier-to-stat-ID resolution across positive, range, negative, polarity-swapped,
	// implicit, and rune (socketed) modifiers.
	cases := []struct {
		kind item.ModKind
		text string
		want string
	}{
		{item.ModExplicit, "+40% to Lightning Resistance", "explicit.stat_lightning_res"},
		{item.ModExplicit, "Adds 24 to 42 Physical Damage", "explicit.stat_phys_dmg"},
		{item.ModExplicit, "-10% to Fire Resistance", "explicit.stat_fire_res"},
		{item.ModExplicit, "12% reduced Attribute Requirements", "explicit.stat_attr_req"},
		{item.ModImplicit, "+7 to all Attributes", "implicit.stat_all_attr"},
		{item.ModExplicit, "75% increased Physical Damage", "explicit.stat_inc_phys"},
		{item.ModSocketed, "20% increased Physical Damage", "rune.stat_inc_phys"},
		{item.ModSocketed, "+12% to Fire Resistance", "rune.stat_fire_res"},
	}
	for _, tc := range cases {
		got, ok := hydrated.ResolveStatID(tc.kind, tc.text)
		if !ok || got.ID != tc.want {
			t.Errorf("ResolveStatID(%q, %q) = (%+v, %v), want %q", tc.kind, tc.text, got, ok, tc.want)
		}
	}

	// Non-unique base entry should win over a Unique row sharing the same Type.
	base, ok := hydrated.LookupBaseType("Gothic Quarterstaff")
	if !ok || base.Unique || base.Category != "Weapons" {
		t.Fatalf("unexpected LookupBaseType result: %+v, ok=%v", base, ok)
	}
}

func TestMetadataSyncSessionRequiredPreservesExistingCache(t *testing.T) {
	dir := t.TempDir()
	okTransport := &stubTransport{handler: sampleMetadataHandler}
	svc := trade.NewMetadataService(dir, okTransport, nil)
	if _, err := svc.Sync(context.Background()); err != nil {
		t.Fatalf("seed sync failed: %v", err)
	}

	for _, tc := range []struct {
		name string
		resp trade.Response
	}{
		{"http 401", trade.Response{StatusCode: http.StatusUnauthorized}},
		{"http 403", trade.Response{StatusCode: http.StatusForbidden}},
		{"cloudflare html 200", trade.Response{
			StatusCode: http.StatusOK,
			Headers:    map[string]string{"content-type": "text/html; charset=utf-8"},
			Body:       []byte("<!DOCTYPE html><html><title>Just a moment...</title></html>"),
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failing := trade.NewMetadataService(dir, &stubTransport{
				handler: func(trade.Request) (trade.Response, error) { return tc.resp, nil },
			}, nil)
			if err := failing.LoadCached(); err != nil {
				t.Fatalf("LoadCached failed: %v", err)
			}

			_, err := failing.Sync(context.Background())
			if !trade.IsSessionRequired(err) {
				t.Fatalf("expected ErrSessionRequired, got %v", err)
			}
			var sr *trade.SessionRequiredError
			if !errors.As(err, &sr) {
				t.Fatalf("expected *SessionRequiredError, got %T", err)
			}
			if failing.StatsCount() == 0 || len(failing.Leagues()) == 0 {
				t.Fatalf("existing cached metadata must be preserved on SessionRequired failure")
			}
		})
	}
}

var rpcIDRe = regexp.MustCompile(`"id":"([0-9a-f]+)"`)

func TestWebViewBridgeOriginGuardsAndRPCCorrelation(t *testing.T) {
	var (
		bridge   *trade.WebViewBridge
		lastEval string
	)

	bridge = trade.NewWebViewBridge(func(js string) error {
		lastEval = js
		m := rpcIDRe.FindStringSubmatch(js)
		if len(m) != 2 {
			t.Errorf("missing rpc id in generated JS")
			return nil
		}
		id := m[1]

		go func() {
			// Spoofed replies from wrong window, iframe, or untrusted origin must all be ignored.
			spoofBody, _ := json.Marshal(map[string]any{
				"type": "lvd:trade-rpc", "id": id, "status": 200, "body": `{"result":["spoofed"]}`,
			})
			bridge.HandleRawMessage("settings", "https://www.pathofexile.com/trade2", "https://www.pathofexile.com/trade2", string(spoofBody))
			bridge.HandleRawMessage(trade.TradeBrowserWindowName, "https://www.pathofexile.com/iframe", "https://www.pathofexile.com/trade2", string(spoofBody))
			bridge.HandleRawMessage(trade.TradeBrowserWindowName, "https://evil.example/trade2", "https://evil.example/trade2", string(spoofBody))

			// Legitimate main-frame reply from https://www.pathofexile.com succeeds.
			realBody, _ := json.Marshal(map[string]any{
				"type":    "lvd:trade-rpc",
				"id":      id,
				"status":  200,
				"headers": map[string]string{"content-type": "application/json", "x-rate-limit-ip-state": "1:5:0"},
				"body":    `{"result":[]}`,
			})
			bridge.HandleRawMessage(trade.TradeBrowserWindowName, "https://www.pathofexile.com/trade2", "https://www.pathofexile.com/trade2", string(realBody))
		}()
		return nil
	})
	bridge.MarkReady()

	resp, err := bridge.Do(context.Background(), trade.Request{
		Method:  http.MethodGet,
		Path:    trade.PathLeagues,
		Headers: map[string]string{"User-Agent": trade.UserAgent, "Accept": "application/json"},
	})
	if err != nil {
		t.Fatalf("Do failed: %v", err)
	}
	if resp.StatusCode != 200 || string(resp.Body) != `{"result":[]}` {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if resp.Header("X-Rate-Limit-Ip-State") != "1:5:0" {
		t.Fatalf("expected rate-limit header preserved, got %q", resp.Header("X-Rate-Limit-Ip-State"))
	}
	// Forbidden Fetch API User-Agent header should not be injected into JS fetch() headers.
	if strings.Contains(lastEval, `"User-Agent"`) {
		t.Fatalf("expected JS fetch headers to omit forbidden User-Agent header")
	}

	// Disallowed path must be rejected before evaluating JS.
	if _, err := bridge.Do(context.Background(), trade.Request{Path: "https://evil.example/api/trade2/data/leagues"}); err == nil {
		t.Fatalf("expected disallowed path error")
	}
}

func TestWebViewBridgeWrongOriginMapsToSessionRequired(t *testing.T) {
	var bridge *trade.WebViewBridge
	bridge = trade.NewWebViewBridge(func(js string) error {
		m := rpcIDRe.FindStringSubmatch(js)
		id := m[1]
		go func() {
			msg, _ := json.Marshal(map[string]any{
				"type": "lvd:trade-rpc", "id": id, "wrongOrigin": true,
			})
			bridge.HandleRawMessage(trade.TradeBrowserWindowName, "https://steamcommunity.com/openid/login", "https://steamcommunity.com/openid/login", string(msg))
		}()
		return nil
	})
	bridge.MarkReady()

	_, err := bridge.Do(context.Background(), trade.Request{Path: trade.PathLeagues})
	if !trade.IsSessionRequired(err) {
		t.Fatalf("expected ErrSessionRequired on wrongOrigin, got %v", err)
	}
}
