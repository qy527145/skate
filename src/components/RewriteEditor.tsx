import { useMemo, useState, type ClipboardEvent, type ReactNode } from "react";
import { RewriteService, type RewriteAction, type RewriteRule, type TestResult } from "../mygo";
import { Icon, type IconName } from "./Icon";
import { Modal } from "./Modal";
import { Toggle } from "./Toggle";
import {
  Badge,
  Field,
  IconButton,
  Segmented,
  Spinner,
  cn,
  inputCls,
  primaryBtnCls,
  smallBtnCls,
  smBtn,
} from "./ui";
import { errorMessage } from "../lib/format";
import { t } from "../lib/i18n";
import { METHODS, actionIcon, actionLabel, newAction, parseSingleURL, parseTargetURL } from "../lib/rewrite";

const ACTION_CHOICES: { type: string; label: string }[] = [
  { type: "removeResponseHeader", label: "删响应头" },
  { type: "setResponseHeader", label: "改响应头" },
  { type: "replaceBody", label: "替换响应体" },
  { type: "mock", label: "固定返回" },
  { type: "redirect", label: "重定向" },
  { type: "block", label: "阻断" },
  { type: "script", label: "Python 脚本" },
  { type: "setRequestHeader", label: "改请求头" },
  { type: "removeRequestHeader", label: "删请求头" },
];

function SectionTitle({ icon, title, hint }: { icon: IconName; title: string; hint?: string }) {
  return (
    <div className="mb-3 flex items-start gap-2">
      <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel text-muted">
        <Icon name={icon} className="size-3.5" />
      </span>
      <div className="min-w-0">
        <h3 className="text-[13px] font-semibold text-fg">{title}</h3>
        {hint && <p className="mt-0.5 text-[11px] leading-relaxed text-faint">{hint}</p>}
      </div>
    </div>
  );
}

function ChipToggle({
  active,
  onClick,
  children,
  disabled,
}: {
  active: boolean;
  onClick: () => void;
  children: ReactNode;
  disabled?: boolean;
}) {
  return (
    <button
      type="button"
      aria-pressed={active}
      disabled={disabled}
      onClick={onClick}
      className={cn(
        "rounded-md border px-2 py-1 font-mono text-[11px] transition-colors duration-150 disabled:opacity-40",
        active
          ? "border-accent/50 bg-accent/10 text-accent"
          : "border-line-strong bg-panel text-muted hover:text-fg",
      )}
    >
      {children}
    </button>
  );
}

function HeadersEditor({
  headers,
  onChange,
}: {
  headers: Record<string, string> | undefined;
  onChange: (next: Record<string, string>) => void;
}) {
  const entries = Object.entries(headers ?? {});
  const setAt = (index: number, name: string, value: string) => {
    const next: Record<string, string> = {};
    entries.forEach(([k, v], i) => {
      const key = i === index ? name : k;
      if (!key) return;
      next[key] = i === index ? value : v;
    });
    if (!entries[index]) next[name] = value;
    onChange(next);
  };
  return (
    <div className="space-y-1.5">
      {entries.map(([name, value], i) => (
        <div key={i} className="flex items-center gap-1.5">
          <input
            value={name}
            aria-label={t("响应头名称")}
            onChange={(e) => setAt(i, e.target.value, value)}
            placeholder="content-type"
            className={cn(inputCls, "h-8 flex-1 font-mono text-[12px]")}
          />
          <input
            value={value}
            aria-label={t("响应头值")}
            onChange={(e) => setAt(i, name, e.target.value)}
            placeholder="application/json"
            className={cn(inputCls, "h-8 flex-[1.4] font-mono text-[12px]")}
          />
          <IconButton
            icon="trash"
            size="sm"
            tone="danger"
            label={t("删除这个响应头")}
            onClick={() => {
              const next = { ...(headers ?? {}) };
              delete next[name];
              onChange(next);
            }}
          />
        </div>
      ))}
      <button
        type="button"
        onClick={() => onChange({ ...(headers ?? {}), "": "" })}
        className={cn(smallBtnCls, smBtn, "w-full border-dashed text-muted")}
      >
        <Icon name="plus" className="size-3" />
        {t("添加响应头")}
      </button>
    </div>
  );
}

function ActionCard({
  action,
  index,
  total,
  scriptExample,
  onChange,
  onMove,
  onRemove,
}: {
  action: RewriteAction;
  index: number;
  total: number;
  scriptExample: string;
  onChange: (a: RewriteAction) => void;
  onMove: (delta: number) => void;
  onRemove: () => void;
}) {
  const patch = (p: Partial<RewriteAction>) => onChange({ ...action, ...p });
  const icon = actionIcon(action) as IconName;
  return (
    <div className="rounded-xl border border-line bg-panel-2/20">
      <div className="flex items-center gap-2 border-b border-line/70 px-3 py-2">
        <span className="grid size-6 shrink-0 place-items-center rounded-md border border-line bg-panel text-muted">
          <Icon name={icon} className="size-3" />
        </span>
        <span className="min-w-0 truncate text-[12px] font-medium text-fg">{actionLabel(action)}</span>
        <div className="ml-auto flex shrink-0 items-center gap-0.5">
          <IconButton
            icon="arrowUp"
            size="sm"
            label={t("上移动作")}
            disabled={index === 0}
            onClick={() => onMove(-1)}
          />
          <IconButton
            icon="arrowDown"
            size="sm"
            label={t("下移动作")}
            disabled={index === total - 1}
            onClick={() => onMove(1)}
          />
          <IconButton icon="trash" size="sm" tone="danger" label={t("删除动作")} onClick={onRemove} />
        </div>
      </div>
      <div className="space-y-2.5 p-3">
        {action.type === "setRequestHeader" || action.type === "setResponseHeader" ? (
          <div className="grid grid-cols-[1fr_1.3fr] gap-2">
            <input
              value={action.name ?? ""}
              onChange={(e) => patch({ name: e.target.value })}
              placeholder="user-agent"
              aria-label={t("头名称")}
              className={cn(inputCls, "h-8 font-mono text-[12px]")}
            />
            <input
              value={action.value ?? ""}
              onChange={(e) => patch({ value: e.target.value })}
              placeholder={t("新的值")}
              aria-label={t("头字段值")}
              className={cn(inputCls, "h-8 font-mono text-[12px]")}
            />
          </div>
        ) : null}

        {action.type === "removeRequestHeader" || action.type === "removeResponseHeader" ? (
          <input
            value={action.name ?? ""}
            onChange={(e) => patch({ name: e.target.value })}
            placeholder="content-security-policy"
            aria-label={t("要删除的头名称")}
            className={cn(inputCls, "h-8 font-mono text-[12px]")}
          />
        ) : null}

        {action.type === "replaceBody" ? (
          <div className="space-y-2">
            <input
              value={action.pattern ?? ""}
              onChange={(e) => patch({ pattern: e.target.value })}
              placeholder={t("查找内容（支持正则）")}
              aria-label={t("要查找的内容")}
              className={cn(inputCls, "h-8 font-mono text-[12px]")}
            />
            <input
              value={action.replacement ?? ""}
              onChange={(e) => patch({ replacement: e.target.value })}
              placeholder={t("替换为")}
              aria-label={t("替换为")}
              className={cn(inputCls, "h-8 font-mono text-[12px]")}
            />
            <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
              <div className="flex items-center gap-1.5 text-[11px] text-muted">
                <Toggle
                  size="sm"
                  checked={action.regex !== false}
                  onChange={() => patch({ regex: action.regex === false })}
                  label={t("按正则匹配")}
                />
                {t("正则")}
              </div>
              <div className="flex items-center gap-1.5 text-[11px] text-muted">
                <Toggle
                  size="sm"
                  checked={action.all !== false}
                  onChange={() => patch({ all: action.all === false })}
                  label={t("替换全部匹配")}
                />
                {t("全部匹配")}
              </div>
              <label className="ml-auto flex items-center gap-1.5 text-[11px] text-faint">
                {t("上限")}
                <input
                  value={String(Math.round((action.maxBodyBytes || 2 * 1024 * 1024) / 1024))}
                  onChange={(e) => {
                    const kb = Number(e.target.value);
                    if (Number.isFinite(kb) && kb > 0) patch({ maxBodyBytes: Math.round(kb) * 1024 });
                  }}
                  inputMode="numeric"
                  aria-label={t("响应体大小上限（KiB）")}
                  className={cn(inputCls, "h-7 w-16 px-2 font-mono text-[11px]")}
                />
                KiB
              </label>
            </div>
          </div>
        ) : null}

        {action.type === "mock" ? (
          <div className="space-y-2">
            <div className="flex items-center gap-2">
              <span className="text-[11px] text-faint">{t("状态码")}</span>
              <input
                value={String(action.status ?? 200)}
                onChange={(e) => patch({ status: Number(e.target.value) || 200 })}
                inputMode="numeric"
                aria-label={t("状态码")}
                className={cn(inputCls, "h-8 w-20 font-mono text-[12px]")}
              />
              <Badge tone="accent">{t("不请求上游")}</Badge>
            </div>
            <textarea
              value={action.body ?? ""}
              onChange={(e) => patch({ body: e.target.value })}
              rows={4}
              placeholder='{"ok":true}'
              aria-label={t("固定响应内容")}
              className={cn(inputCls, "resize-y font-mono text-[12px]")}
            />
            <HeadersEditor headers={action.headers} onChange={(headers) => patch({ headers })} />
          </div>
        ) : null}

        {action.type === "redirect" ? (
          <div className="grid grid-cols-[1fr_auto] gap-2">
            <input
              value={action.url ?? ""}
              onChange={(e) => patch({ url: e.target.value })}
              placeholder="https://example.com/new"
              aria-label={t("重定向地址")}
              className={cn(inputCls, "h-8 font-mono text-[12px]")}
            />
            <select
              value={String(action.status ?? 302)}
              onChange={(e) => patch({ status: Number(e.target.value) })}
              aria-label={t("重定向状态码")}
              className={cn(inputCls, "h-8 w-24 text-[12px]")}
            >
              {[301, 302, 303, 307, 308].map((code) => (
                <option key={code} value={code}>
                  {code}
                </option>
              ))}
            </select>
          </div>
        ) : null}

        {action.type === "block" ? (
          <div className="flex items-center gap-2">
            <span className="text-[11px] text-faint">{t("返回")}</span>
            <select
              value={String(action.status ?? 403)}
              onChange={(e) => patch({ status: Number(e.target.value) })}
              aria-label={t("阻断状态码")}
              className={cn(inputCls, "h-8 w-28 text-[12px]")}
            >
              {[403, 404, 451, 502].map((code) => (
                <option key={code} value={code}>
                  {code}
                </option>
              ))}
            </select>
            <span className="text-[11px] text-faint">{t("不再转发这个请求")}</span>
          </div>
        ) : null}

        {action.type === "script" && action.script ? (
          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone="cyan">Python</Badge>
              {(["request", "response"] as const).map((phase) => {
                const phases = action.script?.phases ?? [];
                const on = phases.includes(phase);
                return (
                  <ChipToggle
                    key={phase}
                    active={on}
                    onClick={() =>
                      patch({
                        script: {
                          ...action.script!,
                          phases: on ? phases.filter((p) => p !== phase) : [...phases, phase],
                        },
                      })
                    }
                  >
                    {phase === "request" ? "pre" : "post"}
                  </ChipToggle>
                );
              })}
              <label className="ml-auto flex items-center gap-1.5 text-[11px] text-faint">
                {t("body")}
                <select
                  value={action.script.body ?? "none"}
                  onChange={(e) => patch({ script: { ...action.script!, body: e.target.value } })}
                  aria-label={t("脚本可访问的 body 类型")}
                  className={cn(inputCls, "h-7 w-20 px-2 text-[11px]")}
                >
                  <option value="none">none</option>
                  <option value="text">text</option>
                  <option value="bytes">bytes</option>
                </select>
              </label>
              <label className="flex items-center gap-1.5 text-[11px] text-faint">
                {t("超时")}
                <input
                  value={String(action.script.timeoutMs ?? 1500)}
                  onChange={(e) => {
                    const ms = Number(e.target.value);
                    if (Number.isFinite(ms) && ms > 0) patch({ script: { ...action.script!, timeoutMs: Math.round(ms) } });
                  }}
                  inputMode="numeric"
                  aria-label={t("脚本超时（毫秒）")}
                  className={cn(inputCls, "h-7 w-16 px-2 font-mono text-[11px]")}
                />
                ms
              </label>
            </div>
            <div className="rounded-lg border border-line bg-bg/50">
              <div className="flex items-center justify-between border-b border-line px-2.5 py-1.5">
                <span className="font-mono text-[11px] text-faint">hook.py</span>
                <button
                  type="button"
                  onClick={() => patch({ script: { ...action.script!, source: scriptExample } })}
                  className={cn(smallBtnCls, smBtn, "h-6")}
                >
                  <Icon name="refresh" className="size-3" />
                  {t("插入示例")}
                </button>
              </div>
              <textarea
                value={action.script.source}
                onChange={(e) => patch({ script: { ...action.script!, source: e.target.value } })}
                rows={12}
                spellCheck={false}
                aria-label={t("Python 脚本内容")}
                className="w-full resize-y bg-transparent px-2.5 py-2 font-mono text-[11.5px] leading-relaxed text-fg outline-none"
              />
            </div>
            <p className="text-[11px] leading-relaxed text-faint">
              {t("定义 match(req) 做二次判断，pre(req) 改请求，post(req, res) 改响应；返回 {status, headers, body} 可直接短路。")}
            </p>
          </div>
        ) : null}
      </div>
    </div>
  );
}

export function RewriteEditor({
  rule,
  isNew,
  scriptExample,
  onClose,
  onSaved,
}: {
  rule: RewriteRule;
  isNew: boolean;
  scriptExample: string;
  onClose: () => void;
  onSaved: (rule: RewriteRule) => void;
}) {
  const [form, setForm] = useState<RewriteRule>(rule);
  const [hostsText, setHostsText] = useState((rule.match.hosts.values ?? []).join("\n"));
  const [contentTypesText, setContentTypesText] = useState((rule.match.contentTypes ?? []).join(", "));
  const [statusesText, setStatusesText] = useState((rule.match.statuses ?? []).join(", "));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [testURL, setTestURL] = useState("");
  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<TestResult | null>(null);
  const [testError, setTestError] = useState<string | null>(null);
  const [quickURL, setQuickURL] = useState("");
  const [quickError, setQuickError] = useState<string | null>(null);
  const [quickNote, setQuickNote] = useState<string | null>(null);

  const patch = (p: Partial<RewriteRule>) => setForm((f) => ({ ...f, ...p }));

  const methods = form.match.methods ?? [];
  const toggleMethod = (method: string) => {
    const next = methods.includes(method) ? methods.filter((m) => m !== method) : [...methods, method];
    patch({ match: { ...form.match, methods: next } });
  };

  const buildRule = useMemo(() => {
    return (): RewriteRule => {
      const hosts = hostsText
        .split(/[\n,，\s]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      const contentTypes = contentTypesText
        .split(/[,，;\s]+/)
        .map((s) => s.trim())
        .filter(Boolean);
      const statuses = statusesText
        .split(/[,，;\s]+/)
        .map((s) => Number(s.trim()))
        .filter((n) => Number.isInteger(n) && n >= 100 && n <= 599);
      const actions = form.actions.map((a) => {
        if (a.type === "mock" && a.headers) {
          const headers: Record<string, string> = {};
          for (const [k, v] of Object.entries(a.headers)) {
            if (k.trim()) headers[k.trim()] = v;
          }
          return { ...a, headers };
        }
        return a;
      });
      return {
        ...form,
        name: form.name.trim(),
        match: {
          ...form.match,
          hosts: { ...form.match.hosts, values: hosts },
          contentTypes,
          statuses,
        },
        actions,
      };
    };
  }, [form, hostsText, contentTypesText, statusesText]);

  const parsedNote = (parsed: NonNullable<ReturnType<typeof parseTargetURL>>, keptPath: boolean) =>
    keptPath
      ? t("已从网址取域名 {host}；原有路径条件保持不变。", { host: parsed.host })
      : t("已从网址填入 {host}，路径 {path}。", {
          host: parsed.host,
          path: parsed.pathRegex || t("该域名下全部路径"),
        });

  const applyQuickURL = (raw = quickURL) => {
    const parsed = parseTargetURL(raw);
    if (!parsed) {
      setQuickError(t("网址格式无效，请粘贴完整的 http(s) 地址。"));
      setQuickNote(null);
      return;
    }
    setQuickURL(parsed.raw);
    setHostsText(parsed.host);
    setForm((f) => ({
      ...f,
      name: f.name.trim() ? f.name : parsed.name,
      match: {
        ...f.match,
        hosts: { type: "exact", values: [parsed.host] },
        pathRegex: parsed.pathRegex,
      },
    }));
    const extras = [
      parsed.port ? t("端口不参与匹配") : "",
      parsed.hasQuery ? t("查询串不参与匹配") : "",
      parsed.scheme === "http" ? t("明文 HTTP 无需信任 CA") : "",
    ].filter(Boolean);
    setQuickNote(
      t("已解析为 {host}，路径 {path}。{extras}", {
        host: parsed.host,
        path: parsed.pathRegex || t("该域名下全部路径"),
        extras: extras.join("；"),
      }),
    );
    setQuickError(null);
    setTestResult(null);
    setTestError(null);
  };

  const absorbPastedURL = (e: ClipboardEvent<HTMLTextAreaElement>) => {
    const parsed = parseSingleURL(e.clipboardData.getData("text"));
    if (!parsed) return;
    e.preventDefault();
    setHostsText(parsed.host);
    setForm((f) => ({
      ...f,
      name: f.name.trim() ? f.name : parsed.name,
      match: {
        ...f.match,
        hosts: { type: "exact", values: [parsed.host] },
        pathRegex: (f.match.pathRegex ?? "").trim() ? f.match.pathRegex : parsed.pathRegex,
      },
    }));
    setQuickURL(parsed.raw);
    setQuickError(null);
    setTestResult(null);
    setTestError(null);
    setQuickNote(parsedNote(parsed, Boolean((form.match.pathRegex ?? "").trim())));
  };

  const runTest = async () => {
    setTesting(true);
    setTestError(null);
    setTestResult(null);
    try {
      const payload = buildRule();
      if (!payload.name) {
        setTestError(t("请先填写规则名称。"));
        return;
      }
      const result = await RewriteService.test(payload, testURL);
      setTestResult(result);
    } catch (e) {
      setTestError(errorMessage(e));
    } finally {
      setTesting(false);
    }
  };

  const save = async () => {
    setSaving(true);
    setError(null);
    try {
      const payload = buildRule();
      if (!payload.name) {
        setError(t("请填写规则名称。"));
        return;
      }
      if (!payload.match.hosts.values.length) {
        setError(t("请至少填写一个域名：它决定哪些流量需要解密。"));
        return;
      }
      const saved = await RewriteService.save(payload);
      onSaved(saved);
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  const addAction = (type: string) => {
    setForm((f) => ({ ...f, actions: [...f.actions, newAction(type, scriptExample)] }));
  };

  return (
    <Modal
      size="xl"
      title={isNew ? t("新建改写规则") : t("编辑改写规则")}
      onClose={saving ? () => {} : onClose}
      footer={
        <>
          <span className="mr-auto hidden text-[11px] text-faint sm:inline">
            {t("保存后规则会编译给 mitmweb，通常 1 秒内生效。")}
          </span>
          <button type="button" onClick={onClose} disabled={saving} className={smallBtnCls}>
            {t("取消")}
          </button>
          <button type="button" onClick={() => void save()} disabled={saving} className={primaryBtnCls}>
            {saving ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
            {saving ? t("保存中…") : t("保存")}
          </button>
        </>
      }
    >
      <div className="space-y-5">
        <div className="flex flex-wrap items-center gap-3">
          <input
            value={form.name}
            onChange={(e) => patch({ name: e.target.value })}
            placeholder={t("例如 去掉信息流广告字段")}
            aria-label={t("规则名称")}
            className={cn(inputCls, "h-10 min-w-48 flex-1 text-[15px] font-semibold")}
          />
          <div className="flex shrink-0 items-center gap-2 text-[12px] text-muted">
            <Toggle
              checked={form.enabled}
              onChange={() => patch({ enabled: !form.enabled })}
              label={t("启用这条规则")}
            />
            {t("启用")}
          </div>
          <div className="flex shrink-0 items-center gap-2 text-[12px] text-muted">
            <Toggle
              checked={form.dryRun}
              onChange={() => patch({ dryRun: !form.dryRun })}
              label={t("试运行：只记录命中，不改内容")}
            />
            {t("试运行")}
          </div>
        </div>

        <section className="rounded-xl border border-accent/25 bg-accent/[0.055] p-3.5">
          <div className="flex items-start gap-2.5">
            <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border border-accent/25 bg-accent/10 text-accent">
              <Icon name="link" className="size-3.5" />
            </span>
            <div className="min-w-0 flex-1">
              <p className="text-[12px] font-medium text-fg">{t("粘贴完整网址，自动拆好")}</p>
              <p className="mt-0.5 text-[11px] leading-relaxed text-faint">
                {t("会填入域名与路径正则（覆盖当前匹配条件）；查询串默认不参与匹配，之后仍可手动调整。")}
              </p>
            </div>
          </div>
          <div className="mt-2.5 flex flex-wrap gap-2">
            <input
              value={quickURL}
              onChange={(e) => setQuickURL(e.target.value)}
              onPaste={(e) => {
                const text = e.clipboardData.getData("text").trim();
                if (!text) return;
                e.preventDefault();
                setQuickURL(text);
                if (parseTargetURL(text)) applyQuickURL(text);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  applyQuickURL();
                }
              }}
              placeholder="https://mediahub.527145.xyz/tvbox/source.json"
              aria-label={t("快速填充网址")}
              autoComplete="off"
              spellCheck={false}
              className={cn(inputCls, "h-9 min-w-48 flex-1 font-mono text-[12px]")}
            />
            <button type="button" onClick={() => applyQuickURL()} className={smallBtnCls}>
              <Icon name="zap" className="size-3.5" />
              {t("解析并填充")}
            </button>
          </div>
          {quickError && <p className="mt-2 text-[12px] text-danger">{quickError}</p>}
          {quickNote && !quickError && <p className="mt-2 text-[11px] leading-relaxed text-ok">{quickNote}</p>}
        </section>

        <div className="grid gap-5 lg:grid-cols-[minmax(0,0.95fr)_minmax(0,1.05fr)]">
          <section className="min-w-0">
            <SectionTitle
              icon="globe"
              title={t("匹配")}
              hint={t("先按域名决定是否解密，再用方法、路径和响应条件缩小范围。")}
            />
            <div className="space-y-3">
              <Field label={t("域名匹配方式")}>
                <Segmented
                  fill
                  value={form.match.hosts.type === "exact" ? "exact" : "suffix"}
                  options={[
                    { id: "suffix", label: t("后缀匹配（含子域）") },
                    { id: "exact", label: t("精确匹配") },
                  ]}
                  onChange={(type) => patch({ match: { ...form.match, hosts: { ...form.match.hosts, type } } })}
                />
              </Field>
              <Field
                label={t("域名（每行一个）")}
                hint={t("可直接粘贴完整网址，会自动拆成域名与路径。该域名下所有路径都会解密，路径条件只决定是否改写。")}
              >
                <textarea
                  value={hostsText}
                  onChange={(e) => setHostsText(e.target.value)}
                  onPaste={absorbPastedURL}
                  rows={3}
                  placeholder={"api.example.com\ncdn.example.com"}
                  className={cn(inputCls, "resize-y font-mono text-[12px]")}
                />
              </Field>
              <Field label={t("请求方法（留空为全部）")}>
                <div className="flex flex-wrap gap-1.5">
                  {METHODS.map((method) => (
                    <ChipToggle
                      key={method}
                      active={methods.includes(method)}
                      onClick={() => toggleMethod(method)}
                    >
                      {method}
                    </ChipToggle>
                  ))}
                </div>
              </Field>
              <Field
                label={t("路径正则（可选）")}
                hint={t("匹配路径与查询串，例如 ^/api/feed。留空表示该域名下所有路径。")}
              >
                <input
                  value={form.match.pathRegex ?? ""}
                  onChange={(e) => patch({ match: { ...form.match, pathRegex: e.target.value } })}
                  placeholder="^/api/(feed|timeline)"
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
              <div className="grid gap-3 sm:grid-cols-2">
                <Field
                  label={t("响应 Content-Type（可选）")}
                  hint={t("逗号分隔，包含即命中。")}
                >
                  <input
                    value={contentTypesText}
                    onChange={(e) => setContentTypesText(e.target.value)}
                    placeholder="application/json"
                    className={cn(inputCls, "font-mono text-[12px]")}
                  />
                </Field>
                <Field label={t("响应状态码（可选）")} hint={t("逗号分隔，例如 200, 304。")}>
                  <input
                    value={statusesText}
                    onChange={(e) => setStatusesText(e.target.value)}
                    placeholder="200"
                    className={cn(inputCls, "font-mono text-[12px]")}
                  />
                </Field>
              </div>
            </div>
          </section>

          <section className="min-w-0">
            <SectionTitle
              icon="sliders"
              title={t("动作")}
              hint={t("按顺序执行；所有命中规则的动作依次叠加，固定返回/重定向/阻断会终止后续处理。")}
            />
            <div className="space-y-2">
              {form.actions.map((action, i) => (
                <ActionCard
                  key={`${action.type}-${i}`}
                  action={action}
                  index={i}
                  total={form.actions.length}
                  scriptExample={scriptExample}
                  onChange={(next) =>
                    setForm((f) => ({ ...f, actions: f.actions.map((a, j) => (j === i ? next : a)) }))
                  }
                  onMove={(delta) => {
                    const target = i + delta;
                    if (target < 0 || target >= form.actions.length) return;
                    setForm((f) => {
                      const next = [...f.actions];
                      [next[i], next[target]] = [next[target]!, next[i]!];
                      return { ...f, actions: next };
                    });
                  }}
                  onRemove={() => setForm((f) => ({ ...f, actions: f.actions.filter((_, j) => j !== i) }))}
                />
              ))}
              {form.actions.length === 0 && (
                <p className="rounded-xl border border-dashed border-line px-3 py-4 text-center text-[12px] text-faint">
                  {t("还没有动作。从下面添加一个。")}
                </p>
              )}
            </div>
            <div className="mt-3">
              <p className="mb-1.5 text-[11px] font-medium text-muted">{t("添加动作")}</p>
              <div className="flex flex-wrap gap-1.5">
                {ACTION_CHOICES.map((choice) => (
                  <button
                    key={choice.type}
                    type="button"
                    onClick={() => addAction(choice.type)}
                    className={cn(
                      "inline-flex items-center gap-1 rounded-lg border border-line-strong bg-panel px-2.5 py-1.5 text-[11px] text-muted transition-colors hover:border-accent/40 hover:text-fg",
                    )}
                  >
                    <Icon name="plus" className="size-3" />
                    {choice.label}
                  </button>
                ))}
              </div>
            </div>
          </section>
        </div>

        <section className="rounded-xl border border-line bg-panel-2/35 p-3.5">
          <div className="flex flex-wrap items-center gap-2">
            <span className="grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel text-muted">
              <Icon name="zap" className="size-3.5" />
            </span>
            <div className="min-w-0 flex-1">
              <p className="text-[12px] font-medium text-fg">{t("测试这条规则")}</p>
              <p className="text-[11px] text-faint">{t("输入一个网址，检查域名、方法、路径是否命中。响应条件要等真实响应才能判断。")}</p>
            </div>
          </div>
          <div className="mt-2.5 flex flex-wrap gap-2">
            <input
              value={testURL}
              onChange={(e) => setTestURL(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter") void runTest();
              }}
              placeholder="https://api.example.com/api/feed"
              aria-label={t("要测试的网址")}
              className={cn(inputCls, "h-9 min-w-48 flex-1 font-mono text-[12px]")}
            />
            <button type="button" onClick={() => void runTest()} disabled={testing} className={smallBtnCls}>
              {testing ? <Spinner className="size-3.5" /> : <Icon name="search" className="size-3.5" />}
              {t("测试匹配")}
            </button>
          </div>
          {testError && <p className="mt-2 text-[12px] text-danger">{testError}</p>}
          {testResult && (
            <div
              className={cn(
                "mt-2 rounded-lg border px-3 py-2 text-[12px]",
                testResult.matched
                  ? "border-ok/25 bg-ok/8 text-ok"
                  : "border-line bg-panel text-muted",
              )}
            >
              <span className="font-medium">{testResult.matched ? t("命中") : t("不命中")}</span>
              <span className="mx-1.5 text-faint">·</span>
              {testResult.reason}
            </div>
          )}
        </section>

        {error && (
          <p className="rounded-xl border border-danger/30 bg-danger/8 px-3 py-2 text-[12px] leading-relaxed text-danger">
            {error}
          </p>
        )}
      </div>
    </Modal>
  );
}
