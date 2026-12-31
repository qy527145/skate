import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Channel } from "../lib/rpc";
import { RuntimeService, SettingsService, type LogLine } from "../mygo";
import { PageHeader } from "../components/Card";
import { Modal } from "../components/Modal";
import { useConfirm } from "../components/Confirm";
import { Icon } from "../components/Icon";
import {
  Alert,
  Segmented,
  Select,
  Spinner,
  cn,
  dangerBtnCls,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
} from "../components/ui";
import { errorMessage } from "../lib/format";
import { t, useT } from "../lib/i18n";

const LOG_LEVELS = ["debug", "info", "warning", "error"] as const;

const LEVEL_CLS: Record<string, string> = {
  error: "border-danger/25 bg-danger/10 text-danger",
  warning: "border-warn/25 bg-warn/10 text-warn",
  warn: "border-warn/25 bg-warn/10 text-warn",
  debug: "border-line bg-panel-2 text-muted",
  info: "border-cyan/25 bg-cyan/10 text-cyan",
};

function levelClass(level: string) {
  return LEVEL_CLS[level] ?? "border-line bg-panel-2 text-muted";
}

function formatClock(ms: number) {
  return new Date(ms).toLocaleTimeString([], { hour12: false });
}

const LogRow = memo(function LogRow({ line }: { line: LogLine }) {
  return (
    <li className="group flex items-baseline gap-2.5 rounded-md px-2 py-[3px] transition-colors hover:bg-panel-2/60">
      <time className="w-[60px] shrink-0 text-right font-mono text-[11px] text-faint tabular-nums">
        {formatClock(line.time)}
      </time>
      <span
        className={cn(
          "inline-flex w-[54px] shrink-0 justify-center rounded border px-1 py-px font-mono text-[9px] leading-[14px] font-semibold uppercase tracking-wide",
          levelClass(line.level),
        )}
      >
        {line.level}
      </span>
      {line.source === "app" ? (
        <span className="shrink-0 rounded border border-line bg-panel-2 px-1 font-mono text-[9px] leading-[14px] text-muted">
          app
        </span>
      ) : null}
      <span className="min-w-0 flex-1 font-mono text-[12px] leading-[1.55] break-all text-fg/90">
        {line.message}
      </span>
    </li>
  );
});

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

  // Auto-follow the tail of the stream unless the user scrolls up.
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const lastCountRef = useRef(0);
  const [following, setFollowing] = useState(true);
  const [unseen, setUnseen] = useState(0);

  useEffect(() => {
    SettingsService.all()
      .then((all) => setLevel(all.logLevel || "info"))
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

  const visibleLogs = useMemo(
    () => (filter === "all" ? logs : logs.filter((l) => l.level === filter)),
    [logs, filter],
  );

  const scrollToLatest = useCallback(() => {
    const el = scrollRef.current;
    if (!el) return;
    el.scrollTop = el.scrollHeight;
  }, []);

  // Follow new lines: jump to the bottom whenever content changes while
  // following. useLayoutEffect runs before paint, so no flicker.
  useLayoutEffect(() => {
    if (!following) return;
    scrollToLatest();
  }, [visibleLogs.length, following, scrollToLatest]);

  // Count lines that arrived while the user was scrolled up.
  useEffect(() => {
    const prev = lastCountRef.current;
    lastCountRef.current = logs.length;
    if (following) {
      setUnseen(0);
      return;
    }
    if (logs.length > prev) setUnseen((n) => n + (logs.length - prev));
  }, [logs.length, following]);

  const handleScroll = () => {
    const el = scrollRef.current;
    if (!el) return;
    const atBottom = el.scrollHeight - el.scrollTop - el.clientHeight <= 48;
    if (atBottom) {
      if (!following) setFollowing(true);
      if (unseen !== 0) setUnseen(0);
    } else if (following) {
      setFollowing(false);
    }
  };

  const jumpToLatest = () => {
    setFollowing(true);
    setUnseen(0);
    scrollToLatest();
  };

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
      setUnseen(0);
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

  const filterOptions = [
    { id: "all", label: t("全部") },
    { id: "debug", label: "debug" },
    { id: "info", label: "info" },
    { id: "warning", label: "warning" },
    { id: "error", label: "error" },
  ];

  return (
    <div className="mx-auto w-full max-w-6xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="terminal" className="size-4" />}
        title={t("日志")}
        subtitle={t("实时查看内核与应用日志；日志已脱敏（隐藏订阅令牌、URL 凭据与密码等）。")}
        actions={
          <>
            <button type="button" onClick={() => void exportLogs()} className={cn(smallBtnCls, smBtn)}>
              <Icon name="download" className="size-3.5" />
              {t("导出日志")}
            </button>
            <button type="button" onClick={() => void clearLogs()} className={cn(dangerBtnCls, smBtn)}>
              <Icon name="trash" className="size-3.5" />
              {t("清空日志")}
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

      <section className="card-surface overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 border-b border-line bg-panel-2/25 px-4 py-3">
          <div className="flex items-center gap-2">
            <span className="relative flex size-2 shrink-0" aria-hidden="true">
              <span className="animate-ping-ring absolute inline-flex size-full rounded-full bg-ok" />
              <span className="relative inline-flex size-2 rounded-full bg-ok" />
            </span>
            <span className="text-[12px] font-medium text-fg">{t("实时日志流")}</span>
            <span className="font-mono text-[11px] text-faint tabular-nums">
              {visibleLogs.length} / {logs.length}
            </span>
          </div>

          <Segmented
            size="sm"
            value={filter}
            onChange={setFilter}
            options={filterOptions}
            ariaLabel={t("日志级别")}
            className="max-w-full overflow-x-auto"
          />

          <div className="ml-auto flex items-center gap-1.5">
            <label
              className="flex items-center gap-1.5 text-[11px] text-muted"
              title={t("仅影响诊断输出，默认 info 即可。")}
            >
              {t("日志级别")}
              <Select
                className="w-28"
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
              {levelBusy && <Spinner className="size-3" />}
            </label>
          </div>
        </div>

        <div className="relative">
          <div
            ref={scrollRef}
            onScroll={handleScroll}
            className="h-[calc(100dvh-294px)] min-h-[320px] overflow-y-auto overscroll-contain bg-bg/40 p-2.5"
          >
            {visibleLogs.length === 0 ? (
              <div className="flex h-full min-h-[280px] flex-col items-center justify-center gap-2 text-muted">
                <span className="grid size-11 place-items-center rounded-xl border border-line bg-panel-2/60 text-faint">
                  <Icon name="terminal" className="size-5" />
                </span>
                <p className="text-[13px] text-muted">{t("暂无日志。")}</p>
              </div>
            ) : (
              <ul className="space-y-px">
                {visibleLogs.map((line) => (
                  <LogRow key={line.seq} line={line} />
                ))}
              </ul>
            )}
          </div>

          {!following && (
            <button
              type="button"
              onClick={jumpToLatest}
              className={cn(
                smallBtnCls,
                "absolute bottom-4 left-1/2 -translate-x-1/2 rounded-full shadow-pop backdrop-blur",
              )}
            >
              <Icon name="arrowDown" className="size-3.5" />
              {t("回到最新")}
              {unseen > 0 && (
                <span className="ml-0.5 rounded-full bg-solid px-1.5 py-0.5 font-mono text-[10px] leading-none text-white tabular-nums">
                  +{unseen}
                </span>
              )}
            </button>
          )}
        </div>
      </section>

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
