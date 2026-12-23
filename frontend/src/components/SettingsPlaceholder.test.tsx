import { act, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { SettingsPlaceholder } from "./SettingsPlaceholder";
import type { OverlayBridge, OverlayStatus } from "../lib/bridge";

function createFakeBridge(initial: OverlayStatus) {
  let onStatus: ((s: OverlayStatus) => void) | null = null;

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
  };

  return {
    bridge,
    emitStatus: (next: OverlayStatus) => onStatus?.(next),
  };
}

describe("SettingsPlaceholder", () => {
  it("loads active overlay status and reflects live Pause/Resume and catalog updates", async () => {
    const fake = createFakeBridge({
      paused: false,
      unifiedHotkey: "Ctrl+D",
      league: "Dawn of the Hunt",
      displayCurrency: "auto",
      catalogEntries: 0,
      configPath: "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
    });

    render(<SettingsPlaceholder bridge={fake.bridge} />);

    expect(await screen.findByText("Active")).toBeInTheDocument();
    expect(screen.getByText("Ctrl+D")).toBeInTheDocument();
    expect(screen.getByText("Dawn of the Hunt")).toBeInTheDocument();
    expect(screen.getByText("Not synced yet")).toBeInTheDocument();

    act(() => {
      fake.emitStatus({
        paused: true,
        unifiedHotkey: "Ctrl+D",
        league: "Dawn of the Hunt",
        displayCurrency: "auto",
        catalogEntries: 412,
        catalogSource: "poe2scout",
        catalogUpdatedAt: "2026-12-22T16:30:00Z",
        configPath: "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
      });
    });

    expect(screen.getByText("Paused")).toBeInTheDocument();
    expect(screen.getByText(/412 items indexed/)).toBeInTheDocument();
    expect(screen.getByText(/via poe2scout/)).toBeInTheDocument();
    expect(screen.getByText(/2026-12-22T16:30:00Z/)).toBeInTheDocument();
  });
});
