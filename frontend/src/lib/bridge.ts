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
  onStatusUpdate(cb: (status: OverlayStatus) => void): () => void;
  getStatus(): Promise<OverlayStatus>;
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
  };
}
