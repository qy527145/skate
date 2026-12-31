import { useCallback, useEffect, useRef, useState } from "react";
import { Sidebar, type PageId } from "./components/Sidebar";
import { ConfirmProvider } from "./components/Confirm";
import { Dashboard } from "./pages/Dashboard";
import { Nodes } from "./pages/Nodes";
import { Groups } from "./pages/Groups";
import { Strategies } from "./pages/Strategies";
import { Settings } from "./pages/Settings";
import { RuleSets } from "./pages/RuleSets";
import { Connections } from "./pages/Connections";
import { Rewrite } from "./pages/Rewrite";
import { Diagnostics } from "./pages/Diagnostics";
import { Logs } from "./pages/Logs";
import { UpdateNotice } from "./components/UpdateNotice";
import { CommandPalette } from "./components/CommandPalette";
import { BrandMark } from "./components/BrandMark";
import { useInitI18n, useT } from "./lib/i18n";
import { autoCheckUpdate } from "./lib/update";
import { isDesktopRuntime, onUnauthorized } from "./lib/rpc";
import { AuthPage } from "./pages/AuthPage";
import { AuthService } from "./lib/auth";
import { useI18nStore } from "./lib/i18n";

/** The authenticated console shell shared by desktop and web. */
function Shell() {
  useInitI18n();
  useT();
  const [page, setPage] = useState<PageId>("dashboard");
  const [settingsSection, setSettingsSection] = useState<string | null>(null);
  const [paletteOpen, setPaletteOpen] = useState(false);
  const mainRef = useRef<HTMLElement>(null);
  const navigate = (next: PageId, section?: string) => {
    setSettingsSection(next === "settings" ? (section ?? null) : null);
    setPage(next);
  };

  // Each page starts at the top instead of inheriting the previous scroll offset.
  useEffect(() => {
    mainRef.current?.scrollTo({ top: 0 });
  }, [page]);

  // Cmd/Ctrl+K opens the quick page switcher unless another overlay owns focus.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((open) => {
          if (open) return false;
          if (document.documentElement.classList.contains("overlay-open")) return false;
          return true;
        });
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  // Check for a new release once the window is up, so the check does not
  // compete with the proxy starting and the first data load.
  useEffect(() => {
    const timer = window.setTimeout(() => void autoCheckUpdate(), 1500);
    return () => window.clearTimeout(timer);
  }, []);

  // Suppress the webview's native context menu (Back/Refresh/Print/Inspect…)
  // everywhere except editable fields and selected text, where copy/paste
  // still matters. Components with their own menu call preventDefault first.
  useEffect(() => {
    if (!isDesktopRuntime()) return;
    const handler = (e: MouseEvent) => {
      if (e.defaultPrevented) return;
      const target = e.target as HTMLElement | null;
      if (
        target &&
        (target.closest("input, textarea, select, [contenteditable='true'], [contenteditable='']") ||
          window.getSelection()?.toString())
      ) {
        return;
      }
      e.preventDefault();
    };
    document.addEventListener("contextmenu", handler);
    return () => document.removeEventListener("contextmenu", handler);
  }, []);
  return (
    <ConfirmProvider>
      <div className="flex h-dvh w-screen overflow-hidden">
        <Sidebar page={page} onNavigate={(p) => navigate(p)} onOpenPalette={() => setPaletteOpen(true)} />
        <main ref={mainRef} className="min-w-0 flex-1 overflow-y-auto">
          <div key={page} className="animate-fade-up min-h-full">
            {page === "dashboard" && <Dashboard onNavigate={(p) => navigate(p)} />}
            {page === "nodes" && <Nodes />}
            {page === "groups" && <Groups />}
            {page === "strategies" && <Strategies onNavigate={(p) => navigate(p)} />}
            {page === "rulesets" && <RuleSets />}
            {page === "connections" && <Connections onNavigate={navigate} />}
            {page === "logs" && <Logs />}
            {page === "rewrite" && <Rewrite />}
            {page === "diagnostics" && <Diagnostics />}
            {page === "settings" && (
              <Settings initialSection={settingsSection} onNavigate={(p) => navigate(p)} />
            )}
          </div>
        </main>
      </div>
      <UpdateNotice />
      <CommandPalette
        open={paletteOpen}
        current={page}
        onClose={() => setPaletteOpen(false)}
        onNavigate={(p) => navigate(p)}
      />
    </ConfirmProvider>
  );
}

type GateState = "checking" | "setup" | "login" | "ready" | "unreachable";

function Splash({ error, onRetry }: { error?: string; onRetry?: () => void }) {
  return (
    <div className="grid h-dvh w-screen place-items-center bg-bg px-6 text-fg">
      <div className="w-full max-w-[320px] text-center">
        <BrandMark className="mx-auto size-12" iconClassName="size-6" />
        <div className="mt-4 text-[16px] font-semibold tracking-tight">skate</div>
        {error ? (
          <>
            <p className="mt-2 text-[12px] leading-relaxed text-danger">{error}</p>
            {onRetry && (
              <button
                type="button"
                onClick={onRetry}
                className="mt-4 inline-flex h-9 items-center justify-center rounded-xl border border-line-strong bg-panel px-4 text-[13px] text-fg transition-colors hover:border-accent/45"
              >
                重试
              </button>
            )}
          </>
        ) : (
          <div className="mt-4 flex items-center justify-center gap-2 text-[12px] text-muted">
            <span aria-hidden="true" className="size-3.5 animate-spin rounded-full border-2 border-line-strong border-t-accent" />
            正在连接…
          </div>
        )}
      </div>
    </div>
  );
}

/**
 * Web-only login gate: first run asks to set an admin password, otherwise
 * requires signing in. Unauthorized RPC responses bounce back to login.
 */
function WebGate() {
  const [state, setState] = useState<GateState>("checking");
  const [error, setError] = useState("");

  const refresh = useCallback(async () => {
    try {
      const st = await AuthService.status();
      if (st.language === "en" || st.language === "zh") {
        useI18nStore.getState().setLang(st.language);
      }
      setState(!st.configured ? "setup" : st.authenticated ? "ready" : "login");
    } catch (e) {
      setError(e instanceof Error ? e.message : "无法连接服务端");
      setState("unreachable");
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    onUnauthorized(() => void refresh());
    return () => onUnauthorized(null);
  }, [refresh]);

  if (state === "ready") return <Shell />;
  if (state === "setup" || state === "login") {
    return <AuthPage mode={state} onAuthenticated={() => void refresh()} />;
  }
  if (state === "unreachable") {
    return <Splash error={error} onRetry={() => void refresh()} />;
  }
  return <Splash />;
}

export function App() {
  return isDesktopRuntime() ? <Shell /> : <WebGate />;
}
