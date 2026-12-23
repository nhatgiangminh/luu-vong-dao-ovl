import { useEffect, useState } from "react";
import type { OverlayBridge, OverlayStatus } from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
}

export function SettingsPlaceholder({ bridge }: Props) {
  const [status, setStatus] = useState<OverlayStatus | null>(null);
  const [error, setError] = useState<string | null>(null);

  // Load initial overlay status and subscribe to live backend updates (Pause/Resume,
  // Price Catalog refresh, Trade2 metadata sync, and active League switches).
  useEffect(() => {
    let active = true;
    bridge
      .getStatus()
      .then((next) => {
        if (active) setStatus(next);
      })
      .catch((err: unknown) => {
        if (active) {
          setError(err instanceof Error ? err.message : "Failed to load status");
        }
      });

    const offStatus = bridge.onStatusUpdate((next) => {
      if (active) {
        setError(null);
        setStatus(next);
      }
    });

    return () => {
      active = false;
      offStatus();
    };
  }, [bridge]);

  const handleOpenTradeBrowser = () => {
    bridge.openTradeBrowser().catch((err: unknown) => {
      setError(err instanceof Error ? err.message : "Failed to open Trade Browser");
    });
  };

  const handleSyncTradeMetadata = () => {
    bridge.syncTradeMetadata().catch((err: unknown) => {
      setError(err instanceof Error ? err.message : "Failed to sync Trade2 metadata");
    });
  };

  const handleLeagueChange = (nextLeague: string) => {
    bridge.setLeague(nextLeague).catch((err: unknown) => {
      setError(err instanceof Error ? err.message : "Failed to update league");
    });
  };

  const leagues = status?.leagues ?? [];
  const hasActiveLeagueInList =
    status !== null && leagues.some((lg) => lg.id === status.league);

  return (
    <main className="flex h-full w-full flex-col gap-3.5 overflow-y-auto bg-zinc-950 p-5 text-zinc-100 select-text">
      <header>
        <h1 className="text-base font-semibold text-amber-300">
          Lưu Vong Đạo Overlay
        </h1>
        <p className="mt-0.5 text-xs text-zinc-400">
          Quick Check is active in the Windows System Tray.
        </p>
      </header>

      {error && (
        <div
          role="alert"
          className="rounded border border-red-500/40 bg-red-950/40 px-3 py-2 text-xs text-red-200"
        >
          {error}
        </div>
      )}

      {status?.tradeSessionRequired && (
        <div
          role="alert"
          className="flex items-center justify-between gap-3 rounded border border-amber-500/40 bg-amber-950/40 px-3 py-2 text-xs text-amber-200"
        >
          <span>
            Trade Session sign-in or Cloudflare verification required.
          </span>
          <button
            type="button"
            onClick={handleOpenTradeBrowser}
            className="shrink-0 rounded bg-amber-500/20 px-2.5 py-1 font-medium text-amber-200 hover:bg-amber-500/30"
          >
            Open Trade Browser
          </button>
        </div>
      )}

      {status && (
        <dl className="grid grid-cols-[120px_1fr] items-center gap-y-2 rounded-lg border border-zinc-800 bg-zinc-900/70 p-3.5 text-xs">
          <dt className="text-zinc-400">State</dt>
          <dd
            className={
              status.paused
                ? "font-medium text-amber-400"
                : "font-medium text-emerald-400"
            }
          >
            {status.paused ? "Paused" : "Active"}
          </dd>

          <dt className="text-zinc-400">Unified Hotkey</dt>
          <dd className="font-mono text-zinc-200">{status.unifiedHotkey}</dd>

          <dt className="text-zinc-400">League</dt>
          <dd className="text-zinc-200">
            {leagues.length > 0 ? (
              <select
                aria-label="Active League"
                value={status.league}
                onChange={(e) => handleLeagueChange(e.target.value)}
                className="rounded border border-zinc-700 bg-zinc-950 px-2 py-1 text-xs text-zinc-100"
              >
                {!hasActiveLeagueInList && (
                  <option value={status.league}>{status.league}</option>
                )}
                {leagues.map((lg) => (
                  <option key={lg.id} value={lg.id}>
                    {lg.text || lg.id}
                  </option>
                ))}
              </select>
            ) : (
              status.league
            )}
          </dd>

          <dt className="text-zinc-400">Display Currency</dt>
          <dd className="capitalize text-zinc-200">{status.displayCurrency}</dd>

          <dt className="text-zinc-400">Price Catalog</dt>
          <dd className="text-zinc-200">
            {status.catalogEntries > 0 ? (
              <span>
                {status.catalogEntries} items indexed
                {status.catalogSource && (
                  <span className="ml-1 text-zinc-400">
                    via {status.catalogSource}
                  </span>
                )}
                {status.catalogUpdatedAt && (
                  <span className="ml-1.5 text-zinc-400">
                    (updated {status.catalogUpdatedAt})
                  </span>
                )}
              </span>
            ) : (
              "Not synced yet"
            )}
          </dd>

          <dt className="text-zinc-400">Trade2 Metadata</dt>
          <dd className="text-zinc-200">
            {(status.tradeStatsCount ?? 0) > 0 ? (
              <span>
                {status.tradeStatsCount} stats · {status.tradeItemsCount ?? 0}{" "}
                items
              </span>
            ) : (
              "Not synced"
            )}
          </dd>

          <dt className="text-zinc-400">Config File</dt>
          <dd className="truncate font-mono text-zinc-400" title={status.configPath}>
            {status.configPath}
          </dd>
        </dl>
      )}

      <div className="flex items-center gap-2">
        <button
          type="button"
          onClick={handleOpenTradeBrowser}
          className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
        >
          Open Trade Browser
        </button>
        <button
          type="button"
          onClick={handleSyncTradeMetadata}
          className="rounded border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs font-medium text-zinc-200 hover:bg-zinc-800"
        >
          Sync Trade Metadata
        </button>
      </div>

      <p className="text-xs text-zinc-500">
        Full hotkey, Mod Roll Tolerance, and Display Currency controls will be unlocked in the Settings ticket.
      </p>
    </main>
  );
}
