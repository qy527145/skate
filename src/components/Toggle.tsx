import { cn } from "./ui";

export function Toggle({
  checked,
  disabled,
  onChange,
  label,
  size = "md",
}: {
  checked: boolean;
  disabled?: boolean;
  onChange: () => void;
  label: string;
  size?: "sm" | "md";
}) {
  const sm = size === "sm";
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      title={label}
      disabled={disabled}
      onClick={onChange}
      className={cn(
        "relative inline-flex shrink-0 items-center rounded-full border p-[3px] transition-[background-color,border-color,box-shadow] duration-200 ease-out disabled:cursor-not-allowed disabled:opacity-40 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent/60 focus-visible:ring-offset-2 focus-visible:ring-offset-bg",
        sm ? "h-[22px] w-10" : "h-6 w-11",
        checked
          ? "border-transparent text-white"
          : "border-line-strong bg-panel-3 shadow-[inset_0_1px_2px_rgba(0,0,0,0.18)] hover:border-muted/50",
      )}
      style={
        checked
          ? {
              backgroundImage:
                "linear-gradient(135deg, var(--color-solid), color-mix(in srgb, var(--color-solid) 72%, var(--color-cyan)))",
              boxShadow:
                "0 0 14px -4px color-mix(in srgb, var(--color-accent) 70%, transparent)",
            }
          : undefined
      }
    >
      <span
        aria-hidden="true"
        style={{ transform: checked ? "translateX(18px)" : "translateX(0)" }}
        className={cn(
          "pointer-events-none block rounded-full bg-white shadow-[0_1px_3px_rgba(0,0,0,0.35),0_0_0_0.5px_rgba(0,0,0,0.08)] transition-transform duration-200 ease-[cubic-bezier(0.22,1,0.36,1)]",
          sm ? "size-3.5" : "size-[18px]",
        )}
      />
    </button>
  );
}
