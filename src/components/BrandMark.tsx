import { cn } from "./ui";

/** Shared skate logo mark used in the sidebar, splash and auth screens. */
export function BrandMark({
  className = "size-9",
  iconClassName = "size-[55%]",
}: {
  className?: string;
  iconClassName?: string;
}) {
  return (
    <span
      className={cn(
        "grid shrink-0 place-items-center overflow-hidden rounded-[28%] text-white",
        className,
      )}
      style={{
        backgroundImage: "linear-gradient(135deg, var(--color-accent), var(--color-cyan))",
        boxShadow:
          "0 8px 22px -8px color-mix(in srgb, var(--color-accent) 70%, transparent), inset 0 1px 0 rgba(255, 255, 255, 0.3)",
      }}
    >
      <svg
        viewBox="0 0 24 24"
        className={iconClassName}
        fill="none"
        stroke="currentColor"
        strokeWidth="2.2"
        strokeLinecap="round"
      >
        <path d="M4 16c3-1 5-5 8-5s5 4 8 3" />
        <path d="M4 9c3-1 5-5 8-5s5 4 8 3" opacity=".55" />
      </svg>
    </span>
  );
}
