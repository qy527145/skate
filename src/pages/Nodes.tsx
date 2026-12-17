import { PageHeader } from "../components/Card";
import { EmptyState } from "../components/EmptyState";

export function Nodes() {
  return (
    <div className="mx-auto max-w-4xl px-8 py-7">
      <PageHeader title="节点" subtitle="从订阅或单条链接导入代理节点，测活与测速后选择可用节点。" />
      <EmptyState
        title="还没有节点"
        description="导入订阅或粘贴节点分享链接，即可开始测活与测速。节点与订阅管理将在 M1 接入。"
        action="导入将在 M1 开放"
      />
    </div>
  );
}
