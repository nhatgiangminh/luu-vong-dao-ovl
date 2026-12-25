package lootfilter

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/nhatgiangminh/luu-vong-dao-ovl/internal/config"
)

const (
	// Strict allowlisted HTTPS prefix for official NeverSink PoE2 strictness presets.
	DefaultNeverSinkBaseURL = "https://raw.githubusercontent.com/NeverSinkDev/NeverSink-Filter-for-PoE2/main/"
	neverSinkHTTPTimeout    = 20 * time.Second
)

// NeverSinkPreset describes one of the 7 official NeverSink PoE2 strictness levels
// along with its local offline cache state.
type NeverSinkPreset struct {
	ID        string    `json:"id"`
	Label     string    `json:"label"`
	FileName  string    `json:"fileName"`
	Cached    bool      `json:"cached"`
	CachePath string    `json:"cachePath,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

// Ordered allowlist matching the exact filenames in github.com/NeverSinkDev/NeverSink-Filter-for-PoE2 (main).
var officialNeverSinkPresets = []NeverSinkPreset{
	{ID: "0-SOFT", Label: "0 — Soft", FileName: "NeverSink's filter 2 - 0-SOFT.filter"},
	{ID: "1-REGULAR", Label: "1 — Regular", FileName: "NeverSink's filter 2 - 1-REGULAR.filter"},
	{ID: "2-SEMI-STRICT", Label: "2 — Semi-Strict", FileName: "NeverSink's filter 2 - 2-SEMI-STRICT.filter"},
	{ID: "3-STRICT", Label: "3 — Strict", FileName: "NeverSink's filter 2 - 3-STRICT.filter"},
	{ID: "4-VERY-STRICT", Label: "4 — Very Strict", FileName: "NeverSink's filter 2 - 4-VERY-STRICT.filter"},
	{ID: "5-UBER-STRICT", Label: "5 — Uber Strict", FileName: "NeverSink's filter 2 - 5-UBER-STRICT.filter"},
	{ID: "6-UBER-PLUS-STRICT", Label: "6 — Uber Plus Strict", FileName: "NeverSink's filter 2 - 6-UBER-PLUS-STRICT.filter"},
}

// NeverSinkDownloader downloads and caches official NeverSink PoE2 strictness presets
// atomically under %APPDATA%\luu-vong-dao-ovl\filters\neversink\.
type NeverSinkDownloader struct {
	cacheDir   string
	baseURL    string
	httpClient *http.Client
}

// NewNeverSinkDownloader constructs a production downloader strictly pinned to DefaultNeverSinkBaseURL.
func NewNeverSinkDownloader(cacheDir string, httpClient *http.Client) (*NeverSinkDownloader, error) {
	if strings.TrimSpace(cacheDir) == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("resolve user config dir: %w", err)
		}
		cacheDir = filepath.Join(base, config.AppDirName, "filters", "neversink")
	}
	return newNeverSinkDownloaderWithBaseURL(cacheDir, DefaultNeverSinkBaseURL, httpClient, false)
}

func newNeverSinkDownloaderWithBaseURL(cacheDir, baseURL string, httpClient *http.Client, allowHTTP bool) (*NeverSinkDownloader, error) {
	baseURL = strings.TrimSpace(baseURL)
	parsedBase, err := url.Parse(baseURL)
	if err != nil || parsedBase.Host == "" {
		return nil, fmt.Errorf("invalid NeverSink base URL %q", baseURL)
	}
	if !allowHTTP && !strings.EqualFold(parsedBase.Scheme, "https") {
		return nil, fmt.Errorf("NeverSink base URL must use HTTPS: %q", baseURL)
	}
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	allowedPrefix := parsedBase.Path
	if !strings.HasSuffix(allowedPrefix, "/") {
		allowedPrefix += "/"
	}

	client := cloneClientWithSafeRedirects(httpClient, parsedBase.Scheme, parsedBase.Host, allowedPrefix)
	return &NeverSinkDownloader{
		cacheDir:   cacheDir,
		baseURL:    baseURL,
		httpClient: client,
	}, nil
}

// ListPresets returns all 7 official NeverSink PoE2 presets annotated with local offline cache status.
func (d *NeverSinkDownloader) ListPresets() []NeverSinkPreset {
	out := make([]NeverSinkPreset, len(officialNeverSinkPresets))
	for i, p := range officialNeverSinkPresets {
		cp := p
		cachePath := d.CachePath(p.ID)
		if info, err := os.Stat(cachePath); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			cp.Cached = true
			cp.CachePath = cachePath
			cp.UpdatedAt = info.ModTime().UTC()
		}
		out[i] = cp
	}
	return out
}

// CachePath returns the local cached file path for an allowlisted preset ID.
func (d *NeverSinkDownloader) CachePath(presetID string) string {
	p, ok := lookupNeverSinkPreset(presetID)
	if !ok {
		return ""
	}
	return filepath.Join(d.cacheDir, p.ID+".filter")
}

// LoadCached reads a previously downloaded NeverSink preset from disk without network I/O.
// Returns ok=false if the cached file is missing, empty, or corrupted so callers transparently re-download.
func (d *NeverSinkDownloader) LoadCached(presetID string) (string, bool, error) {
	p, ok := lookupNeverSinkPreset(presetID)
	if !ok {
		return "", false, fmt.Errorf("unsupported NeverSink preset %q", presetID)
	}
	cachePath := filepath.Join(d.cacheDir, p.ID+".filter")
	raw, err := ReadBaseFilterFile(cachePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", false, nil
		}
		return "", false, err
	}
	content := cleanFilterText(raw)
	if !looksLikePoEFilter(content) {
		return "", false, nil
	}
	return content, true, nil
}

// Download fetches an allowlisted NeverSink PoE2 preset over HTTPS (enforcing strict URL prefix,
// same-repo redirect guard, 10 MiB response limit, and PoE2 filter content check) and caches it atomically.
func (d *NeverSinkDownloader) Download(ctx context.Context, presetID string) (string, error) {
	p, ok := lookupNeverSinkPreset(presetID)
	if !ok {
		return "", fmt.Errorf("unsupported NeverSink preset %q", presetID)
	}
	if ctx == nil {
		ctx = context.Background()
	}

	targetURL := d.baseURL + url.PathEscape(p.FileName)
	if !strings.HasPrefix(targetURL, d.baseURL) {
		return "", fmt.Errorf("resolved URL %q escaped allowlisted NeverSink prefix", targetURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return "", fmt.Errorf("build NeverSink request: %w", err)
	}
	req.Header.Set("User-Agent", "LuuVongDao-Overlay/1.2 (Path of Exile 2 Loot Filter)")

	resp, err := d.httpClient.Do(req)
	if err != nil {
		return "", fmt.Errorf("download NeverSink preset %s: %w", p.ID, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download NeverSink preset %s: HTTP %d", p.ID, resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, MaxBaseFilterBytes+1))
	if err != nil {
		return "", fmt.Errorf("read NeverSink preset %s: %w", p.ID, err)
	}
	if len(data) > MaxBaseFilterBytes {
		return "", fmt.Errorf("NeverSink preset %s exceeds maximum allowed size (%d bytes)", p.ID, MaxBaseFilterBytes)
	}

	content := cleanFilterText(string(data))
	if !looksLikePoEFilter(content) {
		return "", fmt.Errorf("NeverSink preset %s response does not appear to be a valid PoE2 .filter file", p.ID)
	}

	cachePath := filepath.Join(d.cacheDir, p.ID+".filter")
	if err := writeFileAtomic(cachePath, "neversink-*.tmp", []byte(content)); err != nil {
		return "", fmt.Errorf("cache NeverSink preset %s: %w", p.ID, err)
	}
	return content, nil
}

func lookupNeverSinkPreset(presetID string) (NeverSinkPreset, bool) {
	want := strings.ToUpper(strings.TrimSpace(presetID))
	for _, p := range officialNeverSinkPresets {
		if p.ID == want {
			return p, true
		}
	}
	return NeverSinkPreset{}, false
}

// looksLikePoEFilter ensures a downloaded or cached preset actually contains at least one PoE2
// Show/Hide/Minimal rule line (rejecting HTML error pages, empty files, or corrupt cache data).
func looksLikePoEFilter(content string) bool {
	for _, rawLine := range strings.Split(content, "\n") {
		line := strings.TrimSpace(rawLine)
		if hasPoEBlockKeyword(line, "Show") || hasPoEBlockKeyword(line, "Hide") || hasPoEBlockKeyword(line, "Minimal") {
			return true
		}
	}
	return false
}

func cloneClientWithSafeRedirects(base *http.Client, allowedScheme, allowedHost, allowedPathPrefix string) *http.Client {
	var c http.Client
	if base != nil {
		c = *base
	}
	if c.Timeout <= 0 {
		c.Timeout = neverSinkHTTPTimeout
	}
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if !strings.EqualFold(req.URL.Scheme, allowedScheme) || !strings.EqualFold(req.URL.Host, allowedHost) {
			return fmt.Errorf("refusing redirect outside allowlisted NeverSink host %q -> %q", allowedHost, req.URL.Host)
		}
		// Enforce path-prefix allowlist so same-host redirects on multi-tenant raw.githubusercontent.com
		// cannot pivot into an untrusted repository.
		cleanPath := path.Clean(req.URL.Path)
		if !strings.HasPrefix(cleanPath, allowedPathPrefix) {
			return fmt.Errorf("refusing redirect outside allowlisted NeverSink repository path %q -> %q", allowedPathPrefix, cleanPath)
		}
		return nil
	}
	return &c
}
