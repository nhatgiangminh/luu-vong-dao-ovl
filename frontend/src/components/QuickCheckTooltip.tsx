import { useEffect, useState } from "react";
import type { OverlayBridge, TooltipPayload } from "../lib/bridge";

interface Props {
  bridge: OverlayBridge;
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
      <div className="truncate text-sm font-semibold tracking-tight text-amber-200">
        {payload.title}
      </div>
      <div className="mt-0.5 truncate text-xs text-zinc-400">
        {payload.subtitle}
      </div>
      <div className="mt-1.5 text-[11px] text-zinc-500">
        Quick Check ready — catalog pricing arrives in next slice
      </div>
    </div>
  );
}
