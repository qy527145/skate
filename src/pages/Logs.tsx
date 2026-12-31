import { useEffect, useMemo, useState } from "react";
import { Channel } from "../lib/rpc";
import { RuntimeService, SettingsService, type LogLine } from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { Modal } from "../components/Modal";
import { useConfirm } from "../components/Confirm";
import { Icon } from "../components/Icon";
import {
  Alert,
  Badge,
  Field,
  Select,
  cn,
  dangerBtnCls,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
  type Tone,
} from "../components/ui";
import { errorMessage } from "../lib/format";
import { t, useT } from "../lib/i18n";

const LOG_LEVELS = ["debug", "info", "warning", "error"] as const;

function logTone(level: string): Tone {
  switch (level) {
    case "error":
      return "danger";
    case "warning":
    case "warn":
      return "warn";
    case "debug":
      return "neutral";
    default:
      return "cyan";
  }
}

export function Logs() {
  const { t } = useT();
  const confirm = useConfirm();
  const [logs, setLogs] = useState<LogLine[]>([]);
  const [filter, setFilter] = useState("all");
  const [logExport, setLogExport] = useState<string | null>(null);
  const [level, setLevel] = useState("info");
  const [levelBusy, setLevelBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  useEffect(() => {
    SettingsService.all()
      .then((all) => {
        const lv = all.logLevel || "info";
        setLevel(lv);
      })
      .catch((e) => setError(errorMessage(e)));
  }, []);

  // Stream recent kernel/app logs while the page is open.
  useEffect(() => {
    let stopped = false;
    RuntimeService.logs(400)
      .then((lines) => {
        if (!stopped) setLogs(lines);
      })
      .catch(() => {});
    const ch = new Channel<LogLine>();
    const done = RuntimeService.watchLogs(ch).catch(() => {});
    (async () => {
      try {
        for await (const line of ch) {
          if (stopped) break;
          setLogs((prev) => [...prev.slice(-499), line]);
        }
      } catch {
        // Stream closed.
      }
    })();
    return () => {
      stopped = true;
      ch.close();
      void done;
    };
  }, []);

  const changeLogLevel = async (next: string) => {
    const prev = level;
    if (next === prev) return;
    setLevel(next);
    setLevelBusy(true);
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("logLevel", next);
      const st = await RuntimeService.status().catch(() => null);
      const running = !!st?.running;
      if (running) await RuntimeService.reload();
      setNotice(running ? t("内核日志级别已热更新") : t("日志级别已保存，代理启动后生效"));
    } catch (e) {
      await SettingsService.set("logLevel", prev).catch(() => {});
      setLevel(prev);
      setError(errorMessage(e));
    } finally {
      setLevelBusy(false);
    }
  };

  const clearLogs = async () => {
    if (
      !(await confirm({
        title: t("清空日志"),
        message: t("清空日志？"),
        confirmLabel: t("清空"),
        danger: true,
      }))
    )
      return;
    try {
      await RuntimeService.clearLogs();
      setLogs([]);
      setNotice(t("日志已清空"));
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const exportLogs = async () => {
    try {
      const text = await RuntimeService.exportLogs();
      setLogExport(text || "");
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const copyLogs = async () => {
    if (logExport == null) return;
    try {
      await navigator.clipboard.writeText(logExport);
      setNotice(t("已复制"));
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const visibleLogs = useMemo(
    () => (filter === "all" ? logs : logs.filter((l) => l.level === filter)),
    [logs, filter],
  );

  return (
    <div className="mx-auto w-full max-w-5xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="terminal" className="size-4" />}
        title={t("日志")}
        subtitle={t("日志已脱敏（隐藏订阅令牌、URL 凭据与密码等）。")}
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

      <div className="space-y-4">
        <Card icon={<Icon name="sliders" className="size-4" />} title={t("日志设置")}>
          <Field label={t("日志级别")} hint={t("仅影响诊断输出，默认 info 即可。")}>
            <Select
              className="w-48"
              value={level}
              disabled={levelBusy}
              onChange={(e) => void changeLogLevel(e.target.value)}
            >
              {LOG_LEVELS.map((lv) => (
                <option key={lv} value={lv}>
                  {lv}
                </option>
              ))}
            </Select>
          </Field>
        </Card>

        <Card
          icon={<Icon name="terminal" className="size-4" />}
          title={t("内核日志")}
          subtitle={t("日志已脱敏（隐藏订阅令牌、URL 凭据与密码等）。")}
          actions={
            <>
              <Select value={filter} onChange={(e) => setFilter(e.target.value)} aria-label={t("日志级别")}>
                <option value="all">{t("全部级别")}</option>
                <option value="debug">debug</option>
                <option value="info">info</option>
                <option value="warning">warning</option>
                <option value="error">error</option>
              </Select>
              <button type="button" onClick={() => void exportLogs()} className={cn(smallBtnCls, smBtn)}>
                <Icon name="download" className="size-3" />
                {t("导出日志")}
              </button>
              <button type="button" onClick={() => void clearLogs()} className={cn(dangerBtnCls, smBtn)}>
                <Icon name="trash" className="size-3" />
                {t("清空日志")}
              </button>
            </>
          }
        >
          <div className="mb-2 flex items-center justify-between text-[11px] text-faint">
            <span className="font-mono tabular-nums">
              {visibleLogs.length} / {logs.length}
            </span>
            <span>{t("实时日志流")}</span>
          </div>
          <div className="h-[60vh] min-h-72 overflow-y-auto rounded-xl border border-line bg-bg/60 p-2 font-mono text-[11px] leading-relaxed">
            {visibleLogs.length === 0 ? (
              <p className="px-1 py-4 text-center text-muted">{t("暂无日志。")}</p>
            ) : (
              <ul className="space-y-0.5">
                {visibleLogs.map((line) => (
                  <li key={line.seq} className="flex items-start gap-2 rounded px-1.5 py-0.5 hover:bg-panel-2/50">
                    <span className="shrink-0 text-faint tabular-nums">{new Date(line.time).toLocaleTimeString()}</span>
                    <span className="w-12 shrink-0">
                      <Badge tone={logTone(line.level)} className="rounded px-1 py-0 text-[9px] uppercase">
                        {line.level}
                      </Badge>
                    </span>
                    {line.source === "app" && (
                      <span className="shrink-0 rounded border border-line bg-panel-2 px-1 text-[9px] text-muted">app</span>
                    )}
                    <span className="min-w-0 flex-1 break-all text-fg/90">{line.message}</span>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </Card>
      </div>

      {logExport != null && (
        <Modal
          title={t("导出日志")}
          onClose={() => setLogExport(null)}
          footer={
            <>
              <button type="button" onClick={() => setLogExport(null)} className={smallBtnCls}>
                {t("关闭")}
              </button>
              <button type="button" onClick={() => void copyLogs()} className={primaryBtnCls}>
                <Icon name="copy" className="size-3.5" />
                {t("复制到剪贴板")}
              </button>
            </>
          }
        >
          <pre className="max-h-[60vh] overflow-auto rounded-xl border border-line bg-bg/60 p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-all">
            {logExport || t("暂无日志。")}
          </pre>
        </Modal>
      )}
    </div>
  );
}
