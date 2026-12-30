import { useId, useState, type ReactNode } from "react";
import type { AddNodeRequest, Node as NodeModel, NodePatch } from "../mygo";
import { Icon } from "./Icon";
import { Select, cn, inputCls } from "./ui";
import { Toggle } from "./Toggle";
import { useT } from "../lib/i18n";

export const MANUAL_PROTOCOLS: { id: string; label: string; note: string }[] = [
  { id: "vless", label: "VLESS", note: "UUID" },
  { id: "vmess", label: "VMess", note: "UUID" },
  { id: "trojan", label: "Trojan", note: "密码" },
  { id: "ss", label: "Shadowsocks", note: "加密+密码" },
  { id: "hysteria2", label: "Hysteria2", note: "密码" },
  { id: "tuic", label: "TUIC", note: "UUID/密码" },
  { id: "anytls", label: "AnyTLS", note: "密码" },
  { id: "socks", label: "SOCKS5", note: "地址" },
  { id: "http", label: "HTTP", note: "地址" },
];

export const SS_METHODS = [
  "2022-blake3-aes-128-gcm",
  "2022-blake3-aes-256-gcm",
  "2022-blake3-chacha20-poly1305",
  "aes-128-gcm",
  "aes-192-gcm",
  "aes-256-gcm",
  "chacha20-ietf-poly1305",
  "xchacha20-ietf-poly1305",
  "none",
];

export const TRANSPORT_TYPES = ["tcp", "ws", "grpc", "http", "h2", "quic", "httpupgrade", "xhttp"];

export type NodeFormValues = {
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
  headerType: string;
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

export function emptyNodeForm(protocol = "vless"): NodeFormValues {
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
    headerType: "",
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

export function nodeFormFromNode(n: NodeModel): NodeFormValues {
  const extra = (n.extra ?? {}) as Record<string, unknown>;
  const username = typeof extra.username === "string" ? extra.username : "";
  return {
    name: n.name,
    protocol: n.protocol,
    server: n.server,
    port: String(n.port),
    uuid: n.uuid ?? "",
    password: n.password ?? "",
    username,
    method: n.method || "chacha20-ietf-poly1305",
    flow: n.flow ?? "",
    alterId: n.alterId ? String(n.alterId) : "",
    security: n.security ?? "auto",
    plugin: n.plugin ?? "",
    pluginOpts: n.pluginOpts ?? "",
    transport: n.transport?.type || "tcp",
    host: n.transport?.host ?? "",
    path: n.transport?.path ?? "",
    serviceName: n.transport?.serviceName ?? "",
    headerType: n.transport?.headerType ?? "",
    mode: n.transport?.mode ?? "",
    tls: !!n.tls?.enabled,
    sni: n.tls?.sni ?? "",
    insecure: !!n.tls?.insecure,
    fingerprint: n.tls?.fingerprint ?? "",
    alpn: (n.tls?.alpn ?? []).join(", "),
    publicKey: n.tls?.publicKey ?? "",
    shortId: n.tls?.shortId ?? "",
    spiderX: n.tls?.spiderX ?? "",
  };
}

export const PROTOCOL_FEATURES: Record<
  string,
  { uuid: boolean; password: boolean; username: boolean; method: boolean; flow: boolean; vmess: boolean; plugin: boolean; transport: boolean; tls: boolean }
> = {
  vless: { uuid: true, password: false, username: false, method: false, flow: true, vmess: false, plugin: false, transport: true, tls: true },
  vmess: { uuid: true, password: false, username: false, method: false, flow: false, vmess: true, plugin: false, transport: true, tls: true },
  trojan: { uuid: false, password: true, username: false, method: false, flow: false, vmess: false, plugin: false, transport: true, tls: true },
  ss: { uuid: false, password: true, username: false, method: true, flow: false, vmess: false, plugin: true, transport: false, tls: true },
  hysteria2: { uuid: false, password: true, username: false, method: false, flow: false, vmess: false, plugin: false, transport: false, tls: true },
  tuic: { uuid: true, password: true, username: false, method: false, flow: false, vmess: false, plugin: false, transport: false, tls: true },
  anytls: { uuid: false, password: true, username: false, method: false, flow: false, vmess: false, plugin: false, transport: false, tls: true },
  socks: { uuid: false, password: true, username: true, method: false, flow: false, vmess: false, plugin: false, transport: false, tls: false },
  http: { uuid: false, password: true, username: true, method: false, flow: false, vmess: false, plugin: false, transport: false, tls: false },
};

function features(protocol: string) {
  return (
    PROTOCOL_FEATURES[protocol] ?? {
      uuid: false,
      password: true,
      username: false,
      method: false,
      flow: false,
      vmess: false,
      plugin: false,
      transport: false,
      tls: false,
    }
  );
}

export function changeProtocol(f: NodeFormValues, next: string): NodeFormValues {
  if (next === f.protocol) return f;
  const blank = emptyNodeForm(next);
  return { ...blank, name: f.name, server: f.server, port: f.port };
}

export type NodeFormErrors = Partial<Record<keyof NodeFormValues, string>>;

export function validateNodeForm(f: NodeFormValues): NodeFormErrors {
  const errors: NodeFormErrors = {};
  const feat = features(f.protocol);
  if (f.server.trim() === "") errors.server = "请填写服务器地址";
  const port = Number(f.port);
  if (!/^\d+$/.test(f.port.trim()) || port < 1 || port > 65535) errors.port = "端口需在 1-65535 之间";
  if (feat.uuid && f.protocol !== "tuic" && f.uuid.trim() === "") errors.uuid = "该协议需要填写 UUID";
  if (f.protocol === "tuic" && f.uuid.trim() === "" && f.password === "") errors.uuid = "TUIC 需要填写 UUID 或密码";
  if (f.protocol === "ss" && f.method.trim() === "") errors.method = "请填写加密方式";
  if (feat.password && f.protocol !== "tuic" && f.protocol !== "socks" && f.protocol !== "http" && f.password === "") {
    errors.password = "该协议需要填写密码";
  }
  if (f.protocol === "ss" && f.password === "") errors.password = "请填写密码";
  if (f.plugin.trim() !== "" && !["obfs-local", "simple-obfs", "v2ray-plugin"].includes(f.plugin.trim())) {
    errors.plugin = "仅支持 obfs-local / simple-obfs / v2ray-plugin";
  }
  return errors;
}

export function nodeFormValid(f: NodeFormValues): boolean {
  return Object.keys(validateNodeForm(f)).length === 0;
}

function addRequestFromForm(f: NodeFormValues): AddNodeRequest {
  const proto = f.protocol;
  const feat = features(proto);
  const req: AddNodeRequest = {
    name: f.name.trim() || `${f.server.trim()}:${f.port.trim()}`,
    protocol: proto,
    server: f.server.trim(),
    port: Number(f.port),
  };
  if (feat.uuid) req.uuid = f.uuid.trim();
  if (feat.password) req.password = f.password;
  if (feat.username && f.username.trim() !== "") req.username = f.username.trim();
  if (feat.method) req.method = f.method.trim();
  if (feat.flow) req.flow = f.flow.trim();
  if (feat.vmess) {
    req.alterId = Number(f.alterId || "0");
    req.security = f.security.trim();
  }
  if (feat.plugin) {
    req.plugin = f.plugin.trim();
    req.pluginOpts = f.pluginOpts.trim();
  }
  if (feat.transport) {
    const tcp = f.transport === "tcp";
    req.transport = tcp ? "" : f.transport;
    req.host = tcp ? "" : f.host.trim();
    req.path = tcp ? "" : f.path.trim();
    req.serviceName = f.transport === "grpc" ? f.serviceName.trim() : "";
    req.mode = f.transport === "xhttp" ? f.mode.trim() : "";
  }
  if (feat.tls && !(proto === "ss" && f.plugin.trim() !== "")) {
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

export function nodeFormToAddRequest(f: NodeFormValues): AddNodeRequest {
  return addRequestFromForm(f);
}

export function nodeFormToPatch(f: NodeFormValues): NodePatch {
  const feat = features(f.protocol);
  const useTLS = feat.tls && !(f.protocol === "ss" && f.plugin.trim() !== "");
  return {
    name: f.name.trim() || `${f.server.trim()}:${f.port.trim()}`,
    protocol: f.protocol,
    server: f.server.trim(),
    port: Number(f.port),
    uuid: feat.uuid ? f.uuid.trim() : "",
    password: feat.password ? f.password : "",
    username: feat.username ? f.username.trim() : "",
    method: feat.method ? f.method.trim() : "",
    flow: feat.flow ? f.flow.trim() : "",
    alterId: feat.vmess ? Number(f.alterId || "0") : 0,
    security: feat.vmess ? f.security.trim() : "",
    plugin: feat.plugin ? f.plugin.trim() : "",
    pluginOpts: feat.plugin ? f.pluginOpts.trim() : "",
    transport: {
      type: feat.transport && f.transport !== "tcp" ? f.transport : "tcp",
      host: feat.transport && f.transport !== "tcp" ? f.host.trim() : "",
      path: feat.transport && f.transport !== "tcp" ? f.path.trim() : "",
      serviceName: feat.transport && f.transport === "grpc" ? f.serviceName.trim() : "",
      headerType: feat.transport && f.transport !== "tcp" ? f.headerType.trim() : "",
      mode: feat.transport && f.transport === "xhttp" ? f.mode.trim() : "",
    },
    tls: {
      enabled: useTLS && f.tls,
      sni: useTLS ? f.sni.trim() : "",
      insecure: useTLS && f.insecure,
      fingerprint: useTLS ? f.fingerprint.trim() : "",
      alpn: useTLS ? f.alpn.trim() : "",
      publicKey: useTLS && f.protocol === "vless" ? f.publicKey.trim() : "",
      shortId: useTLS && f.protocol === "vless" ? f.shortId.trim() : "",
      spiderX: useTLS && f.protocol === "vless" ? f.spiderX.trim() : "",
    },
  };
}

function errorInputCls(err?: string) {
  return cn(
    inputCls,
    err && "border-danger/60 focus:border-danger focus:shadow-[0_0_0_3px_color-mix(in_srgb,var(--color-danger)_18%,transparent)]",
  );
}

function FormField({
  label,
  hint,
  error,
  className,
  children,
}: {
  label: string;
  hint?: string;
  error?: string;
  className?: string;
  children: ReactNode;
}) {
  return (
    <div className={cn("min-w-0", className)}>
      <div className="mb-1.5 text-[12px] font-medium text-muted">{label}</div>
      {children}
      {error ? (
        <p className="mt-1.5 flex items-center gap-1 text-[11px] text-danger">
          <Icon name="alert" className="size-3 shrink-0" />
          {error}
        </p>
      ) : (
        hint && <p className="mt-1.5 text-[11px] leading-relaxed text-faint">{hint}</p>
      )}
    </div>
  );
}

function SecretInput({
  value,
  onChange,
  placeholder,
  invalid,
  autoComplete = "off",
}: {
  value: string;
  onChange: (v: string) => void;
  placeholder?: string;
  invalid?: boolean;
  autoComplete?: string;
}) {
  const [show, setShow] = useState(false);
  return (
    <div className="relative">
      <input
        type={show ? "text" : "password"}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        placeholder={placeholder}
        autoComplete={autoComplete}
        spellCheck={false}
        className={cn(errorInputCls(invalid ? "1" : undefined), "pr-9 font-mono text-[12px]")}
      />
      <button
        type="button"
        onClick={() => setShow((s) => !s)}
        aria-label={show ? "隐藏内容" : "显示内容"}
        title={show ? "隐藏内容" : "显示内容"}
        className="absolute top-1/2 right-1.5 grid size-6 -translate-y-1/2 place-items-center rounded-md text-muted transition-colors hover:bg-panel-2 hover:text-fg"
      >
        <Icon name={show ? "eyeOff" : "eye"} className="size-3.5" />
      </button>
    </div>
  );
}

function Section({
  title,
  desc,
  action,
  children,
}: {
  title: string;
  desc?: string;
  action?: ReactNode;
  children: ReactNode;
}) {
  return (
    <section className="rounded-xl border border-line bg-panel-2/30 p-4">
      <div className="mb-3 flex items-start justify-between gap-3">
        <div className="min-w-0">
          <h3 className="text-[12px] font-semibold text-fg">{title}</h3>
          {desc && <p className="mt-0.5 text-[11px] text-muted">{desc}</p>}
        </div>
        {action}
      </div>
      <div className="grid gap-3 sm:grid-cols-2">{children}</div>
    </section>
  );
}

function ChoiceGrid({
  value,
  options,
  onChange,
  ariaLabel,
  cols = "sm:grid-cols-2",
}: {
  value: string;
  options: { id: string; label: string; note?: string }[];
  onChange: (id: string) => void;
  ariaLabel: string;
  cols?: string;
}) {
  return (
    <div role="radiogroup" aria-label={ariaLabel} className={cn("grid grid-cols-2 gap-1.5", cols)}>
      {options.map((o) => {
        const active = value === o.id;
        return (
          <button
            key={o.id}
            type="button"
            role="radio"
            aria-checked={active}
            onClick={() => onChange(o.id)}
            className={cn(
              "flex min-w-0 items-center justify-between gap-2 rounded-lg border px-2.5 py-1.5 text-left transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60",
              active
                ? "border-accent/50 bg-accent/10 text-accent ring-1 ring-accent/25"
                : "border-line bg-bg/40 text-fg hover:border-line-strong hover:bg-panel-2/60",
            )}
          >
            <span className="truncate text-[12px] font-medium">{o.label}</span>
            {o.note && (
              <span className={cn("shrink-0 text-[10px]", active ? "text-accent/80" : "text-faint")}>{o.note}</span>
            )}
          </button>
        );
      })}
    </div>
  );
}

export function NodeForm({
  form,
  onChange,
  editing,
}: {
  form: NodeFormValues;
  onChange: (f: NodeFormValues) => void;
  editing?: boolean;
}) {
  const { t } = useT();
  const feat = features(form.protocol);
  const errors = validateNodeForm(form);
  const set = <K extends keyof NodeFormValues>(k: K, v: NodeFormValues[K]) => onChange({ ...form, [k]: v });
  const protoNote = MANUAL_PROTOCOLS.find((p) => p.id === form.protocol)?.label ?? form.protocol;
  const showTLS = feat.tls && !(form.protocol === "ss" && form.plugin.trim() !== "");
  const showTransport = feat.transport && form.transport !== "tcp";
  const showHostPath = ["ws", "http", "h2", "httpupgrade", "xhttp"].includes(form.transport);
  const tlsId = useId();

  return (
    <div className="space-y-3.5">
      {/* Live connection summary */}
      <div className="flex items-center gap-3 rounded-xl border border-line bg-panel-2/50 px-3.5 py-2.5">
        <span className="grid size-8 shrink-0 place-items-center rounded-lg border border-accent/25 bg-accent/10 text-accent">
          <Icon name="server" className="size-4" />
        </span>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-medium text-fg">
            {form.name.trim() || t("未命名节点")}
          </div>
          <div className="mt-0.5 flex min-w-0 items-center gap-1.5 font-mono text-[11px] text-muted">
            <span className="shrink-0 rounded border border-line bg-panel px-1 py-px text-[10px] font-medium uppercase text-muted">
              {protoNote}
            </span>
            <span className="truncate">
              {form.server.trim() || t("服务器地址")}
              {form.port.trim() ? `:${form.port.trim()}` : ""}
            </span>
          </div>
        </div>
      </div>

      <section className="rounded-xl border border-line bg-panel-2/30 p-4">
        <div className="mb-2 text-[12px] font-semibold text-fg">{t("协议类型")}</div>
        <ChoiceGrid
          ariaLabel={t("协议类型")}
          value={form.protocol}
          options={MANUAL_PROTOCOLS}
          onChange={(id) => onChange(changeProtocol(form, id))}
          cols="grid-cols-2 sm:grid-cols-3"
        />
      </section>

      <Section title={t("连接信息")} desc={t("服务器地址与端口是节点的必需信息。")}>
        <FormField label={t("服务器地址")} error={errors.server} className="sm:col-span-2">
          <input
            value={form.server}
            onChange={(e) => set("server", e.target.value)}
            placeholder="example.com"
            spellCheck={false}
            autoComplete="off"
            className={cn(errorInputCls(errors.server), "font-mono text-[12px]")}
          />
        </FormField>
        <FormField label={t("端口")} error={errors.port}>
          <input
            value={form.port}
            inputMode="numeric"
            onChange={(e) => set("port", e.target.value.replace(/[^0-9]/g, "").slice(0, 5))}
            placeholder="443"
            className={cn(errorInputCls(errors.port), "font-mono text-[12px]")}
          />
        </FormField>
        <FormField label={t("节点名称（可选）")} hint={t("留空则使用 服务器:端口")}>
          <input
            value={form.name}
            onChange={(e) => set("name", e.target.value)}
            placeholder={t("例如：香港 01")}
            className={inputCls}
          />
        </FormField>
      </Section>

      <Section
        title={t("认证与凭据")}
        desc={editing ? t("与添加节点时的字段保持一致，可随时修正密码、UUID 等凭据。") : t("填写该协议所需的身份凭据。")}
      >
        {feat.uuid && (
          <FormField
            label={form.protocol === "tuic" ? t("UUID（可选）") : "UUID"}
            error={errors.uuid}
            className="sm:col-span-2"
          >
            <input
              value={form.uuid}
              onChange={(e) => set("uuid", e.target.value)}
              placeholder="xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx"
              spellCheck={false}
              autoComplete="off"
              className={cn(errorInputCls(errors.uuid), "font-mono text-[12px]")}
            />
          </FormField>
        )}
        {feat.flow && (
          <FormField label="Flow" hint={t("可选，如 xtls-rprx-vision")} className="sm:col-span-2">
            <input
              value={form.flow}
              onChange={(e) => set("flow", e.target.value)}
              placeholder="xtls-rprx-vision"
              spellCheck={false}
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </FormField>
        )}
        {feat.method && (
          <>
            <FormField label={t("加密方式")} error={errors.method}>
              <Select
                className="w-full"
                value={form.method}
                onChange={(e) => set("method", e.target.value)}
              >
                {!SS_METHODS.includes(form.method) && <option value={form.method}>{form.method}</option>}
                {SS_METHODS.map((m) => (
                  <option key={m} value={m}>
                    {m}
                  </option>
                ))}
              </Select>
            </FormField>
          </>
        )}
        {feat.username && (
          <FormField label={t("用户名（可选）")}>
            <input
              value={form.username}
              onChange={(e) => set("username", e.target.value)}
              autoComplete="off"
              spellCheck={false}
              className={cn(inputCls, "font-mono text-[12px]")}
            />
          </FormField>
        )}
        {feat.password && (
          <FormField
            label={
              form.protocol === "socks" || form.protocol === "http" || form.protocol === "tuic"
                ? t("密码（可选）")
                : t("密码")
            }
            error={errors.password}
            className={feat.username ? undefined : "sm:col-span-2"}
          >
            <SecretInput value={form.password} onChange={(v) => set("password", v)} invalid={!!errors.password} />
          </FormField>
        )}
        {feat.vmess && (
          <>
            <FormField label={t("VMess 加密")}>
              <input
                value={form.security}
                onChange={(e) => set("security", e.target.value)}
                placeholder="auto"
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </FormField>
            <FormField label="AlterID">
              <input
                value={form.alterId}
                inputMode="numeric"
                onChange={(e) => set("alterId", e.target.value.replace(/[^0-9]/g, "").slice(0, 4))}
                placeholder="0"
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </FormField>
          </>
        )}
        {feat.plugin && (
          <>
            <FormField label={t("插件（可选）")} error={errors.plugin} hint="obfs-local / simple-obfs / v2ray-plugin">
              <input
                value={form.plugin}
                onChange={(e) => set("plugin", e.target.value)}
                placeholder="v2ray-plugin"
                spellCheck={false}
                className={cn(errorInputCls(errors.plugin), "font-mono text-[12px]")}
              />
            </FormField>
            <FormField label={t("插件参数（可选）")}>
              <input
                value={form.pluginOpts}
                onChange={(e) => set("pluginOpts", e.target.value)}
                spellCheck={false}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </FormField>
          </>
        )}
      </Section>

      {feat.transport && (
        <Section title={t("传输方式")} desc={t("默认 tcp；按服务端配置选择 ws、grpc 等传输层。")}>
          <div className="sm:col-span-2">
            <ChoiceGrid
              ariaLabel={t("传输类型")}
              value={form.transport}
              options={TRANSPORT_TYPES.map((x) => ({ id: x, label: x }))}
              onChange={(id) => set("transport", id)}
              cols="grid-cols-3 sm:grid-cols-4"
            />
          </div>
          {showHostPath && (
            <>
              <FormField label="Host" hint="支持逗号分隔多个值">
                <input
                  value={form.host}
                  onChange={(e) => set("host", e.target.value)}
                  spellCheck={false}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </FormField>
              <FormField label="Path">
                <input
                  value={form.path}
                  onChange={(e) => set("path", e.target.value)}
                  placeholder="/"
                  spellCheck={false}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </FormField>
            </>
          )}
          {showTransport && form.transport === "grpc" && (
            <FormField label="ServiceName" className="sm:col-span-2">
              <input
                value={form.serviceName}
                onChange={(e) => set("serviceName", e.target.value)}
                spellCheck={false}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </FormField>
          )}
          {showTransport && form.transport === "xhttp" && (
            <FormField label="Mode" hint="如 auto、packet-up、stream-up、stream-one">
              <input
                value={form.mode}
                onChange={(e) => set("mode", e.target.value)}
                spellCheck={false}
                className={cn(inputCls, "font-mono text-[12px]")}
              />
            </FormField>
          )}
        </Section>
      )}

      {showTLS && (
        <section className="rounded-xl border border-line bg-panel-2/30 p-4">
          <div className="flex items-start justify-between gap-3">
            <div>
              <h3 className="text-[12px] font-semibold text-fg">TLS</h3>
              <p className="mt-0.5 text-[11px] text-muted">{t("启用后配置 SNI、指纹、证书校验与 REALITY 参数。")}</p>
            </div>
            <Toggle checked={form.tls} onChange={() => set("tls", !form.tls)} label={t("启用 TLS")} />
          </div>
          {form.tls && (
            <div className="mt-4 grid gap-3 sm:grid-cols-2">
              <FormField label="SNI" hint={t("留空时通常使用服务器地址")}>
                <input
                  value={form.sni}
                  onChange={(e) => set("sni", e.target.value)}
                  spellCheck={false}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </FormField>
              <FormField label="Fingerprint" hint="如 chrome、firefox、safari">
                <input
                  value={form.fingerprint}
                  onChange={(e) => set("fingerprint", e.target.value)}
                  placeholder="chrome"
                  spellCheck={false}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </FormField>
              <FormField label="ALPN" hint="逗号分隔，如 h2, http/1.1">
                <input
                  value={form.alpn}
                  onChange={(e) => set("alpn", e.target.value)}
                  placeholder="h2, http/1.1"
                  spellCheck={false}
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </FormField>
              {form.protocol === "vless" && (
                <>
                  <FormField label="PublicKey" hint="REALITY 公钥；填写后按 REALITY 处理">
                    <input
                      value={form.publicKey}
                      onChange={(e) => set("publicKey", e.target.value)}
                      spellCheck={false}
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </FormField>
                  <FormField label="ShortID">
                    <input
                      value={form.shortId}
                      onChange={(e) => set("shortId", e.target.value)}
                      spellCheck={false}
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </FormField>
                  <FormField label="SpiderX">
                    <input
                      value={form.spiderX}
                      onChange={(e) => set("spiderX", e.target.value)}
                      placeholder="/"
                      spellCheck={false}
                      className={cn(inputCls, "font-mono text-[12px]")}
                    />
                  </FormField>
                </>
              )}
              <div
                className="flex items-center justify-between gap-3 rounded-lg border border-line bg-bg/40 px-3 py-2.5 sm:col-span-2"
                id={tlsId}
              >
                <div className="min-w-0">
                  <div className="text-[12px] font-medium text-fg">{t("跳过证书验证")}</div>
                  <p className="mt-0.5 text-[11px] text-muted">{t("仅在自签名或测试节点上使用，会降低安全性。")}</p>
                </div>
                <Toggle checked={form.insecure} onChange={() => set("insecure", !form.insecure)} label={t("跳过证书验证")} />
              </div>
            </div>
          )}
        </section>
      )}
    </div>
  );
}
