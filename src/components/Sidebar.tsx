import { useEffect, useState } from "react";
import { RuntimeService, type RuntimeStatus } from "../mygo";
import { t, useT } from "../lib/i18n";
import { Icon, type IconName } from "./Icon";
import { BrandMark } from "./BrandMark";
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

export interface NavItem {
  id: PageId;
  label: string;
  icon: IconName;
}

export const NAV_GROUPS: { label: string; items: NavItem[] }[] = [
  {
    label: "控制台",
    items: [
      { id: "dashboard", label: "总览", icon: "dashboard" },
      { id: "nodes", label: "节点", icon: "globe" },
      { id: "groups", label: "代理组", icon: "layers" },
      { id: "strategies", label: "路由策略", icon: "route" },
      { id: "rulesets", label: "规则集", icon: "database" },
      { id: "connections", label: "活动连接", icon: "server" },
    ],
  },
  {
    label: "调试工具",
    items: [
      { id: "logs", label: "日志", icon: "terminal" },
      { id: "rewrite", label: "响应改写", icon: "zap" },
      { id: "diagnostics", label: "网络诊断", icon: "activity" },
    ],
  },
  {
    label: "系统",
    items: [{ id: "settings", label: "设置", icon: "sliders" }],
  },
];

export const NAV_ITEMS: NavItem[] = NAV_GROUPS.flatMap((g) => g.items);

export function isMacPlatform() {
  if (typeof navigator === "undefined") return false;
  const platform = navigator.platform || navigator.userAgent || "";
  return /Mac|iPod|iPhone|iPad/i.test(platform);
}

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

export function Sidebar({
  page,
  onNavigate,
  onOpenPalette,
}: {
  page: PageId;
  onNavigate: (p: PageId) => void;
  onOpenPalette?: () => void;
}) {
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
  const shortcut = isMacPlatform() ? "⌘K" : "Ctrl K";
  return (
    <aside className="sidebar-surface flex w-[var(--sidebar-width)] shrink-0 flex-col gap-3.5 border-r border-line px-3 py-4">
      <div className="flex items-center gap-2.5 px-1.5">
        <BrandMark className="size-9" iconClassName="size-5" />
        <div className="min-w-0">
          <div className="text-[16px] leading-tight font-semibold tracking-[-0.02em] text-fg">skate</div>
          <div className="mt-0.5 text-[11px] leading-tight text-faint">{t("本地代理控制台")}</div>
        </div>
      </div>

      {onOpenPalette && (
        <button
          type="button"
          onClick={onOpenPalette}
          title={t("跳转页面…")}
          className="group flex h-8 items-center gap-2 rounded-lg border border-line bg-panel-2/50 px-2.5 text-[12px] text-muted transition-[border-color,background-color,color] duration-150 hover:border-line-strong hover:bg-panel-2 hover:text-fg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60"
        >
          <Icon name="search" className="size-3.5 shrink-0 text-faint transition-colors group-hover:text-muted" />
          <span className="min-w-0 flex-1 truncate text-left">{t("跳转页面…")}</span>
          <kbd className="kbd">{shortcut}</kbd>
        </button>
      )}

      <nav className="min-h-0 flex-1 space-y-4 overflow-y-auto py-0.5" aria-label={t("主导航")}>
        {NAV_GROUPS.map((group) => (
          <div key={group.label}>
            <div className="mb-1 px-2.5 text-[10px] font-semibold tracking-[0.08em] text-faint">
              {t(group.label)}
            </div>
            <div className="flex flex-col gap-0.5">
              {group.items.map((it) => {
                const active = page === it.id;
                return (
                  <button
                    key={it.id}
                    type="button"
                    onClick={() => onNavigate(it.id)}
                    aria-current={active ? "page" : undefined}
                    className={cn(
                      "group relative flex w-full items-center gap-2.5 rounded-lg px-2.5 py-[7px] text-left text-[13px] transition-[background-color,color] duration-150 outline-none focus-visible:ring-2 focus-visible:ring-accent/60",
                      active
                        ? "bg-accent/10 font-medium text-fg"
                        : "text-muted hover:bg-panel-2/80 hover:text-fg",
                    )}
                  >
                    {active && (
                      <span
                        className="absolute top-1/2 left-0 h-4 w-[3px] -translate-y-1/2 rounded-full"
                        style={{
                          backgroundImage: "linear-gradient(180deg, var(--color-accent), var(--color-cyan))",
                        }}
                      />
                    )}
                    <Icon
                      name={it.icon}
                      className={cn(
                        "size-4 shrink-0 transition-colors",
                        active ? "text-accent" : "text-faint group-hover:text-fg",
                      )}
                    />
                    <span className="truncate">{t(it.label)}</span>
                  </button>
                );
              })}
            </div>
          </div>
        ))}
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
        className="relative rounded-xl border border-line bg-panel-2/50 p-3 text-left transition-[border-color,background-color] duration-150 hover:border-accent/35 hover:bg-panel-2/80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60"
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
            <span className="ml-auto font-mono text-[11px] text-muted tabular-nums">:{status.mixedPort}</span>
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
            className="animate-pop-in pointer-events-none absolute bottom-full left-0 z-50 mb-2 w-64 rounded-xl border border-line-strong/80 bg-panel/95 p-3 text-left shadow-pop backdrop-blur-xl"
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
