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
import { useConfirm } from "../components/Confirm";
import { Toggle } from "../components/Toggle";
import { Icon, type IconName } from "../components/Icon";
import {
  Alert,
  Badge,
  CopyButton,
  Field,
  PortInput,
  Segmented,
  Select,
  Spinner,
  ToggleRow,
  cn,
  dangerBtnCls,
  inputCls,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
  type Tone,
} from "../components/ui";
import { errorMessage } from "../lib/format";
import { useT, type Lang } from "../lib/i18n";

interface SettingsForm {
  mixedPort: string;
  systemProxy: boolean;
  tunMode: boolean;
  allowLan: boolean;
  closeToTray: boolean;
  autoStartProxy: boolean;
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
    allowLan: all.allowLan === "1",
    closeToTray: all.closeToTray !== "0",
    autoStartProxy: all.autoStartProxy === "1",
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

const DNS_PRESETS: { id: string; label: string; desc: string; icon: IconName }[] = [
  { id: "system", label: "系统DNS", desc: "使用系统 DNS 解析，最省心。", icon: "cpu" },
  { id: "anti-poison", label: "防污染", desc: "fake-ip + 国内/国外分流解析，适合大多数场景。", icon: "shield" },
  { id: "custom", label: "自定义", desc: "手动指定上游 DNS 服务器。", icon: "terminal" },
];

export function Settings() {
  const { t, setLang } = useT();
  const confirm = useConfirm();
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState<SettingsForm>(() => formFromSettings({}));
  const [savedPort, setSavedPort] = useState("7890");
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
      const nextForm = formFromSettings(all);
      setForm(nextForm);
      setSavedPort(nextForm.mixedPort);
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
    setBusy("base");
    setError(null);
    setNotice(null);
    const running = !!status?.running;
    const portChanged = String(port) !== savedPort;
    const switchedKernel = running && !!status?.kernel && status.kernel !== form.kernel;
    const tunChanged = running && !!status?.tun !== form.tunMode;
    const allowLanChanged = running && !!status?.allowLan !== form.allowLan;
    try {
      setLang(form.language);
      const entries: Record<string, string> = {
        systemProxy: form.systemProxy ? "1" : "0",
        tunMode: form.tunMode ? "1" : "0",
        allowLan: form.allowLan ? "1" : "0",
        closeToTray: form.closeToTray ? "1" : "0",
        autoStartProxy: form.autoStartProxy ? "1" : "0",
        language: form.language,
        logLevel: form.logLevel,
        kernel: form.kernel,
      };
      for (const [k, v] of Object.entries(entries)) {
        await SettingsService.set(k, v);
      }
      let nextStatus = status;
      if (portChanged) {
        nextStatus = await RuntimeService.setMixedPort(port);
      } else {
        await SettingsService.set("mixedPort", String(port));
        if (running) nextStatus = await RuntimeService.reload();
      }
      if (!running) nextStatus = await RuntimeService.status();
      setStatus(nextStatus);
      setSavedPort(String(port));
      setNotice(
        portChanged
          ? running
            ? t("基础设置已保存，混合端口已切换为 {port}", { port })
            : t("基础设置已保存")
          : switchedKernel
            ? t("基础设置已保存，已切换到 {kernel} 内核", { kernel: form.kernel })
            : tunChanged
              ? t("TUN 模式已切换并生效")
              : allowLanChanged
                ? form.allowLan
                  ? t("局域网可见已开启")
                  : t("局域网可见已关闭")
                : running
                  ? t("基础设置已保存，内核日志级别已热更新")
                  : t("基础设置已保存"),
      );
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const quitApp = async () => {
    if (
      !(await confirm({
        title: t("退出 skate"),
        message: t("退出后将停止代理并恢复系统代理设置，确定退出吗？"),
        confirmLabel: t("退出"),
        danger: true,
      }))
    )
      return;
    await DesktopService.quit();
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
    if (
      includeNodes &&
      !(await confirm({
        title: t("导出完整备份"),
        message: t("完整备份会包含节点凭据与订阅地址，请妥善保管。继续导出吗？"),
        confirmLabel: t("继续导出"),
        danger: true,
      }))
    )
      return;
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
    if (
      !(await confirm({
        title: t("导入备份"),
        message: t("导入会覆盖同 ID 的代理组、策略与节点并合并其他配置，继续吗？"),
        confirmLabel: t("继续导入"),
        danger: true,
      }))
    )
      return;
    setBusy("import");
    setError(null);
    setNotice(null);
    try {
      const res = await DataService.importFile();
      if (res && (res.groups || res.strategies || res.settings || res.subscriptions || res.nodes)) {
        setNotice(
          t("导入完成：代理组 {groups}、策略 {strategies}、设置 {settings}、订阅 {subscriptions}、节点 {nodes}", {
            groups: res.groups,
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
    () => (logLevel === "all" ? logs : logs.filter((l) => l.level === logLevel)),
    [logs, logLevel],
  );

  const cardIcon = (name: IconName) => <Icon name={name} className="size-4" />;
  const listenHost = form.allowLan ? status?.lanIp || "0.0.0.0" : "127.0.0.1";

  return (
    <div className="mx-auto w-full max-w-4xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="sliders" className="size-4" />}
        title={t("设置")}
        subtitle={t("端口、系统代理、DNS 与外观等全局设置。")}
      />

      <nav aria-label={t("设置分区")} className="mb-4 flex flex-wrap gap-1.5">
        {(
          [
            ["settings-general", t("基础")],
            ["settings-dns", t("DNS")],
            ["settings-sub", t("订阅")],
            ["settings-data", t("数据")],
            ["settings-logs", t("内核日志")],
            ["settings-about", t("关于")],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() =>
              document.getElementById(id)?.scrollIntoView({ behavior: "smooth", block: "start" })
            }
            className="rounded-full border border-line bg-panel px-3 py-1 text-[12px] text-muted transition-colors hover:border-accent/40 hover:text-fg"
          >
            {label}
          </button>
        ))}
      </nav>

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

      {loading ? (
        <div className="flex items-center justify-center gap-2 py-16 text-[13px] text-muted">
          <Spinner />
          {t("加载中…")}
        </div>
      ) : (
        <div className="space-y-4">
          <Card
            id="settings-general"
            icon={cardIcon("sliders")}
            title={t("基础")}
            subtitle={t("端口、局域网共享、启动行为与界面语言。")}
            actions={
              <button type="button" disabled={busy === "base"} onClick={() => void saveBase()} className={primaryBtnCls}>
                {busy === "base" ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
                {busy === "base" ? t("保存中…") : t("保存基础设置")}
              </button>
            }
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field
                label={t("本地混合端口")}
                hint={
                  form.allowLan
                    ? t("局域网可见：其他设备可通过 {host}:{port} 使用代理。", {
                        host: listenHost,
                        port: form.mixedPort || "7890",
                      })
                    : t("修改后立即生效；代理运行中会重启内核并保留系统代理状态。")
                }
              >
                <PortInput
                  value={form.mixedPort}
                  onChange={(value) => setForm((f) => ({ ...f, mixedPort: value }))}
                  ariaLabel={t("本地混合端口")}
                  placeholder="7890"
                  prefix={`${listenHost}:`}
                />
              </Field>
              <Field label={t("日志级别")} hint={t("仅影响诊断输出，默认 info 即可。")}>
                <Select
                  className="w-full"
                  value={form.logLevel}
                  onChange={(e) => setForm((f) => ({ ...f, logLevel: e.target.value }))}
                >
                  {LOG_LEVELS.map((lv) => (
                    <option key={lv} value={lv}>
                      {lv}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field
                label={t("代理内核")}
                hint={t("sing-box 不支持负载均衡代理组，会按自动测优运行；切换内核会重启运行中的代理。")}
              >
                <Select
                  className="w-full"
                  value={form.kernel}
                  onChange={(e) => setForm((f) => ({ ...f, kernel: e.target.value }))}
                >
                  <option value="mihomo">{t("mihomo（默认）")}</option>
                  <option value="sing-box">sing-box</option>
                </Select>
              </Field>
              <Field label={t("界面语言")}>
                <Segmented
                  className="w-full"
                  fill
                  value={form.language}
                  ariaLabel={t("界面语言")}
                  onChange={(next) => {
                    setForm((f) => ({ ...f, language: next }));
                    setLang(next);
                    void SettingsService.set("language", next).catch(() => {});
                  }}
                  options={[
                    { id: "zh", label: "简体中文" },
                    { id: "en", label: "English" },
                  ]}
                />
              </Field>
            </div>

            <div className="mt-5 divide-y divide-line overflow-hidden rounded-xl border border-line bg-panel-2/30">
              <ToggleRow
                icon="shield"
                title={t("设为系统代理")}
                description={t("开启代理时默认同时设置系统代理。")}
              >
                <Toggle
                  checked={form.systemProxy}
                  onChange={() => setForm((f) => ({ ...f, systemProxy: !f.systemProxy }))}
                  label={t("设为系统代理")}
                />
              </ToggleRow>
              <ToggleRow
                icon="wifi"
                title={t("局域网可见")}
                description={t("允许同一局域网的其他设备通过本机 IP 与混合端口使用代理。")}
              >
                <Toggle
                  checked={form.allowLan}
                  onChange={() => setForm((f) => ({ ...f, allowLan: !f.allowLan }))}
                  label={t("局域网可见")}
                />
              </ToggleRow>
              <ToggleRow
                icon="layers"
                title={t("TUN 模式")}
                description={t("接管系统全部流量。启用或关闭时会重启内核，macOS 会请求管理员权限。")}
              >
                <Toggle
                  checked={form.tunMode}
                  onChange={() => setForm((f) => ({ ...f, tunMode: !f.tunMode }))}
                  label={t("TUN 模式")}
                />
              </ToggleRow>
              <ToggleRow
                icon="dashboard"
                title={t("关闭窗口时最小化到托盘")}
                description={t("从托盘菜单可重新打开窗口或退出应用。")}
              >
                <Toggle
                  checked={form.closeToTray}
                  onChange={() => setForm((f) => ({ ...f, closeToTray: !f.closeToTray }))}
                  label={t("关闭窗口时最小化到托盘")}
                />
              </ToggleRow>
              <ToggleRow icon="power" title={t("开机自启")} description={t("登录系统后自动启动 skate。")}>
                <Toggle
                  checked={openAtLogin}
                  disabled={busy === "login"}
                  onChange={() => void toggleOpenAtLogin()}
                  label={t("开机自启")}
                />
              </ToggleRow>
              <ToggleRow
                icon="zap"
                title={t("启动时自动开启代理")}
                description={t("应用启动后自动启动代理服务，并沿用当前 TUN 与系统代理设置。")}
              >
                <Toggle
                  checked={form.autoStartProxy}
                  onChange={() => setForm((f) => ({ ...f, autoStartProxy: !f.autoStartProxy }))}
                  label={t("启动时自动开启代理")}
                />
              </ToggleRow>
            </div>
          </Card>

          <Card
            id="settings-dns"
            icon={cardIcon("wifi")}
            title={t("DNS")}
            subtitle={t("规则模式下解析域名的方式。修改后立即热加载到运行中的内核。")}
            actions={
              <button type="button" disabled={busy === "dns"} onClick={() => void saveDNS()} className={primaryBtnCls}>
                {busy === "dns" ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="zap" className="size-3.5" />}
                {busy === "dns" ? t("保存中…") : t("保存并应用 DNS")}
              </button>
            }
          >
            <div className="grid gap-2.5 sm:grid-cols-3">
              {DNS_PRESETS.map((preset) => {
                const active = form.dnsPreset === preset.id;
                return (
                  <label
                    key={preset.id}
                    className={cn(
                      "relative flex cursor-pointer flex-col gap-2 rounded-xl border p-3.5 transition-[border-color,background-color,box-shadow] duration-150",
                      active
                        ? "border-accent/50 bg-accent/[0.07] shadow-[0_0_0_3px_var(--focus-ring)]"
                        : "border-line bg-panel-2/30 hover:border-line-strong",
                    )}
                  >
                    <input
                      type="radio"
                      name="dnsPreset"
                      checked={active}
                      onChange={() => setForm((f) => ({ ...f, dnsPreset: preset.id }))}
                      className="sr-only"
                    />
                    <div className="flex items-center gap-2">
                      <span
                        className={cn(
                          "grid size-7 place-items-center rounded-lg border",
                          active ? "border-accent/30 bg-accent/10 text-accent" : "border-line bg-panel text-muted",
                        )}
                      >
                        <Icon name={preset.icon} className="size-3.5" />
                      </span>
                      <span className={cn("text-[13px] font-medium", active ? "text-fg" : "text-muted")}>
                        {t(preset.label)}
                      </span>
                      <span
                        className={cn(
                          "ml-auto grid size-4 place-items-center rounded-full border",
                          active ? "border-accent bg-accent" : "border-line-strong",
                        )}
                        aria-hidden="true"
                      >
                        {active && <span className="size-1.5 rounded-full bg-white" />}
                      </span>
                    </div>
                    <span className="text-[11px] leading-relaxed text-muted">{t(preset.desc)}</span>
                  </label>
                );
              })}
            </div>
            {form.dnsPreset === "custom" && (
              <div className="mt-4 grid gap-4 sm:grid-cols-2">
                <Field
                  label={t("上游 DNS 服务器")}
                  hint={t("每行或逗号分隔，例如 223.5.5.5、https://dns.alidns.com/dns-query")}
                >
                  <textarea
                    value={form.dnsNameservers}
                    onChange={(e) => setForm((f) => ({ ...f, dnsNameservers: e.target.value }))}
                    rows={3}
                    placeholder={"223.5.5.5\nhttps://dns.alidns.com/dns-query"}
                    className={cn(inputCls, "resize-y font-mono text-[12px]")}
                  />
                </Field>
                <Field label={t("备用 DNS 服务器（可选）")}>
                  <textarea
                    value={form.dnsFallback}
                    onChange={(e) => setForm((f) => ({ ...f, dnsFallback: e.target.value }))}
                    rows={3}
                    placeholder="https://1.1.1.1/dns-query"
                    className={cn(inputCls, "resize-y font-mono text-[12px]")}
                  />
                </Field>
              </div>
            )}
          </Card>

          <Card
            id="settings-sub"
            icon={cardIcon("refresh")}
            title={t("订阅")}
            subtitle={t("订阅拉取使用的默认 User-Agent 与定时刷新。")}
            actions={
              <button
                type="button"
                disabled={busy === "sub"}
                onClick={() => void saveSubscription()}
                className={primaryBtnCls}
              >
                {busy === "sub" ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
                {busy === "sub" ? t("保存中…") : t("保存订阅设置")}
              </button>
            }
          >
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label={t("默认 User-Agent")}>
                <input
                  value={form.subscriptionUserAgent}
                  onChange={(e) => setForm((f) => ({ ...f, subscriptionUserAgent: e.target.value }))}
                  placeholder="clash.meta"
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label={t("自动刷新间隔（分钟，0 表示关闭）")}>
                <input
                  value={form.subscriptionRefreshMinutes}
                  inputMode="numeric"
                  onChange={(e) => setForm((f) => ({ ...f, subscriptionRefreshMinutes: e.target.value }))}
                  className={cn(inputCls, "font-mono tabular-nums")}
                />
              </Field>
            </div>
            <p
              className={cn(
                "mt-3 flex items-center gap-1.5 rounded-lg px-2.5 py-2 text-[12px]",
                Number(form.subscriptionRefreshMinutes) > 0 ? "bg-ok/8 text-ok" : "bg-panel-2/50 text-muted",
              )}
            >
              <Icon name={Number(form.subscriptionRefreshMinutes) > 0 ? "clock" : "info"} className="size-3.5 shrink-0" />
              {Number(form.subscriptionRefreshMinutes) > 0
                ? t("每 {n} 分钟检查一次启用的订阅，到期后自动刷新并热加载内核。", {
                    n: form.subscriptionRefreshMinutes,
                  })
                : t("自动刷新已关闭。")}
            </p>
          </Card>

          <Card
            id="settings-data"
            icon={cardIcon("database")}
            title={t("数据")}
            subtitle={t("备份与恢复配置。备份文件默认以仅当前用户可读的权限写入。")}
          >
            <div className="grid gap-2.5 sm:grid-cols-3">
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void exportBackup(false)}
                className="flex items-start gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5 text-left transition-colors hover:border-accent/40 hover:bg-panel-2/60 disabled:opacity-45"
                title={t("不包含节点凭据与订阅地址。")}
              >
                <Icon name="download" className="mt-0.5 size-4 shrink-0 text-accent" />
                <span>
                  <span className="block text-[13px] font-medium text-fg">{t("导出配置")}</span>
                  <span className="mt-0.5 block text-[11px] leading-relaxed text-muted">{t("不包含节点凭据与订阅地址。")}</span>
                </span>
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void exportBackup(true)}
                className="flex items-start gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5 text-left transition-colors hover:border-accent/40 hover:bg-panel-2/60 disabled:opacity-45"
                title={t("包含节点凭据与订阅地址。")}
              >
                <Icon name="shield" className="mt-0.5 size-4 shrink-0 text-warn" />
                <span>
                  <span className="block text-[13px] font-medium text-fg">{t("导出完整备份")}</span>
                  <span className="mt-0.5 block text-[11px] leading-relaxed text-muted">{t("包含节点凭据与订阅地址。")}</span>
                </span>
              </button>
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void importBackup()}
                className="flex items-start gap-3 rounded-xl border border-line bg-panel-2/30 p-3.5 text-left transition-colors hover:border-accent/40 hover:bg-panel-2/60 disabled:opacity-45"
                title={t("合并并覆盖同 ID 的策略与节点。")}
              >
                <Icon name="upload" className="mt-0.5 size-4 shrink-0 text-cyan" />
                <span>
                  <span className="block text-[13px] font-medium text-fg">{t("导入备份")}</span>
                  <span className="mt-0.5 block text-[11px] leading-relaxed text-muted">{t("合并并覆盖同 ID 的策略与节点。")}</span>
                </span>
              </button>
            </div>
          </Card>

          <Card
            id="settings-logs"
            icon={cardIcon("terminal")}
            title={t("内核日志")}
            subtitle={t("日志已脱敏（隐藏订阅令牌、URL 凭据与密码等）。")}
            actions={
              <>
                <Select value={logLevel} onChange={(e) => setLogLevel(e.target.value)} aria-label={t("日志级别")}>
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
            <div className="h-72 overflow-y-auto rounded-xl border border-line bg-bg/60 p-2 font-mono text-[11px] leading-relaxed">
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

          <Card
            id="settings-about"
            icon={cardIcon("info")}
            title={t("关于")}
            subtitle={t("应用版本与数据位置。")}
            actions={
              <button type="button" onClick={() => void quitApp()} className={dangerBtnCls}>
                <Icon name="power" className="size-3.5" />
                {t("退出 skate")}
              </button>
            }
          >
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-3 text-[13px]">
              <dt className="text-muted">{t("版本信息")}</dt>
              <dd className="font-mono text-[12px] text-fg">
                skate {info?.version ?? "—"} · {info ? `${info.os}/${info.arch}` : "—"}
              </dd>
              <dt className="text-muted">{t("内核")}</dt>
              <dd className="font-mono text-[12px] text-fg">
                {status?.kernel || "mihomo"}
                {status?.kernelVersion ? ` · ${status.kernelVersion}` : ""}
              </dd>
              <dt className="text-muted">{t("数据目录")}</dt>
              <dd className="flex items-center gap-1">
                <span className="min-w-0 flex-1 break-all font-mono text-[12px] text-fg">{info?.dataDir || "—"}</span>
                {info?.dataDir && <CopyButton text={info.dataDir} label={t("复制")} />}
              </dd>
            </dl>
          </Card>
        </div>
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
