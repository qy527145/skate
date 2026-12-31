import type { ReactNode } from "react";

export function EmptyState({
  icon,
  title,
  description,
  actions,
}: {
  icon?: ReactNode;
  title: string;
  description: string;
  actions?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center rounded-[var(--radius-card)] border border-dashed border-line-strong bg-panel/50 px-6 py-16 text-center">
      <div
        className="mb-4 grid size-14 place-items-center rounded-2xl border border-accent/20 text-accent shadow-card"
        style={{
          backgroundImage:
            "linear-gradient(135deg, color-mix(in srgb, var(--color-accent) 14%, var(--color-panel)), var(--color-panel))",
        }}
      >
        {icon ?? (
          <svg viewBox="0 0 24 24" className="size-5" fill="none" stroke="currentColor" strokeWidth="1.8">
            <path d="M12 5v14M5 12h14" strokeLinecap="round" />
          </svg>
        )}
      </div>
      <h2 className="text-[15px] font-semibold tracking-[-0.01em] text-fg">{title}</h2>
      <p className="mt-1.5 max-w-sm text-[13px] leading-relaxed text-muted">{description}</p>
      {actions && <div className="mt-5 flex flex-wrap justify-center gap-2">{actions}</div>}
    </div>
  );
}
