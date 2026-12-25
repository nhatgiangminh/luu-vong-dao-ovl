import { useMemo } from "react";
import { GearCheckPanel } from "./components/GearCheckPanel";
import { LootFilterWindow } from "./components/LootFilterWindow";
import { QuickCheckTooltip } from "./components/QuickCheckTooltip";
import { SettingsWindow } from "./components/SettingsWindow";
import { createWailsBridge, type OverlayBridge } from "./lib/bridge";

interface Props {
  bridge?: OverlayBridge;
  view?: string;
}

export function App({ bridge, view }: Props) {
  const resolvedBridge = useMemo(() => bridge ?? createWailsBridge(), [bridge]);
  const queryView = new URLSearchParams(window.location.search).get("view");
  const activeView = view ?? queryView ?? "tooltip";

  if (activeView === "settings") {
    return <SettingsWindow bridge={resolvedBridge} />;
  }
  if (activeView === "loot-filter") {
    return <LootFilterWindow bridge={resolvedBridge} />;
  }
  if (activeView === "gear") {
    return <GearCheckPanel bridge={resolvedBridge} />;
  }
  return <QuickCheckTooltip bridge={resolvedBridge} />;
}

export default App;
