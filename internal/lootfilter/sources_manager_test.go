package lootfilter

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDiscoverBaseFilters_OnlineAndLocalExcludesGeneratedOutput(t *testing.T) {
	// Missing directory returns empty slice cleanly without error.
	empty, err := DiscoverBaseFilters(filepath.Join(t.TempDir(), "does-not-exist"))
	if err != nil || len(empty) != 0 {
		t.Fatalf("expected empty result for missing dir, got (%v, %v)", empty, err)
	}

	poe2Dir := t.TempDir()
	onlineDir := filepath.Join(poe2Dir, "OnlineFilters")
	if err := os.MkdirAll(onlineDir, 0o755); err != nil {
		t.Fatalf("MkdirAll OnlineFilters: %v", err)
	}

	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	write(filepath.Join(onlineDir, "GGG_Followed.filter"), "Show\n    Class == \"Currency\"\n")
	write(filepath.Join(onlineDir, "Alpha_Online.filter"), "Show\n")
	write(filepath.Join(poe2Dir, "LocalCustom.filter"), "Show\n")
	write(filepath.Join(poe2Dir, OutputFileName), "Show\n") // MUST be excluded
	write(filepath.Join(poe2Dir, "notes.txt"), "ignore me")
	write(filepath.Join(poe2Dir, ".filter"), "ignore unnamed")
	if err := os.MkdirAll(filepath.Join(poe2Dir, "subdir.filter"), 0o755); err != nil {
		t.Fatalf("MkdirAll subdir.filter: %v", err)
	}

	found, err := DiscoverBaseFilters(poe2Dir)
	if err != nil {
		t.Fatalf("DiscoverBaseFilters: %v", err)
	}
	if len(found) != 3 {
		t.Fatalf("expected 3 discovered filters (2 online + 1 local), got %d: %+v", len(found), found)
	}
	if !found[0].Online || found[0].Name != "Alpha_Online.filter" {
		t.Fatalf("expected Alpha_Online.filter first (Online), got %+v", found[0])
	}
	if !found[1].Online || found[1].Name != "GGG_Followed.filter" {
		t.Fatalf("expected GGG_Followed.filter second (Online), got %+v", found[1])
	}
	if found[2].Online || found[2].Name != "LocalCustom.filter" {
		t.Fatalf("expected LocalCustom.filter third (local), got %+v", found[2])
	}

	// Self-recursion guard: ReadBaseFilterFile must refuse reading LuuVongDao_Dynamic.filter
	// as well as hardlinks/symlinks pointing to it, and must enforce the 10 MiB size ceiling.
	outFile := filepath.Join(poe2Dir, OutputFileName)
	if _, err := ReadBaseFilterFile(outFile); err == nil {
		t.Fatalf("expected ReadBaseFilterFile to reject generated output %s", OutputFileName)
	}
	aliasLink := filepath.Join(poe2Dir, "AliasToDynamic.filter")
	if err := os.Symlink(outFile, aliasLink); err == nil {
		if _, err := ReadBaseFilterFile(aliasLink); err == nil {
			t.Fatalf("expected ReadBaseFilterFile to reject symlink pointing to %s", OutputFileName)
		}
		foundWithAlias, err := DiscoverBaseFilters(poe2Dir)
		if err != nil {
			t.Fatalf("DiscoverBaseFilters with alias: %v", err)
		}
		for _, f := range foundWithAlias {
			if f.Name == "AliasToDynamic.filter" {
				t.Fatalf("DiscoverBaseFilters should exclude symlink aliasing %s", OutputFileName)
			}
		}
	}

	// Enforce 10 MiB cap on oversized base filter files.
	oversizedPath := filepath.Join(poe2Dir, "Huge.filter")
	oversizedFile, err := os.Create(oversizedPath)
	if err != nil {
		t.Fatalf("create oversized file: %v", err)
	}
	if err := oversizedFile.Truncate(MaxBaseFilterBytes + 64); err != nil {
		_ = oversizedFile.Close()
		t.Fatalf("truncate oversized file: %v", err)
	}
	_ = oversizedFile.Close()
	if _, err := ReadBaseFilterFile(oversizedPath); err == nil {
		t.Fatalf("expected ReadBaseFilterFile to reject >10 MiB file")
	}

	// Verify built-in Minimal PoE2 template uses valid PoE2 0.2+ classes (no invalid Spirit Gems / Socketable).
	minTemplate := MinimalPoE2BaseFilter()
	for _, forbidden := range []string{`"Spirit Gems"`, `"Socketable"`} {
		if strings.Contains(minTemplate, forbidden) {
			t.Errorf("MinimalPoE2BaseFilter contains invalid PoE2 class %s", forbidden)
		}
	}
	for _, required := range []string{`Class == "Skill Gems" "Support Gems"`, `"Augment"`, `"Uncut Spirit Gem"`} {
		if !strings.Contains(minTemplate, required) {
			t.Errorf("MinimalPoE2BaseFilter missing expected PoE2 rule %s", required)
		}
	}
}

func TestNeverSinkDownloader_CacheOfflineAndSecurityGuards(t *testing.T) {
	var requestedPaths []string
	var serverMode string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestedPaths = append(requestedPaths, r.URL.Path)
		switch serverMode {
		case "redirect-external":
			http.Redirect(w, r, "https://evil.example/payload.filter", http.StatusFound)
		case "redirect-other-repo":
			http.Redirect(w, r, "/attacker/evil-repo/main/payload.filter", http.StatusFound)
		case "html":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html><body>Not Found</body></html>"))
		case "oversized":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Show\n" + strings.Repeat("a", MaxBaseFilterBytes+32)))
		default:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("# NeverSink PoE2\nShow\n    Class == \"Waystones\"\n"))
		}
	}))
	defer srv.Close()

	cacheDir := filepath.Join(t.TempDir(), "neversink")
	dl, err := newNeverSinkDownloaderWithBaseURL(cacheDir, srv.URL+"/NeverSinkDev/NeverSink-Filter-for-PoE2/main/", srv.Client(), true)
	if err != nil {
		t.Fatalf("newNeverSinkDownloaderWithBaseURL: %v", err)
	}

	// Production constructor / HTTPS check rejects plain HTTP when allowHTTP=false.
	if _, err := newNeverSinkDownloaderWithBaseURL(cacheDir, "http://raw.githubusercontent.com/foo/", nil, false); err == nil {
		t.Fatalf("expected non-HTTPS base URL to be rejected")
	}

	// Reject unknown / traversal preset IDs before any network call.
	for _, badID := range []string{"", "../evil", "99-UNKNOWN"} {
		if _, err := dl.Download(context.Background(), badID); err == nil {
			t.Errorf("expected Download(%q) to be rejected", badID)
		}
	}

	// Reject cross-host redirects, same-host cross-repo redirects, HTML non-filter responses, and >10 MiB bodies.
	serverMode = "redirect-external"
	if _, err := dl.Download(context.Background(), "2-SEMI-STRICT"); err == nil {
		t.Fatalf("expected cross-host redirect to be blocked")
	}
	serverMode = "redirect-other-repo"
	if _, err := dl.Download(context.Background(), "2-SEMI-STRICT"); err == nil {
		t.Fatalf("expected same-host cross-repo redirect to be blocked")
	}
	serverMode = "html"
	if _, err := dl.Download(context.Background(), "2-SEMI-STRICT"); err == nil {
		t.Fatalf("expected HTML response to be rejected")
	}
	serverMode = "oversized"
	if _, err := dl.Download(context.Background(), "2-SEMI-STRICT"); err == nil {
		t.Fatalf("expected >10 MiB response to be rejected")
	}

	// Valid download fetches exact NeverSink PoE2 filename, caches atomically, and serves offline.
	serverMode = "ok"
	requestedPaths = nil
	content, err := dl.Download(context.Background(), "2-SEMI-STRICT")
	if err != nil {
		t.Fatalf("Download valid preset: %v", err)
	}
	if !strings.Contains(content, "Waystones") {
		t.Fatalf("unexpected downloaded content: %q", content)
	}
	if len(requestedPaths) != 1 || requestedPaths[0] != "/NeverSinkDev/NeverSink-Filter-for-PoE2/main/NeverSink's filter 2 - 2-SEMI-STRICT.filter" {
		t.Fatalf("unexpected requested path: %v", requestedPaths)
	}

	// Corrupt/empty local cache file must return ok=false so callers transparently re-download.
	if err := os.WriteFile(dl.CachePath("2-SEMI-STRICT"), []byte(""), 0o644); err != nil {
		t.Fatalf("corrupt cache file: %v", err)
	}
	if _, ok, err := dl.LoadCached("2-SEMI-STRICT"); err != nil || ok {
		t.Fatalf("expected empty/corrupt cache to report ok=false, got ok=%v err=%v", ok, err)
	}
	if _, err := dl.Download(context.Background(), "2-SEMI-STRICT"); err != nil {
		t.Fatalf("re-download after corrupt cache: %v", err)
	}

	// Shut down server and confirm offline cache still loads cleanly and ListPresets reports Cached=true.
	srv.Close()
	cached, ok, err := dl.LoadCached("2-SEMI-STRICT")
	if err != nil || !ok || cached != content {
		t.Fatalf("expected offline LoadCached to return cached content (ok=%v err=%v)", ok, err)
	}

	foundCached := false
	for _, p := range dl.ListPresets() {
		if p.ID == "2-SEMI-STRICT" {
			foundCached = p.Cached && p.CachePath != ""
		}
	}
	if !foundCached {
		t.Fatalf("expected ListPresets to report 2-SEMI-STRICT as cached")
	}
}

func TestManager_AllFourSourcesAndAutoSyncPreservesOverrides(t *testing.T) {
	cfgDir := t.TempDir()
	poe2Dir := filepath.Join(t.TempDir(), "Path of Exile 2")
	onlineDir := filepath.Join(poe2Dir, "OnlineFilters")
	if err := os.MkdirAll(onlineDir, 0o755); err != nil {
		t.Fatalf("MkdirAll OnlineFilters: %v", err)
	}

	// Seed a read-only OnlineFilters file and verify it is NEVER modified.
	onlineFilterPath := filepath.Join(onlineDir, "Followed_League.filter")
	onlineFilterBody := "# GGG Followed Filter\nShow\n    BaseType == \"Gold\"\n"
	if err := os.WriteFile(onlineFilterPath, []byte(onlineFilterBody), 0o644); err != nil {
		t.Fatalf("write online filter: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("# NeverSink Strict\nShow\n    Class == \"Waystones\"\n"))
	}))
	defer srv.Close()

	store, err := NewStore(cfgDir)
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	ns, err := newNeverSinkDownloaderWithBaseURL(filepath.Join(cfgDir, "filters", "neversink"), srv.URL+"/", srv.Client(), true)
	if err != nil {
		t.Fatalf("newNeverSinkDownloaderWithBaseURL: %v", err)
	}

	fixedNow := time.Date(2026, 12, 25, 3, 0, 0, 0, time.UTC)
	mgr, err := NewManager(store, ns, poe2Dir, "", func() time.Time { return fixedNow })
	if err != nil {
		t.Fatalf("NewManager: %v", err)
	}

	snap := sampleLootCatalog()

	// 0. Zero-time Status.LastExportedAt and NeverSinkPreset.UpdatedAt must be omitted in JSON (never 0001-01-01).
	rawStatus, err := json.Marshal(mgr.Status())
	if err != nil {
		t.Fatalf("marshal zero status: %v", err)
	}
	if strings.Contains(string(rawStatus), "lastExportedAt") || strings.Contains(string(rawStatus), "0001-01-01") {
		t.Fatalf("expected zero LastExportedAt omitted from JSON, got %s", string(rawStatus))
	}
	rawPresets, err := json.Marshal(mgr.ListNeverSinkPresets())
	if err != nil {
		t.Fatalf("marshal uncached presets: %v", err)
	}
	if strings.Contains(string(rawPresets), "updatedAt") || strings.Contains(string(rawPresets), "0001-01-01") {
		t.Fatalf("expected zero preset UpdatedAt omitted from JSON, got %s", string(rawPresets))
	}

	// 1. Default config has Enabled=false -> OnCatalogRefreshed must NOT write any output file yet.
	mgr.OnCatalogRefreshed(context.Background(), snap)
	outPath := filepath.Join(poe2Dir, OutputFileName)
	if _, err := os.Stat(outPath); !os.IsNotExist(err) {
		t.Fatalf("expected no output file while lootfilter is disabled")
	}

	// 2. Enable with Built-in Minimal PoE2 + Fixed-Pin Tier Override + Custom Rule -> OnCatalogRefreshed exports!
	cfg := mgr.Config()
	cfg.Enabled = true
	cfg.AutoSync = true
	cfg.BaseSource.Mode = BaseModeMinimal
	cfg.Overrides["orb of alchemy"] = TierHigh
	cfg.CustomRules = []CustomRule{
		{ID: "c1", Name: "Show Scrolls", Enabled: true, RawBlock: "Show\n    BaseType == \"Scroll of Wisdom\""},
	}
	if _, err := mgr.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig minimal: %v", err)
	}

	mgr.OnCatalogRefreshed(context.Background(), snap)
	written, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("expected auto-sync to write %s: %v", outPath, err)
	}
	text := string(written)
	if !strings.Contains(text, "Built-in Minimal PoE2 Base Filter") ||
		!strings.Contains(text, `BaseType == "Scroll of Wisdom"`) ||
		!strings.Contains(text, `BaseType == "Greater Jeweller's Orb" "Orb of Alchemy"`) {
		t.Fatalf("compiled minimal filter missing expected sections/override:\n%s", text)
	}
	if st := mgr.Status(); st.LastError != "" || st.LastLeague != snap.League || st.LastBaseSource != "Built-in Minimal PoE2" {
		t.Fatalf("unexpected manager status after minimal export: %+v", st)
	}

	// 3. Switch to Detected OnlineFilters\ source -> reads cleanly and NEVER mutates OnlineFilters\.
	cfg.BaseSource = BaseSourceConfig{Mode: BaseModeDetected, Path: onlineFilterPath}
	if _, err := mgr.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig detected: %v", err)
	}
	if _, err := mgr.SyncAndExport(context.Background(), snap); err != nil {
		t.Fatalf("SyncAndExport detected: %v", err)
	}
	written, _ = os.ReadFile(outPath)
	if !strings.Contains(string(written), "# GGG Followed Filter") {
		t.Fatalf("expected GGG Followed Filter appended in output")
	}
	onlineAfter, _ := os.ReadFile(onlineFilterPath)
	if string(onlineAfter) != onlineFilterBody {
		t.Fatalf("OnlineFilters source file was unexpectedly modified")
	}

	// 4. Switch to NeverSink preset -> downloads once, then works offline when server shuts down.
	cfg.BaseSource = BaseSourceConfig{Mode: BaseModeNeverSink, NeverSinkPreset: "3-STRICT"}
	if _, err := mgr.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig neversink: %v", err)
	}
	if _, err := mgr.SyncAndExport(context.Background(), snap); err != nil {
		t.Fatalf("SyncAndExport neversink online: %v", err)
	}
	srv.Close()
	if _, err := mgr.SyncAndExport(context.Background(), snap); err != nil {
		t.Fatalf("SyncAndExport neversink offline cache failed: %v", err)
	}
	written, _ = os.ReadFile(outPath)
	if !strings.Contains(string(written), "# NeverSink Strict") {
		t.Fatalf("expected NeverSink Strict fallback in output")
	}

	// 5. BaseModeCustom reads a custom external path, rejects hardlink to generated output, and
	// Enabled=true + AutoSync=false skips background OnCatalogRefreshed.
	customFilterPath := filepath.Join(t.TempDir(), "MyPersonal.filter")
	if err := os.WriteFile(customFilterPath, []byte("# Personal Custom Base\nShow\n"), 0o644); err != nil {
		t.Fatalf("write custom filter: %v", err)
	}
	cfg.BaseSource = BaseSourceConfig{Mode: BaseModeCustom, Path: customFilterPath}
	cfg.AutoSync = false
	if _, err := mgr.SaveConfig(cfg); err != nil {
		t.Fatalf("SaveConfig custom: %v", err)
	}
	// AutoSync=false -> OnCatalogRefreshed must NOT overwrite the previous NeverSink output.
	mgr.OnCatalogRefreshed(context.Background(), snap)
	written, _ = os.ReadFile(outPath)
	if strings.Contains(string(written), "# Personal Custom Base") {
		t.Fatalf("AutoSync=false must not auto-regenerate on OnCatalogRefreshed")
	}
	// Manual SyncAndExport still exports Custom Base cleanly.
	if _, err := mgr.SyncAndExport(context.Background(), snap); err != nil {
		t.Fatalf("SyncAndExport custom: %v", err)
	}
	written, _ = os.ReadFile(outPath)
	if !strings.Contains(string(written), "# Personal Custom Base") {
		t.Fatalf("expected Personal Custom Base in manual export")
	}

	// Hardlink pointing to LuuVongDao_Dynamic.filter must be rejected by Manager self-recursion guard.
	hardlinkPath := filepath.Join(poe2Dir, "HardlinkAlias.filter")
	if err := os.Link(outPath, hardlinkPath); err == nil {
		cfg.BaseSource = BaseSourceConfig{Mode: BaseModeCustom, Path: hardlinkPath}
		_, _ = mgr.SaveConfig(cfg)
		if _, err := mgr.SyncAndExport(context.Background(), snap); err == nil {
			t.Fatalf("expected hardlink to generated output to be rejected")
		}
	}

	// 6. ResetDefaultPalette restores Obsidian & Gold tiers while preserving Enabled, Overrides, and CustomRules.
	cfg.Tiers[0].FontSize = 20
	_, _ = mgr.SaveConfig(cfg)
	resetCfg, err := mgr.ResetDefaultPalette()
	if err != nil {
		t.Fatalf("ResetDefaultPalette: %v", err)
	}
	if resetCfg.Tiers[0].FontSize != 45 || !resetCfg.Enabled || resetCfg.Overrides["orb of alchemy"] != TierHigh || len(resetCfg.CustomRules) != 1 {
		t.Fatalf("ResetDefaultPalette did not preserve settings/overrides/rules cleanly: %+v", resetCfg)
	}
}
