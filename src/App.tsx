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
import { Rewrite } from "./pages/Rewrite";
import { Diagnostics } from "./pages/Diagnostics";
import { UpdateNotice } from "./components/UpdateNotice";
import { useInitI18n, useT } from "./lib/i18n";
import { autoCheckUpdate } from "./lib/update";

export function App() {
  useInitI18n();
  useT();
  const [page, setPage] = useState<PageId>("dashboard");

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
            {page === "rewrite" && <Rewrite />}
            {page === "diagnostics" && <Diagnostics />}
            {page === "settings" && <Settings />}
          </div>
        </main>
      </div>
      <UpdateNotice />
    </ConfirmProvider>
  );
}
