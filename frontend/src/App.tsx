import { useMemo } from "react";
import { GearCheckPanel } from "./components/GearCheckPanel";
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
  if (activeView === "gear") {
    return <GearCheckPanel bridge={resolvedBridge} />;
  }
  return <QuickCheckTooltip bridge={resolvedBridge} />;
}

export default App;
