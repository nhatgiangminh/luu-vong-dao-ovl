import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { GearCheckPanel } from "./GearCheckPanel";
import type {
  GearCheckPayload,
  GearSearchRequest,
  ListingSummary,
  OverlayBridge,
  OverlayStatus,
} from "../lib/bridge";

const defaultSummary: ListingSummary = {
  searchId: "q-abc123",
  searchUrl:
    "https://www.pathofexile.com/trade2/search/poe2/Dawn%20of%20the%20Hunt/q-abc123",
  league: "Dawn of the Hunt",
  totalMatches: 24,
  fetchedCount: 12,
  trimmedOutliers: 2,
  instantBuyoutOnly: true,
  medianPrice: "1.25 div",
  medianSecondary: "150 ex",
  percentileBand: "1.1 div – 1.5 div",
  currency: "divine",
  listings: [
    {
      pricePrimary: "1.1 div",
      originalPrice: "132 ex",
      age: "5m ago",
      instantBuyout: true,
      account: "seller1",
      itemLevel: 81,
    },
    {
      pricePrimary: "1.4 div",
      age: "22m ago",
      instantBuyout: true,
      account: "seller2",
      itemLevel: 82,
    },
  ],
};

function createFakeBridge(
  searchImpl?: (req: GearSearchRequest) => Promise<ListingSummary>
) {
  let onGearUpdate: ((p: GearCheckPayload) => void) | null = null;
  let onGearHide: (() => void) | null = null;
  const closeGearPanel = vi.fn(async () => {});
  const openTradeBrowser = vi.fn(async () => {});
  const openTradeWebURL = vi.fn(async () => {});
  const searchGear = vi.fn(
    searchImpl ?? (async () => defaultSummary)
  );

  const bridge: OverlayBridge = {
    onTooltipUpdate: () => () => {},
    onTooltipHide: () => () => {},
    onGearUpdate(cb) {
      onGearUpdate = cb;
      return () => {
        onGearUpdate = null;
      };
    },
    onGearHide(cb) {
      onGearHide = cb;
      return () => {
        onGearHide = null;
      };
    },
    onStatusUpdate: () => () => {},
    async getStatus(): Promise<OverlayStatus> {
      return {
        paused: false,
        unifiedHotkey: "Ctrl+D",
        league: "Dawn of the Hunt",
        displayCurrency: "auto",
        modTolerancePercent: 10,
        modToleranceMode: "min",
        catalogRefreshMinutes: 20,
        catalogEntries: 0,
        configPath: "",
      };
    },
    closeGearPanel,
    openTradeBrowser,
    async syncTradeMetadata() {},
    async refreshCatalog() {},
    async setHotkeySuspended() {},
    async updateSettings() {
      return {
        paused: false,
        unifiedHotkey: "Ctrl+D",
        league: "Dawn of the Hunt",
        displayCurrency: "auto",
        modTolerancePercent: 10,
        modToleranceMode: "min",
        catalogRefreshMinutes: 20,
        catalogEntries: 0,
        configPath: "",
      };
    },
    searchGear,
    openTradeWebURL,
  };

  return {
    bridge,
    closeGearPanel,
    openTradeBrowser,
    openTradeWebURL,
    searchGear,
    emitGearUpdate: (p: GearCheckPayload) => onGearUpdate?.(p),
    emitGearHide: () => onGearHide?.(),
  };
}

const sampleWeaponPayload: GearCheckPayload = {
  league: "Dawn of the Hunt",
  title: "Bramble Pillar",
  baseType: "Gothic Quarterstaff",
  rarity: "Rare",
  itemClass: "Quarterstaves",
  gearGroup: "Weapon",
  itemLevel: 81,
  sockets: 2,
  quality: 0,
  corrupted: false,
  defaultCorruptedFilter: "no",
  normalizedStats: {
    hasWeaponStats: true,
    pDPS: 360,
    eDPS: 96.8,
    totalDPS: 456.8,
  },
  nativeMods: [
    {
      id: "mod-1",
      statId: "explicit.stat_lightning_res",
      kind: "explicit",
      affix: "Suffix",
      affixName: "of the Tempest",
      tier: 2,
      text: "+40% to Lightning Resistance",
      value: 40,
      min: 38,
      checked: false,
    },
    {
      id: "mod-2",
      statId: "explicit.stat_inc_phys",
      kind: "explicit",
      affix: "Prefix",
      affixName: "Emperor's",
      tier: 1,
      isHybrid: true,
      text: "75% increased Physical Damage",
      value: 75,
      min: 71,
      checked: false,
    },
  ],
  socketedMods: [
    {
      id: "mod-3",
      statId: "rune.stat_inc_phys",
      kind: "socketed",
      text: "20% increased Physical Damage",
      value: 20,
      min: 19,
      checked: false,
    },
  ],
  tolerancePercent: 5,
  toleranceMode: "min",
  capturedAt: "2026-12-23T10:00:00Z",
};

describe("GearCheckPanel", () => {
  it("renders parsed mods, Mod Roll Tolerance controls, runs explicit Search Market / Enter, renders Listing Summary, and opens Trade Web", async () => {
    const fake = createFakeBridge();
    render(<GearCheckPanel bridge={fake.bridge} />);

    act(() => {
      fake.emitGearUpdate(sampleWeaponPayload);
    });

    expect(screen.getByText("Bramble Pillar")).toBeInTheDocument();
    expect(screen.getByText("Gothic Quarterstaff")).toBeInTheDocument();
    expect(screen.getByText("S2")).toBeInTheDocument();
    expect(screen.getByText("P1")).toBeInTheDocument();
    expect(screen.getByText("Hybrid")).toBeInTheDocument();
    expect(screen.getByText("Socketed Mods (1)")).toBeInTheDocument();
    expect(screen.getByText("Total DPS: 456.8")).toBeInTheDocument();
    expect(screen.getByText("Physical DPS (pDPS): 360")).toBeInTheDocument();
    expect(fake.searchGear).not.toHaveBeenCalled();

    // Uncorrupted gear defaults Corrupted filter to "no".
    expect(screen.getByLabelText("Corrupted filter")).toHaveValue("no");

    // Default "min" mode at 5% relaxes +40% Lightning Res to min=38, max="".
    const minInput = screen.getByLabelText("Min for +40% to Lightning Resistance");
    const maxInput = screen.getByLabelText("Max for +40% to Lightning Resistance");
    expect(minInput).toHaveValue("38");
    expect(maxInput).toHaveValue("");

    // Switching to symmetric +/-5% populates max=42 while keeping min=38.
    fireEvent.click(screen.getByRole("button", { name: "±Range" }));
    expect(minInput).toHaveValue("38");
    expect(maxInput).toHaveValue("42");

    // Check +40% Lightning Resistance, Physical DPS, and iLvl, then press Enter to run live search.
    fireEvent.click(screen.getByLabelText("+40% to Lightning Resistance"));
    fireEvent.click(screen.getByLabelText("Physical DPS (pDPS): 360"));
    fireEvent.click(screen.getByLabelText("iLvl 81"));

    await act(async () => {
      fireEvent.keyDown(window, { key: "Enter" });
    });

    expect(fake.searchGear).toHaveBeenCalledTimes(1);
    expect(fake.searchGear).toHaveBeenCalledWith(
      expect.objectContaining({
        league: "Dawn of the Hunt",
        itemClass: "Quarterstaves",
        itemLevel: 81,
        corrupted: "no",
        physicalDPS: { min: 342, max: 378 },
        stats: [
          {
            statId: "explicit.stat_lightning_res",
            kind: "explicit",
            text: "+40% to Lightning Resistance",
            min: 38,
            max: 42,
          },
        ],
      })
    );

    // Listing Summary renders median, 25th-75th band, Instant Buyout badge, outliers trimmed, and listings table with iLvl & age.
    expect(screen.getByText("1.25 div")).toBeInTheDocument();
    expect(screen.getByText(/25th–75th: 1.1 div – 1.5 div/)).toBeInTheDocument();
    expect(screen.getByText("Instant Buyout")).toBeInTheDocument();
    expect(screen.getByText(/2 outliers trimmed/)).toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: "iLvl" })).toBeInTheDocument();
    expect(screen.getByText("81")).toBeInTheDocument();
    expect(screen.getByText("82")).toBeInTheDocument();
    expect(screen.getByText("5m ago")).toBeInTheDocument();
    expect(screen.getByText("22m ago")).toBeInTheDocument();

    // Clicking "Open on Trade Web" delegates the exact official search URL.
    fireEvent.click(screen.getByRole("button", { name: "Open on Trade Web" }));
    expect(fake.openTradeWebURL).toHaveBeenCalledWith(defaultSummary.searchUrl);

    // Pressing Escape closes the panel and requests focus return to Path of Exile 2.
    fireEvent.keyDown(window, { key: "Escape" });
    expect(fake.closeGearPanel).toHaveBeenCalledWith(true);
  });

  it("surfaces SessionRequired recovery button and validates invalid min/max bounds locally", async () => {
    const fake = createFakeBridge(async () => {
      throw new Error("trade session required (HTTP 401: Unauthorized)");
    });
    render(<GearCheckPanel bridge={fake.bridge} />);

    act(() => {
      fake.emitGearUpdate(sampleWeaponPayload);
    });

    // Inverted min > max blocks search locally without hitting backend.
    fireEvent.click(screen.getByLabelText("+40% to Lightning Resistance"));
    fireEvent.change(
      screen.getByLabelText("Min for +40% to Lightning Resistance"),
      { target: { value: "50" } }
    );
    fireEvent.change(
      screen.getByLabelText("Max for +40% to Lightning Resistance"),
      { target: { value: "30" } }
    );
    fireEvent.click(screen.getByRole("button", { name: "Search Market" }));

    expect(screen.getByRole("alert")).toHaveTextContent(/cannot exceed max/i);
    expect(fake.searchGear).not.toHaveBeenCalled();

    // Fix bounds and trigger search -> 401 surfaces Open Trade Browser recovery control.
    fireEvent.change(
      screen.getByLabelText("Max for +40% to Lightning Resistance"),
      { target: { value: "60" } }
    );
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Search Market" }));
    });

    expect(screen.getByRole("alert")).toHaveTextContent(
      /Trade Session expired or Cloudflare check required/i
    );
    fireEvent.click(screen.getByRole("button", { name: "Open Trade Browser" }));
    expect(fake.openTradeBrowser).toHaveBeenCalledTimes(1);
  });

  it("ignores Enter on select controls, deduplicates rapid double-Enter, and warns on unconverted currencies", async () => {
    let resolveSearch!: (s: ListingSummary) => void;
    const fake = createFakeBridge(
      () =>
        new Promise<ListingSummary>((resolve) => {
          resolveSearch = resolve;
        })
    );
    render(<GearCheckPanel bridge={fake.bridge} />);

    act(() => {
      fake.emitGearUpdate(sampleWeaponPayload);
    });

    // Pressing Enter while focused on the Corrupted <select> must NOT trigger a search.
    const corruptedSelect = screen.getByLabelText("Corrupted filter");
    fireEvent.keyDown(corruptedSelect, { key: "Enter" });
    expect(fake.searchGear).not.toHaveBeenCalled();

    // Rapid double-Enter before React re-renders must fire only a single Trade2 search.
    fireEvent.keyDown(window, { key: "Enter" });
    fireEvent.keyDown(window, { key: "Enter" });
    expect(fake.searchGear).toHaveBeenCalledTimes(1);

    await act(async () => {
      resolveSearch({
        ...defaultSummary,
        unconvertedCount: 4,
      });
    });

    expect(screen.getByRole("note")).toHaveTextContent(
      /Skipped 4 listings in unconverted currencies/i
    );
  });

  it("shows live 429 countdown banner disabling Search until cooldown ends, and supports 403 Trade Browser recovery", async () => {
    vi.useFakeTimers();
    try {
      let attempt = 0;
      const fake = createFakeBridge(async () => {
        attempt += 1;
        if (attempt === 1) {
          throw new Error("trade2 rate limited: retry in 3s");
        }
        if (attempt === 2) {
          throw new Error("trade session required (HTTP 403: Forbidden)");
        }
        return { ...defaultSummary, cached: true };
      });
      render(<GearCheckPanel bridge={fake.bridge} />);

      act(() => {
        fake.emitGearUpdate(sampleWeaponPayload);
      });

      // Trigger first search -> HTTP 429 starts 3s live countdown banner & disables Search + Enter.
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Search Market" }));
      });
      expect(screen.getByRole("alert")).toHaveTextContent(
        "Rate limited: retry in 3s"
      );
      const retryBtn = screen.getByRole("button", { name: "Retry in 3s" });
      expect(retryBtn).toBeDisabled();

      // Pressing Enter during cooldown does NOT fire a blind retry.
      fireEvent.keyDown(window, { key: "Enter" });
      expect(fake.searchGear).toHaveBeenCalledTimes(1);

      // Tick down 3s -> 2s -> 1s -> 0s (button re-enabled).
      act(() => {
        vi.advanceTimersByTime(1000);
      });
      expect(screen.getByRole("alert")).toHaveTextContent(
        "Rate limited: retry in 2s"
      );

      act(() => {
        vi.advanceTimersByTime(2000);
      });
      expect(
        screen.queryByText(/Rate limited: retry in/i)
      ).not.toBeInTheDocument();
      expect(
        screen.getByRole("button", { name: "Search Market" })
      ).toBeEnabled();

      // Trigger second search -> HTTP 403 shows SessionRequired prompt + 1-click Open Trade Browser button.
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Search Market" }));
      });
      expect(screen.getByRole("alert")).toHaveTextContent(
        /Trade Session expired or Cloudflare check required/i
      );
      fireEvent.click(
        screen.getByRole("button", { name: "Open Trade Browser" })
      );
      expect(fake.openTradeBrowser).toHaveBeenCalledTimes(1);

      // Trigger third search -> cached Listing Summary renders Cached badge.
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: "Search Market" }));
      });
      expect(screen.getByText("Cached")).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it("supports Smart/All/None native mod presets, minimalist T1/T2/Fractured/Socketed highlighting, and fallback dash for missing listing iLvl", async () => {
    const fake = createFakeBridge(async () => ({
      ...defaultSummary,
      listings: [
        {
          pricePrimary: "1.0 div",
          age: "3m ago",
          instantBuyout: true,
          account: "no-ilvl",
        },
      ],
    }));
    render(<GearCheckPanel bridge={fake.bridge} />);

    act(() => {
      fake.emitGearUpdate({
        ...sampleWeaponPayload,
        nativeMods: [
          {
            id: "m-t1",
            kind: "explicit",
            affix: "Prefix",
            tier: 1,
            text: "35% increased Movement Speed",
            value: 35,
            min: 33,
            checked: true,
            smartDefault: true,
          },
          {
            id: "m-t2",
            kind: "explicit",
            affix: "Prefix",
            tier: 2,
            text: "+85 to Maximum Life",
            value: 85,
            min: 80,
            checked: true,
            smartDefault: true,
          },
          {
            id: "m-frac",
            kind: "fractured",
            affix: "Suffix",
            tier: 2,
            text: "+42% to Cold Resistance",
            value: 42,
            min: 40,
            checked: true,
            smartDefault: true,
          },
          {
            id: "m-t5",
            kind: "explicit",
            affix: "Suffix",
            tier: 5,
            text: "10% increased Light Radius",
            value: 10,
            min: 9,
            checked: false,
            smartDefault: false,
          },
        ],
      });
    });

    // Opening with smart-preselected mods must NEVER auto-trigger Trade2 search.
    expect(fake.searchGear).not.toHaveBeenCalled();

    const t1Check = screen.getByLabelText("35% increased Movement Speed");
    const t2Check = screen.getByLabelText("+85 to Maximum Life");
    const fracCheck = screen.getByLabelText("+42% to Cold Resistance");
    const t5Check = screen.getByLabelText("10% increased Light Radius");
    const runeCheck = screen.getByLabelText("20% increased Physical Damage");

    expect(t1Check).toBeChecked();
    expect(t2Check).toBeChecked();
    expect(fracCheck).toBeChecked();
    expect(t5Check).not.toBeChecked();
    expect(runeCheck).not.toBeChecked();

    // Minimalist tier highlighting attributes distinguish T1, T2, Fractured, Socketed, and muted T3+.
    expect(t1Check.closest("[data-tier-highlight]")).toHaveAttribute(
      "data-tier-highlight",
      "t1"
    );
    expect(t2Check.closest("[data-tier-highlight]")).toHaveAttribute(
      "data-tier-highlight",
      "t2"
    );
    expect(fracCheck.closest("[data-tier-highlight]")).toHaveAttribute(
      "data-tier-highlight",
      "fractured"
    );
    expect(t5Check.closest("[data-tier-highlight]")).toHaveAttribute(
      "data-tier-highlight",
      "neutral"
    );
    expect(runeCheck.closest("[data-tier-highlight]")).toHaveAttribute(
      "data-tier-highlight",
      "socketed"
    );

    // None -> unchecks all native mods, leaving Socketed untouched.
    fireEvent.click(screen.getByRole("button", { name: "None" }));
    expect(t1Check).not.toBeChecked();
    expect(t2Check).not.toBeChecked();
    expect(fracCheck).not.toBeChecked();
    expect(t5Check).not.toBeChecked();
    expect(runeCheck).not.toBeChecked();

    // All -> checks all native mods, leaving Socketed untouched.
    fireEvent.click(screen.getByRole("button", { name: "All" }));
    expect(t1Check).toBeChecked();
    expect(t5Check).toBeChecked();
    expect(runeCheck).not.toBeChecked();

    // Smart -> restores smartDefault flags only.
    fireEvent.click(screen.getByRole("button", { name: "Smart" }));
    expect(t1Check).toBeChecked();
    expect(t2Check).toBeChecked();
    expect(fracCheck).toBeChecked();
    expect(t5Check).not.toBeChecked();

    // Missing listing itemLevel renders an em-dash placeholder cleanly.
    await act(async () => {
      fireEvent.click(screen.getByRole("button", { name: "Search Market" }));
    });
    expect(screen.getByText("—")).toBeInTheDocument();
  });
});
