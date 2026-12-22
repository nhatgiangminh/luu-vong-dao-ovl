package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	defaultUserAgent     = "luu-vong-dao-ovl/0.1 (+https://github.com/nhatgiangminh/luu-vong-dao-ovl)"
	maxOverviewBodyBytes = 16 << 20 // 16 MiB defensive cap per upstream response
	perRequestTimeout    = 8 * time.Second
)

// fetchJSON performs a bounded GET request with our application User-Agent and decodes JSON into out.
func fetchJSON(ctx context.Context, client *http.Client, endpoint string, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, perRequestTimeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, endpoint, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("User-Agent", defaultUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("http get %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status %d for %s", resp.StatusCode, endpoint)
	}

	limited := io.LimitReader(resp.Body, maxOverviewBodyBytes)
	if err := json.NewDecoder(limited).Decode(out); err != nil {
		return fmt.Errorf("decode %s: %w", endpoint, err)
	}
	return nil
}
