import { useEffect, useRef, useState } from "react";
import { enStrings, type UIStrings } from "../i18n/en";
import type {
  OverlayBridge,
  OverlayStatus,
  SettingsUpdate,
} from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
  strings?: UIStrings;
}

type HotkeyField = "unifiedHotkey" | "quickCheckHotkey" | "groundCheckHotkey";

interface FormState {
  unifiedHotkey: string;
  quickCheckHotkey: string;
  groundCheckHotkey: string;
  league: string;
  modTolerancePercent: string;
  modToleranceMode: "min" | "symmetric";
  smartPreselectMods: boolean;
  displayCurrency: "auto" | "chaos" | "exalted" | "divine";
  catalogRefreshMinutes: string;
}

function formFromStatus(status: OverlayStatus): FormState {
  return {
    unifiedHotkey: status.unifiedHotkey,
    quickCheckHotkey: status.quickCheckHotkey ?? "",
    groundCheckHotkey: status.groundCheckHotkey ?? "",
    league: status.league,
    modTolerancePercent: String(status.modTolerancePercent),
    modToleranceMode: status.modToleranceMode,
    smartPreselectMods: status.smartPreselectMods ?? true,
    displayCurrency: status.displayCurrency,
    catalogRefreshMinutes: String(status.catalogRefreshMinutes),
  };
}

// Convert a DOM KeyboardEvent into a Wails v3 Windows accelerator string (e.g. "Ctrl+Shift+1", "F4").
// Uses physical e.code for digits, OEM punctuation, and non-Latin/AltGr letters so shifted keys
// (e.g. Shift+1 -> "!") record accurately, and rejects Win/Meta and bare modifier presses.
function formatAcceleratorFromKeyEvent(e: KeyboardEvent): string | null {
  if (e.metaKey) {
    return null;
  }

  const key = e.key;
  if (
    key === "Control" ||
    key === "Alt" ||
    key === "Shift" ||
    key === "Meta" ||
    key === "OS" ||
    key === "Escape"
  ) {
    return null;
  }

  const codeMap: Record<string, string> = {
    Space: "Space",
    Tab: "Tab",
    Backspace: "Backspace",
    Delete: "Delete",
    Home: "Home",
    End: "End",
    PageUp: "Page Up",
    PageDown: "Page Down",
    ArrowLeft: "Left",
    ArrowUp: "Up",
    ArrowRight: "Right",
    ArrowDown: "Down",
    Semicolon: ";",
    Equal: "=",
    Comma: ",",
    Minus: "-",
    Period: ".",
    Slash: "/",
    Backquote: "`",
    BracketLeft: "[",
    Backslash: "\\",
    BracketRight: "]",
    Quote: "'",
  };

  let mainKey: string | null = null;
  const code = e.code ?? "";
  if (/^Digit[0-9]$/.test(code)) {
    mainKey = code.slice(5);
  } else if (/^Key[A-Z]$/.test(code)) {
    mainKey = code.slice(3);
  } else if (/^F([1-9]|1[0-9]|2[0-4])$/.test(code)) {
    mainKey = code;
  } else if (codeMap[code]) {
    mainKey = codeMap[code];
  } else if (code === "") {
    // Only fall back to e.key when synthetic keyboard events omit e.code (never let unsupported
    // physical keys such as Numpad1 silently misbind to top-row Digit1 / VK_1).
    if (/^[a-zA-Z0-9]$/.test(key)) {
      mainKey = key.toUpperCase();
    } else if (/^F([1-9]|1[0-9]|2[0-4])$/i.test(key)) {
      mainKey = key.toUpperCase();
    } else {
      const keyFallbackMap: Record<string, string> = {
        " ": "Space",
        Tab: "Tab",
        Backspace: "Backspace",
        Delete: "Delete",
        Home: "Home",
        End: "End",
        PageUp: "Page Up",
        PageDown: "Page Down",
        ArrowLeft: "Left",
        ArrowUp: "Up",
        ArrowRight: "Right",
        ArrowDown: "Down",
        ";": ";",
        "=": "=",
        ",": ",",
        "-": "-",
        ".": ".",
        "/": "/",
        "`": "`",
        "[": "[",
        "\\": "\\",
        "]": "]",
        "'": "'",
      };
      mainKey = keyFallbackMap[key] ?? null;
    }
  }

  if (!mainKey) {
    return null;
  }

  const isFunctionKey = /^F\d+$/.test(mainKey);
  if (!e.ctrlKey && !e.altKey && !e.shiftKey && !isFunctionKey) {
    return null;
  }

  const parts: string[] = [];
  if (e.ctrlKey) parts.push("Ctrl");
  if (e.altKey) parts.push("Alt");
  if (e.shiftKey) parts.push("Shift");
  parts.push(mainKey);
  return parts.join("+");
}

export function SettingsWindow({ bridge, strings = enStrings }: Props) {
  const [status, setStatus] = useState<OverlayStatus | null>(null);
  const [form, setForm] = useState<FormState | null>(null);
  const [dirty, setDirty] = useState(false);
  const dirtyRef = useRef(false);
  dirtyRef.current = dirty;
  const [recordingField, setRecordingField] = useState<HotkeyField | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const suspendQueueRef = useRef<Promise<void>>(Promise.resolve());
  const isRecording = recordingField !== null;

  const enqueueSuspend = (suspended: boolean) => {
    suspendQueueRef.current = suspendQueueRef.current
      .then(() => bridge.setHotkeySuspended(suspended))
      .catch(() => {});
    return suspendQueueRef.current;
  };

  // Load initial overlay status/config once on mount and subscribe to live backend status updates.
  // Never depend on `dirty` here — otherwise the user's first edit would re-fetch and overwrite form state.
  useEffect(() => {
    let active = true;
    bridge
      .getStatus()
      .then((next) => {
        if (!active) return;
        setStatus(next);
        setForm((prev) => (prev === null || !dirtyRef.current ? formFromStatus(next) : prev));
      })
      .catch((err: unknown) => {
        if (active) {
          setError(err instanceof Error ? err.message : strings.errors.loadFailed);
        }
      });

    const offStatus = bridge.onStatusUpdate((next) => {
      if (!active) return;
      setStatus(next);
      // Only overwrite form inputs from background status ticks when the user has no unsaved edits.
      setForm((prev) => (prev === null || !dirtyRef.current ? formFromStatus(next) : prev));
    });

    return () => {
      active = false;
      offStatus();
    };
  }, [bridge, strings.errors.loadFailed]);

  // Suspend active OS global hotkeys strictly while recording is active (serialized on a single
  // promise chain so field switches or rapid Rebind -> Save never execute out of order).
  useEffect(() => {
    if (!isRecording) return;
    enqueueSuspend(true);
    return () => {
      enqueueSuspend(false);
    };
  }, [bridge, isRecording]);

  // Capture key combinations while a hotkey field is in recording mode.
  useEffect(() => {
    if (!recordingField) return;

    const cancelRecording = () => setRecordingField(null);
    const onVisibilityChange = () => {
      if (document.hidden) {
        cancelRecording();
      }
    };
    const onKeyDown = (e: KeyboardEvent) => {
      e.preventDefault();
      e.stopPropagation();
      if (e.key === "Escape") {
        cancelRecording();
        return;
      }
      const accel = formatAcceleratorFromKeyEvent(e);
      if (!accel) return;
      setForm((prev) => (prev ? { ...prev, [recordingField]: accel } : prev));
      setDirty(true);
      setError(null);
      setNotice(null);
      setRecordingField(null);
    };

    window.addEventListener("keydown", onKeyDown, true);
    window.addEventListener("blur", cancelRecording);
    document.addEventListener("visibilitychange", onVisibilityChange);
    return () => {
      window.removeEventListener("keydown", onKeyDown, true);
      window.removeEventListener("blur", cancelRecording);
      document.removeEventListener("visibilitychange", onVisibilityChange);
    };
  }, [recordingField]);

  const patchForm = (patch: Partial<FormState>) => {
    setForm((prev) => (prev ? { ...prev, ...patch } : prev));
    setDirty(true);
    setError(null);
    setNotice(null);
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form || saving) return;

    // Exit recording mode immediately so stale hotkey suspension cannot race with UpdateSettings.
    if (recordingField !== null) {
      setRecordingField(null);
    }

    const unified = form.unifiedHotkey.trim();
    const quick = form.quickCheckHotkey.trim();
    const ground = form.groundCheckHotkey.trim();
    if (
      (quick !== "" && unified.toLowerCase() === quick.toLowerCase()) ||
      (ground !== "" && unified.toLowerCase() === ground.toLowerCase()) ||
      (quick !== "" && ground !== "" && quick.toLowerCase() === ground.toLowerCase())
    ) {
      setError(strings.errors.hotkeyConflict);
      setNotice(null);
      return;
    }

    const rawTol = form.modTolerancePercent.trim();
    const tolPct = Number(rawTol);
    if (rawTol === "" || !Number.isFinite(tolPct) || tolPct < 0 || tolPct > 50) {
      setError(strings.errors.invalidTolerance);
      setNotice(null);
      return;
    }

    const rawRefresh = form.catalogRefreshMinutes.trim();
    const refreshMins = Number(rawRefresh);
    if (
      rawRefresh === "" ||
      !Number.isInteger(refreshMins) ||
      refreshMins < 5 ||
      refreshMins > 240
    ) {
      setError(strings.errors.invalidInterval);
      setNotice(null);
      return;
    }

    const payload: SettingsUpdate = {
      unifiedHotkey: unified,
      quickCheckHotkey: quick,
      groundCheckHotkey: ground,
      league: form.league.trim(),
      modTolerancePercent: tolPct,
      modToleranceMode: form.modToleranceMode,
      smartPreselectMods: form.smartPreselectMods,
      displayCurrency: form.displayCurrency,
      catalogRefreshMinutes: refreshMins,
    };

    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      // Wait for any in-flight suspend/unsuspend RPCs to finish before applying new hotkeys.
      await suspendQueueRef.current;
      const updated = await bridge.updateSettings(payload);
      setStatus(updated);
      setForm(formFromStatus(updated));
      setDirty(false);
      setNotice(strings.actions.savedBanner);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : strings.errors.saveFailed);
    } finally {
      setSaving(false);
    }
  };

  const handleReset = () => {
    if (!status) return;
    setForm(formFromStatus(status));
    setDirty(false);
    setError(null);
    setNotice(null);
    setRecordingField(null);
  };

  const handleOpenTradeBrowser = () => {
    bridge.openTradeBrowser().catch((err: unknown) => {
      setError(
        err instanceof Error ? err.message : strings.errors.openTradeBrowserFailed
      );
    });
  };

  const handleSyncTradeMetadata = () => {
    bridge.syncTradeMetadata().catch((err: unknown) => {
      setError(
        err instanceof Error ? err.message : strings.errors.syncTradeMetadataFailed
      );
    });
  };

  const handleRefreshCatalog = () => {
    bridge.refreshCatalog().catch((err: unknown) => {
      setError(
        err instanceof Error ? err.message : strings.errors.refreshCatalogFailed
      );
    });
  };

  const leagues = status?.leagues ?? [];
  const activeLeague = form?.league ?? status?.league ?? "";
  const hasLeagueOption = leagues.some((lg) => lg.id === activeLeague);

  return (
    <main className="flex h-full w-full flex-col gap-4 overflow-y-auto bg-zinc-950 p-5 text-zinc-100 select-text">
      <header className="flex items-start justify-between gap-3">
        <div>
          <h1 className="text-base font-semibold text-amber-300">
            {strings.app.title}
          </h1>
          <p className="mt-0.5 text-xs text-zinc-400">{strings.app.subtitle}</p>
        </div>
        {status && (
          <span
            className={
              status.paused
                ? "rounded border border-amber-500/40 bg-amber-950/50 px-2 py-0.5 text-xs font-medium text-amber-300"
                : "rounded border border-emerald-500/40 bg-emerald-950/50 px-2 py-0.5 text-xs font-medium text-emerald-300"
            }
          >
            {status.paused ? strings.app.statePaused : strings.app.stateActive}
          </span>
        )}
      </header>

      {error && (
        <div
          role="alert"
          className="rounded border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200"
        >
          {error}
        </div>
      )}

      {notice && (
        <div
          role="status"
          className="rounded border border-emerald-500/40 bg-emerald-950/40 px-3 py-2 text-xs text-emerald-200"
        >
          {notice}
        </div>
      )}

      {status?.tradeSessionRequired && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 rounded border border-amber-500/40 bg-amber-950/40 px-3 py-2 text-xs text-amber-200"
        >
          <span>{strings.session.requiredBanner}</span>
          <button
            type="button"
            onClick={handleOpenTradeBrowser}
            className="shrink-0 rounded bg-amber-500/20 px-2.5 py-1 font-medium text-amber-200 hover:bg-amber-500/30"
          >
            {strings.session.openTradeBrowser}
          </button>
        </div>
      )}

      {form && status && (
        <form noValidate onSubmit={handleSave} className="flex flex-col gap-4">
          {/* Section 1: Global Hotkeys */}
          <section className="rounded-lg border border-zinc-800 bg-zinc-900/70 p-3.5">
            <h2 className="mb-2.5 text-xs font-semibold uppercase tracking-wide text-zinc-400">
              {strings.sections.hotkeys}
            </h2>
            <div className="space-y-3 text-xs">
              <HotkeyFieldRow
                id="unified-hotkey-input"
                label={strings.hotkeys.unifiedLabel}
                help={strings.hotkeys.unifiedHelp}
                value={form.unifiedHotkey}
                recording={recordingField === "unifiedHotkey"}
                recordingHint={strings.hotkeys.recordingHint}
                recordLabel={strings.hotkeys.recordButton}
                onChange={(val) => patchForm({ unifiedHotkey: val })}
                onToggleRecord={() =>
                  setRecordingField(
                    recordingField === "unifiedHotkey" ? null : "unifiedHotkey"
                  )
                }
              />
              <HotkeyFieldRow
                id="quick-check-hotkey-input"
                label={strings.hotkeys.quickCheckLabel}
                help={strings.hotkeys.quickCheckHelp}
                placeholder={strings.hotkeys.notSet}
                value={form.quickCheckHotkey}
                recording={recordingField === "quickCheckHotkey"}
                recordingHint={strings.hotkeys.recordingHint}
                recordLabel={strings.hotkeys.recordButton}
                clearLabel={strings.hotkeys.clearButton}
                onChange={(val) => patchForm({ quickCheckHotkey: val })}
                onToggleRecord={() =>
                  setRecordingField(
                    recordingField === "quickCheckHotkey"
                      ? null
                      : "quickCheckHotkey"
                  )
                }
                onClear={() => {
                  if (recordingField === "quickCheckHotkey") {
                    setRecordingField(null);
                  }
                  patchForm({ quickCheckHotkey: "" });
                }}
              />
              <HotkeyFieldRow
                id="ground-check-hotkey-input"
                label={strings.hotkeys.groundCheckLabel}
                help={strings.hotkeys.groundCheckHelp}
                placeholder={strings.hotkeys.notSet}
                value={form.groundCheckHotkey}
                recording={recordingField === "groundCheckHotkey"}
                recordingHint={strings.hotkeys.recordingHint}
                recordLabel={strings.hotkeys.recordButton}
                clearLabel={strings.hotkeys.clearButton}
                onChange={(val) => patchForm({ groundCheckHotkey: val })}
                onToggleRecord={() =>
                  setRecordingField(
                    recordingField === "groundCheckHotkey"
                      ? null
                      : "groundCheckHotkey"
                  )
                }
                onClear={() => {
                  if (recordingField === "groundCheckHotkey") {
                    setRecordingField(null);
                  }
                  patchForm({ groundCheckHotkey: "" });
                }}
              />
            </div>
          </section>

          {/* Section 2: Active League & Price Catalog Refresh */}
          <section className="rounded-lg border border-zinc-800 bg-zinc-900/70 p-3.5">
            <h2 className="mb-2.5 text-xs font-semibold uppercase tracking-wide text-zinc-400">
              {strings.sections.leagueAndCatalog}
            </h2>
            <div className="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2">
              <div>
                <label
                  htmlFor="active-league-select"
                  className="block font-medium text-zinc-200"
                >
                  {strings.league.label}
                </label>
                <select
                  id="active-league-select"
                  aria-label={strings.league.label}
                  value={form.league}
                  onChange={(e) => patchForm({ league: e.target.value })}
                  className="mt-1 w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100"
                >
                  {!hasLeagueOption && activeLeague && (
                    <option value={activeLeague}>{activeLeague}</option>
                  )}
                  {leagues.map((lg) => (
                    <option key={lg.id} value={lg.id}>
                      {lg.text || lg.id}
                    </option>
                  ))}
                </select>
                <p className="mt-1 text-[11px] text-zinc-500">
                  {strings.league.help}
                </p>
              </div>

              <div>
                <label
                  htmlFor="catalog-refresh-minutes"
                  className="block font-medium text-zinc-200"
                >
                  {strings.league.refreshIntervalLabel}
                </label>
                <input
                  id="catalog-refresh-minutes"
                  aria-label={strings.league.refreshIntervalLabel}
                  type="number"
                  min={5}
                  max={240}
                  step={1}
                  value={form.catalogRefreshMinutes}
                  onChange={(e) =>
                    patchForm({ catalogRefreshMinutes: e.target.value })
                  }
                  className="mt-1 w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100"
                />
                <p className="mt-1 text-[11px] text-zinc-500">
                  {strings.league.refreshIntervalHelp}
                </p>
              </div>
            </div>
          </section>

          {/* Section 3: Mod Roll Tolerance & Display Currency */}
          <section className="rounded-lg border border-zinc-800 bg-zinc-900/70 p-3.5">
            <h2 className="mb-2.5 text-xs font-semibold uppercase tracking-wide text-zinc-400">
              {strings.sections.gearCheckDefaults} &amp;{" "}
              {strings.sections.pricingAndCurrency}
            </h2>
            <div className="grid grid-cols-1 gap-3 text-xs sm:grid-cols-2">
              <div>
                <label
                  htmlFor="default-tolerance-pct"
                  className="block font-medium text-zinc-200"
                >
                  {strings.tolerance.percentLabel}
                </label>
                <input
                  id="default-tolerance-pct"
                  aria-label={strings.tolerance.percentLabel}
                  type="number"
                  min={0}
                  max={50}
                  step="any"
                  value={form.modTolerancePercent}
                  onChange={(e) =>
                    patchForm({ modTolerancePercent: e.target.value })
                  }
                  className="mt-1 w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100"
                />
                <p className="mt-1 text-[11px] text-zinc-500">
                  {strings.tolerance.percentHelp}
                </p>
              </div>

              <div>
                <label
                  htmlFor="default-tolerance-mode"
                  className="block font-medium text-zinc-200"
                >
                  {strings.tolerance.modeLabel}
                </label>
                <select
                  id="default-tolerance-mode"
                  aria-label={strings.tolerance.modeLabel}
                  value={form.modToleranceMode}
                  onChange={(e) =>
                    patchForm({
                      modToleranceMode: e.target.value as "min" | "symmetric",
                    })
                  }
                  className="mt-1 w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100"
                >
                  <option value="min">{strings.tolerance.modeMin}</option>
                  <option value="symmetric">
                    {strings.tolerance.modeSymmetric}
                  </option>
                </select>
              </div>

              <div className="sm:col-span-2">
                <label className="flex items-start gap-2 text-zinc-200">
                  <input
                    id="smart-preselect-mods-checkbox"
                    aria-label={strings.tolerance.smartPreselectLabel}
                    type="checkbox"
                    checked={form.smartPreselectMods}
                    onChange={(e) =>
                      patchForm({ smartPreselectMods: e.target.checked })
                    }
                    className="mt-0.5 shrink-0 accent-amber-500"
                  />
                  <span>
                    <span className="block font-medium">
                      {strings.tolerance.smartPreselectLabel}
                    </span>
                    <span className="mt-0.5 block text-[11px] text-zinc-500">
                      {strings.tolerance.smartPreselectHelp}
                    </span>
                  </span>
                </label>
              </div>

              <div className="sm:col-span-2">
                <label
                  htmlFor="display-currency-select"
                  className="block font-medium text-zinc-200"
                >
                  {strings.currency.label}
                </label>
                <select
                  id="display-currency-select"
                  aria-label={strings.currency.label}
                  value={form.displayCurrency}
                  onChange={(e) =>
                    patchForm({
                      displayCurrency: e.target.value as
                        | "auto"
                        | "chaos"
                        | "exalted"
                        | "divine",
                    })
                  }
                  className="mt-1 w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100"
                >
                  <option value="auto">{strings.currency.optionAuto}</option>
                  <option value="exalted">
                    {strings.currency.optionExalted}
                  </option>
                  <option value="divine">{strings.currency.optionDivine}</option>
                  <option value="chaos">{strings.currency.optionChaos}</option>
                </select>
                <p className="mt-1 text-[11px] text-zinc-500">
                  {strings.currency.help}
                </p>
              </div>
            </div>
          </section>

          {/* Save / Reset Controls */}
          <div className="flex items-center justify-end gap-2">
            <button
              type="button"
              disabled={!dirty || saving}
              onClick={handleReset}
              className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs text-zinc-300 hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {strings.actions.reset}
            </button>
            <button
              type="submit"
              disabled={saving}
              className="rounded border border-amber-500/60 bg-amber-500/20 px-4 py-1.5 text-xs font-medium text-amber-100 hover:bg-amber-500/30 disabled:cursor-wait disabled:opacity-60"
            >
              {saving ? strings.actions.saving : strings.actions.save}
            </button>
          </div>
        </form>
      )}

      {/* Runtime Status & Trade Browser Actions */}
      {status && (
        <section className="rounded-lg border border-zinc-800 bg-zinc-900/50 p-3.5 text-xs">
          <h2 className="mb-2 text-xs font-semibold uppercase tracking-wide text-zinc-400">
            {strings.sections.runtimeStatus}
          </h2>
          <dl className="grid grid-cols-[120px_1fr] gap-y-1.5">
            <dt className="text-zinc-400">{strings.status.catalogLabel}</dt>
            <dd className="text-zinc-200">
              {status.catalogEntries > 0 ? (
                <span>
                  {status.catalogEntries} {strings.status.catalogIndexedSuffix}
                  {status.catalogSource && (
                    <span className="ml-1 text-zinc-400">
                      {strings.status.catalogViaPrefix} {status.catalogSource}
                    </span>
                  )}
                  {status.catalogUpdatedAt && (
                    <span className="ml-1.5 text-zinc-400">
                      ({strings.status.catalogUpdatedPrefix}{" "}
                      {status.catalogUpdatedAt})
                    </span>
                  )}
                </span>
              ) : (
                strings.status.catalogNotSynced
              )}
            </dd>

            <dt className="text-zinc-400">{strings.status.tradeMetaLabel}</dt>
            <dd className="text-zinc-200">
              {(status.tradeStatsCount ?? 0) > 0 ? (
                <span>
                  {status.tradeStatsCount} {strings.status.tradeMetaStatsSuffix} ·{" "}
                  {status.tradeItemsCount ?? 0}{" "}
                  {strings.status.tradeMetaItemsSuffix}
                </span>
              ) : (
                strings.status.tradeMetaNotSynced
              )}
            </dd>

            <dt className="text-zinc-400">{strings.status.configPathLabel}</dt>
            <dd
              className="truncate font-mono text-zinc-400"
              title={status.configPath}
            >
              {status.configPath}
            </dd>
          </dl>

          <div className="mt-3 flex flex-wrap items-center gap-2">
            <button
              type="button"
              onClick={handleOpenTradeBrowser}
              className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
            >
              {strings.session.openTradeBrowser}
            </button>
            <button
              type="button"
              onClick={handleSyncTradeMetadata}
              className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
            >
              {strings.session.syncTradeMetadata}
            </button>
            <button
              type="button"
              onClick={handleRefreshCatalog}
              className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
            >
              {strings.league.refreshNowButton}
            </button>
          </div>
        </section>
      )}
    </main>
  );
}

interface HotkeyFieldRowProps {
  id: string;
  label: string;
  help: string;
  placeholder?: string;
  value: string;
  recording: boolean;
  recordingHint: string;
  recordLabel: string;
  clearLabel?: string;
  onChange: (value: string) => void;
  onToggleRecord: () => void;
  onClear?: () => void;
}

function HotkeyFieldRow({
  id,
  label,
  help,
  placeholder,
  value,
  recording,
  recordingHint,
  recordLabel,
  clearLabel,
  onChange,
  onToggleRecord,
  onClear,
}: HotkeyFieldRowProps) {
  return (
    <div>
      <label htmlFor={id} className="block font-medium text-zinc-200">
        {label}
      </label>
      <div className="mt-1 flex items-center gap-2">
        <input
          id={id}
          aria-label={label}
          type="text"
          placeholder={placeholder}
          value={recording ? recordingHint : value}
          readOnly={recording}
          onChange={(e) => onChange(e.target.value)}
          className="flex-1 rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 placeholder:text-zinc-600"
        />
        <button
          type="button"
          onClick={onToggleRecord}
          className="rounded border border-zinc-700 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-200 hover:bg-zinc-800"
        >
          {recordLabel}
        </button>
        {onClear && clearLabel && value && (
          <button
            type="button"
            onClick={onClear}
            className="rounded border border-zinc-700 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-400 hover:text-zinc-100"
          >
            {clearLabel}
          </button>
        )}
      </div>
      <p className="mt-1 text-[11px] text-zinc-500">{help}</p>
    </div>
  );
}
