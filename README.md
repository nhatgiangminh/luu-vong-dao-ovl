# Lưu Vong Đạo Overlay

A lightweight, 100% client-side, open-source Windows price-check overlay and economy-driven dynamic loot filter for **Path of Exile 2**.

Built with Go + Wails v3 (native WebView2), a thin pure-Go Win32 adapter, and React + TypeScript + Tailwind CSS. Designed to respect Path of Exile 2 Terms of Service and Official Trade2 API rate limits with zero game memory reading, zero graphics injection, zero continuous background OCR polling, and zero manual `POESESSID` handling.

## Features

- **Quick Check (Instant Local Pricing)**
  - Press the Unified Hotkey (default `Ctrl+D`, or an optional dedicated Quick Check shortcut) while hovering over standardized items in Inventory, Stash, Vendor, Trade, or Chat (Currency, Fragments, Runes, Soul Cores, Essences, Catalysts, Omens, Uncut Gems, and identified/unidentified Uniques).
  - Displays a frameless, click-through, non-activating **Quick Check Tooltip** near the cursor that auto-dismisses on cursor movement or timeout and restores your prior clipboard text.
  - Backed by a locally cached **Price Catalog** synced periodically from `poe.ninja` with automatic failover to `poe2scout` and stale-price indicators during upstream outages.
- **Ground Check (On-Demand Ground Label OCR)**
  - Press the dedicated **Ground Check Hotkey** (default `Ctrl+Shift+D`, configurable or clearable in Settings) while pointing at a currency or league consumable label lying on the ground.
  - Captures a small cursor-centered region (~420x90px) via pure-Go Win32 GDI, applies filter-color-agnostic adaptive contrast preprocessing, and invokes Windows 10/11 native `Windows.Media.Ocr` through a lazily started hidden worker (0 MB RAM if unused).
  - Strictly scoped to standardized currencies and league consumables (including stack counts such as `3x Exalted Orb`), excluding Gear, Uniques, and Gems, and displays valuations in **Quick Check Tooltip** with an explicit `OCR` badge. Never triggered automatically on `Ctrl+D` misses.
- **Gear Check (Live Official Trade2 Pricing)**
  - Pressing the Unified Hotkey on identified Rare or Magic gear (Weapons, Armour, Jewellery, Charms, Flasks, Jewels, Waystones, Precursor Tablets) opens the interactive **Gear Check Panel** without firing any automatic API query.
  - Parses PoE2 `Ctrl+Alt+C` (with `Ctrl+C` fallback) modifiers, tiers, prefixes/suffixes, and hybrid affixes, separates **Socketed Mods** (excluded by default), and computes 20% Quality **Normalized Gear Stats** (pDPS, eDPS, Total DPS, Armour, Evasion, Energy Shield).
  - **Smart Mod Pre-Selection** automatically pre-checks up to 3–4 top native modifiers (prioritizing Fractured, T1–T2, and slot/meta stats; excluding Socketed Mods and low-value filler; toggleable in Settings) with 1-click **Smart / All / None** buttons and minimalist tier highlighting (T1, T2, Fractured, Socketed, muted T3+).
  - Supports per-modifier and global **Mod Roll Tolerance** (lower-bound `-X%` or symmetric `±X%`).
  - On explicit **Search Market** (or `Enter`), queries Official Trade2 (`/api/trade2/search/poe2/{league}` + batched `/api/trade2/fetch` with at most 10 IDs per batch), prioritizes Instant Buyout / Merchant Tab listings, trims extreme outliers, formats a **Listing Summary** table (`Price | iLvl | Age`, median, 25th–75th percentile band) in your **Display Currency** (Chaos Orb, Exalted Orb, or Divine Orb), and provides a 1-click **Open on Trade Web** link.
- **Dynamic Loot Filter**
  - Opened from the System Tray (**Loot Filter...**), compiles a single atomic PoE2 filter file at `<Documents>\My Games\Path of Exile 2\LuuVongDao_Dynamic.filter` (OneDrive-aware via Windows `FOLDERID_Documents`) without ever modifying your source filters or PoE2's read-only `OnlineFilters\` folder.
  - Layers rules in strict PoE2 top-to-bottom priority: user **Custom Rules** -> 6 configurable **Economy Tiers** aligned 1-to-1 with NeverSink PoE2 (`S-Tier` through `E-Tier`, with built-in **Obsidian & Gold**, **Wraeclast Classic+**, and **Vaal Arcana** Filter Themes, a 6-stop **Starting Tier** slider for boxed vs. stock-plate/beam-colored labels, per-tier `Show`/`Hide`, font size `18–45`, RGBA colors, beams, minimap icons, and alert sounds) -> read-only **Base Filter** fallback (with optional non-destructive in-memory **Apply Theme to Base Filter** restyling).
  - Supports 4 read-only Base Filter sources: auto-discovered `OnlineFilters\` (GGG server-followed filters) & local `*.filter` files, 1-click download & offline caching of official NeverSink PoE2 strictness presets (`0-SOFT` through `6-UBER-PLUS-STRICT`), custom local `.filter` path, or built-in Minimal PoE2 template.
  - Persists global Fixed-Pin **Tier Overrides** in `lootfilter.json` so pinned items stay locked to your chosen tier across every **Price Catalog** auto-sync and league switch until reset to **Auto**, while protecting shared and multi-base Uniques via `MaxExalted` grouping.
- **Embedded Trade Browser & Resilience**
  - Uses an on-demand WebView2 **Trade Browser** (`https://www.pathofexile.com/trade2`) with persistent session storage so players establish and maintain a **Trade Session** natively without extracting cookies or bypassing Cloudflare.
  - Includes a dynamic header-driven rate limiter (`X-Rate-Limit-Rules`, `X-Rate-Limit-*-State`, `Retry-After`) with zero blind retries on HTTP `429` (live countdown banner), a 4-minute in-memory query cache, and 1-click **Open Trade Browser** recovery on HTTP `401`/`403`.
- **Settings Window & System Tray**
  - Accessible from the Windows System Tray (`Pause/Resume Hotkeys`, `Refresh Price Catalog`, `Sync Trade Metadata`, `Open Trade Browser...`, `Loot Filter...`, `Settings...`, `Quit`).
  - Live-rebindable global hotkeys (`Unified`, optional `Quick Check`, optional `Ground Check`) with OS conflict rollback, dynamic live League selector, **Smart Mod Pre-Selection** toggle, default **Mod Roll Tolerance**, **Display Currency**, and **Price Catalog** refresh interval.

## Architecture & Safety Boundaries

- **Input model:** Read-only clipboard **Item Snapshot** (`Ctrl+Alt+C` / `Ctrl+C`) with automatic text clipboard restoration, plus manual dedicated-hotkey **Ground Check** OCR on a ~420x90px cursor crop. No process memory reading, packet sniffing, DirectX/Vulkan hooking, or continuous background screen scanning.
- **Trade Session:** Authenticated Trade2 requests execute same-origin inside the embedded WebView2 Trade Browser with strict origin/main-frame/path guards and sensitive web permissions (camera, microphone, geolocation, notifications, clipboard read) denied.
- **Loot Filter Isolation:** `internal/lootfilter/` consumes read-only **Price Catalog** snapshots, never modifies `OnlineFilters\` or user source `.filter` files, and dispatches UI events exclusively to the dedicated `loot-filter` window.
- **Display mode:** Path of Exile 2 must run in **Windowed Fullscreen** or **Windowed** mode for overlays to render above the game window.
- **Documentation:** See [GLOSSARY.md](GLOSSARY.md) for canonical domain terms and [docs/adr/](docs/adr/) for Architecture Decision Records (0001–0005).

## Requirements

### Runtime (to run the built executable)

- **OS:** Windows 10 (64-bit) or Windows 11 (64-bit) with English OCR language pack installed for optional **Ground Check**
- **WebView2 Runtime:** Microsoft Edge WebView2 Runtime (pre-installed on Windows 11 and up-to-date Windows 10)
- **Game Display Mode:** Path of Exile 2 set to **Windowed Fullscreen** or **Windowed** (English client)

### Build Prerequisites (to build from source)

- **Git**
- **Go:** `1.27.1` or newer (or Go `1.21+` with default `GOTOOLCHAIN=auto`, which downloads the toolchain version specified in `go.mod` automatically)
- **Node.js:** `20.x` LTS or newer (includes `npm`)
- **C Compiler:** Not required. The production Windows executable builds in pure-Go mode (`CGO_ENABLED=0`).
- **Wails CLI:** Not required for building the production binary.

## Build from Source (Windows PowerShell)

### 1. Clone the repository

```powershell
git clone https://github.com/nhatgiangminh/luu-vong-dao-ovl.git
cd luu-vong-dao-ovl
```

### 2. Build the frontend assets

Go embeds `frontend/dist` directly into the executable (`//go:embed all:frontend/dist`), so the frontend must be built before compiling the Go binary.

```powershell
cd frontend
npm ci
npm run build
cd ..
```

### 3. Build the Windows executable

```powershell
$env:CGO_ENABLED = "0"
go build -ldflags="-s -w -H=windowsgui" -o build/luu-vong-dao-ovl.exe .
```

The standalone portable binary is written to `build/luu-vong-dao-ovl.exe`.

> Note: `-H=windowsgui` hides the background console window during normal use. If you want stdout/stderr logs visible in a terminal while debugging, build without `-H=windowsgui`:
>
> ```powershell
> $env:CGO_ENABLED = "0"
> go build -o build/luu-vong-dao-ovl-debug.exe .
> .\build\luu-vong-dao-ovl-debug.exe
> ```

## Usage & First Run

1. Launch Path of Exile 2 in **Windowed Fullscreen** or **Windowed** mode.
2. Run `build\luu-vong-dao-ovl.exe`. The app starts quietly in the **Windows System Tray** (bottom-right taskbar area).
3. **Price Catalog** syncs automatically on first launch for **Quick Check**. Hover over currency, fragments, runes, or uniques in your Inventory/Stash and press `Ctrl+D` (default).
4. For currencies or league consumables lying on the ground, point at the drop label and press `Ctrl+Shift+D` (default **Ground Check** hotkey).
5. For **Gear Check** and live PoE2 league sync, right-click the tray icon and choose **Open Trade Browser...** if prompted to sign in or complete a Cloudflare check on `https://www.pathofexile.com/trade2`. Close the window when finished; your session stays persisted locally.
6. For **Dynamic Loot Filter**, right-click the tray icon and choose **Loot Filter...**, select your read-only Base Filter source (such as a GGG followed filter from `OnlineFilters\`, a 1-click NeverSink PoE2 preset, or Built-in Minimal PoE2), customize Economy Tiers or pin **Tier Overrides**, enable the filter, and click **Sync & Export Filter**. In Path of Exile 2 (**Options -> Game -> Item Filter**), select `LuuVongDao_Dynamic` once and click **Reload** whenever you want to load refreshed economy tiers.
7. Right-click the tray icon and choose **Settings...** to select your active PoE2 league, rebind hotkeys, toggle **Smart Mod Pre-Selection**, or adjust **Mod Roll Tolerance**, **Display Currency**, and **Price Catalog** refresh interval.

## Running Tests

### Frontend unit & UI tests (Vitest + React Testing Library)

```powershell
cd frontend
npm test
npm run build
cd ..
```

### Backend unit & Application Seam tests (Go)

```powershell
$env:CGO_ENABLED = "0"
go vet ./...
go test -v -count=1 ./...
```

> Note: `go test -race ./...` requires CGO and a Windows C compiler (such as MinGW-w64 GCC) in `PATH` with `$env:CGO_ENABLED = "1"`.

## Local Data Storage

All application state is stored locally under `%APPDATA%\luu-vong-dao-ovl\`:

| Path | Purpose |
| --- | --- |
| `config.json` | User settings (hotkeys, active league, Smart Mod Pre-Selection, Mod Roll Tolerance, Display Currency, refresh cadence) |
| `lootfilter.json` | Global Dynamic Loot Filter settings (Obsidian & Gold Economy Tiers, Fixed-Pin Tier Overrides, Custom Rules, Base Filter source) |
| `filters\neversink\` | Offline cache of 1-click downloaded official NeverSink PoE2 strictness presets |
| `catalog_<league>.json` | Cached local **Price Catalog** snapshot for offline/instant **Quick Check**, **Ground Check**, and **Dynamic Loot Filter** |
| `trade2_metadata.json` | Cached Official Trade2 static metadata (leagues, stat IDs, item base types) |
| `webview2\` | Persistent WebView2 user profile and **Trade Session** cookies |

Generated PoE2 loot filter output is written atomically to `<Documents>\My Games\Path of Exile 2\LuuVongDao_Dynamic.filter`.

## Project Layout

```text
.
├── main.go                    # Wails v3 entrypoint, tray, windows, IPC bindings
├── assets/                    # Embedded System Tray icon
├── docs/adr/                  # Architecture Decision Records (0001-0005)
├── frontend/                  # React + TypeScript + Tailwind CSS UI (Tooltip, Gear Panel, Settings, Loot Filter)
├── internal/
│   ├── catalog/               # Price Catalog store, currency formatting, poe.ninja & poe2scout clients
│   ├── config/                # Atomic JSON config persistence
│   ├── item/                  # English PoE2 Item Snapshot parser, mod parser, Smart Mod Pre-Selection, 20% Quality stat normalization
│   ├── lootfilter/            # Dynamic Loot Filter store, Obsidian & Gold palette, classifier, compiler, source discovery, NeverSink downloader, Manager
│   ├── ocr/                   # Filter-agnostic adaptive contrast preprocessing, lazy Windows.Media.Ocr worker, scoped currency matcher
│   ├── overlay/               # Core application seam (hotkeys, clipboard preservation, Ground Check, valuation, settings, catalog sync hook)
│   ├── trade/                 # WebView2 Trade Session RPC, metadata sync, Trade2 search/fetch, valuation, rate limiter, cache
│   └── win32/                 # Pure-Go Win32 adapter (clipboard, cursor/DPI monitor bounds, GDI screen capture, non-activating tooltip)
└── GLOSSARY.md                # Canonical domain terminology
```
