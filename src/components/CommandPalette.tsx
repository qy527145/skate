import { useEffect, useId, useMemo, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { useT } from "../lib/i18n";
import { Icon } from "./Icon";
import { NAV_ITEMS, type PageId } from "./Sidebar";
import { lockPageScroll } from "./Modal";
import { cn } from "./ui";

/**
 * Quick page switcher (Cmd/Ctrl+K). Mirrors the sidebar navigation so every
 * page is reachable from the keyboard without adding global number shortcuts.
 */
export function CommandPalette({
  open,
  current,
  onClose,
  onNavigate,
}: {
  open: boolean;
  current: PageId;
  onClose: () => void;
  onNavigate: (page: PageId) => void;
}) {
  const { t } = useT();
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const inputRef = useRef<HTMLInputElement>(null);
  const listRef = useRef<HTMLDivElement>(null);
  const listId = useId();

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return NAV_ITEMS;
    return NAV_ITEMS.filter(
      (it) => it.label.toLowerCase().includes(q) || t(it.label).toLowerCase().includes(q) || it.id.includes(q),
    );
  }, [query, t]);

  useEffect(() => {
    if (!open) return;
    const previous = document.activeElement as HTMLElement | null;
    setQuery("");
    setActive(0);
    const unlock = lockPageScroll();
    const timer = window.setTimeout(() => inputRef.current?.focus(), 0);
    return () => {
      window.clearTimeout(timer);
      unlock();
      previous?.focus?.();
    };
  }, [open]);

  useEffect(() => {
    if (!open) return;
    setActive(0);
  }, [query]);

  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        e.preventDefault();
        onClose();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, onClose]);

  useEffect(() => {
    if (!open || active < 0) return;
    listRef.current
      ?.querySelector<HTMLElement>(`[data-index="${active}"]`)
      ?.scrollIntoView({ block: "nearest" });
  }, [active, open]);

  if (!open) return null;

  const choose = (page: PageId) => {
    onClose();
    onNavigate(page);
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      e.stopPropagation();
      onClose();
    } else if (e.key === "Tab") {
      e.preventDefault();
      inputRef.current?.focus();
    } else if (e.key === "ArrowDown") {
      e.preventDefault();
      setActive((i) => Math.min(Math.max(0, filtered.length - 1), i + 1));
    } else if (e.key === "ArrowUp") {
      e.preventDefault();
      setActive((i) => Math.max(0, i - 1));
    } else if (e.key === "Enter") {
      e.preventDefault();
      const item = filtered[active];
      if (item) choose(item.id);
    }
  };

  return createPortal(
    <div
      className="animate-backdrop-in overlay-backdrop fixed inset-0 z-[80] flex items-start justify-center px-4 pt-[12vh]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={t("跳转页面…")}
        onKeyDown={onKeyDown}
        className="animate-modal-in w-full max-w-lg overflow-hidden rounded-[var(--radius-card)] border border-line-strong/80 bg-panel shadow-pop"
      >
        <div className="flex items-center gap-3 border-b border-line px-4">
          <Icon name="search" className="size-4 shrink-0 text-faint" />
          <input
            ref={inputRef}
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={t("搜索页面…")}
            aria-label={t("搜索页面…")}
            aria-controls={listId}
            autoComplete="off"
            spellCheck={false}
            className="h-12 min-w-0 flex-1 bg-transparent text-[14px] text-fg outline-none placeholder:text-faint"
          />
          <button
            type="button"
            onClick={onClose}
            className="kbd transition-colors hover:text-fg"
            aria-label={t("关闭")}
          >
            Esc
          </button>
        </div>
        <div ref={listRef} id={listId} role="listbox" className="max-h-[min(360px,50dvh)] overflow-y-auto p-2">
          {filtered.length === 0 ? (
            <div className="flex flex-col items-center gap-1.5 px-3 py-10 text-center">
              <Icon name="search" className="size-5 text-faint" />
              <p className="text-[12px] text-muted">{t("没有匹配的页面")}</p>
            </div>
          ) : (
            filtered.map((it, i) => {
              const highlighted = i === active;
              const isCurrent = it.id === current;
              return (
                <button
                  key={it.id}
                  type="button"
                  role="option"
                  aria-selected={highlighted}
                  data-index={i}
                  onMouseEnter={() => setActive(i)}
                  onClick={() => choose(it.id)}
                  className={cn(
                    "flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-left text-[13px] transition-colors",
                    highlighted ? "bg-panel-2 text-fg" : "text-muted hover:text-fg",
                  )}
                >
                  <span
                    className={cn(
                      "grid size-7 shrink-0 place-items-center rounded-lg border transition-colors",
                      highlighted
                        ? "border-accent/25 bg-accent/10 text-accent"
                        : "border-line bg-panel-2/60 text-faint",
                    )}
                  >
                    <Icon name={it.icon} className="size-3.5" />
                  </span>
                  <span className="min-w-0 flex-1 truncate font-medium text-fg">{t(it.label)}</span>
                  {isCurrent && <span className="shrink-0 text-[11px] text-faint">{t("当前")}</span>}
                  {highlighted && <Icon name="arrowDown" className="size-3.5 shrink-0 -rotate-90 text-faint" />}
                </button>
              );
            })
          )}
        </div>
        <div className="flex items-center gap-3 border-t border-line bg-panel-2/30 px-4 py-2 text-[11px] text-faint">
          <span className="flex items-center gap-1">
            <kbd className="kbd">↑</kbd>
            <kbd className="kbd">↓</kbd>
            {t("选择")}
          </span>
          <span className="flex items-center gap-1">
            <kbd className="kbd">↵</kbd>
            {t("打开")}
          </span>
          <span className="ml-auto flex items-center gap-1">
            <kbd className="kbd">Esc</kbd>
            {t("关闭")}
          </span>
        </div>
      </div>
    </div>,
    document.body,
  );
}
