import { useMemo } from "react";
import { QuickCheckTooltip } from "./components/QuickCheckTooltip";
import { SettingsPlaceholder } from "./components/SettingsPlaceholder";
import { createWailsBridge, type OverlayBridge } from "./lib/bridge";

interface Props {
  bridge?: OverlayBridge;
  view?: string;
}

export function App({ bridge, view }: Props) {
  const resolvedBridge = useMemo(() => bridge ?? createWailsBridge(), [bridge]);
  const activeView =
    view ?? new URLSearchParams(window.location.search).get("view") ?? "tooltip";

  if (activeView === "settings") {
    return <SettingsPlaceholder bridge={resolvedBridge} />;
  }
  return <QuickCheckTooltip bridge={resolvedBridge} />;
}

export default App;
