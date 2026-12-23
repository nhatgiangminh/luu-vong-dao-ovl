import { Call, Events } from "@wailsio/runtime";

export interface TooltipPayload {
  title: string;
  subtitle: string;
  pricePrimary?: string;
  priceSecondary?: string;
  currency?: string;
  staleNotice?: string;
  note?: string;
  snapshot: string;
  capturedAt: string;
}

export interface NormalizedStats {
  hasWeaponStats?: boolean;
  pDPS?: number;
  eDPS?: number;
  totalDPS?: number;
  hasArmourStats?: boolean;
  armour?: number;
  evasion?: number;
  energyShield?: number;
}

export interface GearModFilter {
  id: string;
  kind: "explicit" | "implicit" | "enchant" | "fractured" | "socketed";
  affix?: "Prefix" | "Suffix" | "";
  affixName?: string;
  tier?: number;
  isHybrid?: boolean;
  text: string;
  value?: number;
  isFloat?: boolean;
  min?: number;
  max?: number;
  checked: boolean;
}

export interface GearCheckPayload {
  title: string;
  baseType: string;
  rarity: string;
  itemClass: string;
  gearGroup: string;
  itemLevel: number;
  sockets: number;
  quality: number;
  corrupted: boolean;
  defaultCorruptedFilter: "no" | "yes" | "any";
  normalizedStats: NormalizedStats;
  nativeMods: GearModFilter[];
  socketedMods: GearModFilter[];
  tolerancePercent: number;
  toleranceMode: "min" | "symmetric";
  capturedAt: string;
}

export interface OverlayStatus {
  paused: boolean;
  unifiedHotkey: string;
  league: string;
  displayCurrency: string;
  catalogEntries: number;
  catalogSource?: string;
  catalogUpdatedAt?: string;
  configPath: string;
}

export interface OverlayBridge {
  onTooltipUpdate(cb: (payload: TooltipPayload) => void): () => void;
  onTooltipHide(cb: () => void): () => void;
  onGearUpdate(cb: (payload: GearCheckPayload) => void): () => void;
  onGearHide(cb: () => void): () => void;
  onStatusUpdate(cb: (status: OverlayStatus) => void): () => void;
  getStatus(): Promise<OverlayStatus>;
  closeGearPanel(restoreFocus: boolean): Promise<void>;
}

function unwrapEventData<T>(data: unknown): T | null {
  if (Array.isArray(data)) {
    return (data[0] as T | undefined) ?? null;
  }
  return (data as T | undefined) ?? null;
}

export function createWailsBridge(): OverlayBridge {
  return {
    onTooltipUpdate(cb) {
      return Events.On("tooltip:update", (ev) => {
        const payload = unwrapEventData<TooltipPayload>(ev.data);
        if (payload) {
          cb(payload);
        }
      });
    },
    onTooltipHide(cb) {
      return Events.On("tooltip:hide", () => cb());
    },
    onGearUpdate(cb) {
      return Events.On("gear:update", (ev) => {
        const payload = unwrapEventData<GearCheckPayload>(ev.data);
        if (payload) {
          cb(payload);
        }
      });
    },
    onGearHide(cb) {
      return Events.On("gear:hide", () => cb());
    },
    onStatusUpdate(cb) {
      return Events.On("status:update", (ev) => {
        const status = unwrapEventData<OverlayStatus>(ev.data);
        if (status) {
          cb(status);
        }
      });
    },
    async getStatus() {
      return Call.ByName("main.OverlayBindings.Status") as Promise<OverlayStatus>;
    },
    async closeGearPanel(restoreFocus: boolean) {
      await Call.ByName("main.OverlayBindings.CloseGearPanel", restoreFocus);
    },
  };
}
