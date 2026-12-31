import { useState } from "react";
import { NodesService, type PreviewResult, type SubscriptionInfo } from "../mygo";
import { NodeForm, emptyNodeForm, nodeFormToAddRequest, nodeFormValid, type NodeFormValues } from "./NodeForm";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import { Alert, Badge, Field, Segmented, cn, inputCls, primaryBtnCls, smallBtnCls } from "./ui";
import { UserAgentField } from "./UserAgentField";
import { t as tr, useT } from "../lib/i18n";
import { errorMessage } from "../lib/format";

type Tab = "subscription" | "links" | "manual";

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
  const [refreshMinutes, setRefreshMinutes] = useState("0");
  const [links, setLinks] = useState("");
  const [manual, setManual] = useState<NodeFormValues>(() => emptyNodeForm());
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
    const minutes = Number(refreshMinutes.trim() || "0");
    if (tab === "subscription" && (!Number.isInteger(minutes) || minutes < 0)) {
      setError(t("自动刷新间隔需为不小于 0 的整数。"));
      return;
    }
    setBusy(true);
    setError(null);
    try {
      if (tab === "subscription") {
        const effectiveUA = preview?.userAgent || ua.trim();
        await NodesService.addSubscription(subName.trim() || t("订阅"), subUrl.trim(), effectiveUA, useProxy, minutes);
      } else if (tab === "manual") {
        await NodesService.addNode(nodeFormToAddRequest(manual));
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
  const manualReady = nodeFormValid(manual);

  return (
    <Modal
      title={tab === "manual" ? t("添加节点") : t("导入节点")}
      size={tab === "manual" ? "lg" : "md"}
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
        <NodeForm form={manual} onChange={setManual} />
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
          <Field label={t("自动更新频率（分钟，0 表示关闭）")} hint={t("导入后每隔多少分钟自动刷新一次该订阅。")}>
            <input
              value={refreshMinutes}
              inputMode="numeric"
              onChange={(e) => setRefreshMinutes(e.target.value)}
              className={cn(inputCls, "w-28 font-mono tabular-nums")}
            />
          </Field>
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
