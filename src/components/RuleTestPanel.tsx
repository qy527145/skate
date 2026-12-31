import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import {
  NodesService,
  ProbeService,
  RuleTestService,
  type Action,
  type Candidate,
  type Exit,
  type Match,
  type NodeTest,
  type Rule,
  type RuleTestResult,
  type Strategy,
  type TestProgress,
  type Validation,
} from "../mygo";
import { Channel } from "../lib/rpc";
import { primaryDelay } from "../lib/latency";
import { ActionEditor, MatchEditor } from "./RuleEditors";
import { Modal } from "./Modal";
import { Icon } from "./Icon";
import { Badge, Select, Spinner, cn, inputCls, primaryBtnCls, smallBtnCls, type Tone } from "./ui";
import { describeRule, localID, type GroupRef } from "../lib/strategy";
import { useRuleSetNames } from "../lib/ruleSetNames";
import { errorMessage } from "../lib/format";
import { localizeRuleText, t } from "../lib/i18n";

export type InsertPosition = "first" | "before" | "last";

export interface AddRulePayload {
  rule: Rule;
  position: InsertPosition;
  hitRuleIndex: number;
  copyBuiltin: boolean;
}

/** insertRuleAt returns a copy of s with rule inserted at the chosen position. */
export function insertRuleAt(s: Strategy, rule: Rule, position: InsertPosition, hitRuleIndex: number): Strategy {
  const rules = [...s.rules];
  const next: Rule = { ...rule, id: rule.id || localID("r") };
  if (position === "first") {
    rules.unshift(next);
  } else if (position === "last") {
    rules.push(next);
  } else {
    const at = hitRuleIndex >= 0 && hitRuleIndex <= rules.length ? hitRuleIndex : rules.length;
    rules.splice(at, 0, next);
  }
  return { ...s, rules };
}

const STATUS_META: Record<string, { label: string; tone: Tone }> = {
  match: { label: "命中", tone: "ok" },
  miss: { label: "未命中", tone: "neutral" },
  skipped: { label: "跳过", tone: "warn" },
};

function localizeRuleSetNames(text: string, names: Record<string, string>): string {
  return text.replace(/规则集 [`「]([^`」]+)[`」]/g, (whole, id: string) =>
    names[id] ? `规则集「${names[id]}」` : whole,
  );
}

function localizeRuleTextWithSets(text: string, names: Record<string, string>): string {
  return localizeRuleSetNames(localizeRuleText(text), names);
}

function actionBadgeTone(type: string): Tone {
  if (type === "proxy") return "accent";
  if (type === "reject") return "danger";
  return "neutral";
}

function sourceLabel(source?: string): string {
  switch (source) {
    case "manual":
      return t("手动选择");
    case "default":
      return t("默认选中");
    case "first":
      return t("组内第一个");
    case "auto":
      return t("自动选择");
    default:
      return "";
  }
}

type QuickTestKind = "tcping" | "delay";

type NodeTestsMap = Record<string, Record<string, NodeTest>>;

function useQuickNodeTests() {
  const [tests, setTests] = useState<NodeTestsMap>({});
  const [testing, setTesting] = useState<Record<string, QuickTestKind>>({});
  const chansRef = useRef(new Map<string, Channel<TestProgress>>());

  useEffect(() => {
    const chans = chansRef.current;
    NodesService.listTests()
      .then(setTests)
      .catch(() => {});
    return () => {
      for (const ch of chans.values()) ch.close();
      chans.clear();
    };
  }, []);

  const run = useCallback((nodeIDs: string[], kind: QuickTestKind) => {
    const chans = chansRef.current;
    const ids = nodeIDs.filter((id) => id && !chans.has(id));
    if (ids.length === 0) return;
    const ch = new Channel<TestProgress>();
    for (const id of ids) chans.set(id, ch);
    setTesting((prev) => {
      const next = { ...prev };
      for (const id of ids) next[id] = kind;
      return next;
    });
    const call = kind === "tcping" ? ProbeService.testTCPing(ids, ch) : ProbeService.testDelay(ids, ch);
    void (async () => {
      try {
        for await (const p of ch) {
          if (p.started || !p.nodeId) continue;
          const tr: NodeTest = {
            nodeId: p.nodeId,
            kind: p.kind,
            value: p.value,
            error: p.error ?? "",
            testedAt: p.testedAt ?? Math.floor(Date.now() / 1000),
          };
          setTests((prev) => ({
            ...prev,
            [p.nodeId as string]: { ...(prev[p.nodeId as string] ?? {}), [p.kind]: tr },
          }));
        }
      } catch {
        // Channel closed on cancel/unmount.
      } finally {
        for (const id of ids) {
          if (chans.get(id) === ch) chans.delete(id);
        }
        setTesting((prev) => {
          let changed = false;
          const next = { ...prev };
          for (const id of ids) {
            if (id in next) {
              delete next[id];
              changed = true;
            }
          }
          return changed ? next : prev;
        });
      }
    })();
    call.catch(() => {});
  }, []);

  const runOne = useCallback((nodeID: string, kind: QuickTestKind) => run([nodeID], kind), [run]);

  return { tests, testing, run, runOne };
}

function CandidateChip({
  c,
  selected,
  test,
  testing,
  onTest,
}: {
  c: Candidate;
  selected: boolean;
  test?: Record<string, NodeTest>;
  testing?: QuickTestKind;
  onTest: (nodeID: string, kind: QuickTestKind) => void;
}) {
  const primary = primaryDelay(test);
  const btnCls =
    "grid size-5 place-items-center rounded-md text-muted transition-colors hover:bg-panel hover:text-fg disabled:pointer-events-none disabled:opacity-45";
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1 rounded-full border py-0.5 pr-1 pl-2 text-[11px]",
        selected ? "border-accent/50 bg-accent/10 text-fg" : "border-line bg-panel text-muted",
      )}
    >
      {c.name}
      {testing ? (
        <Spinner className="size-3" />
      ) : primary ? (
        primary.ms === Infinity ? (
          <span className="text-danger" title={primary.error}>
            {t("失败")}
          </span>
        ) : (
          <span
            className={cn(
              "font-mono tabular-nums",
              primary.ms <= 200 ? "text-ok" : primary.ms <= 500 ? "text-warn" : "text-danger",
            )}
            title={t(primary.kind === "delay" ? "延迟测试" : "TCP 测活")}
          >
            {primary.ms}ms
          </span>
        )
      ) : c.hasDelay && c.delayMs ? (
        <span className="font-mono tabular-nums">{c.delayMs}ms</span>
      ) : null}
      <button
        type="button"
        className={btnCls}
        disabled={!!testing}
        aria-label={t("TCP 测活")}
        title={t("TCP 测活")}
        onClick={() => onTest(c.nodeId, "tcping")}
      >
        <Icon name="activity" className="size-3" />
      </button>
      <button
        type="button"
        className={btnCls}
        disabled={!!testing}
        aria-label={t("延迟测试")}
        title={t("延迟测试")}
        onClick={() => onTest(c.nodeId, "delay")}
      >
        <Icon name="zap" className="size-3" />
      </button>
    </span>
  );
}

function ExitCard({
  exit,
  tests,
  testingNodes,
  onTestNode,
  onTestNodes,
}: {
  exit: Exit;
  tests: NodeTestsMap;
  testingNodes: Record<string, QuickTestKind>;
  onTestNode: (nodeID: string, kind: QuickTestKind) => void;
  onTestNodes: (nodeIDs: string[], kind: QuickTestKind) => void;
}) {
  const path = exit.path ?? [];
  const isProxy = exit.actionType === "proxy";
  const candidateIDs = (exit.candidates ?? []).map((c) => c.nodeId).filter(Boolean);
  const pendingIDs = candidateIDs.filter((id) => !testingNodes[id]);
  const toolbarBtnCls =
    "inline-flex h-5 items-center gap-1 rounded-md px-1.5 text-[11px] text-muted transition-colors hover:bg-panel-2 hover:text-fg disabled:pointer-events-none disabled:opacity-45";
  return (
    <div
      className={cn(
        "rounded-xl border p-4",
        isProxy ? "border-accent/30 bg-accent/[0.05]" : "border-line bg-panel-2/40",
      )}
    >
      <div className="flex flex-wrap items-center gap-2">
        <span className="text-[11px] font-medium text-muted">{t("最终出口")}</span>
        {isProxy ? (
          <>
            <Badge tone="accent">{exit.groupName || t("代理组")}</Badge>
            {path.length > 1 &&
              path.slice(1).map((name, i) => (
                <span key={i} className="inline-flex items-center gap-2">
                  <Icon name="chevronRight" className="size-3.5 text-faint" />
                  <Badge tone="neutral">{name}</Badge>
                </span>
              ))}
            {exit.nodeName ? (
              <>
                <Icon name="chevronRight" className="size-3.5 text-faint" />
                <span className="text-[15px] font-semibold text-fg">{exit.nodeName}</span>
              </>
            ) : (
              <span className="text-[12px] text-muted">{t("→ 运行时决定")}</span>
            )}
            {exit.nodeSource && (
              <span className="rounded-md border border-line bg-panel px-1.5 py-0.5 text-[11px] text-muted">
                {sourceLabel(exit.nodeSource)}
              </span>
            )}
          </>
        ) : (
          <span
            className={cn(
              "text-[15px] font-semibold",
              exit.actionType === "reject" ? "text-danger" : "text-fg",
            )}
          >
            {exit.actionType === "direct" ? t("直连") : exit.actionType === "reject" ? t("拒绝") : t("无法确定")}
          </span>
        )}
      </div>
      {exit.note && <p className="mt-1.5 text-[12px] leading-relaxed text-muted">{localizeRuleText(exit.note)}</p>}
      {exit.candidates && exit.candidates.length > 0 && (
        <div className="mt-2">
          {candidateIDs.length > 1 && (
            <div className="mb-1 flex items-center gap-1">
              <button
                type="button"
                className={toolbarBtnCls}
                disabled={pendingIDs.length === 0}
                title={t("对列表内全部节点进行 TCP 测活")}
                onClick={() => onTestNodes(pendingIDs, "tcping")}
              >
                <Icon name="activity" className="size-3" />
                {t("全部测活")}
              </button>
              <button
                type="button"
                className={toolbarBtnCls}
                disabled={pendingIDs.length === 0}
                title={t("对列表内全部节点进行延迟测试")}
                onClick={() => onTestNodes(pendingIDs, "delay")}
              >
                <Icon name="zap" className="size-3" />
                {t("全部延迟")}
              </button>
            </div>
          )}
          <div className="flex flex-wrap gap-1.5">
            {exit.candidates.map((c: Candidate) => (
              <CandidateChip
                key={c.nodeId}
                c={c}
                selected={c.nodeId === exit.nodeId}
                test={tests[c.nodeId]}
                testing={testingNodes[c.nodeId]}
                onTest={onTestNode}
              />
            ))}
          </div>
        </div>
      )}
    </div>
  );
}

function ChainView({ result }: { result: RuleTestResult }) {
  const ruleSetNames = useRuleSetNames();
  const ev = result.evaluation;
  return (
    <div className="space-y-1.5">
      <div className="max-h-80 space-y-1.5 overflow-y-auto pr-1">
        {ev.steps.map((step, i) => {
          const meta = STATUS_META[step.status] ?? STATUS_META.miss!;
          const statusLabel = t(meta.label);
          const hit = step.status === "match";
          return (
            <div
              key={`${step.ruleId}-${i}`}
              className={cn(
                "flex items-start gap-2.5 rounded-xl border px-3 py-2",
                hit ? "border-accent/50 bg-accent/[0.06]" : "border-line bg-bg/30",
              )}
            >
              <span
                className={cn(
                  "mt-0.5 grid size-5 shrink-0 place-items-center rounded-full font-mono text-[10px] font-semibold",
                  hit ? "bg-solid text-white" : "bg-panel-2 text-muted",
                )}
              >
                {step.index + 1}
              </span>
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[13px] text-fg">{localizeRuleTextWithSets(step.summary, ruleSetNames)}</span>
                  <Badge tone={meta.tone}>{statusLabel}</Badge>
                </div>
                {step.detail && <p className="mt-0.5 text-[11px] text-muted">{localizeRuleTextWithSets(step.detail, ruleSetNames)}</p>}
              </div>
              <Badge tone={actionBadgeTone(step.action.type)} className="shrink-0 rounded-md">
                {localizeRuleText(step.actionText)}
              </Badge>
            </div>
          );
        })}
        {ev.steps.length === 0 && (
          <p className="rounded-xl border border-dashed border-line px-3 py-4 text-center text-[12px] text-muted">
            {t("这个路由策略没有启用的规则。")}
          </p>
        )}
        {ev.usedFinal && (
          <div className="flex items-center gap-2 rounded-xl border border-line bg-bg/30 px-3 py-2 text-[12px] text-muted">
            <span>{t("未命中任何规则，使用默认出口")}</span>
            <Badge tone={actionBadgeTone(ev.action.type)} className="ml-auto rounded-md">
              {localizeRuleText(ev.actionText)}
            </Badge>
          </div>
        )}
      </div>
    </div>
  );
}

function AddRuleDrawer({
  open,
  onClose,
  input,
  network,
  resolve,
  strategy,
  groups,
  strategyID,
  strategyName,
  builtin,
  baseResult,
  onAddRule,
  tests,
  testingNodes,
  onTestNode,
  onTestNodes,
}: {
  open: boolean;
  onClose: () => void;
  input: string;
  network: string;
  resolve: boolean;
  strategy: Strategy;
  groups: GroupRef[];
  strategyID: string;
  strategyName: string;
  builtin: boolean;
  baseResult: RuleTestResult;
  onAddRule: (payload: AddRulePayload) => Promise<string | null>;
  tests: NodeTestsMap;
  testingNodes: Record<string, QuickTestKind>;
  onTestNode: (nodeID: string, kind: QuickTestKind) => void;
  onTestNodes: (nodeIDs: string[], kind: QuickTestKind) => void;
}) {
   const ruleSetNames = useRuleSetNames();
 const [match, setMatch] = useState<Match | null>(null);
  const [action, setAction] = useState<Action>({ type: "direct" });
  const [position, setPosition] = useState<InsertPosition>("first");
  const [suggestError, setSuggestError] = useState<string | null>(null);
  const [preview, setPreview] = useState<RuleTestResult | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);
  const [previewing, setPreviewing] = useState(false);
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const previewSeq = useRef(0);

  const hitIndex = baseResult.evaluation.hitIndex;

  useEffect(() => {
    if (!open) return;
    setSuggestError(null);
    setPreview(null);
    setSaveError(null);
    setPosition(hitIndex >= 0 ? "before" : "first");
    setAction(
      groups.length > 0
        ? { type: "proxy", groupId: baseResult.evaluation.action.groupId || groups[0]?.id || "" }
        : { type: "direct" },
    );
    let cancelled = false;
    RuleTestService.suggest({ input, network })
      .then((sug) => {
        if (cancelled) return;
        setMatch(sug.match);
      })
      .catch((e) => {
        if (cancelled) return;
        setSuggestError(errorMessage(e));
        setMatch({ type: "domain_suffix", values: [] });
      });
    return () => {
      cancelled = true;
    };
    // Only re-run when the drawer opens for a new input.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, input, network]);

  const trialStrategy = useMemo(() => {
    if (!match) return null;
    const rule: Rule = { id: localID("r"), enabled: true, match, action };
    const built = insertRuleAt(strategy, rule, position, hitIndex);
    // Find the inserted rule's index in the trial strategy.
    const insertedIndex = built.rules.findIndex((r) => r.id === rule.id);
    return { strategy: built, rule, insertedIndex };
  }, [action, hitIndex, match, position, strategy]);

  useEffect(() => {
    if (!open || !trialStrategy) return;
    const seq = ++previewSeq.current;
    setPreviewing(true);
    setPreviewError(null);
    const timer = setTimeout(() => {
      RuleTestService.test({
        input,
        network,
        resolve,
        strategy: trialStrategy.strategy,
        strategyId: strategyID,
      })
        .then((res) => {
          if (seq !== previewSeq.current) return;
          setPreview(res);
        })
        .catch((e) => {
          if (seq !== previewSeq.current) return;
          setPreviewError(errorMessage(e));
          setPreview(null);
        })
        .finally(() => {
          if (seq === previewSeq.current) setPreviewing(false);
        });
    }, 250);
    return () => clearTimeout(timer);
  }, [open, trialStrategy, input, network, resolve, strategyID]);

  if (!open) return null;

  const canSave = !!match && !saving && !(action.type === "proxy" && groups.length === 0);

  const submit = async (copyBuiltin: boolean) => {
    if (!match) return;
    setSaving(true);
    setSaveError(null);
    try {
      const err = await onAddRule({
        rule: { id: localID("r"), enabled: true, match, action },
        position,
        hitRuleIndex: hitIndex,
        copyBuiltin,
      });
      if (!err) onClose();
      else setSaveError(err);
    } catch (e) {
      setSaveError(errorMessage(e));
    } finally {
      setSaving(false);
    }
  };

  const hitStep = baseResult.evaluation.steps.find((s) => s.index === hitIndex);
  const insertedHit = preview && trialStrategy && preview.evaluation.hitIndex === trialStrategy.insertedIndex;

  return (
    <Modal
      title={t("添加为规则")}
      onClose={saving ? () => {} : onClose}
      footer={
        <>
          <button type="button" onClick={onClose} disabled={saving} className={smallBtnCls}>
            {t("取消")}
          </button>
          {builtin && (
            <button
              type="button"
              disabled={!canSave}
              onClick={() => void submit(true)}
              className={smallBtnCls}
              title={t("复制为自定义路由策略，不影响内置路由策略")}
            >
              {t("复制为自定义路由策略并保存")}
            </button>
          )}
          <button type="button" disabled={!canSave} onClick={() => void submit(false)} className={primaryBtnCls}>
            {saving ? t("保存中…") : builtin ? t("保存并修改内置路由策略") : t("保存到「{name}」", { name: strategyName })}
          </button>
        </>
      }
    >
      <div className="space-y-4">
        {builtin && (
          <p className="rounded-xl border border-warn/30 bg-warn/8 px-3 py-2 text-[12px] leading-relaxed text-warn">
            {t("当前是内置路由策略「{name}」，直接保存会修改它（可随时在路由策略页恢复默认）；也可以复制为自定义路由策略后再保存。", { name: strategyName })}
          </p>
        )}
        {suggestError && (
          <p className="rounded-xl border border-danger/30 bg-danger/8 px-3 py-2 text-[12px] text-danger">
            {t("无法根据输入生成建议：{error}", { error: suggestError })}
          </p>
        )}

        <div>
          <div className="mb-1.5 text-[12px] font-medium text-muted">{t("条件（已按输入预填，可修改）")}</div>
          {match ? (
            <MatchEditor match={match} onChange={setMatch} depth={0} />
          ) : (
            <p className="text-[12px] text-muted">{t("正在生成建议…")}</p>
          )}
        </div>

        <div>
          <div className="mb-1.5 text-[12px] font-medium text-muted">{t("动作")}</div>
          <ActionEditor action={action} groups={groups} allowReject onChange={setAction} />
        </div>

        <div>
          <div className="mb-1.5 text-[12px] font-medium text-muted">{t("插入位置")}</div>
          <div className="flex flex-wrap gap-1.5">
            {(
              [
                ["first", t("最前（优先匹配）")],
                ["before", hitStep ? t("在命中规则 {n} 之前", { n: hitIndex + 1 }) : t("在命中规则之前")],
                ["last", t("最后（默认出口之前）")],
              ] as const
            ).map(([pos, label]) => {
              const disabled = pos === "before" && hitIndex < 0;
              return (
                <button
                  key={pos}
                  type="button"
                  aria-pressed={position === pos}
                  disabled={disabled}
                  onClick={() => setPosition(pos)}
                  className={cn(
                    "rounded-lg border px-2.5 py-1.5 text-[12px] font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-40",
                    position === pos
                      ? "border-accent/50 bg-accent/10 text-accent"
                      : "border-line-strong bg-panel-2/50 text-muted hover:text-fg",
                  )}
                >
                  {label}
                </button>
              );
            })}
          </div>
          {hitIndex < 0 && (
            <p className="mt-1.5 text-[11px] text-faint">{t("当前输入没有命中任何规则，只能插到最前或最后。")}</p>
          )}
        </div>

        <div className="rounded-xl border border-line bg-panel-2/40 p-3.5">
          <div className="mb-2 flex items-center gap-2 text-[12px] font-medium text-muted">
            {t("应用后的测试结果")}
            {previewing && (
              <span className="inline-flex items-center gap-1.5 text-[11px] font-normal">
                <Spinner className="size-3" />
                {t("计算中…")}
              </span>
            )}
          </div>
          {previewError && <p className="text-[12px] text-danger">{previewError}</p>}
          {!preview && !previewError && <p className="text-[12px] text-muted">{t("正在预览…")}</p>}
          {preview && trialStrategy && match && (
            <div className="space-y-2.5">
              <p className="text-[12px]">
                {insertedHit ? (
                  <>
                    {t("命中新规则：")}<span className="font-medium">{describeRule(trialStrategy.rule, groups, ruleSetNames)}</span>
                  </>
                ) : preview.evaluation.usedFinal ? (
                  <>{t("未命中新规则，仍使用默认出口")}</>
                ) : (
                  <>
                    {t("仍被原有规则拦截：")}<span className="font-medium">
                      {localizeRuleTextWithSets(
                        preview.evaluation.steps.find((s) => s.index === preview.evaluation.hitIndex)?.summary ?? "",
                        ruleSetNames,
                      )}
                    </span>
                    {t("（新规则排在它后面）")}
                  </>
                )}
              </p>
              <ExitCard
                exit={preview.exit}
                tests={tests}
                testingNodes={testingNodes}
                onTestNode={onTestNode}
                onTestNodes={onTestNodes}
              />
              <details className="text-[12px]">
                <summary className="cursor-pointer text-muted hover:text-fg">{t("查看完整规则链")}</summary>
                <div className="mt-2">
                  <ChainView result={preview} />
                </div>
              </details>
            </div>
          )}
        </div>

        {saveError && (
          <p className="rounded-xl border border-danger/30 bg-danger/8 px-3 py-2 text-[12px] text-danger">{saveError}</p>
        )}
      </div>
    </Modal>
  );
}

export function RuleTestPanel({
  strategy,
  groups,
  strategyID,
  strategyName,
  builtin,
  validation,
  onAddRule,
  title,
  description,
  className,
  embedded = false,
}: {
  strategy: Strategy;
  groups: GroupRef[];
  strategyID: string;
  strategyName: string;
  builtin: boolean;
  validation: Validation | null;
  onAddRule: (payload: AddRulePayload) => Promise<string | null>;
  title?: string;
  description?: string;
  className?: string;
  /** Renders without the outer card chrome/header for tabbed containers. */
  embedded?: boolean;
}) {
  const ruleSetNames = useRuleSetNames();

  const [input, setInput] = useState("");
  const [network, setNetwork] = useState("tcp");
  const [resolve, setResolve] = useState(false);
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<RuleTestResult | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  const seq = useRef(0);
  const lastQuery = useRef<{ input: string; network: string; resolve: boolean } | null>(null);
  const { tests: nodeTests, testing: testingNodes, run: testNodes, runOne: testNode } = useQuickNodeTests();
  const strategyKey = useMemo(() => JSON.stringify(strategy), [strategy]);

  const runTest = useCallback(
    async (opts?: { input?: string; network?: string; resolve?: boolean; silent?: boolean }) => {
      const q = {
        input: (opts?.input ?? input).trim(),
        network: opts?.network ?? network,
        resolve: opts?.resolve ?? resolve,
      };
      if (!q.input) {
        setResult(null);
        setError(null);
        setDrawerOpen(false);
        return;
      }
      const id = ++seq.current;
      lastQuery.current = q;
      if (!opts?.silent) setTesting(true);
      setError(null);
      try {
        const res = await RuleTestService.test({
          input: q.input,
          network: q.network,
          resolve: q.resolve,
          strategy,
          strategyId: strategyID,
        });
        if (id !== seq.current) return;
        setResult(res);
      } catch (e) {
        if (id !== seq.current) return;
        setResult(null);
        setError(errorMessage(e));
      } finally {
        if (id === seq.current) setTesting(false);
      }
    },
    [input, network, resolve, strategy, strategyID],
  );

  // Re-run the current test when the draft strategy changes so the chain
  // reflects unsaved edits.
  useEffect(() => {
    if (!lastQuery.current) return;
    const timer = setTimeout(() => {
      void runTest({ ...lastQuery.current!, silent: true });
    }, 450);
    return () => clearTimeout(timer);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [strategyKey, strategyID]);

  const testDisabled = testing || input.trim() === "";
  const hitIndex = result?.evaluation.hitIndex ?? -1;
  const hitStep = result && hitIndex >= 0 ? result.evaluation.steps.find((s) => s.index === hitIndex) : undefined;
  const enabledTotal = result?.evaluation.enabledTotal ?? 0;

  return (
    <section
      className={cn(
        embedded
          ? "relative flex min-h-0 min-w-0 flex-1 flex-col"
          : "card-surface relative flex min-w-0 flex-col rounded-[var(--radius-card)] border border-line bg-panel shadow-card",
        className,
      )}
    >
      <div className="flex min-h-0 flex-1 flex-col p-4">
        {!embedded && (
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="flex items-start gap-3">
              <span className="mt-0.5 grid size-8 shrink-0 place-items-center rounded-lg border border-cyan/25 bg-cyan/10 text-cyan">
                <Icon name="terminal" className="size-4" />
              </span>
              <div>
                <h2 className="text-[14px] font-semibold tracking-tight text-fg">{title ?? t("规则测试")}</h2>
                <p className="mt-0.5 text-[12px] leading-relaxed text-muted">
                  {description ??
                    t("输入域名、网址、IP 或 IP:端口，立即查看当前编辑中的路由策略会命中哪条规则、走哪个出口。")}
                </p>
              </div>
            </div>
            <Badge tone={result?.running ? "ok" : "neutral"} dot>
              {result?.running ? t("已结合运行中的内核") : t("离线测试")}
            </Badge>
          </div>
        )}

        <form
          className={cn("flex flex-wrap items-center gap-2", embedded ? "" : "mt-4")}
          onSubmit={(e) => {
            e.preventDefault();
            if (!testDisabled) void runTest();
          }}
        >
          <div className="relative min-w-56 flex-1">
            <Icon name="search" className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-faint" />
            <input
              value={input}
              onChange={(e) => setInput(e.target.value)}
              placeholder={t("例如 example.com、https://a.example.com:8443/path、1.2.3.4:443")}
              aria-label={t("规则测试输入")}
              className={cn(inputCls, "h-8 py-0 pl-9 font-mono text-[13px]")}
            />
          </div>
          <Select value={network} onChange={(e) => setNetwork(e.target.value)} aria-label={t("网络类型")} className="w-20">
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
          </Select>
          <label className="flex h-8 items-center gap-1.5 text-[12px] text-muted">
            <input
              type="checkbox"
              checked={resolve}
              onChange={(e) => setResolve(e.target.checked)}
              className="size-3.5 accent-[var(--color-accent)]"
            />
            {t("解析域名后匹配 IP 规则")}
          </label>
          <button type="submit" disabled={testDisabled} className={cn(primaryBtnCls, "px-4")}>
            {testing ? <Spinner className="size-3.5 border-white/40 border-t-white" /> : <Icon name="play" className="size-3.5" />}
            {testing ? t("测试中…") : t("测试")}
          </button>
        </form>

        {error && (
          <p className="mt-3 rounded-xl border border-danger/30 bg-danger/8 px-3 py-2 text-[12px] text-danger">{error}</p>
        )}

        {result && (
          <div className="mt-4 min-h-0 space-y-3 overflow-y-auto border-t border-line pt-4 pr-1">
            <div className="flex flex-wrap items-center gap-1.5 text-[12px]">
              <span className="rounded-lg border border-line bg-panel-2/60 px-2 py-0.5">
                {t("主机")} <span className="font-mono text-fg">{result.input.host}</span>
              </span>
              {result.input.port ? (
                <span className="rounded-lg border border-line bg-panel-2/60 px-2 py-0.5">
                  {t("端口")} <span className="font-mono text-fg">{result.input.port}</span>
                </span>
              ) : (
                <span className="rounded-lg border border-line bg-panel-2/60 px-2 py-0.5 text-muted">{t("端口未知")}</span>
              )}
              <span className="rounded-lg border border-line bg-panel-2/60 px-2 py-0.5 font-mono uppercase text-muted">
                {result.input.network}
              </span>
              {result.input.ip && (
                <span className="rounded-lg border border-line bg-panel-2/60 px-2 py-0.5">
                  IP <span className="font-mono text-fg">{result.input.ip}</span>
                  <span className="ml-1 text-muted">
                    （{result.input.ipFrom === "literal" ? t("输入 IP") : t("DNS 解析")}）
                  </span>
                </span>
              )}
            </div>

            {result.resolved.source === "unresolved" && (
              <p className="text-[12px] leading-relaxed text-muted">
                {t("未解析域名：依赖 IP 的规则会显示为「跳过」。需要对比 IP 规则时可勾选上方“解析域名后匹配 IP 规则”。")}
              </p>
            )}
            {result.resolved.attempted && result.resolved.error && (
              <p className="rounded-xl border border-warn/30 bg-warn/8 px-3 py-2 text-[12px] text-warn">
                {t("域名解析失败：{error}。IP 类规则仍按「跳过」处理。", { error: result.resolved.error ?? "" })}
              </p>
            )}
            {result.resolved.source === "dns" && !result.resolved.error && (
              <p className="text-[12px] leading-relaxed text-muted">
                {t("已通过系统 DNS 解析为 {ips}（使用 {used} 匹配，耗时 {ms}ms）", {
                  ips: (result.resolved.ips ?? []).join(", "),
                  used: result.resolved.used ?? "",
                  ms: result.resolved.durationMs ?? 0,
                })}
              </p>
            )}
            {result.evaluation.skippedIp && !result.input.ip && (
              <p className="text-[12px] text-warn">
                {t("有 IP 相关规则因缺少 IP 被跳过，勾选“解析域名后匹配 IP 规则”可重新测试。")}
              </p>
            )}

            <ExitCard
              exit={result.exit}
              tests={nodeTests}
              testingNodes={testingNodes}
              onTestNode={testNode}
              onTestNodes={testNodes}
            />

            {hitStep ? (
              <div className="flex flex-wrap items-center gap-2 rounded-xl border border-accent/40 bg-accent/[0.06] px-3 py-2.5">
                <span className="grid size-5 shrink-0 place-items-center rounded-full bg-solid font-mono text-[10px] font-semibold text-white">
                  {hitIndex + 1}
                </span>
                <span className="text-[12px] text-muted">{t("命中规则")}</span>
                <span className="min-w-0 flex-1 text-[13px] font-medium text-fg">
                  {localizeRuleTextWithSets(hitStep.summary, ruleSetNames)}
                </span>
                <Badge tone={actionBadgeTone(hitStep.action.type)} className="shrink-0 rounded-md">
                  {localizeRuleTextWithSets(hitStep.actionText, ruleSetNames)}
                </Badge>
              </div>
            ) : result.evaluation.usedFinal ? (
              <div className="flex flex-wrap items-center gap-2 rounded-xl border border-line bg-panel-2/40 px-3 py-2.5 text-[12px] text-muted">
                {t("未命中任何规则，使用默认出口")}
              </div>
            ) : null}

            <details className="group rounded-xl border border-line bg-panel-2/30">
              <summary className="flex cursor-pointer list-none items-center gap-2 px-3 py-2.5 text-[12px] text-muted select-none hover:text-fg">
                <Icon name="chevronRight" className="size-3.5 transition-transform duration-150 group-open:rotate-90" />
                {t("查看匹配过程（共 {n} 条规则）", { n: enabledTotal })}
              </summary>
              <div className="border-t border-line p-3">
                <ChainView result={result} />
              </div>
            </details>

            <div className="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-line bg-panel-2/30 px-3 py-2.5">
              <p className="text-[12px] text-muted">
                {t("结果和预期不一致？把这次输入直接变成一条规则，放在合适的位置。")}
              </p>
              <button
                type="button"
                onClick={() => setDrawerOpen(true)}
                disabled={!!validation && validation.errors.some((e) => e.section === "general")}
                className={smallBtnCls}
              >
                <Icon name="plus" className="size-3.5" />
                {t("结果不对？添加为规则")}
              </button>
            </div>

            <AddRuleDrawer
              open={drawerOpen}
              onClose={() => setDrawerOpen(false)}
              input={lastQuery.current?.input ?? input}
              network={lastQuery.current?.network ?? network}
              resolve={lastQuery.current?.resolve ?? resolve}
              strategy={strategy}
              groups={groups}
              strategyID={strategyID}
              strategyName={strategyName}
              builtin={builtin}
              baseResult={result}
              tests={nodeTests}
              testingNodes={testingNodes}
              onTestNode={testNode}
              onTestNodes={testNodes}
              onAddRule={async (payload) => {
                const err = await onAddRule(payload);
                if (!err) {
                  setDrawerOpen(false);
                  void runTest();
                }
                return err;
              }}
            />
          </div>
        )}
      </div>
    </section>
  );
}
