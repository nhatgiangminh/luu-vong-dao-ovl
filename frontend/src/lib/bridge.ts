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
  kind: "explicit" | "implicit" | "enchant" | "fractured" | "desecrated" | "socketed";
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

export interface LootFilterRGBA {
  r: number;
  g: number;
  b: number;
  a: number;
}

export interface LootFilterMinimapIcon {
  enabled: boolean;
  size: number;
  color: string;
  shape: string;
}

export interface LootFilterAlertSound {
  enabled: boolean;
  id: number;
  volume: number;
  customPath?: string;
}

export interface LootFilterEconomyTier {
  id: string;
  name: string;
  minExalted: number;
  useDivineThreshold: boolean;
  minDivines?: number;
  visible: boolean;
  fontSize: number;
  textColor: LootFilterRGBA;
  borderColor: LootFilterRGBA;
  bgColor: LootFilterRGBA;
  beamColor: string;
  beamTemp?: boolean;
  minimapIcon: LootFilterMinimapIcon;
  alertSound: LootFilterAlertSound;
}

export interface LootFilterBaseSource {
  mode: "detected" | "neversink" | "custom" | "minimal";
  path?: string;
  neversinkPreset?: string;
}

export interface LootFilterCustomRule {
  id: string;
  name: string;
  enabled: boolean;
  rawBlock: string;
}

export interface LootFilterConfig {
  enabled: boolean;
  autoSync: boolean;
  themeId?: string;
  labelStartTier?: string;
  applyThemeToBase?: boolean;
  baseSource: LootFilterBaseSource;
  tiers: LootFilterEconomyTier[];
  overrides: Record<string, string>;
  disabledCategories?: string[];
  customRules: LootFilterCustomRule[];
}

export interface LootFilterStatus {
  outputPath: string;
  poe2Dir: string;
  lastExportedAt?: string;
  lastLeague?: string;
  lastBaseSource?: string;
  lastError?: string;
  tierCounts?: Record<string, number>;
}

export interface DiscoveredFilter {
  name: string;
  path: string;
  online: boolean;
  sizeBytes: number;
  modTime: string;
}

export interface NeverSinkPreset {
  id: string;
  label: string;
  fileName: string;
  cached: boolean;
  cachePath?: string;
  updatedAt?: string;
}

export interface ClassifiedItem {
  key: string;
  name: string;
  baseType?: string;
  category: string;
  categoryGroup?: string;
  isUnique: boolean;
  exaltedValue: number;
  autoTierId: string;
  effectiveTierId: string;
  pinned: boolean;
  pinnedTierId?: string;
}

export interface LootFilterBasePreviewSwatch {
  label: string;
  category: string;
  tierId?: string;
  bgColor: LootFilterRGBA;
  textColor: LootFilterRGBA;
  borderColor: LootFilterRGBA;
  beamColor?: string;
}

export interface LootFilterTheme {
  id: string;
  name: string;
  description: string;
  tiers: LootFilterEconomyTier[];
  basePreview?: LootFilterBasePreviewSwatch[];
}

export interface LootFilterState {
  league: string;
  catalogCount: number;
  exaltedPerDivine: number;
  categoryGroups?: string[];
  themes?: LootFilterTheme[];
  config: LootFilterConfig;
  status: LootFilterStatus;
  discovered: DiscoveredFilter[];
  neversinkPresets: NeverSinkPreset[];
  items: ClassifiedItem[];
}

export interface OverlayBridge {
  onTooltipUpdate(cb: (payload: TooltipPayload) => void): () => void;
  onTooltipHide(cb: () => void): () => void;
  onGearUpdate(cb: (payload: GearCheckPayload) => void): () => void;
  onGearHide(cb: () => void): () => void;
  onStatusUpdate(cb: (status: OverlayStatus) => void): () => void;
  onLootFilterUpdate?(cb: (state: LootFilterState) => void): () => void;
  getStatus(): Promise<OverlayStatus>;
  closeGearPanel(restoreFocus: boolean): Promise<void>;
  openTradeBrowser(): Promise<void>;
  syncTradeMetadata(): Promise<void>;
  refreshCatalog(): Promise<void>;
  setHotkeySuspended(suspended: boolean): Promise<void>;
  updateSettings(update: SettingsUpdate): Promise<OverlayStatus>;
  searchGear(req: GearSearchRequest): Promise<ListingSummary>;
  openTradeWebURL(url: string): Promise<void>;
  getLootFilterState?(): Promise<LootFilterState>;
  saveLootFilterConfig?(cfg: LootFilterConfig): Promise<LootFilterState>;
  downloadNeverSinkPreset?(presetID: string): Promise<LootFilterState>;
  syncLootFilter?(): Promise<LootFilterState>;
  resetLootFilterDefaults?(): Promise<LootFilterState>;
  copyText?(text: string): Promise<void>;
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
    onLootFilterUpdate(cb) {
      return Events.On("lootfilter:update", (ev) => {
        const state = unwrapEventData<LootFilterState>(ev.data);
        if (state) {
          cb(state);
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
    async getLootFilterState() {
      return Call.ByName(
        "main.OverlayBindings.GetLootFilterState"
      ) as Promise<LootFilterState>;
    },
    async saveLootFilterConfig(cfg: LootFilterConfig) {
      return Call.ByName(
        "main.OverlayBindings.SaveLootFilterConfig",
        cfg
      ) as Promise<LootFilterState>;
    },
    async downloadNeverSinkPreset(presetID: string) {
      return Call.ByName(
        "main.OverlayBindings.DownloadNeverSinkPreset",
        presetID
      ) as Promise<LootFilterState>;
    },
    async syncLootFilter() {
      return Call.ByName(
        "main.OverlayBindings.SyncLootFilter"
      ) as Promise<LootFilterState>;
    },
    async resetLootFilterDefaults() {
      return Call.ByName(
        "main.OverlayBindings.ResetLootFilterDefaults"
      ) as Promise<LootFilterState>;
    },
    async copyText(text: string) {
      await Call.ByName("main.OverlayBindings.CopyText", text);
    },
  };
}
