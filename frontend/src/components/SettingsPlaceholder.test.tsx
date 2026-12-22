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
    onStatusUpdate(cb) {
      onStatus = cb;
      return () => {
        onStatus = null;
      };
    },
    async getStatus() {
      return initial;
    },
  };

  return {
    bridge,
    emitStatus: (next: OverlayStatus) => onStatus?.(next),
  };
}

describe("SettingsPlaceholder", () => {
  it("loads active overlay status and reflects live Pause/Resume updates from tray", async () => {
    const fake = createFakeBridge({
      paused: false,
      unifiedHotkey: "Ctrl+D",
      configPath: "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
    });

    render(<SettingsPlaceholder bridge={fake.bridge} />);

    expect(await screen.findByText("Active")).toBeInTheDocument();
    expect(screen.getByText("Ctrl+D")).toBeInTheDocument();
    expect(
      screen.getByText(
        "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json"
      )
    ).toBeInTheDocument();

    act(() => {
      fake.emitStatus({
        paused: true,
        unifiedHotkey: "Ctrl+D",
        configPath: "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
      });
    });

    expect(screen.getByText("Paused")).toBeInTheDocument();
  });
});
