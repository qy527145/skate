export function EmptyState({
  title,
  description,
  action,
}: {
  title: string;
  description: string;
  action?: string;
}) {
  return (
    <div className="flex flex-col items-center rounded-[var(--radius-card)] border border-dashed border-line bg-panel/60 px-6 py-12 text-center">
      <div className="mb-3 grid size-10 place-items-center rounded-full bg-panel-2 text-muted">
        <svg viewBox="0 0 24 24" className="size-5" fill="none" stroke="currentColor" strokeWidth="1.5">
          <path d="M12 5v14M5 12h14" strokeLinecap="round" />
        </svg>
      </div>
      <h2 className="font-medium">{title}</h2>
      <p className="mt-1 max-w-sm text-[13px] leading-relaxed text-muted">{description}</p>
      {action && (
        <button
          type="button"
          disabled
          className="mt-4 rounded-lg bg-panel-2 px-3 py-1.5 text-xs text-muted"
        >
          {action}
        </button>
      )}
    </div>
  );
}
