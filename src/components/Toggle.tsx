import { cn } from "./ui";

export function Toggle({
  checked,
  disabled,
  onChange,
  label,
}: {
  checked: boolean;
  disabled?: boolean;
  onChange: () => void;
  label: string;
}) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      disabled={disabled}
      onClick={onChange}
      className={cn(
        "relative inline-flex h-6 w-11 shrink-0 items-center rounded-full border p-[3px] transition-[background-color,border-color,box-shadow] duration-200 ease-out disabled:cursor-not-allowed disabled:opacity-40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-bg",
        checked
          ? "border-accent/60 bg-accent shadow-[0_0_14px_-2px_var(--color-accent)]"
          : "border-line-strong bg-panel-3 shadow-[inset_0_1px_2px_rgba(0,0,0,0.18)]",
      )}
    >
      <span
        aria-hidden="true"
        style={{ transform: checked ? "translateX(20px)" : "translateX(0)" }}
        className="pointer-events-none block size-[18px] rounded-full bg-white shadow-[0_1px_3px_rgba(0,0,0,0.4),0_0_0_0.5px_rgba(0,0,0,0.08)] transition-transform duration-200 ease-[cubic-bezier(0.23,1,0.32,1)]"
      />
    </button>
  );
}
