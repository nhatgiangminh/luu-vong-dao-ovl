import { useEffect, useState } from "react";
import type { OverlayBridge, TooltipPayload } from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
}

function priceAccentClass(currency?: string): string {
  switch (currency) {
    case "divine":
      return "border-amber-400/70 bg-amber-500/15 text-amber-200";
    case "chaos":
      return "border-sky-400/50 bg-sky-500/15 text-sky-200";
    default:
      return "border-emerald-400/50 bg-emerald-500/15 text-emerald-200";
  }
}

export function QuickCheckTooltip({ bridge }: Props) {
  const [payload, setPayload] = useState<TooltipPayload | null>(null);

  useEffect(() => {
    const offUpdate = bridge.onTooltipUpdate((next) => setPayload(next));
    const offHide = bridge.onTooltipHide(() => setPayload(null));
    return () => {
      offUpdate();
      offHide();
    };
  }, [bridge]);

  if (!payload) {
    return null;
  }

  return (
    <div
      role="status"
      aria-live="polite"
      className="pointer-events-none flex h-full w-full flex-col justify-center rounded-lg border border-amber-500/60 bg-zinc-950/92 px-3.5 py-2.5 shadow-xl"
    >
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-1.5">
            <div className="truncate text-sm font-semibold tracking-tight text-amber-200">
              {payload.title}
            </div>
            {payload.sourceBadge && (
              <span className="shrink-0 rounded border border-cyan-400/50 bg-cyan-500/15 px-1.5 py-0.5 font-mono text-[10px] font-semibold leading-none tracking-wide text-cyan-200">
                {payload.sourceBadge}
              </span>
            )}
          </div>
          <div className="mt-0.5 truncate text-xs text-zinc-400">
            {payload.subtitle}
          </div>
        </div>

        {payload.pricePrimary && (
          <div
            className={`shrink-0 rounded border px-2 py-0.5 text-sm font-bold ${priceAccentClass(payload.currency)}`}
          >
            {payload.pricePrimary}
          </div>
        )}
      </div>

      {payload.priceSecondary && (
        <div className="mt-1.5 truncate text-xs text-zinc-300">
          {payload.priceSecondary}
        </div>
      )}

      {payload.staleNotice && (
        <div
          role="note"
          className="mt-1.5 inline-flex w-fit max-w-full items-center truncate rounded border border-amber-500/40 bg-amber-950/60 px-1.5 py-0.5 text-[11px] font-medium text-amber-300"
        >
          {payload.staleNotice}
        </div>
      )}

      {payload.note && (
        <div className="mt-1.5 truncate text-[11px] text-zinc-400">
          {payload.note}
        </div>
      )}
    </div>
  );
}
