import { useState } from "react";
import { NodesService, type AddNodeRequest, type PreviewResult, type SubscriptionInfo } from "../mygo";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import { Alert, Badge, Field, Segmented, cn, inputCls, primaryBtnCls, smallBtnCls } from "./ui";
import { UserAgentField } from "./UserAgentField";
import { t as tr, useT } from "../lib/i18n";
import { errorMessage } from "../lib/format";

type Tab = "subscription" | "links" | "manual";

const MANUAL_PROTOCOLS: { id: string; label: string }[] = [
  { id: "vless", label: "VLESS" },
  { id: "vmess", label: "VMess" },
  { id: "trojan", label: "Trojan" },
  { id: "ss", label: "Shadowsocks" },
  { id: "hysteria2", label: "Hysteria2" },
  { id: "tuic", label: "TUIC" },
  { id: "anytls", label: "AnyTLS" },
  { id: "socks", label: "SOCKS5" },
  { id: "http", label: "HTTP" },
];

const SS_METHODS = [
  "aes-128-gcm",
  "aes-192-gcm",
  "aes-256-gcm",
  "chacha20-ietf-poly1305",
  "xchacha20-ietf-poly1305",
  "2022-blake3-aes-128-gcm",
  "2022-blake3-aes-256-gcm",
  "2022-blake3-chacha20-poly1305",
  "none",
];

const TRANSPORTS = ["tcp", "ws", "grpc", "http", "h2", "quic", "httpupgrade", "xhttp"];

type ManualForm = {
  name: string;
  protocol: string;
  server: string;
  port: string;
  uuid: string;
  password: string;
  username: string;
  method: string;
  flow: string;
  alterId: string;
  security: string;
  plugin: string;
  pluginOpts: string;
  transport: string;
  host: string;
  path: string;
  serviceName: string;
  mode: string;
  tls: boolean;
  sni: string;
  insecure: boolean;
  fingerprint: string;
  alpn: string;
  publicKey: string;
  shortId: string;
  spiderX: string;
};

function emptyManualForm(protocol = "vless"): ManualForm {
  return {
    name: "",
    protocol,
    server: "",
    port: "",
    uuid: "",
    password: "",
    username: "",
    method: "chacha20-ietf-poly1305",
    flow: "",
    alterId: "",
    security: "auto",
    plugin: "",
    pluginOpts: "",
    transport: "tcp",
    host: "",
    path: "",
    serviceName: "",
    mode: "",
    tls: protocol === "trojan" || protocol === "hysteria2" || protocol === "tuic" || protocol === "anytls",
    sni: "",
    insecure: false,
    fingerprint: "",
    alpn: "",
    publicKey: "",
    shortId: "",
    spiderX: "",
  };
}

function manualPayload(f: ManualForm): AddNodeRequest {
  const proto = f.protocol;
  const req: AddNodeRequest = {
    name: f.name.trim() || `${f.server.trim()}:${f.port.trim()}`,
    protocol: proto,
    server: f.server.trim(),
    port: Number(f.port),
  };
  if (proto === "vless" || proto === "vmess" || proto === "tuic") req.uuid = f.uuid.trim();
  if (proto === "vmess") {
    req.alterId = Number(f.alterId || "0");
    req.security = f.security.trim();
  }
  if (proto === "vless") req.flow = f.flow.trim();
  if (proto === "trojan" || proto === "anytls" || proto === "socks" || proto === "http" || proto === "hysteria2" || proto === "tuic") {
    req.password = f.password;
  }
  if ((proto === "socks" || proto === "http") && f.username.trim() !== "") req.username = f.username.trim();
  if (proto === "ss") {
    req.method = f.method;
    req.password = f.password;
    req.plugin = f.plugin.trim();
    req.pluginOpts = f.pluginOpts.trim();
  }
  if (proto === "vless" || proto === "vmess" || proto === "trojan") {
    req.transport = f.transport === "tcp" ? "" : f.transport;
    req.host = f.host.trim();
    req.path = f.path.trim();
    req.serviceName = f.serviceName.trim();
    req.mode = f.mode.trim();
  }
  if (proto === "vless" || proto === "vmess" || proto === "trojan" || (proto === "ss" && !f.plugin) || proto === "hysteria2" || proto === "tuic" || proto === "anytls") {
    req.tls = f.tls;
    req.sni = f.sni.trim();
    req.insecure = f.insecure;
    req.fingerprint = f.fingerprint.trim();
    req.alpn = f.alpn.trim();
    req.publicKey = f.publicKey.trim();
    req.shortId = f.shortId.trim();
    req.spiderX = f.spiderX.trim();
  }
  return req;
}

function formatBytes(n: number) {
  if (!n) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v.toFixed(v >= 100 || i === 0 ? 0 : 1)} ${units[i]}`;
}

function formatExpire(sec: number) {
  if (!sec) return tr("长期");
  return new Date(sec * 1000).toLocaleDateString();
}

function InfoLine({ info }: { info: SubscriptionInfo }) {
  if (!info.total && !info.expire) return null;
  const used = info.upload + info.download;
  return (
    <div className="mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-line bg-panel-2/50 px-3 py-2 text-[11px] text-muted">
      <span>
        {tr("流量")}{" "}
        <span className="font-mono text-fg tabular-nums">
          {formatBytes(used)} / {formatBytes(info.total)}
        </span>
      </span>
      <span>
        {tr("到期")} <span className="font-mono text-fg tabular-nums">{formatExpire(info.expire)}</span>
      </span>
    </div>
  );
}

export function ImportDialog({
  defaultTab = "subscription",
  onClose,
  onImported,
}: {
  defaultTab?: Tab;
  onClose: () => void;
  onImported: () => void;
}) {
  const { t } = useT();
  const [tab, setTab] = useState<Tab>(defaultTab);
  const [subName, setSubName] = useState("");
  const [subUrl, setSubUrl] = useState("");
  const [ua, setUa] = useState("");
  const [useProxy, setUseProxy] = useState(false);
  const [links, setLinks] = useState("");
  const [manual, setManual] = useState<ManualForm>(() => emptyManualForm());
  const [preview, setPreview] = useState<PreviewResult | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const resetPreview = () => {
    setPreview(null);
    setError(null);
  };

  const preview_ = async () => {
    setBusy(true);
    setError(null);
    try {
      const res =
        tab === "subscription"
          ? await NodesService.previewSubscription(subUrl.trim(), ua.trim(), useProxy)
          : await NodesService.previewLinks(links);
      // Guard against a null array from older servers: rendering
      // `preview.errors.length` on null would unmount the whole page.
      setPreview({
        ...res,
        nodes: res.nodes ?? [],
        errors: res.errors ?? [],
        info: res.info ?? { upload: 0, download: 0, total: 0, expire: 0 },
      });
    } catch (e) {
      setError(errorMessage(e));
      setPreview(null);
    } finally {
      setBusy(false);
    }
  };

  const save = async () => {
    setBusy(true);
    setError(null);
    try {
      if (tab === "subscription") {
        const effectiveUA = preview?.userAgent || ua.trim();
        await NodesService.addSubscription(subName.trim() || t("订阅"), subUrl.trim(), effectiveUA, useProxy);
      } else if (tab === "manual") {
        await NodesService.addNode(manualPayload(manual));
      } else {
        await NodesService.importLinks(links);
      }
      onImported();
      onClose();
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };

  const canPreview =
    tab === "subscription"
      ? subUrl.trim().length > 0
      : tab === "manual"
        ? manual.server.trim().length > 0 && /^\d+$/.test(manual.port.trim())
        : links.trim().length > 0;
  const manualReady = manual.server.trim().length > 0 && Number(manual.port) > 0;

  return (
    <Modal
      title={t("导入节点")}
      onClose={onClose}
      footer={
        <>
          <button type="button" onClick={onClose} className={smallBtnCls}>
            {t("取消")}
          </button>
          <button
            type="button"
            disabled={tab === "manual" ? !manualReady || busy : !preview || preview.nodes.length === 0 || busy}
            onClick={() => void save()}
            className={primaryBtnCls}
          >
            {busy ? t("处理中…") : tab === "manual" ? t("添加节点") : t("导入 {n} 个节点", { n: preview?.nodes.length ?? 0 })}
          </button>
        </>
      }
    >
      <Segmented
        className="mb-4 flex w-full"
        fill
        value={tab}
        ariaLabel={t("导入节点")}
        onChange={(id) => {
          setTab(id);
          resetPreview();
        }}
        options={[
          { id: "subscription", label: t("订阅链接") },
          { id: "links", label: t("节点链接") },
          { id: "manual", label: t("手动填写") },
        ]}
      />

      {tab === "manual" ? (
        <ManualNodeForm form={manual} onChange={setManual} />
      ) : tab === "subscription" ? (
        <div className="space-y-3.5">
          <Field label={t("订阅 URL")} hint={t("会先拉取并解析预览，确认无误后再保存。")}>
            <input
              value={subUrl}
              onChange={(e) => {
                setSubUrl(e.target.value);
                resetPreview();
              }}
              placeholder="https://example.com/api/v1/client/subscribe?token=..."
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
          <div className="grid gap-3.5 sm:grid-cols-2">
            <Field label={t("名称（可选）")}>
              <input
                value={subName}
                onChange={(e) => setSubName(e.target.value)}
                placeholder={t("例如：机场 A")}
                className={inputCls}
              />
            </Field>
            <UserAgentField
              value={ua}
              onChange={(v) => {
                setUa(v);
                resetPreview();
              }}
            />
          </div>
          <label className="flex items-center gap-2 text-[12px] text-muted">
            <input
              type="checkbox"
              checked={useProxy}
              onChange={(e) => setUseProxy(e.target.checked)}
              className="size-3.5 accent-[var(--color-accent)]"
            />
            {t("经本地代理拉取（需先开启代理）")}
          </label>
        </div>
      ) : (
        <Field
          label={t("每行一条分享链接，支持 ss / vmess / vless / trojan / hysteria2 / tuic / anytls / socks / http")}
        >
          <textarea
            value={links}
            onChange={(e) => {
              setLinks(e.target.value);
              resetPreview();
            }}
            rows={8}
            placeholder={"vless://...\ntrojan://...\nss://..."}
            className={cn(inputCls, "resize-y font-mono text-[12px] leading-relaxed")}
          />
        </Field>
      )}

      {tab !== "manual" && (
      <div className="mt-4 flex flex-wrap items-center gap-3">
        <button
          type="button"
          disabled={!canPreview || busy}
          onClick={() => void preview_()}
          className={smallBtnCls}
        >
          <Icon name="search" className="size-3.5" />
          {busy ? t("解析中…") : t("解析预览")}
        </button>
        {preview && (
          <span className="text-[12px] text-muted">
            {t("格式：{format} · 识别 {n} 个节点", { format: preview.format, n: preview.nodes.length })}
          </span>
        )}
        {tab === "subscription" && preview?.userAgent && (
          <Badge tone="accent">{t("使用 UA：{ua}", { ua: preview.userAgent })}</Badge>
        )}
        {preview && preview.errors.length > 0 && (
          <Badge tone="warn">
            {preview.errors.length} {t("条无效")}
          </Badge>
        )}
      </div>

      )}

      {error && (
        <div className="mt-3">
          <Alert tone="danger">{error}</Alert>
        </div>
      )}

      {tab !== "manual" && preview && (
        <div className="mt-4">
          <InfoLine info={preview.info} />
          {preview.nodes.length > 0 && (
            <ul className="mt-3 max-h-56 divide-y divide-line overflow-y-auto rounded-xl border border-line bg-bg/30">
              {preview.nodes.map((n, i) => (
                <li key={`${n.fingerprint ?? n.name}-${i}`} className="flex items-center gap-2.5 px-3 py-2 text-[13px]">
                  <span className="shrink-0 rounded-md border border-line bg-panel-2 px-1.5 py-0.5 font-mono text-[10px] uppercase text-muted">
                    {n.protocol}
                  </span>
                  <span className="min-w-0 flex-1 truncate text-fg">{n.name}</span>
                  <span className="shrink-0 font-mono text-[11px] text-muted">
                    {n.server}:{n.port}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {preview.errors.length > 0 && (
            <ul className="mt-2 space-y-1 text-[12px] text-danger">
              {preview.errors.slice(0, 5).map((e, i) => (
                <li key={i}>
                  {tr("第 {n} 条：{error}", { n: e.Index + 1, error: e.Reason })}
                  {e.Raw ? ` (${e.Raw})` : ""}
                </li>
              ))}
              {preview.errors.length > 5 && <li>{tr("…还有 {n} 条无效", { n: preview.errors.length - 5 })}</li>}
            </ul>
          )}
        </div>
      )}
    </Modal>
  );
}

function ManualNodeForm({
  form,
  onChange,
}: {
  form: ManualForm;
  onChange: (f: ManualForm) => void;
}) {
  const { t } = useT();
  const set = <K extends keyof ManualForm>(k: K, v: ManualForm[K]) => onChange({ ...form, [k]: v });
  const proto = form.protocol;
  const hasUuid = proto === "vless" || proto === "vmess" || proto === "tuic";
  const hostPortOnly = proto === "socks" || proto === "http";
  const needsPassword = proto !== "vless" && proto !== "vmess";
  const showTLS = proto === "vless" || proto === "vmess" || proto === "trojan" || proto === "hysteria2" || proto === "tuic" || proto === "anytls" || (proto === "ss" && !form.plugin);
  const showTransport = proto === "vless" || proto === "vmess" || proto === "trojan";
  const showT = showTransport && form.transport !== "tcp";
  const showPlugin = proto === "ss";
  return (
    <div className="space-y-3.5">
      <div className="grid gap-3.5 sm:grid-cols-[minmax(0,1fr)_120px]">
        <Field label={t("协议类型")}>
          <select
            value={proto}
            onChange={(e) => onChange(emptyManualForm(e.target.value))}
            className={inputCls}
          >
            {MANUAL_PROTOCOLS.map((p) => (
              <option key={p.id} value={p.id}>
                {p.label}
              </option>
            ))}
          </select>
        </Field>
        <Field label={t("端口")}>
          <input
            value={form.port}
            inputMode="numeric"
            onChange={(e) => set("port", e.target.value.replace(/[^0-9]/g, "").slice(0, 5))}
            placeholder="443"
            className={cn(inputCls, "font-mono text-[12px]")}
          />
        </Field>
      </div>
      <div className="grid gap-3.5 sm:grid-cols-2">
        <Field label={t("服务器地址")}>
          <input
            value={form.server}
            onChange={(e) => set("server", e.target.value)}
            placeholder="example.com"
            className={cn(inputCls, "font-mono text-[12px]")}
          />
        </Field>
        <Field label={t("节点名称（可选）")}>
          <input
            value={form.name}
            onChange={(e) => set("name", e.target.value)}
            placeholder={t("默认使用 服务器:端口")}
            className={inputCls}
          />
        </Field>
      </div>

      {hasUuid && (
        <Field label="UUID">
          <input
            value={form.uuid}
            onChange={(e) => set("uuid", e.target.value)}
            placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
            className={cn(inputCls, "font-mono text-[12px]")}
          />
        </Field>
      )}

      {proto === "ss" && (
        <div className="grid gap-3.5 sm:grid-cols-2">
          <Field label={t("加密方式")}>
            <input
              list="manual-ss-methods"
              value={form.method}
              onChange={(e) => set("method", e.target.value)}
              className={cn(inputCls, "font-mono text-[12px]")}
            />
            <datalist id="manual-ss-methods">
              {SS_METHODS.map((m) => (
                <option key={m} value={m} />
              ))}
            </datalist>
          </Field>
          <Field label={t("密码")}>
            <input
              value={form.password}
              onChange={(e) => set("password", e.target.value)}
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
        </div>
      )}

      {proto === "vless" && (
        <Field label="Flow">
          <input
            value={form.flow}
            onChange={(e) => set("flow", e.target.value)}
            placeholder={t("可选，如 xtls-rprx-vision")}
            className={cn(inputCls, "font-mono text-[12px]")}
          />
        </Field>
      )}

      {proto === "vmess" && (
        <div className="grid gap-3.5 sm:grid-cols-2">
          <Field label={t("VMess 加密")}>
            <input
              value={form.security}
              onChange={(e) => set("security", e.target.value)}
              placeholder="auto"
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
          <Field label="AlterID">
            <input
              value={form.alterId}
              inputMode="numeric"
              onChange={(e) => set("alterId", e.target.value.replace(/[^0-9]/g, "").slice(0, 4))}
              placeholder="0"
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
        </div>
      )}

      {(proto === "trojan" || proto === "anytls" || proto === "hysteria2" || proto === "tuic" || proto === "socks" || proto === "http") && (
        <div className="grid gap-3.5 sm:grid-cols-2">
          {(proto === "socks" || proto === "http") && (
            <Field label={t("用户名（可选）")}>
              <input
                value={form.username}
                onChange={(e) => set("username", e.target.value)}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </Field>
          )}
          <Field label={needsPassword ? t("密码（可选）") : t("密码")}>
            <input
              value={form.password}
              onChange={(e) => set("password", e.target.value)}
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
        </div>
      )}

      {showTransport && (
        <div className="grid gap-3.5 sm:grid-cols-2">
          <Field label={t("传输类型")}>
            <select
              value={form.transport}
              onChange={(e) => set("transport", e.target.value)}
              className={inputCls}
            >
              {TRANSPORTS.map((x) => (
                <option key={x} value={x}>
                  {x}
                </option>
              ))}
            </select>
          </Field>
          {showT && (
            <Field label="Host">
              <input
                value={form.host}
                onChange={(e) => set("host", e.target.value)}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </Field>
          )}
          {showT && (
            <Field label="Path">
              <input
                value={form.path}
                onChange={(e) => set("path", e.target.value)}
                placeholder="/"
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </Field>
          )}
          {form.transport === "grpc" && (
            <Field label="ServiceName">
              <input
                value={form.serviceName}
                onChange={(e) => set("serviceName", e.target.value)}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </Field>
          )}
          {form.transport === "xhttp" && (
            <Field label="Mode">
              <input
                value={form.mode}
                onChange={(e) => set("mode", e.target.value)}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </Field>
          )}
        </div>
      )}

      {showPlugin && (
        <div className="grid gap-3.5 sm:grid-cols-2">
          <Field label={t("插件（可选）")}>
            <input
              value={form.plugin}
              onChange={(e) => set("plugin", e.target.value)}
              placeholder="obfs-local / v2ray-plugin"
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
          <Field label={t("插件参数")}>
            <input
              value={form.pluginOpts}
              onChange={(e) => set("pluginOpts", e.target.value)}
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </Field>
        </div>
      )}

      {!hostPortOnly && showTLS && (
        <section className="rounded-xl border border-line bg-panel-2/30 p-4">
          <label className="flex items-center gap-2 text-[12px] text-muted">
            <input
              type="checkbox"
              checked={form.tls}
              onChange={(e) => set("tls", e.target.checked)}
              className="size-3.5 accent-[var(--color-accent)]"
            />
            {t("启用 TLS")}
          </label>
          {form.tls && (
            <div className="mt-3.5 grid gap-3.5 sm:grid-cols-2">
              <Field label="SNI">
                <input
                  value={form.sni}
                  onChange={(e) => set("sni", e.target.value)}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label="Fingerprint">
                <input
                  value={form.fingerprint}
                  onChange={(e) => set("fingerprint", e.target.value)}
                  placeholder="chrome"
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label="ALPN">
                <input
                  value={form.alpn}
                  onChange={(e) => set("alpn", e.target.value)}
                  placeholder="h2, http/1.1"
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label="PublicKey">
                <input
                  value={form.publicKey}
                  onChange={(e) => set("publicKey", e.target.value)}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label="ShortID">
                <input
                  value={form.shortId}
                  onChange={(e) => set("shortId", e.target.value)}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <Field label="SpiderX">
                <input
                  value={form.spiderX}
                  onChange={(e) => set("spiderX", e.target.value)}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <label className="flex items-center gap-2 text-[12px] text-muted sm:col-span-2">
                <input
                  type="checkbox"
                  checked={form.insecure}
                  onChange={(e) => set("insecure", e.target.checked)}
                  className="size-3.5 accent-[var(--color-accent)]"
                />
                {t("跳过证书验证")}
              </label>
            </div>
          )}
        </section>
      )}

    </div>
  );
}
