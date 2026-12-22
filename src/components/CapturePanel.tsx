import { useCallback, useEffect, useState } from "react";
import { CaptureService, type CAStatus, type Status as CaptureStatus } from "../mygo";
import { Icon } from "./Icon";
import { Alert, Badge, CopyButton, Spinner, cn, dangerBtnCls, primaryBtnCls, smBtn, smallBtnCls } from "./ui";
import { useConfirm } from "./Confirm";
import { errorMessage } from "../lib/format";
import { t, useT } from "../lib/i18n";

/**
 * CapturePanel manages the local mitmweb process and the mitmproxy CA
 * certificate trust state for TUN packet capture.
 */
export function CapturePanel({
  capturePort,
  captureReentryPort,
}: {
  capturePort?: number;
  captureReentryPort?: number;
}) {
  useT();
  const confirm = useConfirm();
  const [status, setStatus] = useState<CaptureStatus | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);

  const refresh = useCallback(async () => {
    try {
      const st = await CaptureService.status();
      setStatus(st);
    } catch {
      // Ignore polling errors.
    }
  }, []);

  useEffect(() => {
    void refresh();
    const timer = window.setInterval(() => void refresh(), 2000);
    return () => window.clearInterval(timer);
  }, [refresh]);

  const act = async (key: string, fn: () => Promise<CaptureStatus>, okMessage: string) => {
    setBusy(key);
    setError(null);
    setNotice(null);
    try {
      const st = await fn();
      setStatus(st);
      setNotice(okMessage);
    } catch (e) {
      setError(errorMessage(e));
      await refresh();
    } finally {
      setBusy(null);
    }
  };

  const start = async () => {
    setBusy("start");
    setError(null);
    setNotice(null);
    try {
      const st = await CaptureService.start();
      setStatus(st);
      const webURL = st.webUrl || (st.webPort ? `http://127.0.0.1:${st.webPort}` : "");
      setNotice(
        t("mitmweb 已启动：抓包端口 127.0.0.1:{port}，Web 界面 {url}", {
          port: String(st.port),
          url: webURL,
        }),
      );
    } catch (e) {
      setError(errorMessage(e));
      await refresh();
    } finally {
      setBusy(null);
    }
  };
  const stop = () => act("stop", () => CaptureService.stop(), t("mitmweb 已停止"));
  const installCA = () =>
    act("install", () => CaptureService.installCA(), t("mitmproxy CA 证书已加入受信任根证书"));
  const uninstallCA = async () => {
    if (
      !(await confirm({
        title: t("移除 mitmproxy CA 证书"),
        message: t("移除后 HTTPS 抓包将无法解密，直到重新安装证书。继续吗？"),
        confirmLabel: t("移除"),
        danger: true,
      }))
    )
      return;
    await act("uninstall", () => CaptureService.uninstallCA(), t("mitmproxy CA 证书已移除"));
  };

  const ca: CAStatus | undefined = status?.ca;
  // Show the effective ports: the managed mitmweb gets random ports for both
  // its proxy and web listeners via explicit flags, and its upstream is the
  // reentry port skate allocates for the kernel's capture config.
  const activePort = status?.port ? String(status.port) : capturePort ? String(capturePort) : t("随机端口");
  const activeWebPort = status?.webPort ? String(status.webPort) : t("随机端口");
  const randomPort = t("随机空闲端口");
  const portArg = status?.running && status.port ? status.port : "<" + randomPort + ">";
  const webArg = status?.running && status.webPort ? status.webPort : "<" + randomPort + ">";
  const command = `mitmweb --listen-port ${portArg} --web-port ${webArg} --mode upstream:http://127.0.0.1:${
    status?.reentryPort || captureReentryPort || "<" + randomPort + ">"
  }`;
  const webURL = status?.webUrl
    ? `${status.webUrl}/?token=skate`
    : status?.webPort
      ? `http://127.0.0.1:${status.webPort}/?token=skate`
      : "http://127.0.0.1:<随机端口>/?token=skate";

  return (
    <div className="mt-4 space-y-3">
      <div className="rounded-xl border border-line bg-panel-2/30 p-3.5">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[13px] font-medium text-fg">{t("mitmproxy 进程")}</span>
          {status ? (
            status.running ? (
              <Badge tone="ok" dot>
                {t("运行中")} · PID {status.pid}
              </Badge>
            ) : status.listening ? (
              <Badge tone="ok" dot>
                {t("端口监听中（外部启动）")}
              </Badge>
            ) : (
              <Badge tone="neutral">{t("未运行")}</Badge>
            )
          ) : (
            <Spinner className="size-3" />
          )}
          {status && !status.mitmwebFound && !status.listening && <Badge tone="warn">{t("未找到 mitmweb")}</Badge>}
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {status?.running ? (
              <button type="button" disabled={busy !== null} onClick={() => void stop()} className={cn(dangerBtnCls, smBtn)}>
                {busy === "stop" ? <Spinner className="size-3" /> : <Icon name="stop" className="size-3" />}
                {t("停止 mitmweb")}
              </button>
            ) : (
              <button
                type="button"
                disabled={busy !== null || !status?.mitmwebFound || status?.listening}
                onClick={() => void start()}
                className={cn(primaryBtnCls, smBtn)}
                title={!status?.mitmwebFound ? t("未检测到 mitmweb，请先安装 mitmproxy") : undefined}
              >
                {busy === "start" ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="play" className="size-3" />}
                {t("启动 mitmweb")}
              </button>
            )}
            {status?.listening && (
              <CopyButton text={webURL} label={t("复制 Web 界面地址（含令牌）")} />
            )}
          </div>
        </div>
        {status && (
          <p className="mt-2 text-[11px] leading-relaxed text-faint">
            {status.mitmwebFound && (
              <>
                {t("mitmweb 路径：")}
                <span className="font-mono text-muted">{status.mitmwebPath}</span>
                {" · "}
              </>
            )}
            {t("抓包端口 127.0.0.1:{port}", { port: activePort })}
            {" · "}
            {t("Web 端口 {port}", { port: activeWebPort })}
            {" · "}
            {t("Web 界面 {url}", { url: status.webUrl || "—" })}
            {status.lastError ? ` · ${status.lastError}` : ""}
          </p>
        )}
        {status && !status.mitmwebFound && (
          <div className="mt-2">
            <Alert tone="warn">{t(status.installHint || "未检测到 mitmweb，可执行 brew install mitmproxy（macOS）或 pipx install mitmproxy 安装。")}</Alert>
          </div>
        )}
      </div>

      <div className="rounded-xl border border-line bg-panel-2/30 p-3.5">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-[13px] font-medium text-fg">{t("mitmproxy CA 证书")}</span>
          {ca?.supported ? (
            !ca.certExists ? (
              <Badge tone="neutral">{t("尚未生成（启动一次 mitmweb 后生成）")}</Badge>
            ) : ca.trusted ? (
              <Badge tone="ok" dot>
                {t("已受信任")}
              </Badge>
            ) : (
              <Badge tone="warn">{t("未受信任")}</Badge>
            )
          ) : (
            <Badge tone="neutral">{t("当前平台需手动信任证书")}</Badge>
          )}
          <div className="ml-auto flex flex-wrap items-center gap-2">
            {ca?.supported && ca.certExists && !ca.trusted && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void installCA()}
                className={cn(primaryBtnCls, smBtn)}
              >
                {busy === "install" ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="shield" className="size-3" />}
                {t("安装并信任证书")}
              </button>
            )}
            {ca?.supported && ca.trusted && (
              <button
                type="button"
                disabled={busy !== null}
                onClick={() => void uninstallCA()}
                className={cn(dangerBtnCls, smBtn)}
              >
                {busy === "uninstall" ? <Spinner className="size-3" /> : <Icon name="trash" className="size-3" />}
                {t("移除证书")}
              </button>
            )}
            {ca?.certExists && ca.certPath && <CopyButton text={ca.certPath} label={t("复制证书路径")} />}
          </div>
        </div>
        {ca?.certPath && (
          <p className="mt-2 break-all font-mono text-[11px] text-muted">{ca.certPath}</p>
        )}
        {!ca?.supported && (
          <p className="mt-2 text-[11px] leading-relaxed text-faint">
            {t("可手动将证书加入系统受信任根证书：Linux 可复制到 /usr/local/share/ca-certificates 后执行 update-ca-certificates。")}
          </p>
        )}
        {ca?.error && <p className="mt-2 text-[12px] text-danger">{ca.error}</p>}
      </div>

      {error && <Alert tone="danger">{error}</Alert>}
      {notice && !error && (
        <Alert tone="ok" onDismiss={() => setNotice(null)} dismissLabel={t("关闭")}>
          {notice}
        </Alert>
      )}

      <details className="rounded-xl border border-line bg-bg/60 p-3 text-[12px]">
        <summary className="cursor-pointer text-muted select-none hover:text-fg">{t("手动启动命令（不使用自动管理时）")}</summary>
        <div className="mt-2 flex items-center justify-between gap-2">
          <code className="min-w-0 flex-1 break-all font-mono text-[12px] text-fg">{command}</code>
          <CopyButton text={command} label={t("复制命令")} />
        </div>
      </details>
    </div>
  );
}
