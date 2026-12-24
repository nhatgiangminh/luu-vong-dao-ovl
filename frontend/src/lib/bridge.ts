import { Call, Events } from "@wailsio/runtime";

export interface TooltipPayload {
  title: string;
  subtitle: string;
  sourceBadge?: string;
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
  statId?: string;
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
  smartDefault?: boolean;
}

export interface GearCheckPayload {
  league?: string;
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
  rateLimitRetrySeconds?: number;
  capturedAt: string;
}

export interface TradeLeague {
  id: string;
  text: string;
  realm?: string;
}

export interface OverlayStatus {
  paused: boolean;
  unifiedHotkey: string;
  quickCheckHotkey?: string;
  groundCheckHotkey?: string;
  league: string;
  leagues?: TradeLeague[];
  displayCurrency: "auto" | "chaos" | "exalted" | "divine";
  modTolerancePercent: number;
  modToleranceMode: "min" | "symmetric";
  smartPreselectMods?: boolean;
  catalogRefreshMinutes: number;
  catalogEntries: number;
  catalogSource?: string;
  catalogUpdatedAt?: string;
  tradeStatsCount?: number;
  tradeItemsCount?: number;
  tradeUpdatedAt?: string;
  tradeSessionRequired?: boolean;
  configPath: string;
}

export interface SettingsUpdate {
  unifiedHotkey: string;
  quickCheckHotkey: string;
  groundCheckHotkey?: string;
  league: string;
  modTolerancePercent: number;
  modToleranceMode: "min" | "symmetric";
  smartPreselectMods?: boolean;
  displayCurrency: "auto" | "chaos" | "exalted" | "divine";
  catalogRefreshMinutes: number;
}

export interface BoundFilter {
  min?: number;
  max?: number;
}

export interface StatFilterInput {
  statId?: string;
  kind?: GearModFilter["kind"];
  text?: string;
  min?: number;
  max?: number;
}

export interface GearSearchRequest {
  league?: string;
  baseType?: string;
  matchBaseType?: boolean;
  itemClass?: string;
  gearGroup?: string;
  rarity?: string;
  itemLevel?: number;
  sockets?: number;
  corrupted?: "no" | "yes" | "any";
  totalDPS?: BoundFilter;
  physicalDPS?: BoundFilter;
  elementalDPS?: BoundFilter;
  armour?: BoundFilter;
  evasion?: BoundFilter;
  energyShield?: BoundFilter;
  stats?: StatFilterInput[];
}

export interface SecondaryValuation {
  source: string;
  priceText: string;
  confidence?: number;
  note?: string;
}

export interface SummaryListing {
  pricePrimary: string;
  originalPrice?: string;
  age: string;
  instantBuyout: boolean;
  account?: string;
  itemLevel?: number;
  corrupted?: boolean;
}

export interface ListingSummary {
  searchId: string;
  searchUrl: string;
  league: string;
  totalMatches: number;
  fetchedCount: number;
  unconvertedCount?: number;
  trimmedOutliers: number;
  instantBuyoutOnly: boolean;
  cached?: boolean;
  medianPrice?: string;
  medianSecondary?: string;
  percentileBand?: string;
  currency?: string;
  listings: SummaryListing[];
  skippedMods?: string[];
  secondaryEstimate?: SecondaryValuation;
}

export interface OverlayBridge {
  onTooltipUpdate(cb: (payload: TooltipPayload) => void): () => void;
  onTooltipHide(cb: () => void): () => void;
  onGearUpdate(cb: (payload: GearCheckPayload) => void): () => void;
  onGearHide(cb: () => void): () => void;
  onStatusUpdate(cb: (status: OverlayStatus) => void): () => void;
  getStatus(): Promise<OverlayStatus>;
  closeGearPanel(restoreFocus: boolean): Promise<void>;
  openTradeBrowser(): Promise<void>;
  syncTradeMetadata(): Promise<void>;
  refreshCatalog(): Promise<void>;
  setHotkeySuspended(suspended: boolean): Promise<void>;
  updateSettings(update: SettingsUpdate): Promise<OverlayStatus>;
  searchGear(req: GearSearchRequest): Promise<ListingSummary>;
  openTradeWebURL(url: string): Promise<void>;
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
    async openTradeBrowser() {
      await Call.ByName("main.OverlayBindings.OpenTradeBrowser");
    },
    async syncTradeMetadata() {
      await Call.ByName("main.OverlayBindings.SyncTradeMetadata");
    },
    async refreshCatalog() {
      await Call.ByName("main.OverlayBindings.RefreshCatalog");
    },
    async setHotkeySuspended(suspended: boolean) {
      await Call.ByName("main.OverlayBindings.SetHotkeySuspended", suspended);
    },
    async updateSettings(update: SettingsUpdate) {
      return Call.ByName(
        "main.OverlayBindings.UpdateSettings",
        update
      ) as Promise<OverlayStatus>;
    },
    async searchGear(req: GearSearchRequest) {
      return Call.ByName(
        "main.OverlayBindings.SearchGear",
        req
      ) as Promise<ListingSummary>;
    },
    async openTradeWebURL(url: string) {
      await Call.ByName("main.OverlayBindings.OpenTradeWebURL", url);
    },
  };
}
