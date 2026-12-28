import { useCallback, useEffect, useState } from "react";
import { useRuntime } from "../stores/useRuntime";
import { AppService, DiagnosticsService, type DiagnosticCheck, type DiagnosticsReport } from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { Icon, type IconName } from "../components/Icon";
import { Alert, Badge, Spinner, cn, primaryBtnCls, smallBtnCls, smBtn, type Tone } from "../components/ui";
import { errorMessage } from "../lib/format";
import { t, useT } from "../lib/i18n";

const STATUS_META: Record<string, { label: string; tone: Tone; icon: IconName; wrap: string }> = {
  ok: { label: "正常", tone: "ok", icon: "check", wrap: "border-ok/25 bg-ok/[0.04]" },
  warn: { label: "注意", tone: "warn", icon: "alert", wrap: "border-warn/30 bg-warn/[0.05]" },
  error: { label: "异常", tone: "danger", icon: "x", wrap: "border-danger/30 bg-danger/[0.05]" },
  info: { label: "信息", tone: "neutral", icon: "info", wrap: "border-line bg-panel-2/30" },
};

function statusMeta(status: string) {
  return STATUS_META[status] ?? STATUS_META.info!;
}

function CheckCard({
  check,
  onFix,
  fixing,
}: {
  check: DiagnosticCheck;
  onFix: (id: string) => void;
  fixing: boolean;
}) {
  const meta = statusMeta(check.status);
  return (
    <li className={cn("rounded-xl border p-3.5", meta.wrap)}>
      <div className="flex items-start gap-3">
        <span
          className={cn(
            "mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border",
            meta.tone === "ok"
              ? "border-ok/30 bg-ok/10 text-ok"
              : meta.tone === "warn"
                ? "border-warn/30 bg-warn/10 text-warn"
                : meta.tone === "danger"
                  ? "border-danger/30 bg-danger/10 text-danger"
                  : "border-line bg-panel text-muted",
          )}
        >
          <Icon name={meta.icon} className="size-3.5" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[13px] font-medium text-fg">{t(check.title)}</span>
            <Badge tone={meta.tone}>{t(meta.label)}</Badge>
          </div>
          <p className="mt-1 text-[13px] leading-relaxed text-fg/90">{check.summary}</p>
          {check.detail && (
            <pre className="mt-1.5 font-sans text-[12px] leading-relaxed whitespace-pre-wrap break-words text-muted">
              {check.detail}
            </pre>
          )}
        </div>
        {check.fixable && check.fixId && (
          <button
            type="button"
            disabled={fixing}
            onClick={() => onFix(check.fixId!)}
            className={cn(smallBtnCls, smBtn, "shrink-0")}
          >
            {fixing ? <Spinner className="size-3" /> : <Icon name="refresh" className="size-3" />}
            {t(check.fixLabel || "修复")}
          </button>
        )}
      </div>
    </li>
  );
}

export function Diagnostics() {
  useT();
  const runtime = useRuntime();
  const [report, setReport] = useState<DiagnosticsReport | null>(null);
  const [running, setRunning] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [fixingId, setFixingId] = useState<string | null>(null);

  const { refresh } = runtime;
  const run = useCallback(async () => {
    setRunning(true);
    setError(null);
    try {
      const rep = await DiagnosticsService.run();
      setReport(rep);
      await refresh();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setRunning(false);
    }
  }, [refresh]);

  useEffect(() => {
    void run();
    // Only on first mount.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const fix = async (id: string) => {
    setFixingId(id);
    setError(null);
    setNotice(null);
    try {
      const rep = await DiagnosticsService.fix(id);
      setReport(rep);
      setNotice(t("修复完成，已重新检测"));
      await refresh();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setFixingId(null);
    }
  };

  const exportReport = async () => {
    setError(null);
    setNotice(null);
    try {
      const info = await AppService.info().catch(() => null);
      if (info?.mode === "server" && report) {
        const filename = `skate-diagnostics-${new Date().toISOString().slice(0, 19).replace(/[-:T]/g, "")}.md`;
        const blob = new Blob([report.text], { type: "text/markdown" });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = filename;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        setNotice(t("已导出到 {path}", { path: filename }));
      } else {
        const path = await DiagnosticsService.exportFile();
        if (path) setNotice(t("已导出到 {path}", { path }));
      }
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const copyReport = async () => {
    if (!report) return;
    try {
      await navigator.clipboard.writeText(report.text);
      setNotice(t("已复制诊断报告"));
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const checks = report?.checks ?? [];
  const badCount = checks.filter((c) => c.status === "warn" || c.status === "error").length;
  const okCount = checks.filter((c) => c.status === "ok").length;

  return (
    <div className="mx-auto w-full max-w-5xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="activity" className="size-4" />}
        title={t("网络诊断")}
        subtitle={t("一键检查系统代理、内核、端口、DNS、出口连通性与抓包状态，并给出可执行的修复建议。")}
        actions={
          <>
            <button type="button" disabled={running} onClick={() => void run()} className={primaryBtnCls}>
              {running ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="play" className="size-3.5" />}
              {running ? t("检测中…") : t("重新检测")}
            </button>
            <button type="button" disabled={!report} onClick={() => void copyReport()} className={smallBtnCls}>
              <Icon name="copy" className="size-3.5" />
              {t("复制报告")}
            </button>
            <button type="button" disabled={!report} onClick={() => void exportReport()} className={smallBtnCls}>
              <Icon name="download" className="size-3.5" />
              {t("导出报告")}
            </button>
          </>
        }
      />

      {error && (
        <div className="mb-4">
          <Alert tone="danger" onDismiss={() => setError(null)} dismissLabel={t("关闭")}>
            {error}
          </Alert>
        </div>
      )}
      {notice && !error && (
        <div className="mb-4">
          <Alert tone="ok" onDismiss={() => setNotice(null)} dismissLabel={t("关闭")}>
            {notice}
          </Alert>
        </div>
      )}

      <Card
        icon={<Icon name="shield" className="size-4" />}
        title={t("检测结果")}
        subtitle={
          report
            ? t("{ok} 项正常 · {bad} 项需要注意 · {time}", {
                ok: okCount,
                bad: badCount,
                time: new Date(report.generatedAt).toLocaleTimeString(),
              })
            : t("点击「重新检测」开始")
        }
      >
        {running && !report ? (
          <div className="flex items-center justify-center gap-2 py-10 text-[13px] text-muted">
            <Spinner />
            {t("正在检测…")}
          </div>
        ) : checks.length === 0 ? (
          <p className="py-6 text-center text-[13px] text-muted">{t("暂无检测结果。")}</p>
        ) : (
          <ul className="space-y-2.5">
            {checks.map((c) => (
              <CheckCard key={c.id} check={c} onFix={(id) => void fix(id)} fixing={fixingId === c.id} />
            ))}
          </ul>
        )}
      </Card>

      <p className="mt-4 flex items-start gap-1.5 text-[11px] leading-relaxed text-faint">
        <Icon name="info" className="mt-0.5 size-3.5 shrink-0" />
        {t("诊断会临时访问 https://ipinfo.io/json 等公网服务检测出口；报告内容已脱敏，可安全分享。")}
      </p>
    </div>
  );
}
