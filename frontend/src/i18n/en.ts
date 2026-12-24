// Externalized English UI strings structured for future v2 i18n.
// Note: Path of Exile 2 game domain terms (Quick Check, Gear Check, Price Catalog,
// Mod Roll Tolerance, Display Currency, Chaos Orb, Exalted Orb, Divine Orb, Trade Browser)
// remain canonical English across locales.
export const enStrings = {
  app: {
    title: "Lưu Vong Đạo Overlay",
    subtitle: "Path of Exile 2 Price-Check Settings",
    stateActive: "Active",
    statePaused: "Paused",
  },
  session: {
    requiredBanner:
      "Trade Session sign-in or Cloudflare verification required.",
    openTradeBrowser: "Open Trade Browser",
    syncTradeMetadata: "Sync Trade Metadata",
  },
  sections: {
    hotkeys: "Hotkeys",
    leagueAndCatalog: "League & Price Catalog",
    gearCheckDefaults: "Gear Check Defaults",
    pricingAndCurrency: "Display Currency",
    runtimeStatus: "Status & Storage",
  },
  hotkeys: {
    unifiedLabel: "Unified Hotkey",
    unifiedHelp:
      "Opens Quick Check Tooltip for standardized drops or Gear Check Panel for Rare/Magic gear.",
    quickCheckLabel: "Quick Check Shortcut (Optional)",
    quickCheckHelp:
      "Optional dedicated hotkey that always opens Quick Check Tooltip without stealing focus.",
    groundCheckLabel: "Ground Check Hotkey (OCR, Optional)",
    groundCheckHelp:
      "Dedicated on-demand OCR hotkey for currency & league drop labels on the ground (clear to disable).",
    recordButton: "Rebind",
    recordingHint: "Press key combo (Esc to cancel)...",
    clearButton: "Clear",
    notSet: "Not set",
  },
  league: {
    label: "Active League",
    help: "Drives both Price Catalog sync and live Gear Check Trade2 queries.",
    refreshIntervalLabel: "Price Catalog Refresh Interval (minutes)",
    refreshIntervalHelp: "Background sync cadence (5–240 minutes).",
    refreshNowButton: "Refresh Price Catalog",
  },
  tolerance: {
    percentLabel: "Default Mod Roll Tolerance (%)",
    percentHelp: "Initial roll relaxation range (0–50%) applied when Gear Check Panel opens.",
    modeLabel: "Default Tolerance Mode",
    modeMin: "Lower-bound only (-X%)",
    modeSymmetric: "Symmetric (±X%)",
    smartPreselectLabel: "Smart Mod Pre-Selection",
    smartPreselectHelp:
      "Pre-check up to 3–4 top native modifiers (T1–T2, Fractured, meta stats) when Gear Check Panel opens. Never auto-searches Trade2.",
  },
  currency: {
    label: "Display Currency",
    help: "Controls Chaos Orb, Exalted Orb, and Divine Orb display for Quick Check and Listing Summaries.",
    optionAuto: "Auto (Chaos / Exalted / Divine thresholds)",
    optionExalted: "Exalted Orb (ex)",
    optionDivine: "Divine Orb (div)",
    optionChaos: "Chaos Orb (chaos)",
  },
  status: {
    catalogLabel: "Price Catalog",
    catalogNotSynced: "Not synced yet",
    catalogIndexedSuffix: "items indexed",
    catalogViaPrefix: "via",
    catalogUpdatedPrefix: "updated",
    tradeMetaLabel: "Trade2 Metadata",
    tradeMetaNotSynced: "Not synced",
    tradeMetaStatsSuffix: "stats",
    tradeMetaItemsSuffix: "items",
    configPathLabel: "Config File",
  },
  actions: {
    save: "Save Settings",
    saving: "Saving...",
    reset: "Reset Unsaved",
    savedBanner: "Settings saved and applied live.",
  },
  errors: {
    loadFailed: "Failed to load overlay settings.",
    saveFailed: "Failed to save settings.",
    hotkeyConflict:
      "Hotkeys cannot share the same key combination.",
    invalidTolerance: "Mod Roll Tolerance must be between 0% and 50%.",
    invalidInterval: "Price Catalog refresh interval must be between 5 and 240 minutes.",
    openTradeBrowserFailed: "Failed to open Trade Browser.",
    syncTradeMetadataFailed: "Failed to sync Trade2 metadata.",
    refreshCatalogFailed: "Failed to refresh Price Catalog.",
  },
} as const;

export type UIStrings = typeof enStrings;
