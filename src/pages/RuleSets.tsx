import { Fragment, useCallback, useEffect, useMemo, useState } from "react";
import { RuleSetService, SettingsService, type RuleSet, type RuleSetSource } from "../mygo";
import { Card, PageHeader } from "../components/Card";
import { ContextMenu, type MenuAction } from "../components/ContextMenu";
import { Modal } from "../components/Modal";
import { Toggle } from "../components/Toggle";
import { Icon } from "../components/Icon";
import { useConfirm } from "../components/Confirm";
import {
  Alert,
  Badge,
  Field,
  Spinner,
  cn,
  dangerBtnCls,
  inputCls,
  primaryBtnCls,
  smBtn,
  smallBtnCls,
} from "../components/ui";
import { errorMessage } from "../lib/format";
import { loadRuleSetNames } from "../lib/ruleSetNames";
import { t, useT } from "../lib/i18n";

type SourceType = "manual" | "remote" | "local";

interface RuleSetForm {
  id: string;
  name: string;
  kind: "domain" | "ipcidr";
  description: string;
  sourceType: SourceType;
  url: string;
  sourcePath: string;
  sourceFormat: string;
  sourceNote: string;
  entries: string;
  builtin: boolean;
}

const EMPTY_FORM: RuleSetForm = {
  id: "",
  name: "",
  kind: "domain",
  description: "",
  sourceType: "manual",
  url: "",
  sourcePath: "",
  sourceFormat: "auto",
  sourceNote: "",
  entries: "",
  builtin: false,
};

const FORMAT_OPTIONS: [string, string][] = [
  ["auto", "自动识别"],
  ["mihomo", "Mihomo rule-provider YAML（payload）"],
  ["clash", "Clash 规则（DOMAIN-SUFFIX,example.com）"],
  ["gfwlist", "gfwlist.txt（Base64）"],
  ["autoproxy", "AutoProxy 规则（||example.com）"],
  ["switchy", "SwitchyOmega / Zero Omega 规则"],
  ["plain", "纯域名 / IP 列表"],
];

function sourceOf(rs: RuleSet): RuleSetSource {
  if (rs.source?.type) return rs.source;
  if (rs.builtin) return { type: "builtin" };
  if (rs.url) return { type: "remote", url: rs.url, format: "auto" };
  return { type: "manual", format: "auto" };
}

function sourceLabel(type: string) {
  switch (type) {
    case "builtin":
      return "内置";
    case "remote":
      return "远程";
    case "local":
      return "本地";
    default:
      return "手动";
  }
}

function formatLabel(format?: string, detected?: string) {
  const label = (f: string) => FORMAT_OPTIONS.find(([v]) => v === f)?.[1] ?? f;
  if (!format || format === "auto") {
    return detected ? `自动识别为 ${label(detected)}` : "";
  }
  return label(format);
}

function formatTime(unixSeconds?: number) {
  if (!unixSeconds) return "";
  return new Date(unixSeconds * 1000).toLocaleString();
}

export function RuleSets() {
  useT();
  const confirm = useConfirm();
  const [list, setList] = useState<RuleSet[] | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [refreshingAll, setRefreshingAll] = useState(false);
  const [form, setForm] = useState<RuleSetForm | null>(null);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);
  const [preview, setPreview] = useState<RuleSet | null>(null);
  const [previewLoading, setPreviewLoading] = useState(false);
  const [autoRefreshMinutes, setAutoRefreshMinutes] = useState("0");
  const [useProxy, setUseProxy] = useState(false);
  const [savingRefresh, setSavingRefresh] = useState(false);
  const [menu, setMenu] = useState<{ x: number; y: number; rs: RuleSet } | null>(null);

  const load = useCallback(async () => {
    try {
      const [sets, all] = await Promise.all([RuleSetService.list(), SettingsService.all().catch(() => ({}) as Record<string, string>)]);
      setList(sets);
      void loadRuleSetNames(true);
      setAutoRefreshMinutes(all.ruleSetRefreshMinutes || "0");
      setUseProxy(all.ruleSetUseProxy === "1");
    } catch (e) {
      setError(errorMessage(e));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const builtinCount = useMemo(() => (list ?? []).filter((r) => r.builtin).length, [list]);
  const remoteCount = useMemo(() => (list ?? []).filter((r) => sourceOf(r).type === "remote").length, [list]);
  const localCount = useMemo(() => (list ?? []).filter((r) => sourceOf(r).type === "local").length, [list]);
  // Built-in rule sets first, custom rule sets after, keeping relative order.
  const ordered = useMemo(
    () => [...(list ?? [])].sort((a, b) => Number(b.builtin) - Number(a.builtin)),
    [list],
  );
  const customCount = useMemo(() => (list ?? []).filter((r) => !r.builtin).length, [list]);

  const toggleEnabled = async (rs: RuleSet) => {
    setError(null);
    setNotice(null);
    try {
      await RuleSetService.toggled(rs.id, !rs.enabled);
      setNotice(rs.enabled ? t("已停用规则集「{name}」", { name: rs.name }) : t("已启用规则集「{name}」", { name: rs.name }));
      await load();
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const refreshOne = async (rs: RuleSet) => {
    setBusyId(rs.id);
    setError(null);
    setNotice(null);
    try {
      const updated = await RuleSetService.refresh(rs.id);
      setNotice(t("规则集「{name}」已更新：{n} 条", { name: updated.name, n: updated.entryCount ?? 0 }));
      await load();
    } catch (e) {
      setError(errorMessage(e));
      await load();
    } finally {
      setBusyId(null);
    }
  };

  const refreshAll = async () => {
    setRefreshingAll(true);
    setError(null);
    setNotice(null);
    try {
      const updated = await RuleSetService.refreshRemote([]);
      setNotice(t("已刷新 {n} 个远程规则集", { n: updated.length }));
      await load();
    } catch (e) {
      setError(errorMessage(e));
      await load();
    } finally {
      setRefreshingAll(false);
    }
  };

  const remove = async (rs: RuleSet) => {
    if (
      !(await confirm({
        title: t("删除规则集"),
        message: t("删除规则集「{name}」后，引用它的规则会在保存或启动时报错。确定删除吗？", { name: rs.name }),
        confirmLabel: t("删除"),
        danger: true,
      }))
    )
      return;
    setError(null);
    setNotice(null);
    try {
      await RuleSetService.delete(rs.id);
      setNotice(t("已删除规则集「{name}」", { name: rs.name }));
      await load();
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const openNew = () => {
    setForm({ ...EMPTY_FORM });
    setFormError(null);
  };

  const openPreview = async (rs: RuleSet) => {
    setPreview(rs);
    setPreviewLoading(true);
    try {
      setPreview(await RuleSetService.get(rs.id));
    } catch (e) {
      setError(errorMessage(e));
      setPreview(null);
    } finally {
      setPreviewLoading(false);
    }
  };

  const openEdit = async (rs: RuleSet) => {
    try {
      const full = await RuleSetService.get(rs.id);
      const src = sourceOf(full);
      setForm({
        id: full.id,
        name: full.name,
        kind: full.kind === "ipcidr" ? "ipcidr" : "domain",
        description: full.description ?? "",
        sourceType: src.type === "remote" ? "remote" : src.type === "local" ? "local" : "manual",
        url: src.url ?? full.url ?? "",
        sourcePath: src.path ?? "",
        sourceFormat: src.format || "auto",
        sourceNote: src.note ?? "",
        entries: (full.entries ?? []).join("\n"),
        builtin: full.builtin,
      });
      setFormError(null);
    } catch (e) {
      setError(errorMessage(e));
    }
  };

  const saveForm = async () => {
    if (!form) return;
    if (!form.name.trim()) {
      setFormError(t("请填写规则集名称。"));
      return;
    }
    setSaving(true);
    setFormError(null);
    try {
      const entries = form.entries
        .split(/\r?\n/)
        .map((l) => l.trim())
        .filter(Boolean);
      const source: RuleSetSource = {
        type: form.sourceType,
        url: form.sourceType === "remote" ? form.url.trim() : "",
        path: form.sourceType === "local" ? form.sourcePath.trim() : "",
        format: form.sourceType === "manual" ? "auto" : form.sourceFormat || "auto",
        note: form.sourceNote.trim(),
      };
      const saved = await RuleSetService.save({
        id: form.id,
        name: form.name.trim(),
        kind: form.kind,
        description: form.description.trim(),
        builtin: false,
        url: source.type === "remote" ? source.url : "",
        source,
        entries,
        enabled: true,
      });
      setNotice(t("规则集「{name}」已保存：{n} 条", { name: saved.name, n: saved.entryCount ?? 0 }));
      setForm(null);
      await load();
    } catch (e) {
      setFormError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  const saveRefresh = async () => {
    const minutes = Number(autoRefreshMinutes);
    if (!Number.isInteger(minutes) || minutes < 0) {
      setError(t("刷新间隔需为不小于 0 的整数。"));
      return;
    }
    setSavingRefresh(true);
    setError(null);
    setNotice(null);
    try {
      await Promise.all([
        SettingsService.set("ruleSetRefreshMinutes", String(minutes)),
        SettingsService.set("ruleSetUseProxy", useProxy ? "1" : "0"),
      ]);
      setNotice(
        [
          minutes > 0 ? t("已开启远程规则集自动刷新（每 {n} 分钟检查一次）", { n: minutes }) : t("已关闭自动刷新"),
          useProxy ? t("规则集更新已设置为经本地代理") : t("规则集更新使用默认网络"),
        ].join("，"),
      );
    } catch (e) {
      setError(errorMessage(e));
    } finally {
      setSavingRefresh(false);
    }
  };

  const menuActions = (rs: RuleSet): MenuAction[] => {
    const items: MenuAction[] = [
      {
        id: "view",
        label: t("查看"),
        icon: <Icon name="database" className="size-3.5 text-muted" />,
        onSelect: () => void openPreview(rs),
      },
    ];
    const srcType = sourceOf(rs).type;
    if (srcType === "remote" || srcType === "local") {
      items.push({
        id: "refresh",
        label: t("刷新"),
        icon: <Icon name="refresh" className="size-3.5 text-muted" />,
        disabled: busyId === rs.id,
        onSelect: () => void refreshOne(rs),
      });
    }
    items.push({
      id: "toggle",
      label: rs.enabled ? t("停用") : t("启用"),
      icon: <Icon name={rs.enabled ? "x" : "check"} className="size-3.5 text-muted" />,
      dividerBefore: true,
      onSelect: () => void toggleEnabled(rs),
    });
    if (!rs.builtin) {
      items.push(
        {
          id: "edit",
          label: t("编辑"),
          icon: <Icon name="edit" className="size-3.5 text-muted" />,
          onSelect: () => void openEdit(rs),
        },
        {
          id: "delete",
          label: t("删除"),
          icon: <Icon name="trash" className="size-3.5" />,
          danger: true,
          dividerBefore: true,
          onSelect: () => void remove(rs),
        },
      );
    }
    return items;
  };

  return (
    <div className="mx-auto w-full max-w-5xl min-w-0 px-4 py-5 sm:px-8 sm:py-6">
      <PageHeader
        icon={<Icon name="layers" className="size-4" />}
        title={t("规则集")}
        subtitle={t("整理域名 / IP 规则集供路由策略引用，每条都标明来源，支持 Mihomo、Clash、gfwlist、AutoProxy、SwitchyOmega 等格式自动识别。")}
        actions={
          <>
            <button type="button" disabled={refreshingAll} onClick={() => void refreshAll()} className={smallBtnCls}>
              {refreshingAll ? <Spinner className="size-3.5" /> : <Icon name="refresh" className="size-3.5" />}
              {t("刷新全部远程规则集")}
            </button>
            <button type="button" onClick={openNew} className={primaryBtnCls}>
              <Icon name="plus" className="size-3.5" />
              {t("新建规则集")}
            </button>
          </>
        }
      />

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

      <section className="mb-4 flex flex-wrap items-center gap-x-4 gap-y-2 rounded-[var(--radius-card)] border border-line bg-panel px-4 py-2.5 shadow-card">
        <div className="flex items-center gap-2 text-[12px] font-medium text-fg">
          <Icon name="clock" className="size-3.5 text-muted" />
          {t("远程规则集自动刷新")}
        </div>
        <div className="flex items-center gap-1.5 text-[12px] text-muted">
          <div className="w-16 shrink-0">
            <input
              value={autoRefreshMinutes}
              inputMode="numeric"
              onChange={(e) => setAutoRefreshMinutes(e.target.value)}
              aria-label={t("自动刷新间隔（分钟）")}
              className={cn(inputCls, "font-mono tabular-nums")}
            />
          </div>
          <span>{t("分钟（0 关闭）")}</span>
        </div>
        <div className="flex items-center gap-1.5 text-[12px] text-muted" title={t("开启后规则集下载经 skate 本地混合端口进入内核（需先开启代理）；关闭时直接使用系统网络。")}>
          <Toggle checked={useProxy} onChange={() => setUseProxy((v) => !v)} label={t("经本地代理更新规则集")} />
          <span>{t("经本地代理更新")}</span>
        </div>
        <button type="button" disabled={savingRefresh} onClick={() => void saveRefresh()} className={smallBtnCls}>
          {savingRefresh ? <Spinner className="size-3.5" /> : <Icon name="check" className="size-3.5" />}
          {t("保存")}
        </button>
        <span className="ml-auto text-[12px] text-faint">
          {t("{builtin} 个内置 · {remote} 个远程 · {local} 个本地", {
            builtin: builtinCount,
            remote: remoteCount,
            local: localCount,
          })}
        </span>
      </section>

      <div className="mt-3 space-y-2">
        {list === null ? (
          <div className="flex items-center justify-center gap-2 py-12 text-[13px] text-muted">
            <Spinner />
            {t("加载中…")}
          </div>
        ) : list.length === 0 ? (
          <Card>
            <p className="py-6 text-center text-[13px] text-muted">{t("还没有规则集。点击右上角「新建规则集」开始。")}</p>
          </Card>
        ) : (
          ordered.map((rs, idx) => (
            <Fragment key={rs.id}>
              {!rs.builtin && (idx === 0 || ordered[idx - 1]?.builtin) && (
                <div className="flex items-center gap-2 pt-2 text-[12px] font-medium text-muted">
                  {t("自定义规则集")}
                  <span className="font-mono text-[11px] font-normal text-faint tabular-nums">{customCount}</span>
                </div>
              )}
            <Card bodyClassName="px-4 py-3.5" className="transition-colors hover:border-line-strong">
              <div
                className="flex flex-wrap items-start gap-3"
                onContextMenu={(e) => {
                  e.preventDefault();
                  e.stopPropagation();
                  setMenu({ x: e.clientX, y: e.clientY, rs });
                }}
              >
                <div className="min-w-0 flex-1 basis-64">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-[13px] font-semibold text-fg">{rs.name}</span>
                    <Badge tone={rs.kind === "ipcidr" ? "warn" : "cyan"}>
                      {rs.kind === "ipcidr" ? t("IP 段") : t("域名")}
                    </Badge>
                    {rs.builtin ? (
                      <Badge tone="neutral">{t("内置")}</Badge>
                    ) : (
                      <Badge
                        tone={
                          sourceOf(rs).type === "remote"
                            ? "accent"
                            : sourceOf(rs).type === "local"
                              ? "warn"
                              : "neutral"
                        }
                      >
                        {t(sourceLabel(sourceOf(rs).type))}
                      </Badge>
                    )}
                    {!rs.enabled && <Badge tone="neutral">{t("已停用")}</Badge>}
                    <span className="font-mono text-[11px] text-faint">
                      {t("{n} 条", { n: rs.entryCount ?? 0 })}
                    </span>
                  </div>
                  {rs.description && (
                    <p className="mt-1 text-[12px] leading-relaxed text-muted">{rs.description}</p>
                  )}
                  <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-1 text-[11px] text-faint">
                    <span className="font-mono">{rs.id}</span>
                    {sourceOf(rs).type === "remote" && sourceOf(rs).url && (
                      <span className="min-w-0 max-w-full truncate font-mono" title={sourceOf(rs).url}>
                        {t("来源：")}
                        {sourceOf(rs).url}
                      </span>
                    )}
                    {sourceOf(rs).type === "local" && sourceOf(rs).path && (
                      <span className="min-w-0 max-w-full truncate font-mono" title={sourceOf(rs).path}>
                        {t("来源：")}
                        {sourceOf(rs).path}
                      </span>
                    )}
                    {sourceOf(rs).type === "builtin" && (
                      <span>{sourceOf(rs).note || t("应用内置预设")}</span>
                    )}
                    {sourceOf(rs).type === "manual" && <span>{t("手动维护的条目")}</span>}
                    {formatLabel(sourceOf(rs).format, sourceOf(rs).detectedFormat) && (
                      <span>{formatLabel(sourceOf(rs).format, sourceOf(rs).detectedFormat)}</span>
                    )}
                    {rs.updatedAt ? <span>{t("更新于 {time}", { time: formatTime(rs.updatedAt) })}</span> : null}
                  </div>
                  {sourceOf(rs).note && sourceOf(rs).type !== "builtin" && (
                    <p className="mt-1 text-[11px] text-faint">{sourceOf(rs).note}</p>
                  )}
                  {rs.lastError && (
                    <p className="mt-1.5 text-[12px] text-danger">{t("最近刷新失败：{error}", { error: rs.lastError })}</p>
                  )}
                </div>
                <div className="flex items-center gap-1.5">
                  <div className="flex items-center gap-1.5 pr-1">
                    <span className="text-[11px] text-muted">{t("启用")}</span>
                    <Toggle
                      checked={rs.enabled}
                      onChange={() => void toggleEnabled(rs)}
                      label={t("启用规则集 {name}", { name: rs.name })}
                    />
                  </div>
                  <button type="button" onClick={() => void openPreview(rs)} className={cn(smallBtnCls, smBtn)}>
                    {t("查看")}
                  </button>
                  {(sourceOf(rs).type === "remote" || sourceOf(rs).type === "local") && (
                    <button
                      type="button"
                      disabled={busyId === rs.id}
                      onClick={() => void refreshOne(rs)}
                      className={cn(smallBtnCls, smBtn)}
                    >
                      {busyId === rs.id ? <Spinner className="size-3" /> : <Icon name="refresh" className="size-3" />}
                      {sourceOf(rs).type === "local" ? t("重新读取") : t("刷新")}
                    </button>
                  )}
                  {!rs.builtin && (
                    <>
                      <button type="button" onClick={() => void openEdit(rs)} className={cn(smallBtnCls, smBtn)}>
                        {t("编辑")}
                      </button>
                      <button type="button" onClick={() => void remove(rs)} className={cn(dangerBtnCls, smBtn)}>
                        {t("删除")}
                      </button>
                    </>
                  )}
                </div>
              </div>
            </Card>
            </Fragment>
          ))
        )}
      </div>

      {menu && (
        <ContextMenu
          x={menu.x}
          y={menu.y}
          actions={menuActions(menu.rs)}
          header={{
            title: menu.rs.name,
            subtitle: t("{n} 条", { n: menu.rs.entryCount ?? 0 }),
          }}
          onClose={() => setMenu(null)}
          ariaLabel={t("规则集操作")}
        />
      )}

      {form && (
        <Modal
          title={form.id ? t("编辑规则集") : t("新建规则集")}
          onClose={saving ? () => {} : () => setForm(null)}
          footer={
            <>
              <button type="button" onClick={() => setForm(null)} disabled={saving} className={smallBtnCls}>
                {t("取消")}
              </button>
              <button type="button" disabled={saving} onClick={() => void saveForm()} className={primaryBtnCls}>
                {saving ? <Spinner className="border-white/40 border-t-white" /> : <Icon name="check" className="size-3.5" />}
                {saving ? t("保存中…") : t("保存")}
              </button>
            </>
          }
        >
          <div className="space-y-4">
            <Field label={t("名称")}>
              <input
                value={form.name}
                onChange={(e) => setForm({ ...form, name: e.target.value })}
                placeholder={t("例如 公司内网域名")}
                className={inputCls}
              />
            </Field>
            <Field label={t("类型")} hint={t("域名类用于匹配域名（后缀、精确、关键词、正则）；IP 段类用于匹配目标 IP。")}>
              <div className="flex gap-1.5">
                {(
                  [
                    ["domain", t("域名")],
                    ["ipcidr", t("IP 段")],
                  ] as const
                ).map(([kind, label]) => (
                  <button
                    key={kind}
                    type="button"
                    aria-pressed={form.kind === kind}
                    onClick={() => setForm({ ...form, kind })}
                    className={cn(
                      "rounded-lg border px-3 py-1.5 text-[12px] font-medium transition-colors",
                      form.kind === kind
                        ? "border-accent/50 bg-accent/10 text-accent"
                        : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </Field>
            <Field label={t("说明（可选）")}>
              <input
                value={form.description}
                onChange={(e) => setForm({ ...form, description: e.target.value })}
                className={inputCls}
              />
            </Field>
            <Field label={t("来源")} hint={t("规则集从哪里来：手动填写、远程 URL 订阅，或服务器本机上的文件。")}>
              <div className="flex flex-wrap gap-1.5">
                {(
                  [
                    ["manual", t("手动填写")],
                    ["remote", t("远程 URL")],
                    ["local", t("本地文件")],
                  ] as const
                ).map(([type, label]) => (
                  <button
                    key={type}
                    type="button"
                    aria-pressed={form.sourceType === type}
                    onClick={() => setForm({ ...form, sourceType: type })}
                    className={cn(
                      "rounded-lg border px-3 py-1.5 text-[12px] font-medium transition-colors",
                      form.sourceType === type
                        ? "border-accent/50 bg-accent/10 text-accent"
                        : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                    )}
                  >
                    {label}
                  </button>
                ))}
              </div>
            </Field>
            {form.sourceType === "remote" && (
              <Field
                label={t("远程 URL")}
                hint={t("支持 Mihomo rule-provider YAML、Clash 规则、gfwlist.txt、AutoProxy、SwitchyOmega / Zero Omega 规则以及纯域名/IP 列表；格式选「自动识别」即可。")}
              >
                <input
                  value={form.url}
                  onChange={(e) => setForm({ ...form, url: e.target.value })}
                  placeholder="https://raw.githubusercontent.com/Loyalsoldier/clash-rules/release/reject.txt"
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
            )}
            {form.sourceType === "local" && (
              <Field
                label={t("本地文件路径")}
                hint={t("填写服务器运行环境可访问的绝对路径；点击「重新读取」时会重新解析该文件。")}
              >
                <input
                  value={form.sourcePath}
                  onChange={(e) => setForm({ ...form, sourcePath: e.target.value })}
                  placeholder="/path/to/rules.yaml"
                  className={cn(inputCls, "font-mono text-[12px]")}
                />
              </Field>
            )}
            {form.sourceType !== "manual" && (
              <Field label={t("规则格式")} hint={t("不确定时保持「自动识别」。")}>
                <select
                  value={form.sourceFormat}
                  onChange={(e) => setForm({ ...form, sourceFormat: e.target.value })}
                  className={inputCls}
                >
                  {FORMAT_OPTIONS.map(([value, label]) => (
                    <option key={value} value={value}>
                      {t(label)}
                    </option>
                  ))}
                </select>
              </Field>
            )}
            <Field label={t("来源备注（可选）")} hint={t("说明这条规则集的上游来源，方便以后辨认，例如 Loyalsoldier/clash-rules reject。")}>
              <input
                value={form.sourceNote}
                onChange={(e) => setForm({ ...form, sourceNote: e.target.value })}
                className={inputCls}
              />
            </Field>
            <Field
              label={
                form.kind === "ipcidr"
                  ? t("IP 段列表（每行一个 CIDR）")
                  : t("域名规则列表（每行一条）")
              }
              hint={
                form.kind === "ipcidr"
                  ? t("例如 10.0.0.0/8、192.168.1.0/24；单个 IP 会自动补全为 /32。选择远程 URL 或本地文件来源时可以留空，保存后刷新拉取。")
                  : t("example.com 匹配该域名；+.example.com 匹配该域名及子域名；keyword:abc 匹配关键词；re:^ad\\. 匹配正则。选择远程 URL 或本地文件来源时可以留空，保存后刷新拉取。")
              }
            >
              <textarea
                value={form.entries}
                onChange={(e) => setForm({ ...form, entries: e.target.value })}
                rows={8}
                placeholder={form.kind === "ipcidr" ? "10.0.0.0/8\n192.168.0.0/16" : "example.com\n+.example.org\nkeyword:telemetry"}
                className={cn(inputCls, "resize-y font-mono text-[12px]")}
              />
            </Field>
            {formError && (
              <p className="rounded-xl border border-danger/30 bg-danger/8 px-3 py-2 text-[12px] text-danger">{formError}</p>
            )}
          </div>
        </Modal>
      )}

      {preview && (
        <Modal
          title={t("规则集「{name}」", { name: preview.name })}
          onClose={() => setPreview(null)}
          footer={
            <button type="button" onClick={() => setPreview(null)} className={smallBtnCls}>
              {t("关闭")}
            </button>
          }
        >
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-2">
              <Badge tone={preview.kind === "ipcidr" ? "warn" : "cyan"}>
                {preview.kind === "ipcidr" ? t("IP 段") : t("域名")}
              </Badge>
              <span className="font-mono text-[11px] text-faint">{preview.id}</span>
              <span className="font-mono text-[11px] text-faint">{t("{n} 条", { n: preview.entryCount ?? 0 })}</span>
            </div>
            {preview.description && <p className="text-[12px] leading-relaxed text-muted">{preview.description}</p>}
            <div className="rounded-xl border border-line bg-panel-2/40 px-3 py-2 text-[12px] leading-relaxed text-muted">
              <div>
                <span className="text-faint">{t("来源：")}</span>
                {sourceOf(preview).type === "remote"
                  ? sourceOf(preview).url
                  : sourceOf(preview).type === "local"
                    ? sourceOf(preview).path
                    : sourceOf(preview).type === "builtin"
                      ? sourceOf(preview).note || t("应用内置预设")
                      : t("手动维护的条目")}
              </div>
              {formatLabel(sourceOf(preview).format, sourceOf(preview).detectedFormat) && (
                <div>
                  <span className="text-faint">{t("格式：")}</span>
                  {formatLabel(sourceOf(preview).format, sourceOf(preview).detectedFormat)}
                </div>
              )}
              {sourceOf(preview).note && sourceOf(preview).type !== "builtin" && (
                <div>
                  <span className="text-faint">{t("备注：")}</span>
                  {sourceOf(preview).note}
                </div>
              )}
            </div>
            <pre className="max-h-[55vh] overflow-auto rounded-xl border border-line bg-bg/60 p-3 font-mono text-[11px] leading-relaxed whitespace-pre-wrap break-all">
              {previewLoading ? t("加载中…") : (preview.entries ?? []).join("\n") || t("（空）")}
            </pre>
          </div>
        </Modal>
      )}
    </div>
  );
}
