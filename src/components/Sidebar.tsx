import { useEffect, useState } from "react";
import { RuntimeService, type RuntimeStatus } from "../mygo";
import { t, useT } from "../lib/i18n";
import { Icon, type IconName } from "./Icon";
import { cn } from "./ui";
import { formatTime } from "../lib/format";

export type PageId =
  | "dashboard"
  | "nodes"
  | "groups"
  | "strategies"
  | "rulesets"
  | "connections"
  | "logs"
  | "rewrite"
  | "diagnostics"
  | "settings";

const items: { id: PageId; label: string; icon: IconName }[] = [
  { id: "dashboard", label: "总览", icon: "dashboard" },
  { id: "nodes", label: "节点", icon: "globe" },
  { id: "groups", label: "代理组", icon: "layers" },
  { id: "strategies", label: "路由策略", icon: "route" },
  { id: "rulesets", label: "规则集", icon: "database" },
  { id: "connections", label: "活动连接", icon: "server" },
  { id: "logs", label: "日志", icon: "terminal" },
  { id: "rewrite", label: "响应改写", icon: "zap" },
  { id: "diagnostics", label: "网络诊断", icon: "activity" },
  { id: "settings", label: "设置", icon: "sliders" },
];

function useSidebarStatus() {
  const [status, setStatus] = useState<RuntimeStatus | null>(null);
  useEffect(() => {
    let alive = true;
    const load = () => {
      RuntimeService.status()
        .then((s) => {
          if (alive) setStatus(s);
        })
        .catch(() => {});
    };
    void load();
    const timer = window.setInterval(load, 4000);
    return () => {
      alive = false;
      window.clearInterval(timer);
    };
  }, []);
  return status;
}

export function Sidebar({ page, onNavigate }: { page: PageId; onNavigate: (p: PageId) => void }) {
  useT();
  const status = useSidebarStatus();
  const running = !!status?.running;
  const [kernelDetailOpen, setKernelDetailOpen] = useState(false);
  const kernelLine = status?.kernel
    ? `${status.kernel}${status.kernelVersion ? ` ${status.kernelVersion}` : ""}`
    : "—";
  const phaseLabel = status?.phase === "probing" ? t("测试中") : running ? t("运行中") : t("未运行");
  const kernelRows: [string, string, boolean][] = [
    [t("状态"), phaseLabel, false],
    [t("内核"), status?.kernel || "—", true],
    [t("版本"), status?.kernelVersion || "—", true],
    [t("混合端口"), status?.mixedPort ? String(status.mixedPort) : "—", true],
    [t("测速端口"), running && status?.probePort ? String(status.probePort) : "—", true],
    [t("启动时间"), running ? formatTime(status?.startedAt) || "—" : "—", true],
  ];
  return (
    <aside className="flex w-[216px] shrink-0 flex-col gap-5 border-r border-line bg-panel px-3 py-5">
      <div className="flex items-center gap-3 px-1.5">
        <span className="grid size-9 shrink-0 place-items-center overflow-hidden rounded-xl bg-gradient-to-br from-accent to-cyan text-white shadow-[0_8px_22px_-8px_var(--color-accent)]">
          <svg viewBox="0 0 24 24" className="size-5" fill="none" stroke="currentColor" strokeWidth="2.2" strokeLinecap="round">
            <path d="M4 16c3-1 5-5 8-5s5 4 8 3" />
            <path d="M4 9c3-1 5-5 8-5s5 4 8 3" opacity=".55" />
          </svg>
        </span>
        <div className="min-w-0">
          <div className="text-[16px] leading-tight font-semibold tracking-tight text-fg">skate</div>
          <div className="mt-0.5 text-[11px] leading-tight text-faint">{t("本地代理控制台")}</div>
        </div>
      </div>

      <nav className="flex flex-col gap-0.5" aria-label={t("主导航")}>
        {items.map((it) => {
          const active = page === it.id;
          return (
            <button
              key={it.id}
              type="button"
              onClick={() => onNavigate(it.id)}
              aria-current={active ? "page" : undefined}
              className={cn(
                "group relative flex items-center gap-2.5 rounded-lg px-3 py-2 text-left text-[13px] transition-colors duration-150",
                active ? "bg-accent/10 font-medium text-fg" : "text-muted hover:bg-panel-2 hover:text-fg",
              )}
            >
              {active && (
                <span className="absolute top-1/2 left-0 h-4 w-[3px] -translate-y-1/2 rounded-full bg-accent" />
              )}
              <Icon
                name={it.icon}
                className={cn(
                  "size-4 shrink-0 transition-colors",
                  active ? "text-accent" : "text-faint group-hover:text-fg",
                )}
              />
              {t(it.label)}
            </button>
          );
        })}
      </nav>

      <button
        type="button"
        onClick={() => onNavigate("dashboard")}
        title={t("前往总览")}
        onMouseEnter={() => setKernelDetailOpen(true)}
        onMouseLeave={() => setKernelDetailOpen(false)}
        onFocus={() => setKernelDetailOpen(true)}
        onBlur={() => setKernelDetailOpen(false)}
        aria-describedby={kernelDetailOpen ? "sidebar-kernel-detail" : undefined}
        className="relative mt-auto rounded-xl border border-line bg-panel-2/50 p-3 text-left transition-colors hover:border-accent/40"
      >
        <div className="flex items-center gap-2">
          <span className="relative flex size-2 shrink-0">
            {running && <span className="animate-ping-ring absolute inline-flex size-full rounded-full bg-ok" />}
            <span className={cn("relative inline-flex size-2 rounded-full", running ? "bg-ok" : "bg-faint")} />
          </span>
          <span className="text-[12px] font-medium text-fg">
            {running ? t("代理运行中") : t("代理未运行")}
          </span>
          {running && status?.mixedPort ? (
            <span className="ml-auto font-mono text-[11px] text-muted">:{status.mixedPort}</span>
          ) : null}
        </div>
        <p className="mt-1.5 flex items-center gap-1.5 text-[11px] leading-relaxed text-faint">
          <Icon name="cpu" className="size-3 shrink-0" />
          <span className="min-w-0 truncate font-mono">{kernelLine}</span>
          <Icon name="info" className="ml-auto size-3 shrink-0" />
        </p>
        {kernelDetailOpen && status && (
          <div
            id="sidebar-kernel-detail"
            role="tooltip"
            className="animate-pop-in pointer-events-none absolute bottom-full left-0 z-50 mb-2 w-64 rounded-xl border border-line-strong bg-panel p-3 text-left shadow-pop"
          >
            <p className="mb-2 text-[11px] font-semibold text-muted">{t("内核详情")}</p>
            <dl className="space-y-1.5 text-[11px]">
              {kernelRows.map(([label, value, mono]) => (
                <div key={label} className="flex items-center justify-between gap-3">
                  <dt className="shrink-0 text-muted">{label}</dt>
                  <dd className={cn("truncate text-right text-fg", mono && "font-mono tabular-nums")}>{value}</dd>
                </div>
              ))}
            </dl>
          </div>
        )}
      </button>
    </aside>
  );
}
