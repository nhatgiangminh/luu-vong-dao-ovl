import { act, fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { enStrings } from "../i18n/en";
import { SettingsWindow } from "./SettingsWindow";
import type {
  OverlayBridge,
  OverlayStatus,
  SettingsUpdate,
} from "../lib/bridge";

function createFakeBridge(
  initial: OverlayStatus,
  updateImpl?: (u: SettingsUpdate) => Promise<OverlayStatus>
) {
  let onStatus: ((s: OverlayStatus) => void) | null = null;
  const getStatus = vi.fn(async () => initial);
  const openTradeBrowser = vi.fn(async () => {});
  const syncTradeMetadata = vi.fn(async () => {});
  const refreshCatalog = vi.fn(async () => {});
  const setHotkeySuspended = vi.fn(async () => {});
  const updateSettings = vi.fn(
    updateImpl ??
      (async (u: SettingsUpdate): Promise<OverlayStatus> => ({
        ...initial,
        unifiedHotkey: u.unifiedHotkey,
        quickCheckHotkey: u.quickCheckHotkey,
        groundCheckHotkey: u.groundCheckHotkey ?? initial.groundCheckHotkey,
        league: u.league,
        modTolerancePercent: u.modTolerancePercent,
        modToleranceMode: u.modToleranceMode,
        smartPreselectMods: u.smartPreselectMods,
        displayCurrency: u.displayCurrency,
        catalogRefreshMinutes: u.catalogRefreshMinutes,
      }))
  );

  const bridge: OverlayBridge = {
    onTooltipUpdate: () => () => {},
    onTooltipHide: () => () => {},
    onGearUpdate: () => () => {},
    onGearHide: () => () => {},
    onStatusUpdate(cb) {
      onStatus = cb;
      return () => {
        onStatus = null;
      };
    },
    getStatus,
    async closeGearPanel() {},
    openTradeBrowser,
    syncTradeMetadata,
    refreshCatalog,
    setHotkeySuspended,
    updateSettings,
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
    getStatus,
    openTradeBrowser,
    syncTradeMetadata,
    refreshCatalog,
    setHotkeySuspended,
    updateSettings,
    emitStatus: (next: OverlayStatus) => onStatus?.(next),
  };
}

const baseStatus: OverlayStatus = {
  paused: false,
  unifiedHotkey: "Ctrl+D",
  quickCheckHotkey: "",
  groundCheckHotkey: "Ctrl+Shift+D",
  league: "Standard",
  leagues: [
    { id: "Dawn of the Hunt", text: "Dawn of the Hunt", realm: "poe2" },
    { id: "Standard", text: "Standard", realm: "poe2" },
  ],
  displayCurrency: "auto",
  modTolerancePercent: 10,
  modToleranceMode: "min",
  smartPreselectMods: true,
  catalogRefreshMinutes: 20,
  catalogEntries: 0,
  tradeStatsCount: 0,
  tradeItemsCount: 0,
  tradeSessionRequired: false,
  configPath:
    "C:\\Users\\player\\AppData\\Roaming\\luu-vong-dao-ovl\\config.json",
};

describe("SettingsWindow", () => {
  it("loads settings once, preserves unsaved edits across async ticks, records shifted/physical hotkeys, saves live, and reflects status updates", async () => {
    const fake = createFakeBridge(baseStatus);
    render(<SettingsWindow bridge={fake.bridge} />);

    expect(await screen.findByText(enStrings.app.stateActive)).toBeInTheDocument();
    expect(fake.getStatus).toHaveBeenCalledTimes(1);

    // First edit must survive microtasks and NOT re-fetch/wipe back to saved values.
    await act(async () => {
      fireEvent.change(screen.getByLabelText(enStrings.league.label), {
        target: { value: "Dawn of the Hunt" },
      });
    });
    expect(fake.getStatus).toHaveBeenCalledTimes(1);
    expect(screen.getByLabelText(enStrings.league.label)).toHaveValue(
      "Dawn of the Hunt"
    );

    // Record Ctrl+Shift+1 (browser reports key:"!" with code:"Digit1"); also verify OS hotkeys suspend/resume
    // and switching Rebind directly between fields does not bounce setHotkeySuspended(false).
    const rebindButtons = screen.getAllByRole("button", {
      name: enStrings.hotkeys.recordButton,
    });
    await act(async () => {
      fireEvent.click(rebindButtons[1]);
    });
    expect(fake.setHotkeySuspended).toHaveBeenCalledTimes(1);
    expect(fake.setHotkeySuspended).toHaveBeenLastCalledWith(true);

    await act(async () => {
      fireEvent.click(rebindButtons[0]);
    });
    // Still recording -> no spurious unsuspend bounce on field switch.
    expect(fake.setHotkeySuspended).toHaveBeenCalledTimes(1);

    // Pressing Win+F4 or unsupported Numpad keys (Ctrl+Numpad1) is ignored while recording.
    fireEvent.keyDown(window, { key: "F4", code: "F4", metaKey: true });
    fireEvent.keyDown(window, { key: "1", code: "Numpad1", ctrlKey: true });
    expect(screen.getByLabelText(enStrings.hotkeys.unifiedLabel)).toHaveValue(
      enStrings.hotkeys.recordingHint
    );

    await act(async () => {
      fireEvent.keyDown(window, {
        key: "!",
        code: "Digit1",
        ctrlKey: true,
        shiftKey: true,
      });
    });
    expect(screen.getByLabelText(enStrings.hotkeys.unifiedLabel)).toHaveValue(
      "Ctrl+Shift+1"
    );
    expect(fake.setHotkeySuspended).toHaveBeenLastCalledWith(false);

    // Record an optional Quick Check shortcut (Alt+F2).
    await act(async () => {
      fireEvent.click(rebindButtons[1]);
    });
    await act(async () => {
      fireEvent.keyDown(window, { key: "F2", code: "F2", altKey: true });
    });
    expect(screen.getByLabelText(enStrings.hotkeys.quickCheckLabel)).toHaveValue(
      "Alt+F2"
    );

    // Record a custom Ground Check OCR hotkey (Ctrl+Shift+G).
    await act(async () => {
      fireEvent.click(rebindButtons[2]);
    });
    await act(async () => {
      fireEvent.keyDown(window, {
        key: "G",
        code: "KeyG",
        ctrlKey: true,
        shiftKey: true,
      });
    });
    expect(screen.getByLabelText(enStrings.hotkeys.groundCheckLabel)).toHaveValue(
      "Ctrl+Shift+G"
    );

    // Customize Mod Roll Tolerance (including decimal support), Display Currency, and Catalog Refresh Interval.
    fireEvent.change(screen.getByLabelText(enStrings.tolerance.percentLabel), {
      target: { value: "7.5" },
    });
    fireEvent.change(screen.getByLabelText(enStrings.tolerance.modeLabel), {
      target: { value: "symmetric" },
    });
    fireEvent.change(screen.getByLabelText(enStrings.currency.label), {
      target: { value: "chaos" },
    });
    fireEvent.change(
      screen.getByLabelText(enStrings.league.refreshIntervalLabel),
      { target: { value: "15" } }
    );
    const smartCheckbox = screen.getByLabelText(
      enStrings.tolerance.smartPreselectLabel
    );
    expect(smartCheckbox).toBeChecked();
    fireEvent.click(smartCheckbox);
    expect(smartCheckbox).not.toBeChecked();

    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: enStrings.actions.save })
      );
    });

    expect(fake.updateSettings).toHaveBeenCalledWith({
      unifiedHotkey: "Ctrl+Shift+1",
      quickCheckHotkey: "Alt+F2",
      groundCheckHotkey: "Ctrl+Shift+G",
      league: "Dawn of the Hunt",
      modTolerancePercent: 7.5,
      modToleranceMode: "symmetric",
      smartPreselectMods: false,
      displayCurrency: "chaos",
      catalogRefreshMinutes: 15,
    });
    expect(screen.getByRole("status")).toHaveTextContent(
      enStrings.actions.savedBanner
    );

    // Live status update reflects Paused, catalog sync, Trade2 metadata, and SessionRequired alert.
    act(() => {
      fake.emitStatus({
        ...baseStatus,
        paused: true,
        unifiedHotkey: "Ctrl+Shift+1",
        quickCheckHotkey: "Alt+F2",
        league: "Dawn of the Hunt",
        catalogEntries: 412,
        catalogSource: "poe2scout",
        catalogUpdatedAt: "2026-12-23T16:30:00Z",
        tradeStatsCount: 1850,
        tradeItemsCount: 620,
        tradeSessionRequired: true,
      });
    });

    expect(screen.getByText(enStrings.app.statePaused)).toBeInTheDocument();
    expect(screen.getByText(/412 items indexed/)).toBeInTheDocument();
    expect(screen.getByText(/1850 stats · 620 items/)).toBeInTheDocument();
    expect(screen.getByRole("alert")).toHaveTextContent(
      enStrings.session.requiredBanner
    );

    fireEvent.click(
      screen.getAllByRole("button", {
        name: enStrings.session.openTradeBrowser,
      })[0]
    );
    expect(fake.openTradeBrowser).toHaveBeenCalledTimes(1);

    fireEvent.click(
      screen.getByRole("button", { name: enStrings.session.syncTradeMetadata })
    );
    expect(fake.syncTradeMetadata).toHaveBeenCalledTimes(1);

    fireEvent.click(
      screen.getByRole("button", { name: enStrings.league.refreshNowButton })
    );
    expect(fake.refreshCatalog).toHaveBeenCalledTimes(1);

    // Ensure no POESESSID input or prompt exists anywhere in Settings UI (ADR 0003).
    expect(screen.queryByText(/POESESSID/i)).not.toBeInTheDocument();
  });

  it("validates blank tolerance, supports Escape cancel & Reset Unsaved, blocks conflicting hotkeys, and surfaces OS conflict errors", async () => {
    const fake = createFakeBridge(baseStatus, async () => {
      throw new Error(
        'register Unified Hotkey "Alt+D" failed (may conflict with another app)'
      );
    });
    render(<SettingsWindow bridge={fake.bridge} />);

    await screen.findByText(enStrings.app.stateActive);

    // Escape cancels hotkey recording and restores OS hotkeys without changing the field.
    const rebindButtons = screen.getAllByRole("button", {
      name: enStrings.hotkeys.recordButton,
    });
    await act(async () => {
      fireEvent.click(rebindButtons[0]);
    });
    await act(async () => {
      fireEvent.keyDown(window, { key: "Escape" });
    });
    expect(screen.getByLabelText(enStrings.hotkeys.unifiedLabel)).toHaveValue(
      "Ctrl+D"
    );
    expect(fake.setHotkeySuspended).toHaveBeenLastCalledWith(false);

    // Clearing tolerance must show validation error instead of silently saving 0%.
    fireEvent.change(screen.getByLabelText(enStrings.tolerance.percentLabel), {
      target: { value: "" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: enStrings.actions.save })
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      enStrings.errors.invalidTolerance
    );
    expect(fake.updateSettings).not.toHaveBeenCalled();

    // Reset Unsaved reverts dirty edits back to saved status.
    fireEvent.click(
      screen.getByRole("button", { name: enStrings.actions.reset })
    );
    expect(screen.getByLabelText(enStrings.tolerance.percentLabel)).toHaveValue(
      10
    );

    // Setting Quick Check shortcut equal to Unified Hotkey fails locally without calling backend.
    fireEvent.change(screen.getByLabelText(enStrings.hotkeys.quickCheckLabel), {
      target: { value: "Ctrl+D" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: enStrings.actions.save })
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      enStrings.errors.hotkeyConflict
    );
    expect(fake.updateSettings).not.toHaveBeenCalled();

    // Clicking Clear while Quick Check field is recording exits recording mode and restores OS hotkeys.
    await act(async () => {
      fireEvent.click(rebindButtons[1]);
    });
    expect(fake.setHotkeySuspended).toHaveBeenLastCalledWith(true);
    const clearButtons = screen.getAllByRole("button", {
      name: enStrings.hotkeys.clearButton,
    });
    await act(async () => {
      fireEvent.click(clearButtons[0]);
    });
    expect(screen.getByLabelText(enStrings.hotkeys.quickCheckLabel)).toHaveValue("");
    expect(fake.setHotkeySuspended).toHaveBeenLastCalledWith(false);

    // Setting Ground Check hotkey equal to Unified Hotkey fails locally without calling backend,
    // and clearing Ground Check hotkey disables it cleanly.
    fireEvent.change(screen.getByLabelText(enStrings.hotkeys.groundCheckLabel), {
      target: { value: "Ctrl+D" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: enStrings.actions.save })
    );
    expect(screen.getByRole("alert")).toHaveTextContent(
      enStrings.errors.hotkeyConflict
    );
    expect(fake.updateSettings).not.toHaveBeenCalled();

    fireEvent.click(
      screen.getByRole("button", { name: enStrings.hotkeys.clearButton })
    );
    expect(screen.getByLabelText(enStrings.hotkeys.groundCheckLabel)).toHaveValue("");

    // Pick Alt+D -> backend OS conflict error is surfaced cleanly.
    fireEvent.change(screen.getByLabelText(enStrings.hotkeys.unifiedLabel), {
      target: { value: "Alt+D" },
    });
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: enStrings.actions.save })
      );
    });
    expect(screen.getByRole("alert")).toHaveTextContent(
      /conflict with another app/i
    );
  });
});
