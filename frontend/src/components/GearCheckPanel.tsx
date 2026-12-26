import { useCallback, useEffect, useRef, useState } from "react";
import type {
  BoundFilter,
  GearCheckPayload,
  GearModFilter,
  GearSearchRequest,
  ListingSummary,
  OverlayBridge,
  StatFilterInput,
} from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
}

interface EditableFilterRow {
  id: string;
  statId?: string;
  label: string;
  kind?: GearModFilter["kind"];
  affix?: GearModFilter["affix"];
  tier?: number;
  isHybrid?: boolean;
  value?: number;
  isFloat?: boolean;
  checked: boolean;
  smartDefault: boolean;
  min: string;
  max: string;
  manual: boolean;
}

type CorruptedMode = "no" | "yes" | "any";
type ToleranceMode = "min" | "symmetric";

function roundBound(v: number, isFloat: boolean, isUpper: boolean): number {
  if (isFloat) {
    return Math.round(v * 100) / 100;
  }
  if (Math.abs(v - Math.round(v)) < 1e-9) {
    return Math.round(v);
  }
  return isUpper ? Math.ceil(v) : Math.floor(v);
}

function computeBounds(
  value: number | undefined,
  isFloat: boolean | undefined,
  tolerancePct: number,
  mode: ToleranceMode
): { min: string; max: string } {
  if (value === undefined) {
    return { min: "", max: "" };
  }
  const pct = Math.max(0, Math.min(50, Number.isFinite(tolerancePct) ? tolerancePct : 0));
  const delta = Math.abs(value) * (pct / 100);
  const minVal = roundBound(value - delta, Boolean(isFloat), false);
  const maxVal =
    mode === "symmetric" ? roundBound(value + delta, Boolean(isFloat), true) : undefined;
  return {
    min: String(minVal),
    max: maxVal !== undefined ? String(maxVal) : "",
  };
}

function toModRows(mods: GearModFilter[]): EditableFilterRow[] {
  return mods.map((m) => ({
    id: m.id,
    statId: m.statId,
    label: m.text,
    kind: m.kind,
    affix: m.affix,
    tier: m.tier,
    isHybrid: m.isHybrid,
    value: m.value,
    isFloat: m.isFloat,
    checked: m.checked,
    smartDefault: Boolean(m.smartDefault),
    min: m.min !== undefined ? String(m.min) : "",
    max: m.max !== undefined ? String(m.max) : "",
    manual: false,
  }));
}

function buildNormalizedStatRows(
  payload: GearCheckPayload,
  tolerancePct: number,
  mode: ToleranceMode
): EditableFilterRow[] {
  const rows: EditableFilterRow[] = [];
  const stats = payload.normalizedStats;

  const pushStat = (id: string, label: string, val: number | undefined, isFloat: boolean) => {
    if (!val || val <= 0) return;
    const bounds = computeBounds(val, isFloat, tolerancePct, mode);
    rows.push({
      id,
      label: `${label}: ${val}`,
      value: val,
      isFloat,
      checked: false,
      smartDefault: false,
      min: bounds.min,
      max: bounds.max,
      manual: false,
    });
  };

  if (stats.hasWeaponStats) {
    pushStat("stat-total-dps", "Total DPS", stats.totalDPS, true);
    pushStat("stat-pdps", "Physical DPS (pDPS)", stats.pDPS, true);
    pushStat("stat-edps", "Elemental DPS (eDPS)", stats.eDPS, true);
  }
  if (stats.hasArmourStats) {
    pushStat("stat-armour", "Armour", stats.armour, false);
    pushStat("stat-evasion", "Evasion", stats.evasion, false);
    pushStat("stat-es", "Energy Shield", stats.energyShield, false);
  }
  return rows;
}

function parseOptionalBound(raw: string, fieldLabel: string): number | undefined {
  const trimmed = raw.trim();
  if (trimmed === "") {
    return undefined;
  }
  const parsed = Number(trimmed);
  if (!Number.isFinite(parsed)) {
    throw new Error(`Invalid number "${trimmed}" for ${fieldLabel}`);
  }
  return parsed;
}

function buildBoundFromRow(row: EditableFilterRow): BoundFilter | undefined {
  const min = parseOptionalBound(row.min, row.label);
  const max = parseOptionalBound(row.max, row.label);
  if (min !== undefined && max !== undefined && min > max) {
    throw new Error(`Min (${min}) cannot exceed max (${max}) for ${row.label}`);
  }
  if (min === undefined && max === undefined) {
    return undefined;
  }
  return { min, max };
}

function parseRateLimitSeconds(message: string): number | null {
  const match = message.match(/rate limited:\s*retry in\s+(\d+)s/i);
  if (!match) return null;
  const secs = Number(match[1]);
  return Number.isFinite(secs) && secs > 0 ? secs : 1;
}

function affixBadge(row: EditableFilterRow): string | null {
  if (row.kind === "implicit") return "Implicit";
  if (row.kind === "enchant") return "Enchant";
  if (row.kind === "fractured") return row.tier ? `Frac T${row.tier}` : "Fractured";
  if (row.kind === "desecrated") return row.tier ? `Desec T${row.tier}` : "Desecrated";
  if (row.kind === "socketed") return "Rune";
  if (row.affix === "Prefix") return row.tier ? `P${row.tier}` : "P";
  if (row.affix === "Suffix") return row.tier ? `S${row.tier}` : "S";
  if (row.tier) return `T${row.tier}`;
  return null;
}

// Minimalist tier highlighting: distinctly accent Fractured, Socketed, T1 (gold),
// and T2 (emerald/cyan), while keeping T3+ and untiered lines calm and neutral.
function getRowTierStyle(row: EditableFilterRow): {
  highlight: "fractured" | "socketed" | "t1" | "t2" | "neutral";
  rowClass: string;
  badgeClass: string;
} {
  if (row.kind === "fractured") {
    return {
      highlight: "fractured",
      rowClass: "border-fuchsia-400/45 border-l-2 border-l-fuchsia-400 bg-fuchsia-950/20",
      badgeClass: "border border-fuchsia-400/50 bg-fuchsia-500/20 font-semibold text-fuchsia-200",
    };
  }
  if (row.kind === "socketed") {
    return {
      highlight: "socketed",
      rowClass: "border-cyan-800/60 bg-cyan-950/20",
      badgeClass: "bg-cyan-950/80 text-cyan-300",
    };
  }
  if (row.tier === 1) {
    return {
      highlight: "t1",
      rowClass: "border-amber-500/45 bg-amber-950/20",
      badgeClass: "bg-amber-500/25 font-semibold text-amber-200 ring-1 ring-amber-400/40",
    };
  }
  if (row.tier === 2) {
    return {
      highlight: "t2",
      rowClass: "border-emerald-500/35 bg-emerald-950/15",
      badgeClass: "bg-emerald-500/20 font-semibold text-emerald-300 ring-1 ring-emerald-400/30",
    };
  }
  return {
    highlight: "neutral",
    rowClass: "border-zinc-800/90 bg-zinc-900/60",
    badgeClass: "bg-zinc-800 text-zinc-400",
  };
}

export function GearCheckPanel({ bridge }: Props) {
  const [payload, setPayload] = useState<GearCheckPayload | null>(null);
  const [tolerancePct, setTolerancePct] = useState(10);
  const [toleranceMode, setToleranceMode] = useState<ToleranceMode>("min");
  const [matchBaseType, setMatchBaseType] = useState(false);
  const [filterItemLevel, setFilterItemLevel] = useState(false);
  const [filterSockets, setFilterSockets] = useState(false);
  const [corruptedFilter, setCorruptedFilter] = useState<CorruptedMode>("no");
  const [statRows, setStatRows] = useState<EditableFilterRow[]>([]);
  const [nativeRows, setNativeRows] = useState<EditableFilterRow[]>([]);
  const [socketedRows, setSocketedRows] = useState<EditableFilterRow[]>([]);

  // Explicit live Trade2 search state (cleared whenever a new item is opened).
  const [searching, setSearching] = useState(false);
  const [summary, setSummary] = useState<ListingSummary | null>(null);
  const [searchError, setSearchError] = useState<string | null>(null);
  const [rateLimitSeconds, setRateLimitSeconds] = useState(0);
  const searchSeqRef = useRef(0);
  const searchingRef = useRef(false);
  const bodyRef = useRef<HTMLDivElement | null>(null);

  const scrollBodyToTop = useCallback(() => {
    if (bodyRef.current) {
      bodyRef.current.scrollTop = 0;
    }
  }, []);

  // Live 1-second countdown while an HTTP 429 rate-limit cooldown is active.
  useEffect(() => {
    if (rateLimitSeconds <= 0) return;
    const id = window.setInterval(() => {
      setRateLimitSeconds((prev) => (prev <= 1 ? 0 : prev - 1));
    }, 1000);
    return () => window.clearInterval(id);
  }, [rateLimitSeconds > 0]);

  useEffect(() => {
    const offUpdate = bridge.onGearUpdate((next) => {
      searchSeqRef.current += 1;
      searchingRef.current = false;
      setPayload(next);
      setTolerancePct(next.tolerancePercent);
      setToleranceMode(next.toleranceMode);
      setMatchBaseType(false);
      setFilterItemLevel(false);
      setFilterSockets(false);
      setCorruptedFilter(next.defaultCorruptedFilter);
      setStatRows(buildNormalizedStatRows(next, next.tolerancePercent, next.toleranceMode));
      setNativeRows(toModRows(next.nativeMods));
      setSocketedRows(toModRows(next.socketedMods));
      setSearching(false);
      setSummary(null);
      setSearchError(null);
      setRateLimitSeconds(next.rateLimitRetrySeconds ?? 0);
    });
    const offHide = bridge.onGearHide(() => {
      searchSeqRef.current += 1;
      searchingRef.current = false;
      setPayload(null);
      setSearching(false);
      setSummary(null);
      setSearchError(null);
      setRateLimitSeconds(0);
    });
    return () => {
      offUpdate();
      offHide();
    };
  }, [bridge]);

  // Build the explicit GearSearchRequest from currently checked filters and invoke backend Trade2 search.
  const handleSearch = useCallback(async () => {
    if (!payload || searchingRef.current || rateLimitSeconds > 0) return;

    let req: GearSearchRequest;
    try {
      const checkedStats: StatFilterInput[] = [];
      for (const row of [...nativeRows, ...socketedRows]) {
        if (!row.checked) continue;
        const bound = buildBoundFromRow(row);
        checkedStats.push({
          statId: row.statId,
          kind: row.kind,
          text: row.label,
          min: bound?.min,
          max: bound?.max,
        });
      }

      const findStatBound = (id: string): BoundFilter | undefined => {
        const row = statRows.find((r) => r.id === id && r.checked);
        return row ? buildBoundFromRow(row) : undefined;
      };

      req = {
        league: payload.league,
        baseType: payload.baseType,
        matchBaseType,
        itemClass: payload.itemClass,
        gearGroup: payload.gearGroup,
        rarity: payload.rarity,
        itemLevel: filterItemLevel && payload.itemLevel > 0 ? payload.itemLevel : undefined,
        sockets: filterSockets && payload.sockets > 0 ? payload.sockets : undefined,
        corrupted: corruptedFilter,
        totalDPS: findStatBound("stat-total-dps"),
        physicalDPS: findStatBound("stat-pdps"),
        elementalDPS: findStatBound("stat-edps"),
        armour: findStatBound("stat-armour"),
        evasion: findStatBound("stat-evasion"),
        energyShield: findStatBound("stat-es"),
        stats: checkedStats,
      };
    } catch (err: unknown) {
      setSearchError(err instanceof Error ? err.message : "Invalid filter bounds");
      scrollBodyToTop();
      return;
    }

    const seq = ++searchSeqRef.current;
    searchingRef.current = true;
    setSearching(true);
    setSearchError(null);

    try {
      const result = await bridge.searchGear(req);
      if (searchSeqRef.current !== seq) return;
      setRateLimitSeconds(0);
      setSummary(result);
      scrollBodyToTop();
    } catch (err: unknown) {
      if (searchSeqRef.current !== seq) return;
      const msg = err instanceof Error ? err.message : "Trade2 search failed";
      const retrySecs = parseRateLimitSeconds(msg);
      if (retrySecs !== null) {
        setRateLimitSeconds(retrySecs);
        setSearchError(null);
      } else {
        setSummary(null);
        setSearchError(msg);
      }
      scrollBodyToTop();
    } finally {
      if (searchSeqRef.current === seq) {
        searchingRef.current = false;
        setSearching(false);
      }
    }
  }, [
    bridge,
    corruptedFilter,
    filterItemLevel,
    filterSockets,
    matchBaseType,
    nativeRows,
    payload,
    rateLimitSeconds,
    scrollBodyToTop,
    socketedRows,
    statRows,
  ]);

  // Keyboard shortcuts: Escape closes panel & restores PoE2 focus; Enter triggers live search
  // (skipping buttons, select dropdowns, IME composition, and key repeats).
  useEffect(() => {
    if (!payload) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        void bridge.closeGearPanel(true);
        return;
      }
      if (
        e.key === "Enter" &&
        !e.isComposing &&
        !e.repeat &&
        !(e.target instanceof HTMLButtonElement) &&
        !(e.target instanceof HTMLSelectElement)
      ) {
        e.preventDefault();
        void handleSearch();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [bridge, handleSearch, payload]);

  const recalcAll = (nextPct: number, nextMode: ToleranceMode) => {
    const recalcList = (rows: EditableFilterRow[]) =>
      rows.map((row) => {
        if (row.manual || row.value === undefined) return row;
        const bounds = computeBounds(row.value, row.isFloat, nextPct, nextMode);
        return { ...row, min: bounds.min, max: bounds.max };
      });
    setTolerancePct(nextPct);
    setToleranceMode(nextMode);
    setStatRows(recalcList);
    setNativeRows(recalcList);
    setSocketedRows(recalcList);
  };

  const updateRow = (
    setter: React.Dispatch<React.SetStateAction<EditableFilterRow[]>>,
    id: string,
    patch: Partial<EditableFilterRow>
  ) => {
    setter((prev) => prev.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  };

  // Quick-select helpers affect native modifiers only, leaving Socketed Mods untouched.
  const applyNativePreset = (preset: "smart" | "all" | "none") => {
    setNativeRows((prev) =>
      prev.map((row) => ({
        ...row,
        checked:
          preset === "all"
            ? true
            : preset === "none"
              ? false
              : row.smartDefault,
      }))
    );
  };

  const handleOpenTradeWeb = () => {
    if (!summary?.searchUrl) return;
    bridge.openTradeWebURL(summary.searchUrl).catch((err: unknown) => {
      setSearchError(err instanceof Error ? err.message : "Failed to open Trade Web");
    });
  };

  const handleOpenTradeBrowser = () => {
    bridge.openTradeBrowser().catch((err: unknown) => {
      setSearchError(err instanceof Error ? err.message : "Failed to open Trade Browser");
    });
  };

  if (!payload) {
    return null;
  }

  const rarityColor =
    payload.rarity === "Magic" ? "text-sky-300" : "text-amber-300";

  const selectedCount =
    statRows.filter((r) => r.checked).length +
    nativeRows.filter((r) => r.checked).length +
    socketedRows.filter((r) => r.checked).length +
    (matchBaseType ? 1 : 0) +
    (filterItemLevel ? 1 : 0) +
    (filterSockets ? 1 : 0);

  const isSessionError =
    searchError !== null && /trade session required/i.test(searchError);

  return (
    <section
      aria-label="Gear Check Panel"
      className="flex h-full w-full flex-col overflow-hidden rounded-lg border border-amber-500/50 bg-zinc-950/95 text-zinc-100 shadow-2xl select-text"
    >
      {/* Header: item identity & close control */}
      <header className="flex items-start justify-between gap-3 border-b border-zinc-800 bg-zinc-900/80 px-4 py-3">
        <div className="min-w-0">
          <div className={`truncate text-sm font-semibold ${rarityColor}`}>
            {payload.title}
          </div>
          <div className="mt-0.5 flex flex-wrap items-center gap-1.5 text-xs text-zinc-400">
            {payload.baseType && payload.baseType !== payload.title && (
              <span className="truncate">{payload.baseType}</span>
            )}
            {payload.gearGroup && (
              <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-300">
                {payload.gearGroup}
              </span>
            )}
            {payload.league && (
              <span className="rounded bg-zinc-800/80 px-1.5 py-0.5 text-[10px] text-zinc-400">
                {payload.league}
              </span>
            )}
            {payload.corrupted && (
              <span className="rounded bg-red-950/80 px-1.5 py-0.5 text-[10px] font-medium text-red-300">
                Corrupted
              </span>
            )}
          </div>
        </div>
        <button
          type="button"
          aria-label="Close Gear Check"
          onClick={() => void bridge.closeGearPanel(true)}
          className="shrink-0 rounded border border-zinc-700 bg-zinc-900 px-2 py-1 text-xs text-zinc-300 hover:border-zinc-500 hover:text-white"
        >
          Esc
        </button>
      </header>

      {/* Meta filters & Mod Roll Tolerance toolbar */}
      <div className="flex flex-col gap-2 border-b border-zinc-800/80 bg-zinc-900/40 px-4 py-2.5 text-xs">
        <div className="flex flex-wrap items-center gap-3">
          {payload.baseType && (
            <label className="inline-flex items-center gap-1.5 text-zinc-300">
              <input
                type="checkbox"
                checked={matchBaseType}
                onChange={(e) => setMatchBaseType(e.target.checked)}
                className="accent-amber-500"
              />
              <span>Base Type</span>
            </label>
          )}
          {payload.itemLevel > 0 && (
            <label className="inline-flex items-center gap-1.5 text-zinc-300">
              <input
                type="checkbox"
                checked={filterItemLevel}
                onChange={(e) => setFilterItemLevel(e.target.checked)}
                className="accent-amber-500"
              />
              <span>iLvl {payload.itemLevel}</span>
            </label>
          )}
          {payload.sockets > 0 && (
            <label className="inline-flex items-center gap-1.5 text-zinc-300">
              <input
                type="checkbox"
                checked={filterSockets}
                onChange={(e) => setFilterSockets(e.target.checked)}
                className="accent-amber-500"
              />
              <span>Sockets: {payload.sockets}</span>
            </label>
          )}
          <label className="inline-flex items-center gap-1.5 text-zinc-300">
            <span>Corrupted:</span>
            <select
              aria-label="Corrupted filter"
              value={corruptedFilter}
              onChange={(e) => setCorruptedFilter(e.target.value as CorruptedMode)}
              className="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 text-xs text-zinc-100"
            >
              <option value="no">No</option>
              <option value="yes">Yes</option>
              <option value="any">Any</option>
            </select>
          </label>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5">
            <label htmlFor="mod-tolerance-pct" className="text-zinc-400">
              Roll Tolerance
            </label>
            <input
              id="mod-tolerance-pct"
              aria-label="Mod Roll Tolerance percent"
              type="number"
              min={0}
              max={50}
              step={1}
              value={tolerancePct}
              onChange={(e) => {
                const parsed = Number(e.target.value);
                if (Number.isFinite(parsed)) {
                  recalcAll(Math.max(0, Math.min(50, parsed)), toleranceMode);
                }
              }}
              className="w-14 rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 text-right font-mono text-xs text-zinc-100"
            />
            <span className="text-zinc-400">%</span>
          </div>

          <div className="inline-flex rounded border border-zinc-700 bg-zinc-900 p-0.5 text-[11px]">
            <button
              type="button"
              onClick={() => recalcAll(tolerancePct, "min")}
              className={`rounded px-2 py-0.5 ${
                toleranceMode === "min"
                  ? "bg-amber-500/20 font-medium text-amber-200"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              Min only
            </button>
            <button
              type="button"
              onClick={() => recalcAll(tolerancePct, "symmetric")}
              className={`rounded px-2 py-0.5 ${
                toleranceMode === "symmetric"
                  ? "bg-amber-500/20 font-medium text-amber-200"
                  : "text-zinc-400 hover:text-zinc-200"
              }`}
            >
              ±Range
            </button>
          </div>
        </div>
      </div>

      {/* Scrollable body: Listing Summary (when searched), Normalized Gear Stats, Native Modifiers, and Socketed Mods */}
      <div ref={bodyRef} className="flex-1 space-y-3 overflow-y-auto px-4 py-3 text-xs">
        {rateLimitSeconds > 0 && (
          <div
            role="alert"
            className="flex items-center justify-between gap-2 rounded border border-amber-500/50 bg-amber-950/50 px-3 py-2 text-xs text-amber-200"
          >
            <span>Rate limited: retry in {rateLimitSeconds}s</span>
            <span className="text-[11px] text-amber-300/80">
              Search paused to protect your Trade Session
            </span>
          </div>
        )}

        {searchError && (
          <div
            role="alert"
            className={
              isSessionError
                ? "flex items-center justify-between gap-2 rounded border border-amber-500/50 bg-amber-950/50 px-3 py-2 text-xs text-amber-100"
                : "flex items-center justify-between gap-2 rounded border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200"
            }
          >
            <span className="min-w-0 flex-1">
              {isSessionError
                ? "Trade Session expired or Cloudflare check required — sign in via Trade Browser."
                : searchError}
            </span>
            {isSessionError && (
              <button
                type="button"
                onClick={handleOpenTradeBrowser}
                className="shrink-0 rounded bg-amber-500/25 px-2.5 py-1 text-[11px] font-medium text-amber-100 hover:bg-amber-500/35"
              >
                Open Trade Browser
              </button>
            )}
          </div>
        )}

        {summary && (
          <section
            aria-label="Listing Summary"
            className="rounded-lg border border-emerald-500/30 bg-zinc-900/85 p-3"
          >
            <div className="flex items-start justify-between gap-2">
              <div>
                <div className="flex items-baseline gap-2">
                  <span className="text-base font-bold text-emerald-300">
                    {summary.medianPrice || "No priced matches"}
                  </span>
                  {summary.medianSecondary && (
                    <span className="text-[11px] text-zinc-400">
                      ≈ {summary.medianSecondary}
                    </span>
                  )}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-[11px] text-zinc-400">
                  {summary.percentileBand && (
                    <span>25th–75th: {summary.percentileBand}</span>
                  )}
                  <span>{summary.totalMatches} matches</span>
                  {summary.instantBuyoutOnly && (
                    <span className="rounded bg-emerald-950/80 px-1.5 py-0.5 text-[10px] text-emerald-300">
                      Instant Buyout
                    </span>
                  )}
                  {summary.cached && (
                    <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-300">
                      Cached
                    </span>
                  )}
                  {summary.trimmedOutliers > 0 && (
                    <span className="text-zinc-500">
                      ({summary.trimmedOutliers} outlier
                      {summary.trimmedOutliers === 1 ? "" : "s"} trimmed)
                    </span>
                  )}
                </div>
              </div>

              {summary.searchUrl && (
                <button
                  type="button"
                  onClick={handleOpenTradeWeb}
                  className="shrink-0 rounded border border-amber-500/40 bg-amber-500/15 px-2.5 py-1 text-[11px] font-medium text-amber-200 hover:bg-amber-500/25"
                >
                  Open on Trade Web
                </button>
              )}
            </div>

            {(summary.unconvertedCount ?? 0) > 0 && (
              <p role="note" className="mt-2 text-[11px] text-amber-300/90">
                Skipped {summary.unconvertedCount} listing
                {summary.unconvertedCount === 1 ? "" : "s"} in unconverted
                currencies — refresh Price Catalog to include Divine/Chaos rates.
              </p>
            )}

            {summary.listings.length > 0 && (
              <div className="mt-2.5 border-t border-zinc-800/80 pt-1.5">
                <table
                  aria-label="Listing Summary table"
                  className="w-full border-collapse text-[11px]"
                >
                  <thead>
                    <tr className="border-b border-zinc-800/80 text-[10px] font-medium uppercase tracking-wide text-zinc-500">
                      <th scope="col" className="pb-1 pr-2 text-left">
                        Price
                      </th>
                      <th scope="col" className="px-2 pb-1 text-right">
                        iLvl
                      </th>
                      <th scope="col" className="pb-1 pl-2 text-right">
                        Age
                      </th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-zinc-800/80">
                    {summary.listings.map((item, idx) => (
                      <tr key={`${item.account ?? "seller"}-${idx}`}>
                        <td className="py-1 pr-2">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <span className="font-mono font-medium text-zinc-100">
                              {item.pricePrimary}
                            </span>
                            {item.originalPrice && (
                              <span className="text-zinc-500">
                                ({item.originalPrice})
                              </span>
                            )}
                            {item.instantBuyout && (
                              <span className="rounded bg-emerald-950/70 px-1 py-0.2 text-[9px] text-emerald-300">
                                Buyout
                              </span>
                            )}
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-2 py-1 text-right font-mono text-zinc-300">
                          {item.itemLevel && item.itemLevel > 0
                            ? item.itemLevel
                            : "—"}
                        </td>
                        <td className="whitespace-nowrap py-1 pl-2 text-right text-zinc-400">
                          {item.age}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}

            {summary.skippedMods && summary.skippedMods.length > 0 && (
              <p className="mt-2 text-[10px] text-amber-300/80">
                Skipped unresolved mod{summary.skippedMods.length === 1 ? "" : "s"}:{" "}
                {summary.skippedMods.join(", ")}
              </p>
            )}

            {summary.secondaryEstimate && (
              <div className="mt-2 border-t border-zinc-800 pt-1.5 text-[11px] text-zinc-400">
                Secondary ({summary.secondaryEstimate.source}):{" "}
                <span className="font-medium text-zinc-200">
                  {summary.secondaryEstimate.priceText}
                </span>
              </div>
            )}
          </section>
        )}

        {statRows.length > 0 && (
          <div>
            <div className="mb-1.5 flex items-center justify-between text-[11px] font-medium uppercase tracking-wide text-zinc-400">
              <span>Normalized Gear Stats</span>
              <span className="font-normal normal-case text-zinc-500">
                @ {payload.corrupted ? payload.quality : Math.max(20, payload.quality)}% Quality (excl. runes)
              </span>
            </div>
            <div className="space-y-1.5">
              {statRows.map((row) => (
                <FilterRow
                  key={row.id}
                  row={row}
                  onToggle={(checked) => updateRow(setStatRows, row.id, { checked })}
                  onMinChange={(min) => updateRow(setStatRows, row.id, { min, manual: true })}
                  onMaxChange={(max) => updateRow(setStatRows, row.id, { max, manual: true })}
                />
              ))}
            </div>
          </div>
        )}

        <div>
          <div className="mb-1.5 flex items-center justify-between gap-2">
            <span className="text-[11px] font-medium uppercase tracking-wide text-zinc-400">
              Modifiers ({nativeRows.length})
            </span>
            {nativeRows.length > 0 && (
              <div
                role="group"
                aria-label="Modifier selection shortcuts"
                className="inline-flex rounded border border-zinc-800 bg-zinc-900 p-0.5 text-[10px]"
              >
                <button
                  type="button"
                  onClick={() => applyNativePreset("smart")}
                  className="rounded px-1.5 py-0.5 text-amber-200 hover:bg-amber-500/20"
                >
                  Smart
                </button>
                <button
                  type="button"
                  onClick={() => applyNativePreset("all")}
                  className="rounded px-1.5 py-0.5 text-zinc-300 hover:bg-zinc-800 hover:text-zinc-100"
                >
                  All
                </button>
                <button
                  type="button"
                  onClick={() => applyNativePreset("none")}
                  className="rounded px-1.5 py-0.5 text-zinc-400 hover:bg-zinc-800 hover:text-zinc-100"
                >
                  None
                </button>
              </div>
            )}
          </div>
          {nativeRows.length === 0 ? (
            <p className="text-xs text-zinc-500">No native modifiers parsed.</p>
          ) : (
            <div className="space-y-1.5">
              {nativeRows.map((row) => (
                <FilterRow
                  key={row.id}
                  row={row}
                  onToggle={(checked) => updateRow(setNativeRows, row.id, { checked })}
                  onMinChange={(min) => updateRow(setNativeRows, row.id, { min, manual: true })}
                  onMaxChange={(max) => updateRow(setNativeRows, row.id, { max, manual: true })}
                />
              ))}
            </div>
          )}
        </div>

        {socketedRows.length > 0 && (
          <div className="border-t border-zinc-800/80 pt-2.5">
            <div className="mb-1.5 flex items-center justify-between text-[11px] font-medium uppercase tracking-wide text-cyan-300/80">
              <span>Socketed Mods ({socketedRows.length})</span>
              <span className="font-normal normal-case text-zinc-500">
                Excluded by default
              </span>
            </div>
            <div className="space-y-1.5">
              {socketedRows.map((row) => (
                <FilterRow
                  key={row.id}
                  row={row}
                  onToggle={(checked) => updateRow(setSocketedRows, row.id, { checked })}
                  onMinChange={(min) => updateRow(setSocketedRows, row.id, { min, manual: true })}
                  onMaxChange={(max) => updateRow(setSocketedRows, row.id, { max, manual: true })}
                />
              ))}
            </div>
          </div>
        )}
      </div>

      {/* Footer: explicit Search Market trigger (click or Enter, disabled during 429 cooldown) */}
      <footer className="flex items-center justify-between gap-2 border-t border-zinc-800 bg-zinc-900/80 px-4 py-2.5 text-xs">
        <span className="text-[11px] text-zinc-400">
          {rateLimitSeconds > 0
            ? "Cooldown active · Search disabled"
            : `${selectedCount} filter${selectedCount === 1 ? "" : "s"} selected · Press Enter to search`}
        </span>
        <button
          type="button"
          disabled={searching || rateLimitSeconds > 0}
          onClick={() => void handleSearch()}
          className="rounded border border-amber-500/60 bg-amber-500/20 px-3 py-1 text-xs font-medium text-amber-100 hover:bg-amber-500/30 disabled:cursor-not-allowed disabled:opacity-60"
        >
          {searching
            ? "Searching..."
            : rateLimitSeconds > 0
              ? `Retry in ${rateLimitSeconds}s`
              : "Search Market"}
        </button>
      </footer>
    </section>
  );
}

interface FilterRowProps {
  row: EditableFilterRow;
  onToggle: (checked: boolean) => void;
  onMinChange: (min: string) => void;
  onMaxChange: (max: string) => void;
}

function FilterRow({ row, onToggle, onMinChange, onMaxChange }: FilterRowProps) {
  const badge = affixBadge(row);
  const tierStyle = getRowTierStyle(row);
  return (
    <div
      data-tier-highlight={tierStyle.highlight}
      className={`flex items-center justify-between gap-2 rounded border px-2 py-1.5 ${tierStyle.rowClass}`}
    >
      <label className="flex min-w-0 flex-1 items-center gap-2">
        <input
          type="checkbox"
          checked={row.checked}
          onChange={(e) => onToggle(e.target.checked)}
          className="shrink-0 accent-amber-500"
        />
        <span className="min-w-0 flex-1 truncate text-zinc-200" title={row.label}>
          {row.label}
        </span>
      </label>

      <div className="flex shrink-0 items-center gap-1">
        {badge && (
          <span
            className={`rounded px-1.5 py-0.5 font-mono text-[10px] ${tierStyle.badgeClass}`}
          >
            {badge}
          </span>
        )}
        {row.isHybrid && (
          <span className="rounded bg-indigo-950/80 px-1 py-0.5 text-[10px] text-indigo-300">
            Hybrid
          </span>
        )}
        {row.value !== undefined && (
          <>
            <input
              type="text"
              inputMode="decimal"
              aria-label={`Min for ${row.label}`}
              placeholder="min"
              value={row.min}
              onChange={(e) => onMinChange(e.target.value)}
              className="w-12 rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-right font-mono text-[11px] text-zinc-100"
            />
            <input
              type="text"
              inputMode="decimal"
              aria-label={`Max for ${row.label}`}
              placeholder="max"
              value={row.max}
              onChange={(e) => onMaxChange(e.target.value)}
              className="w-12 rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-right font-mono text-[11px] text-zinc-100"
            />
          </>
        )}
      </div>
    </div>
  );
}
