import { useCallback, useEffect, useMemo, useState } from "react";
import {
  CaptureService,
  RewriteService,
  type RewritePreviewResult,
  type RewriteRule,
  type RewriteStatus,
} from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { Icon, type IconName } from "../components/Icon";
import { Toggle } from "../components/Toggle";
import { RewriteEditor } from "../components/RewriteEditor";
import { useConfirm } from "../components/Confirm";
import {
  Alert,
  Badge,
  IconButton,
  Spinner,
  cn,
  inputCls,
  primaryBtnCls,
  smallBtnCls,
  smBtn,
} from "../components/ui";
import { errorMessage } from "../lib/format";
import { t, useT } from "../lib/i18n";
import {
  SCRIPT_EXAMPLE,
  actionIcon,
  actionLabel,
  actionTone,
  cloneRule,
  emptyRule,
  newAction,
  parseTargetURL,
  ruleStat,
  templateRules,
} from "../lib/rewrite";

function Metric({ label, value, hint }: { label: string; value: string | number; hint: string }) {
  return (
    <div className="min-w-0 px-5 py-3.5">
      <div className="text-[19px] leading-none font-semibold tracking-tight text-fg tabular-nums">{value}</div>
      <div className="mt-1 text-[11px] font-medium text-muted">{label}</div>
      <div className="mt-0.5 truncate text-[10.5px] text-faint">{hint}</div>
    </div>
  );
}

function statusPill(status: RewriteStatus) {
  if (!status.master) return { tone: "neutral" as const, label: t("已关闭") };
  if (status.enabled === 0) return { tone: "neutral" as const, label: t("没有启用的规则") };
  if (!status.mitmwebFound) return { tone: "danger" as const, label: t("缺少 mitmweb") };
  if (!status.mitmwebListening) return { tone: "warn" as const, label: t("等待解密进程") };
  if (!status.addonLoaded) return { tone: "warn" as const, label: t("等待规则加载") };
  if (!status.ca.trusted) return { tone: "warn" as const, label: t("CA 未信任") };
  if (!status.proxyRunning) return { tone: "neutral" as const, label: t("代理未运行") };
  if (status.captureActive) return { tone: "ok" as const, label: t("改写已生效") };
  return { tone: "warn" as const, label: t("等待内核抓包") };
}

function EmptyState({
  onTemplate,
  onBlank,
}: {
  onTemplate: (rule: RewriteRule) => void;
  onBlank: () => void;
}) {
  const templates = templateRules();
  return (
    <Card bodyClassName="p-0" className="overflow-hidden">
      <div className="flex flex-col items-center px-6 pt-9 pb-7 text-center">
        <svg
          viewBox="0 0 300 92"
          className="h-[92px] w-[300px] max-w-full"
          fill="none"
          aria-hidden="true"
        >
          <path d="M28 46h44" stroke="var(--color-line-strong)" strokeDasharray="3 5" strokeLinecap="round" />
          <circle cx="28" cy="46" r="4" fill="var(--color-accent)" opacity=".9" />
          <rect x="78" y="32" width="86" height="28" rx="8" stroke="var(--color-line-strong)" fill="var(--color-panel-2)" />
          <text x="121" y="50" textAnchor="middle" fontSize="10" fill="var(--color-muted)" fontFamily="var(--font-mono)">
            match
          </text>
          <path d="M170 46h36" stroke="var(--color-line-strong)" strokeDasharray="3 5" strokeLinecap="round" />
          <path d="m202 42 6 4-6 4" stroke="var(--color-accent)" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round" />
          <rect x="214" y="32" width="58" height="28" rx="8" stroke="var(--color-accent)" strokeOpacity=".5" fill="var(--color-accent)" fillOpacity=".08" />
          <text x="243" y="50" textAnchor="middle" fontSize="10" fill="var(--color-accent)" fontFamily="var(--font-mono)">
            rewrite
          </text>
        </svg>
        <h2 className="mt-4 text-[15px] font-semibold tracking-tight text-fg">{t("还没有改写规则")}</h2>
        <p className="mt-1 max-w-md text-[12px] leading-relaxed text-muted">
          {t("改写只作用于你填写的域名：skate 会把这些域名加入解密范围，命中后再按规则修改响应。")}
        </p>
      </div>
      <div className="grid gap-2 border-t border-line bg-panel-2/20 p-4 sm:grid-cols-2">
        {templates.map((tpl) => (
          <button
            key={tpl.id}
            type="button"
            onClick={() => onTemplate(tpl.rule)}
            className="group flex items-start gap-2.5 rounded-xl border border-line bg-panel p-3 text-left transition-colors hover:border-accent/40 hover:bg-panel-2/40"
          >
            <span className="mt-0.5 grid size-7 shrink-0 place-items-center rounded-lg border border-line bg-panel-2 text-muted transition-colors group-hover:text-accent">
              <Icon name={(tpl.id === "script" ? "terminal" : tpl.id === "mock" ? "database" : tpl.id === "headers" ? "shield" : "zap") as IconName} className="size-3.5" />
            </span>
            <span className="min-w-0">
              <span className="block text-[12px] font-medium text-fg">{t(tpl.title)}</span>
              <span className="mt-0.5 block text-[11px] leading-relaxed text-faint">{t(tpl.description)}</span>
            </span>
          </button>
        ))}
      </div>
      <div className="flex justify-center border-t border-line px-4 py-3.5">
        <button type="button" onClick={onBlank} className={smallBtnCls}>
          <Icon name="plus" className="size-3.5" />
          {t("从空白规则开始")}
        </button>
      </div>
    </Card>
  );
}

export function Rewrite() {
  useT();
  const confirm = useConfirm();
  const [rules, setRules] = useState<RewriteRule[] | null>(null);
  const [status, setStatus] = useState<RewriteStatus | null>(null);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [editor, setEditor] = useState<{ rule: RewriteRule; isNew: boolean } | null>(null);
  const [scriptExample, setScriptExample] = useState(SCRIPT_EXAMPLE);
  const [testURL, setTestURL] = useState("");
  const [testing, setTesting] = useState(false);
  const [preview, setPreview] = useState<RewritePreviewResult | null>(null);
  const [testError, setTestError] = useState<string | null>(null);
  const [quickURL, setQuickURL] = useState("");
  const [quickError, setQuickError] = useState<string | null>(null);

  const load = useCallback(async () => {
    try {
      const [list, st] = await Promise.all([RewriteService.list(), RewriteService.status()]);
      setRules(list);
      setStatus(st);
      setLoadError(null);
    } catch (e) {
      setLoadError(errorMessage(e));
    }
  }, []);

  useEffect(() => {
    void load();
    void RewriteService.scriptExample()
      .then(setScriptExample)
      .catch(() => {});
    const timer = window.setInterval(() => {
      RewriteService.status()
        .then(setStatus)
        .catch(() => {});
    }, 3000);
    return () => window.clearInterval(timer);
  }, [load]);

  const hits = useMemo(
    () => (rules ?? []).reduce((sum, rule) => sum + (status?.stats?.[rule.id]?.hits ?? 0), 0),
    [rules, status],
  );
  const pill = status ? statusPill(status) : null;
  const hasRules = (rules?.length ?? 0) > 0;

  const toggleRule = async (rule: RewriteRule) => {
    setBusy(rule.id);
    setNotice(null);
    try {
      const updated = await RewriteService.toggle(rule.id, !rule.enabled);
      setRules((list) => list?.map((r) => (r.id === updated.id ? updated : r)) ?? null);
      setStatus(await RewriteService.status());
    } catch (e) {
      setLoadError(errorMessage(e));
      await load();
    } finally {
      setBusy(null);
    }
  };

  const removeRule = async (rule: RewriteRule) => {
    if (
      !(await confirm({
        title: t("删除改写规则"),
        message: t("删除「{name}」后，它匹配的流量将不再被改写。继续吗？", { name: rule.name }),
        confirmLabel: t("删除"),
        danger: true,
      }))
    )
      return;
    setBusy(rule.id);
    setNotice(null);
    try {
      await RewriteService.delete(rule.id);
      setNotice(t("已删除改写规则「{name}」", { name: rule.name }));
      await load();
    } catch (e) {
      setLoadError(errorMessage(e));
      await load();
    } finally {
      setBusy(null);
    }
  };

  const moveRule = async (index: number, delta: number) => {
    if (!rules) return;
    const target = index + delta;
    if (target < 0 || target >= rules.length) return;
    const ids = rules.map((r) => r.id);
    [ids[index], ids[target]] = [ids[target]!, ids[index]!];
    setBusy("reorder");
    try {
      await RewriteService.reorder(ids);
      await load();
    } catch (e) {
      setLoadError(errorMessage(e));
      await load();
    } finally {
      setBusy(null);
    }
  };

  const toggleMaster = async () => {
    if (!status) return;
    setBusy("master");
    setNotice(null);
    try {
      await RewriteService.setMaster(!status.master);
      setStatus(await RewriteService.status());
    } catch (e) {
      setLoadError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const startDecrypt = async () => {
    setBusy("start");
    setNotice(null);
    try {
      await CaptureService.start();
      setNotice(t("已启动 mitmweb，解密与改写会在一秒内生效。"));
      setStatus(await RewriteService.status());
    } catch (e) {
      setLoadError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const installCA = async () => {
    setBusy("ca");
    setNotice(null);
    try {
      await CaptureService.installCA();
      setNotice(t("mitmproxy CA 证书已加入受信任根证书。"));
      setStatus(await RewriteService.status());
    } catch (e) {
      setLoadError(errorMessage(e));
    } finally {
      setBusy(null);
    }
  };

  const runPreview = async () => {
    setTesting(true);
    setTestError(null);
    setPreview(null);
    try {
      setPreview(await RewriteService.preview(testURL));
    } catch (e) {
      setTestError(errorMessage(e));
    } finally {
      setTesting(false);
    }
  };

  const createFromURL = () => {
    const parsed = parseTargetURL(quickURL);
    if (!parsed) {
      setQuickError(t("网址格式无效，请粘贴完整的 http(s) 地址。"));
      return;
    }
    const rule = emptyRule();
    rule.name = parsed.name;
    rule.match.hosts = { type: "exact", values: [parsed.host] };
    rule.match.pathRegex = parsed.pathRegex;
    const action = newAction("replaceBody");
    if (action.type === "replaceBody") {
      action.regex = false;
      action.all = true;
    }
    rule.actions = [action];
    setQuickError(null);
    setEditor({ rule, isNew: true });
  };

  const openNew = (rule?: RewriteRule) => {
    setEditor({ rule: cloneRule(rule ?? emptyRule()), isNew: true });
  };

  const openEdit = (rule: RewriteRule) => {
    setEditor({ rule: cloneRule(rule), isNew: false });
  };

  const warningAction = (() => {
    if (!status || !status.master || status.enabled === 0) return null;
    if (!status.mitmwebFound) return null;
    if (!status.mitmwebListening) {
      return (
        <button type="button" disabled={busy === "start"} onClick={() => void startDecrypt()} className={cn(smallBtnCls, smBtn)}>
          {busy === "start" ? <Spinner className="size-3" /> : <Icon name="power" className="size-3" />}
          {t("启动解密")}
        </button>
      );
    }
    if (!status.ca.trusted && status.ca.supported) {
      return (
        <button type="button" disabled={busy === "ca"} onClick={() => void installCA()} className={cn(smallBtnCls, smBtn)}>
          {busy === "ca" ? <Spinner className="size-3" /> : <Icon name="shield" className="size-3" />}
          {t("安装证书")}
        </button>
      );
    }
    return null;
  })();

  return (
    <div className="mx-auto w-full max-w-5xl min-w-0 px-4 py-6 sm:px-8 sm:py-8">
      <PageHeader
        icon={<Icon name="zap" className="size-4" />}
        title={t("响应改写")}
        subtitle={t("按域名匹配请求，再修改响应头、响应体或直接返回固定内容。规则只作用于你填写的域名，并自动加入解密范围。")}
        actions={
          <>
            <button type="button" onClick={() => openNew()} className={primaryBtnCls}>
              <Icon name="plus" className="size-3.5" />
              {t("新建改写")}
            </button>
          </>
        }
      />

      <div className="card-surface mb-4 rounded-[var(--radius-card)] border border-line bg-panel p-3 shadow-card">
        <div className="flex flex-wrap items-center gap-2">
          <span className="grid size-7 shrink-0 place-items-center rounded-lg border border-accent/25 bg-accent/10 text-accent">
            <Icon name="link" className="size-3.5" />
          </span>
          <input
            value={quickURL}
            onChange={(e) => setQuickURL(e.target.value)}
            onPaste={(e) => {
              const text = e.clipboardData.getData("text").trim();
              if (!text) return;
              e.preventDefault();
              setQuickURL(text);
              setQuickError(null);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") {
                e.preventDefault();
                createFromURL();
              }
            }}
            placeholder={t("粘贴完整网址，快速创建改写规则")}
            aria-label={t("从网址快速创建")}
            autoComplete="off"
            spellCheck={false}
            className={cn(inputCls, "h-8 min-w-48 flex-1 font-mono text-[12px]")}
          />
          <button type="button" onClick={createFromURL} className={primaryBtnCls}>
            <Icon name="zap" className="size-3.5" />
            {t("快速创建")}
          </button>
        </div>
        {quickError ? (
          <p className="mt-1.5 px-1 text-[11px] text-danger">{quickError}</p>
        ) : (
          <p className="mt-1.5 px-1 text-[11px] text-faint">
            {t("自动拆成域名与路径，并预填一条「替换响应体」动作。")}
          </p>
        )}
      </div>

      {loadError && (
        <div className="mb-4">
          <Alert tone="danger" onDismiss={() => setLoadError(null)} dismissLabel={t("关闭")}>
            {loadError}
          </Alert>
        </div>
      )}
      {notice && !loadError && (
        <div className="mb-4">
          <Alert tone="ok" onDismiss={() => setNotice(null)} dismissLabel={t("关闭")}>
            {notice}
          </Alert>
        </div>
      )}

      {status && (
        <section className="card-surface overflow-hidden rounded-[var(--radius-card)] border border-line bg-panel shadow-card">
          <div className="flex flex-wrap items-center gap-3 px-5 py-4">
            <span className="relative flex size-2.5 shrink-0">
              {pill?.tone === "ok" && (
                <span className="animate-ping-ring absolute inline-flex size-full rounded-full bg-ok" />
              )}
              <span
                className={cn(
                  "relative inline-flex size-2.5 rounded-full",
                  pill?.tone === "ok"
                    ? "bg-ok"
                    : pill?.tone === "warn"
                      ? "bg-warn"
                      : pill?.tone === "danger"
                        ? "bg-danger"
                        : "bg-faint",
                )}
              />
            </span>
            <div className="min-w-0">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-[13px] font-semibold text-fg">{pill?.label}</span>
                {status.mitmproxyVersion && (
                  <span className="font-mono text-[11px] text-faint">mitmproxy {status.mitmproxyVersion}</span>
                )}
                {status.addonLoaded && (
                  <Badge tone="ok">
                    {t("规则已加载")} · {status.addonVersion}
                  </Badge>
                )}
                {!status.addonLoaded && status.mitmwebListening && (
                  <Badge tone="warn">{t("等待规则加载")}</Badge>
                )}
              </div>
              <p className="mt-0.5 text-[11px] leading-relaxed text-faint">
                {status.proxyRunning
                  ? t("代理运行中，命中域名的 TCP 流量会先解密再按规则处理。")
                  : t("代理未运行；开启代理后规则随即生效。")}
              </p>
            </div>
            <div className="ml-auto flex shrink-0 items-center gap-2">
              <span className="text-[11px] text-muted">{t("总开关")}</span>
              <Toggle
                checked={status.master}
                disabled={busy === "master"}
                onChange={() => void toggleMaster()}
                label={t("启用响应改写")}
              />
            </div>
          </div>

          <div className="grid grid-cols-2 divide-x divide-line border-y border-line bg-panel-2/10 sm:grid-cols-4">
            <Metric label={t("启用规则")} value={`${status.enabled}/${status.rules}`} hint={t("按顺序执行")} />
            <Metric label={t("Python 脚本")} value={status.scripts} hint={t("match / pre / post")} />
            <Metric label={t("解密域名")} value={status.domains.length} hint={t("自动并入抓包范围")} />
            <Metric
              label={t("累计命中")}
              value={hits}
              hint={status.mitmwebRunning ? t("来自当前 mitmweb") : t("进程未运行时保留上次计数")}
            />
          </div>

          <div className="space-y-3 px-5 py-4">
            {status.domains.length > 0 && (
              <div className="flex flex-wrap items-center gap-1.5">
                <span className="mr-0.5 flex items-center gap-1 text-[11px] text-faint">
                  <Icon name="globe" className="size-3" />
                  {t("解密范围")}
                </span>
                {status.domains.slice(0, 10).map((domain) => (
                  <span
                    key={domain}
                    title={t("该域名下的所有路径都会被解密；路径条件只决定是否改写")}
                    className="rounded-md border border-accent/20 bg-accent/8 px-1.5 py-0.5 font-mono text-[11px] text-accent"
                  >
                    {domain}
                  </span>
                ))}
                {status.domains.length > 10 && (
                  <span className="text-[11px] text-faint">+{status.domains.length - 10}</span>
                )}
              </div>
            )}

            {status.warning && (
              <div className="flex flex-wrap items-center gap-2 rounded-lg border border-warn/25 bg-warn/8 px-3 py-2 text-[12px] leading-relaxed text-warn">
                <Icon name="alert" className="size-3.5 shrink-0" />
                <span className="min-w-0 flex-1">{status.warning}</span>
                {warningAction}
              </div>
            )}
            {status.addonError && (
              <div className="flex items-start gap-2 rounded-lg border border-danger/25 bg-danger/8 px-3 py-2 text-[12px] leading-relaxed text-danger">
                <Icon name="alert" className="mt-0.5 size-3.5 shrink-0" />
                <span className="min-w-0 flex-1">
                  {t("规则加载失败：{error}", { error: status.addonError })}
                </span>
              </div>
            )}

            <div className="rounded-xl border border-line bg-panel-2/30 p-2.5">
              <div className="flex flex-wrap items-center gap-2">
                <input
                  value={testURL}
                  onChange={(e) => setTestURL(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === "Enter") void runPreview();
                  }}
                  placeholder={t("输入一个网址，查看会命中哪些改写规则")}
                  aria-label={t("测试网址")}
                  className={cn(inputCls, "h-8 min-w-48 flex-1 font-mono text-[12px]")}
                />
                <button type="button" onClick={() => void runPreview()} disabled={testing} className={smallBtnCls}>
                  {testing ? <Spinner className="size-3.5" /> : <Icon name="search" className="size-3.5" />}
                  {t("测试")}
                </button>
              </div>
              {testError && <p className="mt-2 text-[12px] text-danger">{testError}</p>}
              {preview && (
                <div className="mt-2.5 space-y-1.5">
                  {preview.hits.length === 0 ? (
                    <p className="px-1 text-[12px] text-muted">
                      {t("没有启用的规则匹配 {host}。", { host: preview.host })}
                    </p>
                  ) : (
                    <>
                      <p className="px-1 text-[11px] text-faint">
                        {preview.host}
                        <span className="mx-1.5">·</span>
                        {t("{n} 条规则可能命中", { n: preview.hits.length })}
                      </p>
                      {preview.hits.map((hit) => (
                        <div
                          key={hit.ruleId}
                          className="flex flex-wrap items-center gap-2 rounded-lg border border-line bg-panel px-2.5 py-1.5"
                        >
                          <Icon name="zap" className="size-3 shrink-0 text-accent" />
                          <span className="text-[12px] font-medium text-fg">{hit.name}</span>
                          {hit.methods?.length ? (
                            <span className="font-mono text-[10.5px] text-faint">{hit.methods.join("/")}</span>
                          ) : null}
                          {hit.scripts > 0 && <Badge tone="cyan">{t("脚本")}</Badge>}
                          {hit.needsResponse && <Badge tone="warn">{t("需响应判断")}</Badge>}
                        </div>
                      ))}
                    </>
                  )}
                </div>
              )}
            </div>
          </div>
        </section>
      )}

      <div className="mt-5">
        <div className="mb-2 flex flex-wrap items-end justify-between gap-2 px-1">
          <div>
            <h2 className="text-[14px] font-semibold tracking-tight text-fg">{t("规则")}</h2>
            <p className="mt-0.5 text-[11px] text-faint">
              {t("从上到下依次求值；所有命中规则的动作会叠加，固定返回、重定向和阻断会终止后续处理。")}
            </p>
          </div>
          {rules && rules.length > 0 && (
            <span className="text-[11px] text-faint">{t("{n} 条规则", { n: rules.length })}</span>
          )}
        </div>

        {rules === null ? (
          <div className="flex items-center justify-center gap-2 py-12 text-[13px] text-muted">
            <Spinner />
            {t("加载中…")}
          </div>
        ) : rules.length === 0 ? (
          <EmptyState onTemplate={(rule) => openNew(rule)} onBlank={() => openNew()} />
        ) : (
          <Card bodyClassName="p-0" className="overflow-hidden">
            <div className="divide-y divide-line">
              {rules.map((rule, index) => {
                const stat = ruleStat(status, rule.id);
                return (
                  <div
                    key={rule.id}
                    className={cn(
                      "group relative flex gap-3 px-4 py-4 transition-colors hover:bg-panel-2/25 sm:px-5",
                      !rule.enabled && "opacity-60",
                    )}
                  >
                    <div className="relative flex w-6 shrink-0 flex-col items-center">
                      <span className="grid size-6 place-items-center rounded-full border border-line bg-panel font-mono text-[11px] text-muted">
                        {index + 1}
                      </span>
                      {index < rules.length - 1 && (
                        <span className="mt-1 w-px flex-1 bg-line" aria-hidden="true" />
                      )}
                    </div>

                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="text-[13px] font-semibold text-fg">{rule.name}</span>
                        {rule.dryRun && <Badge tone="warn">{t("试运行")}</Badge>}
                        {rule.actions.some((a) => a.type === "script") && (
                          <Badge tone="cyan">{t("脚本")}</Badge>
                        )}
                        {!rule.enabled && <Badge tone="neutral">{t("已停用")}</Badge>}
                        <span className="ml-auto flex items-center gap-2 text-[11px] text-faint tabular-nums">
                          {stat && stat.hits > 0 && <span>{t("命中 {n}", { n: stat.hits })}</span>}
                          {stat && stat.errors > 0 && (
                            <span className="text-danger">{t("错误 {n}", { n: stat.errors })}</span>
                          )}
                        </span>
                      </div>

                      <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
                        <span className="rounded-md border border-accent/20 bg-accent/8 px-1.5 py-0.5 font-mono text-[10.5px] text-accent">
                          {(rule.match.hosts.values ?? []).join(" · ") || t("未填写域名")}
                        </span>
                        {rule.match.methods?.length ? (
                          <span className="rounded-md border border-line bg-panel-2/60 px-1.5 py-0.5 font-mono text-[10.5px] text-muted">
                            {rule.match.methods.join(" ")}
                          </span>
                        ) : null}
                        {rule.match.pathRegex && (
                          <span
                            title={rule.match.pathRegex}
                            className="max-w-[240px] truncate rounded-md border border-line bg-panel-2/60 px-1.5 py-0.5 font-mono text-[10.5px] text-muted"
                          >
                            {rule.match.pathRegex}
                          </span>
                        )}
                        {rule.match.statuses?.length ? (
                          <span className="rounded-md border border-line bg-panel-2/60 px-1.5 py-0.5 font-mono text-[10.5px] text-muted">
                            {rule.match.statuses.join(" ")}
                          </span>
                        ) : null}
                      </div>

                      <div className="mt-2 flex flex-wrap items-center gap-1.5">
                        <Icon name="route" className="size-3 shrink-0 text-faint" />
                        <span className="text-[10.5px] text-faint">{t("改写")}</span>
                        {rule.actions.map((action, i) => (
                          <span
                            key={`${action.type}-${i}`}
                            className={cn(
                              "inline-flex items-center gap-1 rounded-md border px-1.5 py-0.5 text-[10.5px]",
                              actionTone(action) === "danger"
                                ? "border-danger/25 bg-danger/8 text-danger"
                                : actionTone(action) === "warn"
                                  ? "border-warn/25 bg-warn/8 text-warn"
                                  : actionTone(action) === "cyan"
                                    ? "border-cyan/25 bg-cyan/8 text-cyan"
                                    : actionTone(action) === "accent"
                                      ? "border-accent/25 bg-accent/8 text-accent"
                                      : "border-line bg-panel-2/60 text-muted",
                            )}
                          >
                            <Icon name={actionIcon(action) as IconName} className="size-2.5" />
                            {actionLabel(action)}
                          </span>
                        ))}
                      </div>
                    </div>

                    <div className="flex shrink-0 items-start gap-0.5">
                      <div className="mr-1 flex flex-col">
                        <IconButton
                          icon="arrowUp"
                          size="sm"
                          label={t("上移规则")}
                          disabled={index === 0 || busy === "reorder"}
                          onClick={() => void moveRule(index, -1)}
                        />
                        <IconButton
                          icon="arrowDown"
                          size="sm"
                          label={t("下移规则")}
                          disabled={index === rules.length - 1 || busy === "reorder"}
                          onClick={() => void moveRule(index, 1)}
                        />
                      </div>
                      <Toggle
                        size="sm"
                        checked={rule.enabled}
                        disabled={busy === rule.id}
                        onChange={() => void toggleRule(rule)}
                        label={t("启用规则 {name}", { name: rule.name })}
                      />
                      <IconButton icon="edit" label={t("编辑规则")} onClick={() => openEdit(rule)} />
                      <IconButton
                        icon="trash"
                        tone="danger"
                        label={t("删除规则")}
                        disabled={busy === rule.id}
                        onClick={() => void removeRule(rule)}
                      />
                    </div>
                  </div>
                );
              })}
            </div>
          </Card>
        )}
      </div>

      {rules && rules.length > 0 && (
        <p className="mt-3 px-1 text-[11px] leading-relaxed text-faint">
          {t("提示：改写依赖 mitmproxy 解密 HTTPS，需要信任 mitmproxy CA；证书固定（pinning）的应用无法改写。")}
        </p>
      )}

      {editor && (
        <RewriteEditor
          rule={editor.rule}
          isNew={editor.isNew}
          scriptExample={scriptExample}
          onClose={() => setEditor(null)}
          onSaved={(saved) => {
            setEditor(null);
            setNotice(
              editor.isNew
                ? t("已创建改写规则「{name}」", { name: saved.name })
                : t("已保存改写规则「{name}」", { name: saved.name }),
            );
            void load();
          }}
        />
      )}
    </div>
  );
}
