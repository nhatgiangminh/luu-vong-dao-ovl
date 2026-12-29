import { useEffect, useMemo, useRef, useState } from "react";
import { enStrings, type UIStrings } from "../i18n/en";
import type {
  ClassifiedItem,
  DiscoveredFilter,
  LootFilterConfig,
  LootFilterCustomRule,
  LootFilterEconomyTier,
  LootFilterRGBA,
  LootFilterState,
  LootFilterTheme,
  NeverSinkPreset,
  OverlayBridge,
} from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
  strings?: UIStrings;
}

type ActiveTab = "tiers" | "sources" | "overrides" | "customRules";

const DEFAULT_PAGE_SIZE = 200;

const DEFAULT_CATEGORY_GROUPS = [
  "Currency",
  "Fragments & Breach",
  "Essences",
  "Runes",
  "Soul Cores",
  "Ritual",
  "Delirium",
  "Expedition",
  "Idols",
  "Abyss",
  "Lineage Gems",
  "Verisium & Forgemarks",
  "Tablets (Normal)",
  "Uniques",
] as const;

const POE2_COLORS = [
  "Red",
  "Green",
  "Blue",
  "Brown",
  "White",
  "Yellow",
  "Cyan",
  "Grey",
  "Orange",
  "Pink",
  "Purple",
] as const;

const POE2_SHAPES = [
  "Circle",
  "Diamond",
  "Hexagon",
  "Square",
  "Star",
  "Triangle",
  "Cross",
  "Moon",
  "Raindrop",
  "Kite",
  "Pentagon",
  "UpsideDownHouse",
] as const;

const PREVIEW_SAMPLES: Record<string, string> = {
  tier_s: "DIVINE ORB",
  tier_a: "GREATER JEWELLER'S ORB",
  tier_b: "CHAOS ORB",
  tier_c: "EXALTED ORB",
  tier_d: "ORB OF ALCHEMY",
  tier_e: "ORB OF TRANSMUTATION",
};

// Maps canonical PoE2 PlayEffect color tokens to crisp preview beam indicator colors.
const BEAM_PREVIEW_HEX: Record<string, string> = {
  Red: "#ef4444",
  Green: "#4ade80",
  Blue: "#60a5fa",
  Brown: "#b45309",
  White: "#f8fafc",
  Yellow: "#facc15",
  Cyan: "#22d3ee",
  Grey: "#94a3b8",
  Orange: "#fb923c",
  Pink: "#f472b6",
  Purple: "#c084fc",
};

// Mirrors Go's lootfilter.beamTextColors so below-threshold preview text matches exported .filter RGBs.
const BEAM_TEXT_RGB: Record<string, LootFilterRGBA> = {
  Red: { r: 232, g: 76, b: 76, a: 255 },
  Green: { r: 82, g: 218, b: 118, a: 255 },
  Blue: { r: 104, g: 178, b: 255, a: 255 },
  Brown: { r: 214, g: 158, b: 98, a: 255 },
  White: { r: 242, g: 242, b: 242, a: 255 },
  Yellow: { r: 242, g: 198, b: 72, a: 255 },
  Cyan: { r: 84, g: 224, b: 216, a: 255 },
  Grey: { r: 176, g: 184, b: 196, a: 255 },
  Orange: { r: 245, g: 152, b: 66, a: 255 },
  Pink: { r: 244, g: 114, b: 182, a: 255 },
  Purple: { r: 196, g: 132, b: 252, a: 255 },
};

const STARTING_TIER_STOPS = [
  { id: "tier_e", short: "E", label: "E-Tier" },
  { id: "tier_d", short: "D", label: "D-Tier" },
  { id: "tier_c", short: "C", label: "C-Tier" },
  { id: "tier_b", short: "B", label: "B-Tier" },
  { id: "tier_a", short: "A", label: "A-Tier" },
  { id: "tier_s", short: "S", label: "S-Tier" },
] as const;

const LEGACY_TIER_ID_ALIASES: Record<string, string> = {
  tier_divine: "tier_s",
  tier_high: "tier_a",
  tier_valuable: "tier_b",
  tier_standard: "tier_c",
  tier_low: "tier_e",
};

const STOCK_PLATE_BG = "rgba(8, 8, 10, 0.86)";
const STOCK_PLATE_BORDER = "1.5px solid rgba(255, 255, 255, 0.08)";
const STOCK_ITEM_TEXT = "rgb(216, 200, 162)";

function normalizeLabelStartTier(raw?: string): string {
  const rawKey = (raw ?? "").trim().toLowerCase();
  const key = LEGACY_TIER_ID_ALIASES[rawKey] ?? rawKey;
  const match = STARTING_TIER_STOPS.find((s) => s.id === key);
  return match ? match.id : "tier_s";
}

function tierRank(tierId?: string): number {
  const rawKey = (tierId ?? "").trim().toLowerCase();
  const key = LEGACY_TIER_ID_ALIASES[rawKey] ?? rawKey;
  const idx = STARTING_TIER_STOPS.findIndex((s) => s.id === key);
  // Unknown custom tier IDs stay fully styled (rank 5), mirroring Go's TierRank.
  return idx >= 0 ? idx : 5;
}

function resolvePreviewPlateStyle(
  boxStyled: boolean,
  colors: {
    bgColor: LootFilterRGBA;
    textColor: LootFilterRGBA;
    borderColor: LootFilterRGBA;
  },
  activeBeamColor?: string
) {
  if (boxStyled) {
    return {
      backgroundColor: rgbaToCSS(colors.bgColor),
      color: rgbaToCSS(colors.textColor),
      border: `1.5px solid ${rgbaToCSS(colors.borderColor)}`,
    };
  }
  const beamText = activeBeamColor ? BEAM_TEXT_RGB[activeBeamColor] : undefined;
  return {
    backgroundColor: STOCK_PLATE_BG,
    color: beamText ? rgbaToCSS(beamText) : STOCK_ITEM_TEXT,
    border: STOCK_PLATE_BORDER,
  };
}

function clampNumber(val: number, lo: number, hi: number, integer: boolean): number {
  if (!Number.isFinite(val)) return lo;
  const clamped = Math.max(lo, Math.min(hi, val));
  return integer ? Math.round(clamped) : clamped;
}

function rgbaToCSS(c: LootFilterRGBA): string {
  const a = Math.max(0, Math.min(255, c.a)) / 255;
  return `rgba(${clampNumber(c.r, 0, 255, true)}, ${clampNumber(c.g, 0, 255, true)}, ${clampNumber(c.b, 0, 255, true)}, ${a.toFixed(3)})`;
}

function rgbToHex(c: LootFilterRGBA): string {
  const toHex = (n: number) =>
    clampNumber(n, 0, 255, true).toString(16).padStart(2, "0");
  return `#${toHex(c.r)}${toHex(c.g)}${toHex(c.b)}`;
}

function hexToRGBA(hex: string, alpha: number): LootFilterRGBA {
  const clean = hex.replace(/^#/, "");
  if (!/^[0-9a-fA-F]{6}$/.test(clean)) {
    return { r: 255, g: 255, b: 255, a: clampNumber(alpha, 0, 255, true) };
  }
  return {
    r: parseInt(clean.slice(0, 2), 16),
    g: parseInt(clean.slice(2, 4), 16),
    b: parseInt(clean.slice(4, 6), 16),
    a: clampNumber(alpha, 0, 255, true),
  };
}

function cloneConfig(cfg: LootFilterConfig): LootFilterConfig {
  return {
    ...cfg,
    baseSource: { ...cfg.baseSource },
    tiers: cfg.tiers.map((t) => ({
      ...t,
      textColor: { ...t.textColor },
      borderColor: { ...t.borderColor },
      bgColor: { ...t.bgColor },
      minimapIcon: { ...t.minimapIcon },
      alertSound: { ...t.alertSound },
    })),
    overrides: { ...(cfg.overrides ?? {}) },
    disabledCategories: [...(cfg.disabledCategories ?? [])],
    customRules: (cfg.customRules ?? []).map((r) => ({ ...r })),
  };
}

function formatExalted(ex: number): string {
  if (!Number.isFinite(ex)) return "0 ex";
  if (ex >= 100) return `${Math.round(ex)} ex`;
  if (ex >= 10) return `${Number(ex.toFixed(1))} ex`;
  return `${Number(ex.toFixed(2))} ex`;
}

function resolveDetectedPath(
  candidate: string | undefined,
  discovered: DiscoveredFilter[]
): string {
  if (candidate && discovered.some((f) => f.path === candidate)) {
    return candidate;
  }
  return discovered[0]?.path ?? "";
}

export function LootFilterWindow({ bridge, strings = enStrings }: Props) {
  const lf = strings.lootFilter;
  const [state, setState] = useState<LootFilterState | null>(null);
  const [draft, setDraft] = useState<LootFilterConfig | null>(null);
  const draftRef = useRef<LootFilterConfig | null>(null);
  draftRef.current = draft;
  const [dirty, setDirty] = useState(false);
  const dirtyRef = useRef(false);
  dirtyRef.current = dirty;
  // Monotonic edit sequence prevents async Save/Sync responses from overwriting newer in-flight edits.
  const editSeqRef = useRef(0);

  // Keep custom local path separate from auto-detected dropdown selection so switching modes
  // never submits a stale custom path while displaying a discovered filter in the <select>.
  const [customPathInput, setCustomPathInput] = useState("");

  const [activeTab, setActiveTab] = useState<ActiveTab>("tiers");
  const [saving, setSaving] = useState(false);
  const [syncing, setSyncing] = useState(false);
  const [downloadingPreset, setDownloadingPreset] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [itemQuery, setItemQuery] = useState("");
  const [categoryFilter, setCategoryFilter] = useState("");
  const [pinnedOnly, setPinnedOnly] = useState(false);

  const hydrateDraft = (next: LootFilterState) => {
    setDraft(cloneConfig(next.config));
    if (next.config.baseSource.mode === "custom") {
      setCustomPathInput(next.config.baseSource.path ?? "");
    }
  };

  // Load initial Dynamic Loot Filter state once on mount and subscribe to single-window updates.
  useEffect(() => {
    let active = true;
    if (bridge.getLootFilterState) {
      bridge
        .getLootFilterState()
        .then((next) => {
          if (!active) return;
          setState(next);
          if (!dirtyRef.current) {
            hydrateDraft(next);
          }
        })
        .catch((err: unknown) => {
          if (active) {
            setError(err instanceof Error ? err.message : lf.errors.loadFailed);
          }
        });
    }

    const off = bridge.onLootFilterUpdate?.((next) => {
      if (!active) return;
      setState(next);
      // Preserve unsaved local edits when background catalog syncs emit updated status/items.
      if (!dirtyRef.current) {
        hydrateDraft(next);
      }
    });

    return () => {
      active = false;
      off?.();
    };
  }, [bridge, lf.errors.loadFailed]);

  const updateDraft = (updater: (prev: LootFilterConfig) => LootFilterConfig) => {
    editSeqRef.current += 1;
    setDraft((prev) => (prev ? updater(prev) : prev));
    setDirty(true);
    setError(null);
    setNotice(null);
  };

  const patchTier = (
    tierId: string,
    updater: (tier: LootFilterEconomyTier) => LootFilterEconomyTier
  ) => {
    updateDraft((prev) => ({
      ...prev,
      tiers: prev.tiers.map((t) => (t.id === tierId ? updater(t) : t)),
    }));
  };

  const handleSave = async (): Promise<LootFilterState | null> => {
    if (!draft || !bridge.saveLootFilterConfig || saving || syncing) return null;
    const startSeq = editSeqRef.current;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const updated = await bridge.saveLootFilterConfig(draft);
      setState(updated);
      if (editSeqRef.current === startSeq) {
        hydrateDraft(updated);
        setDirty(false);
      }
      setNotice(strings.actions.savedBanner);
      return updated;
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : lf.errors.saveFailed);
      return null;
    } finally {
      setSaving(false);
    }
  };

  const handleSyncAndExport = async () => {
    if (!draft || !bridge.syncLootFilter || syncing || saving) return;
    const startSeq = editSeqRef.current;
    setSyncing(true);
    setError(null);
    setNotice(null);
    try {
      // Persist any pending local edits before compiling so the exported .filter matches UI state.
      if (dirty && bridge.saveLootFilterConfig) {
        const saved = await bridge.saveLootFilterConfig(draft);
        setState(saved);
        if (editSeqRef.current === startSeq) {
          hydrateDraft(saved);
          setDirty(false);
        }
      }
      const exported = await bridge.syncLootFilter();
      setState(exported);
      if (editSeqRef.current === startSeq) {
        hydrateDraft(exported);
        setDirty(false);
      }
      setNotice(lf.exportedNotice);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : lf.errors.syncFailed);
    } finally {
      setSyncing(false);
    }
  };

  const handleResetDefaults = async () => {
    if (!bridge.resetLootFilterDefaults || saving || syncing) return;
    const startSeq = editSeqRef.current;
    setSaving(true);
    setError(null);
    setNotice(null);
    try {
      const updated = await bridge.resetLootFilterDefaults();
      setState(updated);
      if (editSeqRef.current === startSeq) {
        // Sync reset tiers, canonical themeId, and default labelStartTier while preserving other unsaved fields (e.g. applyThemeToBase).
        const resetCfg = cloneConfig(updated.config);
        const nextDraft = draft
          ? {
              ...draft,
              themeId: resetCfg.themeId,
              labelStartTier: resetCfg.labelStartTier,
              tiers: resetCfg.tiers,
            }
          : resetCfg;
        setDraft(nextDraft);
        setDirty(JSON.stringify(nextDraft) !== JSON.stringify(updated.config));
      }
      setNotice(lf.tiers.resetNotice);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : lf.errors.resetFailed);
    } finally {
      setSaving(false);
    }
  };

  const handleDownloadNeverSink = async () => {
    if (!draft || !bridge.downloadNeverSinkPreset || downloadingPreset) return;
    const presetID = draft.baseSource.neversinkPreset || "2-SEMI-STRICT";
    setDownloadingPreset(true);
    setError(null);
    setNotice(null);
    try {
      const updated = await bridge.downloadNeverSinkPreset(presetID);
      setState(updated);
      setNotice(lf.sources.presetDownloadedNotice);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : lf.errors.downloadFailed);
    } finally {
      setDownloadingPreset(false);
    }
  };

  const handleRefreshDiscovered = async () => {
    if (!bridge.getLootFilterState) return;
    setError(null);
    try {
      const refreshed = await bridge.getLootFilterState();
      setState(refreshed);
      // If the user is in Detected mode and the saved/selected file is blank or missing,
      // apply the fallback via updateDraft so dirty becomes true and Save/Sync persists it.
      const current = draftRef.current;
      if (current && current.baseSource.mode === "detected") {
        const validPath = resolveDetectedPath(
          current.baseSource.path,
          refreshed.discovered
        );
        if (validPath !== (current.baseSource.path ?? "")) {
          updateDraft((prev) => ({
            ...prev,
            baseSource: { ...prev.baseSource, path: validPath },
          }));
        }
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : lf.errors.loadFailed);
    }
  };

  const handleCopyOutputPath = async () => {
    const outPath = state?.status.outputPath;
    if (!outPath) return;
    try {
      if (bridge.copyText) {
        await bridge.copyText(outPath);
      } else if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(outPath);
      }
      setNotice(lf.copiedNotice);
      setError(null);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : lf.errors.copyFailed);
    }
  };

  const handleResetUnsaved = () => {
    if (!state) return;
    editSeqRef.current += 1;
    hydrateDraft(state);
    setDirty(false);
    setError(null);
    setNotice(null);
  };

  const handlePinChange = (itemKey: string, nextTierId: string) => {
    updateDraft((prev) => {
      const nextOverrides = { ...prev.overrides };
      if (nextTierId === "") {
        delete nextOverrides[itemKey];
      } else {
        nextOverrides[itemKey] = nextTierId;
      }
      return { ...prev, overrides: nextOverrides };
    });
  };

  const handleAddCustomRule = () => {
    const id = `rule-${Date.now()}-${Math.random().toString(36).slice(2, 6)}`;
    const newRule: LootFilterCustomRule = {
      id,
      name: "New Custom Rule",
      enabled: true,
      rawBlock: 'Show\n    Class == "Waystones"\n    SetFontSize 40',
    };
    updateDraft((prev) => ({
      ...prev,
      customRules: [...prev.customRules, newRule],
    }));
  };

  const handleMoveCustomRule = (index: number, delta: -1 | 1) => {
    updateDraft((prev) => {
      const target = index + delta;
      if (target < 0 || target >= prev.customRules.length) return prev;
      const next = [...prev.customRules];
      const [moved] = next.splice(index, 1);
      next.splice(target, 0, moved);
      return { ...prev, customRules: next };
    });
  };

  const tierNameById = useMemo(() => {
    const map: Record<string, string> = {};
    for (const t of draft?.tiers ?? []) {
      map[t.id] = t.name;
    }
    return map;
  }, [draft?.tiers]);

  // Combine active-league items with synthetic rows for any global pinned Tier Overrides
  // not currently in the active catalog so past-league pins can always be viewed and unpinned.
  const combinedItems = useMemo<ClassifiedItem[]>(() => {
    const baseItems = state?.items ?? [];
    const overrides = draft?.overrides ?? {};
    const seenKeys = new Set(baseItems.map((i) => i.key));
    const orphaned: ClassifiedItem[] = [];

    for (const [key, pinnedTierId] of Object.entries(overrides)) {
      if (seenKeys.has(key)) continue;
      orphaned.push({
        key,
        name: key,
        category: "Not in active catalog",
        isUnique: false,
        exaltedValue: 0,
        autoTierId: "",
        effectiveTierId: pinnedTierId,
        pinned: true,
        pinnedTierId,
      });
    }
    orphaned.sort((a, b) => a.key.localeCompare(b.key));
    return [...baseItems, ...orphaned];
  }, [draft?.overrides, state?.items]);

  const categoryGroups = useMemo<string[]>(() => {
    if (state?.categoryGroups && state.categoryGroups.length > 0) {
      return state.categoryGroups;
    }
    return [...DEFAULT_CATEGORY_GROUPS];
  }, [state?.categoryGroups]);

  // Apply only visual & audio styling (and active themeId) from a Filter Theme onto the current draft,
  // strictly preserving price thresholds, Show/Hide visibility, applyThemeToBase, Tier Overrides, and Custom Rules.
  const handleApplyTheme = (theme: LootFilterTheme) => {
    const byId = new Map(theme.tiers.map((t) => [t.id, t]));
    updateDraft((prev) => ({
      ...prev,
      themeId: theme.id,
      tiers: prev.tiers.map((tier) => {
        const styled = byId.get(tier.id);
        if (!styled) return tier;
        return {
          ...tier,
          fontSize: styled.fontSize,
          textColor: { ...styled.textColor },
          borderColor: { ...styled.borderColor },
          bgColor: { ...styled.bgColor },
          beamColor: styled.beamColor,
          beamTemp: styled.beamTemp,
          minimapIcon: { ...styled.minimapIcon },
          alertSound: { ...styled.alertSound },
        };
      }),
    }));
    setNotice(`${lf.tiers.themeAppliedPrefix} ${theme.name}`);
  };

  const handleToggleCategoryGroup = (group: string, enabled: boolean) => {
    updateDraft((prev) => {
      const nextSet = new Set(prev.disabledCategories ?? []);
      if (enabled) {
        nextSet.delete(group);
      } else {
        nextSet.add(group);
      }
      return {
        ...prev,
        disabledCategories: categoryGroups.filter((g) => nextSet.has(g)),
      };
    });
  };

  const handleSetAllCategoryGroups = (enabled: boolean) => {
    updateDraft((prev) => ({
      ...prev,
      disabledCategories: enabled ? [] : [...categoryGroups],
    }));
  };

  const filteredItems = useMemo(() => {
    const overrides = draft?.overrides ?? {};
    const q = itemQuery.trim().toLowerCase();

    return combinedItems.filter((item) => {
      const isPinned = Boolean(overrides[item.key]);
      if (pinnedOnly && !isPinned) return false;
      if (categoryFilter !== "") {
        const itemGroup = item.categoryGroup || item.category;
        if (itemGroup !== categoryFilter) return false;
      }
      if (q === "") return true;
      return (
        item.name.toLowerCase().includes(q) ||
        (item.baseType?.toLowerCase().includes(q) ?? false) ||
        item.category.toLowerCase().includes(q) ||
        (item.categoryGroup?.toLowerCase().includes(q) ?? false)
      );
    });
  }, [categoryFilter, combinedItems, draft?.overrides, itemQuery, pinnedOnly]);

  const pinnedCount = Object.keys(draft?.overrides ?? {}).length;

  return (
    <main className="flex h-full w-full flex-col gap-3 overflow-y-auto bg-zinc-950 p-5 text-zinc-100 select-text">
      {/* Header & Top Sync Bar */}
      <header className="flex flex-wrap items-start justify-between gap-3 border-b border-zinc-800 pb-3">
        <div>
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-base font-semibold text-amber-300">
              {lf.title}
            </h1>
            {state && (
              <>
                <span className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-300">
                  {state.league}
                </span>
                <span className="rounded border border-zinc-800 bg-zinc-900/70 px-2 py-0.5 text-[11px] text-zinc-400">
                  {state.catalogCount} catalog items
                </span>
              </>
            )}
          </div>
          <p className="mt-0.5 text-xs text-zinc-400">{lf.subtitle}</p>
        </div>

        <button
          type="button"
          disabled={!draft || syncing || saving}
          onClick={() => void handleSyncAndExport()}
          className="rounded border border-amber-400/70 bg-amber-500/20 px-3.5 py-1.5 text-xs font-semibold text-amber-100 hover:bg-amber-500/30 disabled:cursor-wait disabled:opacity-60"
        >
          {syncing ? lf.syncing : lf.syncAndExport}
        </button>
      </header>

      {/* Alerts & Status */}
      {error && (
        <div
          role="alert"
          className="rounded border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200"
        >
          {error}
        </div>
      )}
      {!error && state?.status.lastError && (
        <div
          role="alert"
          className="rounded border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200"
        >
          {state.status.lastError}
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

      {draft && state && (
        <>
          {/* Global toggles & output path bar */}
          <section className="flex flex-col gap-2.5 rounded-lg border border-zinc-800 bg-zinc-900/70 p-3 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-4">
                <label className="inline-flex items-center gap-2 font-medium text-zinc-200">
                  <input
                    type="checkbox"
                    aria-label={lf.enableLabel}
                    checked={draft.enabled}
                    onChange={(e) =>
                      updateDraft((prev) => ({
                        ...prev,
                        enabled: e.target.checked,
                      }))
                    }
                    className="accent-amber-500"
                  />
                  <span>{lf.enableLabel}</span>
                </label>

                <label className="inline-flex items-center gap-2 text-zinc-300">
                  <input
                    type="checkbox"
                    aria-label={lf.autoSyncLabel}
                    checked={draft.autoSync}
                    onChange={(e) =>
                      updateDraft((prev) => ({
                        ...prev,
                        autoSync: e.target.checked,
                      }))
                    }
                    className="accent-amber-500"
                  />
                  <span>{lf.autoSyncLabel}</span>
                </label>
              </div>

              <div className="text-[11px] text-zinc-400">
                {state.status.lastExportedAt ? (
                  <span>
                    Last exported{" "}
                    <span className="font-mono text-zinc-200">
                      {state.status.lastExportedAt}
                    </span>
                    {state.status.lastBaseSource && (
                      <span> · {state.status.lastBaseSource}</span>
                    )}
                  </span>
                ) : (
                  <span>{lf.notExportedYet}</span>
                )}
              </div>
            </div>

            <div className="flex items-center gap-2 border-t border-zinc-800/80 pt-2">
              <span className="shrink-0 text-[11px] text-zinc-400">
                {lf.outputPathLabel}:
              </span>
              <code className="min-w-0 flex-1 truncate rounded bg-zinc-950 px-2 py-1 font-mono text-[11px] text-zinc-300">
                {state.status.outputPath}
              </code>
              <button
                type="button"
                onClick={() => void handleCopyOutputPath()}
                className="shrink-0 rounded border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-zinc-800"
              >
                {lf.copyPath}
              </button>
            </div>
          </section>

          {/* Navigation Tabs */}
          <nav
            role="tablist"
            aria-label="Loot Filter sections"
            className="flex flex-wrap gap-1 border-b border-zinc-800 pb-2 text-xs"
          >
            {(
              [
                ["tiers", lf.tabs.tiers],
                ["sources", lf.tabs.sources],
                [
                  "overrides",
                  `${lf.tabs.overrides}${pinnedCount > 0 ? ` (${pinnedCount})` : ""}`,
                ],
                [
                  "customRules",
                  `${lf.tabs.customRules}${draft.customRules.length > 0 ? ` (${draft.customRules.length})` : ""}`,
                ],
              ] as [ActiveTab, string][]
            ).map(([tabId, label]) => (
              <button
                key={tabId}
                type="button"
                role="tab"
                aria-selected={activeTab === tabId}
                onClick={() => setActiveTab(tabId)}
                className={
                  activeTab === tabId
                    ? "rounded border border-amber-500/50 bg-amber-500/15 px-3 py-1.5 font-medium text-amber-200"
                    : "rounded border border-transparent px-3 py-1.5 text-zinc-400 hover:bg-zinc-900 hover:text-zinc-200"
                }
              >
                {label}
              </button>
            ))}
          </nav>

          {activeTab === "tiers" && (
            <EconomyTiersTab
              tiers={draft.tiers}
              tierCounts={state.status.tierCounts}
              themes={state.themes ?? []}
              activeThemeId={draft.themeId || "obsidian_gold"}
              labelStartTier={normalizeLabelStartTier(draft.labelStartTier)}
              applyThemeToBase={Boolean(draft.applyThemeToBase)}
              categoryGroups={categoryGroups}
              disabledCategories={draft.disabledCategories ?? []}
              disabled={saving || syncing}
              strings={lf.tiers}
              onPatchTier={patchTier}
              onApplyTheme={handleApplyTheme}
              onChangeLabelStartTier={(nextTierId) => {
                if (nextTierId === normalizeLabelStartTier(draft.labelStartTier)) {
                  return;
                }
                updateDraft((prev) => ({
                  ...prev,
                  labelStartTier: nextTierId,
                }));
              }}
              onToggleApplyThemeToBase={(checked) =>
                updateDraft((prev) => ({
                  ...prev,
                  applyThemeToBase: checked,
                }))
              }
              onToggleCategoryGroup={handleToggleCategoryGroup}
              onSetAllCategoryGroups={handleSetAllCategoryGroups}
              onResetDefaults={() => void handleResetDefaults()}
            />
          )}

          {activeTab === "sources" && (
            <BaseSourcesTab
              baseSource={draft.baseSource}
              customPathInput={customPathInput}
              discovered={state.discovered}
              presets={state.neversinkPresets}
              downloadingPreset={downloadingPreset}
              strings={lf.sources}
              onSelectMode={(mode) => {
                if (mode === "detected") {
                  const nextPath = resolveDetectedPath(
                    draft.baseSource.mode === "detected"
                      ? draft.baseSource.path
                      : undefined,
                    state.discovered
                  );
                  updateDraft((prev) => ({
                    ...prev,
                    baseSource: { ...prev.baseSource, mode: "detected", path: nextPath },
                  }));
                } else if (mode === "custom") {
                  updateDraft((prev) => ({
                    ...prev,
                    baseSource: { ...prev.baseSource, mode: "custom", path: customPathInput },
                  }));
                } else if (mode === "neversink") {
                  updateDraft((prev) => ({
                    ...prev,
                    baseSource: {
                      ...prev.baseSource,
                      mode: "neversink",
                      neversinkPreset: prev.baseSource.neversinkPreset || "2-SEMI-STRICT",
                    },
                  }));
                } else {
                  updateDraft((prev) => ({
                    ...prev,
                    baseSource: { ...prev.baseSource, mode: "minimal" },
                  }));
                }
              }}
              onDetectedPathChange={(nextPath) =>
                updateDraft((prev) => ({
                  ...prev,
                  baseSource: { ...prev.baseSource, mode: "detected", path: nextPath },
                }))
              }
              onCustomPathChange={(nextPath) => {
                setCustomPathInput(nextPath);
                updateDraft((prev) => ({
                  ...prev,
                  baseSource: { ...prev.baseSource, mode: "custom", path: nextPath },
                }));
              }}
              onNeverSinkPresetChange={(preset) =>
                updateDraft((prev) => ({
                  ...prev,
                  baseSource: { ...prev.baseSource, mode: "neversink", neversinkPreset: preset },
                }))
              }
              onRefreshDiscovered={() => void handleRefreshDiscovered()}
              onDownloadNeverSink={() => void handleDownloadNeverSink()}
            />
          )}

          {activeTab === "overrides" && (
            <TierOverridesTab
              items={filteredItems}
              totalCombined={combinedItems.length}
              tiers={draft.tiers}
              overrides={draft.overrides}
              tierNameById={tierNameById}
              categoryGroups={categoryGroups}
              categoryFilter={categoryFilter}
              itemQuery={itemQuery}
              pinnedOnly={pinnedOnly}
              pinnedCount={pinnedCount}
              strings={lf.overrides}
              onCategoryFilterChange={setCategoryFilter}
              onQueryChange={setItemQuery}
              onPinnedOnlyChange={setPinnedOnly}
              onPinChange={handlePinChange}
            />
          )}

          {activeTab === "customRules" && (
            <CustomRulesTab
              rules={draft.customRules}
              strings={lf.customRules}
              onAdd={handleAddCustomRule}
              onMove={handleMoveCustomRule}
              onUpdate={(id, patch) =>
                updateDraft((prev) => ({
                  ...prev,
                  customRules: prev.customRules.map((r) =>
                    r.id === id ? { ...r, ...patch } : r
                  ),
                }))
              }
              onDelete={(id) =>
                updateDraft((prev) => ({
                  ...prev,
                  customRules: prev.customRules.filter((r) => r.id !== id),
                }))
              }
            />
          )}

          {/* Footer Save / Reset Controls */}
          <footer className="mt-auto flex items-center justify-end gap-2 border-t border-zinc-800 pt-3">
            <button
              type="button"
              disabled={!dirty || saving || syncing}
              onClick={handleResetUnsaved}
              className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs text-zinc-300 hover:bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {strings.actions.reset}
            </button>
            <button
              type="button"
              disabled={!dirty || saving || syncing}
              onClick={() => void handleSave()}
              className="rounded border border-amber-500/60 bg-amber-500/20 px-4 py-1.5 text-xs font-medium text-amber-100 hover:bg-amber-500/30 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {saving ? strings.actions.saving : strings.actions.save}
            </button>
          </footer>
        </>
      )}
    </main>
  );
}

// NumericInput preserves raw user typing so intermediate values (e.g. clearing "45" or typing "3"
// on the way to "36") are never prematurely clamped, committing clamped bounds cleanly on blur.
interface NumericInputProps {
  ariaLabel: string;
  value: number;
  min: number;
  max: number;
  integer?: boolean;
  disabled?: boolean;
  className?: string;
  onCommit: (next: number) => void;
}

function NumericInput({
  ariaLabel,
  value,
  min,
  max,
  integer = true,
  disabled = false,
  className,
  onCommit,
}: NumericInputProps) {
  const [text, setText] = useState(String(value));
  const [focused, setFocused] = useState(false);

  useEffect(() => {
    if (!focused) {
      setText(String(value));
    }
  }, [focused, value]);

  const handleChange = (raw: string) => {
    setText(raw);
    const trimmed = raw.trim();
    if (trimmed === "") return;
    const parsed = Number(trimmed);
    if (!Number.isFinite(parsed)) return;
    if (parsed >= min && parsed <= max) {
      onCommit(integer ? Math.round(parsed) : parsed);
    }
  };

  const handleBlur = () => {
    setFocused(false);
    const trimmed = text.trim();
    if (trimmed === "") {
      setText(String(value));
      return;
    }
    const parsed = Number(trimmed);
    if (!Number.isFinite(parsed)) {
      setText(String(value));
      return;
    }
    const clamped = clampNumber(parsed, min, max, integer);
    setText(String(clamped));
    if (clamped !== value) {
      onCommit(clamped);
    }
  };

  return (
    <input
      type="text"
      inputMode={integer ? "numeric" : "decimal"}
      aria-label={ariaLabel}
      disabled={disabled}
      value={text}
      onFocus={() => setFocused(true)}
      onChange={(e) => handleChange(e.target.value)}
      onBlur={handleBlur}
      className={className}
    />
  );
}

interface EconomyTiersTabProps {
  tiers: LootFilterEconomyTier[];
  tierCounts?: Record<string, number>;
  themes: LootFilterTheme[];
  activeThemeId: string;
  labelStartTier: string;
  applyThemeToBase: boolean;
  categoryGroups: string[];
  disabledCategories: string[];
  disabled: boolean;
  strings: UIStrings["lootFilter"]["tiers"];
  onPatchTier: (
    tierId: string,
    updater: (tier: LootFilterEconomyTier) => LootFilterEconomyTier
  ) => void;
  onApplyTheme: (theme: LootFilterTheme) => void;
  onChangeLabelStartTier: (tierId: string) => void;
  onToggleApplyThemeToBase: (checked: boolean) => void;
  onToggleCategoryGroup: (group: string, enabled: boolean) => void;
  onSetAllCategoryGroups: (enabled: boolean) => void;
  onResetDefaults: () => void;
}

function EconomyTiersTab({
  tiers,
  tierCounts,
  themes,
  activeThemeId,
  labelStartTier,
  applyThemeToBase,
  categoryGroups,
  disabledCategories,
  disabled,
  strings,
  onPatchTier,
  onApplyTheme,
  onChangeLabelStartTier,
  onToggleApplyThemeToBase,
  onToggleCategoryGroup,
  onSetAllCategoryGroups,
  onResetDefaults,
}: EconomyTiersTabProps) {
  const disabledSet = useMemo(
    () => new Set(disabledCategories),
    [disabledCategories]
  );
  const enabledCount = categoryGroups.filter((g) => !disabledSet.has(g)).length;
  // Resolve active Filter Theme metadata for the optional Base Filter preview strip.
  const activeTheme = useMemo(
    () => themes.find((t) => t.id === activeThemeId) ?? themes[0],
    [activeThemeId, themes]
  );
  const startRank = tierRank(labelStartTier);
  const activeStopLabel =
    STARTING_TIER_STOPS[startRank]?.label ?? "S-Tier";

  return (
    <section className="space-y-3">
      {/* Live Label Preview Strip + Starting Tier Slider */}
      <div className="rounded-lg border border-zinc-800 bg-gradient-to-br from-[#0c0d11] via-[#13151c] to-[#090a0e] p-3.5">
        <div className="mb-2.5 flex items-center justify-between gap-2">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-zinc-400">
            {strings.previewTitle}
          </span>
          <button
            type="button"
            disabled={disabled}
            onClick={onResetDefaults}
            className="rounded border border-zinc-700 bg-zinc-900 px-2.5 py-1 text-[11px] text-zinc-200 hover:bg-zinc-800"
          >
            {strings.resetDefaults}
          </button>
        </div>

        {/* Starting Tier 6-Stop Slider (E -> D -> C -> B -> A -> S) */}
        <div className="mb-3 rounded border border-zinc-800/90 bg-zinc-950/75 px-3 py-2">
          <div className="flex items-center justify-between gap-2">
            <label
              htmlFor="starting-tier-slider"
              className="text-[11px] font-semibold uppercase tracking-wide text-amber-200/90"
            >
              {strings.startingTierLabel}
            </label>
            <span className="rounded border border-amber-500/40 bg-amber-500/15 px-2 py-0.5 text-[11px] font-semibold text-amber-200">
              {activeStopLabel}
            </span>
          </div>
          <input
            id="starting-tier-slider"
            type="range"
            aria-label={strings.startingTierLabel}
            aria-valuetext={activeStopLabel}
            min={0}
            max={STARTING_TIER_STOPS.length - 1}
            step={1}
            disabled={disabled}
            value={startRank}
            onChange={(e) => {
              const idx = Number(e.target.value);
              const stop = STARTING_TIER_STOPS[idx];
              if (stop) onChangeLabelStartTier(stop.id);
            }}
            className="mt-1.5 w-full cursor-pointer accent-amber-500 disabled:cursor-not-allowed disabled:opacity-50"
          />
          <div className="mt-1 flex items-center justify-between text-[10px]">
            {STARTING_TIER_STOPS.map((stop, idx) => (
              <button
                key={stop.id}
                type="button"
                aria-label={stop.label}
                disabled={disabled}
                onClick={() => onChangeLabelStartTier(stop.id)}
                className={
                  idx >= startRank
                    ? "font-semibold text-amber-200 hover:text-amber-100 disabled:opacity-50"
                    : "text-zinc-500 hover:text-zinc-300 disabled:opacity-50"
                }
              >
                {stop.short}
              </button>
            ))}
          </div>
          <p className="mt-1 text-[10px] leading-snug text-zinc-400">
            {strings.startingTierHelp}
          </p>
        </div>

        {/* Economy Tiers Beam-Lit Preview Row */}
        <div className="flex flex-wrap items-end justify-center gap-3 rounded border border-zinc-800/60 bg-zinc-950/80 px-2.5 pb-2.5 pt-1">
          {tiers.map((tier) => {
            const scaledPx = Math.max(
              11,
              Math.min(20, Math.round(tier.fontSize * 0.44))
            );
            const boxStyled = tierRank(tier.id) >= startRank;
            const activeBeamColor = tier.visible ? tier.beamColor : "";
            const activeBeamHex = activeBeamColor
              ? BEAM_PREVIEW_HEX[activeBeamColor]
              : undefined;
            const labelStyle = {
              ...resolvePreviewPlateStyle(boxStyled, tier, activeBeamColor),
              fontSize: `${scaledPx}px`,
              opacity: tier.visible ? 1 : 0.55,
            };

            return (
              <div key={tier.id} className="flex flex-col items-center gap-1">
                {activeBeamHex ? (
                  <span
                    aria-hidden="true"
                    style={{
                      backgroundColor: activeBeamHex,
                      boxShadow: `0 0 8px 1px ${activeBeamHex}`,
                    }}
                    className="h-5 w-0.5 rounded-full"
                  />
                ) : (
                  <span aria-hidden="true" className="h-5 w-0.5" />
                )}
                <div
                  style={labelStyle}
                  className="px-3 py-1 font-bold tracking-wide uppercase shadow-md"
                >
                  {PREVIEW_SAMPLES[tier.id] ?? tier.name}
                </div>
                <span className="text-[10px] text-zinc-400">
                  {tier.name} ·{" "}
                  <span
                    className={
                      tier.visible ? "text-emerald-400" : "text-rose-400"
                    }
                  >
                    {tier.visible ? "SHOW" : "HIDE"}
                  </span>
                </span>
              </div>
            );
          })}
        </div>

        {/* Built-In Filter Theme 1-Click Presets & Optional Base Filter Restyler Toggle */}
        {themes.length > 0 && (
          <div className="mt-3 border-t border-zinc-800/80 pt-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-[11px] font-semibold text-zinc-300">
                {strings.themesLabel}
              </span>
              <span className="text-[10px] text-zinc-400">
                {strings.themesHelp}
              </span>
            </div>
            <div className="mt-2 grid grid-cols-1 gap-2 sm:grid-cols-3">
              {themes.map((theme) => {
                const isActive = theme.id === activeThemeId;
                return (
                  <button
                    key={theme.id}
                    type="button"
                    aria-pressed={isActive}
                    disabled={disabled}
                    onClick={() => onApplyTheme(theme)}
                    className={
                      isActive
                        ? "flex flex-col gap-1 rounded border border-amber-400/80 bg-amber-500/10 p-2 text-left ring-1 ring-amber-400/30 disabled:opacity-50"
                        : "flex flex-col gap-1 rounded border border-zinc-700/80 bg-zinc-900/80 p-2 text-left hover:border-amber-400/60 hover:bg-zinc-900 disabled:opacity-50"
                    }
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-1.5">
                        <span className="text-xs font-semibold text-zinc-100">
                          {theme.name}
                        </span>
                        {isActive && (
                          <span className="rounded bg-amber-500/20 px-1.5 py-0.5 text-[9px] font-semibold uppercase tracking-wide text-amber-300">
                            {strings.activeThemeBadge}
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-1" aria-hidden="true">
                        {theme.tiers.slice(0, 4).map((t) => (
                          <span
                            key={t.id}
                            style={{
                              backgroundColor: rgbaToCSS(t.bgColor),
                              borderColor: rgbaToCSS(t.borderColor),
                            }}
                            className="h-3 w-3 rounded-sm border"
                          />
                        ))}
                      </div>
                    </div>
                    <span className="text-[10px] leading-snug text-zinc-400">
                      {theme.description}
                    </span>
                  </button>
                );
              })}
            </div>

            {/* Non-destructive Base Filter Theme Restyler opt-in toggle */}
            <div className="mt-2.5 flex flex-col gap-1 rounded border border-zinc-800/80 bg-zinc-950/60 px-2.5 py-2">
              <label className="inline-flex cursor-pointer items-center gap-2 text-xs font-medium text-zinc-200">
                <input
                  type="checkbox"
                  aria-label={strings.applyThemeToBaseLabel}
                  disabled={disabled}
                  checked={applyThemeToBase}
                  onChange={(e) => onToggleApplyThemeToBase(e.target.checked)}
                  className="accent-amber-500"
                />
                <span>{strings.applyThemeToBaseLabel}</span>
              </label>
              <span className="pl-5 text-[10px] text-zinc-400">
                {strings.applyThemeToBaseHelp}
              </span>

              {/* Live Base Filter label preview strip (shown when Apply Theme to Base Filter is enabled) */}
              {applyThemeToBase &&
                activeTheme?.basePreview &&
                activeTheme.basePreview.length > 0 && (
                  <div
                    aria-label={strings.basePreviewTitle}
                    className="mt-2 border-t border-zinc-800/70 pt-2"
                  >
                    <div className="mb-1.5 flex items-center justify-between gap-2">
                      <span className="text-[10px] font-semibold uppercase tracking-wide text-zinc-400">
                        {strings.basePreviewTitle} ({activeTheme.name})
                      </span>
                    </div>
                    <div className="flex flex-wrap items-end justify-center gap-2.5 rounded border border-zinc-800/60 bg-zinc-950/80 px-2 pb-2 pt-1">
                      {activeTheme.basePreview.map((swatch) => {
                        const beamHex = swatch.beamColor
                          ? BEAM_PREVIEW_HEX[swatch.beamColor]
                          : undefined;
                        const swatchRank = tierRank(swatch.tierId ?? "tier_a");
                        const swatchStyle = resolvePreviewPlateStyle(
                          swatchRank >= startRank,
                          swatch,
                          swatch.beamColor
                        );

                        return (
                          <div
                            key={`${activeTheme.id}-${swatch.label}`}
                            className="flex flex-col items-center gap-1"
                          >
                            {beamHex ? (
                              <span
                                aria-hidden="true"
                                style={{
                                  backgroundColor: beamHex,
                                  boxShadow: `0 0 8px 1px ${beamHex}`,
                                }}
                                className="h-4 w-0.5 rounded-full"
                              />
                            ) : (
                              <span aria-hidden="true" className="h-4 w-0.5" />
                            )}
                            <div
                              style={swatchStyle}
                              className="px-2.5 py-0.5 text-[11px] font-bold tracking-wide uppercase shadow-md"
                            >
                              {swatch.label}
                            </div>
                            <span className="text-[9px] text-zinc-400">
                              {swatch.category}
                            </span>
                          </div>
                        );
                      })}
                    </div>
                  </div>
                )}
            </div>
          </div>
        )}
      </div>

      {/* Per-Category Economy Filter Toggles (14 canonical groups) */}
      <div className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3 text-xs">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <span className="font-semibold text-zinc-200">
              {strings.categoriesHeading}
            </span>
            <span className="ml-2 text-[11px] text-zinc-400">
              ({enabledCount}/{categoryGroups.length})
            </span>
            <p className="mt-0.5 text-[11px] text-zinc-400">
              {strings.categoriesHelp}
            </p>
          </div>
          <div className="flex items-center gap-1.5">
            <button
              type="button"
              disabled={disabled}
              onClick={() => onSetAllCategoryGroups(true)}
              className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-800"
            >
              {strings.categoriesAll}
            </button>
            <button
              type="button"
              disabled={disabled}
              onClick={() => onSetAllCategoryGroups(false)}
              className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-800"
            >
              {strings.categoriesNone}
            </button>
          </div>
        </div>
        <div className="mt-2.5 flex flex-wrap gap-1.5">
          {categoryGroups.map((group) => {
            const checked = !disabledSet.has(group);
            return (
              <label
                key={group}
                className={
                  checked
                    ? "inline-flex cursor-pointer items-center gap-1.5 rounded border border-amber-500/40 bg-amber-500/10 px-2 py-1 text-[11px] text-amber-100"
                    : "inline-flex cursor-pointer items-center gap-1.5 rounded border border-zinc-800 bg-zinc-950/60 px-2 py-1 text-[11px] text-zinc-500"
                }
              >
                <input
                  type="checkbox"
                  aria-label={`Category ${group}`}
                  disabled={disabled}
                  checked={checked}
                  onChange={(e) => onToggleCategoryGroup(group, e.target.checked)}
                  className="accent-amber-500"
                />
                <span>{group}</span>
              </label>
            );
          })}
        </div>
      </div>

      {/* Per-tier configuration cards */}
      <div className="space-y-2.5">
        {tiers.map((tier) => {
          const count = tierCounts?.[tier.id];
          const boxStyled = tierRank(tier.id) >= startRank;
          const colorControlsDisabled = disabled || !boxStyled;
          const minimalStatusBadge =
            tier.visible && tier.beamColor
              ? strings.beamTextBadge
              : strings.stockPlateBadge;
          return (
            <div
              key={tier.id}
              className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3 text-xs"
            >
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800/80 pb-2">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-semibold text-zinc-100">
                    {tier.name}
                  </span>
                  {count !== undefined && (
                    <span className="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-400">
                      {count} items
                    </span>
                  )}
                  {!boxStyled && (
                    <span
                      title={strings.belowStartingTierHint}
                      className="rounded border border-zinc-700/80 bg-zinc-950 px-1.5 py-0.5 text-[10px] text-zinc-400"
                    >
                      {minimalStatusBadge}
                    </span>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-2">
                  <label className="inline-flex items-center gap-1 text-zinc-300">
                    <span className="text-zinc-400">≥</span>
                    <NumericInput
                      ariaLabel={`${tier.name} threshold`}
                      value={
                        tier.useDivineThreshold
                          ? (tier.minDivines ?? 1)
                          : tier.minExalted
                      }
                      min={0}
                      max={1000000}
                      integer={false}
                      onCommit={(v) =>
                        onPatchTier(tier.id, (t) =>
                          t.useDivineThreshold
                            ? { ...t, minDivines: v }
                            : { ...t, minExalted: v }
                        )
                      }
                      className="w-16 rounded border border-zinc-700 bg-zinc-950 px-1.5 py-0.5 text-right font-mono text-xs text-zinc-100"
                    />
                    <select
                      aria-label={`${tier.name} threshold unit`}
                      value={tier.useDivineThreshold ? "div" : "ex"}
                      onChange={(e) =>
                        onPatchTier(tier.id, (t) => ({
                          ...t,
                          useDivineThreshold: e.target.value === "div",
                          minDivines:
                            e.target.value === "div"
                              ? t.minDivines || 1
                              : t.minDivines,
                        }))
                      }
                      className="rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-xs text-zinc-200"
                    >
                      <option value="ex">{strings.thresholdUnitEx}</option>
                      <option value="div">{strings.thresholdUnitDiv}</option>
                    </select>
                  </label>

                  <button
                    type="button"
                    aria-label={`${tier.name} visibility`}
                    onClick={() =>
                      onPatchTier(tier.id, (t) => ({
                        ...t,
                        visible: !t.visible,
                      }))
                    }
                    className={
                      tier.visible
                        ? "rounded border border-emerald-500/50 bg-emerald-950/60 px-2.5 py-0.5 text-[11px] font-semibold text-emerald-300"
                        : "rounded border border-rose-500/50 bg-rose-950/60 px-2.5 py-0.5 text-[11px] font-semibold text-rose-300"
                    }
                  >
                    {tier.visible ? strings.show : strings.hide}
                  </button>
                </div>
              </div>

              <div className="mt-2.5 grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
                <label className="flex items-center justify-between gap-2 text-zinc-300">
                  <span className="text-zinc-400">{strings.fontSize}</span>
                  <NumericInput
                    ariaLabel={`${tier.name} font size`}
                    value={tier.fontSize}
                    min={18}
                    max={45}
                    integer
                    onCommit={(n) =>
                      onPatchTier(tier.id, (t) => ({ ...t, fontSize: n }))
                    }
                    className="w-16 rounded border border-zinc-700 bg-zinc-950 px-1.5 py-0.5 text-right font-mono text-xs text-zinc-100"
                  />
                </label>

                <ColorPickerControl
                  label={strings.textColor}
                  tierName={tier.name}
                  value={tier.textColor}
                  disabled={colorControlsDisabled}
                  title={!boxStyled ? strings.belowStartingTierHint : undefined}
                  onChange={(next) =>
                    onPatchTier(tier.id, (t) => ({ ...t, textColor: next }))
                  }
                />
                <ColorPickerControl
                  label={strings.bgColor}
                  tierName={tier.name}
                  value={tier.bgColor}
                  disabled={colorControlsDisabled}
                  title={!boxStyled ? strings.belowStartingTierHint : undefined}
                  onChange={(next) =>
                    onPatchTier(tier.id, (t) => ({ ...t, bgColor: next }))
                  }
                />
                <ColorPickerControl
                  label={strings.borderColor}
                  tierName={tier.name}
                  value={tier.borderColor}
                  disabled={colorControlsDisabled}
                  title={!boxStyled ? strings.belowStartingTierHint : undefined}
                  onChange={(next) =>
                    onPatchTier(tier.id, (t) => ({ ...t, borderColor: next }))
                  }
                />
              </div>

              <div className="mt-2 flex flex-wrap items-center gap-3 border-t border-zinc-800/60 pt-2 text-[11px] text-zinc-300">
                <label className="inline-flex items-center gap-1.5">
                  <span className="text-zinc-400">{strings.beam}:</span>
                  <select
                    aria-label={`${tier.name} beam color`}
                    value={tier.beamColor}
                    onChange={(e) =>
                      onPatchTier(tier.id, (t) => ({
                        ...t,
                        beamColor: e.target.value,
                      }))
                    }
                    className="rounded border border-zinc-700 bg-zinc-950 px-1.5 py-0.5 text-[11px] text-zinc-100"
                  >
                    <option value="">{strings.beamNone}</option>
                    {POE2_COLORS.map((c) => (
                      <option key={c} value={c}>
                        {c}
                      </option>
                    ))}
                  </select>
                </label>

                <label className="inline-flex items-center gap-1.5">
                  <input
                    type="checkbox"
                    checked={tier.minimapIcon.enabled}
                    onChange={(e) =>
                      onPatchTier(tier.id, (t) => ({
                        ...t,
                        minimapIcon: {
                          ...t.minimapIcon,
                          enabled: e.target.checked,
                        },
                      }))
                    }
                    className="accent-amber-500"
                  />
                  <span className="text-zinc-400">{strings.minimap}:</span>
                </label>
                {tier.minimapIcon.enabled && (
                  <div className="inline-flex items-center gap-1">
                    <select
                      aria-label={`${tier.name} minimap size`}
                      value={tier.minimapIcon.size}
                      onChange={(e) =>
                        onPatchTier(tier.id, (t) => ({
                          ...t,
                          minimapIcon: {
                            ...t.minimapIcon,
                            size: Number(e.target.value),
                          },
                        }))
                      }
                      className="rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-[11px] text-zinc-100"
                    >
                      <option value={0}>Large (0)</option>
                      <option value={1}>Med (1)</option>
                      <option value={2}>Small (2)</option>
                    </select>
                    <select
                      aria-label={`${tier.name} minimap color`}
                      value={tier.minimapIcon.color}
                      onChange={(e) =>
                        onPatchTier(tier.id, (t) => ({
                          ...t,
                          minimapIcon: {
                            ...t.minimapIcon,
                            color: e.target.value,
                          },
                        }))
                      }
                      className="rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-[11px] text-zinc-100"
                    >
                      {POE2_COLORS.map((c) => (
                        <option key={c} value={c}>
                          {c}
                        </option>
                      ))}
                    </select>
                    <select
                      aria-label={`${tier.name} minimap shape`}
                      value={tier.minimapIcon.shape}
                      onChange={(e) =>
                        onPatchTier(tier.id, (t) => ({
                          ...t,
                          minimapIcon: {
                            ...t.minimapIcon,
                            shape: e.target.value,
                          },
                        }))
                      }
                      className="rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-[11px] text-zinc-100"
                    >
                      {POE2_SHAPES.map((s) => (
                        <option key={s} value={s}>
                          {s}
                        </option>
                      ))}
                    </select>
                  </div>
                )}

                <label className="inline-flex items-center gap-1.5">
                  <input
                    type="checkbox"
                    checked={tier.alertSound.enabled}
                    onChange={(e) =>
                      onPatchTier(tier.id, (t) => ({
                        ...t,
                        alertSound: {
                          ...t.alertSound,
                          enabled: e.target.checked,
                        },
                      }))
                    }
                    className="accent-amber-500"
                  />
                  <span className="text-zinc-400">{strings.sound}:</span>
                </label>
                {tier.alertSound.enabled && (
                  <div className="inline-flex items-center gap-1">
                    <NumericInput
                      ariaLabel={`${tier.name} sound ID`}
                      value={tier.alertSound.id}
                      min={1}
                      max={16}
                      integer
                      onCommit={(id) =>
                        onPatchTier(tier.id, (t) => ({
                          ...t,
                          alertSound: { ...t.alertSound, id },
                        }))
                      }
                      className="w-12 rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-right font-mono text-[11px] text-zinc-100"
                    />
                    <span className="text-zinc-500">vol</span>
                    <NumericInput
                      ariaLabel={`${tier.name} sound volume`}
                      value={tier.alertSound.volume}
                      min={0}
                      max={300}
                      integer
                      onCommit={(volume) =>
                        onPatchTier(tier.id, (t) => ({
                          ...t,
                          alertSound: { ...t.alertSound, volume },
                        }))
                      }
                      className="w-14 rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-right font-mono text-[11px] text-zinc-100"
                    />
                  </div>
                )}
              </div>
            </div>
          );
        })}
      </div>
    </section>
  );
}

interface BaseSourcesTabProps {
  baseSource: LootFilterConfig["baseSource"];
  customPathInput: string;
  discovered: DiscoveredFilter[];
  presets: NeverSinkPreset[];
  downloadingPreset: boolean;
  strings: UIStrings["lootFilter"]["sources"];
  onSelectMode: (mode: LootFilterConfig["baseSource"]["mode"]) => void;
  onDetectedPathChange: (path: string) => void;
  onCustomPathChange: (path: string) => void;
  onNeverSinkPresetChange: (preset: string) => void;
  onRefreshDiscovered: () => void;
  onDownloadNeverSink: () => void;
}

function BaseSourcesTab({
  baseSource,
  customPathInput,
  discovered,
  presets,
  downloadingPreset,
  strings,
  onSelectMode,
  onDetectedPathChange,
  onCustomPathChange,
  onNeverSinkPresetChange,
  onRefreshDiscovered,
  onDownloadNeverSink,
}: BaseSourcesTabProps) {
  const detectedValue =
    baseSource.mode === "detected"
      ? baseSource.path ?? ""
      : discovered[0]?.path ?? "";
  const isMissingDetected =
    baseSource.mode === "detected" &&
    detectedValue !== "" &&
    !discovered.some((f) => f.path === detectedValue);
  const isUnselectedDetected =
    baseSource.mode === "detected" &&
    detectedValue === "" &&
    discovered.length > 0;

  return (
    <section className="space-y-3 text-xs">
      <div>
        <h2 className="font-semibold text-zinc-200">{strings.heading}</h2>
        <p className="mt-0.5 text-[11px] text-zinc-400">{strings.help}</p>
      </div>

      {/* Source 1: Auto-Detected OnlineFilters\ & Local */}
      <div className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3">
        <label className="flex items-center gap-2 font-medium text-zinc-100">
          <input
            type="radio"
            name="base-source-mode"
            checked={baseSource.mode === "detected"}
            onChange={() => onSelectMode("detected")}
            className="accent-amber-500"
          />
          <span>{strings.modeDetected}</span>
        </label>
        <p className="mt-1 pl-5 text-[11px] text-zinc-400">
          {strings.modeDetectedHelp}
        </p>
        <div className="mt-2 flex items-center gap-2 pl-5">
          <select
            aria-label="Detected Base Filter"
            disabled={baseSource.mode !== "detected"}
            value={detectedValue}
            onChange={(e) => onDetectedPathChange(e.target.value)}
            className="flex-1 rounded border border-zinc-700 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100 disabled:opacity-50"
          >
            {isMissingDetected && (
              <option value={detectedValue}>(Missing) {detectedValue}</option>
            )}
            {isUnselectedDetected && (
              <option value="">(Select a detected filter)</option>
            )}
            {discovered.length === 0 ? (
              !isMissingDetected && <option value="">{strings.noDetected}</option>
            ) : (
              discovered.map((f) => (
                <option key={f.path} value={f.path}>
                  {f.online ? "[Online / GGG Followed] " : "[Local] "}
                  {f.name}
                </option>
              ))
            )}
          </select>
          <button
            type="button"
            onClick={onRefreshDiscovered}
            className="shrink-0 rounded border border-zinc-700 bg-zinc-900 px-2.5 py-1.5 text-xs text-zinc-200 hover:bg-zinc-800"
          >
            {strings.refreshDetected}
          </button>
        </div>
      </div>

      {/* Source 2: NeverSink PoE2 1-Click Presets */}
      <div className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3">
        <label className="flex items-center gap-2 font-medium text-zinc-100">
          <input
            type="radio"
            name="base-source-mode"
            checked={baseSource.mode === "neversink"}
            onChange={() => onSelectMode("neversink")}
            className="accent-amber-500"
          />
          <span>{strings.modeNeverSink}</span>
        </label>
        <p className="mt-1 pl-5 text-[11px] text-zinc-400">
          {strings.modeNeverSinkHelp}
        </p>
        <div className="mt-2 flex flex-wrap items-center gap-2 pl-5">
          <select
            aria-label="NeverSink PoE2 Preset"
            disabled={baseSource.mode !== "neversink"}
            value={baseSource.neversinkPreset || "2-SEMI-STRICT"}
            onChange={(e) => onNeverSinkPresetChange(e.target.value)}
            className="flex-1 rounded border border-zinc-700 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100 disabled:opacity-50"
          >
            {presets.map((p) => (
              <option key={p.id} value={p.id}>
                {p.label} — {p.cached ? "Cached offline" : "Not downloaded"}
              </option>
            ))}
          </select>
          <button
            type="button"
            disabled={downloadingPreset}
            onClick={onDownloadNeverSink}
            className="shrink-0 rounded border border-amber-500/50 bg-amber-500/15 px-3 py-1.5 text-xs font-medium text-amber-200 hover:bg-amber-500/25 disabled:opacity-50"
          >
            {downloadingPreset ? strings.downloadingPreset : strings.downloadPreset}
          </button>
        </div>
      </div>

      {/* Source 3: Custom Local .filter Path */}
      <div className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3">
        <label className="flex items-center gap-2 font-medium text-zinc-100">
          <input
            type="radio"
            name="base-source-mode"
            checked={baseSource.mode === "custom"}
            onChange={() => onSelectMode("custom")}
            className="accent-amber-500"
          />
          <span>{strings.modeCustom}</span>
        </label>
        <p className="mt-1 pl-5 text-[11px] text-zinc-400">
          {strings.modeCustomHelp}
        </p>
        <div className="mt-2 pl-5">
          <input
            type="text"
            aria-label="Custom Base Filter Path"
            disabled={baseSource.mode !== "custom"}
            placeholder={strings.customPathPlaceholder}
            value={customPathInput}
            onChange={(e) => onCustomPathChange(e.target.value)}
            className="w-full rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 font-mono text-xs text-zinc-100 disabled:opacity-50"
          />
        </div>
      </div>

      {/* Source 4: Built-in Minimal PoE2 */}
      <div className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3">
        <label className="flex items-center gap-2 font-medium text-zinc-100">
          <input
            type="radio"
            name="base-source-mode"
            checked={baseSource.mode === "minimal"}
            onChange={() => onSelectMode("minimal")}
            className="accent-amber-500"
          />
          <span>{strings.modeMinimal}</span>
        </label>
        <p className="mt-1 pl-5 text-[11px] text-zinc-400">
          {strings.modeMinimalHelp}
        </p>
      </div>
    </section>
  );
}

interface TierOverridesTabProps {
  items: ClassifiedItem[];
  totalCombined: number;
  tiers: LootFilterEconomyTier[];
  overrides: Record<string, string>;
  tierNameById: Record<string, string>;
  categoryGroups: string[];
  categoryFilter: string;
  itemQuery: string;
  pinnedOnly: boolean;
  pinnedCount: number;
  strings: UIStrings["lootFilter"]["overrides"];
  onCategoryFilterChange: (group: string) => void;
  onQueryChange: (q: string) => void;
  onPinnedOnlyChange: (pinnedOnly: boolean) => void;
  onPinChange: (itemKey: string, nextTierId: string) => void;
}

function TierOverridesTab({
  items,
  totalCombined,
  tiers,
  overrides,
  tierNameById,
  categoryGroups,
  categoryFilter,
  itemQuery,
  pinnedOnly,
  pinnedCount,
  strings,
  onCategoryFilterChange,
  onQueryChange,
  onPinnedOnlyChange,
  onPinChange,
}: TierOverridesTabProps) {
  // Progressive paging avoids rendering 1,300+ rows upfront while still letting users browse every item.
  const [visibleLimit, setVisibleLimit] = useState(DEFAULT_PAGE_SIZE);
  useEffect(() => {
    setVisibleLimit(DEFAULT_PAGE_SIZE);
  }, [categoryFilter, itemQuery, pinnedOnly]);

  const hasMore = items.length > visibleLimit;
  const visibleRows = hasMore ? items.slice(0, visibleLimit) : items;

  return (
    <section className="space-y-2.5 text-xs">
      <p className="text-[11px] text-zinc-400">{strings.globalHint}</p>

      <div className="flex flex-wrap items-center gap-2">
        <input
          type="search"
          aria-label="Search catalog items"
          placeholder={strings.searchPlaceholder}
          value={itemQuery}
          onChange={(e) => onQueryChange(e.target.value)}
          className="min-w-[180px] flex-1 rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1.5 text-xs text-zinc-100"
        />
        <select
          aria-label="Filter by category group"
          value={categoryFilter}
          onChange={(e) => onCategoryFilterChange(e.target.value)}
          className="rounded border border-zinc-700 bg-zinc-950 px-2 py-1.5 text-xs text-zinc-100"
        >
          <option value="">{strings.allCategories}</option>
          {categoryGroups.map((group) => (
            <option key={group} value={group}>
              {group}
            </option>
          ))}
        </select>
        <label className="inline-flex items-center gap-1.5 rounded border border-zinc-800 bg-zinc-900 px-2.5 py-1.5 text-zinc-300">
          <input
            type="checkbox"
            checked={pinnedOnly}
            onChange={(e) => onPinnedOnlyChange(e.target.checked)}
            className="accent-amber-500"
          />
          <span>
            {strings.pinnedOnly} ({pinnedCount})
          </span>
        </label>
      </div>

      {totalCombined === 0 ? (
        <p className="rounded border border-zinc-800 bg-zinc-900/50 p-3 text-zinc-400">
          {strings.emptyCatalog}
        </p>
      ) : visibleRows.length === 0 ? (
        <p className="rounded border border-zinc-800 bg-zinc-900/50 p-3 text-zinc-400">
          {strings.noMatches}
        </p>
      ) : (
        <div className="max-h-[380px] overflow-y-auto rounded-lg border border-zinc-800 bg-zinc-900/50">
          <table className="w-full border-collapse text-xs">
            <thead className="sticky top-0 bg-zinc-900 text-[11px] uppercase tracking-wide text-zinc-400">
              <tr className="border-b border-zinc-800">
                <th scope="col" className="px-3 py-2 text-left">
                  {strings.colItem}
                </th>
                <th scope="col" className="px-2 py-2 text-left">
                  {strings.colCategory}
                </th>
                <th scope="col" className="px-2 py-2 text-right">
                  {strings.colPrice}
                </th>
                <th scope="col" className="px-2 py-2 text-left">
                  {strings.colAutoTier}
                </th>
                <th scope="col" className="px-3 py-2 text-right">
                  {strings.colPin}
                </th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-800/70">
              {visibleRows.map((item) => {
                const pinnedTierId = overrides[item.key] ?? "";
                const autoLabel = item.autoTierId
                  ? (tierNameById[item.autoTierId] ?? item.autoTierId)
                  : "—";
                return (
                  <tr
                    key={`${item.key}|${item.baseType ?? ""}`}
                    className={pinnedTierId ? "bg-amber-950/20" : undefined}
                  >
                    <td className="px-3 py-1.5">
                      <div className="font-medium text-zinc-100">
                        {item.name}
                      </div>
                      {item.isUnique && item.baseType && (
                        <div className="text-[10px] text-amber-300/80">
                          Unique · {item.baseType}
                        </div>
                      )}
                    </td>
                    <td className="px-2 py-1.5 text-zinc-400">
                      {item.categoryGroup || item.category}
                    </td>
                    <td className="whitespace-nowrap px-2 py-1.5 text-right font-mono text-zinc-200">
                      {item.autoTierId ? formatExalted(item.exaltedValue) : "—"}
                    </td>
                    <td className="px-2 py-1.5 text-zinc-400">{autoLabel}</td>
                    <td className="px-3 py-1.5 text-right">
                      <div className="inline-flex items-center gap-1.5">
                        <select
                          aria-label={`Tier Override for ${item.name}`}
                          value={pinnedTierId}
                          onChange={(e) => onPinChange(item.key, e.target.value)}
                          className="rounded border border-zinc-700 bg-zinc-950 px-1.5 py-0.5 text-[11px] text-zinc-100"
                        >
                          <option value="">
                            {strings.autoOptionPrefix} ({autoLabel})
                          </option>
                          {tiers.map((t) => (
                            <option key={t.id} value={t.id}>
                              Pinned: {t.name}
                            </option>
                          ))}
                        </select>
                        {pinnedTierId && (
                          <button
                            type="button"
                            aria-label={`Reset ${item.name} to Auto`}
                            onClick={() => onPinChange(item.key, "")}
                            className="rounded border border-zinc-700 bg-zinc-900 px-1.5 py-0.5 text-[10px] text-zinc-300 hover:text-white"
                          >
                            {strings.resetPin}
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
          {hasMore && (
            <div
              role="note"
              className="flex items-center justify-center gap-2 border-t border-zinc-800 bg-zinc-900/80 px-3 py-2 text-[11px] text-zinc-400"
            >
              <span>
                Showing {visibleRows.length} of {items.length} items
              </span>
              <button
                type="button"
                onClick={() => setVisibleLimit((n) => n + DEFAULT_PAGE_SIZE)}
                className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-200 hover:bg-zinc-800"
              >
                {strings.showMore} (+{Math.min(DEFAULT_PAGE_SIZE, items.length - visibleRows.length)})
              </button>
            </div>
          )}
        </div>
      )}
    </section>
  );
}

interface CustomRulesTabProps {
  rules: LootFilterCustomRule[];
  strings: UIStrings["lootFilter"]["customRules"];
  onAdd: () => void;
  onMove: (index: number, delta: -1 | 1) => void;
  onUpdate: (id: string, patch: Partial<LootFilterCustomRule>) => void;
  onDelete: (id: string) => void;
}

function CustomRulesTab({
  rules,
  strings,
  onAdd,
  onMove,
  onUpdate,
  onDelete,
}: CustomRulesTabProps) {
  return (
    <section className="space-y-3 text-xs">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <p className="text-[11px] text-zinc-400">{strings.help}</p>
        <button
          type="button"
          onClick={onAdd}
          className="shrink-0 rounded border border-amber-500/50 bg-amber-500/15 px-3 py-1 text-xs font-medium text-amber-200 hover:bg-amber-500/25"
        >
          {strings.addRule}
        </button>
      </div>

      {rules.length === 0 ? (
        <p className="rounded border border-zinc-800 bg-zinc-900/50 p-3 text-zinc-400">
          {strings.empty}
        </p>
      ) : (
        <div className="space-y-2.5">
          {rules.map((rule, idx) => (
            <div
              key={rule.id}
              className="rounded-lg border border-zinc-800 bg-zinc-900/60 p-3"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-1 items-center gap-2">
                  <input
                    type="checkbox"
                    aria-label={`Enable custom rule ${rule.name || idx + 1}`}
                    checked={rule.enabled}
                    onChange={(e) =>
                      onUpdate(rule.id, { enabled: e.target.checked })
                    }
                    className="accent-amber-500"
                  />
                  <input
                    type="text"
                    aria-label={`Custom rule name ${idx + 1}`}
                    placeholder={strings.namePlaceholder}
                    value={rule.name}
                    onChange={(e) => onUpdate(rule.id, { name: e.target.value })}
                    className="min-w-[180px] flex-1 rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-xs text-zinc-100"
                  />
                </div>

                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    disabled={idx === 0}
                    onClick={() => onMove(idx, -1)}
                    className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-zinc-800 disabled:opacity-40"
                  >
                    {strings.moveUp}
                  </button>
                  <button
                    type="button"
                    disabled={idx === rules.length - 1}
                    onClick={() => onMove(idx, 1)}
                    className="rounded border border-zinc-700 bg-zinc-900 px-2 py-0.5 text-[11px] text-zinc-300 hover:bg-zinc-800 disabled:opacity-40"
                  >
                    {strings.moveDown}
                  </button>
                  <button
                    type="button"
                    onClick={() => onDelete(rule.id)}
                    className="rounded border border-red-500/40 bg-red-950/40 px-2 py-0.5 text-[11px] text-red-300 hover:bg-red-950/70"
                  >
                    {strings.deleteRule}
                  </button>
                </div>
              </div>

              <textarea
                rows={4}
                aria-label={`Custom rule block ${idx + 1}`}
                placeholder={strings.blockPlaceholder}
                value={rule.rawBlock}
                onChange={(e) => onUpdate(rule.id, { rawBlock: e.target.value })}
                className="mt-2 w-full rounded border border-zinc-700 bg-zinc-950 p-2 font-mono text-[11px] text-zinc-100"
              />
            </div>
          ))}
        </div>
      )}
    </section>
  );
}

interface ColorPickerControlProps {
  label: string;
  tierName: string;
  value: LootFilterRGBA;
  disabled?: boolean;
  title?: string;
  onChange: (next: LootFilterRGBA) => void;
}

function ColorPickerControl({
  label,
  tierName,
  value,
  disabled = false,
  title,
  onChange,
}: ColorPickerControlProps) {
  return (
    <div
      title={title}
      className={
        disabled
          ? "flex items-center justify-between gap-1.5 text-zinc-500 opacity-45"
          : "flex items-center justify-between gap-1.5 text-zinc-300"
      }
    >
      <span className="text-zinc-400">{label}</span>
      <div className="flex items-center gap-1">
        <input
          type="color"
          aria-label={`${tierName} ${label} color`}
          disabled={disabled}
          value={rgbToHex(value)}
          onChange={(e) => onChange(hexToRGBA(e.target.value, value.a))}
          className="h-6 w-7 cursor-pointer rounded border border-zinc-700 bg-zinc-950 p-0.5 disabled:cursor-not-allowed"
        />
        <NumericInput
          ariaLabel={`${tierName} ${label} alpha`}
          value={value.a}
          min={0}
          max={255}
          integer
          disabled={disabled}
          onCommit={(a) => onChange({ ...value, a })}
          className="w-12 rounded border border-zinc-700 bg-zinc-950 px-1 py-0.5 text-right font-mono text-[11px] text-zinc-100 disabled:cursor-not-allowed"
        />
      </div>
    </div>
  );
}
