import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";

const presets = [
  { name: "全局", desc: "所有流量都走代理。默认出口 → 全部节点。" },
  { name: "规则", desc: "按规则分流：国内直连，其余走代理。" },
  { name: "直连", desc: "所有流量直连，不经过代理。" },
];

export function Strategies() {
  return (
    <div className="mx-auto max-w-4xl px-8 py-7">
      <PageHeader title="策略" subtitle="一套策略由代理组与路由规则组成；三档内置策略同构，可编辑、恢复默认或复制为自定义策略。" />
      <div className="grid gap-3 md:grid-cols-3">
        {presets.map((p) => (
          <div key={p.name} className="rounded-[var(--radius-card)] border border-line bg-panel p-4">
            <h3 className="font-medium">{p.name}</h3>
            <p className="mt-1 text-xs leading-relaxed text-muted">{p.desc}</p>
          </div>
        ))}
      </div>
      <p className="mt-4 text-xs text-muted">策略编辑与规则测试将在 M3、M4 接入。</p>
    </div>
  );
}
