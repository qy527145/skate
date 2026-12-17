import { useState } from "react";
import { Sidebar, type PageId } from "./components/Sidebar";
import { Dashboard } from "./pages/Dashboard";
import { Nodes } from "./pages/Nodes";
import { Strategies } from "./pages/Strategies";
import { Settings } from "./pages/Settings";
import { useInitI18n, useT } from "./lib/i18n";

const pages: Record<PageId, () => React.ReactElement> = {
  dashboard: Dashboard,
  nodes: Nodes,
  strategies: Strategies,
  settings: Settings,
};

export function App() {
  useInitI18n();
  useT();
  const [page, setPage] = useState<PageId>("dashboard");
  const Page = pages[page];
  return (
    <div className="flex h-screen w-screen">
      <Sidebar page={page} onNavigate={setPage} />
      <main className="min-w-0 flex-1 overflow-y-auto">
        <Page />
      </main>
    </div>
  );
}
