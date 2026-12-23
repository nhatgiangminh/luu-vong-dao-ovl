import { useEffect, useState } from "react";
import type {
  GearCheckPayload,
  GearModFilter,
  OverlayBridge,
} from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
}

interface EditableFilterRow {
  id: string;
  label: string;
  kind?: GearModFilter["kind"];
  affix?: GearModFilter["affix"];
  tier?: number;
  isHybrid?: boolean;
  value?: number;
  isFloat?: boolean;
  checked: boolean;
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
    label: m.text,
    kind: m.kind,
    affix: m.affix,
    tier: m.tier,
    isHybrid: m.isHybrid,
    value: m.value,
    isFloat: m.isFloat,
    checked: m.checked,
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

function affixBadge(row: EditableFilterRow): string | null {
  if (row.kind === "implicit") return "Implicit";
  if (row.kind === "enchant") return "Enchant";
  if (row.kind === "fractured") return row.tier ? `Frac T${row.tier}` : "Fractured";
  if (row.kind === "socketed") return "Rune";
  if (row.affix === "Prefix") return row.tier ? `P${row.tier}` : "P";
  if (row.affix === "Suffix") return row.tier ? `S${row.tier}` : "S";
  if (row.tier) return `T${row.tier}`;
  return null;
}

export function GearCheckPanel({ bridge }: Props) {
  const [payload, setPayload] = useState<GearCheckPayload | null>(null);
  const [tolerancePct, setTolerancePct] = useState(10);
  const [toleranceMode, setToleranceMode] = useState<ToleranceMode>("min");
  const [filterItemLevel, setFilterItemLevel] = useState(false);
  const [filterSockets, setFilterSockets] = useState(false);
  const [corruptedFilter, setCorruptedFilter] = useState<CorruptedMode>("no");
  const [statRows, setStatRows] = useState<EditableFilterRow[]>([]);
  const [nativeRows, setNativeRows] = useState<EditableFilterRow[]>([]);
  const [socketedRows, setSocketedRows] = useState<EditableFilterRow[]>([]);

  useEffect(() => {
    const offUpdate = bridge.onGearUpdate((next) => {
      setPayload(next);
      setTolerancePct(next.tolerancePercent);
      setToleranceMode(next.toleranceMode);
      setFilterItemLevel(false);
      setFilterSockets(false);
      setCorruptedFilter(next.defaultCorruptedFilter);
      setStatRows(buildNormalizedStatRows(next, next.tolerancePercent, next.toleranceMode));
      setNativeRows(toModRows(next.nativeMods));
      setSocketedRows(toModRows(next.socketedMods));
    });
    const offHide = bridge.onGearHide(() => setPayload(null));
    return () => {
      offUpdate();
      offHide();
    };
  }, [bridge]);

  // Close panel and return focus to Path of Exile 2 on Escape.
  useEffect(() => {
    if (!payload) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        void bridge.closeGearPanel(true);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [bridge, payload]);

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

  if (!payload) {
    return null;
  }

  const rarityColor =
    payload.rarity === "Magic" ? "text-sky-300" : "text-amber-300";

  const selectedCount =
    statRows.filter((r) => r.checked).length +
    nativeRows.filter((r) => r.checked).length +
    socketedRows.filter((r) => r.checked).length +
    (filterItemLevel ? 1 : 0) +
    (filterSockets ? 1 : 0);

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

      {/* Scrollable body: Normalized Gear Stats, Native Modifiers, and Socketed Mods */}
      <div className="flex-1 space-y-3 overflow-y-auto px-4 py-3 text-xs">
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
          <div className="mb-1.5 text-[11px] font-medium uppercase tracking-wide text-zinc-400">
            Modifiers ({nativeRows.length})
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

      {/* Footer: explicit Search trigger (wired to Trade2 API in Ticket #7) */}
      <footer className="flex items-center justify-between gap-2 border-t border-zinc-800 bg-zinc-900/80 px-4 py-2.5 text-xs">
        <span className="text-[11px] text-zinc-400">
          {selectedCount} filter{selectedCount === 1 ? "" : "s"} selected · No auto-search on open
        </span>
        <button
          type="button"
          disabled
          title="Live Trade2 search connects in Ticket #7"
          className="rounded border border-amber-500/40 bg-amber-500/15 px-3 py-1 text-xs font-medium text-amber-200/70 disabled:cursor-not-allowed"
        >
          Search Market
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
  return (
    <div className="flex items-center justify-between gap-2 rounded border border-zinc-800/90 bg-zinc-900/60 px-2 py-1.5">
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
          <span className="rounded bg-zinc-800 px-1.5 py-0.5 font-mono text-[10px] text-amber-300">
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
