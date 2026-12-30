import { useCallback, useEffect, useMemo, useState } from "react";
import { Channel } from "../lib/rpc";
import {
  AppService,
  CaptureService,
  DataService,
  DesktopService,
  RuntimeService,
  SettingsService,
  type Info,
  type LogLine,
  type RuntimeStatus,
} from "../mygo";
import { CapturePanel } from "../components/CapturePanel";
import { Card, PageHeader } from "../components/Card";
import { Modal } from "../components/Modal";
import { useConfirm } from "../components/Confirm";
import { Toggle } from "../components/Toggle";
import { Icon, type IconName } from "../components/Icon";
import type { PageId } from "../components/Sidebar";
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
import { AuthService } from "../lib/auth";
import { errorMessage, formatBytes } from "../lib/format";
import { useT, type Lang } from "../lib/i18n";
import { updatePercent, useUpdateStore } from "../lib/update";


function downloadTextFile(filename: string, text: string, mime: string) {
  const blob = new Blob([text], { type: mime });
  const url = URL.createObjectURL(blob);
  const a = document.createElement("a");
  a.href = url;
  a.download = filename;
  document.body.appendChild(a);
  a.click();
  a.remove();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}

function pickTextFile(accept: string): Promise<string | null> {
  return new Promise((resolve) => {
    const input = document.createElement("input");
    input.type = "file";
    input.accept = accept;
    input.onchange = () => {
      const file = input.files?.[0];
      if (!file) {
        resolve(null);
        return;
      }
      file.text().then(resolve, () => resolve(null));
    };
    input.click();
  });
}

interface SettingsForm {
  mixedPort: string;
  systemProxy: boolean;
  tunMode: boolean;
  udpDirect: boolean;
  rejectQuic: boolean;
  gatewayMode: boolean;
  gatewayInterfaces: string;
  gatewayLanCidrs: string;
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
  captureEnabled: boolean;
  captureProcesses: string;
  captureDomains: string;
  captureExclude: string;
  captureExcludeDomains: string;
}

function formFromSettings(all: Record<string, string>): SettingsForm {
  return {
    mixedPort: all.mixedPort || "7890",
    systemProxy: all.systemProxy === "1",
    tunMode: all.tunMode === "1",
    udpDirect: all.udpDirect !== "0",
    rejectQuic: all.rejectQuic !== "0",
    gatewayMode: all.gatewayMode === "1",
    gatewayInterfaces: all.gatewayInterfaces || "",
    gatewayLanCidrs: all.gatewayLanCidrs || "",
    allowLan: all.allowLan === "1",
    closeToTray: all.closeToTray !== "0",
    autoStartProxy: all.autoStartProxy === "1",
    language: all.language === "en" ? "en" : "zh",
    logLevel: all.logLevel || "info",
    dnsPreset: all.dnsPreset || "anti-poison",
    dnsNameservers: all.dnsNameservers || "",
    dnsFallback: all.dnsFallback || "",
    subscriptionUserAgent: all.subscriptionUserAgent || "clash.meta",
    subscriptionRefreshMinutes: all.subscriptionRefreshMinutes || "0",
    kernel: all.kernel === "mihomo" ? "mihomo" : "sing-box",
    captureEnabled: all.captureEnabled === "1",
    captureProcesses: all.captureProcesses || "",
    captureDomains: all.captureDomains || "",
    captureExclude: all.captureExclude || "",
    captureExcludeDomains: all.captureExcludeDomains || "",
  };
}

const LOG_LEVELS = ["debug", "info", "warning", "error"] as const;

function splitCaptureList(raw: string) {
  return raw
    .split(/[\n,;]+/)
    .map((s) => s.trim())
    .filter(Boolean);
}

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

const DNS_PRESETS: { id: string; label: string; icon: IconName }[] = [
  { id: "system", label: "系统DNS", icon: "cpu" },
  { id: "anti-poison", label: "防污染", icon: "shield" },
  { id: "custom", label: "自定义", icon: "terminal" },
];

// dnsPresetInfo describes how a DNS preset actually behaves for the given
// kernel and TUN state, mirroring internal/compiler/dns.go (mihomo) and
// singBoxDNS in internal/compiler/singbox.go (sing-box).
function dnsPresetInfo(preset: string, kernel: string, tun: boolean): { badge: string; desc: string; note?: string } {
  const singbox = kernel === "sing-box";
  if (singbox) {
    if (tun) {
      switch (preset) {
        case "system":
          return {
            badge: "fake-ip",
            desc: "TUN 接管 DNS：直连/国内域名用系统上游真实解析，其余域名返回 fake-ip。",
            note: "TUN 下与「防污染」几乎等效，区别只在真实解析所用上游。",
          };
        case "anti-poison":
          return {
            badge: "fake-ip",
            desc: "TUN 接管 DNS：直连/国内域名用 223.5.5.5 / 119.29.29.29 真实解析，其余域名返回 fake-ip。",
          };
        case "custom":
          return {
            badge: "无 fake-ip",
            desc: "TUN 接管 DNS：转发到自定义上游并返回真实 IP；域名规则依赖 TLS/HTTP 嗅探，部分协议可能无法按域名分流。",
          };
      }
    }
    switch (preset) {
      case "system":
        return { badge: "本地解析", desc: "由内核本机解析（type: local），不启用 fake-ip。" };
      case "anti-poison":
        return {
          badge: "DoH 优先",
          desc: "国内域名走阿里/腾讯 UDP 直连，其余优先走 Cloudflare/Google DoH；DoH 不可达时回落阿里/腾讯 UDP。不启用 fake-ip。",
        };
      case "custom":
        return { badge: "真实解析", desc: "手动指定上游 DNS 服务器；不启用 fake-ip，备用列表不生效。" };
    }
  }
  if (tun) {
    switch (preset) {
      case "system":
        return {
          badge: "redir-host",
          desc: "TUN 接管 DNS：用系统上游真实解析，并记录 IP→域名映射供域名规则匹配。",
        };
      case "anti-poison":
        return {
          badge: "fake-ip",
          desc: "TUN 接管 DNS：国内域名走 223.5.5.5 / 119.29.29.29，国外域名走 DoH fallback。",
        };
      case "custom":
        return {
          badge: "redir-host",
          desc: "TUN 接管 DNS：主上游真实解析并记录 IP→域名映射，备用列表按 GEOIP CN 过滤。",
        };
    }
  }
  switch (preset) {
    case "system":
      return { badge: "系统解析", desc: "使用系统 DNS 解析，最省心。" };
    case "anti-poison":
      return { badge: "fake-ip", desc: "fake-ip + 国内/国外分流解析，适合大多数场景。" };
    case "custom":
      return { badge: "真实解析", desc: "手动指定上游 DNS 服务器，备用列表按 GEOIP CN 过滤。" };
  }
  return { badge: "", desc: "" };
}

const SETTINGS_SECTIONS = [
  ["settings-general", "基础"],
  ["settings-dns", "DNS"],
  ["settings-capture", "抓包"],
  ["settings-sub", "订阅"],
  ["settings-data", "数据"],
  ["settings-logs", "内核日志"],
  ["settings-web", "Web 访问"],
  ["settings-about", "关于"],
] as const;

export function Settings({
  initialSection,
  onNavigate,
}: {
  initialSection?: string | null;
  onNavigate?: (p: PageId) => void;
}) {
  const { t, setLang } = useT();
  const confirm = useConfirm();
  const [loading, setLoading] = useState(true);
  const [form, setForm] = useState<SettingsForm>(() => formFromSettings({}));
  const [savedPort, setSavedPort] = useState("7890");
  const [openAtLogin, setOpenAtLogin] = useState(false);
  const [info, setInfo] = useState<Info | null>(null);
  const serverMode = info?.mode === "server";
  const [status, setStatus] = useState<RuntimeStatus | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [gatewayAdvancedOpen, setGatewayAdvancedOpen] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const [logs, setLogs] = useState<LogLine[]>([]);
  const [logLevel, setLogLevel] = useState("all");
  const [logExport, setLogExport] = useState<string | null>(null);
  const [mitmwebPath, setMitmwebPath] = useState("");
  const [savedDNS, setSavedDNS] = useState({ preset: "system", nameservers: "", fallback: "" });
  const [savedCapture, setSavedCapture] = useState({
    processes: "",
    domains: "",
    exclude: "",
    excludeDomains: "",
    mitmwebPath: "",
  });

  const updateStatus = useUpdateStore((s) => s.status);
  const updatePhase = useUpdateStore((s) => s.phase);
  const updateInfo = useUpdateStore((s) => s.info);
  const updateProgress = useUpdateStore((s) => s.progress);
  const updateError = useUpdateStore((s) => s.error);
  const loadUpdateStatus = useUpdateStore((s) => s.loadStatus);
  const checkUpdate = useUpdateStore((s) => s.check);
  const installUpdate = useUpdateStore((s) => s.install);
  const setAutoCheck = useUpdateStore((s) => s.setAutoCheck);
  const setAccel = useUpdateStore((s) => s.setAccel);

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
      setMitmwebPath(all.captureMitmwebPath || "");
      setSavedDNS({
        preset: nextForm.dnsPreset,
        nameservers: nextForm.dnsNameservers.trim(),
        fallback: nextForm.dnsFallback.trim(),
      });
      setSavedCapture({
        processes: nextForm.captureProcesses.trim(),
        domains: nextForm.captureDomains.trim(),
        exclude: nextForm.captureExclude.trim(),
        excludeDomains: nextForm.captureExcludeDomains.trim(),
        mitmwebPath: (all.captureMitmwebPath || "").trim(),
      });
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

  // The update card reflects the shared store: an automatic check that ran at
  // launch may already have found a version before this page opened.
  useEffect(() => {
    void loadUpdateStatus();
  }, [loadUpdateStatus]);

  // Keep the runtime status fresh while the page is open so capture port
  // availability (mitmproxy started/stopped) is reflected live.
  useEffect(() => {
    const timer = window.setInterval(() => {
      RuntimeService.status()
        .then((st) => setStatus(st))
        .catch(() => {});
    }, 2000);
    return () => window.clearInterval(timer);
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

  // Base settings apply immediately on change instead of waiting for a save
  // button: each handler persists its own key and hot-applies it when the
  // proxy is running, rolling the form back if the backend rejects it.

  const savePort = async () => {
    const port = Number(form.mixedPort);
    if (!Number.isInteger(port) || port <= 0 || port > 65535) {
      setError(t("混合端口需为 1–65535 的整数。"));
      setForm((f) => ({ ...f, mixedPort: savedPort }));
      return;
    }
    if (String(port) === savedPort) return;
    setBusy("port");
    setError(null);
    setNotice(null);
    try {
      const st = await RuntimeService.setMixedPort(port);
      setStatus(st);
      setSavedPort(String(port));
      setNotice(
        st.running
          ? t("混合端口已切换为 {port}", { port })
          : t("混合端口已保存为 {port}，下次开启代理时生效", { port }),
      );
    } catch (e) {
      setForm((f) => ({ ...f, mixedPort: savedPort }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const changeLogLevel = async (next: string) => {
    const prev = form.logLevel;
    if (next === prev) return;
    setForm((f) => ({ ...f, logLevel: next }));
    setBusy("logLevel");
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("logLevel", next);
      let st = status;
      if (status?.running) st = await RuntimeService.reload();
      setStatus(st);
      setNotice(
        st?.running ? t("内核日志级别已热更新") : t("日志级别已保存，代理启动后生效"),
      );
    } catch (e) {
      await SettingsService.set("logLevel", prev).catch(() => {});
      setForm((f) => ({ ...f, logLevel: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const changeKernel = async (next: string) => {
    const prev = form.kernel;
    if (next === prev) return;
    setForm((f) => ({ ...f, kernel: next }));
    setBusy("kernel");
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("kernel", next);
      let st = status;
      if (status?.running) st = await RuntimeService.reload();
      setStatus(st);
      setNotice(
        st?.running
          ? t("已切换到 {kernel} 内核", { kernel: next })
          : t("代理内核已保存为 {kernel}，开启代理后生效", { kernel: next }),
      );
    } catch (e) {
      // The backend restores the previous kernel setting when the switch fails.
      setForm((f) => ({ ...f, kernel: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const toggleAllowLan = async () => {
    const prev = form.allowLan;
    const next = !prev;
    setForm((f) => ({ ...f, allowLan: next }));
    setBusy("allowLan");
    setError(null);
    setNotice(null);
    try {
      const st = await RuntimeService.setAllowLan(next);
      setStatus(st);
      setNotice(next ? t("局域网可见已开启") : t("局域网可见已关闭"));
    } catch (e) {
      setForm((f) => ({ ...f, allowLan: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const toggleTun = async () => {
    const prev = form.tunMode;
    const next = !prev;
    setForm((f) => ({ ...f, tunMode: next }));
    setBusy("tun");
    setError(null);
    setNotice(null);
    try {
      const st = await RuntimeService.setTun(next);
      setStatus(st);
      setNotice(st.running ? t("TUN 模式已切换并生效") : t("TUN 模式已保存，开启代理后生效"));
    } catch (e) {
      setForm((f) => ({ ...f, tunMode: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const toggleKernelSwitch = async (key: "udpDirect" | "rejectQuic") => {
    const prev = form[key];
    const next = !prev;
    setForm((f) => ({ ...f, [key]: next }));
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set(key, next ? "1" : "0");
      let st = status;
      if (status?.running) st = await RuntimeService.reload();
      setStatus(st);
      setNotice(st?.running ? t("已生效") : t("已保存，代理启动后生效"));
    } catch (e) {
      await SettingsService.set(key, prev ? "1" : "0").catch(() => {});
      setForm((f) => ({ ...f, [key]: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const toggleGateway = async () => {
    const prev = form.gatewayMode;
    const next = !prev;
    setForm((f) => ({ ...f, gatewayMode: next }));
    setBusy("gateway");
    setError(null);
    setNotice(null);
    try {
      const st = await RuntimeService.setGateway(next, form.gatewayInterfaces.trim(), form.gatewayLanCidrs.trim());
      setStatus(st);
      setNotice(
        st.running
          ? next
            ? t("局域网网关模式已开启并生效")
            : t("局域网网关模式已关闭")
          : next
            ? t("局域网网关模式已保存，开启代理后生效")
            : t("局域网网关模式已关闭"),
      );
    } catch (e) {
      setForm((f) => ({ ...f, gatewayMode: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const saveGatewayFields = async (interfacesVal: string, cidrsVal: string) => {
    const nextIfaces = interfacesVal.trim();
    const nextCidrs = cidrsVal.trim();
    if (nextIfaces === form.gatewayInterfaces.trim() && nextCidrs === form.gatewayLanCidrs.trim()) return;
    setBusy("gateway");
    setError(null);
    setNotice(null);
    try {
      const st = await RuntimeService.setGateway(form.gatewayMode, nextIfaces, nextCidrs);
      setStatus(st);
      setForm((f) => ({ ...f, gatewayInterfaces: nextIfaces, gatewayLanCidrs: nextCidrs }));
      setNotice(t("已保存"));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const setBoolPreference = async (key: keyof SettingsForm, setting: string) => {
    const prev = form[key] as boolean;
    const next = !prev;
    setForm((f) => ({ ...f, [key]: next }));
    setBusy(setting);
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set(setting, next ? "1" : "0");
      setNotice(t("已保存"));
    } catch (e) {
      setForm((f) => ({ ...f, [key]: prev }));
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

  // DNS and capture settings also save automatically: changes are persisted
  // immediately (dropdowns/radios/toggles) or on blur (text fields), and a
  // running kernel is reloaded so they take effect right away.

  const applyDNSSettings = async (preset: string, nameservers: string, fallback: string) => {
    const next = {
      preset,
      nameservers: nameservers.trim(),
      fallback: fallback.trim(),
    };
    if (next.preset === "custom" && !next.nameservers) {
      setError(t("自定义 DNS 至少填写一个服务器。"));
      return;
    }
    if (
      next.preset === savedDNS.preset &&
      next.nameservers === savedDNS.nameservers &&
      next.fallback === savedDNS.fallback
    ) {
      return;
    }
    const running = !!status?.running;
    setBusy("dns");
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("dnsPreset", next.preset);
      await SettingsService.set("dnsNameservers", next.nameservers);
      await SettingsService.set("dnsFallback", next.fallback);
      if (running) {
        const st = await RuntimeService.reload();
        setStatus(st);
      }
      setSavedDNS(next);
      setNotice(running ? t("DNS 设置已保存并生效") : t("DNS 设置已保存，代理启动后生效"));
    } catch (e) {
      await SettingsService.set("dnsPreset", savedDNS.preset).catch(() => {});
      await SettingsService.set("dnsNameservers", savedDNS.nameservers).catch(() => {});
      await SettingsService.set("dnsFallback", savedDNS.fallback).catch(() => {});
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const changeDNSPreset = (preset: string) => {
    if (preset === form.dnsPreset) return;
    setForm((f) => ({ ...f, dnsPreset: preset }));
    // Custom DNS needs at least one server; wait for the user to enter one
    // instead of persisting an invalid preset right away.
    if (preset === "custom" && !form.dnsNameservers.trim()) return;
    void applyDNSSettings(preset, form.dnsNameservers, form.dnsFallback);
  };

  const toggleCapture = async () => {
    const prev = form.captureEnabled;
    const next = !prev;
    setForm((f) => ({ ...f, captureEnabled: next }));
    setBusy("capture");
    setError(null);
    setNotice(null);
    try {
      if (status?.running) {
        // Enabling starts the managed mitmweb; disabling stops it.
        const st = await RuntimeService.setCaptureAndMitmweb(next);
        setStatus(st);
      } else {
        await SettingsService.set("captureEnabled", next ? "1" : "0");
        const st = await RuntimeService.status();
        setStatus(st);
        if (next) {
          try {
            await CaptureService.start();
          } catch (e) {
            setError(errorMessage(e));
          }
        } else {
          await CaptureService.stop().catch(() => {});
        }
      }
      setNotice(
        status?.running ? t("抓包设置已保存并生效") : t("抓包设置已保存，代理启动后生效"),
      );
    } catch (e) {
      setForm((f) => ({ ...f, captureEnabled: prev }));
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  // saveCaptureFilters persists the four capture scope/exclusion lists and
  // hot reloads the kernel so changes apply to new connections immediately.
  const saveCaptureFilters = () => {
    void applyCaptureFilters({
      processes: form.captureProcesses,
      domains: form.captureDomains,
      exclude: form.captureExclude,
      excludeDomains: form.captureExcludeDomains,
    });
  };

  const applyCaptureFilters = async (values: {
    processes: string;
    domains: string;
    exclude: string;
    excludeDomains: string;
  }) => {
    const next = {
      ...savedCapture,
      processes: values.processes.trim(),
      domains: values.domains.trim(),
      exclude: values.exclude.trim(),
      excludeDomains: values.excludeDomains.trim(),
    };
    if (
      next.processes === savedCapture.processes &&
      next.domains === savedCapture.domains &&
      next.exclude === savedCapture.exclude &&
      next.excludeDomains === savedCapture.excludeDomains
    ) {
      return;
    }
    const running = !!status?.running;
    setBusy("capture");
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("captureProcesses", next.processes);
      await SettingsService.set("captureDomains", next.domains);
      await SettingsService.set("captureExclude", next.exclude);
      await SettingsService.set("captureExcludeDomains", next.excludeDomains);
      if (running) {
        const st = await RuntimeService.reload();
        setStatus(st);
      }
      setSavedCapture(next);
      setNotice(
        running ? t("抓包设置已保存并生效") : t("抓包设置已保存，代理启动后生效"),
      );
    } catch (e) {
      await SettingsService.set("captureProcesses", savedCapture.processes).catch(() => {});
      await SettingsService.set("captureDomains", savedCapture.domains).catch(() => {});
      await SettingsService.set("captureExclude", savedCapture.exclude).catch(() => {});
      await SettingsService.set("captureExcludeDomains", savedCapture.excludeDomains).catch(() => {});
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const applyMitmwebPath = async () => {
    const next = mitmwebPath.trim();
    if (next === savedCapture.mitmwebPath) return;
    setBusy("mitmwebPath");
    setError(null);
    setNotice(null);
    try {
      await SettingsService.set("captureMitmwebPath", next);
      setSavedCapture((c) => ({ ...c, mitmwebPath: next }));
      setNotice(t("已保存"));
    } catch (e) {
      setMitmwebPath(savedCapture.mitmwebPath);
      setError(errorMessage(e));
    } finally {
      setBusy(null);
    }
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
      if (serverMode) {
        const payload = await DataService.export(includeNodes);
        const filename = `skate-backup-${new Date().toISOString().slice(0, 10).replace(/-/g, "")}.json`;
        downloadTextFile(filename, payload, "application/json");
        setNotice(t("已导出到 {path}", { path: filename }));
      } else {
        const path = await DataService.exportFile(includeNodes);
        if (path) setNotice(t("已导出到 {path}", { path }));
      }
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
        message: t("导入会覆盖同 ID 的代理组、路由策略与节点并合并其他配置，继续吗？"),
        confirmLabel: t("继续导入"),
        danger: true,
      }))
    )
      return;
    setBusy("import");
    setError(null);
    setNotice(null);
    try {
      let res: { groups: number; strategies: number; settings: number; subscriptions: number; nodes: number } | undefined;
      if (serverMode) {
        const text = await pickTextFile(".json,application/json");
        if (text == null) return;
        res = await DataService.import(text);
      } else {
        res = await DataService.importFile();
      }
      if (res && (res.groups || res.strategies || res.settings || res.subscriptions || res.nodes)) {
        setNotice(
          t("导入完成：代理组 {groups}、路由策略 {strategies}、设置 {settings}、订阅 {subscriptions}、节点 {nodes}", {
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

  const saveWebPassword = async () => {
    setError(null);
    if (!webPwCurrent) {
      setError(t("请输入当前密码"));
      return;
    }
    if (webPwNew.length < 6) {
      setError(t("管理密码至少需要 6 位字符"));
      return;
    }
    if (webPwNew !== webPwConfirm) {
      setError(t("两次输入的密码不一致"));
      return;
    }
    setWebPwBusy(true);
    try {
      await AuthService.changePassword(webPwCurrent, webPwNew);
      setWebPwCurrent("");
      setWebPwNew("");
      setWebPwConfirm("");
      setNotice(t("管理密码已更新，其他设备上的登录已失效"));
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setWebPwBusy(false);
    }
  };

  const logoutWeb = async () => {
    try {
      await AuthService.logout();
    } catch {
      // Ignore: reloading still lands on the gate.
    }
    window.location.reload();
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

  const [webPwCurrent, setWebPwCurrent] = useState("");
  const [webPwNew, setWebPwNew] = useState("");
  const [webPwConfirm, setWebPwConfirm] = useState("");
  const [webPwBusy, setWebPwBusy] = useState(false);
  const visibleSections = serverMode
    ? SETTINGS_SECTIONS
    : SETTINGS_SECTIONS.filter(([id]) => id !== "settings-web");
  const [activeSection, setActiveSection] = useState<string>(SETTINGS_SECTIONS[0][0]);
  useEffect(() => {
    const onScroll = () => {
      const offset = 120;
      let cur: string = SETTINGS_SECTIONS[0][0];
      for (const [id] of SETTINGS_SECTIONS) {
        const el = document.getElementById(id);
        if (el && el.getBoundingClientRect().top <= offset) cur = id;
      }
      setActiveSection(cur);
    };
    onScroll();
    window.addEventListener("scroll", onScroll, true);
    return () => window.removeEventListener("scroll", onScroll, true);
  }, [loading]);

  useEffect(() => {
    if (loading || !initialSection) return;
    const el = document.getElementById(initialSection);
    if (!el) return;
    setActiveSection(initialSection);
    const frame = window.requestAnimationFrame(() => {
      el.scrollIntoView({ behavior: "smooth", block: "start" });
    });
    return () => window.cancelAnimationFrame(frame);
  }, [loading, initialSection]);

  const cardIcon = (name: IconName) => <Icon name={name} className="size-4" />;
  const listenHost = form.allowLan ? status?.lanIp || "0.0.0.0" : "127.0.0.1";
  const captureProcessList = splitCaptureList(form.captureProcesses);
  const captureDomainList = splitCaptureList(form.captureDomains);
  const captureScopeEmpty = captureProcessList.length === 0 && captureDomainList.length === 0;
  const gatewayIfacesText = (status?.gatewayInterfaces ?? []).join(", ");
  const gatewayCidrsText = (status?.gatewayLanCidrs ?? []).join(", ");
  const gatewayMode = status?.gatewayMode;
  const gatewayModeLabel =
    gatewayMode === "bypass" ? t("旁路由（单臂）") : gatewayMode === "router" ? t("主路由") : t("自动识别");
  const gatewayHasCustom = form.gatewayInterfaces.trim() !== "" || form.gatewayLanCidrs.trim() !== "";
  const showGatewayAdvanced = gatewayAdvancedOpen || gatewayHasCustom;

  return (
    <div className="mx-auto w-full max-w-4xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="sliders" className="size-4" />}
        title={t("设置")}
        subtitle={t("端口、系统代理、DNS 与外观等全局设置。")}
      />

      <nav
        aria-label={t("设置分区")}
        className="sticky top-0 z-20 -mx-4 mb-4 border-b border-line bg-bg/95 px-4 py-2.5 backdrop-blur sm:-mx-8 sm:px-8"
      >
        <div className="flex flex-wrap gap-1.5">
          {visibleSections.map(([id, label]) => {
            const active = activeSection === id;
            return (
              <button
                key={id}
                type="button"
                aria-current={active ? "true" : undefined}
                onClick={() =>
                  document.getElementById(id)?.scrollIntoView({ behavior: "smooth", block: "start" })
                }
                className={cn(
                  "rounded-full border px-3 py-1 text-[12px] font-medium transition-colors",
                  active
                    ? "border-accent/50 bg-accent/10 text-accent"
                    : "border-line bg-panel text-muted hover:border-accent/40 hover:text-fg",
                )}
              >
                {t(label)}
              </button>
            );
          })}
        </div>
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
            className="scroll-mt-24"
            icon={cardIcon("sliders")}
            title={t("基础")}
            subtitle={t("端口、局域网共享、启动行为与界面语言。修改后立即生效。")}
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
                  onCommit={() => void savePort()}
                  disabled={busy === "port"}
                  ariaLabel={t("本地混合端口")}
                  placeholder="7890"
                  prefix={`${listenHost}:`}
                />
              </Field>
              <Field label={t("日志级别")} hint={t("仅影响诊断输出，默认 info 即可。")}>
                <Select
                  className="w-full"
                  value={form.logLevel}
                  disabled={busy === "logLevel"}
                  onChange={(e) => void changeLogLevel(e.target.value)}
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
                  disabled={busy === "kernel"}
                  onChange={(e) => void changeKernel(e.target.value)}
                >
                  <option value="sing-box">{t("sing-box（默认）")}</option>
                  <option value="mihomo">{t("mihomo（备选）")}</option>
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
                  disabled={busy === "systemProxy"}
                  onChange={() => void setBoolPreference("systemProxy", "systemProxy")}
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
                  disabled={busy === "allowLan"}
                  onChange={() => void toggleAllowLan()}
                  label={t("局域网可见")}
                />
              </ToggleRow>
              <ToggleRow
                icon="layers"
                title={t("TUN 模式")}
                description={
                  form.gatewayMode
                    ? t("网关模式会强制启用 TUN，关闭网关模式后可单独控制。")
                    : t("接管系统全部流量。启用或关闭时会重启内核，macOS 会请求管理员权限。")
                }
              >
                <Toggle
                  checked={form.tunMode || form.gatewayMode}
                  disabled={busy === "tun" || form.gatewayMode}
                  onChange={() => void toggleTun()}
                  label={t("TUN 模式")}
                />
              </ToggleRow>
              <ToggleRow
                icon="route"
                title={t("UDP 直连（不经过代理）")}
                description={t("除 DNS 外的 UDP 流量直接走本地网络，不交给代理节点。多数 Shadowsocks 节点会丢弃 UDP，转发 UDP 会卡到超时才失败；开启后 NTP、STUN 等 UDP 立即直连。")}
              >
                <Toggle
                  checked={form.udpDirect}
                  disabled={busy === "udpDirect"}
                  onChange={() => void toggleKernelSwitch("udpDirect")}
                  label={t("UDP 直连（不经过代理）")}
                />
              </ToggleRow>
              <ToggleRow
                icon="shield"
                title={t("拒绝 QUIC（强制回落 TCP）")}
                description={t("直接拒绝 TUN 上的 UDP 443（QUIC），让浏览器立即改用 TCP，不再等待 QUIC 握手超时；开启后访问 Google、YouTube 等网站会明显更快。")}
              >
                <Toggle
                  checked={form.rejectQuic}
                  disabled={busy === "rejectQuic"}
                  onChange={() => void toggleKernelSwitch("rejectQuic")}
                  label={t("拒绝 QUIC（强制回落 TCP）")}
                />
              </ToggleRow>
              {(status?.gatewaySupported ?? (info?.os === "linux" || info?.os === "darwin")) && (
                <>
                  <ToggleRow
                    icon="wifi"
                    title={t("局域网网关模式（路由器透明代理）")}
                    description={t("接管局域网设备、路由器本机与本地容器（Docker 等）的全部流量，局域网设备之间与容器访问局域网保持直连；基于 TUN + 系统防火墙（Linux iptables / macOS pf），无需 TPROXY，需要管理员权限（桌面端会请求系统提权）。开启时自动启用 TUN。")}
                  >
                    <Toggle
                      checked={form.gatewayMode}
                      disabled={busy === "gateway"}
                      onChange={() => void toggleGateway()}
                      label={t("局域网网关模式")}
                    />
                  </ToggleRow>
                  {form.gatewayMode && (
                    <div className="space-y-3 px-4 py-4">
                      <div className="rounded-xl border border-line bg-panel-2/40 px-3.5 py-3">
                        <div className="flex flex-wrap items-center gap-2">
                          <Badge tone={gatewayMode === "bypass" ? "cyan" : gatewayMode === "router" ? "ok" : "neutral"}>
                            {gatewayModeLabel}
                          </Badge>
                          <span className="text-[12px] font-medium text-fg">
                            {gatewayIfacesText
                              ? t("已自动识别：接口 {ifaces}，局域网网段 {cidrs}", {
                                  ifaces: gatewayIfacesText,
                                  cidrs: gatewayCidrsText || t("自动推算"),
                                })
                              : t("正在自动识别局域网接口与网段…")}
                          </span>
                        </div>
                        <p className="mt-1.5 text-[11px] leading-relaxed text-faint">
                          {t("默认无需填写：单网口设备会自动识别为旁路由，多网口路由器会自动识别为主路由；局域网设备把网关与 DNS 指向本机 IP 即可，网段内互访保持直连。")}
                        </p>
                      </div>
                      <button
                        type="button"
                        className="inline-flex items-center gap-1 text-[12px] font-medium text-accent hover:underline"
                        onClick={() => setGatewayAdvancedOpen((v) => !v)}
                      >
                        {showGatewayAdvanced ? t("收起手动配置") : t("手动指定接口与网段（高级）")}
                      </button>
                      {showGatewayAdvanced && (
                        <div className="grid gap-3 sm:grid-cols-2">
                          <Field label={t("局域网接口")} hint={t("不填则使用上方自动识别结果；逗号分隔，例如 br-lan, docker0。")}>
                            <input
                              className={inputCls}
                              value={form.gatewayInterfaces}
                              placeholder={gatewayIfacesText || t("留空自动识别")}
                              onChange={(e) => setForm((f) => ({ ...f, gatewayInterfaces: e.target.value }))}
                              onBlur={(e) => void saveGatewayFields(e.target.value, form.gatewayLanCidrs)}
                            />
                          </Field>
                          <Field label={t("局域网网段")} hint={t("不填则按接口地址自动推算；逗号分隔，例如 192.168.1.0/24。")}>
                            <input
                              className={inputCls}
                              value={form.gatewayLanCidrs}
                              placeholder={gatewayCidrsText || t("留空自动推算")}
                              onChange={(e) => setForm((f) => ({ ...f, gatewayLanCidrs: e.target.value }))}
                              onBlur={(e) => void saveGatewayFields(form.gatewayInterfaces, e.target.value)}
                            />
                          </Field>
                        </div>
                      )}
                    </div>
                  )}
                </>
              )}
              {!serverMode && (
                <>
                  <ToggleRow
                    icon="dashboard"
                    title={t("关闭窗口时最小化到托盘")}
                    description={t("从托盘菜单可重新打开窗口或退出应用。")}
                  >
                    <Toggle
                      checked={form.closeToTray}
                      disabled={busy === "closeToTray"}
                      onChange={() => void setBoolPreference("closeToTray", "closeToTray")}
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
                </>
              )}
              <ToggleRow
                icon="zap"
                title={t("启动时自动开启代理")}
                description={t("应用启动后自动启动代理服务，并沿用当前 TUN 与系统代理设置。")}
              >
                <Toggle
                  checked={form.autoStartProxy}
                  disabled={busy === "autoStartProxy"}
                  onChange={() => void setBoolPreference("autoStartProxy", "autoStartProxy")}
                  label={t("启动时自动开启代理")}
                />
              </ToggleRow>
            </div>
          </Card>

          <Card
            id="settings-dns"
            className="scroll-mt-24"
            icon={cardIcon("wifi")}
            title={t("DNS")}
            subtitle={t("规则模式下解析域名的方式。修改后立即热加载到运行中的内核。")}
          >
            <p className="mb-3 text-[11px] leading-relaxed text-muted">
              {status?.running
                ? t("以下按当前生效的「{kernel} · TUN {tun}」显示实际行为。", {
                    kernel: status.kernel || form.kernel,
                    tun: status.tun ? t("开") : t("关"),
                  })
                : t("以下按当前配置的「{kernel} · TUN {tun}」显示实际行为。", {
                    kernel: form.kernel,
                    tun: form.tunMode ? t("开") : t("关"),
                  })}
            </p>
            <div className="grid gap-2.5 sm:grid-cols-3">
              {DNS_PRESETS.map((preset) => {
                const active = form.dnsPreset === preset.id;
                const info = dnsPresetInfo(preset.id, form.kernel, form.tunMode);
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
                      disabled={busy === "dns"}
                      onChange={() => changeDNSPreset(preset.id)}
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
                    {info.badge && (
                      <span className="inline-flex w-fit items-center rounded-md border border-line bg-panel px-1.5 py-0.5 font-mono text-[10px] text-muted">
                        {t(info.badge)}
                      </span>
                    )}
                    <span className="text-[11px] leading-relaxed text-muted">{t(info.desc)}</span>
                    {info.note && <span className="text-[11px] leading-relaxed text-muted/80">{t(info.note)}</span>}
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
                    disabled={busy === "dns"}
                    onChange={(e) => setForm((f) => ({ ...f, dnsNameservers: e.target.value }))}
                    onBlur={() =>
                      void applyDNSSettings("custom", form.dnsNameservers, form.dnsFallback)
                    }
                    rows={3}
                    placeholder={"223.5.5.5\nhttps://dns.alidns.com/dns-query"}
                    className={cn(inputCls, "resize-y font-mono text-[12px]")}
                  />
                </Field>
                <Field label={t("备用 DNS 服务器（可选）")}>
                  <textarea
                    value={form.dnsFallback}
                    disabled={busy === "dns"}
                    onChange={(e) => setForm((f) => ({ ...f, dnsFallback: e.target.value }))}
                    onBlur={() =>
                      void applyDNSSettings("custom", form.dnsNameservers, form.dnsFallback)
                    }
                    rows={3}
                    placeholder="https://1.1.1.1/dns-query"
                    className={cn(inputCls, "resize-y font-mono text-[12px]")}
                  />
                </Field>
              </div>
            )}
          </Card>

          <Card
            id="settings-capture"
            className="scroll-mt-24"
            icon={cardIcon("search")}
            title={t("抓包（mitmproxy）")}
            subtitle={t("把命中范围的 TCP 流量（TUN 入站与代理端口入站）交给本机 mitmproxy 解密，再经回程端口回到 skate 按策略路由。")}
          >
            <div className="divide-y divide-line overflow-hidden rounded-xl border border-line bg-panel-2/30">
              <ToggleRow
                icon="search"
                title={t("启用抓包")}
                description={t("对 TUN 入站和代理端口入站的 TCP 流量生效；开启时自动启动 mitmweb，关闭时自动停止。抓包端口与回程端口由 skate 自动随机分配，无需配置。")}
              >
                <Toggle
                  checked={form.captureEnabled}
                  disabled={busy === "capture"}
                  onChange={() => void toggleCapture()}
                  label={t("启用抓包")}
                />
              </ToggleRow>
            </div>
            <div className="mt-3 rounded-xl border border-line bg-panel-2/30 p-3">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[12px] font-medium text-fg">{t("当前抓包范围")}</span>
                <Badge tone={captureScopeEmpty ? "accent" : "cyan"}>
                  {captureScopeEmpty
                    ? t("全部应用")
                    : t("指定范围 · {p} 个应用 · {d} 个域名", {
                        p: captureProcessList.length,
                        d: captureDomainList.length,
                      })}
                </Badge>
                {onNavigate && (
                  <button
                    type="button"
                    onClick={() => onNavigate("connections")}
                    className={cn(smallBtnCls, "ml-auto h-7 px-2 text-[11px]")}
                  >
                    <Icon name="activity" className="size-3" />
                    {t("去活动连接页快速选择")}
                  </button>
                )}
              </div>
              {captureScopeEmpty ? (
                <p className="mt-2 text-pretty text-[11px] leading-relaxed text-muted">
                  {t("未填写进程或域名时，抓包作用于全部应用的 TCP 流量（排除项仍然生效）。在「活动连接」页对任意应用点「抓包」→「仅抓此应用」，即可一键把范围缩小到该应用。")}
                </p>
              ) : (
                <div className="mt-2 flex flex-wrap gap-1.5">
                  {captureProcessList.map((name) => (
                    <span
                      key={`proc:${name}`}
                      title={name}
                      className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-line bg-panel px-2 py-1 text-[11px] text-fg"
                    >
                      <Icon name="cpu" className="size-3 shrink-0 text-muted" />
                      <span className="max-w-44 truncate">{name}</span>
                    </span>
                  ))}
                  {captureDomainList.map((domain) => (
                    <span
                      key={`domain:${domain}`}
                      title={domain}
                      className="inline-flex max-w-full items-center gap-1.5 rounded-lg border border-line bg-panel px-2 py-1 text-[11px] text-fg"
                    >
                      <Icon name="globe" className="size-3 shrink-0 text-muted" />
                      <span className="max-w-44 truncate">{domain}</span>
                    </span>
                  ))}
                  <span className="w-full text-pretty text-[11px] leading-relaxed text-muted">
                    {t("只有命中上述应用或域名的 TCP 流量会经过 mitmproxy；进程与域名之间是「任一命中」关系。")}
                  </span>
                </div>
              )}
            </div>
            {form.captureEnabled && status?.running && status?.capture && (
              <p className="mt-3 flex items-center gap-1.5 rounded-lg bg-ok/8 px-2.5 py-2 text-[12px] text-ok">
                <Icon name="check" className="size-3.5 shrink-0" />
                {t("抓包已生效：捕获流量发往 127.0.0.1:{port}，mitmproxy 上游指向 127.0.0.1:{reentry}。", {
                  port: String(status?.capturePort || "随机端口"),
                  reentry: String(status?.captureReentryPort || "随机端口"),
                })}
              </p>
            )}
            {form.captureEnabled && status?.running && !status?.capture && (
              <p className="mt-3 flex items-center gap-1.5 rounded-lg bg-warn/8 px-2.5 py-2 text-[12px] text-warn">
                <Icon name="alert" className="size-3.5 shrink-0" />
                {t("抓包端口未启动（mitmproxy 未监听），已回落到默认路由。")}
              </p>
            )}
            <div className="mt-4 grid gap-4 sm:grid-cols-2">
              <Field
                label={t("抓包进程名（每行一个，可选）")}
                hint={t("例如 WeChat.exe（Windows）或 WeChat（macOS）；留空且域名也为空时捕获 TUN 与代理端口的全部 TCP。域名与进程满足任一即抓包。也可以在「活动连接」页按应用一键设为仅抓该应用。")}
              >
                <textarea
                  value={form.captureProcesses}
                  disabled={busy === "capture"}
                  onChange={(e) => setForm((f) => ({ ...f, captureProcesses: e.target.value }))}
                  onBlur={saveCaptureFilters}
                  rows={3}
                  placeholder={"WeChat.exe\nchrome.exe"}
                  className={cn(inputCls, "resize-y font-mono text-[12px]")}
                />
              </Field>
              <Field
                label={t("抓包域名后缀（每行一个，可选）")}
                hint={t("例如 example.com 会匹配 example.com 及其子域；前缀点会被忽略。")}
              >
                <textarea
                  value={form.captureDomains}
                  disabled={busy === "capture"}
                  onChange={(e) => setForm((f) => ({ ...f, captureDomains: e.target.value }))}
                  onBlur={saveCaptureFilters}
                  rows={3}
                  placeholder={"example.com\napi.example.com"}
                  className={cn(inputCls, "resize-y font-mono text-[12px]")}
                />
              </Field>
            </div>
            <div className="mt-4 grid gap-4 sm:grid-cols-2">
              <Field
                label={t("排除抓包（每行一个进程名或应用路径，可选）")}
                hint={t("命中的应用不经过 mitmproxy，按正常路由转发，适合带有证书固定（SSL pinning）的应用；绝对路径（以 / 或盘符开头，如 /Applications/Lark.app/）按前缀匹配，否则按进程名匹配。也可以在「活动连接」页的「抓包」菜单里一键排除。")}
              >
                <textarea
                  value={form.captureExclude}
                  disabled={busy === "capture"}
                  onChange={(e) => setForm((f) => ({ ...f, captureExclude: e.target.value }))}
                  onBlur={saveCaptureFilters}
                  rows={3}
                  placeholder={"/Applications/Lark.app/\nWeChat"}
                  className={cn(inputCls, "resize-y font-mono text-[12px]")}
                />
              </Field>
              <Field
                label={t("排除抓包域名 / IP（每行一个，可选）")}
                hint={t("域名按后缀匹配（含子域），IP 按单地址匹配，CIDR 如 10.0.0.0/8 按网段匹配；这些目标不经过 mitmproxy，适合只知道被固定接口、但不想整应用豁免的情况。在「活动连接」页的连接行点「抓包」可按域名或 IP 一键排除。")}
              >
                <textarea
                  value={form.captureExcludeDomains}
                  disabled={busy === "capture"}
                  onChange={(e) => setForm((f) => ({ ...f, captureExcludeDomains: e.target.value }))}
                  onBlur={saveCaptureFilters}
                  rows={3}
                  placeholder={"feishu.cn\nopen.feishu.cn"}
                  className={cn(inputCls, "resize-y font-mono text-[12px]")}
                />
              </Field>
            </div>
            <div className="mt-4">
              <Field
                label={t("mitmweb 可执行文件路径（可选）")}
                hint={t("留空时自动在 PATH 与常见安装目录（/opt/homebrew/bin、/usr/local/bin、~/.local/bin 等）中查找，也可手动填写 mitmweb 的完整路径。")}
              >
                <input
                  value={mitmwebPath}
                  disabled={busy === "mitmwebPath"}
                  onChange={(e) => setMitmwebPath(e.target.value)}
                  onBlur={() => void applyMitmwebPath()}
                  placeholder="/opt/homebrew/bin/mitmweb"
                  className={cn(inputCls, "flex-1 font-mono text-[12px]")}
                />
              </Field>
            </div>
            <CapturePanel capturePort={status?.capturePort} captureReentryPort={status?.captureReentryPort} />
            <ul className="mt-3 space-y-1 text-[11px] leading-relaxed text-faint">
              <li>{t("• 解密 HTTPS 需要把 mitmproxy 的 CA 证书安装为系统受信任根证书（Windows 需管理员权限）。")}</li>
              <li>{t("• 使用了证书固定（pinning）的应用会因证书校验失败而无法访问；把它加到上方「排除抓包」，或在「活动连接」页的「抓包」菜单中把它排除。")}</li>
              <li>{t("• 抓包开启时会拒绝 TUN 与代理端口上的 UDP 443（QUIC），让应用回落到 TCP。")}</li>
              <li>{t("• mitmproxy 解包后的请求会以 mitmproxy 进程身份进入回程端口，按进程分流的规则不会保留原应用进程名。")}</li>
            </ul>
          </Card>

          <Card
            id="settings-sub"
            className="scroll-mt-24"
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
              <Field label={t("默认 User-Agent（自动模式下最先尝试）")}>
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
            className="scroll-mt-24"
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
                title={t("合并并覆盖同 ID 的路由策略与节点。")}
              >
                <Icon name="upload" className="mt-0.5 size-4 shrink-0 text-cyan" />
                <span>
                  <span className="block text-[13px] font-medium text-fg">{t("导入备份")}</span>
                  <span className="mt-0.5 block text-[11px] leading-relaxed text-muted">{t("合并并覆盖同 ID 的路由策略与节点。")}</span>
                </span>
              </button>
            </div>
          </Card>

          <Card
            id="settings-logs"
            className="scroll-mt-24"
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

          {serverMode && (
            <Card
              id="settings-web"
              className="scroll-mt-24"
              icon={cardIcon("lock")}
              title={t("Web 访问")}
              subtitle={t("管理 Web 控制台的登录密码。忘记密码可在服务端执行 skate serve --reset-password 重置。")}
              actions={
                <button type="button" onClick={() => void logoutWeb()} className={dangerBtnCls}>
                  <Icon name="logout" className="size-3.5" />
                  {t("退出登录")}
                </button>
              }
            >
              <div className="grid gap-4 sm:grid-cols-3">
                <Field label={t("当前密码")}>
                  <input
                    type="password"
                    value={webPwCurrent}
                    autoComplete="current-password"
                    onChange={(e) => setWebPwCurrent(e.target.value)}
                    className={inputCls}
                    placeholder={t("当前管理密码")}
                    disabled={webPwBusy}
                  />
                </Field>
                <Field label={t("新密码")}>
                  <input
                    type="password"
                    value={webPwNew}
                    autoComplete="new-password"
                    onChange={(e) => setWebPwNew(e.target.value)}
                    className={inputCls}
                    placeholder={t("至少 6 位字符")}
                    disabled={webPwBusy}
                  />
                </Field>
                <Field label={t("确认新密码")}>
                  <input
                    type="password"
                    value={webPwConfirm}
                    autoComplete="new-password"
                    onChange={(e) => setWebPwConfirm(e.target.value)}
                    className={inputCls}
                    placeholder={t("再次输入新密码")}
                    disabled={webPwBusy}
                  />
                </Field>
              </div>
              <div className="mt-4 flex items-center justify-between gap-3">
                <p className="text-[11px] leading-relaxed text-faint">
                  {t("修改密码后，其他设备上的登录会话会立即失效。")}
                </p>
                <button
                  type="button"
                  className={primaryBtnCls}
                  disabled={webPwBusy || !webPwCurrent || !webPwNew || !webPwConfirm}
                  onClick={() => void saveWebPassword()}
                >
                  {webPwBusy && <Spinner className="size-3.5" />}
                  {t("修改密码")}
                </button>
              </div>
            </Card>
          )}

          <Card
            id="settings-about"
            className="scroll-mt-24"
            icon={cardIcon("info")}
            title={t("关于")}
            subtitle={t("应用版本与数据位置。")}
            actions={
              serverMode ? undefined : (
                <button type="button" onClick={() => void quitApp()} className={dangerBtnCls}>
                  <Icon name="power" className="size-3.5" />
                  {t("退出 skate")}
                </button>
              )
            }
          >
            <dl className="grid grid-cols-[auto_1fr] gap-x-6 gap-y-3 text-[13px]">
              <dt className="text-muted">{t("版本信息")}</dt>
              <dd className="font-mono text-[12px] text-fg">
                skate {info?.version ?? "—"} · {info ? `${info.os}/${info.arch}` : "—"}
              </dd>
              <dt className="text-muted">{t("内核")}</dt>
              <dd className="font-mono text-[12px] text-fg">
                {status?.kernel || "sing-box"}
                {status?.kernelVersion ? ` · ${status.kernelVersion}` : ""}
              </dd>
              <dt className="text-muted">{t("数据目录")}</dt>
              <dd className="flex items-center gap-1">
                <span className="min-w-0 flex-1 break-all font-mono text-[12px] text-fg">{info?.dataDir || "—"}</span>
                {info?.dataDir && <CopyButton text={info.dataDir} label={t("复制")} />}
              </dd>
            </dl>

            {!serverMode && (
            <div className="mt-5 rounded-xl border border-line bg-panel-2/30 p-4">
              <div className="flex flex-wrap items-start gap-3">
                <div className="min-w-0 flex-1">
                  <div className="text-[13px] font-medium text-fg">{t("软件更新")}</div>
                  <p className="mt-0.5 text-[11px] leading-relaxed text-muted">
                    {updateStatus == null
                      ? t("读取更新状态…")
                      : !updateStatus.enabled
                        ? t("当前构建不支持自动更新，请到 GitHub Releases 手动下载。")
                        : updatePhase === "checking"
                          ? t("正在检查新版本…")
                          : updateInfo?.hasUpdate
                            ? `${t("发现新版本")} v${updateInfo.version}`
                            : updatePhase === "error"
                              ? t("检查更新失败")
                              : t("已是最新版本")}
                  </p>
                </div>
                <button
                  type="button"
                  className={smallBtnCls}
                  disabled={
                    !updateStatus?.enabled ||
                    updatePhase === "checking" ||
                    updatePhase === "downloading" ||
                    updatePhase === "installing" ||
                    updatePhase === "restarting"
                  }
                  onClick={() => void checkUpdate(true)}
                >
                  {updatePhase === "checking" ? (
                    <Spinner className="size-3" />
                  ) : (
                    <Icon name="refresh" className="size-3.5" />
                  )}
                  {updatePhase === "checking" ? t("检查中…") : t("检查更新")}
                </button>
              </div>

              {updatePhase === "error" && updateError && (
                <p className="mt-3 rounded-lg border border-danger/25 bg-danger/10 p-2.5 text-[11px] leading-relaxed text-danger">
                  {updateError}
                </p>
              )}

              {updateInfo?.hasUpdate && updatePhase !== "idle" && updatePhase !== "checking" && (
                <div className="mt-3 space-y-3">
                  {updateInfo.notes && (
                    <div className="max-h-40 overflow-y-auto rounded-lg border border-line bg-bg/40 p-2.5 font-mono text-[11px] leading-relaxed whitespace-pre-wrap text-muted">
                      {updateInfo.notes}
                    </div>
                  )}
                  {(updatePhase === "downloading" ||
                    updatePhase === "installing" ||
                    updatePhase === "restarting") && (
                    <div>
                      <div className="h-1.5 overflow-hidden rounded-full bg-panel-2">
                        <div
                          className="h-full rounded-full bg-accent transition-[width] duration-300"
                          style={{ width: updatePercent(updateProgress) == null ? "35%" : `${updatePercent(updateProgress)}%` }}
                        />
                      </div>
                      <p className="mt-1.5 text-[11px] text-muted">
                        {updatePhase === "downloading"
                          ? updateProgress && updateProgress.total > 0
                            ? `${t("正在下载更新…")} ${formatBytes(updateProgress.downloaded)} / ${formatBytes(updateProgress.total)}`
                            : t("正在下载更新…")
                          : t("正在安装更新，应用即将重启…")}
                      </p>
                    </div>
                  )}
                  <button
                    type="button"
                    className={primaryBtnCls}
                    disabled={updatePhase !== "available"}
                    onClick={() => void installUpdate()}
                  >
                    <Icon name="download" className="size-3.5" />
                    {updatePhase === "available" ? t("立即更新") : t("更新中…")}
                  </button>
                </div>
              )}

              <div className="mt-4 divide-y divide-line overflow-hidden rounded-lg border border-line bg-panel">
                <ToggleRow
                  icon="download"
                  title={t("自动检查更新")}
                  description={t("启动时检查 GitHub Releases 上的新版本。")}
                >
                  <Toggle
                    checked={updateStatus?.autoCheck ?? true}
                    disabled={!updateStatus?.enabled}
                    onChange={() => void setAutoCheck(!(updateStatus?.autoCheck ?? true))}
                    label={t("自动检查更新")}
                  />
                </ToggleRow>
                <ToggleRow
                  icon="globe"
                  title={t("GitHub 加速站")}
                  description={t("访问 GitHub 时自动并发尝试 gh-proxy 等加速站。")}
                >
                  <Toggle
                    checked={updateStatus?.accel ?? true}
                    onChange={() => void setAccel(!(updateStatus?.accel ?? true))}
                    label={t("GitHub 加速站")}
                  />
                </ToggleRow>
              </div>
            </div>
            )}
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
