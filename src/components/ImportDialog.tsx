import { useState } from "react";
import {
  NodesService,
  type PreviewResult,
  type SubscriptionInfo,
} from "../mygo";
import { Modal } from "./Modal";

type Tab = "subscription" | "links";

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
  if (!sec) return "长期";
  return new Date(sec * 1000).toLocaleDateString();
}

function InfoLine({ info }: { info: SubscriptionInfo }) {
  if (!info.total && !info.expire) return null;
  const used = info.upload + info.download;
  return (
    <p className="mt-2 text-xs text-muted">
      流量 {formatBytes(used)} / {formatBytes(info.total)} · 到期 {formatExpire(info.expire)}
    </p>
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
  const [tab, setTab] = useState<Tab>(defaultTab);
  const [subName, setSubName] = useState("");
  const [subUrl, setSubUrl] = useState("");
  const [ua, setUa] = useState("");
  const [links, setLinks] = useState("");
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
          ? await NodesService.previewSubscription(subUrl.trim(), ua.trim())
          : await NodesService.previewLinks(links);
      setPreview(res);
    } catch (e) {
      setError(String(e));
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
        await NodesService.addSubscription(subName.trim() || "订阅", subUrl.trim(), ua.trim(), false);
      } else {
        await NodesService.importLinks(links);
      }
      onImported();
      onClose();
    } catch (e) {
      setError(String(e));
    } finally {
      setBusy(false);
    }
  };

  const canPreview =
    tab === "subscription" ? subUrl.trim().length > 0 : links.trim().length > 0;

  return (
    <Modal
      title="导入节点"
      onClose={onClose}
      footer={
        <>
          <button
            type="button"
            onClick={onClose}
            className="rounded-lg px-3 py-1.5 text-[13px] text-muted hover:bg-panel-2 hover:text-fg"
          >
            取消
          </button>
          <button
            type="button"
            disabled={!preview || preview.nodes.length === 0 || busy}
            onClick={() => void save()}
            className="rounded-lg bg-accent px-3.5 py-1.5 text-[13px] font-medium text-white disabled:cursor-not-allowed disabled:opacity-40"
          >
            {busy ? "处理中…" : `导入 ${preview?.nodes.length ?? 0} 个节点`}
          </button>
        </>
      }
    >
      <div className="mb-4 flex gap-1 rounded-lg bg-panel-2 p-1 text-[13px]">
        {(
          [
            ["subscription", "订阅链接"],
            ["links", "节点链接"],
          ] as const
        ).map(([id, label]) => (
          <button
            key={id}
            type="button"
            onClick={() => {
              setTab(id);
              resetPreview();
            }}
            className={`flex-1 rounded-md px-3 py-1.5 transition-colors ${
              tab === id ? "bg-panel font-medium shadow-sm" : "text-muted hover:text-fg"
            }`}
          >
            {label}
          </button>
        ))}
      </div>

      {tab === "subscription" ? (
        <div className="space-y-3">
          <label className="block">
            <span className="mb-1 block text-xs text-muted">名称（可选）</span>
            <input
              value={subName}
              onChange={(e) => setSubName(e.target.value)}
              placeholder="例如：机场 A"
              className="w-full rounded-lg border border-line bg-bg px-3 py-2 text-[13px] outline-none focus:border-accent"
            />
          </label>
          <label className="block">
            <span className="mb-1 block text-xs text-muted">订阅 URL</span>
            <input
              value={subUrl}
              onChange={(e) => {
                setSubUrl(e.target.value);
                resetPreview();
              }}
              placeholder="https://example.com/api/v1/client/subscribe?token=..."
              className="w-full rounded-lg border border-line bg-bg px-3 py-2 font-mono text-[12px] outline-none focus:border-accent"
            />
          </label>
          <label className="block">
            <span className="mb-1 block text-xs text-muted">User-Agent（可选，默认 clash.meta）</span>
            <input
              value={ua}
              onChange={(e) => setUa(e.target.value)}
              placeholder="clash.meta"
              className="w-full rounded-lg border border-line bg-bg px-3 py-2 font-mono text-[12px] outline-none focus:border-accent"
            />
          </label>
        </div>
      ) : (
        <label className="block">
          <span className="mb-1 block text-xs text-muted">
            每行一条分享链接，支持 ss / vmess / vless / trojan / hysteria2 / tuic / anytls / socks / http
          </span>
          <textarea
            value={links}
            onChange={(e) => {
              setLinks(e.target.value);
              resetPreview();
            }}
            rows={7}
            placeholder={"vless://...\ntrojan://...\nss://..."}
            className="w-full resize-y rounded-lg border border-line bg-bg px-3 py-2 font-mono text-[12px] leading-relaxed outline-none focus:border-accent"
          />
        </label>
      )}

      <div className="mt-4 flex items-center gap-3">
        <button
          type="button"
          disabled={!canPreview || busy}
          onClick={() => void preview_()}
          className="rounded-lg border border-line bg-panel-2 px-3 py-1.5 text-[13px] font-medium hover:border-accent disabled:cursor-not-allowed disabled:opacity-40"
        >
          {busy ? "解析中…" : "解析预览"}
        </button>
        {preview && (
          <span className="text-xs text-muted">
            格式：{preview.format} · 识别 {preview.nodes.length} 个节点
            {preview.errors.length > 0 && ` · ${preview.errors.length} 条无效`}
          </span>
        )}
      </div>

      {error && (
        <p className="mt-3 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          {error}
        </p>
      )}

      {preview && (
        <div className="mt-4">
          <InfoLine info={preview.info} />
          {preview.nodes.length > 0 && (
            <ul className="mt-3 max-h-52 divide-y divide-line overflow-y-auto rounded-lg border border-line">
              {preview.nodes.map((n, i) => (
                <li key={`${n.fingerprint ?? n.name}-${i}`} className="flex items-center gap-2 px-3 py-2 text-[13px]">
                  <span className="rounded bg-panel-2 px-1.5 py-0.5 font-mono text-[11px] text-muted">
                    {n.protocol}
                  </span>
                  <span className="min-w-0 flex-1 truncate">{n.name}</span>
                  <span className="font-mono text-[11px] text-muted">
                    {n.server}:{n.port}
                  </span>
                </li>
              ))}
            </ul>
          )}
          {preview.errors.length > 0 && (
            <ul className="mt-2 space-y-1 text-xs text-red-600 dark:text-red-400">
              {preview.errors.slice(0, 5).map((e, i) => (
                <li key={i}>
                  第 {e.Index + 1} 条：{e.Reason}
                  {e.Raw ? `（${e.Raw}）` : ""}
                </li>
              ))}
              {preview.errors.length > 5 && <li>…还有 {preview.errors.length - 5} 条无效</li>}
            </ul>
          )}
        </div>
      )}
    </Modal>
  );
}
