import { useEffect, useState } from "react";
import { AppService, type Info } from "../mygo";
import { Card, PageHeader } from "../components/Card";

export function Dashboard() {
  const [info, setInfo] = useState<Info | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    AppService.info()
      .then(setInfo)
      .catch((e: unknown) => setError(String(e)));
  }, []);

  return (
    <div className="mx-auto max-w-4xl px-8 py-7">
      <PageHeader title="总览" subtitle="代理状态、当前策略与出口一目了然。" />
      {error && (
        <p className="mb-4 rounded-lg border border-red-500/30 bg-red-500/10 px-3 py-2 text-[13px] text-red-600 dark:text-red-400">
          {error}
        </p>
      )}
      <div className="grid gap-4 md:grid-cols-2">
        <Card title="代理" subtitle="尚未接入内核运行态，M2 接入后在这里开关代理与切换策略。">
          <div className="mt-4 flex items-center gap-3">
            <span className="rounded-full bg-panel-2 px-2.5 py-1 text-xs text-muted">未运行</span>
            <span className="text-xs text-muted">当前策略：—</span>
          </div>
        </Card>
        <Card title="应用信息" subtitle="由 Go 后端提供。">
          <dl className="mt-3 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-[13px]">
            <dt className="text-muted">版本</dt>
            <dd className="font-mono">{info?.version ?? "…"}</dd>
            <dt className="text-muted">平台</dt>
            <dd className="font-mono">
              {info ? `${info.os}/${info.arch}` : "…"}
            </dd>
            <dt className="text-muted">Go</dt>
            <dd className="font-mono">{info?.goVersion ?? "…"}</dd>
          </dl>
        </Card>
      </div>
      <p className="mt-6 text-xs text-muted">
        提示：规则测试、策略切换等功能会在后续里程碑按计划接入，当前页面为 M0 骨架。
      </p>
    </div>
  );
}
