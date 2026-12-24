import { formatBytes } from "../lib/format";
import { useT } from "../lib/i18n";
import { updatePercent, useUpdateStore } from "../lib/update";
import { Icon } from "./Icon";
import { cn, primaryBtnCls, smallBtnCls } from "./ui";

/**
 * Floating notice for an available update. The same state drives the About
 * card in Settings, so installing from either place shows one progress.
 */
export function UpdateNotice() {
  const { t } = useT();
  const phase = useUpdateStore((s) => s.phase);
  const info = useUpdateStore((s) => s.info);
  const progress = useUpdateStore((s) => s.progress);
  const error = useUpdateStore((s) => s.error);
  const install = useUpdateStore((s) => s.install);
  const dismiss = useUpdateStore((s) => s.dismiss);
  const check = useUpdateStore((s) => s.check);

  if (!info?.hasUpdate) return null;
  if (phase === "idle" || phase === "checking") return null;

  const pct = updatePercent(progress);
  const busy = phase === "downloading" || phase === "installing" || phase === "restarting";

  return (
    <div className="fixed right-4 bottom-4 z-40 w-[360px] max-w-[calc(100vw-2rem)] animate-fade-up rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
      <div className="flex items-start gap-3 px-4 pt-3.5 pb-2">
        <span className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-lg border border-accent/25 bg-accent/10 text-accent">
          <Icon name="download" className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-semibold text-fg">
            {phase === "error" ? t("更新失败") : `${t("发现新版本")} v${info.version}`}
          </div>
          <p className="mt-0.5 text-[11px] text-muted">
            {t("当前版本")} v{info.current}
          </p>
        </div>
        {!busy && (
          <button type="button" onClick={dismiss} className="text-faint transition hover:text-fg" aria-label={t("关闭")}>
            <Icon name="x" className="size-3.5" />
          </button>
        )}
      </div>

      {phase === "available" && info.notes && (
        <div className="mx-4 mb-3 max-h-32 overflow-y-auto rounded-lg border border-line bg-bg/40 p-2.5 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-muted">
          {info.notes}
        </div>
      )}

      {(phase === "downloading" || phase === "installing" || phase === "restarting") && (
        <div className="mx-4 mb-3">
          <div className="h-1.5 overflow-hidden rounded-full bg-panel-2">
            <div
              className="h-full rounded-full bg-accent transition-[width] duration-300"
              style={{ width: pct == null ? "35%" : `${pct}%` }}
            />
          </div>
          <p className="mt-1.5 text-[11px] text-muted">
            {phase === "downloading"
              ? progress && progress.total > 0
                ? `${t("正在下载更新…")} ${formatBytes(progress.downloaded)} / ${formatBytes(progress.total)}`
                : t("正在下载更新…")
              : t("正在安装更新，应用即将重启…")}
          </p>
        </div>
      )}

      {phase === "error" && error && (
        <p className="mx-4 mb-3 rounded-lg border border-danger/25 bg-danger/10 p-2.5 text-[11px] leading-relaxed text-danger">
          {error}
        </p>
      )}

      <div className="flex items-center justify-end gap-2 border-t border-line px-4 py-2.5">
        {phase === "error" ? (
          <>
            <button type="button" onClick={dismiss} className={smallBtnCls}>
              {t("稍后")}
            </button>
            <button type="button" onClick={() => void install()} className={cn(primaryBtnCls, smallBtnCls)}>
              {t("重试")}
            </button>
          </>
        ) : (
          <>
            <button type="button" onClick={dismiss} className={smallBtnCls} disabled={busy}>
              {t("稍后")}
            </button>
            <button
              type="button"
              onClick={() => void install()}
              disabled={busy || phase !== "available"}
              className={cn(primaryBtnCls, smallBtnCls)}
            >
              {phase === "available" ? t("立即更新") : t("更新中…")}
            </button>
          </>
        )}
      </div>
    </div>
  );
}
