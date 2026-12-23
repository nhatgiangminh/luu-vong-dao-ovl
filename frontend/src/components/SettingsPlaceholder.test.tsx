import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SettingsPlaceholder } from "./SettingsPlaceholder";
import type { OverlayBridge, OverlayStatus } from "../lib/bridge";

function createFakeBridge(initial: OverlayStatus) {
  let onStatus: ((s: OverlayStatus) => void) | null = null;
  const openTradeBrowser = vi.fn(async () => {});
  const syncTradeMetadata = vi.fn(async () => {});
  const setLeague = vi.fn(async () => {});

  const bridge: OverlayBridge = {
    onTooltipUpdate() {
      return () => {};
    },
    onTooltipHide() {
      return () => {};
    },
    onGearUpdate: () => () => {},
    onGearHide: () => () => {},
    onStatusUpdate(cb) {
      onStatus = cb;
      return () => {
        onStatus = null;
      };
    },
    async getStatus() {
      return initial;
    },
    async closeGearPanel() {},
    openTradeBrowser,
    syncTradeMetadata,
    setLeague,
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
    openTradeBrowser,
    syncTradeMetadata,
    setLeague,
    emitStatus: (next: OverlayStatus) => onStatus?.(next),
  };
}

describe("SettingsPlaceholder", () => {
  it("loads active overlay status, reflects live updates, exposes live leagues, and surfaces Trade Session recovery", async () => {
    const fake = createFakeBridge({
      paused: false,
      unifiedHotkey: "Ctrl+D",
      league: "Standard",
      leagues: [
        { id: "Dawn of the Hunt", text: "Dawn of the Hunt", realm: "poe2" },
        { id: "Standard", text: "Standard", realm: "poe2" },
      ],
      displayCurrency: "auto",
      catalogEntries: 0,
      tradeStatsCount: 0,
      tradeItemsCount: 0,
      tradeSessionRequired: false,
      configPath:
        "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
    });

    render(<SettingsPlaceholder bridge={fake.bridge} />);

    expect(await screen.findByText("Active")).toBeInTheDocument();
    expect(screen.getByText("Ctrl+D")).toBeInTheDocument();
    expect(screen.getByLabelText("Active League")).toHaveValue("Standard");
    expect(screen.getByText("Not synced yet")).toBeInTheDocument();

    // Selecting a live league fetched from Trade2 metadata updates active league.
    fireEvent.change(screen.getByLabelText("Active League"), {
      target: { value: "Dawn of the Hunt" },
    });
    expect(fake.setLeague).toHaveBeenCalledWith("Dawn of the Hunt");

    // Emit updated status with synced catalog, Trade2 metadata counts, and SessionRequired alert.
    act(() => {
      fake.emitStatus({
        paused: true,
        unifiedHotkey: "Ctrl+D",
        league: "Dawn of the Hunt",
        leagues: [
          { id: "Dawn of the Hunt", text: "Dawn of the Hunt", realm: "poe2" },
          { id: "Standard", text: "Standard", realm: "poe2" },
        ],
        displayCurrency: "auto",
        catalogEntries: 412,
        catalogSource: "poe2scout",
        catalogUpdatedAt: "2026-12-22T16:30:00Z",
        tradeStatsCount: 1850,
        tradeItemsCount: 620,
        tradeSessionRequired: true,
        configPath:
          "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
      });
    });

    expect(screen.getByText("Paused")).toBeInTheDocument();
    expect(screen.getByText(/412 items indexed/)).toBeInTheDocument();
    expect(screen.getByText(/via poe2scout/)).toBeInTheDocument();
    expect(screen.getByText(/2026-12-22T16:30:00Z/)).toBeInTheDocument();
    expect(screen.getByText(/1850 stats · 620 items/)).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(
      /Trade Session sign-in or Cloudflare verification required/
    );

    // Clicking the recovery action opens the embedded WebView2 Trade Browser.
    const openButtons = screen.getAllByRole("button", {
      name: "Open Trade Browser",
    });
    fireEvent.click(openButtons[0]);
    expect(fake.openTradeBrowser).toHaveBeenCalledTimes(1);

    // Clicking Sync Trade Metadata invokes the sync bridge action.
    fireEvent.click(
      screen.getByRole("button", { name: "Sync Trade Metadata" })
    );
    expect(fake.syncTradeMetadata).toHaveBeenCalledTimes(1);

    // Ensure no POESESSID input or prompt exists anywhere in the UI (ADR 0003).
    expect(screen.queryByText(/POESESSID/i)).not.toBeInTheDocument();
  });
});
