import { t, useT } from "../lib/i18n";

export type PageId = "dashboard" | "nodes" | "strategies" | "settings";

const items: { id: PageId; label: string; icon: string }[] = [
  {
    id: "dashboard",
    label: "总览",
    icon: "M4 13h6V4H4v9Zm0 7h6v-5H4v5Zm10 0h6V11h-6v9Zm0-16v5h6V4h-6Z",
  },
  {
    id: "nodes",
    label: "节点",
    icon: "M12 2a10 10 0 1 0 0 20 10 10 0 0 0 0-20Zm0 2c1.5 0 3.4 2.4 3.9 6H8.1C8.6 6.4 10.5 4 12 4Zm-3.9 8h7.8a20 20 0 0 1 0 4H8.1a20 20 0 0 1 0-4Zm-2 4H4.3a8 8 0 0 1 0-4h1.8a22 22 0 0 0 0 4Zm.7 2h1.6c.4 1.6 1 3 1.7 3.9A8 8 0 0 1 6.8 18Zm9.8 3.9c.7-.9 1.3-2.3 1.7-3.9h1.6a8 8 0 0 1-3.3 3.9Z",
  },
  {
    id: "strategies",
    label: "策略",
    icon: "M5 4h14a1 1 0 0 1 1 1v3a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V5a1 1 0 0 1 1-1Zm0 6h14a1 1 0 0 1 1 1v3a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-3a1 1 0 0 1 1-1Zm0 6h14a1 1 0 0 1 1 1v3a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1v-3a1 1 0 0 1 1-1Z",
  },
  {
    id: "settings",
    label: "设置",
    icon: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm0-6 1.2 2.4 2.7.4 1 2.5 2.4 1.2-.5 2.7 1.5 2.2-1.5 2.2.5 2.7-2.4 1.2-1 2.5-2.7.4L12 20l-1.2-2.4-2.7-.4-1-2.5-2.4-1.2.5-2.7L3.7 12l1.5-2.2-.5-2.7 2.4-1.2 1-2.5 2.7-.4L12 2Z",
  },
];

export function Sidebar({ page, onNavigate }: { page: PageId; onNavigate: (p: PageId) => void }) {
  useT();
  return (
    <aside className="flex w-52 shrink-0 flex-col gap-1 border-r border-line bg-panel px-3 py-4">
      <div className="mb-4 flex items-center gap-2 px-2">
        <span className="grid size-7 place-items-center rounded-lg bg-accent text-sm font-bold text-white">
          s
        </span>
        <span className="text-[15px] font-semibold tracking-tight">skate</span>
      </div>
      {items.map((it) => (
        <button
          key={it.id}
          type="button"
          onClick={() => onNavigate(it.id)}
          aria-current={page === it.id ? "page" : undefined}
          className={`flex items-center gap-2.5 rounded-lg px-2.5 py-2 text-left transition-colors ${
            page === it.id
              ? "bg-accent/12 font-medium text-accent"
              : "text-muted hover:bg-panel-2 hover:text-fg"
          }`}
        >
          <svg viewBox="0 0 24 24" className="size-4 shrink-0" fill="currentColor" aria-hidden="true">
            <path d={it.icon} />
          </svg>
          {t(it.label)}
        </button>
      ))}
    </aside>
  );
}
