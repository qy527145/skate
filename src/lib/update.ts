import { Channel } from "./rpc";
import { create } from "zustand";
import { SettingsService, UpdateService, type UpdateCheck, type UpdateProgress, type UpdateStatus } from "../mygo";
import { errorMessage } from "./format";

/** Download progress in percent, or null while the size is unknown. */
export function updatePercent(progress: { downloaded: number; total: number } | null): number | null {
  if (!progress || progress.total <= 0) return null;
  return Math.min(100, Math.round((progress.downloaded / progress.total) * 100));
}

/** Where the updater is in its lifecycle. */
export type UpdatePhase = "idle" | "checking" | "available" | "downloading" | "installing" | "restarting" | "error";

const DISMISS_KEY = "skate.update.dismissed";

function readDismissed(): string {
  try {
    return localStorage.getItem(DISMISS_KEY) || "";
  } catch {
    return "";
  }
}

interface UpdateState {
  /** Null until Status() answered once. */
  status: UpdateStatus | null;
  phase: UpdatePhase;
  /** The last check's answer; kept while installing so the UI can name the version. */
  info: UpdateCheck | null;
  progress: { downloaded: number; total: number } | null;
  error: string | null;
  /** Version the user put off, kept across launches. */
  dismissed: string;

  loadStatus: () => Promise<void>;
  /** Checks for updates. Manual checks surface errors; automatic ones stay quiet. */
  check: (manual?: boolean) => Promise<void>;
  /** Downloads, installs and relaunches. */
  install: () => Promise<void>;
  /** Hides this version's notice until a newer one appears. */
  dismiss: () => void;
  setAutoCheck: (on: boolean) => Promise<void>;
  setAccel: (on: boolean) => Promise<void>;
  setUseProxy: (on: boolean) => Promise<void>;
}

let autoChecked = false;

export const useUpdateStore = create<UpdateState>((set, get) => ({
  status: null,
  phase: "idle",
  info: null,
  progress: null,
  error: null,
  dismissed: readDismissed(),

  loadStatus: async () => {
    try {
      set({ status: await UpdateService.status() });
    } catch {
      // A build without the updater simply has no status.
    }
  },

  check: async (manual = false) => {
    const { phase } = get();
    if (phase === "checking" || phase === "downloading" || phase === "installing" || phase === "restarting") {
      return;
    }
    set({ phase: "checking", error: null, progress: null });
    try {
      const info = await UpdateService.check();
      set({ info });
      if (!info.enabled) {
        set({ phase: "idle" });
        return;
      }
      if (info.hasUpdate && info.version && info.version !== get().dismissed) {
        set({ phase: "available" });
      } else {
        set({ phase: "idle" });
      }
    } catch (e) {
      if (manual) {
        set({ phase: "error", error: errorMessage(e) });
      } else {
        // The launch check stays silent: a blocked network is not the
        // user's problem until they ask for an update.
        set({ phase: "idle" });
      }
    }
  },

  install: async () => {
    const { info, phase } = get();
    if (!info?.hasUpdate || phase === "downloading" || phase === "installing" || phase === "restarting") {
      return;
    }
    const channel = new Channel<UpdateProgress>();
    set({ phase: "downloading", progress: { downloaded: 0, total: 0 }, error: null });
    const call = UpdateService.install(channel).catch((e: unknown) => {
      set({ phase: "error", error: errorMessage(e) });
    });
    try {
      for await (const p of channel) {
        if (p.phase === "downloading") {
          set({ phase: "downloading", progress: { downloaded: p.downloaded ?? 0, total: p.total ?? 0 } });
        } else if (p.phase === "installing") {
          set({ phase: "installing" });
        } else if (p.phase === "restarting") {
          set({ phase: "restarting" });
        }
      }
    } catch {
      // Channel closed by the relaunch or a failed call.
    }
    await call;
  },

  dismiss: () => {
    const version = get().info?.version ?? "";
    try {
      if (version) localStorage.setItem(DISMISS_KEY, version);
    } catch {
      // localStorage may be unavailable; dismissing still hides it now.
    }
    set({ dismissed: version, phase: "idle" });
  },

  setAutoCheck: async (on) => {
    await SettingsService.set("updateAutoCheck", on ? "1" : "0");
    set((s) => ({ status: s.status ? { ...s.status, autoCheck: on } : s.status }));
  },

  setAccel: async (on) => {
    await SettingsService.set("updateAccel", on ? "1" : "0");
    set((s) => ({ status: s.status ? { ...s.status, accel: on } : s.status }));
  },

  setUseProxy: async (on) => {
    await SettingsService.set("updateUseProxy", on ? "1" : "0");
    set((s) => ({ status: s.status ? { ...s.status, useProxy: on } : s.status }));
  },
}));

/**
 * Runs the launch check once: only in a real build, only when the user left
 * automatic checks on. Safe to call from an effect on every mount.
 */
export async function autoCheckUpdate(): Promise<void> {
  if (autoChecked) return;
  autoChecked = true;
  const store = useUpdateStore.getState();
  await store.loadStatus();
  const status = useUpdateStore.getState().status;
  if (status?.enabled && status.autoCheck) {
    await useUpdateStore.getState().check(false);
  }
}
