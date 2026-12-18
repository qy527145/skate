import { useCallback, useEffect, useMemo, useState } from "react";
import { Channel } from "mygo-runtime";
import {
  AppService,
  DataService,
  DesktopService,
  RuntimeService,
  SettingsService,
  type Info,
  type LogLine,
  type RuntimeStatus,
} from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { Modal } from "../components/Modal";
import { Toggle } from "../components/Toggle";
import { inputCls, primaryBtnCls, smallBtnCls } from "../components/RuleEditors";
import { errorMessage } from "../lib/format";
import { useT, type Lang } from "../lib/i18n";

interface SettingsForm {
  mixedPort: string;
  systemProxy: boolean;
  tunMode: boolean;
  closeToTray: boolean;
  language: Lang;
  logLevel: string;
  dnsPreset: string;
  dnsNameservers: string;
  dnsFallback: string;
  subscriptionUserAgent: string;
  subscriptionRefreshMinutes: string;
  kernel: string;
}

function formFromSettings(all: Record<string, string>): SettingsForm {
  return {
    mixedPort: all.mixedPort || "7890",
    systemProxy: all.systemProxy === "1",
    tunMode: all.tunMode === "1",
    closeToTray: all.closeToTray !== "0",
    language: all.language === "en" ? "en" : "zh",
    logLevel: all.logLevel || "info",
    dnsPreset: all.dnsPreset || "system",
    dnsNameservers: all.dnsNameservers || "",
    dnsFallback: all.dnsFallback || "",
    subscriptionUserAgent: all.subscriptionUserAgent || "clash.meta",
    subscriptionRefreshMinutes: all.subscriptionRefreshMinutes || "0",
    kernel: all.kernel === "sing-box" ? "sing-box" : "mihomo",
  };
}

const LOG_LEVELS = ["debug", "info", "warning", "error"] as const;

function logLevelClass(level: string): string {
  switch (level) {
    case "error":
      return "bg-red-500/12 text-red-600 dark:text-red-400";
    case "warning":
    case "warn":
      return "bg-amber-500/15 text-amber-700 dark:text-amber-400";
    case "debug":
      return "bg-panel-2 text-muted";
    default:
      return "bg-sky-500/12 text-sky-700 dark:text-sky-400";
  }
}

export function Settings() {
  const { t, setLang } = useT();
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState<SettingsForm>(() => formFromSettings({}));
  const [openAtLogin, setOpenAtLogin] = useState(false);
  const [info, setInfo] = useState<Info | null>(null);
  const [status, setStatus] = useState<RuntimeStatus | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [logs, setLogs] = useState<LogLine[]>([]);
  const [logLevel, setLogLevel] = useState("all");
  const [logExport, setLogExport] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [all, login, inf, st] = await Promise.all([
        SettingsService.all(),
        DesktopService.openAtLogin().catch(() => false),
        AppService.info().catch(() => null),
        RuntimeService.status().catch(() => null),
      ]);
      setForm(formFromSettings(all));
      setOpenAtLogin(login);
      setInfo(inf);
      setStatus(st);
      if (all.language === "en" || all.language === "zh") setLang(all.language);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setLoading(false);
    }
  }, [setLang]);

  useEffect(() => {
    void load();
  }, [load]);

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

  const persist = useCallback(
    async (section: string, entries: Record<string, string>, reloadKernel: boolean, okMessage: string) => {
      setBusy(section);
      setError(null);
      setNotice(null);
      try {
        for (const [k, v] of Object.entries(entries)) {
          await SettingsService.set(k, v);
        }
        if (reloadKernel) {
          const st = await RuntimeService.reload();
          setStatus(st);
        }
        setNotice(okMessage);
      } catch (e) {
        setError(errorMessage(e));
      } finally {
        setBusy(null);
      }
    },
    [],
  );

  const saveBase = async () => {
    const port = Number(form.mixedPort);
    if (!Number.isInteger(port) || port <= 0 || port > 65535) {
      setError(t("混合端口需为 1–65535 的整数。"));
      return;
    }
    const running = !!status?.running;
    const switchedKernel = running && !!status?.kernel && status.kernel !== form.kernel;
    const tunChanged = running && !!status?.tun !== form.tunMode;
    const entries: Record<string, string> = {
      mixedPort: String(port),
      systemProxy: form.systemProxy ? "1" : "0",
      tunMode: form.tunMode ? "1" : "0",
      closeToTray: form.closeToTray ? "1" : "0",
      language: form.language,
      logLevel: form.logLevel,
      kernel: form.kernel,
    };
    setLang(form.language);
    await persist(
      "base",
      entries,
      running,
      switchedKernel
        ? t("基础设置已保存，已切换到 {kernel} 内核", { kernel: form.kernel })
        : tunChanged
          ? t("TUN 模式已切换并生效")
          : running
            ? t("基础设置已保存，内核日志级别已热更新")
            : t("基础设置已保存"),
    );
  };

  const toggleOpenAtLogin = async () => {
    const next = !openAtLogin;
    setBusy("login");
    setError(null);
    setNotice(null);
    try {
      await DesktopService.setOpenAtLogin(next);
      setOpenAtLogin(await DesktopService.openAtLogin());
      setNotice(next ? t("已开启开机自启") : t("已关闭开机自启"));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const saveDNS = async () => {
    if (form.dnsPreset === "custom" && !form.dnsNameservers.trim()) {
      setError(t("自定义 DNS 至少填写一个服务器。"));
      return;
    }
    const running = !!status?.running;
    await persist(
      "dns",
      {
        dnsPreset: form.dnsPreset,
        dnsNameservers: form.dnsNameservers.trim(),
        dnsFallback: form.dnsFallback.trim(),
      },
      true,
      running ? t("DNS 设置已保存并生效") : t("DNS 设置已保存，代理启动后生效"),
    );
  };

  const saveSubscription = async () => {
    const minutes = Number(form.subscriptionRefreshMinutes);
    if (!Number.isInteger(minutes) || minutes < 0) {
      setError(t("刷新间隔需为不小于 0 的整数。"));
      return;
    }
    await persist(
      "sub",
      {
        subscriptionUserAgent: form.subscriptionUserAgent.trim(),
        subscriptionRefreshMinutes: String(minutes),
      },
      false,
      t("订阅设置已保存。"),
    );
  };

  const exportBackup = async (includeNodes: boolean) => {
    if (includeNodes && !window.confirm(t("完整备份会包含节点凭据与订阅地址，请妥善保管。继续导出吗？"))) return;
    setBusy("export");
    setError(null);
    setNotice(null);
    try {
      const path = await DataService.exportFile(includeNodes);
      if (path) setNotice(t("已导出到 {path}", { path }));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const importBackup = async () => {
    if (!window.confirm(t("导入会覆盖同 ID 的策略与节点并合并其他配置，继续吗？"))) return;
    setBusy("import");
    setError(null);
    setNotice(null);
    try {
      const res = await DataService.importFile();
      if (res && (res.strategies || res.settings || res.subscriptions || res.nodes)) {
        setNotice(
          t("导入完成：策略 {strategies}、设置 {settings}、订阅 {subscriptions}、节点 {nodes}", {
            strategies: res.strategies,
            settings: res.settings,
            subscriptions: res.subscriptions,
            nodes: res.nodes,
          }),
        );
        await load();
      }
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const clearLogs = async () => {
    if (!window.confirm(t("清空日志？"))) return;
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
    () => (logLevel === "all" ? logs : logs.filter((l) => l.level === logLevel)),
    [logs, logLevel],
  );

  return (
    <div className="mx-auto max-w-4xl space-y-4 px-8 py-7">
      <PageHeader title={t("设置")} subtitle={t("端口、系统代理、DNS 与外观等全局设置。")} />

      {error && (
        <p className="rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          {error}
        </p>
      )}
      {notice && !error && (
        <p className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-[13px] text-emerald-700 dark:text-emerald-400">
          {notice}
        </p>
      )}

      {loading ? (
        <p className="py-10 text-center text-[13px] text-muted">{t("加载中…")}</p>
      ) : (
        <>
          <Card title={t("基础")} subtitle={t("端口、启动行为与界面语言。")}>
            <div className="mt-3 grid gap-4 sm:grid-cols-2">
              <label className="block">
                <span className="mb-1 block text-[12px] text-muted">{t("本地混合端口")}</span>
                <input
                  value={form.mixedPort}
                  inputMode="numeric"
                  onChange={(e) => setForm((f) => ({ ...f, mixedPort: e.target.value }))}
                  className={`${inputCls} font-mono`}
                />
                <span className="mt-1 block text-[11px] text-muted">{t("修改端口将在下次开启代理时生效。")}</span>
              </label>
              <label className="block">
                <span className="mb-1 block text-[12px] text-muted">{t("日志级别")}</span>
                <select
                  value={form.logLevel}
                  onChange={(e) => setForm((f) => ({ ...f, logLevel: e.target.value }))}
                  className="w-full rounded-lg border border-line bg-panel-2 px-2.5 py-1.5 text-[13px] outline-none focus:border-accent"
                >
                  {LOG_LEVELS.map((lv) => (
                    <option key={lv} value={lv}>
                      {lv}
                    </option>
                  ))}
                </select>
              </label>
              <label className="block">
                <span className="mb-1 block text-[12px] text-muted">{t("代理内核")}</span>
                <select
                  value={form.kernel}
                  onChange={(e) => setForm((f) => ({ ...f, kernel: e.target.value }))}
                  className="w-full rounded-lg border border-line bg-panel-2 px-2.5 py-1.5 text-[13px] outline-none focus:border-accent"
                >
                  <option value="mihomo">{t("mihomo（默认）")}</option>
                  <option value="sing-box">sing-box</option>
                </select>
                <span className="mt-1 block text-[11px] text-muted">
                  {t("sing-box 不支持负载均衡代理组，故障转移将按自动测优运行；切换内核会重启运行中的代理。")}
                </span>
              </label>
              <label className="block">
                <span className="mb-1 block text-[12px] text-muted">{t("界面语言")}</span>
                <select
                  value={form.language}
                  onChange={(e) => {
                    const next = e.target.value as Lang;
                    setForm((f) => ({ ...f, language: next }));
                    setLang(next);
                    void SettingsService.set("language", next).catch(() => {});
                  }}
                  className="w-full rounded-lg border border-line bg-panel-2 px-2.5 py-1.5 text-[13px] outline-none focus:border-accent"
                >
                  <option value="zh">简体中文</option>
                  <option value="en">English</option>
                </select>
              </label>
            </div>
            <div className="mt-4 space-y-3">
              <div className="flex items-center justify-between gap-4">
                <div>
                  <div className="text-[13px]">{t("设为系统代理")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">{t("开启代理时默认同时设置系统代理。")}</p>
                </div>
                <Toggle
                  checked={form.systemProxy}
                  onChange={() => setForm((f) => ({ ...f, systemProxy: !f.systemProxy }))}
                  label={t("设为系统代理")}
                />
              </div>
              <div className="flex items-center justify-between gap-4">
                <div>
                  <div className="text-[13px]">{t("TUN 模式")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">
                    {t("接管系统全部流量。启用或关闭时会重启内核，macOS 会请求管理员权限。")}
                  </p>
                </div>
                <Toggle
                  checked={form.tunMode}
                  onChange={() => setForm((f) => ({ ...f, tunMode: !f.tunMode }))}
                  label={t("TUN 模式")}
                />
              </div>
              <div className="flex items-center justify-between gap-4">
                <div>
                  <div className="text-[13px]">{t("关闭窗口时最小化到托盘")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">{t("从托盘菜单可重新打开窗口或退出应用。")}</p>
                </div>
                <Toggle
                  checked={form.closeToTray}
                  onChange={() => setForm((f) => ({ ...f, closeToTray: !f.closeToTray }))}
                  label={t("关闭窗口时最小化到托盘")}
                />
              </div>
              <div className="flex items-center justify-between gap-4">
                <div>
                  <div className="text-[13px]">{t("开机自启")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">{t("登录系统后自动启动 skate。")}</p>
                </div>
                <Toggle
                  checked={openAtLogin}
                  disabled={busy === "login"}
                  onChange={() => void toggleOpenAtLogin()}
                  label={t("开机自启")}
                />
              </div>
            </div>
            <div className="mt-4 flex justify-end">
              <button type="button" disabled={busy === "base"} onClick={() => void saveBase()} className={primaryBtnCls}>
                {busy === "base" ? t("保存中…") : t("保存基础设置")}
              </button>
            </div>
          </Card>

          <Card title={t("DNS")} subtitle={t("规则模式下解析域名的方式。修改后立即热加载到运行中的内核。")}>
            <div className="mt-3 space-y-2">
              {(
                [
                  ["system", t("系统DNS"), t("使用系统 DNS 解析，最省心。")],
                  ["anti-poison", t("防污染"), t("fake-ip + 国内/国外分流解析，适合大多数场景。")],
                  ["custom", t("自定义"), t("手动指定上游 DNS 服务器。")],
                ] as const
              ).map(([id, label, desc]) => (
                <label
                  key={id}
                  className={`flex cursor-pointer items-start gap-2.5 rounded-lg border px-3 py-2 transition-colors ${
                    form.dnsPreset === id ? "border-accent bg-accent/5" : "border-line bg-panel-2/40 hover:border-accent/50"
                  }`}
                >
                  <input
                    type="radio"
                    name="dnsPreset"
                    checked={form.dnsPreset === id}
                    onChange={() => setForm((f) => ({ ...f, dnsPreset: id }))}
                    className="mt-1 accent-[var(--color-accent)]"
                  />
                  <span>
                    <span className="block text-[13px] font-medium">{label}</span>
                    <span className="mt-0.5 block text-[11px] text-muted">{desc}</span>
                  </span>
                </label>
              ))}
            </div>
            {form.dnsPreset === "custom" && (
              <div className="mt-3 grid gap-3 sm:grid-cols-2">
                <label className="block">
                  <span className="mb-1 block text-[12px] text-muted">{t("上游 DNS 服务器")}</span>
                  <textarea
                    value={form.dnsNameservers}
                    onChange={(e) => setForm((f) => ({ ...f, dnsNameservers: e.target.value }))}
                    rows={3}
                    placeholder="223.5.5.5&#10;https://dns.alidns.com/dns-query"
                    className={`${inputCls} resize-y font-mono text-[12px]`}
                  />
                  <span className="mt-1 block text-[11px] text-muted">
                    {t("每行或逗号分隔，例如 223.5.5.5、https://dns.alidns.com/dns-query")}
                  </span>
                </label>
                <label className="block">
                  <span className="mb-1 block text-[12px] text-muted">{t("备用 DNS 服务器（可选）")}</span>
                  <textarea
                    value={form.dnsFallback}
                    onChange={(e) => setForm((f) => ({ ...f, dnsFallback: e.target.value }))}
                    rows={3}
                    placeholder="https://1.1.1.1/dns-query"
                    className={`${inputCls} resize-y font-mono text-[12px]`}
                  />
                </label>
              </div>
            )}
            <div className="mt-4 flex justify-end">
              <button type="button" disabled={busy === "dns"} onClick={() => void saveDNS()} className={primaryBtnCls}>
                {busy === "dns" ? t("保存中…") : t("保存并应用 DNS")}
              </button>
            </div>
          </Card>

          <Card title={t("订阅")} subtitle={t("订阅拉取使用的默认 User-Agent 与定时刷新。")}>
            <div className="mt-3 grid gap-4 sm:grid-cols-2">
              <label className="block">
                <span className="mb-1 block text-[12px] text-muted">{t("默认 User-Agent")}</span>
                <input
                  value={form.subscriptionUserAgent}
                  onChange={(e) => setForm((f) => ({ ...f, subscriptionUserAgent: e.target.value }))}
                  placeholder="clash.meta"
                  className={`${inputCls} font-mono text-[12px]`}
                />
              </label>
              <label className="block">
                <span className="mb-1 block text-[12px] text-muted">{t("自动刷新间隔（分钟，0 表示关闭）")}</span>
                <input
                  value={form.subscriptionRefreshMinutes}
                  inputMode="numeric"
                  onChange={(e) => setForm((f) => ({ ...f, subscriptionRefreshMinutes: e.target.value }))}
                  className={`${inputCls} font-mono`}
                />
              </label>
            </div>
            <p className="mt-2 text-[11px] text-muted">
              {Number(form.subscriptionRefreshMinutes) > 0
                ? t("每 {n} 分钟检查一次启用的订阅，到期后自动刷新并热加载内核。", {
                    n: form.subscriptionRefreshMinutes,
                  })
                : t("自动刷新已关闭。")}
            </p>
            <div className="mt-4 flex justify-end">
              <button
                type="button"
                disabled={busy === "sub"}
                onClick={() => void saveSubscription()}
                className={primaryBtnCls}
              >
                {busy === "sub" ? t("保存中…") : t("保存订阅设置")}
              </button>
            </div>
          </Card>

          <Card title={t("数据")} subtitle={t("备份与恢复配置。备份文件默认以仅当前用户可读的权限写入。")}>
            <div className="mt-3 flex flex-wrap gap-2">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void exportBackup(false)}
                className={smallBtnCls}
                title={t("不包含节点凭据与订阅地址。")}
              >
                {t("导出配置")}
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void exportBackup(true)}
                className={smallBtnCls}
                title={t("包含节点凭据与订阅地址。")}
              >
                {t("导出完整备份")}
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void importBackup()}
                className={smallBtnCls}
                title={t("合并并覆盖同 ID 的策略与节点。")}
              >
                {t("导入备份")}
              </button>
            </div>
          </Card>

          <Card title={t("内核日志")} subtitle={t("日志已脱敏（隐藏订阅令牌、URL 凭据与密码等）。")}>
            <div className="mt-3 flex flex-wrap items-center gap-2">
              <select
                value={logLevel}
                onChange={(e) => setLogLevel(e.target.value)}
                className="rounded-lg border border-line bg-panel-2 px-2 py-1 text-[12px] outline-none focus:border-accent"
                aria-label={t("日志级别")}
              >
                <option value="all">{t("全部级别")}</option>
                <option value="debug">debug</option>
                <option value="info">info</option>
                <option value="warning">warning</option>
                <option value="error">error</option>
              </select>
              <span className="text-[11px] text-muted">
                {logs.length} / {visibleLogs.length}
              </span>
              <div className="ml-auto flex gap-2">
                <button type="button" onClick={() => void clearLogs()} className={smallBtnCls}>
                  {t("清空日志")}
                </button>
                <button type="button" onClick={() => void exportLogs()} className={smallBtnCls}>
                  {t("导出日志")}
                </button>
              </div>
            </div>
            <div className="mt-3 h-72 overflow-y-auto rounded-lg border border-line bg-panel-2/40 p-2 font-mono text-[11px] leading-relaxed">
              {visibleLogs.length === 0 ? (
                <p className="px-1 py-3 text-muted">{t("暂无日志。")}</p>
              ) : (
                <ul className="space-y-0.5">
                  {visibleLogs.map((line) => (
                    <li key={line.seq} className="flex items-start gap-2 break-all px-1">
                      <span className="shrink-0 text-muted">{new Date(line.time).toLocaleTimeString()}</span>
                      <span className={`shrink-0 rounded px-1 text-[10px] uppercase ${logLevelClass(line.level)}`}>
                        {line.level}
                      </span>
                      {line.source === "app" && (
                        <span className="shrink-0 rounded bg-panel px-1 text-[10px] text-muted">app</span>
                      )}
                      <span className="min-w-0 flex-1">{line.message}</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </Card>

          <Card title={t("关于")} subtitle={t("应用版本与数据位置。")}>
            <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-[13px]">
              <dt className="text-muted">{t("版本信息")}</dt>
              <dd className="font-mono">
                skate {info?.version ?? "—"} · {info ? `${info.os}/${info.arch}` : "—"}
              </dd>
              <dt className="text-muted">{t("内核")}</dt>
              <dd className="font-mono">
                {status?.kernel || "mihomo"}
                {status?.kernelVersion ? ` · ${status.kernelVersion}` : ""}
              </dd>
              <dt className="text-muted">{t("数据目录")}</dt>
              <dd className="break-all font-mono text-[12px]">{info?.dataDir || "—"}</dd>
            </dl>
          </Card>
        </>
      )}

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
                {t("复制到剪贴板")}
              </button>
            </>
          }
        >
          <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap break-all rounded-lg border border-line bg-panel-2/40 p-3 font-mono text-[11px] leading-relaxed">
            {logExport || t("暂无日志。")}
          </pre>
        </Modal>
      )}
    </div>
  );
}
