import { create } from "zustand";

export type Theme = "system" | "light" | "dark";

const STORAGE_KEY = "skate.theme";

function readTheme(): Theme {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (raw === "light" || raw === "dark" || raw === "system") return raw;
  } catch {
    // Storage unavailable (SSR / locked-down webview).
  }
  return "system";
}

/** Apply the theme by overriding the root color-scheme; tokens resolve with light-dark(). */
export function applyTheme(theme: Theme) {
  const root = document.documentElement;
  if (theme === "system") {
    root.style.removeProperty("color-scheme");
  } else {
    root.style.colorScheme = theme;
  }
}

interface ThemeState {
  theme: Theme;
  setTheme: (theme: Theme) => void;
}

export const useThemeStore = create<ThemeState>((set) => ({
  theme: readTheme(),
  setTheme: (theme) => {
    applyTheme(theme);
    try {
      localStorage.setItem(STORAGE_KEY, theme);
    } catch {
      // Ignore persistence failures.
    }
    set({ theme });
  },
}));

applyTheme(readTheme());
