import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { enStrings } from "../i18n/en";
import { LootFilterWindow } from "./LootFilterWindow";
import type {
  LootFilterConfig,
  LootFilterState,
  OverlayBridge,
  OverlayStatus,
} from "../lib/bridge";

const defaultObsidianConfig: LootFilterConfig = {
  enabled: true,
  autoSync: true,
  baseSource: {
    mode: "minimal",
    neversinkPreset: "2-SEMI-STRICT",
  },
  tiers: [
    {
      id: "tier_s",
      name: "S-Tier",
      minExalted: 100,
      useDivineThreshold: true,
      minDivines: 1,
      visible: true,
      fontSize: 45,
      bgColor: { r: 245, g: 198, b: 66, a: 250 },
      textColor: { r: 15, g: 12, b: 10, a: 255 },
      borderColor: { r: 255, g: 250, b: 230, a: 255 },
      beamColor: "Yellow",
      minimapIcon: { enabled: true, size: 0, color: "Yellow", shape: "Star" },
      alertSound: { enabled: true, id: 6, volume: 300 },
    },
    {
      id: "tier_a",
      name: "A-Tier",
      minExalted: 20,
      useDivineThreshold: false,
      visible: true,
      fontSize: 41,
      bgColor: { r: 7, g: 28, b: 26, a: 245 },
      textColor: { r: 94, g: 242, b: 200, a: 255 },
      borderColor: { r: 45, g: 212, b: 191, a: 255 },
      beamColor: "Cyan",
      minimapIcon: { enabled: true, size: 0, color: "Cyan", shape: "Diamond" },
      alertSound: { enabled: true, id: 1, volume: 260 },
    },
    {
      id: "tier_d",
      name: "D-Tier",
      minExalted: 0.2,
      useDivineThreshold: false,
      visible: false,
      fontSize: 30,
      bgColor: { r: 15, g: 17, b: 22, a: 205 },
      textColor: { r: 186, g: 196, b: 210, a: 245 },
      borderColor: { r: 110, g: 122, b: 138, a: 185 },
      beamColor: "",
      minimapIcon: { enabled: false, size: 2, color: "Grey", shape: "Circle" },
      alertSound: { enabled: false, id: 1, volume: 100 },
    },
    {
      id: "tier_e",
      name: "E-Tier",
      minExalted: 0,
      useDivineThreshold: false,
      visible: false,
      fontSize: 26,
      bgColor: { r: 12, g: 14, b: 18, a: 180 },
      textColor: { r: 148, g: 163, b: 184, a: 235 },
      borderColor: { r: 71, g: 85, b: 105, a: 160 },
      beamColor: "",
      minimapIcon: { enabled: false, size: 2, color: "Grey", shape: "Circle" },
      alertSound: { enabled: false, id: 1, volume: 100 },
    },
  ],
  overrides: {},
  customRules: [],
};

const sampleInitialState: LootFilterState = {
  league: "Dawn of the Hunt",
  catalogCount: 2,
  exaltedPerDivine: 120,
  config: defaultObsidianConfig,
  status: {
    outputPath:
      "C:\\Users\\player\\Documents\\My Games\\Path of Exile 2\\LuuVongDao_Dynamic.filter",
    poe2Dir: "C:\\Users\\player\\Documents\\My Games\\Path of Exile 2",
    tierCounts: { tier_s: 1, tier_d: 1 },
  },
  discovered: [
    {
      name: "GGG_Followed.filter",
      path: "C:\\Users\\player\\Documents\\My Games\\Path of Exile 2\\OnlineFilters\\GGG_Followed.filter",
      online: true,
      sizeBytes: 12000,
      modTime: "2026-12-25T01:00:00Z",
    },
    {
      name: "MyLocal.filter",
      path: "C:\\Users\\player\\Documents\\My Games\\Path of Exile 2\\MyLocal.filter",
      online: false,
      sizeBytes: 8500,
      modTime: "2026-12-25T01:00:00Z",
    },
  ],
  neversinkPresets: [
    {
      id: "2-SEMI-STRICT",
      label: "2 — Semi-Strict",
      fileName: "NeverSink's filter 2 - 2-SEMI-STRICT.filter",
      cached: false,
    },
    {
      id: "3-STRICT",
      label: "3 — Strict",
      fileName: "NeverSink's filter 2 - 3-STRICT.filter",
      cached: true,
      cachePath: "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\filters\\neversink\\3-STRICT.filter",
    },
  ],
  items: [
    {
      key: "divine orb",
      name: "Divine Orb",
      category: "Currency",
      isUnique: false,
      exaltedValue: 120,
      autoTierId: "tier_s",
      effectiveTierId: "tier_s",
      pinned: false,
    },
    {
      key: "orb of alchemy",
      name: "Orb of Alchemy",
      category: "Currency",
      isUnique: false,
      exaltedValue: 0.25,
      autoTierId: "tier_d",
      effectiveTierId: "tier_d",
      pinned: false,
    },
  ],
};

function createFakeBridge(initial: LootFilterState = sampleInitialState) {
  let onLootFilterUpdate: ((s: LootFilterState) => void) | null = null;
  let currentState = initial;

  const getLootFilterState = vi.fn(async () => currentState);
  const saveLootFilterConfig = vi.fn(async (cfg: LootFilterConfig) => {
    currentState = { ...currentState, config: cfg };
    return currentState;
  });
  const downloadNeverSinkPreset = vi.fn(async (presetID: string) => {
    currentState = {
      ...currentState,
      neversinkPresets: currentState.neversinkPresets.map((p) =>
        p.id === presetID ? { ...p, cached: true } : p
      ),
    };
    return currentState;
  });
  const syncLootFilter = vi.fn(async () => {
    currentState = {
      ...currentState,
      status: {
        ...currentState.status,
        lastExportedAt: "2026-12-25T04:10:00Z",
        lastLeague: currentState.league,
        lastBaseSource: "NeverSink 2-SEMI-STRICT",
        lastError: "",
      },
    };
    return currentState;
  });
  const resetLootFilterDefaults = vi.fn(async () => {
    currentState = {
      ...currentState,
      config: {
        ...currentState.config,
        themeId: "obsidian_gold",
        labelStartTier: "tier_s",
        tiers: defaultObsidianConfig.tiers,
      },
    };
    return currentState;
  });
  const copyText = vi.fn(async () => {});

  const bridge: OverlayBridge = {
    onTooltipUpdate: () => () => {},
    onTooltipHide: () => () => {},
    onGearUpdate: () => () => {},
    onGearHide: () => () => {},
    onStatusUpdate: () => () => {},
    onLootFilterUpdate(cb) {
      onLootFilterUpdate = cb;
      return () => {
        onLootFilterUpdate = null;
      };
    },
    async getStatus(): Promise<OverlayStatus> {
      return {
        paused: false,
        unifiedHotkey: "Ctrl+D",
        league: "Dawn of the Hunt",
        displayCurrency: "auto",
        modTolerancePercent: 10,
        modToleranceMode: "min",
        catalogRefreshMinutes: 20,
        catalogEntries: 2,
        configPath: "",
      };
    },
    async closeGearPanel() {},
    async openTradeBrowser() {},
    async syncTradeMetadata() {},
    async refreshCatalog() {},
    async setHotkeySuspended() {},
    async updateSettings() {
      return this.getStatus();
    },
    async searchGear() {
      return {
        searchId: "",
        searchUrl: "",
        league: "Dawn of the Hunt",
        totalMatches: 0,
        fetchedCount: 0,
        trimmedOutliers: 0,
        instantBuyoutOnly: true,
        listings: [],
      };
    },
    async openTradeWebURL() {},
    getLootFilterState,
    saveLootFilterConfig,
    downloadNeverSinkPreset,
    syncLootFilter,
    resetLootFilterDefaults,
    copyText,
  };

  return {
    bridge,
    getLootFilterState,
    saveLootFilterConfig,
    downloadNeverSinkPreset,
    syncLootFilter,
    resetLootFilterDefaults,
    copyText,
    emitUpdate: (next: LootFilterState) => onLootFilterUpdate?.(next),
  };
}

describe("LootFilterWindow", () => {
  it("edits Economy Tiers visibility/font/reset, switches Base Filter sources with 1-click NeverSink download, pins/resets Tier Overrides, manages Custom Rules, and exports atomically", async () => {
    const lf = enStrings.lootFilter;
    const fake = createFakeBridge();
    render(<LootFilterWindow bridge={fake.bridge} />);

    // Initial load displays active league, output path, and Obsidian & Gold preview.
    expect(await screen.findByText("Dawn of the Hunt")).toBeInTheDocument();
    expect(screen.getByText(lf.tiers.previewTitle)).toBeInTheDocument();

    // Copy output path button copies LuuVongDao_Dynamic.filter path.
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: lf.copyPath }));
    });
    expect(fake.copyText).toHaveBeenCalledWith(
      sampleInitialState.status.outputPath
    );

    // Toggle E-Tier from Hide -> Show and type a multi-digit font size ("3" -> "36") without mid-keystroke clamping!
    const eVisBtn = screen.getByRole("button", { name: "E-Tier visibility" });
    expect(eVisBtn).toHaveTextContent("Hide");
    fireEvent.click(eVisBtn);
    expect(eVisBtn).toHaveTextContent("Show");

    const fontInput = screen.getByLabelText("S-Tier font size");
    fireEvent.focus(fontInput);
    fireEvent.change(fontInput, { target: { value: "" } });
    expect(fontInput).toHaveValue("");
    fireEvent.change(fontInput, { target: { value: "3" } });
    expect(fontInput).toHaveValue("3");
    fireEvent.change(fontInput, { target: { value: "36" } });
    fireEvent.blur(fontInput);
    expect(fontInput).toHaveValue("36");

    // Background update while dirty must NOT wipe unsaved local edits.
    act(() => {
      fake.emitUpdate({
        ...sampleInitialState,
        catalogCount: 99,
      });
    });
    expect(screen.getByText("99 catalog items")).toBeInTheDocument();
    expect(fontInput).toHaveValue("36");

    // Switch to Base Filter Source tab -> verify Custom -> Auto-Detected resets stale custom path!
    fireEvent.click(screen.getByRole("tab", { name: lf.tabs.sources }));
    expect(screen.getByText(/\[Online \/ GGG Followed\] GGG_Followed\.filter/)).toBeInTheDocument();
    fireEvent.click(screen.getByLabelText(lf.sources.modeCustom));
    fireEvent.change(screen.getByLabelText("Custom Base Filter Path"), {
      target: { value: "D:\\Filters\\custom.filter" },
    });
    fireEvent.click(screen.getByLabelText(lf.sources.modeDetected));
    expect(screen.getByLabelText("Detected Base Filter")).toHaveValue(
      sampleInitialState.discovered[0].path
    );

    // Switch to NeverSink preset and trigger 1-click download.
    fireEvent.click(screen.getByLabelText(lf.sources.modeNeverSink));
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: lf.sources.downloadPreset })
      );
    });
    expect(fake.downloadNeverSinkPreset).toHaveBeenCalledWith("2-SEMI-STRICT");

    // Switch to Tier Overrides tab -> search and pin Orb of Alchemy to High, filter Pinned only, then verify.
    fireEvent.click(screen.getByRole("tab", { name: /Tier Overrides/ }));
    fireEvent.change(screen.getByLabelText("Search catalog items"), {
      target: { value: "Alchemy" },
    });
    expect(screen.queryByText("Divine Orb")).not.toBeInTheDocument();
    expect(screen.getByText("Orb of Alchemy")).toBeInTheDocument();

    fireEvent.change(screen.getByLabelText("Tier Override for Orb of Alchemy"), {
      target: { value: "tier_a" },
    });
    fireEvent.change(screen.getByLabelText("Search catalog items"), {
      target: { value: "" },
    });
    fireEvent.click(screen.getByLabelText(/Pinned only/));
    expect(screen.getByText("Orb of Alchemy")).toBeInTheDocument();
    expect(screen.queryByText("Divine Orb")).not.toBeInTheDocument();

    // Switch to Custom Rules tab -> add 2 rules, reorder Up/Down, delete one, and edit the remaining rule.
    fireEvent.click(screen.getByRole("tab", { name: /Custom Rules/ }));
    fireEvent.click(screen.getByRole("button", { name: lf.customRules.addRule }));
    fireEvent.change(screen.getByLabelText("Custom rule name 1"), {
      target: { value: "Rule A" },
    });
    fireEvent.click(screen.getByRole("button", { name: lf.customRules.addRule }));
    fireEvent.change(screen.getByLabelText("Custom rule name 2"), {
      target: { value: "Show High Waystones" },
    });
    // Move rule #2 up to position #1, then delete rule #2 ("Rule A").
    const upButtons = screen.getAllByRole("button", { name: lf.customRules.moveUp });
    fireEvent.click(upButtons[1]);
    expect(screen.getByLabelText("Custom rule name 1")).toHaveValue("Show High Waystones");
    const deleteButtons = screen.getAllByRole("button", { name: lf.customRules.deleteRule });
    fireEvent.click(deleteButtons[1]);
    expect(screen.queryByDisplayValue("Rule A")).not.toBeInTheDocument();

    // Clicking Sync & Export Filter auto-saves dirty config first (preserving Pin + Custom Rule + NeverSink),
    // then calls syncLootFilter and renders the updated export timestamp.
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: lf.syncAndExport })
      );
    });
    expect(fake.saveLootFilterConfig).toHaveBeenCalledTimes(1);
    const savedArg = fake.saveLootFilterConfig.mock.calls[0][0];
    expect(savedArg.baseSource.mode).toBe("neversink");
    expect(savedArg.overrides["orb of alchemy"]).toBe("tier_a");
    expect(savedArg.customRules).toHaveLength(1);
    expect(savedArg.customRules[0].name).toBe("Show High Waystones");
    expect(fake.syncLootFilter).toHaveBeenCalledTimes(1);
    expect(screen.getByText(/2026-12-25T04:10:00Z/)).toBeInTheDocument();

    // Resetting Orb of Alchemy to Auto removes the pin cleanly.
    fireEvent.click(screen.getByRole("tab", { name: /Tier Overrides/ }));
    fireEvent.click(
      screen.getByRole("button", { name: "Reset Orb of Alchemy to Auto" })
    );
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: enStrings.actions.save })
      );
    });
    expect(fake.saveLootFilterConfig.mock.calls[1][0].overrides).toEqual({});

    // Editing only a tier and clicking Reset to Lưu Vong Đạo Default resets tiers AND clears dirty state.
    fireEvent.click(screen.getByRole("tab", { name: lf.tabs.tiers }));
    const sFont = screen.getByLabelText("S-Tier font size");
    fireEvent.focus(sFont);
    fireEvent.change(sFont, { target: { value: "40" } });
    fireEvent.blur(sFont);
    expect(screen.getByRole("button", { name: enStrings.actions.save })).toBeEnabled();

    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: lf.tiers.resetDefaults })
      );
    });
    expect(fake.resetLootFilterDefaults).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: enStrings.actions.save })).toBeDisabled();
  });

  it("exposes orphaned past-league pins for unpinning, shows >200 truncation notice, preserves edits made during async sync, and surfaces sync errors", async () => {
    const lf = enStrings.lootFilter;
    const manyItems = Array.from({ length: 215 }, (_, idx) => ({
      key: `currency-${idx}`,
      name: `Currency ${idx}`,
      category: "Currency",
      isUnique: false,
      exaltedValue: 100 - idx * 0.2,
      autoTierId: "tier_a",
      effectiveTierId: "tier_a",
      pinned: false,
    }));

    let rejectSync!: (err: Error) => void;
    const fake = createFakeBridge({
      ...sampleInitialState,
      catalogCount: manyItems.length,
      config: {
        ...defaultObsidianConfig,
        overrides: { "legacy league orb": "tier_s" },
      },
      items: manyItems,
    });
    fake.syncLootFilter.mockImplementation(
      () =>
        new Promise<LootFilterState>((_, reject) => {
          rejectSync = reject;
        })
    );

    render(<LootFilterWindow bridge={fake.bridge} />);
    await screen.findByText("Dawn of the Hunt");

    // First-run state with omitted lastExportedAt shows the not-exported guidance cleanly.
    expect(screen.getByText(lf.notExportedYet)).toBeInTheDocument();

    // Switch to Tier Overrides: >200 items shows truncation note, and Pinned only exposes orphaned pin.
    fireEvent.click(screen.getByRole("tab", { name: /Tier Overrides \(1\)/ }));
    expect(screen.getByRole("note")).toHaveTextContent(
      /Showing 200 of 216 items/i
    );

    fireEvent.click(screen.getByLabelText(/Pinned only \(1\)/));
    expect(screen.getByText("legacy league orb")).toBeInTheDocument();
    expect(screen.getByText("Not in active catalog")).toBeInTheDocument();

    // Start async Sync & Export, then unpin the orphan while sync is still in flight.
    fireEvent.click(screen.getByRole("button", { name: lf.syncAndExport }));
    fireEvent.click(
      screen.getByRole("button", { name: "Reset legacy league orb to Auto" })
    );

    await act(async () => {
      rejectSync(new Error("invalid Custom Rule: missing Show"));
    });
    expect(screen.getByRole("alert")).toHaveTextContent(
      /invalid Custom Rule: missing Show/i
    );
    // In-flight edit made during sync must remain dirty and intact (orphan stays unpinned).
    expect(screen.queryByText("legacy league orb")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: enStrings.actions.save })).toBeEnabled();
  });

  it("surfaces a missing Auto-Detected filter path and marks dirty when Refresh List resolves to an available file", async () => {
    const lf = enStrings.lootFilter;
    const missingPath = "C:\\Users\\Exile\\Documents\\My Games\\Path of Exile 2\\OnlineFilters\\Deleted.filter";
    const replacementFilter = {
      name: "Replacement.filter",
      path: "C:\\Users\\Exile\\Documents\\My Games\\Path of Exile 2\\Replacement.filter",
      online: false,
      sizeBytes: 2048,
      modTime: "2026-12-25T04:05:00Z",
    };

    const fake = createFakeBridge({
      ...sampleInitialState,
      config: {
        ...defaultObsidianConfig,
        baseSource: {
          mode: "detected",
          path: missingPath,
          neversinkPreset: "2-SEMI-STRICT",
        },
      },
      discovered: [replacementFilter],
    });

    render(<LootFilterWindow bridge={fake.bridge} />);
    await screen.findByText("Dawn of the Hunt");

    fireEvent.click(screen.getByRole("tab", { name: lf.tabs.sources }));
    const detectedSelect = screen.getByLabelText("Detected Base Filter");
    // Missing saved path must be shown explicitly instead of silently masking as discovered[0].
    expect(detectedSelect).toHaveValue(missingPath);
    expect(screen.getByText(`(Missing) ${missingPath}`)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: enStrings.actions.save })).toBeDisabled();

    // Clicking Refresh List falls back to the discovered file and marks the form dirty so Save/Sync persists it.
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: lf.sources.refreshDetected }));
    });
    expect(detectedSelect).toHaveValue(replacementFilter.path);
    expect(screen.getByRole("button", { name: enStrings.actions.save })).toBeEnabled();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: lf.syncAndExport }));
    });
    expect(fake.saveLootFilterConfig).toHaveBeenCalledTimes(1);
    expect(fake.saveLootFilterConfig.mock.calls[0][0].baseSource.path).toBe(
      replacementFilter.path
    );
    expect(fake.syncLootFilter).toHaveBeenCalledTimes(1);
  });

  it("toggles per-category Economy Filter groups, filters Tier Overrides by category group, and pages beyond 200 items", async () => {
    const lf = enStrings.lootFilter;
    const manyItems = Array.from({ length: 205 }, (_, i) => ({
      key: `unique-${i}`,
      name: `Unique Item ${i + 1}`,
      baseType: `Base ${i + 1}`,
      category: "UniqueArmours",
      categoryGroup: "Uniques",
      isUnique: true,
      exaltedValue: 500 - i,
      autoTierId: "tier_s",
      effectiveTierId: "tier_s",
      pinned: false,
    }));
    manyItems.push({
      key: "bat idol",
      name: "Bat Idol",
      baseType: "",
      category: "Idols",
      categoryGroup: "Idols",
      isUnique: false,
      exaltedValue: 12,
      autoTierId: "tier_a",
      effectiveTierId: "tier_a",
      pinned: false,
    });

    const fake = createFakeBridge({
      ...sampleInitialState,
      catalogCount: manyItems.length,
      items: manyItems,
    });

    render(<LootFilterWindow bridge={fake.bridge} />);
    await screen.findByText("Dawn of the Hunt");

    // Disable Uniques category group and verify disabledCategories persists on Save.
    const uniquesToggle = screen.getByLabelText("Category Uniques");
    expect(uniquesToggle).toBeChecked();
    fireEvent.click(uniquesToggle);
    expect(uniquesToggle).not.toBeChecked();

    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: enStrings.actions.save }));
    });
    expect(fake.saveLootFilterConfig).toHaveBeenCalledTimes(1);
    expect(fake.saveLootFilterConfig.mock.calls[0][0].disabledCategories).toEqual([
      "Uniques",
    ]);

    // Switch to Tier Overrides tab: initial page renders 200 items, "Show more" reveals Bat Idol.
    fireEvent.click(screen.getByRole("tab", { name: lf.tabs.overrides }));
    expect(screen.queryByText("Bat Idol")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: /Show more/i }));
    expect(screen.getByText("Bat Idol")).toBeInTheDocument();

    // Filtering by category group "Idols" isolates Bat Idol cleanly without Uniques clutter.
    fireEvent.change(screen.getByLabelText("Filter by category group"), {
      target: { value: "Idols" },
    });
    expect(screen.getByText("Bat Idol")).toBeInTheDocument();
    expect(screen.queryByText("Unique Item 1")).not.toBeInTheDocument();
  });

  it("applies a built-in Filter Theme in 1 click, toggles Apply Theme to Base Filter with live Base Filter preview, and resets themeId while keeping applyThemeToBase", async () => {
    const lf = enStrings.lootFilter;
    const classicDivine = {
      ...defaultObsidianConfig.tiers[0],
      bgColor: { r: 255, g: 255, b: 255, a: 255 },
      textColor: { r: 204, g: 34, b: 110, a: 255 },
      borderColor: { r: 255, g: 255, b: 255, a: 255 },
      beamColor: "Pink",
    };
    const obsidianBasePreview = [
      {
        label: "APEX DROP",
        category: "Apex / T0",
        tierId: "tier_s",
        bgColor: { r: 245, g: 198, b: 66, a: 250 },
        textColor: { r: 15, g: 12, b: 10, a: 255 },
        borderColor: { r: 255, g: 250, b: 230, a: 255 },
        beamColor: "Yellow",
      },
      {
        label: "WAYSTONE T15",
        category: "Waystones",
        tierId: "tier_a",
        bgColor: { r: 8, g: 36, b: 32, a: 245 },
        textColor: { r: 110, g: 231, b: 183, a: 255 },
        borderColor: { r: 45, g: 212, b: 191, a: 255 },
        beamColor: "Cyan",
      },
      {
        label: "RARE GEAR",
        category: "Rare Gear",
        tierId: "tier_a",
        bgColor: { r: 33, g: 27, b: 17, a: 240 },
        textColor: { r: 244, g: 208, b: 120, a: 255 },
        borderColor: { r: 200, g: 155, b: 60, a: 235 },
        beamColor: "Yellow",
      },
      {
        label: "CRAFTING BASE",
        category: "Crafting Bases",
        tierId: "tier_a",
        bgColor: { r: 16, g: 36, b: 58, a: 240 },
        textColor: { r: 94, g: 242, b: 200, a: 255 },
        borderColor: { r: 45, g: 212, b: 191, a: 240 },
        beamColor: "Cyan",
      },
      {
        label: "UNCUT GEM",
        category: "Gems",
        tierId: "tier_b",
        bgColor: { r: 8, g: 33, b: 26, a: 240 },
        textColor: { r: 94, g: 234, b: 212, a: 255 },
        borderColor: { r: 20, g: 184, b: 166, a: 235 },
        beamColor: "Cyan",
      },
      {
        label: "5000 GOLD",
        category: "Gold",
        tierId: "tier_c",
        bgColor: { r: 24, g: 20, b: 12, a: 225 },
        textColor: { r: 245, g: 208, b: 118, a: 255 },
        borderColor: { r: 180, g: 140, b: 60, a: 200 },
        beamColor: "Yellow",
      },
    ];
    const classicBasePreview = [
      {
        label: "APEX DROP",
        category: "Apex / T0",
        tierId: "tier_s",
        bgColor: { r: 255, g: 255, b: 255, a: 255 },
        textColor: { r: 204, g: 34, b: 110, a: 255 },
        borderColor: { r: 255, g: 255, b: 255, a: 255 },
        beamColor: "Pink",
      },
      {
        label: "WAYSTONE T15",
        category: "Waystones",
        tierId: "tier_a",
        bgColor: { r: 6, g: 6, b: 6, a: 238 },
        textColor: { r: 255, g: 255, b: 255, a: 255 },
        borderColor: { r: 235, g: 235, b: 235, a: 235 },
        beamColor: "White",
      },
      {
        label: "RARE GEAR",
        category: "Rare Gear",
        tierId: "tier_a",
        bgColor: { r: 6, g: 6, b: 6, a: 232 },
        textColor: { r: 255, g: 255, b: 119, a: 255 },
        borderColor: { r: 215, g: 175, b: 65, a: 205 },
        beamColor: "Yellow",
      },
      {
        label: "CRAFTING BASE",
        category: "Crafting Bases",
        tierId: "tier_a",
        bgColor: { r: 6, g: 8, b: 12, a: 232 },
        textColor: { r: 92, g: 196, b: 235, a: 255 },
        borderColor: { r: 68, g: 156, b: 210, a: 215 },
        beamColor: "Cyan",
      },
      {
        label: "UNCUT GEM",
        category: "Gems",
        tierId: "tier_b",
        bgColor: { r: 4, g: 10, b: 10, a: 230 },
        textColor: { r: 45, g: 212, b: 191, a: 255 },
        borderColor: { r: 27, g: 162, b: 155, a: 210 },
        beamColor: "Cyan",
      },
      {
        label: "5000 GOLD",
        category: "Gold",
        tierId: "tier_c",
        bgColor: { r: 0, g: 0, b: 0, a: 215 },
        textColor: { r: 235, g: 212, b: 152, a: 255 },
        borderColor: { r: 0, g: 0, b: 0, a: 0 },
        beamColor: "Yellow",
      },
    ];

    const fake = createFakeBridge({
      ...sampleInitialState,
      // Omit themeId, labelStartTier & applyThemeToBase to verify defaults (obsidian_gold + tier_s + false).
      config: {
        ...defaultObsidianConfig,
        tiers: defaultObsidianConfig.tiers.map((t) =>
          t.id === "tier_e" ? { ...t, visible: true } : t
        ),
        overrides: { "orb of alchemy": "tier_a" },
      },
      themes: [
        {
          id: "obsidian_gold",
          name: "Obsidian & Gold",
          description: "Signature gold and jade.",
          tiers: defaultObsidianConfig.tiers,
          basePreview: obsidianBasePreview,
        },
        {
          id: "wraeclast_classic",
          name: "Wraeclast Classic+",
          description: "Stock-authentic dark plates with pure-white S-Tier.",
          tiers: [classicDivine, ...defaultObsidianConfig.tiers.slice(1)],
          basePreview: classicBasePreview,
        },
      ],
    });

    render(<LootFilterWindow bridge={fake.bridge} />);
    await screen.findByText("Dawn of the Hunt");

    // Step 1: Defaults to Obsidian & Gold, Starting Tier=S-Tier (index 5 of 6 stops), Apply Theme unchecked.
    const obsidianBtn = screen.getByRole("button", { name: /Obsidian & Gold/i });
    const classicBtn = screen.getByRole("button", { name: /Wraeclast Classic\+/i });
    const slider = screen.getByLabelText(lf.tiers.startingTierLabel);
    const applyBaseCheckbox = screen.getByLabelText(lf.tiers.applyThemeToBaseLabel);
    expect(obsidianBtn).toHaveAttribute("aria-pressed", "true");
    expect(classicBtn).toHaveAttribute("aria-pressed", "false");
    expect(slider).toHaveValue("5");
    expect(applyBaseCheckbox).not.toBeChecked();
    expect(screen.queryByText("WAYSTONE T15")).not.toBeInTheDocument();

    // Clicking the already-selected Starting Tier stop (S-Tier) must be a no-op (keep Save disabled).
    fireEvent.click(screen.getByRole("button", { name: "S-Tier" }));
    expect(screen.getByRole("button", { name: enStrings.actions.save })).toBeDisabled();

    // At Starting Tier=S-Tier, S-Tier pickers stay enabled while A-Tier color & alpha pickers are dimmed/disabled;
    // A-Tier preview renders Cyan beam-matched text, beamless D/E-Tier render stock PoE2 parchment text, and both badges appear.
    expect(screen.getByLabelText("S-Tier Background color")).toBeEnabled();
    expect(screen.getByLabelText("A-Tier Background color")).toBeDisabled();
    expect(screen.getByLabelText("A-Tier Background alpha")).toBeDisabled();
    expect(screen.getByLabelText("A-Tier Border color")).toBeDisabled();
    expect(screen.getByLabelText("A-Tier Text color")).toBeDisabled();
    expect(screen.getByText(lf.tiers.beamTextBadge)).toBeInTheDocument();
    expect(screen.getAllByText(lf.tiers.stockPlateBadge).length).toBeGreaterThanOrEqual(2);
    expect(screen.getByText("GREATER JEWELLER'S ORB")).toHaveStyle({
      color: "rgb(84, 224, 216)",
    });
    expect(screen.getByText("ORB OF ALCHEMY")).toHaveStyle({
      color: "rgb(216, 200, 162)",
    });
    expect(screen.getByText("ORB OF TRANSMUTATION")).toHaveStyle({
      color: "rgb(216, 200, 162)",
    });

    // Step 2: Enable Apply Theme to Base Filter -> Base Filter preview strip renders APEX DROP boxed
    // while WAYSTONE T15 (tier_a < tier_s) renders stock plate + Cyan beam-matched text.
    fireEvent.click(applyBaseCheckbox);
    expect(applyBaseCheckbox).toBeChecked();
    expect(screen.getByText("APEX DROP")).toBeInTheDocument();
    expect(screen.getByText("WAYSTONE T15")).toBeInTheDocument();
    expect(screen.getByText("RARE GEAR")).toBeInTheDocument();
    expect(screen.getByText("CRAFTING BASE")).toBeInTheDocument();
    expect(screen.getByText("UNCUT GEM")).toBeInTheDocument();
    expect(screen.getByText("5000 GOLD")).toBeInTheDocument();
    expect(screen.getByText("WAYSTONE T15")).toHaveStyle({
      color: "rgb(84, 224, 216)",
    });

    // Step 3: Slide Starting Tier down to A-Tier (index 4) -> A-Tier color & alpha pickers re-enable with preserved RGBA,
    // and WAYSTONE T15 switches live to Obsidian & Gold's boxed style (rgb(110, 231, 183)).
    fireEvent.change(slider, { target: { value: "4" } });
    expect(slider).toHaveValue("4");
    expect(screen.getByLabelText("A-Tier Background color")).toBeEnabled();
    expect(screen.getByLabelText("A-Tier Background alpha")).toBeEnabled();
    expect(screen.getByLabelText("A-Tier Background color")).toHaveValue("#071c1a");
    expect(screen.getByText("WAYSTONE T15")).toHaveStyle({
      color: "rgb(110, 231, 183)",
    });

    // Step 4: Switch to Wraeclast Classic+ -> preserves Starting Tier=A-Tier, active card highlights,
    // and WAYSTONE T15 updates live to Wraeclast Classic+ white text.
    fireEvent.click(classicBtn);
    expect(
      screen.getByText(/Applied Filter Theme: Wraeclast Classic\+/i)
    ).toBeInTheDocument();
    expect(slider).toHaveValue("4");
    expect(classicBtn).toHaveAttribute("aria-pressed", "true");
    expect(obsidianBtn).toHaveAttribute("aria-pressed", "false");
    expect(screen.getByText("WAYSTONE T15")).toHaveStyle({
      color: "rgb(255, 255, 255)",
    });

    // Step 5: Save persists themeId, labelStartTier=tier_a, applyThemeToBase=true, and user settings intact.
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: enStrings.actions.save }));
    });
    expect(fake.saveLootFilterConfig).toHaveBeenCalledTimes(1);
    const saved = fake.saveLootFilterConfig.mock.calls[0][0];
    expect(saved.themeId).toBe("wraeclast_classic");
    expect(saved.labelStartTier).toBe("tier_a");
    expect(saved.applyThemeToBase).toBe(true);
    expect(saved.tiers[0].bgColor).toEqual({ r: 255, g: 255, b: 255, a: 255 });
    expect(saved.tiers[0].beamColor).toBe("Pink");
    expect(saved.tiers[3].visible).toBe(true);
    expect(saved.overrides).toEqual({ "orb of alchemy": "tier_a" });

    // Step 6: Reset to Lưu Vong Đạo Default restores Obsidian & Gold and Starting Tier=S-Tier (index 5)
    // while keeping Apply Theme to Base Filter checked.
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: lf.tiers.resetDefaults })
      );
    });
    expect(obsidianBtn).toHaveAttribute("aria-pressed", "true");
    expect(slider).toHaveValue("5");
    expect(screen.getByLabelText("A-Tier Background color")).toBeDisabled();
    expect(applyBaseCheckbox).toBeChecked();
  });
});
