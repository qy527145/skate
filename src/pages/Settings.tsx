import { useEffect, useState } from "react";
import { SettingsService } from "../mygo";
import { Card, PageHeader } from "../components/Card";

export function Settings() {
  const [all, setAll] = useState<Record<string, string>>({});
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    SettingsService.all()
      .then(setAll)
      .catch((e: unknown) => setError(String(e)));
  }, []);

  return (
    <div className="mx-auto max-w-4xl px-8 py-7">
      <PageHeader title="设置" subtitle="端口、系统代理、DNS 与外观等全局设置。" />
      {error && (
        <p className="mb-4 text-[13px] text-red-600 dark:text-red-400">{error}</p>
      )}
      <Card title="基础" subtitle="当前设置来自本地 SQLite 存储。">
        {Object.keys(all).length === 0 ? (
          <p className="mt-3 text-[13px] text-muted">暂无保存的设置项。</p>
        ) : (
          <ul className="mt-3 space-y-1 font-mono text-[13px]">
            {Object.entries(all).map(([k, v]) => (
              <li key={k}>
                {k}: {v}
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}
