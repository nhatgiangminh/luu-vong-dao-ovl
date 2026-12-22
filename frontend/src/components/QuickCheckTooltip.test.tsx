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
    onStatusUpdate() {
      return () => {};
    },
    async getStatus(): Promise<OverlayStatus> {
      return { paused: false, unifiedHotkey: "Ctrl+D", configPath: "" };
    },
  };

  return {
    bridge,
    emitUpdate: (payload: TooltipPayload) => onUpdate?.(payload),
    emitHide: () => onHide?.(),
  };
}

describe("QuickCheckTooltip", () => {
  it("stays empty until an Item Snapshot arrives, renders it, and clears on hide", () => {
    const fake = createFakeBridge();
    const { container } = render(<QuickCheckTooltip bridge={fake.bridge} />);

    expect(container).toBeEmptyDOMElement();

    act(() => {
      fake.emitUpdate({
        title: "Divine Orb",
        subtitle: "Rarity: Currency",
        snapshot: "Rarity: Currency\nDivine Orb",
        capturedAt: "2026-12-22T16:00:00Z",
      });
    });

    expect(screen.getByRole("status")).toBeInTheDocument();
    expect(screen.getByText("Divine Orb")).toBeInTheDocument();
    expect(screen.getByText("Rarity: Currency")).toBeInTheDocument();

    act(() => {
      fake.emitHide();
    });

    expect(container).toBeEmptyDOMElement();
  });
});
