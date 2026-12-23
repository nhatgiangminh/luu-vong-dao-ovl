import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { GearCheckPanel } from "./GearCheckPanel";
import type {
  GearCheckPayload,
  OverlayBridge,
  OverlayStatus,
} from "../lib/bridge";

function createFakeBridge() {
  let onGearUpdate: ((p: GearCheckPayload) => void) | null = null;
  let onGearHide: (() => void) | null = null;
  const closeGearPanel = vi.fn(async () => {});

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
        league: "Standard",
        displayCurrency: "auto",
        catalogEntries: 0,
        configPath: "",
      };
    },
    closeGearPanel,
    async openTradeBrowser() {},
    async syncTradeMetadata() {},
    async setLeague() {},
  };

  return {
    bridge,
    closeGearPanel,
    emitGearUpdate: (p: GearCheckPayload) => onGearUpdate?.(p),
    emitGearHide: () => onGearHide?.(),
  };
}

const sampleWeaponPayload: GearCheckPayload = {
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
  it("renders parsed mods, tiers, separated Socketed Mods, Normalized Gear Stats, and Mod Roll Tolerance controls", () => {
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

    // Manual override on max is preserved when tolerance % changes.
    fireEvent.change(maxInput, { target: { value: "45" } });
    fireEvent.change(screen.getByLabelText("Mod Roll Tolerance percent"), {
      target: { value: "10" },
    });
    expect(maxInput).toHaveValue("45");

    // Pressing Escape closes the panel and requests focus return to Path of Exile 2.
    fireEvent.keyDown(window, { key: "Escape" });
    expect(fake.closeGearPanel).toHaveBeenCalledWith(true);
  });
});
