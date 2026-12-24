import { act, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { QuickCheckTooltip } from "./QuickCheckTooltip";
import type { OverlayBridge, OverlayStatus, TooltipPayload } from "../lib/bridge";

function createFakeBridge() {
  let onUpdate: ((p: TooltipPayload) => void) | null = null;
  let onHide: (() => void) | null = null;

  const bridge: OverlayBridge = {
    onTooltipUpdate(cb) {
      onUpdate = cb;
      return () => {
        onUpdate = null;
      };
    },
    onTooltipHide(cb) {
      onHide = cb;
      return () => {
        onHide = null;
      };
    },
    onGearUpdate: () => () => {},
    onGearHide: () => () => {},
    onStatusUpdate() {
      return () => {};
    },
    async getStatus(): Promise<OverlayStatus> {
      return {
        paused: false,
        unifiedHotkey: "Ctrl+D",
        league: "Standard",
        displayCurrency: "auto",
        modTolerancePercent: 10,
        modToleranceMode: "min",
        catalogRefreshMinutes: 20,
        catalogEntries: 0,
        configPath: "",
      };
    },
    async closeGearPanel() {},
    async openTradeBrowser() {},
    async syncTradeMetadata() {},
    async refreshCatalog() {},
    async setHotkeySuspended() {},
    async updateSettings() {
      return {
        paused: false,
        unifiedHotkey: "Ctrl+D",
        league: "Standard",
        displayCurrency: "auto",
        modTolerancePercent: 10,
        modToleranceMode: "min",
        catalogRefreshMinutes: 20,
        catalogEntries: 0,
        configPath: "",
      };
    },
    async searchGear() {
      return {
        searchId: "",
        searchUrl: "",
        league: "Standard",
        totalMatches: 0,
        fetchedCount: 0,
        trimmedOutliers: 0,
        instantBuyoutOnly: true,
        listings: [],
      };
    },
    async openTradeWebURL() {},
  };

  return {
    bridge,
    emitUpdate: (payload: TooltipPayload) => onUpdate?.(payload),
    emitHide: () => onHide?.(),
  };
}

describe("QuickCheckTooltip", () => {
  it("renders priced stack valuation with Display Currency equivalent and clears on hide", () => {
    const fake = createFakeBridge();
    const { container } = render(<QuickCheckTooltip bridge={fake.bridge} />);

    expect(container).toBeEmptyDOMElement();

    act(() => {
      fake.emitUpdate({
        title: "Exalted Orb",
        subtitle: "Currency · Stack x150",
        pricePrimary: "1.25 div",
        priceSecondary: "Unit: 1 ex · ≈ 150 ex",
        currency: "divine",
        snapshot: "Rarity: Currency\nExalted Orb\nStack Size: 150/20",
        capturedAt: "2026-12-22T16:00:00Z",
      });
    });

    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.getByText("Exalted Orb")).toBeInTheDocument();
    expect(screen.getByText("Currency · Stack x150")).toBeInTheDocument();
    expect(screen.getByText("1.25 div")).toBeInTheDocument();
    expect(screen.getByText("Unit: 1 ex · ≈ 150 ex")).toBeInTheDocument();

    act(() => {
      fake.emitHide();
    });

    expect(container).toBeEmptyDOMElement();
  });

  it("renders fallback note when an item has no Price Catalog entry", () => {
    const fake = createFakeBridge();
    render(<QuickCheckTooltip bridge={fake.bridge} />);

    act(() => {
      fake.emitUpdate({
        title: "Breach Ring",
        subtitle: "Unidentified Rare",
        note: "Not found in Price Catalog",
        snapshot: "Rarity: Rare\nBreach Ring\nUnidentified",
        capturedAt: "2026-12-22T16:00:00Z",
      });
    });

    expect(screen.getByText("Breach Ring")).toBeInTheDocument();
    expect(screen.getByText("Not found in Price Catalog")).toBeInTheDocument();
  });

  it("renders a visible stale-price badge when serving cached catalog data past staleness threshold", () => {
    const fake = createFakeBridge();
    render(<QuickCheckTooltip bridge={fake.bridge} />);

    act(() => {
      fake.emitUpdate({
        title: "Divine Orb",
        subtitle: "Currency",
        pricePrimary: "1 div",
        priceSecondary: "≈ 120 ex",
        currency: "divine",
        staleNotice: "Stale price (updated 3h ago)",
        snapshot: "Rarity: Currency\nDivine Orb",
        capturedAt: "2026-12-22T19:00:00Z",
      });
    });

    expect(screen.getByText("1 div")).toBeInTheDocument();
    expect(screen.getByRole("note")).toHaveTextContent("Stale price (updated 3h ago)");
  });

  it("renders an explicit OCR source badge for Ground Check valuations and omits it on clipboard Quick Checks", () => {
    const fake = createFakeBridge();
    render(<QuickCheckTooltip bridge={fake.bridge} />);

    act(() => {
      fake.emitUpdate({
        title: "Exalted Orb",
        subtitle: "Currency · Stack x3",
        sourceBadge: "OCR",
        pricePrimary: "3 ex",
        priceSecondary: "Unit: 1 ex",
        currency: "exalted",
        snapshot: "3x EXALTED ORB",
        capturedAt: "2026-12-24T10:00:00Z",
      });
    });

    expect(screen.getByText("OCR")).toBeInTheDocument();
    expect(screen.getByText("3 ex")).toBeInTheDocument();
    expect(screen.getByText("Unit: 1 ex")).toBeInTheDocument();

    act(() => {
      fake.emitUpdate({
        title: "Chaos Orb",
        subtitle: "Currency",
        pricePrimary: "0.4 ex",
        currency: "exalted",
        snapshot: "Rarity: Currency\nChaos Orb",
        capturedAt: "2026-12-24T10:01:00Z",
      });
    });

    expect(screen.queryByText("OCR")).not.toBeInTheDocument();
  });
});
