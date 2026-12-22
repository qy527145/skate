import { useEffect, useState } from "react";
import { Sidebar, type PageId } from "./components/Sidebar";
import { ConfirmProvider } from "./components/Confirm";
import { Dashboard } from "./pages/Dashboard";
import { Nodes } from "./pages/Nodes";
import { Groups } from "./pages/Groups";
import { Strategies } from "./pages/Strategies";
import { Settings } from "./pages/Settings";
import { RuleSets } from "./pages/RuleSets";
import { Connections } from "./pages/Connections";
import { Diagnostics } from "./pages/Diagnostics";
import { useInitI18n, useT } from "./lib/i18n";

export function App() {
  useInitI18n();
  useT();
  const [page, setPage] = useState<PageId>("dashboard");

  // Suppress the webview's native context menu (Back/Refresh/Print/Inspect…)
  // everywhere except editable fields and selected text, where copy/paste
  // still matters. Components with their own menu call preventDefault first.
  useEffect(() => {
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
      <div className="flex h-dvh w-screen">
        <Sidebar page={page} onNavigate={setPage} />
        <main className="min-w-0 flex-1 overflow-y-auto">
          <div key={page} className="animate-fade-up min-h-full">
            {page === "dashboard" && <Dashboard onNavigate={setPage} />}
            {page === "nodes" && <Nodes />}
            {page === "groups" && <Groups />}
            {page === "strategies" && <Strategies onNavigate={setPage} />}
            {page === "rulesets" && <RuleSets />}
            {page === "connections" && <Connections />}
            {page === "diagnostics" && <Diagnostics />}
            {page === "settings" && <Settings />}
          </div>
        </main>
      </div>
    </ConfirmProvider>
  );
}
