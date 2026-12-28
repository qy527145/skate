import { useRef, useState } from "react";
import { Icon } from "./Icon";
import { AnchoredPopover } from "./Popover";
import { Toggle } from "./Toggle";
import { Alert, Badge, Spinner, cn, ghostBtnCls } from "./ui";
import { useT } from "../lib/i18n";

function processName(path: string) {
  const parts = path.split(/[\\/]/);
  return parts[parts.length - 1] || path;
}

function scopeLabel(processes: string[], domains: string[], t: (zh: string, params?: Record<string, string | number>) => string) {
  const pCount = processes.length;
  const dCount = domains.length;
  if (pCount === 0 && dCount === 0) return t("全部应用");
  if (pCount > 0 && dCount === 0) {
    return pCount === 1
      ? t("仅 {name}", { name: processName(processes[0] ?? "") })
      : t("仅 {n} 个应用", { n: pCount });
  }
  if (pCount === 0 && dCount > 0) {
    return dCount === 1 ? t("仅 {host}", { host: domains[0] ?? "" }) : t("仅 {n} 个域名", { n: dCount });
  }
  return t("{p} 个应用 · {d} 个域名", { p: pCount, d: dCount });
}

function ScopeChip({
  icon,
  label,
  title,
  disabled,
  onRemove,
}: {
  icon: "cpu" | "globe";
  label: string;
  title?: string;
  disabled?: boolean;
  onRemove: () => void;
}) {
  const { t } = useT();
  const removeLabel = t("从抓包范围移除「{name}」", { name: label });
  return (
    <span
      title={title}
      className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-line bg-panel-2/60 py-1 pr-1 pl-2 text-[11px] text-fg"
    >
      <Icon name={icon} className="size-3 shrink-0 text-muted" />
      <span className="min-w-0 max-w-44 truncate">{label}</span>
      <button
        type="button"
        aria-label={removeLabel}
        title={removeLabel}
        disabled={disabled}
        onClick={onRemove}
        className="grid size-4 shrink-0 place-items-center rounded text-faint transition-colors hover:bg-panel-3 hover:text-fg disabled:cursor-not-allowed disabled:opacity-40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60"
      >
        <Icon name="x" className="size-2.5" />
      </button>
    </span>
  );
}

/**
 * CaptureScopeMenu is the toolbar's capture control: it shows at a glance
 * whether capture is on and what it covers, and opens a compact panel to
 * toggle capture, clear the scope, or remove individual include entries.
 */
export function CaptureScopeMenu({
  enabled,
  active,
  warning,
  processes,
  domains,
  excludeCount,
  ca,
  busy,
  onToggle,
  onClearScope,
  onRemoveProcess,
  onRemoveDomain,
  onOpenSettings,
}: {
  enabled: boolean;
  active: boolean;
  warning?: string;
  processes: string[];
  domains: string[];
  excludeCount: number;
  ca?: { supported: boolean; certExists: boolean; trusted: boolean } | null;
  busy?: boolean;
  onToggle: () => void;
  onClearScope: () => void;
  onRemoveProcess: (name: string) => void;
  onRemoveDomain: (domain: string) => void;
  onOpenSettings?: () => void;
}) {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const anchorRef = useRef<HTMLButtonElement>(null);
  const scopeAll = processes.length === 0 && domains.length === 0;
  const summary = scopeLabel(processes, domains, t);

  return (
    <>
      <button
        ref={anchorRef}
        type="button"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-label={t("查看和调整抓包范围")}
        title={t("查看和调整抓包范围")}
        onClick={() => setOpen((o) => !o)}
        className={cn(
          "inline-flex h-8 items-center gap-2 rounded-lg border px-2.5 text-[12px] font-medium transition-[background-color,border-color,color] duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-bg",
          enabled
            ? active
              ? "border-warn/35 bg-warn/8 text-warn hover:bg-warn/12"
              : "border-warn/45 bg-warn/10 text-warn hover:bg-warn/15"
            : "border-line bg-panel text-muted hover:border-accent/35 hover:text-fg",
        )}
      >
        {busy ? (
          <Spinner className="size-3.5" />
        ) : (
          <Icon name={enabled ? "search" : "eyeOff"} className="size-3.5 shrink-0" />
        )}
        {enabled ? (
          <span className="flex min-w-0 items-center gap-1.5">
            <span className="relative flex size-1.5 shrink-0">
              {active && (
                <span className="animate-ping-ring absolute inline-flex size-full rounded-full bg-warn" />
              )}
              <span className="relative inline-flex size-1.5 rounded-full bg-current" />
            </span>
            <span className="whitespace-nowrap">{active ? t("抓包中") : t("抓包未生效")}</span>
            <span className="h-3 w-px bg-current/25" aria-hidden="true" />
            <span className="max-w-40 truncate text-fg/85" title={summary}>
              {summary}
            </span>
          </span>
        ) : (
          <span className="whitespace-nowrap">{t("抓包已关闭")}</span>
        )}
        <Icon
          name="chevronDown"
          className={cn("size-3 shrink-0 opacity-70 transition-transform duration-150", open && "rotate-180")}
        />
      </button>
      <AnchoredPopover
        anchorRef={anchorRef}
        open={open}
        onClose={() => setOpen(false)}
        width={344}
        align="end"
        role="dialog"
        ariaLabel={t("抓包范围")}
      >
        <div className="p-1.5">
          <div className="flex items-start gap-2.5 px-2.5 pt-2 pb-2">
            <span className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-lg border border-warn/35 bg-warn/10 text-warn">
              <Icon name="search" className="size-4" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="text-[13px] font-semibold tracking-tight text-fg">{t("抓包范围")}</div>
              <p className="mt-0.5 text-pretty text-[11px] leading-relaxed text-muted">
                {t("决定哪些应用的 TCP 流量先经过 mitmproxy 解密，再回到 skate 按策略路由。")}
              </p>
            </div>
          </div>
          <div className="mx-2 h-px bg-line" />

          <div className="flex items-start justify-between gap-3 px-2.5 py-3">
            <div className="min-w-0">
              <div className="text-[12px] font-medium text-fg">{t("启用抓包")}</div>
              <p className="mt-0.5 text-pretty text-[11px] leading-relaxed text-muted">
                {enabled
                  ? active
                    ? t("正在捕获命中范围的连接；请求可在 mitmweb 中查看。")
                    : warning || t("mitmproxy 未就绪，当前流量回落到默认路由。")
                  : t("开启后只处理命中范围的连接，其他流量照常转发。")}
              </p>
            </div>
            <Toggle
              checked={enabled}
              disabled={busy}
              onChange={onToggle}
              label={t("启用抓包")}
              size="sm"
            />
          </div>
          {enabled && !active && (
            <div className="mx-2.5 mb-2">
              <Alert tone="warn">
                {warning || t("抓包端口未启动，已回落到默认路由。")}
              </Alert>
            </div>
          )}
          {enabled && ca?.supported && (!ca.certExists || !ca.trusted) && (
            <div className="mx-2.5 mb-2 flex items-start gap-2 rounded-lg border border-warn/30 bg-warn/8 px-2.5 py-2 text-[11px] leading-relaxed text-warn">
              <Icon name="alert" className="mt-0.5 size-3.5 shrink-0" />
              <span className="min-w-0 flex-1">
                {!ca.certExists
                  ? t("HTTPS 解密需要 mitmproxy CA 证书；启动一次抓包后会生成，再到设置里安装并信任。")
                  : t("mitmproxy CA 证书尚未受信任，HTTPS 请求会解密失败；可在设置 → 抓包中安装信任。")}
              </span>
            </div>
          )}

          <div className="mx-2 h-px bg-line" />
          <div className="px-2.5 py-3">
            <div className="mb-2 flex items-center justify-between gap-2">
              <span className="text-[11px] font-medium tracking-wide text-faint">{t("当前范围")}</span>
              {!scopeAll && (
                <button
                  type="button"
                  disabled={busy}
                  onClick={onClearScope}
                  className={cn(ghostBtnCls, "h-6 px-2 text-[11px]")}
                >
                  <Icon name="layers" className="size-3" />
                  {t("抓全部应用")}
                </button>
              )}
            </div>
            {scopeAll ? (
              <div className="flex items-start gap-2.5 rounded-xl border border-line bg-panel-2/40 px-3 py-2.5">
                <span className="mt-0.5 grid size-6 shrink-0 place-items-center rounded-md border border-line bg-panel text-muted">
                  <Icon name="layers" className="size-3.5" />
                </span>
                <div className="min-w-0">
                  <div className="flex items-center gap-1.5 text-[12px] font-medium text-fg">
                    {t("全部应用")}
                    <Badge tone="neutral" className="rounded-md px-1.5 py-0 text-[10px]">
                      {t("默认")}
                    </Badge>
                  </div>
                  <p className="mt-1 text-pretty text-[11px] leading-relaxed text-muted">
                    {t("所有应用的 TCP 流量都会经过 mitmproxy。想缩小范围时，在列表任意行点「抓包」即可一键仅抓某个应用或域名。")}
                  </p>
                </div>
              </div>
            ) : (
              <div className="rounded-xl border border-line bg-panel-2/40 px-3 py-2.5">
                <div className="flex flex-wrap gap-1.5">
                  {processes.map((name) => (
                    <ScopeChip
                      key={`proc:${name}`}
                      icon="cpu"
                      label={processName(name)}
                      title={name}
                      disabled={busy}
                      onRemove={() => onRemoveProcess(name)}
                    />
                  ))}
                  {domains.map((domain) => (
                    <ScopeChip
                      key={`domain:${domain}`}
                      icon="globe"
                      label={domain}
                      disabled={busy}
                      onRemove={() => onRemoveDomain(domain)}
                    />
                  ))}
                </div>
                <p className="mt-2 text-pretty text-[11px] leading-relaxed text-muted">
                  {t("只有命中这些应用或域名的 TCP 连接会经过 mitmproxy。移除全部后会恢复为抓取全部应用。")}
                </p>
              </div>
            )}
          </div>

          <div className="mx-2 h-px bg-line" />
          <div className="flex items-start justify-between gap-2 px-2.5 py-2.5">
            <div className="min-w-0">
              <div className="text-[11px] font-medium text-muted">
                {t("已排除 {n} 项", { n: excludeCount })}
              </div>
              <p className="mt-0.5 text-pretty text-[11px] leading-relaxed text-faint">
                {t("被排除的应用、域名与 IP 不经过 mitmproxy，按正常路由转发。")}
              </p>
            </div>
            {onOpenSettings && (
              <button
                type="button"
                onClick={() => {
                  setOpen(false);
                  onOpenSettings();
                }}
                className={cn(ghostBtnCls, "h-7 shrink-0 px-2 text-[11px]")}
              >
                <Icon name="sliders" className="size-3" />
                {t("管理")}
              </button>
            )}
          </div>

          <div className="mx-2 h-px bg-line" />
          <p className="px-2.5 pt-2 pb-1 text-pretty text-[11px] leading-relaxed text-faint">
            {t("在下方任意应用或连接行点「抓包」即可设为仅抓该应用/域名，或把它排除。开启抓包时会拒绝 UDP 443（QUIC），让应用回落到 TCP。")}
          </p>
        </div>
      </AnchoredPopover>
    </>
  );
}
